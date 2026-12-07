// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Package connectors owns the ConnectorInstance registry and the
// selection primitives that engines use to pick one. Sending a task to
// a connector and keeping its answer is the tasks subpackage.
//
// Two concerns living here:
//
//   - Registry: ConnectorInstance rows in Postgres. A person registers a
//     connector by name and gives it its tags; its signed heartbeats keep
//     the rest of the row current.
//   - Selection: which connector a task goes to — one that carries every
//     tag asked for, announces the operation and is online.
package connectors

import (
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"github.com/aurelion-solutions/backplane/internal/integrations/connectors/wire"
)

// onlineThreshold is the cutoff for "still alive": a connector is online
// while its last accepted heartbeat is under two minutes old.
const onlineThreshold = 2 * time.Minute

// ConnectorInstance is one registered connector the backplane can
// dispatch to. InstanceID is the name it was registered under.
//
// SigningKey and SealingKey are the public keys derived from its
// registration secret; they never leave the backplane over HTTP.
// Tags are what whoever registered it gave it: they say what it may be
// sent, so the connector has no say in them. Kind, Software, Operations
// EveryInstance and Target are what its last accepted heartbeat said.
// LastSeenAt is zero until the first one arrives.
//
// One registration may run as several instances. Usually any one of
// them takes a task. With EveryInstance each of them sees a part of its
// own — one on every machine of a cluster — so every instance takes
// each task and answers for itself.
type ConnectorInstance struct {
	bun.BaseModel `bun:"table:connector_instances,alias:ci"`

	ID            uuid.UUID          `bun:"id,pk,type:uuid"                json:"id"`
	InstanceID    string             `bun:"instance_id,notnull"            json:"instance_id"`
	SigningKey    []byte             `bun:"signing_key,type:bytea,notnull" json:"-"`
	SealingKey    []byte             `bun:"sealing_key,type:bytea,notnull" json:"-"`
	Kind          string             `bun:"kind,notnull"                   json:"kind"`
	Software      string             `bun:"software,notnull"               json:"software"`
	Tags          []string           `bun:"tags,type:jsonb,notnull"        json:"tags"`
	Operations    []string           `bun:"operations,type:jsonb,notnull"  json:"operations"`
	EveryInstance bool               `bun:"every_instance,notnull"         json:"every_instance"`
	Target        []wire.TargetField `bun:"target,type:jsonb,notnull" json:"target"`
	Descriptor    map[string]any     `bun:"descriptor,type:jsonb"          json:"-"`
	LastSeenAt    time.Time          `bun:"last_seen_at,nullzero"          json:"last_seen_at"`
	CreatedAt     time.Time          `bun:"created_at,notnull"             json:"created_at"`
	UpdatedAt     time.Time          `bun:"updated_at,notnull"             json:"updated_at"`
}

// SeenInstance is one running instance of a connector, by the name it
// gives itself in its heartbeats, and when it last said it was alive.
type SeenInstance struct {
	bun.BaseModel `bun:"table:connector_seen_instances,alias:csi"`

	Connector  string    `bun:"connector,pk"`
	Instance   string    `bun:"instance,pk"`
	LastSeenAt time.Time `bun:"last_seen_at,notnull"`
}

// IsOnline reports whether the instance has been seen recently enough
// to be considered an eligible dispatch target. Pure function of
// LastSeenAt and the current wall clock.
func (c *ConnectorInstance) IsOnline() bool {
	return c.IsOnlineAt(time.Now().UTC())
}

// IsOnlineAt is the deterministic form of IsOnline — tests pass a
// fixed reference time. An instance never seen is not online.
func (c *ConnectorInstance) IsOnlineAt(now time.Time) bool {
	if c.LastSeenAt.IsZero() {
		return false
	}
	return !c.LastSeenAt.Before(now.Add(-onlineThreshold))
}
