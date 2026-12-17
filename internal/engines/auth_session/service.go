// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package auth_session

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/aurelion-solutions/backplane/internal/core/events"
)

// SessionStore is the narrow persistence port the engine reads/writes
// sessions through. The composition root wires inventory/sessions behind
// it, keeping the engine free of inventory / bun imports.
//
// GetByTokenHash and GetByID return (nil, nil) when no session matches —
// absence is not an error at this layer; the engine turns it into
// ErrInvalidSession.
type SessionStore interface {
	Create(ctx context.Context, s *Session) error
	GetByTokenHash(ctx context.Context, tenantID uuid.UUID, tokenHash string) (*Session, error)
	GetByID(ctx context.Context, tenantID, id uuid.UUID) (*Session, error)
	Touch(ctx context.Context, id uuid.UUID, lastSeen time.Time) error
	Revoke(ctx context.Context, id uuid.UUID, revokedAt time.Time) error
	ListActiveBySubject(ctx context.Context, tenantID, subjectID uuid.UUID, now time.Time) ([]*Session, error)
}

// EventSink mirrors core/events.Sink. Optional — a nil sink no-ops.
type EventSink interface {
	Emit(ctx context.Context, env events.Envelope) error
}

// Service owns session lifecycle. It is the only writer of session state
// and the only emitter of session events.
type Service struct {
	store    SessionStore
	sink     EventSink
	cfg      func() Config
	now      func() time.Time
	idGen    func() uuid.UUID
	tokenGen func() (string, error)
}

// Deps bundles wiring. Config is read live on every call so a cartridge
// timeout change takes effect without restarting the engine.
type Deps struct {
	Store    SessionStore
	Sink     EventSink
	Config   func() Config
	Now      func() time.Time
	IDGen    func() uuid.UUID
	TokenGen func() (string, error)
}

// NewService wires the engine, filling sane defaults for the generators.
func NewService(d Deps) *Service {
	if d.Now == nil {
		d.Now = func() time.Time { return time.Now().UTC() }
	}
	if d.IDGen == nil {
		d.IDGen = uuid.New
	}
	if d.TokenGen == nil {
		d.TokenGen = randomToken
	}
	if d.Config == nil {
		d.Config = func() Config { return Config{} }
	}
	return &Service{
		store:    d.Store,
		sink:     d.Sink,
		cfg:      d.Config,
		now:      d.Now,
		idGen:    d.IDGen,
		tokenGen: d.TokenGen,
	}
}

// Create mints a session for an already-authenticated subject and returns
// the plaintext cookie token alongside it. The absolute ceiling is the
// configured absolute_timeout, or remember_me_timeout when remember-me is
// requested AND enabled by config.
func (s *Service) Create(ctx context.Context, in CreateInput) (*Issued, error) {
	cfg := s.cfg()
	now := s.now()

	token, err := s.tokenGen()
	if err != nil {
		return nil, fmt.Errorf("auth_session: mint token: %w", err)
	}

	remember := in.RememberMe && cfg.RememberMe
	ttl := cfg.AbsoluteTimeout
	if remember {
		ttl = cfg.RememberMeTimeout
	}

	sess := &Session{
		ID:         s.idGen(),
		TenantID:   in.TenantID,
		SubjectID:  in.SubjectID,
		Username:   in.Username,
		TokenHash:  hashToken(token),
		RememberMe: remember,
		CreatedAt:  now,
		LastSeenAt: now,
		ExpiresAt:  now.Add(ttl),
	}
	if err := s.store.Create(ctx, sess); err != nil {
		return nil, fmt.Errorf("auth_session: persist session: %w", err)
	}

	s.emit(ctx, EventCreated, sess, map[string]any{
		"remember_me": sess.RememberMe,
		"expires_at":  sess.ExpiresAt.Format(time.RFC3339),
	})
	return &Issued{Session: *sess, Token: token}, nil
}

