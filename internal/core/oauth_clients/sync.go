// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Package oauth_clients reconciles cartridge-declared OAuth clients into the
// inventory oauth_clients table — the config-as-code registration path
// (IaC/CaC), the sibling of core/policies' sync. A client is declared in a
// cartridge's client.yaml; this loop mirrors it to PG so the auth_oauth
// engine (which reads PG) can authenticate it, and deactivates it when it
// leaves git.
package oauth_clients

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"time"

	"github.com/aurelion-solutions/backplane/internal/core/cartridges"
	"github.com/aurelion-solutions/backplane/internal/inventory/oauth_clients"
	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// SecretResolver resolves a confidential client's secret_ref to its
// plaintext secret. The composition root wires the secret manager behind it,
// so this package never imports platform/secretmanagers and the secret
// stays out of git.
type SecretResolver interface {
	Resolve(ref string) (string, error)
}

// DefaultSyncInterval matches the policies sync cadence.
const DefaultSyncInterval = 5 * time.Second

// AdvisoryLockKey is the 64-bit "AURLCLNT" per-tick pg_try_advisory_lock
// key — distinct from the policies key so the loops don't
// serialise against each other.
const AdvisoryLockKey int64 = 0x4155_524C_434C_4E54

// SyncReport summarises one Sync call.
type SyncReport struct {
	CartridgesScanned int
	Upserted          int
	Removed           int
	Conflicts         int
	Skipped           bool
}

// Manager owns one Sync iteration. Holds zero per-call state.
type Manager struct {
	provider cartridges.Provider
	repo     oauth_clients.Repository
	db       *bun.DB
	secrets  SecretResolver
	tenant   uuid.UUID
	idGen    func() uuid.UUID
	now      func() time.Time
	log      *slog.Logger
}

// Deps bundles cross-package wiring.
type Deps struct {
	Provider cartridges.Provider
	Repo     oauth_clients.Repository
	DB       *bun.DB
	// Secrets resolves confidential clients' secret_ref. Nil disables
	// confidential clients (public-only sync).
	Secrets SecretResolver
	// Tenant scopes synced clients until per-tenant cartridge scoping lands
	// (clients carry no tenant in git yet — they land in the dev tenant,
	// matching the seeds).
	Tenant uuid.UUID
	IDGen  func() uuid.UUID
	Now    func() time.Time
	Log    *slog.Logger
}

// New constructs a Manager.
func New(d Deps) *Manager {
	if d.IDGen == nil {
		d.IDGen = uuid.New
	}
	if d.Now == nil {
		d.Now = func() time.Time { return time.Now().UTC() }
	}
	if d.Log == nil {
		d.Log = slog.Default()
	}
	return &Manager{
		provider: d.Provider,
		repo:     d.Repo,
		db:       d.DB,
		secrets:  d.Secrets,
		tenant:   d.Tenant,
		idGen:    d.IDGen,
		now:      d.Now,
		log:      d.Log,
	}
}

// declaration is one client declared by one cartridge.
type declaration struct {
	ref      string
	manifest cartridges.ClientManifest
}

// Sync reconciles cartridge-declared clients with the oauth_clients table.
//
// client_id is globally unique (the natural key is (tenant, client_id)),
// not cartridge-scoped like a policy rule_id. So a client_id declared by
// two cartridges is an ambiguous owner: fail-closed — it is NOT synced, and
// any previously-managed row for it is deactivated. This mirrors the
// tunable-config conflict discipline (ADR-011).
func (m *Manager) Sync(ctx context.Context) (SyncReport, error) {
	report := SyncReport{}
	refs, err := m.provider.List()
	if err != nil {
		return report, err
	}
	report.CartridgesScanned = len(refs)

	// 1. Collect every declaration, grouped by client_id.
	byClientID := map[string][]declaration{}
	for _, ref := range refs {
		clients, err := m.provider.Clients(ref)
		if err != nil {
			m.log.Warn("oauth_clients sync: provider failed",
				slog.String("cartridge", ref.ID), slog.Any("err", err))
			continue
		}
		for clientID, manifest := range clients {
			byClientID[clientID] = append(byClientID[clientID], declaration{ref: ref.ID, manifest: manifest})
		}
	}

	// 2. Upsert the unambiguous winners; record which client_ids each
	//    cartridge legitimately owns this tick (for removal detection).
	now := m.now()
	ownedByRef := map[string]map[string]struct{}{}
	for clientID, decls := range byClientID {
		if len(decls) > 1 {
			report.Conflicts++
			refs := make([]string, 0, len(decls))
			for _, d := range decls {
				refs = append(refs, d.ref)
			}
			m.log.Warn("oauth_clients sync: client_id declared by multiple cartridges — skipping (fail-closed)",
				slog.String("client_id", clientID), slog.Any("cartridges", refs))
			continue
		}
		d := decls[0]
		secretHash, ok := m.secretHashFor(d.manifest, clientID)
		if !ok {
			continue
		}
		if err := m.repo.Upsert(ctx, m.db, m.buildClient(d, secretHash, now)); err != nil {
			m.log.Warn("oauth_clients sync: upsert failed",
				slog.String("cartridge", d.ref), slog.String("client_id", clientID), slog.Any("err", err))
			continue
		}
		if ownedByRef[d.ref] == nil {
			ownedByRef[d.ref] = map[string]struct{}{}
		}
		ownedByRef[d.ref][clientID] = struct{}{}
		report.Upserted++
	}

	// 3. Deactivate every active cartridge-managed client no cartridge still
	//    declares — covers a client removed from a cartridge, a client now in
	//    conflict, AND a whole cartridge deleted (its ref vanishes from refs,
	//    so it owns nothing this tick).
	managed, err := m.repo.ListActiveManaged(ctx, m.db)
	if err != nil {
		m.log.Warn("oauth_clients sync: list managed failed", slog.Any("err", err))
		return report, nil
	}
	for _, row := range managed {
		if _, ok := ownedByRef[row.CartridgeRef][row.ClientID]; ok {
			continue
		}
		if err := m.repo.MarkRemoved(ctx, m.db, row.ID, now); err != nil {
			m.log.Warn("oauth_clients sync: mark removed failed",
				slog.String("cartridge", row.CartridgeRef), slog.String("client_id", row.ClientID), slog.Any("err", err))
			continue
		}
		report.Removed++
	}
	return report, nil
}

