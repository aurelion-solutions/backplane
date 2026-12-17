// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package estate

import (
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// Object is one thing of the infrastructure. ID is given by whoever
// reports it, so a report of it again finds its row.
type Object struct {
	bun.BaseModel `bun:"table:estate_objects,alias:eo"`

	ID   string `bun:"id,pk"`
	Kind string `bun:"kind,notnull"`
	Name string `bun:"name,notnull"`
	// Site is where it is, as the service settles it: the site of what
	// it stands on, else the one it was given. nil at none.
	Site *string `bun:"site"`
	// Attrs is what its sources said of it, by the kind's own names. A
	// list of packages is kept apart; the attribute says how many.
	Attrs map[string]any `bun:"attrs,type:jsonb,notnull"`
	// GivenSite is the site a person gave it; nil when nobody did.
	GivenSite *string   `bun:"given_site"`
	GivenBy   string    `bun:"given_by,notnull"`
	GivenAt   time.Time `bun:"given_at,nullzero"`
	// ExpectedBy is the product that expects it, for an object no report
	// brought; empty for one of the estate. ExpectedNames are what it may
	// be reported under, besides its name.
	ExpectedBy    string   `bun:"expected_by,notnull"`
	ExpectedNames []string `bun:"expected_names,type:jsonb,notnull"`
	// Gone is set once sources saw it and none does any more; of an
	// expected one, once nobody expects it or it is there.
	Gone        bool      `bun:"gone,notnull"`
	FirstSeenAt time.Time `bun:"first_seen_at,notnull"`
	LastSeenAt  time.Time `bun:"last_seen_at,notnull"`
	// ChangedAt is written by the database alone (Repository.Touch).
	ChangedAt time.Time `bun:"changed_at,notnull"`
}

// Relation is how one object relates to another, as Source last
// brought it at SeenAt.
type Relation struct {
	bun.BaseModel `bun:"table:estate_relations,alias:er"`

	FromID string         `bun:"from_id,pk"`
	ToID   string         `bun:"to_id,pk"`
	Kind   string         `bun:"kind,pk"`
	Attrs  map[string]any `bun:"attrs,type:jsonb,notnull"`
	Source string         `bun:"source,notnull"`
	SeenAt time.Time      `bun:"seen_at,notnull"`
}

// Presence is a stretch of time a source saw an object: from Since
// until the complete report that no longer carried it; still, while
// Until is zero.
type Presence struct {
	bun.BaseModel `bun:"table:estate_presence,alias:ep"`

	ObjectID string    `bun:"object_id,pk"`
	Source   string    `bun:"source,pk"`
	Since    time.Time `bun:"since,pk"`
	Until    time.Time `bun:"until,nullzero"`
	SeenAt   time.Time `bun:"seen_at,notnull"`
}

// Package is a package an object has now. SourceName and SourceVersion
// are the package the system built it from; empty when nobody said.
type Package struct {
	bun.BaseModel `bun:"table:estate_packages,alias:epk"`

	ObjectID      string `bun:"object_id,pk"`
	Name          string `bun:"name,pk"`
	Version       string `bun:"version,pk"`
	Arch          string `bun:"arch,pk"`
	SourceName    string `bun:"source_name,notnull"`
	SourceVersion string `bun:"source_version,notnull"`
}

// Label is a key and a value people and products put on an object. No
// source brings one: what a source calls a label is an attribute.
type Label struct {
	bun.BaseModel `bun:"table:estate_labels,alias:elb"`

	ObjectID string `bun:"object_id,pk"`
	Key      string `bun:"key,pk"`
	Value    string `bun:"value,notnull"`
}

// Waiting is a relation whose ends are not all in the estate yet, kept
// under the names it was given, with who brought it.
type Waiting struct {
	bun.BaseModel `bun:"table:estate_waiting,alias:ew"`

	FromID string         `bun:"from_id,pk"`
	ToID   string         `bun:"to_id,pk"`
	Kind   string         `bun:"kind,pk"`
	Attrs  map[string]any `bun:"attrs,type:jsonb,notnull"`
	Source string         `bun:"source,notnull"`
	At     time.Time      `bun:"at,notnull"`
}

// Landed is a connector task whose reports were taken in, or could not
// be: Error says why, and the task is not read again.
type Landed struct {
	bun.BaseModel `bun:"table:estate_landed,alias:el"`

	TaskID    uuid.UUID `bun:"task_id,pk,type:uuid"`
	LandedAt  time.Time `bun:"landed_at,notnull"`
	Objects   int       `bun:"objects,notnull"`
	Relations int       `bun:"relations,notnull"`
	Waiting   int       `bun:"waiting,notnull"`
	// Added are the objects it brought that nobody had; Changed those
	// of the rest that stand otherwise since.
	Added   int    `bun:"added,notnull"`
	Changed int    `bun:"changed,notnull"`
	Missing int    `bun:"missing,notnull"`
	Error   string `bun:"error,notnull"`
}
