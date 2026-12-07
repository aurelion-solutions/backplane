// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package connectors

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"github.com/aurelion-solutions/backplane/internal/integrations/connectors/wire"
)

// HeartbeatFacts is what an accepted heartbeat says about its connector.
// Its tags are not among them: those are given at registration.
type HeartbeatFacts struct {
	Kind       string
	Software   string
	Operations []string
	// Instance is which of the connector's instances sent it; empty when
	// the heartbeat does not say.
	Instance      string
	EveryInstance bool
	// Target is what a target of the connector holds.
	Target []wire.TargetField
}

// Repository is the persistence boundary for ConnectorInstance rows.
type Repository interface {
	GetByInstanceID(ctx context.Context, instanceID string) (*ConnectorInstance, error)
	List(ctx context.Context) ([]*ConnectorInstance, error)
	ListOnline(ctx context.Context, now time.Time) ([]*ConnectorInstance, error)
	// Register stores the keys of a registration under instanceID. A name
	// registered before gets the new keys and is no longer seen: whoever
	// holds the old registration is cut off. With tags nil such a name
	// keeps the tags it has.
	Register(ctx context.Context, instanceID string, signingKey, sealingKey []byte, tags []string, now time.Time) (*ConnectorInstance, error)
	// SetTags replaces the tags of a registration, or ErrInstanceNotFound.
	SetTags(ctx context.Context, instanceID string, tags []string, now time.Time) (*ConnectorInstance, error)
	// RecordHeartbeat stamps an accepted heartbeat, or ErrInstanceNotFound.
	RecordHeartbeat(ctx context.Context, instanceID string, facts HeartbeatFacts, now time.Time) (*ConnectorInstance, error)
	// Alive names the instances of a connector that sent a heartbeat
	// within the online threshold of now, in order.
	Alive(ctx context.Context, instanceID string, now time.Time) ([]string, error)
	// Delete removes a registration, or ErrInstanceNotFound.
	Delete(ctx context.Context, instanceID string) error
}

// BunRepository is the production implementation backed by bun + Postgres.
type BunRepository struct {
	db *bun.DB
}

// NewBunRepository constructs a BunRepository bound to db.
func NewBunRepository(db *bun.DB) *BunRepository {
	return &BunRepository{db: db}
}

// GetByInstanceID returns the row matching instanceID or ErrInstanceNotFound.
func (r *BunRepository) GetByInstanceID(ctx context.Context, instanceID string) (*ConnectorInstance, error) {
	inst := new(ConnectorInstance)
	err := r.db.NewSelect().Model(inst).Where("instance_id = ?", instanceID).Scan(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrInstanceNotFound
		}
		return nil, err
	}
	return inst, nil
}

// List returns every instance ordered by instance_id ASC. Always
// returns a non-nil slice so JSON encoders emit [] on empty results.
func (r *BunRepository) List(ctx context.Context) ([]*ConnectorInstance, error) {
	out := []*ConnectorInstance{}
	if err := r.db.NewSelect().Model(&out).Order("instance_id ASC").Scan(ctx); err != nil {
		return nil, err
	}
	return out, nil
}

// ListOnline returns instances whose last_seen_at is within the online
// threshold of now. Non-nil slice on empty result.
func (r *BunRepository) ListOnline(ctx context.Context, now time.Time) ([]*ConnectorInstance, error) {
	cutoff := now.Add(-onlineThreshold)
	out := []*ConnectorInstance{}
	err := r.db.NewSelect().
		Model(&out).
		Where("last_seen_at >= ?", cutoff).
		Order("instance_id ASC").
		Scan(ctx)
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Register inserts the registration, or replaces the keys of an
// existing one and clears its last_seen_at. Its tags are replaced too,
// unless tags is nil.
func (r *BunRepository) Register(
	ctx context.Context,
	instanceID string,
	signingKey, sealingKey []byte,
	tags []string,
	now time.Time,
) (*ConnectorInstance, error) {
	inst := &ConnectorInstance{
		ID:         uuid.New(),
		InstanceID: instanceID,
		SigningKey: signingKey,
		SealingKey: sealingKey,
		Tags:       orEmpty(tags),
		Operations: []string{},
		Target:     []wire.TargetField{},
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	err := r.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		insert := tx.NewInsert().Model(inst).
			On("CONFLICT (instance_id) DO UPDATE").
			Set("signing_key = EXCLUDED.signing_key").
			Set("sealing_key = EXCLUDED.sealing_key").
			Set("last_seen_at = NULL").
			Set("updated_at = EXCLUDED.updated_at")
		if tags != nil {
			insert = insert.Set("tags = EXCLUDED.tags")
		}
		_, err := insert.Exec(ctx)
		if err != nil {
			return err
		}
		// Whoever ran under the old keys is cut off with them.
		_, err = tx.NewDelete().Model((*SeenInstance)(nil)).Where("connector = ?", instanceID).Exec(ctx)
		return err
	})
	if err != nil {
		return nil, err
	}
	// Re-read so the returned row reflects the merged state.
	return r.GetByInstanceID(ctx, instanceID)
}

