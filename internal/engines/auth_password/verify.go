// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package auth_password

import (
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/base64"
	"hash"
	"strconv"
	"strings"

	"golang.org/x/crypto/bcrypt"
	"golang.org/x/crypto/pbkdf2"
)

// Stored-hash formats verifyPassword understands:
//
//   - bcrypt — the native format, self-describing ("$2a$…"). New and
//     re-hashed passwords are always bcrypt.
//   - Keycloak PBKDF2 — imported from a realm export, encoded as
//     "pbkdf2-<algo>$<iterations>$<salt_b64>$<value_b64>" (algo:
//     sha256 | sha512 | "" for sha1). Verified once, then upgraded to
//     bcrypt on the next successful login (lazy migration).
//
// The PBKDF2 derived-key length is taken from the decoded value's length, so
// we never have to guess Keycloak's internal key size.

// verifyPassword reports whether password matches stored, and whether the
// stored hash is a legacy format that should be re-hashed to bcrypt after a
// successful verify (lazy migration).
func verifyPassword(stored, password string) (ok, needsRehash bool) {
	switch {
	case strings.HasPrefix(stored, "$2"):
		return bcrypt.CompareHashAndPassword([]byte(stored), []byte(password)) == nil, false
	case strings.HasPrefix(stored, "pbkdf2"):
		match := verifyPBKDF2(stored, password)
		return match, match // a verified legacy hash is upgraded
	default:
		return false, false
	}
}

// verifyPBKDF2 checks a Keycloak-style PBKDF2 hash.
func verifyPBKDF2(stored, password string) bool {
	parts := strings.Split(stored, "$")
	if len(parts) != 4 {
		return false
	}
	prf, ok := pbkdf2PRF(parts[0])
	if !ok {
		return false
	}
	iter, err := strconv.Atoi(parts[1])
	if err != nil || iter <= 0 {
		return false
	}
	salt, err := base64.StdEncoding.DecodeString(parts[2])
	if err != nil {
		return false
	}
	expected, err := base64.StdEncoding.DecodeString(parts[3])
	if err != nil || len(expected) == 0 {
		return false
	}
	got := pbkdf2.Key([]byte(password), salt, iter, len(expected), prf)
	return subtle.ConstantTimeCompare(got, expected) == 1
}

// pbkdf2PRF maps the format's algo prefix to a hash constructor.
func pbkdf2PRF(prefix string) (func() hash.Hash, bool) {
	switch prefix {
	case "pbkdf2-sha256":
		return sha256.New, true
	case "pbkdf2-sha512":
		return sha512.New, true
	case "pbkdf2", "pbkdf2-sha1":
		return sha1.New, true
	default:
		return nil, false
	}
}
