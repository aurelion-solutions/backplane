// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package mail

import (
	"context"
	"errors"
	"testing"
)

// registerAll wires every shipped backend, mirroring the composition root.
func registerAll(f *Factory) {
	RegisterFile(f)
	RegisterSMTP(f)
	RegisterResend(f)
	RegisterPostmark(f)
	RegisterSES(f)
	RegisterSendGrid(f)
	RegisterMailgun(f)
}

// testCfg is a minimally-valid profile Config for construction.
var testCfg = Config{
	From: Address{Email: "no-reply@example.com"},
	SMTP: SMTPConfig{Host: "localhost", Port: 25},
}

func TestFactoryGetByName(t *testing.T) {
	f := NewFactory()
	registerAll(f)

	for _, name := range []string{"file", "smtp", "resend", "postmark", "ses", "sendgrid", "mailgun"} {
		s, err := f.Get(name, testCfg)
		if err != nil {
			t.Fatalf("Get(%q): unexpected error: %v", name, err)
		}
		if s == nil {
			t.Fatalf("Get(%q): nil sender", name)
		}
	}
}

func TestFactoryUnknownProvider(t *testing.T) {
	f := NewFactory()
	registerAll(f)

	if _, err := f.Get("mandrill", testCfg); err == nil {
		t.Fatal("expected error for unregistered provider, got nil")
	}
}

func TestFactoryNamesSorted(t *testing.T) {
	f := NewFactory()
	registerAll(f)

	got := f.Names()
	want := []string{"file", "mailgun", "postmark", "resend", "sendgrid", "ses", "smtp"}
	if len(got) != len(want) {
		t.Fatalf("Names() = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("Names() = %v, want %v", got, want)
		}
	}
}

func TestStubProvidersNotImplemented(t *testing.T) {
	f := NewFactory()
	registerAll(f)

	for _, name := range []string{"resend", "postmark", "ses", "sendgrid", "mailgun"} {
		s, err := f.Get(name, testCfg)
		if err != nil {
			t.Fatalf("Get(%q): %v", name, err)
		}
		err = s.Send(context.Background(), Message{
			From: Address{Email: "no-reply@example.com"},
			To:   []Address{{Email: "user@example.com"}},
			Text: "hi",
		})
		if !errors.Is(err, ErrNotImplemented) {
			t.Fatalf("%s.Send err = %v, want ErrNotImplemented", name, err)
		}
	}
}