// SetTags replaces the tags of the registration under instanceID.
func (r *BunRepository) SetTags(ctx context.Context, instanceID string, tags []string, now time.Time) (*ConnectorInstance, error) {
	inst := &ConnectorInstance{Tags: orEmpty(tags), UpdatedAt: now}
	res, err := r.db.NewUpdate().Model(inst).
		Column("tags", "updated_at").
		Where("instance_id = ?", instanceID).
		Exec(ctx)
	if err != nil {
		return nil, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return nil, err
	} else if n == 0 {
		return nil, ErrInstanceNotFound
	}
	return r.GetByInstanceID(ctx, instanceID)
}

// RecordHeartbeat writes what the heartbeat said and stamps last_seen_at.
func (r *BunRepository) RecordHeartbeat(
	ctx context.Context,
	instanceID string,
	facts HeartbeatFacts,
	now time.Time,
) (*ConnectorInstance, error) {
	inst := &ConnectorInstance{
		Kind:          facts.Kind,
		Software:      facts.Software,
		Operations:    orEmpty(facts.Operations),
		EveryInstance: facts.EveryInstance,
		Target:        orNoFields(facts.Target),
		LastSeenAt:    now,
		UpdatedAt:     now,
	}
	err := r.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		res, err := tx.NewUpdate().Model(inst).
			Column("kind", "software", "operations", "every_instance", "target", "last_seen_at", "updated_at").
			Where("instance_id = ?", instanceID).
			Exec(ctx)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			return ErrInstanceNotFound
		}
		if facts.Instance == "" {
			return nil
		}
		seen := &SeenInstance{Connector: instanceID, Instance: facts.Instance, LastSeenAt: now}
		_, err = tx.NewInsert().Model(seen).
			On("CONFLICT (connector, instance) DO UPDATE").
			Set("last_seen_at = EXCLUDED.last_seen_at").
			Exec(ctx)
		if err != nil {
			return err
		}
		// Machines come and go: one that fell silent is forgotten.
		_, err = tx.NewDelete().Model((*SeenInstance)(nil)).
			Where("connector = ?", instanceID).
			Where("last_seen_at < ?", now.Add(-onlineThreshold)).
			Exec(ctx)
		return err
	})
	if err != nil {
		return nil, err
	}
	return r.GetByInstanceID(ctx, instanceID)
}

// Alive names the connector's instances seen within the online threshold of now.
func (r *BunRepository) Alive(ctx context.Context, instanceID string, now time.Time) ([]string, error) {
	out := []string{}
	err := r.db.NewSelect().Model((*SeenInstance)(nil)).
		Column("instance").
		Where("connector = ?", instanceID).
		Where("last_seen_at >= ?", now.Add(-onlineThreshold)).
		Order("instance ASC").
		Scan(ctx, &out)
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Delete removes the registration under instanceID.
func (r *BunRepository) Delete(ctx context.Context, instanceID string) error {
	res, err := r.db.NewDelete().
		Model((*ConnectorInstance)(nil)).
		Where("instance_id = ?", instanceID).
		Exec(ctx)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrInstanceNotFound
	}
	return nil
}
