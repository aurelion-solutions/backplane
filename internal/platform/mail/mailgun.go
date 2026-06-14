// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package mail

// Mailgun is a placeholder for the Mailgun HTTP API backend.
type Mailgun struct{ Stub }

// RegisterMailgun wires the "mailgun" stub provider.
func RegisterMailgun(f *Factory) {
	f.Register("mailgun", func(Config) (Sender, error) { return Mailgun{}, nil })
}
