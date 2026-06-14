// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package mail

// SendGrid is a placeholder for the Twilio SendGrid HTTP API backend.
type SendGrid struct{ Stub }

// RegisterSendGrid wires the "sendgrid" stub provider.
func RegisterSendGrid(f *Factory) {
	f.Register("sendgrid", func(Config) (Sender, error) { return SendGrid{}, nil })
}
