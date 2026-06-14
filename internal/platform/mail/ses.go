// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package mail

// SES is a placeholder for the Amazon SES API backend.
type SES struct{ Stub }

// RegisterSES wires the "ses" stub provider.
func RegisterSES(f *Factory) {
	f.Register("ses", func(Config) (Sender, error) { return SES{}, nil })
}
