// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package incidents

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

const (
	// SyncInterval is how often RunSyncLoop syncs.
	SyncInterval = 10 * time.Minute
	// syncedAtOnce is how many incidents the system is asked about at once.
	syncedAtOnce = 50
	// syncOverlap is how far before the last sync began the next one looks:
	// the system's clock and ours may differ.
	syncOverlap = 5 * time.Minute
)

// Sync brings the copies up to what the outside system has now, and
// returns how many it found changed. There is nothing to do for the
// backplane's own.
func (s *Service) Sync(ctx context.Context, tenantID uuid.UUID) (changed int, err error) {
	if s.d.Outside == nil {
		return 0, nil
	}
	began := s.d.Now()
	last, err := s.syncedAt(ctx, tenantID)
	if err != nil {
		return 0, err
	}
	if !last.IsZero() {
		last = last.Add(-syncOverlap)
	}
	for after := ""; ; {
		rows, _, err := s.List(ctx, tenantID, Filter{After: after, Limit: syncedAtOnce})
		if err != nil {
			return changed, err
		}
		if len(rows) == 0 {
			break
		}
		after = rows[len(rows)-1].Number
		byRef := make(map[string]uuid.UUID, len(rows))
		refs := make([]string, 0, len(rows))
		for _, i := range rows {
			byRef[i.Ref] = i.ID
			refs = append(refs, i.Ref)
		}
		found, err := s.d.Outside.Changed(ctx, refs, last)
		if err != nil {
			return changed, err
		}
		for _, o := range found {
			id, ours := byRef[o.Ref]
			if !ours {
				continue
			}
			otherwise, err := s.seen(ctx, id, o)
			if err != nil {
				return changed, err
			}
			if otherwise {
				changed++
			}
			if o.Ref == rows[len(rows)-1].Ref {
				// It goes by another number from now on.
				after = o.Number
			}
		}
	}
	return changed, s.setSyncedAt(ctx, tenantID, began)
}

func (s *Service) syncedAt(ctx context.Context, tenantID uuid.UUID) (at time.Time, err error) {
	err = s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error {
		at, err = s.d.Repo.SyncedAt(ctx, db, tenantID, s.system)
		return err
	})
	return at, err
}

func (s *Service) setSyncedAt(ctx context.Context, tenantID uuid.UUID, at time.Time) error {
	return s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error {
		return s.d.Repo.SetSyncedAt(ctx, db, tenantID, s.system, at)
	})
}

// RunSyncLoop syncs now and then every SyncInterval, until ctx is done.
func (s *Service) RunSyncLoop(ctx context.Context, tenantID uuid.UUID) {
	if s.d.Outside == nil {
		return
	}
	tick := time.NewTicker(SyncInterval)
	defer tick.Stop()
	for {
		changed, err := s.Sync(ctx, tenantID)
		switch {
		case ctx.Err() != nil:
			return
		case err != nil:
			s.d.Log.Warn("incidents: not synced", slog.String("system", s.system), slog.Any("err", err))
		default:
			s.d.Log.Info("incidents synced", slog.String("system", s.system), slog.Int("changed", changed))
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
