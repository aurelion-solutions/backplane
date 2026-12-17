// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package auth_session

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/aurelion-solutions/backplane/internal/core/events"
)

// memStore is an in-memory SessionStore keyed by id.
type memStore struct {
	rows map[uuid.UUID]*Session
}

func newMemStore() *memStore { return &memStore{rows: map[uuid.UUID]*Session{}} }

func (m *memStore) Create(_ context.Context, s *Session) error {
	cp := *s
	m.rows[s.ID] = &cp
	return nil
}

func (m *memStore) GetByTokenHash(_ context.Context, tenantID uuid.UUID, tokenHash string) (*Session, error) {
	for _, s := range m.rows {
		if s.TenantID == tenantID && s.TokenHash == tokenHash {
			cp := *s
			return &cp, nil
		}
	}
	return nil, nil // absent — not an error
}

func (m *memStore) GetByID(_ context.Context, tenantID, id uuid.UUID) (*Session, error) {
	if s, ok := m.rows[id]; ok && s.TenantID == tenantID {
		cp := *s
		return &cp, nil
	}
	return nil, nil
}

func (m *memStore) Touch(_ context.Context, id uuid.UUID, lastSeen time.Time) error {
	if s, ok := m.rows[id]; ok {
		s.LastSeenAt = lastSeen
	}
	return nil
}

func (m *memStore) Revoke(_ context.Context, id uuid.UUID, revokedAt time.Time) error {
	if s, ok := m.rows[id]; ok && s.RevokedAt == nil {
		s.RevokedAt = &revokedAt
	}
	return nil
}

func (m *memStore) ListActiveBySubject(_ context.Context, tenantID, subjectID uuid.UUID, now time.Time) ([]*Session, error) {
	var out []*Session
	for _, s := range m.rows {
		if s.TenantID == tenantID && s.SubjectID == subjectID && s.RevokedAt == nil && s.ExpiresAt.After(now) {
			cp := *s
			out = append(out, &cp)
		}
	}
	return out, nil
}

// capSink captures emitted event types.
type capSink struct{ types []string }

