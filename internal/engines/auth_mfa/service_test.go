// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package auth_mfa

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pquerna/otp/totp"

	"github.com/aurelion-solutions/backplane/internal/core/crypto"
)

// memStore is an in-memory FactorStore keyed by (tenant, subject).
type memStore struct{ m map[string]*StoredFactor }

func newMemStore() *memStore { return &memStore{m: map[string]*StoredFactor{}} }

func key(t, s uuid.UUID) string { return t.String() + "/" + s.String() }

func (ms *memStore) Upsert(_ context.Context, f *StoredFactor) error {
	if f.ID == uuid.Nil {
		f.ID = uuid.New()
	}
	cp := *f
	ms.m[key(f.TenantID, f.SubjectID)] = &cp
	return nil
}
func (ms *memStore) GetBySubject(_ context.Context, t, s uuid.UUID) (*StoredFactor, error) {
	if f, ok := ms.m[key(t, s)]; ok {
		return f, nil
	}
	return nil, ErrNoFactor
}
func (ms *memStore) GetActive(_ context.Context, t, s uuid.UUID) (*StoredFactor, error) {
	if f, ok := ms.m[key(t, s)]; ok && f.Status == StatusActive {
		return f, nil
	}
	return nil, ErrNoFactor
}
func (ms *memStore) Activate(_ context.Context, id uuid.UUID, at time.Time) error {
	for _, f := range ms.m {
		if f.ID == id {
			f.Status = StatusActive
			f.ConfirmedAt = &at
		}
	}
	return nil
}
func (ms *memStore) TouchLastUsed(_ context.Context, _ uuid.UUID, _ time.Time) error { return nil }
func (ms *memStore) Delete(_ context.Context, t, s uuid.UUID) error {
	delete(ms.m, key(t, s))
	return nil
}

func newTestService(t *testing.T) *Service {
	t.Helper()
	k, err := crypto.NewEphemeralKey()
	if err != nil {
		t.Fatalf("key: %v", err)
	}
	svc, err := NewService(newMemStore(), k, "Aurelion Glyph")
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	return svc
}

func code(t *testing.T, secret string) string {
	t.Helper()
	c, err := totp.GenerateCode(secret, time.Now())
	if err != nil {
		t.Fatalf("GenerateCode: %v", err)
	}
	return c
}

func TestEnrollConfirmVerifyRoundtrip(t *testing.T) {
	ctx := context.Background()
	svc := newTestService(t)
	tenant, subject := uuid.New(), uuid.New()

	// Before enrol: no active factor.
	if has, _ := svc.HasActive(ctx, tenant, subject); has {
		t.Fatal("HasActive true before enrol")
	}

	enroll, err := svc.BeginEnroll(ctx, tenant, subject, "alex.rivera")
	if err != nil {
		t.Fatalf("BeginEnroll: %v", err)
	}
	if enroll.Secret == "" || enroll.OtpauthURL == "" {
		t.Fatalf("empty enroll result: %+v", enroll)
	}

	// Still not active until confirmed.
	if has, _ := svc.HasActive(ctx, tenant, subject); has {
		t.Fatal("HasActive true before confirm")
	}

	if err := svc.ConfirmEnroll(ctx, tenant, subject, code(t, enroll.Secret)); err != nil {
		t.Fatalf("ConfirmEnroll: %v", err)
	}
	if has, _ := svc.HasActive(ctx, tenant, subject); !has {
		t.Fatal("HasActive false after confirm")
	}

	// Login verify with a fresh code.
	if err := svc.Verify(ctx, tenant, subject, code(t, enroll.Secret)); err != nil {
		t.Fatalf("Verify: %v", err)
	}
}

func TestConfirmRejectsWrongCode(t *testing.T) {
	ctx := context.Background()
	svc := newTestService(t)
	tenant, subject := uuid.New(), uuid.New()
	if _, err := svc.BeginEnroll(ctx, tenant, subject, "u"); err != nil {
		t.Fatalf("enroll: %v", err)
	}
	if err := svc.ConfirmEnroll(ctx, tenant, subject, "000000"); !errors.Is(err, ErrInvalidCode) {
		t.Errorf("err = %v, want ErrInvalidCode", err)
	}
}

func TestVerifyRejectsWrongCode(t *testing.T) {
	ctx := context.Background()
	svc := newTestService(t)
	tenant, subject := uuid.New(), uuid.New()
	enroll, _ := svc.BeginEnroll(ctx, tenant, subject, "u")
	_ = svc.ConfirmEnroll(ctx, tenant, subject, code(t, enroll.Secret))
	if err := svc.Verify(ctx, tenant, subject, "000000"); !errors.Is(err, ErrInvalidCode) {
		t.Errorf("err = %v, want ErrInvalidCode", err)
	}
}

func TestVerifyNoFactor(t *testing.T) {
	svc := newTestService(t)
	if err := svc.Verify(context.Background(), uuid.New(), uuid.New(), "123456"); !errors.Is(err, ErrNoFactor) {
		t.Errorf("err = %v, want ErrNoFactor", err)
	}
}

func TestPendingTokenRoundtrip(t *testing.T) {
	svc := newTestService(t)
	want := PendingClaims{TenantID: uuid.New(), SubjectID: uuid.New(), Username: "alex.rivera"}
	got, err := svc.VerifyPendingToken(svc.IssuePendingToken(want))
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestPendingTokenTampered(t *testing.T) {
	svc := newTestService(t)
	tok := svc.IssuePendingToken(PendingClaims{TenantID: uuid.New(), SubjectID: uuid.New()})
	if _, err := svc.VerifyPendingToken(tok + "x"); !errors.Is(err, ErrInvalidPending) {
		t.Errorf("err = %v, want ErrInvalidPending", err)
	}
}

func TestPendingTokenExpired(t *testing.T) {
	svc := newTestService(t)
	tok := svc.IssuePendingToken(PendingClaims{TenantID: uuid.New(), SubjectID: uuid.New()})
	svc.now = func() time.Time { return time.Now().Add(pendingTTL + time.Minute) }
	if _, err := svc.VerifyPendingToken(tok); !errors.Is(err, ErrInvalidPending) {
		t.Errorf("err = %v, want ErrInvalidPending", err)
	}
}
