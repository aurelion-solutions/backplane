// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Package mail delivers transactional email through pluggable backends —
// a local file (dev), plain SMTP, and the hosted transactional APIs
// (Resend, Postmark, Amazon SES, SendGrid, Mailgun). One package holds
// the contract, the Factory registry, and one file per backend, in the
// same shape as platform/siem, platform/storage, platform/secretmanagers.
//
// Callers depend only on Sender; the composition root picks the backend
// by name from settings and the consumer (e.g. the magic-link delivery
// adapter) never learns which provider sent the message.
package mail

import (
	"context"
	"errors"
	"fmt"
	netmail "net/mail"
	"strings"
)

// ErrNotImplemented is returned by stub providers whose backend
// integration has not been written yet. Callers may distinguish
// "registered but unfinished" from a transport error via errors.Is.
var ErrNotImplemented = errors.New("mail: provider not implemented")

// ErrInvalidMessage is returned by Validate (and every Sender before
// transport) when a Message is missing a recipient, a sender, or a body.
var ErrInvalidMessage = errors.New("mail: invalid message")

// Address is one mailbox — an email plus an optional display name.
type Address struct {
	Name  string
	Email string
}

// String renders the address in RFC 5322 form, encoding a non-ASCII
// display name as a MIME word. Delegates to net/mail so the quoting and
// encoding rules are the standard library's, not ours.
func (a Address) String() string {
	return (&netmail.Address{Name: a.Name, Address: a.Email}).String()
}

// Message is one transactional email. At least one of Text / HTML must be
// set; when both are present the message goes out as multipart/alternative.
type Message struct {
	From    Address
	To      []Address
	Subject string
	Text    string // plain-text body
	HTML    string // optional HTML body
}

// Validate reports whether the message has the minimum a backend needs:
// a recipient, a sender address, and a non-empty body.
func (m Message) Validate() error {
	if len(m.To) == 0 {
		return fmt.Errorf("%w: no recipient", ErrInvalidMessage)
	}
	for _, a := range m.To {
		if strings.TrimSpace(a.Email) == "" {
			return fmt.Errorf("%w: recipient with empty address", ErrInvalidMessage)
		}
	}
	if strings.TrimSpace(m.From.Email) == "" {
		return fmt.Errorf("%w: empty sender address", ErrInvalidMessage)
	}
	if strings.TrimSpace(m.Text) == "" && strings.TrimSpace(m.HTML) == "" {
		return fmt.Errorf("%w: empty body", ErrInvalidMessage)
	}
	return nil
}

// Config is the per-profile input a backend is constructed from. One
// struct carries every backend's coordinates; each constructor reads only
// the fields it needs (mirrors platform/llm's Config passed to Get). The
// composition root resolves the active profile and hands its Config to
// Factory.Get.
type Config struct {
	// From is the sender applied to every message that leaves From unset.
	From Address
	// OutboxDir configures the "file" backend ("" → DefaultOutboxDir).
	OutboxDir string
	// SMTP configures the "smtp" backend.
	SMTP SMTPConfig
	// APIKey authenticates the hosted-API backends (resend / postmark / …).
	APIKey string
}

// Sender delivers a Message through one backend. Implementations must be
// safe for concurrent use.
type Sender interface {
	Send(ctx context.Context, msg Message) error
}
