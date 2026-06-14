// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package auth_mfa

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/pquerna/otp/totp"

	"github.com/aurelion-solutions/backplane/internal/core/crypto"
)

// pendingTTL is how long the between-steps token is valid — the window for
// a human to enter their TOTP code after the password step.
const pendingTTL = 5 * time.Minute

// FactorStore is the narrow port the engine reads/writes factors through.
// The composition root wires inventory/mfa_factors behind it. All secrets
// crossing it are AES-sealed — the store never sees plaintext.
type FactorStore interface {
	Upsert(ctx context.Context, f *StoredFactor) error
	GetBySubject(ctx context.Context, tenantID, subjectID uuid.UUID) (*StoredFactor, error)
	GetActive(ctx context.Context, tenantID, subjectID uuid.UUID) (*StoredFactor, error)
	Activate(ctx context.Context, id uuid.UUID, confirmedAt time.Time) error
	TouchLastUsed(ctx context.Context, id uuid.UUID, at time.Time) error
	Delete(ctx context.Context, tenantID, subjectID uuid.UUID) error
}

// Service is the second-factor engine. Safe for concurrent use.
type Service struct {
	store       FactorStore
	cipher      *crypto.Cipher
	pendingKey  []byte // HMAC key for between-steps tokens (derived from the seal key)
	issuerLabel string // otpauth issuer label shown in authenticator apps
	now         func() time.Time
}

// NewService wires the engine. key is the 32-byte AES-256 secret used both
// to seal TOTP secrets and (via a derived sub-key) to sign pending tokens.
// issuerLabel is the brand shown in the authenticator (rebrandable).
func NewService(store FactorStore, key []byte, issuerLabel string) (*Service, error) {
	cipher, err := crypto.NewCipher(key)
	if err != nil {
		return nil, err
	}
	// Domain-separate the HMAC key from the encryption key.
	sub := sha256.Sum256(append([]byte("auth_mfa/pending\x00"), key...))
	return &Service{
		store:       store,
		cipher:      cipher,
		pendingKey:  sub[:],
		issuerLabel: issuerLabel,
		now:         time.Now,
	}, nil
}

// HasActive reports whether the subject has an active second factor — the
// login ceremony's gate for whether to demand a code.
func (s *Service) HasActive(ctx context.Context, tenantID, subjectID uuid.UUID) (bool, error) {
	_, err := s.store.GetActive(ctx, tenantID, subjectID)
	if err != nil {
		if errors.Is(err, ErrNoFactor) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// BeginEnroll mints a fresh TOTP secret for the subject, stores it sealed as
// a pending factor, and returns the otpauth URL + base32 secret for the
// client to render as a QR / manual key. Re-enrolling replaces any prior
// factor with a new pending one.
func (s *Service) BeginEnroll(ctx context.Context, tenantID, subjectID uuid.UUID, accountName string) (*EnrollResult, error) {
	key, err := totp.Generate(totp.GenerateOpts{
		Issuer:      s.issuerLabel,
		AccountName: accountName,
	})
	if err != nil {
		return nil, fmt.Errorf("auth_mfa: generate totp: %w", err)
	}
	sealed, err := s.cipher.Seal(key.Secret())
	if err != nil {
		return nil, err
	}
	if err := s.store.Upsert(ctx, &StoredFactor{
		TenantID:     tenantID,
		SubjectID:    subjectID,
		SecretSealed: sealed,
		Status:       StatusPending,
	}); err != nil {
		return nil, err
	}
	return &EnrollResult{Secret: key.Secret(), OtpauthURL: key.URL()}, nil
}

// ConfirmEnroll verifies a code against the subject's pending factor and, on
// success, activates it — proving the user actually scanned the secret.
func (s *Service) ConfirmEnroll(ctx context.Context, tenantID, subjectID uuid.UUID, code string) error {
	f, err := s.store.GetBySubject(ctx, tenantID, subjectID)
	if err != nil {
		if errors.Is(err, ErrNoFactor) {
			return ErrNoFactor
		}
		return err
	}
	if f.Status != StatusPending {
		return ErrNoFactor
	}
	if !s.validate(f.SecretSealed, code) {
		return ErrInvalidCode
	}
	return s.store.Activate(ctx, f.ID, s.now())
}

// Verify checks a login-time code against the subject's active factor.
func (s *Service) Verify(ctx context.Context, tenantID, subjectID uuid.UUID, code string) error {
	f, err := s.store.GetActive(ctx, tenantID, subjectID)
	if err != nil {
		if errors.Is(err, ErrNoFactor) {
			return ErrNoFactor
		}
		return err
	}
	if !s.validate(f.SecretSealed, code) {
		return ErrInvalidCode
	}
	// Best-effort audit / future replay-window signal.
	_ = s.store.TouchLastUsed(ctx, f.ID, s.now())
	return nil
}

// Disable removes the subject's factor (turn MFA off).
func (s *Service) Disable(ctx context.Context, tenantID, subjectID uuid.UUID) error {
	return s.store.Delete(ctx, tenantID, subjectID)
}

// validate opens the sealed secret and checks the code at the current time.
func (s *Service) validate(sealed, code string) bool {
	secret, err := s.cipher.Open(sealed)
	if err != nil {
		return false
	}
	return totp.Validate(strings.TrimSpace(code), secret)
}

// PendingClaims is what the between-steps token carries: the subject the
// password step authenticated, plus the username for the sign-in-log row
// the second step writes. Opaque to the engine — it just round-trips it.
type PendingClaims struct {
	TenantID  uuid.UUID
	SubjectID uuid.UUID
	Username  string
}

// IssuePendingToken signs a stateless "password done, awaiting second
// factor" token binding the claims with a short expiry.
func (s *Service) IssuePendingToken(c PendingClaims) string {
	exp := s.now().Add(pendingTTL).Unix()
	payload := fmt.Sprintf("%s:%s:%d:%s", c.TenantID, c.SubjectID, exp,
		base64.RawURLEncoding.EncodeToString([]byte(c.Username)))
	return base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." + s.sign(payload)
}

// VerifyPendingToken validates a pending token and returns the bound
// claims. Any malformed / tampered / expired token is ErrInvalidPending.
func (s *Service) VerifyPendingToken(token string) (PendingClaims, error) {
	parts := strings.SplitN(token, ".", 2)
	if len(parts) != 2 {
		return PendingClaims{}, ErrInvalidPending
	}
	raw, derr := base64.RawURLEncoding.DecodeString(parts[0])
	if derr != nil {
		return PendingClaims{}, ErrInvalidPending
	}
	payload := string(raw)
	if subtle.ConstantTimeCompare([]byte(parts[1]), []byte(s.sign(payload))) != 1 {
		return PendingClaims{}, ErrInvalidPending
	}
	fields := strings.Split(payload, ":")
	if len(fields) != 4 {
		return PendingClaims{}, ErrInvalidPending
	}
	tid, e1 := uuid.Parse(fields[0])
	sid, e2 := uuid.Parse(fields[1])
	exp, e3 := strconv.ParseInt(fields[2], 10, 64)
	uname, e4 := base64.RawURLEncoding.DecodeString(fields[3])
	if e1 != nil || e2 != nil || e3 != nil || e4 != nil {
		return PendingClaims{}, ErrInvalidPending
	}
	if s.now().Unix() > exp {
		return PendingClaims{}, ErrInvalidPending
	}
	return PendingClaims{TenantID: tid, SubjectID: sid, Username: string(uname)}, nil
}

func (s *Service) sign(payload string) string {
	mac := hmac.New(sha256.New, s.pendingKey)
	mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}
