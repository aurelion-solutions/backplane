// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package config

import (
	"fmt"
	"os"

	"github.com/aurelion-solutions/backplane/internal/platform/secretmanagers"
)

// Mail selects and configures the transactional-email backend
// (internal/platform/mail) that delivers sign-in links, OTP, and invites.
//
// Same shape as LLM: a set of named profiles plus the active one. A
// profile names a `backend` (the platform/mail implementation —
// "file" / "smtp" / "resend" / …) and carries its coordinates; switching
// providers is a one-line change of the active name (or the
// AURELION_MAIL_PROVIDER env override), no code change.
//
// Resolution priority:
//  1. AURELION_MAIL_PROVIDER env var (active profile name only)
//  2. secret "mail" → JSON {"provider","profiles":{...}}
//  3. DefaultMail() — a single "dev-file" profile (links to the outbox file)
type Mail struct {
	// Provider is the active named entry in Profiles used by default.
	Provider string `json:"provider"`
	// Profiles maps a chosen name (e.g. "dev-file", "smtp-relay",
	// "resend-prod") to its backend + coordinates.
	Profiles map[string]MailProfile `json:"profiles"`
}

// MailProfile is one named mail backend entry.
type MailProfile struct {
	// Backend is the platform/mail implementation — "file", "smtp",
	// "resend", "postmark", "ses", "sendgrid", "mailgun".
	Backend string `json:"backend"`
	// FromName / FromEmail are the sender. The sender identity is the
	// deploying operator's, so it lives here in the profile (the default
	// profile labels it with the reference product).
	FromName  string `json:"from_name"`
	FromEmail string `json:"from_email"`
	// OutboxDir configures the "file" backend's outbox directory
	// ("" → package default).
	OutboxDir string `json:"outbox_dir"`
	// SMTP configures the "smtp" backend.
	SMTP MailSMTP `json:"smtp"`
	// APIKey authenticates the hosted-API backends (resend / postmark / …).
	APIKey string `json:"api_key"`
}

// MailSMTP is the connection detail for an "smtp"-backend profile.
type MailSMTP struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Username string `json:"username"`
	Password string `json:"password"`
}

// DefaultMail uses a single dev profile on the file backend: links land in
// the local outbox file, nothing is actually emailed.
func DefaultMail() Mail {
	return Mail{
		Provider: "dev-file",
		Profiles: map[string]MailProfile{
			"dev-file": {
				Backend:   "file",
				FromName:  "Aurelion Glyph",
				FromEmail: "no-reply@glyph.local",
			},
		},
	}
}

// Active returns the configured default profile entry.
func (m Mail) Active() (MailProfile, error) {
	p, ok := m.Profiles[m.Provider]
	if !ok {
		return MailProfile{}, fmt.Errorf("config: mail active provider %q not found in profiles", m.Provider)
	}
	return p, nil
}

func loadMail(sm secretmanagers.Manager) (Mail, error) {
	m := DefaultMail()
	if err := decodeOptional(sm, "mail", &m); err != nil {
		return Mail{}, err
	}
	if v := os.Getenv("AURELION_MAIL_PROVIDER"); v != "" {
		m.Provider = v
	}
	return m, nil
}
