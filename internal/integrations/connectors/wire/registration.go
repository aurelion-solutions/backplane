// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package wire

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// registrationPrefix names the format of a registration string.
const registrationPrefix = "au_v1"

var namePattern = regexp.MustCompile(`^[a-z0-9]+([.-][a-z0-9]+)*$`)

// Errors of a registration. None of them carries the string: it holds
// the secret.
var (
	ErrBadName         = errors.New("wire: connector name must be lower-case letters, digits, dots and dashes")
	ErrBadCenterKey    = errors.New("wire: backplane signing key must be 32 bytes")
	ErrBadRegistration = errors.New("wire: not a registration string")
)

// ValidName reports whether name can be a connector's: its queue and its
// routing key.
func ValidName(name string) bool {
	return len(name) <= 255 && namePattern.MatchString(name)
}

// Registration is what an admin gets when registering a connector by
// name. Text is shown once and goes into the connector's settings; Keys
// is what the backplane stores. The secret itself is not kept.
type Registration struct {
	Name string
	Text string
	Keys ConnectorKeys
}

// NewRegistration makes a fresh secret for name and the string that
// carries it together with the backplane's public signing key.
func NewRegistration(name string, center ed25519.PublicKey) (Registration, error) {
	secret := make([]byte, SecretSize)
	if _, err := rand.Read(secret); err != nil {
		return Registration{}, fmt.Errorf("wire: generate secret: %w", err)
	}
	return registrationFrom(name, secret, center)
}

func registrationFrom(name string, secret []byte, center ed25519.PublicKey) (Registration, error) {
	if !ValidName(name) {
		return Registration{}, ErrBadName
	}
	if len(center) != ed25519.PublicKeySize {
		return Registration{}, ErrBadCenterKey
	}
	keys, err := DeriveConnectorKeys(secret)
	if err != nil {
		return Registration{}, err
	}
	text := strings.Join([]string{
		registrationPrefix,
		name,
		base64.RawURLEncoding.EncodeToString(secret),
		base64.RawURLEncoding.EncodeToString(center),
	}, ":")
	return Registration{Name: name, Text: text, Keys: keys}, nil
}

// ParsedRegistration is a registration string taken apart, as a
// connector reads it.
type ParsedRegistration struct {
	Name   string
	Secret []byte
	Center ed25519.PublicKey
}

// ParseRegistration reads a registration string. Every failure is
// ErrBadRegistration with the part at fault, never the string.
func ParseRegistration(text string) (ParsedRegistration, error) {
	parts := strings.Split(text, ":")
	if len(parts) != 4 || parts[0] != registrationPrefix {
		return ParsedRegistration{}, fmt.Errorf("%w: want %s:<name>:<secret>:<key>", ErrBadRegistration, registrationPrefix)
	}
	if !ValidName(parts[1]) {
		return ParsedRegistration{}, fmt.Errorf("%w: name", ErrBadRegistration)
	}
	secret, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || len(secret) != SecretSize {
		return ParsedRegistration{}, fmt.Errorf("%w: secret", ErrBadRegistration)
	}
	center, err := base64.RawURLEncoding.DecodeString(parts[3])
	if err != nil || len(center) != ed25519.PublicKeySize {
		return ParsedRegistration{}, fmt.Errorf("%w: key", ErrBadRegistration)
	}
	return ParsedRegistration{Name: parts[1], Secret: secret, Center: center}, nil
}
