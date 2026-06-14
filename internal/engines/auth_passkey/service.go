// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package auth_passkey

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"strings"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/google/uuid"
)

// Service is the WebAuthn / passkey engine. Safe for concurrent use.
type Service struct {
	wa      *webauthn.WebAuthn
	store   CredentialStore
	users   Users
	hmacKey []byte
	now     func() time.Time
}

// NewService wires the engine. wa carries the relying-party config (RPID,
// origin, display name). key seeds the HMAC that signs the between-steps
// ceremony state — domain-separated from any other use of the same key.
func NewService(wa *webauthn.WebAuthn, store CredentialStore, users Users, key []byte) *Service {
	sub := sha256.Sum256(append([]byte("auth_passkey/state\x00"), key...))
	return &Service{
		wa:      wa,
		store:   store,
		users:   users,
		hmacKey: sub[:],
		now:     time.Now,
	}
}

// BeginRegistration starts adding a passkey for the signed-in subject. It
// returns the creation options (JSON for navigator.credentials.create) and
// an opaque signed state the caller round-trips to FinishRegistration.
// Resident keys are required so the credential can later log in usernameless.
func (s *Service) BeginRegistration(ctx context.Context, subj Subject) (options []byte, state string, err error) {
	creds, err := s.loadCredentials(ctx, subj.TenantID, subj.ID)
	if err != nil {
		return nil, "", err
	}
	user := waUser{
		id:          subj.ID[:],
		name:        subj.Username,
		displayName: orElse(subj.DisplayName, subj.Username),
		creds:       creds,
	}
	creation, session, err := s.wa.BeginRegistration(user,
		webauthn.WithExclusions(excludeList(creds)),
		webauthn.WithResidentKeyRequirement(protocol.ResidentKeyRequirementRequired),
	)
	if err != nil {
		return nil, "", ErrCeremonyFailed
	}
	options, err = json.Marshal(creation)
	if err != nil {
		return nil, "", err
	}
	state, err = s.sealState(session)
	if err != nil {
		return nil, "", err
	}
	return options, state, nil
}

// FinishRegistration verifies the authenticator's attestation against the
// state minted by BeginRegistration and stores the new credential. label is
// the human name for the management UI ("" → a sensible default).
func (s *Service) FinishRegistration(ctx context.Context, subj Subject, state string, response []byte, label string) error {
	session, err := s.openState(state)
	if err != nil {
		return err
	}
	parsed, err := protocol.ParseCredentialCreationResponseBytes(response)
	if err != nil {
		return ErrCeremonyFailed
	}
	creds, err := s.loadCredentials(ctx, subj.TenantID, subj.ID)
	if err != nil {
		return err
	}
	user := waUser{id: subj.ID[:], name: subj.Username, displayName: orElse(subj.DisplayName, subj.Username), creds: creds}

	credential, err := s.wa.CreateCredential(user, *session, parsed)
	if err != nil {
		return ErrCeremonyFailed
	}
	raw, err := json.Marshal(credential)
	if err != nil {
		return err
	}
	return s.store.Create(ctx, &StoredCredential{
		TenantID:     subj.TenantID,
		SubjectID:    subj.ID,
		CredentialID: credential.ID,
		Credential:   raw,
		Name:         orElse(strings.TrimSpace(label), "Passkey"),
	})
}

// BeginLogin starts a usernameless (discoverable) passkey login. It returns
// the request options (JSON for navigator.credentials.get) and the signed
// state for FinishLogin.
func (s *Service) BeginLogin(_ context.Context) (options []byte, state string, err error) {
	assertion, session, err := s.wa.BeginDiscoverableLogin()
	if err != nil {
		return nil, "", ErrCeremonyFailed
	}
	options, err = json.Marshal(assertion)
	if err != nil {
		return nil, "", err
	}
	state, err = s.sealState(session)
	if err != nil {
		return nil, "", err
	}
	return options, state, nil
}

