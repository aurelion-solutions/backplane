// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package mail

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFileSenderWritesEml(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "outbox")
	s := NewFileSender(dir)

	msg := Message{
		From:    Address{Name: "Glyph", Email: "no-reply@example.com"},
		To:      []Address{{Email: "alex@example.com"}},
		Subject: "Your link",
		Text:    "https://glyph.example/magic?token=abc",
	}
	if err := s.Send(context.Background(), msg); err != nil {
		t.Fatalf("Send: %v", err)
	}
	// A second send must add a new file, not overwrite the first.
	if err := s.Send(context.Background(), msg); err != nil {
		t.Fatalf("Send 2: %v", err)
	}

	emls := emlFiles(t, dir)
	if len(emls) != 2 {
		t.Fatalf("got %d .eml files, want 2", len(emls))
	}

	body, err := os.ReadFile(filepath.Join(dir, emls[0]))
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	got := string(body)
	for _, want := range []string{
		"Subject: Your link",
		"To: <alex@example.com>",
		"Content-Transfer-Encoding: 8bit",
		"https://glyph.example/magic?token=abc", // raw, un-escaped — copy/paste intact
	} {
		if !strings.Contains(got, want) {
			t.Errorf(".eml missing %q\n---\n%s", want, got)
		}
	}
}

func TestFileSenderValidates(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "outbox")
	s := NewFileSender(dir)
	err := s.Send(context.Background(), Message{From: Address{Email: "a@b.com"}, Text: "x"})
	if !errors.Is(err, ErrInvalidMessage) {
		t.Fatalf("err = %v, want ErrInvalidMessage", err)
	}
	if files := emlFiles(t, dir); len(files) != 0 {
		t.Fatalf("an invalid message wrote %d files, want 0", len(files))
	}
}

func emlFiles(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatalf("readdir: %v", err)
	}
	var out []string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".eml") {
			out = append(out, e.Name())
		}
	}
	return out
}
