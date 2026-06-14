// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package mail

// Resend is a placeholder for the Resend (resend.com) HTTP API backend.
type Resend struct{ Stub }

// RegisterResend wires the "resend" stub provider.
func RegisterResend(f *Factory) {
	f.Register("resend", func(Config) (Sender, error) { return Resend{}, nil })
}