// FinishLogin verifies a discoverable-login assertion, resolves the owning
// user from the asserted credential, advances the stored sign count, and
// returns the authenticated subject for the session ceremony.
func (s *Service) FinishLogin(ctx context.Context, state string, response []byte) (AuthSubject, error) {
	session, err := s.openState(state)
	if err != nil {
		return AuthSubject{}, err
	}
	parsed, err := protocol.ParseCredentialRequestResponseBytes(response)
	if err != nil {
		return AuthSubject{}, ErrCeremonyFailed
	}

	var rowID uuid.UUID
	var subject AuthSubject

	handler := func(_, userHandle []byte) (webauthn.User, error) {
		// Resolve the owner from the raw credential ID the authenticator
		// asserted (carried on the parsed response), cross-checked against
		// the user handle the resident key returned.
		row, err := s.store.GetByCredentialID(ctx, parsed.RawID)
		if err != nil {
			return nil, ErrUnknownCredential
		}
		if subtle.ConstantTimeCompare(userHandle, row.SubjectID[:]) != 1 {
			return nil, ErrUnknownCredential
		}
		du, err := s.users.ByID(ctx, row.TenantID, row.SubjectID)
		if err != nil || du == nil {
			return nil, ErrUnknownCredential
		}
		creds, err := s.loadCredentials(ctx, row.TenantID, row.SubjectID)
		if err != nil {
			return nil, err
		}
		rowID = row.ID
		subject = AuthSubject{ID: du.ID, TenantID: du.TenantID, Username: du.Username}
		return waUser{id: du.ID[:], name: du.Username, displayName: orElse(du.DisplayName, du.Username), creds: creds}, nil
	}

	_, credential, err := s.wa.ValidatePasskeyLogin(handler, *session, parsed)
	if err != nil {
		return AuthSubject{}, ErrCeremonyFailed
	}
	// Persist the advanced sign count (clone-detection signal) + last use.
	if raw, mErr := json.Marshal(credential); mErr == nil {
		_ = s.store.UpdateAfterLogin(ctx, rowID, raw, s.now())
	}
	return subject, nil
}

// List returns the subject's registered passkeys for the management UI.
func (s *Service) List(ctx context.Context, tenantID, subjectID uuid.UUID) ([]PasskeyInfo, error) {
	rows, err := s.store.ListBySubject(ctx, tenantID, subjectID)
	if err != nil {
		return nil, err
	}
	out := make([]PasskeyInfo, 0, len(rows))
	for _, r := range rows {
		out = append(out, PasskeyInfo{ID: r.ID, Name: r.Name, CreatedAt: r.CreatedAt, LastUsedAt: r.LastUsedAt})
	}
	return out, nil
}

// Delete removes one of the subject's passkeys.
func (s *Service) Delete(ctx context.Context, tenantID, subjectID, id uuid.UUID) error {
	return s.store.Delete(ctx, tenantID, subjectID, id)
}

// HasAny reports whether the subject has at least one passkey (UI gate).
func (s *Service) HasAny(ctx context.Context, tenantID, subjectID uuid.UUID) (bool, error) {
	rows, err := s.store.ListBySubject(ctx, tenantID, subjectID)
	if err != nil {
		return false, err
	}
	return len(rows) > 0, nil
}

// loadCredentials reads a subject's stored credentials back into the
// go-webauthn shape (used to build the WebAuthn user + exclusion list).
func (s *Service) loadCredentials(ctx context.Context, tenantID, subjectID uuid.UUID) ([]webauthn.Credential, error) {
	rows, err := s.store.ListBySubject(ctx, tenantID, subjectID)
	if err != nil {
		return nil, err
	}
	out := make([]webauthn.Credential, 0, len(rows))
	for _, r := range rows {
		var c webauthn.Credential
		if err := json.Unmarshal(r.Credential, &c); err != nil {
			continue // a corrupt row should not break the whole ceremony
		}
		out = append(out, c)
	}
	return out, nil
}

func (s *Service) sealState(sd *webauthn.SessionData) (string, error) {
	raw, err := json.Marshal(sd)
	if err != nil {
		return "", err
	}
	enc := base64.RawURLEncoding.EncodeToString(raw)
	return enc + "." + s.sign(enc), nil
}

func (s *Service) openState(state string) (*webauthn.SessionData, error) {
	parts := strings.SplitN(state, ".", 2)
	if len(parts) != 2 {
		return nil, ErrInvalidState
	}
	if subtle.ConstantTimeCompare([]byte(parts[1]), []byte(s.sign(parts[0]))) != 1 {
		return nil, ErrInvalidState
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, ErrInvalidState
	}
	var sd webauthn.SessionData
	if err := json.Unmarshal(raw, &sd); err != nil {
		return nil, ErrInvalidState
	}
	return &sd, nil
}

func (s *Service) sign(payload string) string {
	m := hmac.New(sha256.New, s.hmacKey)
	m.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// excludeList turns a user's existing credentials into the registration
// exclusion list so the same authenticator isn't enrolled twice.
func excludeList(creds []webauthn.Credential) []protocol.CredentialDescriptor {
	out := make([]protocol.CredentialDescriptor, 0, len(creds))
	for _, c := range creds {
		out = append(out, c.Descriptor())
	}
	return out
}

func orElse(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

// waUser adapts a directory user to the go-webauthn User interface. The
// WebAuthn handle is the directory user's UUID bytes — stable and non-PII.
type waUser struct {
	id          []byte
	name        string
	displayName string
	creds       []webauthn.Credential
}

func (u waUser) WebAuthnID() []byte                         { return u.id }
func (u waUser) WebAuthnName() string                       { return u.name }
func (u waUser) WebAuthnDisplayName() string                { return u.displayName }
func (u waUser) WebAuthnCredentials() []webauthn.Credential { return u.creds }
