// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package auth_magiclink

import (
	"context"
	"log/slog"
)

// logDelivery is the dev Delivery: it logs the sign-in link instead of
// emailing it (there is no email backend yet). The link is a single-use
// secret, so this is dev-only — a real SMTP backend replaces it.
type logDelivery struct{ log *slog.Logger }

// NewLogDelivery returns a Delivery that logs the link at info level.
func NewLogDelivery(log *slog.Logger) Delivery { return logDelivery{log: log} }

func (d logDelivery) Send(_ context.Context, email, link string) error {
	d.log.Info("magic-link login (dev: not emailed)",
		slog.String("email", email), slog.String("link", link))
	return nil
}
