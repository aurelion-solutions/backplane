// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package wire

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/gowebpki/jcs"
)

// Version is the protocol's; a message of another version is dropped.
const Version = 2

// Center is the backplane's name in an envelope's from and to. The
// protocol fixes the word.
const Center = "dashboard"

// The types of message.
const (
	TypeHeartbeat = "heartbeat"
	TypeTask      = "task"
	TypeTaken     = "taken"
	TypeResult    = "result"
	TypeFetch     = "fetch"
	TypePackage   = "package"
	// TypeFiles is an agent's own message: what changed in the files it watches.
	TypeFiles = "files"
)

// MaxSkew is how far a message's time may be from the receiver's clock.
const MaxSkew = 5 * time.Minute

// ErrUntrusted is a message that must not be acted on: another version,
// a bad signature, not from or for whom it should be, or sent too long
// ago or too far ahead.
var ErrUntrusted = errors.New("wire: untrusted message")

// Envelope is every message. Only Body differs by type.
type Envelope struct {
	Protocol      int             `json:"protocol"`
	Type          string          `json:"type"`
	ID            string          `json:"id"`
	CorrelationID string          `json:"correlationId"`
	CausationID   *string         `json:"causationId"`
	From          string          `json:"from"`
	To            string          `json:"to"`
	At            time.Time       `json:"at"`
	Body          json.RawMessage `json:"body"`
	Signature     string          `json:"signature,omitempty"`
}

// NewID is a message id: a UUIDv7, unique and sorted by time.
func NewID() string { return uuid.Must(uuid.NewV7()).String() }

// Sign stamps the protocol version, signs the envelope with key and
// returns the bytes to publish. At is cut to milliseconds, as the
// protocol writes times.
func Sign(e Envelope, key ed25519.PrivateKey) ([]byte, error) {
	if len(key) != ed25519.PrivateKeySize {
		return nil, errors.New("wire: signing key must be an Ed25519 private key")
	}
	e.Protocol = Version
	e.Signature = ""
	e.At = e.At.UTC().Truncate(time.Millisecond)
	raw, err := json.Marshal(e)
	if err != nil {
		return nil, fmt.Errorf("wire: encode envelope: %w", err)
	}
	payload, err := signedBytes(raw)
	if err != nil {
		return nil, err
	}
	e.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(key, payload))
	out, err := json.Marshal(e)
	if err != nil {
		return nil, fmt.Errorf("wire: encode envelope: %w", err)
	}
	return out, nil
}

// Read checks a received message — its version, that it is from `from`
// to `to`, its time against now, and its signature against key — and
// returns the envelope. Every failure is ErrUntrusted.
func Read(raw []byte, from, to string, key ed25519.PublicKey, now time.Time) (Envelope, error) {
	e, err := ReadLate(raw, from, to, key)
	if err != nil {
		return Envelope{}, err
	}
	if e.At.Sub(now).Abs() > MaxSkew {
		return Envelope{}, fmt.Errorf("%w: sent at %s", ErrUntrusted, e.At.UTC().Format(time.RFC3339))
	}
	return e, nil
}

// ReadLate is Read without the clock: for a message that is worth
// keeping however long it waited in its queue — an answer to a task.
// The receiver must tell a replay by other means: the message's id and
// the task it answers.
func ReadLate(raw []byte, from, to string, key ed25519.PublicKey) (Envelope, error) {
	var e Envelope
	if err := json.Unmarshal(raw, &e); err != nil {
		return Envelope{}, fmt.Errorf("%w: not an envelope", ErrUntrusted)
	}
	switch {
	case e.Protocol != Version:
		return Envelope{}, fmt.Errorf("%w: protocol %d", ErrUntrusted, e.Protocol)
	case e.From != from || e.To != to:
		return Envelope{}, fmt.Errorf("%w: from %q to %q", ErrUntrusted, e.From, e.To)
	case len(key) != ed25519.PublicKeySize:
		return Envelope{}, fmt.Errorf("%w: no key for %q", ErrUntrusted, from)
	}
	signature, err := base64.StdEncoding.DecodeString(e.Signature)
	if err != nil {
		return Envelope{}, fmt.Errorf("%w: signature is not base64", ErrUntrusted)
	}
	payload, err := signedBytes(raw)
	if err != nil {
		return Envelope{}, fmt.Errorf("%w: %v", ErrUntrusted, err)
	}
	if !ed25519.Verify(key, payload, signature) {
		return Envelope{}, fmt.Errorf("%w: signature does not check", ErrUntrusted)
	}
	return e, nil
}

// signedBytes is what a signature covers: the message as received, less
// its signature, as RFC 8785 canonical JSON — so both sides sign the
// same bytes whatever their JSON writer does.
func signedBytes(raw []byte) ([]byte, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, fmt.Errorf("wire: not a JSON object: %w", err)
	}
	delete(fields, "signature")
	bare, err := json.Marshal(fields)
	if err != nil {
		return nil, fmt.Errorf("wire: re-encode: %w", err)
	}
	out, err := jcs.Transform(bare)
	if err != nil {
		return nil, fmt.Errorf("wire: canonicalise: %w", err)
	}
	return out, nil
}