// Resolve validates a cookie token against the store and the live
// timeouts. On success it advances the idle clock (Touch) and returns the
// session. Failures collapse to ErrInvalidSession (unknown / revoked) or
// ErrSessionExpired (idle / absolute).
func (s *Service) Resolve(ctx context.Context, tenantID uuid.UUID, token string) (*Session, error) {
	sess, err := s.store.GetByTokenHash(ctx, tenantID, hashToken(token))
	return s.live(ctx, sess, err)
}

// ResolveByID is Resolve for a product the person signed in to: it holds
// the session's id, not the cookie. What the person does in the product
// keeps the session from going idle just the same.
func (s *Service) ResolveByID(ctx context.Context, tenantID, id uuid.UUID) (*Session, error) {
	sess, err := s.store.GetByID(ctx, tenantID, id)
	return s.live(ctx, sess, err)
}

// live is the session looked up, touched, when it still stands.
func (s *Service) live(ctx context.Context, sess *Session, err error) (*Session, error) {
	cfg := s.cfg()
	now := s.now()
	if err != nil {
		return nil, fmt.Errorf("auth_session: lookup session: %w", err)
	}
	if sess == nil || sess.RevokedAt != nil {
		return nil, ErrInvalidSession
	}
	if now.After(sess.ExpiresAt) {
		return nil, ErrSessionExpired
	}
	// Whoever asked to be kept signed in is, however long they are away.
	if !sess.RememberMe && cfg.IdleTimeout > 0 && now.Sub(sess.LastSeenAt) > cfg.IdleTimeout {
		return nil, ErrSessionExpired
	}

	if err := s.store.Touch(ctx, sess.ID, now); err != nil {
		return nil, fmt.Errorf("auth_session: touch session: %w", err)
	}
	sess.LastSeenAt = now
	return sess, nil
}

// Revoke kills a session (logout / admin). Idempotent — revoking an
// already-dead session is a no-op that still reports success.
func (s *Service) Revoke(ctx context.Context, sess *Session) error {
	if err := s.store.Revoke(ctx, sess.ID, s.now()); err != nil {
		return fmt.Errorf("auth_session: revoke session: %w", err)
	}
	s.emit(ctx, EventRevoked, sess, nil)
	return nil
}

// RevokeByID kills a session named by id (the admin / management path).
// Looks the row up first so the emitted event carries the subject. A
// missing or already-revoked session is idempotent (no error, no event).
func (s *Service) RevokeByID(ctx context.Context, tenantID, id uuid.UUID) error {
	sess, err := s.store.GetByID(ctx, tenantID, id)
	if err != nil {
		return fmt.Errorf("auth_session: lookup session: %w", err)
	}
	if sess == nil || sess.RevokedAt != nil {
		return nil // idempotent
	}
	return s.Revoke(ctx, sess)
}

// ListActive returns a subject's live sessions, newest first.
func (s *Service) ListActive(ctx context.Context, tenantID, subjectID uuid.UUID) ([]*Session, error) {
	return s.store.ListActiveBySubject(ctx, tenantID, subjectID, s.now())
}

func (s *Service) emit(ctx context.Context, eventType string, sess *Session, extra map[string]any) {
	if s.sink == nil {
		return
	}
	payload := map[string]any{
		"session_id": sess.ID.String(),
		"tenant_id":  sess.TenantID.String(),
		"subject_id": sess.SubjectID.String(),
		"username":   sess.Username,
	}
	for k, v := range extra {
		payload[k] = v
	}
	env, err := events.NewEnvelope(events.EnvelopeInput{
		EventType:     eventType,
		CorrelationID: sess.ID.String(),
		Payload:       payload,
		ActorKind:     events.ParticipantComponent,
		ActorID:       EventActorComponent,
		TargetKind:    events.ParticipantUser,
		TargetID:      sess.SubjectID.String(),
	})
	if err != nil {
		return // a malformed envelope is a programmer error, not a runtime path
	}
	_ = s.sink.Emit(ctx, env)
}

// randomToken returns a 256-bit URL-safe opaque session token.
func randomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// hashToken returns the SHA-256 hex digest stored in token_hash. The
// token is high-entropy, so a plain digest (no salt) is sufficient and
// lets us look up by hash.
func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
