// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package auth_password

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	"golang.org/x/crypto/pbkdf2"
)

// keycloakHash builds a hash string in the format the keycloak importer provider produces:
// "pbkdf2-sha256$<iter>$<salt_b64>$<value_b64>", using Keycloak's PBKDF2.
func keycloakHash(password string, iter int) string {
	salt := []byte("0123456789abcdef")
	dk := pbkdf2.Key([]byte(password), salt, iter, 64, sha256.New) // 512-bit derived key
	return fmt.Sprintf("pbkdf2-sha256$%d$%s$%s", iter,
		base64.StdEncoding.EncodeToString(salt),
		base64.StdEncoding.EncodeToString(dk))
}

func TestVerifyPassword_PBKDF2(t *testing.T) {
	h := keycloakHash("hunter2", 27500)

	ok, needsRehash := verifyPassword(h, "hunter2")
	if !ok {
		t.Fatal("correct password did not verify against PBKDF2 hash")
	}
	if !needsRehash {
		t.Error("a verified PBKDF2 hash should be flagged for rehash")
	}
	if ok, _ := verifyPassword(h, "wrong"); ok {
		t.Error("wrong password verified against PBKDF2 hash")
	}
}

func TestVerifyPassword_PBKDF2DerivedKeyLengthAgnostic(t *testing.T) {
	// A 32-byte derived key (some Keycloak configs) must also verify — the
	// length is taken from the stored value, not assumed.
	salt := []byte("saltsaltsaltsalt")
	dk := pbkdf2.Key([]byte("pw"), salt, 1000, 32, sha256.New)
	h := fmt.Sprintf("pbkdf2-sha256$1000$%s$%s",
		base64.StdEncoding.EncodeToString(salt),
		base64.StdEncoding.EncodeToString(dk))
	if ok, _ := verifyPassword(h, "pw"); !ok {
		t.Error("32-byte derived key did not verify")
	}
}

func TestVerifyPassword_Bcrypt(t *testing.T) {
	h, _ := HashPassword("s3cret")
	ok, needsRehash := verifyPassword(h, "s3cret")
	if !ok {
		t.Fatal("bcrypt verify failed")
	}
	if needsRehash {
		t.Error("bcrypt should not need a rehash")
	}
	if ok, _ := verifyPassword(h, "nope"); ok {
		t.Error("wrong password verified against bcrypt")
	}
}

type fakeRehasher struct {
	called bool
	hash   string
}

func (r *fakeRehasher) UpgradeHash(_ context.Context, _ uuid.UUID, newHash string) error {
	r.called = true
	r.hash = newHash
	return nil
}

func TestAuthenticate_LazyRehashOnPBKDF2Login(t *testing.T) {
	tenant := uuid.New()
	user := &User{
		ID:           uuid.New(),
		TenantID:     tenant,
		Username:     "carol",
		PasswordHash: keycloakHash("kc-pass", 27500),
		Status:       StatusActive,
	}
	reh := &fakeRehasher{}
	svc := NewService(fakeStore{u: user}, reh, nil)

	sub, err := svc.Authenticate(context.Background(), Request{
		TenantID: tenant, Username: "carol", Password: "kc-pass",
	})
	if err != nil {
		t.Fatalf("authenticate: %v", err)
	}
	if sub.Username != "carol" {
		t.Errorf("subject = %q", sub.Username)
	}
	// The PBKDF2 login should have triggered a bcrypt re-hash.
	if !reh.called {
		t.Fatal("rehash not triggered on PBKDF2 login")
	}
	if !strings.HasPrefix(reh.hash, "$2") {
		t.Errorf("rehash stored %q, want a bcrypt hash", reh.hash)
	}
	if bcrypt.CompareHashAndPassword([]byte(reh.hash), []byte("kc-pass")) != nil {
		t.Error("re-hashed bcrypt does not verify the password")
	}
}

func TestAuthenticate_NoRehashOnBcrypt(t *testing.T) {
	tenant := uuid.New()
	reh := &fakeRehasher{}
	svc := NewService(fakeStore{u: demoUser(t, tenant, StatusActive)}, reh, nil)
	if _, err := svc.Authenticate(context.Background(), Request{
		TenantID: tenant, Username: "alex", Password: "s3cret",
	}); err != nil {
		t.Fatalf("authenticate: %v", err)
	}
	if reh.called {
		t.Error("bcrypt login should not trigger a rehash")
	}
}
