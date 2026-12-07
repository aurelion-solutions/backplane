// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package mail

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
)

// DefaultOutboxDir is the directory the dev backend drops messages into
// when no override is supplied. It sits in the monorepo's local infra
// directory (like the dev event log), so the outbox is monorepo-wide,
// not per-subrepo.
const DefaultOutboxDir = "../infra/local/.mail"

// FileSender is the development backend: instead of talking to a mail
// server it writes each message as a self-contained RFC 5322 `.eml` file
// into a local outbox directory. Open one in any mail client, or grep it
// for the magic link / OTP that would have been emailed.
//
// Filenames sort chronologically: <UTC timestamp>-<short id>.eml. Each
// message is its own file, so concurrent Send never contends.
//
// Do not use in production: nothing is actually delivered.
type FileSender struct {
	dir string
	now func() time.Time
	id  func() string
}

// NewFileSender returns a sender that writes into dir. The directory is
// created on first Send, not at construction, so a missing directory does
// not fail startup.
func NewFileSender(dir string) *FileSender {
	if dir == "" {
		dir = DefaultOutboxDir
	}
	return &FileSender{
		dir: dir,
		now: time.Now,
		id:  func() string { return uuid.NewString()[:8] },
	}
}

// Send implements Sender.
func (s *FileSender) Send(ctx context.Context, msg Message) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := msg.Validate(); err != nil {
		return err
	}

	now := s.now().UTC()
	id := s.id()
	// 8bit (no quoted-printable): the dev .eml stays human-readable — links
	// aren't QP-escaped or soft-wrapped, so they copy/paste intact.
	raw := buildMIME(msg, now, "aurelion-"+id, false)
	name := now.Format("20060102T150405.000") + "-" + id + ".eml"

	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return fmt.Errorf("mail/file: mkdir: %w", err)
	}
	path := filepath.Join(s.dir, name)
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		return fmt.Errorf("mail/file: write %q: %w", path, err)
	}
	return nil
}

// RegisterFile wires the "file" backend into f. The outbox directory comes
// from the active profile's Config at construction time.
func RegisterFile(f *Factory) {
	f.Register("file", func(cfg Config) (Sender, error) {
		return NewFileSender(cfg.OutboxDir), nil
	})
}
