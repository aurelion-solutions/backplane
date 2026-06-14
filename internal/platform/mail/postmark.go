// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package mail

// Postmark is a placeholder for the Postmark HTTP API backend.
type Postmark struct{ Stub }

// RegisterPostmark wires the "postmark" stub provider.
func RegisterPostmark(f *Factory) {
	f.Register("postmark", func(Config) (Sender, error) { return Postmark{}, nil })
}
