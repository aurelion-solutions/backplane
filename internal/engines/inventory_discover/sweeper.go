// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package inventory_discover

import (
	"context"
	"log/slog"
	"time"
)

// SweepEvery is how often RunSweeper looks for runs to time out.
const SweepEvery = time.Minute

// RunSweeper calls Service.Sweep every SweepEvery until ctx is
// cancelled. A sweep that failed is logged and tried again next time.
func RunSweeper(ctx context.Context, log *slog.Logger, svc *Service) {
	tick := time.NewTicker(SweepEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			marked, err := svc.Sweep(ctx)
			if err != nil {
				log.Error("discover sweep failed", slog.Any("err", err))
			}
			if marked > 0 {
				log.Warn("discover runs timed out", slog.Int("runs", marked))
			}
		}
	}
}
