// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package directory_users

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"github.com/aurelion-solutions/backplane/internal/core/correlation"
	"github.com/aurelion-solutions/backplane/internal/core/events"
	"github.com/aurelion-solutions/backplane/internal/inventory/shared"
)

// EventSink mirrors core/events.Sink.
type EventSink interface {
	Emit(ctx context.Context, env events.Envelope) error
}

// Products tells the roles a product declares. Returns ErrUnknownClient
// when there is no such product.
type Products interface {
	Roles(ctx context.Context, db bun.IDB, tenantID uuid.UUID, clientID string) ([]string, error)
}

// Sessions ends every sign-in of a person.
type Sessions interface {
	RevokeBySubject(ctx context.Context, db bun.IDB, tenantID, subjectID uuid.UUID, at time.Time) error
}

// InTx runs fn in one database transaction.
type InTx func(ctx context.Context, fn func(ctx context.Context, db bun.IDB) error) error

// BunTx is the InTx of a database.
func BunTx(db *bun.DB) InTx {
	return func(ctx context.Context, fn func(ctx context.Context, db bun.IDB) error) error {
		return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error { return fn(ctx, tx) })
	}
}

// Deps bundles what the Service needs.
type Deps struct {
	Repo     Repository
	InTx     InTx
	Products Products
	Sessions Sessions
	Sink     EventSink
	// HashPassword makes the hash to keep of a password.
	HashPassword func(plain string) (string, error)
	Now          func() time.Time
	Log          *slog.Logger
}

// Service is the only writer of people and their roles.
type Service struct{ d Deps }

// NewService wires the Service.
func NewService(d Deps) *Service {
	if d.Now == nil {
		d.Now = func() time.Time { return time.Now().UTC() }
	}
	if d.Log == nil {
		d.Log = slog.Default()
	}
	return &Service{d: d}
}

// Get returns one person.
func (s *Service) Get(ctx context.Context, tenantID, id uuid.UUID) (u *DirectoryUser, err error) {
	err = s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error {
		u, err = s.d.Repo.GetByID(ctx, db, tenantID, id)
		return err
	})
	return u, err
}

// ByLogin returns the person a username or an email signs in.
func (s *Service) ByLogin(ctx context.Context, tenantID uuid.UUID, login string) (u *DirectoryUser, err error) {
	err = s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error {
		u, err = s.d.Repo.GetByLogin(ctx, db, tenantID, login)
		return err
	})
	return u, err
}

// List returns a page of people and how many there are in all.
func (s *Service) List(ctx context.Context, tenantID uuid.UUID, f Filter) (rows []*DirectoryUser, total int, err error) {
	err = s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error {
		rows, total, err = s.d.Repo.List(ctx, db, tenantID, f)
		return err
	})
	return rows, total, err
}

