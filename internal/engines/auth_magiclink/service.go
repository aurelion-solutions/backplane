// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package auth_magiclink

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
)

// DefaultTTL is the magic-link lifetime.
const DefaultTTL = 15 * time.Minute

// Service is the passwordless email-login engine.
type Service struct {
	users    UserLookup
	tokens   TokenStore
	delivery Delivery
	linkBase string // the verify URL the token is appended to (?token=)
	ttl      time.Duration
	now      func() time.Time
}

// NewService wires the engine. linkBase is the public URL a user's browser
// lands on to complete login (e.g. Glyph's /login/magic); the raw token is
// added as a ?token= query.
func NewService(users UserLookup, tokens TokenStore, delivery Delivery, linkBase string, ttl time.Duration) *Service {
	if ttl <= 0 {
		ttl = DefaultTTL
	}
	return &Service{
		users:    users,
		tokens:   tokens,
		delivery: delivery,
		linkBase: linkBase,
		ttl:      ttl,
		now:      time.Now,
	}
}

// Start issues a sign-in link for email and hands it to the delivery
// channel. **No enumeration**: it always returns nil whether or not the
// address maps to a user — a link is only sent when it does. Works for
// `invited` users (no password) — that is how they first sign in. The link
// carries returnTo, the page the person was on their way to; only a path
// of the sign-in UI itself will do, anything else is dropped.
func (s *Service) Start(ctx context.Context, tenantID uuid.UUID, email, returnTo string) error {
	subject, err := s.users.ByEmail(ctx, tenantID, email)
	if err != nil {
		return err
	}
	if subject == nil {
		return nil // unknown address — say nothing, send nothing
	}

	raw, err := randomToken()
	if err != nil {
		return err
	}
	if err := s.tokens.Save(ctx, &StoredToken{
		TenantID:  tenantID,
		SubjectID: subject.ID,
		Username:  subject.Username,
		Email:     subject.Email,
		TokenHash: hashToken(raw),
		ExpiresAt: s.now().Add(s.ttl),
	}); err != nil {
		return err
	}
	return s.delivery.Send(ctx, subject.Email, s.link(raw, returnTo))
}

// Verify consumes a magic-link token (single-use) and returns the subject
// for the session ceremony. Any failure collapses to ErrInvalidToken.
func (s *Service) Verify(ctx context.Context, tenantID uuid.UUID, rawToken string) (*Subject, error) {
	if rawToken == "" {
		return nil, ErrInvalidToken
	}
	stored, err := s.tokens.Consume(ctx, tenantID, hashToken(rawToken))
	if err != nil {
		return nil, ErrInvalidToken
	}
	if s.now().After(stored.ExpiresAt) {
		return nil, ErrInvalidToken
	}
	return &Subject{
		ID:       stored.SubjectID,
		TenantID: stored.TenantID,
		Username: stored.Username,
		Email:    stored.Email,
	}, nil
}

func (s *Service) link(rawToken, returnTo string) string {
	u, err := url.Parse(s.linkBase)
	if err != nil {
		return s.linkBase
	}
	q := u.Query()
	q.Set("token", rawToken)
	if localPath(returnTo) {
		q.Set("return_to", returnTo)
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// localPath says whether p is a path of the same site: `//host` and `/\\host`
// a browser reads as another one.
func localPath(p string) bool {
	return strings.HasPrefix(p, "/") && !strings.HasPrefix(p, "//") && !strings.HasPrefix(p, "/\\")
}

func randomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func hashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}
