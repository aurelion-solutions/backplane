// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package mail

import (
	"context"
	"net/smtp"
	"strings"
	"testing"
	"time"
)

// newTestSMTP returns a sender whose transport is captured in memory and
// whose timestamp / boundary are fixed, so the wire bytes are deterministic.
func newTestSMTP(cfg SMTPConfig, from Address, capture *struct {
	addr  string
	auth  smtp.Auth
	from  string
	to    []string
	raw   []byte
	calls int
}) *SMTPSender {
	s := NewSMTPSender(cfg, from)
	s.now = func() time.Time { return fixedTime }
	s.newBoundary = func() string { return "BOUND" }
	s.send = func(addr string, a smtp.Auth, from string, to []string, msg []byte) error {
		capture.addr, capture.auth, capture.from, capture.to, capture.raw = addr, a, from, to, msg
		capture.calls++
		return nil
	}
	return s
}

func TestSMTPSendBuildsEnvelopeAndBody(t *testing.T) {
	var got struct {
		addr  string
		auth  smtp.Auth
		from  string
		to    []string
		raw   []byte
		calls int
	}
	s := newTestSMTP(SMTPConfig{
		Host:     "smtp.example.com",
		Port:     587,
		Username: "apikey",
		Password: "secret",
	}, Address{Name: "Glyph", Email: "no-reply@glyph.example"}, &got)

	err := s.Send(context.Background(), Message{
		To:      []Address{{Email: "alex@example.com"}},
		Subject: "Your sign-in link",
		Text:    "https://glyph.example/magic?token=abc",
	})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	if got.calls != 1 {
		t.Fatalf("transport called %d times, want 1", got.calls)
	}
	if got.addr != "smtp.example.com:587" {
		t.Errorf("addr = %q", got.addr)
	}
	if got.from != "no-reply@glyph.example" {
		t.Errorf("envelope from = %q (should be the bare address)", got.from)
	}
	if len(got.to) != 1 || got.to[0] != "alex@example.com" {
		t.Errorf("envelope to = %v (should be bare addresses)", got.to)
	}
	if got.auth == nil {
		t.Error("auth should be set when a username is configured")
	}
	raw := string(got.raw)
	if !strings.Contains(raw, "Subject: Your sign-in link") {
		t.Errorf("missing subject header:\n%s", raw)
	}
	if !strings.Contains(raw, "token=3Dabc") {
		t.Errorf("missing quoted-printable body:\n%s", raw)
	}
}

func TestSMTPFillsDefaultFrom(t *testing.T) {
	var got struct {
		addr  string
		auth  smtp.Auth
		from  string
		to    []string
		raw   []byte
		calls int
	}
	s := newTestSMTP(SMTPConfig{
		Host: "localhost",
		Port: 25,
	}, Address{Email: "default@glyph.example"}, &got)

	// Message leaves From empty → the configured default is used.
	if err := s.Send(context.Background(), Message{
		To:   []Address{{Email: "u@example.com"}},
		Text: "x",
	}); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if got.from != "default@glyph.example" {
		t.Errorf("from = %q, want the configured default", got.from)
	}
	if got.auth != nil {
		t.Error("auth should be nil for an unauthenticated relay")
	}
}

func TestSMTPRejectsInvalidMessage(t *testing.T) {
	var got struct {
		addr  string
		auth  smtp.Auth
		from  string
		to    []string
		raw   []byte
		calls int
	}
	s := newTestSMTP(SMTPConfig{Host: "localhost", Port: 25}, Address{}, &got)

	// No From anywhere and no recipient → must fail before transport.
	if err := s.Send(context.Background(), Message{Text: "x"}); err == nil {
		t.Fatal("expected validation error, got nil")
	}
	if got.calls != 0 {
		t.Errorf("transport should not be called on invalid message (calls=%d)", got.calls)
	}
}
