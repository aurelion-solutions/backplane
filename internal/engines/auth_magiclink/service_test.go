// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package auth_magiclink

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

type memUsers struct{ byEmail map[string]*Subject }

func (m memUsers) ByEmail(_ context.Context, _ uuid.UUID, email string) (*Subject, error) {
	return m.byEmail[strings.ToLower(email)], nil // nil when absent — no enumeration
}

type memTokens struct{ m map[string]*StoredToken }

func (t memTokens) Save(_ context.Context, s *StoredToken) error {
	t.m[s.TokenHash] = s
	return nil
}
func (t memTokens) Consume(_ context.Context, _ uuid.UUID, hash string) (*StoredToken, error) {
	s, ok := t.m[hash]
	if !ok {
		return nil, errors.New("not found")
	}
	delete(t.m, hash)
	return s, nil
}

type capturingDelivery struct{ link string }

func (d *capturingDelivery) Send(_ context.Context, _, link string) error {
	d.link = link
	return nil
}

func tokenFromLink(link string) string {
	i := strings.Index(link, "token=")
	if i < 0 {
		return ""
	}
	return link[i+len("token="):]
}

func newSvc(t *testing.T) (*Service, *memTokens, *capturingDelivery) {
	t.Helper()
	users := memUsers{byEmail: map[string]*Subject{
		"alex@example.com": {ID: uuid.New(), TenantID: uuid.New(), Username: "alex", Email: "alex@example.com"},
	}}
	tokens := &memTokens{m: map[string]*StoredToken{}}
	del := &capturingDelivery{}
	return NewService(users, tokens, del, "http://localhost:4110/login/magic", time.Minute), tokens, del
}

func TestStartVerifyRoundtrip(t *testing.T) {
	svc, _, del := newSvc(t)
	tenant := uuid.New()

	if err := svc.Start(context.Background(), tenant, "alex@example.com", ""); err != nil {
		t.Fatalf("start: %v", err)
	}
	if !strings.HasPrefix(del.link, "http://localhost:4110/login/magic?token=") {
		t.Fatalf("bad link: %q", del.link)
	}
	sub, err := svc.Verify(context.Background(), tenant, tokenFromLink(del.link))
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if sub.Username != "alex" {
		t.Errorf("subject = %q, want alex", sub.Username)
	}
}

func TestStart_NoEnumeration(t *testing.T) {
	svc, _, del := newSvc(t)
	// Unknown email → success-shaped, but nothing sent.
	if err := svc.Start(context.Background(), uuid.New(), "ghost@example.com", ""); err != nil {
		t.Fatalf("start should not error for unknown email: %v", err)
	}
	if del.link != "" {
		t.Error("a link was sent for an unknown address")
	}
}

func TestVerify_SingleUse(t *testing.T) {
	svc, _, del := newSvc(t)
	tenant := uuid.New()
	_ = svc.Start(context.Background(), tenant, "alex@example.com", "")
	tok := tokenFromLink(del.link)
	if _, err := svc.Verify(context.Background(), tenant, tok); err != nil {
		t.Fatalf("first verify: %v", err)
	}
	if _, err := svc.Verify(context.Background(), tenant, tok); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("replay err = %v, want ErrInvalidToken", err)
	}
}

func TestVerify_Expired(t *testing.T) {
	svc, _, del := newSvc(t)
	tenant := uuid.New()
	_ = svc.Start(context.Background(), tenant, "alex@example.com", "")
	tok := tokenFromLink(del.link)
	svc.now = func() time.Time { return time.Now().Add(2 * time.Minute) }
	if _, err := svc.Verify(context.Background(), tenant, tok); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("expired err = %v, want ErrInvalidToken", err)
	}
}

func TestTheLinkGoesOnOnlyToAPathOfTheSignInUI(t *testing.T) {
	for returnTo, want := range map[string]string{
		"/authorize?client_id=mint": "/authorize?client_id=mint",
		"https://evil.example/":     "",
		"//evil.example/":           "",
		"/\\evil.example/":          "",
		"":                          "",
	} {
		svc, _, del := newSvc(t)
		if err := svc.Start(context.Background(), uuid.New(), "alex@example.com", returnTo); err != nil {
			t.Fatal(err)
		}
		u, err := url.Parse(del.link)
		if err != nil {
			t.Fatal(err)
		}
		if got := u.Query().Get("return_to"); got != want {
			t.Errorf("return_to of %q = %q, want %q", returnTo, got, want)
		}
	}
}