// secretHashFor resolves the secret_hash to store for a manifest, and
// reports whether the client can be synced this tick. A public client has no
// secret. A confidential client must name a secret_ref that resolves through
// the secret manager (the secret lives there, never in git); a missing ref,
// no resolver, or an unresolvable ref is fail-closed — the client is skipped
// rather than registered without a credential.
func (m *Manager) secretHashFor(man cartridges.ClientManifest, clientID string) (string, bool) {
	switch man.Type {
	case oauth_clients.TypePublic:
		return "", true
	case oauth_clients.TypeConfidential:
		if man.SecretRef == "" {
			m.log.Warn("oauth_clients sync: confidential client has no secret_ref — skipping",
				slog.String("client_id", clientID))
			return "", false
		}
		if m.secrets == nil {
			m.log.Warn("oauth_clients sync: no secret resolver wired — skipping confidential client",
				slog.String("client_id", clientID))
			return "", false
		}
		secret, err := m.secrets.Resolve(man.SecretRef)
		if err != nil {
			m.log.Warn("oauth_clients sync: secret_ref unresolved — skipping (fail-closed)",
				slog.String("client_id", clientID), slog.String("secret_ref", man.SecretRef), slog.Any("err", err))
			return "", false
		}
		return hashSecret(secret), true
	default:
		m.log.Warn("oauth_clients sync: unknown client type — skipping",
			slog.String("client_id", clientID), slog.String("type", man.Type))
		return "", false
	}
}

// hashSecret is the SHA-256 hex digest the auth_oauth engine compares
// against (its verify path hashes the presented secret the same way).
func hashSecret(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

func (m *Manager) buildClient(d declaration, secretHash string, now time.Time) *oauth_clients.OAuthClient {
	return &oauth_clients.OAuthClient{
		ID:           m.idGen(),
		TenantID:     m.tenant,
		ClientID:     d.manifest.ClientID,
		Name:         d.manifest.Name,
		Type:         d.manifest.Type,
		SecretHash:   secretHash,
		GrantTypes:   d.manifest.GrantTypes,
		Scopes:       d.manifest.Scopes,
		RedirectURIs: d.manifest.RedirectURIs,
		Roles:        d.manifest.Roles,
		CartridgeRef: d.ref,
		IsActive:     true,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
}

// RunSyncLoop ticks every interval and runs Sync under a Postgres advisory
// lock so only one replica reconciles at a time. Returns when ctx is
// cancelled; tick failures are logged and the loop continues.
func (m *Manager) RunSyncLoop(ctx context.Context, interval time.Duration) error {
	if interval <= 0 {
		interval = DefaultSyncInterval
	}
	m.log.Info("oauth_clients sync loop starting", slog.Duration("interval", interval))
	t := time.NewTicker(interval)
	defer t.Stop()
	// Upsert is idempotent, so every tick "upserts" the same winners. Only
	// log when the shape changes from the previous tick — silence in steady
	// state, a line on every real insert / removal / conflict.
	var prev SyncReport
	first := true
	for {
		select {
		case <-ctx.Done():
			m.log.Info("oauth_clients sync loop stopping")
			return nil
		case <-t.C:
		}
		report, err := m.tickWithLock(ctx)
		if err != nil {
			m.log.Warn("oauth_clients sync tick failed", slog.Any("err", err))
			continue
		}
		if report.Skipped {
			continue
		}
		changed := first || report.Upserted != prev.Upserted ||
			report.Removed != prev.Removed || report.Conflicts != prev.Conflicts
		if changed && (report.Upserted+report.Removed+report.Conflicts) > 0 {
			m.log.Info("oauth_clients sync tick",
				slog.Int("upserted", report.Upserted),
				slog.Int("removed", report.Removed),
				slog.Int("conflicts", report.Conflicts),
				slog.Int("cartridges", report.CartridgesScanned))
		}
		prev, first = report, false
	}
}

func (m *Manager) tickWithLock(ctx context.Context) (SyncReport, error) {
	var report SyncReport
	err := m.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		var acquired bool
		if err := tx.QueryRowContext(ctx, "SELECT pg_try_advisory_lock(?)", AdvisoryLockKey).Scan(&acquired); err != nil {
			return err
		}
		if !acquired {
			report.Skipped = true
			return nil
		}
		defer func() {
			_, _ = tx.ExecContext(ctx, "SELECT pg_advisory_unlock(?)", AdvisoryLockKey)
		}()
		r, err := m.Sync(ctx)
		report = r
		return err
	})
	return report, err
}