func (c *capSink) Emit(_ context.Context, env events.Envelope) error {
	c.types = append(c.types, env.EventType)
	return nil
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func newSvc(t *testing.T, cfg Config, clk *clock, sink EventSink) (*Service, *memStore) {
	t.Helper()
	store := newMemStore()
	svc := NewService(Deps{
		Store:  store,
		Sink:   sink,
		Config: func() Config { return cfg },
		Now:    clk.now,
	})
	return svc, store
}

var (
	testTenant  = uuid.MustParse("00000000-0000-0000-0000-000000000001")
	testSubject = uuid.MustParse("00000000-0000-0000-0000-0000000000d1")
)

func baseConfig() Config {
	return Config{
		IdleTimeout:       30 * time.Minute,
		AbsoluteTimeout:   8 * time.Hour,
		RememberMe:        true,
		RememberMeTimeout: 30 * 24 * time.Hour,
		Binding:           BindingCookie,
	}
}

func TestCreate_PersistsAndEmits(t *testing.T) {
	clk := &clock{t: time.Date(2026, 6, 8, 9, 0, 0, 0, time.UTC)}
	sink := &capSink{}
	svc, store := newSvc(t, baseConfig(), clk, sink)

	iss, err := svc.Create(context.Background(), CreateInput{
		TenantID: testTenant, SubjectID: testSubject, Username: "alex.rivera",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if iss.Token == "" {
		t.Fatal("expected a plaintext token")
	}
	if iss.Session.ExpiresAt != clk.t.Add(8*time.Hour) {
		t.Fatalf("expires = %v, want now+8h", iss.Session.ExpiresAt)
	}
	if _, ok := store.rows[iss.Session.ID]; !ok {
		t.Fatal("session not persisted")
	}
	// stored hash must not equal the plaintext token
	if store.rows[iss.Session.ID].TokenHash == iss.Token {
		t.Fatal("token_hash must be a digest, not the bearer token")
	}
	if len(sink.types) != 1 || sink.types[0] != EventCreated {
		t.Fatalf("events = %v, want [%s]", sink.types, EventCreated)
	}
}

func TestCreate_RememberMeExtendsTTL(t *testing.T) {
	clk := &clock{t: time.Date(2026, 6, 8, 9, 0, 0, 0, time.UTC)}
	svc, _ := newSvc(t, baseConfig(), clk, nil)

	iss, err := svc.Create(context.Background(), CreateInput{
		TenantID: testTenant, SubjectID: testSubject, Username: "alex.rivera", RememberMe: true,
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if !iss.Session.RememberMe {
		t.Fatal("remember_me should be set")
	}
	if iss.Session.ExpiresAt != clk.t.Add(30*24*time.Hour) {
		t.Fatalf("expires = %v, want now+30d", iss.Session.ExpiresAt)
	}
}

func TestCreate_RememberMeDisabledByConfig(t *testing.T) {
	cfg := baseConfig()
	cfg.RememberMe = false
	clk := &clock{t: time.Date(2026, 6, 8, 9, 0, 0, 0, time.UTC)}
	svc, _ := newSvc(t, cfg, clk, nil)

	iss, _ := svc.Create(context.Background(), CreateInput{
		TenantID: testTenant, SubjectID: testSubject, Username: "u", RememberMe: true,
	})
	if iss.Session.RememberMe {
		t.Fatal("config disables remember_me — request must not override")
	}
	if iss.Session.ExpiresAt != clk.t.Add(8*time.Hour) {
		t.Fatalf("expires = %v, want absolute 8h", iss.Session.ExpiresAt)
	}
}

func TestResolve_ValidTouchesIdleClock(t *testing.T) {
	clk := &clock{t: time.Date(2026, 6, 8, 9, 0, 0, 0, time.UTC)}
	svc, store := newSvc(t, baseConfig(), clk, nil)
	iss, _ := svc.Create(context.Background(), CreateInput{TenantID: testTenant, SubjectID: testSubject, Username: "u"})

	clk.t = clk.t.Add(10 * time.Minute) // within idle window
	got, err := svc.Resolve(context.Background(), testTenant, iss.Token)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if got.ID != iss.Session.ID {
		t.Fatal("resolved wrong session")
	}
	if store.rows[iss.Session.ID].LastSeenAt != clk.t {
		t.Fatal("idle clock not advanced (Touch)")
	}
}

func TestResolve_IdleLimitSparesWhoAskedToBeKeptSignedIn(t *testing.T) {
	for remember, want := range map[bool]error{false: ErrSessionExpired, true: nil} {
		clk := &clock{t: time.Date(2026, 6, 8, 9, 0, 0, 0, time.UTC)}
		svc, _ := newSvc(t, baseConfig(), clk, nil)
		iss, _ := svc.Create(context.Background(), CreateInput{
			TenantID: testTenant, SubjectID: testSubject, Username: "u", RememberMe: remember,
		})
		clk.t = clk.t.Add(2 * time.Hour)
		if _, err := svc.ResolveByID(context.Background(), testTenant, iss.Session.ID); !errors.Is(err, want) {
			t.Errorf("remember %v: %v, want %v", remember, err, want)
		}
	}
}

func TestResolve_UnknownToken(t *testing.T) {
	clk := &clock{t: time.Now().UTC()}
	svc, _ := newSvc(t, baseConfig(), clk, nil)
	_, err := svc.Resolve(context.Background(), testTenant, "nope")
	if !errors.Is(err, ErrInvalidSession) {
		t.Fatalf("want ErrInvalidSession, got %v", err)
	}
}

func TestResolve_Revoked(t *testing.T) {
	clk := &clock{t: time.Date(2026, 6, 8, 9, 0, 0, 0, time.UTC)}
	sink := &capSink{}
	svc, _ := newSvc(t, baseConfig(), clk, sink)
	iss, _ := svc.Create(context.Background(), CreateInput{TenantID: testTenant, SubjectID: testSubject, Username: "u"})

	if err := svc.Revoke(context.Background(), &iss.Session); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	_, err := svc.Resolve(context.Background(), testTenant, iss.Token)
	if !errors.Is(err, ErrInvalidSession) {
		t.Fatalf("want ErrInvalidSession after revoke, got %v", err)
	}
	if sink.types[len(sink.types)-1] != EventRevoked {
		t.Fatalf("expected revoked event, got %v", sink.types)
	}
}

func TestResolve_AbsoluteExpiry(t *testing.T) {
	clk := &clock{t: time.Date(2026, 6, 8, 9, 0, 0, 0, time.UTC)}
	svc, _ := newSvc(t, baseConfig(), clk, nil)
	iss, _ := svc.Create(context.Background(), CreateInput{TenantID: testTenant, SubjectID: testSubject, Username: "u"})

	clk.t = clk.t.Add(9 * time.Hour) // past 8h absolute
	_, err := svc.Resolve(context.Background(), testTenant, iss.Token)
	if !errors.Is(err, ErrSessionExpired) {
		t.Fatalf("want ErrSessionExpired (absolute), got %v", err)
	}
}

func TestResolve_IdleExpiry(t *testing.T) {
	clk := &clock{t: time.Date(2026, 6, 8, 9, 0, 0, 0, time.UTC)}
	svc, _ := newSvc(t, baseConfig(), clk, nil)
	iss, _ := svc.Create(context.Background(), CreateInput{TenantID: testTenant, SubjectID: testSubject, Username: "u"})

	clk.t = clk.t.Add(31 * time.Minute) // past 30m idle, within 8h absolute
	_, err := svc.Resolve(context.Background(), testTenant, iss.Token)
	if !errors.Is(err, ErrSessionExpired) {
		t.Fatalf("want ErrSessionExpired (idle), got %v", err)
	}
}

func TestListActive(t *testing.T) {
	clk := &clock{t: time.Date(2026, 6, 8, 9, 0, 0, 0, time.UTC)}
	svc, _ := newSvc(t, baseConfig(), clk, nil)
	_, _ = svc.Create(context.Background(), CreateInput{TenantID: testTenant, SubjectID: testSubject, Username: "u"})
	_, _ = svc.Create(context.Background(), CreateInput{TenantID: testTenant, SubjectID: testSubject, Username: "u"})

	got, err := svc.ListActive(context.Background(), testTenant, testSubject)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("active = %d, want 2", len(got))
	}
}

func TestRevokeByID(t *testing.T) {
	clk := &clock{t: time.Date(2026, 6, 8, 9, 0, 0, 0, time.UTC)}
	sink := &capSink{}
	svc, store := newSvc(t, baseConfig(), clk, sink)
	iss, _ := svc.Create(context.Background(), CreateInput{TenantID: testTenant, SubjectID: testSubject, Username: "u"})

	if err := svc.RevokeByID(context.Background(), testTenant, iss.Session.ID); err != nil {
		t.Fatalf("revoke by id: %v", err)
	}
	if store.rows[iss.Session.ID].RevokedAt == nil {
		t.Fatal("session not revoked in store")
	}
	if sink.types[len(sink.types)-1] != EventRevoked {
		t.Fatalf("expected revoked event, got %v", sink.types)
	}

	// idempotent: second revoke is a no-op, no error, no extra event
	before := len(sink.types)
	if err := svc.RevokeByID(context.Background(), testTenant, iss.Session.ID); err != nil {
		t.Fatalf("second revoke: %v", err)
	}
	if len(sink.types) != before {
		t.Fatal("idempotent revoke must not emit a second event")
	}

	// unknown id: no-op, no error
	if err := svc.RevokeByID(context.Background(), testTenant, uuid.New()); err != nil {
		t.Fatalf("unknown revoke: %v", err)
	}
}