// Create adds a person with their roles: all of it or nothing.
func (s *Service) Create(ctx context.Context, tenantID uuid.UUID, in CreatePayload) (*DirectoryUser, error) {
	email, err := cleanEmail(in.Email)
	if err != nil {
		return nil, err
	}
	if in.Username == "" {
		in.Username = email
	}
	username, err := cleanUsername(in.Username)
	if err != nil {
		return nil, err
	}
	name, err := cleanDisplayName(in.DisplayName)
	if err != nil {
		return nil, err
	}
	now := s.d.Now()
	u := &DirectoryUser{
		ID: uuid.New(), TenantID: tenantID,
		Username: username, Email: email, DisplayName: name,
		Status: StatusInvited, CreatedAt: now, UpdatedAt: now,
		Roles: map[string]string{},
	}
	if in.Password != "" {
		if u.PasswordHash, err = s.hash(in.Password); err != nil {
			return nil, err
		}
		u.Status = StatusActive
	}

	err = s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error {
		if err := s.claimNames(ctx, db, u); err != nil {
			return err
		}
		if err := s.d.Repo.Create(ctx, db, u); err != nil {
			return err
		}
		for clientID, role := range in.Roles {
			if err := s.giveRole(ctx, db, u, clientID, role); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.emit(ctx, shared.EventDirectoryUserCreated, u, map[string]any{"status": u.Status, "roles": u.Roles})
	return u, nil
}

// Update changes a person. Whatever changes how they sign in — another
// email, another password, being suspended — ends every sign-in they have.
func (s *Service) Update(ctx context.Context, tenantID, id uuid.UUID, in PatchPayload) (*DirectoryUser, error) {
	var (
		u       *DirectoryUser
		changed []string
	)
	err := s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error {
		if err := s.d.Repo.LockNames(ctx, db); err != nil {
			return err
		}
		var err error
		if u, err = s.d.Repo.GetByID(ctx, db, tenantID, id); err != nil {
			return err
		}
		var signInChanged bool
		if changed, signInChanged, err = s.apply(u, in); err != nil || len(changed) == 0 {
			return err
		}
		if slices.Contains(changed, "email") {
			if err := s.claimNames(ctx, db, u); err != nil {
				return err
			}
		}
		u.UpdatedAt = s.d.Now()
		if err := s.d.Repo.Update(ctx, db, u); err != nil {
			return err
		}
		if signInChanged {
			return s.d.Sessions.RevokeBySubject(ctx, db, tenantID, u.ID, u.UpdatedAt)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(changed) > 0 {
		s.emit(ctx, shared.EventDirectoryUserUpdated, u, map[string]any{"changed_fields": changed, "status": u.Status})
	}
	return u, nil
}

// apply puts the patch on u and tells which fields changed and whether
// that changes how the person signs in.
func (s *Service) apply(u *DirectoryUser, in PatchPayload) (changed []string, signIn bool, err error) {
	if in.Email != nil {
		email, err := cleanEmail(*in.Email)
		if err != nil {
			return nil, false, err
		}
		if email != u.Email {
			// One who signs in with the email goes on signing in with it.
			if strings.EqualFold(u.Username, u.Email) {
				u.Username = email
			}
			u.Email, signIn = email, true
			changed = append(changed, "email")
		}
	}
	if in.DisplayName != nil {
		name, err := cleanDisplayName(*in.DisplayName)
		if err != nil {
			return nil, false, err
		}
		if name != u.DisplayName {
			u.DisplayName = name
			changed = append(changed, "display_name")
		}
	}
	if in.Password != nil {
		if u.PasswordHash, err = s.hash(*in.Password); err != nil {
			return nil, false, err
		}
		if u.Status == StatusInvited {
			u.Status = StatusActive
		}
		signIn = true
		changed = append(changed, "password")
	}
	if in.Suspended != nil && *in.Suspended != (u.Status == StatusSuspended) {
		switch {
		case *in.Suspended:
			u.Status = StatusSuspended
		case u.PasswordHash == "" && u.SignedInAt == nil:
			u.Status = StatusInvited
		default:
			u.Status = StatusActive
		}
		signIn = true
		changed = append(changed, "status")
	}
	return changed, signIn, nil
}

// SetRole gives a person a role in a product, in place of the one they had.
func (s *Service) SetRole(ctx context.Context, tenantID, id uuid.UUID, clientID, role string) (*DirectoryUser, error) {
	var u *DirectoryUser
	err := s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) (err error) {
		if u, err = s.d.Repo.GetByID(ctx, db, tenantID, id); err != nil {
			return err
		}
		return s.giveRole(ctx, db, u, clientID, role)
	})
	if err != nil {
		return nil, err
	}
	s.emit(ctx, shared.EventDirectoryUserRoleSet, u, map[string]any{"client_id": clientID, "role": role})
	return u, nil
}

// RemoveRole takes a person's role in a product away: they no longer get
// into it. Removing a role that is not there is no error.
func (s *Service) RemoveRole(ctx context.Context, tenantID, id uuid.UUID, clientID string) (*DirectoryUser, error) {
	var (
		u   *DirectoryUser
		had bool
	)
	err := s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) (err error) {
		if u, err = s.d.Repo.GetByID(ctx, db, tenantID, id); err != nil {
			return err
		}
		had, err = s.d.Repo.RemoveRole(ctx, db, u.ID, clientID)
		return err
	})
	if err != nil {
		return nil, err
	}
	if had {
		delete(u.Roles, clientID)
		s.emit(ctx, shared.EventDirectoryUserRoleRemoved, u, map[string]any{"client_id": clientID})
	}
	return u, nil
}

func (s *Service) giveRole(ctx context.Context, db bun.IDB, u *DirectoryUser, clientID, role string) error {
	roles, err := s.d.Products.Roles(ctx, db, u.TenantID, clientID)
	if err != nil {
		return err
	}
	if !slices.Contains(roles, role) {
		return fmt.Errorf("%w: %q in %q, which has %v", ErrUnknownRole, role, clientID, roles)
	}
	if err := s.d.Repo.SetRole(ctx, db, u.ID, clientID, role); err != nil {
		return err
	}
	u.Roles[clientID] = role
	return nil
}

// claimNames refuses a username or email that signs somebody else in: one
// person's username may not be another's email either.
func (s *Service) claimNames(ctx context.Context, db bun.IDB, u *DirectoryUser) error {
	if err := s.d.Repo.LockNames(ctx, db); err != nil {
		return err
	}
	for _, name := range []string{u.Username, u.Email} {
		holder, err := s.d.Repo.GetByLogin(ctx, db, u.TenantID, name)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		if holder.ID != u.ID {
			return fmt.Errorf("%w: %s", ErrNameTaken, name)
		}
	}
	return nil
}

func (s *Service) hash(plain string) (string, error) {
	if err := checkPassword(plain); err != nil {
		return "", err
	}
	return s.d.HashPassword(plain)
}

// emit tells what was done. The change is committed by now, so a broker
// that does not answer is logged, not returned as a failed change.
func (s *Service) emit(ctx context.Context, eventType string, u *DirectoryUser, payload map[string]any) {
	if s.d.Sink == nil {
		return
	}
	payload["user_id"] = u.ID.String()
	payload["username"] = u.Username
	_, cid := correlation.Ensure(ctx)
	env, err := events.NewEnvelope(events.EnvelopeInput{
		EventType:     eventType,
		CorrelationID: cid,
		Payload:       payload,
		ActorKind:     events.ParticipantComponent,
		ActorID:       shared.EventActorComponentDirectoryUsers,
		TargetKind:    events.ParticipantUser,
		TargetID:      u.ID.String(),
	})
	if err == nil {
		err = s.d.Sink.Emit(ctx, env)
	}
	if err != nil {
		s.d.Log.Error("directory_users: event not sent", slog.String("event", eventType), slog.Any("err", err))
	}
}
