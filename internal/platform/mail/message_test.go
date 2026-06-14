// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package mail

import (
	"errors"
	"strings"
	"testing"
	"time"
)

var fixedTime = time.Date(2026, 6, 9, 10, 30, 0, 0, time.UTC)

func TestValidate(t *testing.T) {
	good := Message{
		From: Address{Email: "no-reply@example.com"},
		To:   []Address{{Email: "user@example.com"}},
		Text: "body",
	}
	if err := good.Validate(); err != nil {
		t.Fatalf("good message: %v", err)
	}

	cases := map[string]Message{
		"no recipient":    {From: Address{Email: "a@b.com"}, Text: "x"},
		"empty sender":    {To: []Address{{Email: "u@b.com"}}, Text: "x"},
		"empty body":      {From: Address{Email: "a@b.com"}, To: []Address{{Email: "u@b.com"}}},
		"blank recipient": {From: Address{Email: "a@b.com"}, To: []Address{{Email: "  "}}, Text: "x"},
	}
	for name, m := range cases {
		if err := m.Validate(); !errors.Is(err, ErrInvalidMessage) {
			t.Errorf("%s: err = %v, want ErrInvalidMessage", name, err)
		}
	}
}

func TestBuildMIMEPlainText(t *testing.T) {
	msg := Message{
		From:    Address{Name: "Glyph", Email: "no-reply@example.com"},
		To:      []Address{{Email: "alex@example.com"}},
		Subject: "Your sign-in link",
		Text:    "Click https://glyph.example/login/magic?token=abc to sign in.",
	}
	out := string(buildMIME(msg, fixedTime, "BOUND", true))

	wantContains := []string{
		"From: \"Glyph\" <no-reply@example.com>",
		"To: <alex@example.com>",
		"Subject: Your sign-in link",
		"Date: Tue, 09 Jun 2026 10:30:00 +0000",
		"MIME-Version: 1.0",
		`Content-Type: text/plain; charset="utf-8"`,
		"Content-Transfer-Encoding: quoted-printable",
		"token=3Dabc", // '=' is quoted-printable escaped
	}
	for _, w := range wantContains {
		if !strings.Contains(out, w) {
			t.Errorf("MIME output missing %q\n---\n%s", w, out)
		}
	}
	if strings.Contains(out, "multipart") {
		t.Errorf("text-only message should not be multipart:\n%s", out)
	}
}

func TestBuildMIMEMultipart(t *testing.T) {
	msg := Message{
		From:    Address{Email: "no-reply@example.com"},
		To:      []Address{{Email: "alex@example.com"}},
		Subject: "Hi",
		Text:    "plain version",
		HTML:    "<p>html version</p>",
	}
	out := string(buildMIME(msg, fixedTime, "BOUND", true))

	for _, w := range []string{
		`Content-Type: multipart/alternative; boundary="BOUND"`,
		"--BOUND\r\n",
		`text/plain; charset="utf-8"`,
		`text/html; charset="utf-8"`,
		"plain version",
		"html version",
		"--BOUND--",
	} {
		if !strings.Contains(out, w) {
			t.Errorf("multipart output missing %q\n---\n%s", w, out)
		}
	}
}

func TestBuildMIMEPlain8bitKeepsLinkRaw(t *testing.T) {
	// The dev file backend renders without quoted-printable so a long link
	// is neither '='-escaped nor soft-wrapped — it copies/pastes intact.
	link := "http://localhost:3004/login/magic?token=pxUOLduaTiltObykMxfaY8hcNQEvPIfLybA3dqq-X8Q"
	msg := Message{
		From:    Address{Email: "no-reply@example.com"},
		To:      []Address{{Email: "u@example.com"}},
		Subject: "Sign in",
		Text:    "Use this link to sign in.\n\n" + link + "\n",
	}
	out := string(buildMIME(msg, fixedTime, "BOUND", false))
	if !strings.Contains(out, "Content-Transfer-Encoding: 8bit") {
		t.Errorf("want 8bit encoding for the file backend:\n%s", out)
	}
	if !strings.Contains(out, link) {
		t.Errorf("link was mangled (QP?) — must appear verbatim:\n%s", out)
	}
	if strings.Contains(out, "token=3D") || strings.Contains(out, "=\r\n") {
		t.Errorf("found quoted-printable escaping / soft-wrap in an 8bit body:\n%s", out)
	}
}

func TestBuildMIMEEncodesNonASCIISubject(t *testing.T) {
	msg := Message{
		From:    Address{Email: "no-reply@example.com"},
		To:      []Address{{Email: "u@example.com"}},
		Subject: "Вход в систему",
		Text:    "x",
	}
	out := string(buildMIME(msg, fixedTime, "BOUND", true))
	if !strings.Contains(out, "Subject: =?utf-8?") {
		t.Errorf("non-ASCII subject should be MIME word-encoded:\n%s", out)
	}
}
