// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package mail

import "context"

// Stub is a no-op Sender whose Send always returns ErrNotImplemented.
// Embed it (or alias to it) when sketching a provider whose real
// transport has not been wired yet.
type Stub struct{}

// Send implements Sender.
func (Stub) Send(_ context.Context, _ Message) error {
	return ErrNotImplemented
}
