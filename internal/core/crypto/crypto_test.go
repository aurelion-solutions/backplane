// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package crypto

import (
	"errors"
	"testing"
)

func newTestCipher(t *testing.T) *Cipher {
	t.Helper()
	key, err := NewEphemeralKey()
	if err != nil {
		t.Fatalf("key: %v", err)
	}
	c, err := NewCipher(key)
	if err != nil {
		t.Fatalf("cipher: %v", err)
	}
	return c
}

func TestSealOpenRoundtrip(t *testing.T) {
	c := newTestCipher(t)
	secret := "JBSWY3DPEHPK3PXP" // a base32 TOTP secret
	blob, err := c.Seal(secret)
	if err != nil {
		t.Fatalf("seal: %v", err)
	}
	if blob == secret {
		t.Fatal("ciphertext equals plaintext")
	}
	got, err := c.Open(blob)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if got != secret {
		t.Errorf("open = %q, want %q", got, secret)
	}
}

func TestSealNondeterministic(t *testing.T) {
	c := newTestCipher(t)
	a, _ := c.Seal("same")
	b, _ := c.Seal("same")
	if a == b {
		t.Error("two seals of the same plaintext are identical (nonce reuse?)")
	}
}

func TestOpenWrongKeyFails(t *testing.T) {
	a := newTestCipher(t)
	b := newTestCipher(t)
	blob, _ := a.Seal("secret")
	if _, err := b.Open(blob); !errors.Is(err, ErrDecrypt) {
		t.Errorf("err = %v, want ErrDecrypt", err)
	}
}

func TestOpenTamperedFails(t *testing.T) {
	c := newTestCipher(t)
	blob, _ := c.Seal("secret")
	tampered := blob[:len(blob)-2] + "AA"
	if _, err := c.Open(tampered); !errors.Is(err, ErrDecrypt) {
		t.Errorf("err = %v, want ErrDecrypt", err)
	}
}

func TestNewCipherRejectsBadKey(t *testing.T) {
	if _, err := NewCipher([]byte("short")); err == nil {
		t.Error("expected error for non-32-byte key")
	}
}
