// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package tunables

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/aurelion-solutions/backplane/internal/core/cartridges"
)

// DefaultRefreshInterval is the cadence at which the Service re-resolves
// effective config from cartridges. Matches the cartridge sync baseline.
const DefaultRefreshInterval = 5 * time.Second

// SourceProvider is the slice of cartridges.Provider the Service needs:
// enumerate cartridges and read each one's config fragment. Narrow by
// design (interface segregation) — *cartridges.FilesystemProvider
// satisfies it.
type SourceProvider interface {
	List() ([]cartridges.Ref, error)
	Config(ref cartridges.Ref) (cartridges.ConfigFragment, error)
}

// Service owns the live effective config. It seeds with a defaults-only
// baseline at construction (always safe, cannot conflict), then Refresh
// layers cartridge fragments on top. On a resolution error Refresh keeps
// the last good snapshot and returns the error — fail-closed: a bad
// cartridge change never silently takes effect.
type Service struct {
	registry *Registry
	provider SourceProvider
	log      *slog.Logger

	mu        sync.RWMutex
	effective Effective
}

// NewService constructs a Service seeded with the registry's code
// defaults. It returns an error only if the registry's own defaults fail
// to resolve, which is a schema bug, not an operator one.
func NewService(reg *Registry, provider SourceProvider, log *slog.Logger) (*Service, error) {
	if log == nil {
		log = slog.Default()
	}
	base, err := Resolve(reg, nil)
	if err != nil {
		return nil, err
	}
	return &Service{
		registry:  reg,
		provider:  provider,
		log:       log,
		effective: base,
	}, nil
}

// Refresh re-reads every cartridge fragment and re-resolves. On success
// it atomically swaps the snapshot; on a resolution error it logs loudly,
// keeps the previous snapshot, and returns the error.
func (s *Service) Refresh(ctx context.Context) error {
	frags, err := s.collect()
	if err != nil {
		return err
	}
	eff, err := Resolve(s.registry, frags)
	if err != nil {
		s.log.Error("tunables: resolve failed, keeping previous effective config",
			slog.Any("err", err))
		return err
	}
	s.mu.Lock()
	s.effective = eff
	s.mu.Unlock()
	return nil
}

func (s *Service) collect() ([]Fragment, error) {
	refs, err := s.provider.List()
	if err != nil {
		return nil, err
	}
	out := make([]Fragment, 0, len(refs))
	for _, ref := range refs {
		frag, err := s.provider.Config(ref)
		if err != nil {
			return nil, err
		}
		if len(frag) == 0 {
			continue
		}
		out = append(out, Fragment{Ref: ref.ID, Body: frag})
	}
	return out, nil
}

// Snapshot returns the current effective config. The returned Effective
// is never mutated after Refresh builds it, so the caller may read it
// freely.
func (s *Service) Snapshot() Effective {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.effective
}

// Duration is a typed accessor for consumers (e.g. session-management
// reading session.idle_timeout). Returns the zero duration if the key is
// unknown — which cannot happen for a registered key, since defaults
// always populate it.
func (s *Service) Duration(section, key string) time.Duration {
	d, _ := s.Snapshot().Duration(section, key)
	return d
}

// Bool is a typed accessor; see Duration.
func (s *Service) Bool(section, key string) bool {
	b, _ := s.Snapshot().Bool(section, key)
	return b
}

// Int is a typed accessor; see Duration.
func (s *Service) Int(section, key string) int64 {
	n, _ := s.Snapshot().Int(section, key)
	return n
}

// String is a typed accessor; see Duration.
func (s *Service) String(section, key string) string {
	v, _ := s.Snapshot().String(section, key)
	return v
}

// RunRefreshLoop ticks every interval and Refreshes. It returns when ctx
// is cancelled. A failing tick is already logged by Refresh; the loop
// continues so a later good cartridge state recovers automatically.
func (s *Service) RunRefreshLoop(ctx context.Context, interval time.Duration) error {
	if interval <= 0 {
		interval = DefaultRefreshInterval
	}
	// Prime once so the snapshot reflects cartridges before the first
	// tick (and so a startup conflict is surfaced immediately).
	if err := s.Refresh(ctx); err != nil {
		s.log.Warn("tunables: initial refresh failed", slog.Any("err", err))
	}
	s.log.Info("tunables refresh loop starting", slog.Duration("interval", interval))
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			s.log.Info("tunables refresh loop stopping")
			return nil
		case <-t.C:
		}
		_ = s.Refresh(ctx)
	}
}
