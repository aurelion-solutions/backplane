// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package auth_passkey

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/google/uuid"
)

type fakeStore struct {
	rows []*StoredCredential
}

func (f *fakeStore) Create(_ context.Context, c *StoredCredential) error {
	if c.ID == uuid.Nil {
		c.ID = uuid.New()
	}
	f.rows = append(f.rows, c)
	return nil
}

func (f *fakeStore) ListBySubject(_ context.Context, _, subjectID uuid.UUID) ([]*StoredCredential, error) {
	var out []*StoredCredential
	for _, r := range f.rows {
		if r.SubjectID == subjectID {
			out = append(out, r)
		}
	}
	return out, nil
}

func (f *fakeStore) GetByCredentialID(_ context.Context, id []byte) (*StoredCredential, error) {
	for _, r := range f.rows {
		if bytes.Equal(r.CredentialID, id) {
			return r, nil
		}
	}
	return nil, errors.New("not found")
}

func (f *fakeStore) UpdateAfterLogin(_ context.Context, _ uuid.UUID, _ []byte, _ time.Time) error {
	return nil
}

func (f *fakeStore) Delete(_ context.Context, _, subjectID, id uuid.UUID) error {
	for i, r := range f.rows {
		if r.ID == id && r.SubjectID == subjectID {
			f.rows = append(f.rows[:i], f.rows[i+1:]...)
			return nil
		}
	}
	return ErrNotFound
}

type fakeUsers struct{}

func (fakeUsers) ByID(_ context.Context, tenantID, subjectID uuid.UUID) (*DirectoryUser, error) {
	return &DirectoryUser{ID: subjectID, TenantID: tenantID, Username: "alex", DisplayName: "Alex"}, nil
}

func newSvc(t *testing.T, store CredentialStore) *Service {
	t.Helper()
	wa, err := webauthn.New(&webauthn.Config{
		RPID:          "localhost",
		RPDisplayName: "Test",
		RPOrigins:     []string{"http://localhost:3004"},
	})
	if err != nil {
		t.Fatalf("webauthn config: %v", err)
	}
	return NewService(wa, store, fakeUsers{}, []byte("0123456789abcdef0123456789abcdef"))
}

func TestBeginRegistration_OptionsAndState(t *testing.T) {
	svc := newSvc(t, &fakeStore{})
	subj := Subject{ID: uuid.New(), TenantID: uuid.New(), Username: "alex", DisplayName: "Alex"}

	opts, state, err := svc.BeginRegistration(context.Background(), subj)
	if err != nil {
		t.Fatalf("BeginRegistration: %v", err)
	}
	for _, want := range []string{`"publicKey"`, `"challenge"`, `"rp"`} {
		if !strings.Contains(string(opts), want) {
			t.Errorf("options missing %q: %s", want, opts)
		}
	}

	// The state round-trips to the same challenge the browser was handed.
	sd, err := svc.openState(state)
	if err != nil {
		t.Fatalf("openState: %v", err)
	}
	if sd.Challenge == "" {
		t.Error("recovered session has no challenge")
	}
	if !strings.Contains(string(opts), sd.Challenge) {
		t.Error("options challenge and state challenge differ")
	}
}

func TestState_TamperRejected(t *testing.T) {
	svc := newSvc(t, &fakeStore{})
	_, state, err := svc.BeginLogin(context.Background())
	if err != nil {
		t.Fatalf("BeginLogin: %v", err)
	}
	if _, err := svc.openState(state); err != nil {
		t.Fatalf("openState(valid): %v", err)
	}
	for _, bad := range []string{state + "x", "garbage", strings.Replace(state, ".", ".A", 1)} {
		if _, err := svc.openState(bad); !errors.Is(err, ErrInvalidState) {
			t.Errorf("openState(%q tampered) = %v, want ErrInvalidState", bad, err)
		}
	}
}

func TestFinishRegistration_BadStateAndResponse(t *testing.T) {
	svc := newSvc(t, &fakeStore{})
	subj := Subject{ID: uuid.New(), TenantID: uuid.New(), Username: "alex"}

	if err := svc.FinishRegistration(context.Background(), subj, "not-a-state", []byte(`{}`), ""); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("bad state = %v, want ErrInvalidState", err)
	}

	// Valid state, garbage authenticator response → ceremony failure.
	_, state, err := svc.BeginRegistration(context.Background(), subj)
	if err != nil {
		t.Fatalf("BeginRegistration: %v", err)
	}
	if err := svc.FinishRegistration(context.Background(), subj, state, []byte(`{"bad":true}`), ""); !errors.Is(err, ErrCeremonyFailed) {
		t.Fatalf("garbage response = %v, want ErrCeremonyFailed", err)
	}
}

func TestListDeleteHasAny(t *testing.T) {
	store := &fakeStore{}
	svc := newSvc(t, store)
	tenant, subject := uuid.New(), uuid.New()

	if has, _ := svc.HasAny(context.Background(), tenant, subject); has {
		t.Fatal("HasAny = true with no passkeys")
	}

	id := uuid.New()
	store.rows = append(store.rows, &StoredCredential{
		ID: id, TenantID: tenant, SubjectID: subject,
		CredentialID: []byte("cred-1"), Credential: []byte(`{}`), Name: "YubiKey",
	})

	list, err := svc.List(context.Background(), tenant, subject)
	if err != nil || len(list) != 1 || list[0].Name != "YubiKey" {
		t.Fatalf("List = %+v, err=%v", list, err)
	}
	if has, _ := svc.HasAny(context.Background(), tenant, subject); !has {
		t.Fatal("HasAny = false after adding one")
	}

	if err := svc.Delete(context.Background(), tenant, subject, id); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if err := svc.Delete(context.Background(), tenant, subject, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete(twice) = %v, want ErrNotFound", err)
	}
}
