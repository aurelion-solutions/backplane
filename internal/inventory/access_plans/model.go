// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package access_plans

import (
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// Where a plan is.
const (
	PlanWaiting    = "waiting"    // for a person's approval
	PlanReady      = "ready"      // being carried out, or an item waits for its day
	PlanDone       = "done"       // every item is over
	PlanFailed     = "failed"     // an item failed; carrying it out again tries it again
	PlanSuperseded = "superseded" // a later plan of the principal took its place
)

// Where an item is.
const (
	ItemPlanned = "planned"
	ItemDoing   = "doing" // sent to the connector, or about to be
	ItemDone    = "done"
	ItemFailed  = "failed"
	ItemDropped = "dropped" // no longer wanted when its turn came
)

// What an item does to an account.
const (
	OpCreate  = "create"
	OpBlock   = "block"
	OpUnblock = "unblock"
	OpDelete  = "delete"
)

// Plan is what is to be done for one principal.
type Plan struct {
	bun.BaseModel `bun:"table:access_plans,alias:ap"`

	ID          uuid.UUID `bun:"id,pk,type:uuid"        json:"id"`
	PrincipalID uuid.UUID `bun:"principal_id,type:uuid" json:"principal_id"`
	// Cause is what the plan was made for; asked for again by the same
	// cause, it is the same plan.
	Cause         string     `bun:"cause"                  json:"-"`
	Status        string     `bun:"status"                 json:"status"`
	NeedsApproval bool       `bun:"needs_approval"         json:"needs_approval"`
	ApprovedBy    string     `bun:"approved_by"            json:"approved_by,omitempty"`
	ApprovedAt    *time.Time `bun:"approved_at"            json:"approved_at,omitempty"`
	// LeftOut says what the plan does not do and a person may expect.
	LeftOut   []string  `bun:"left_out,type:jsonb"    json:"left_out"`
	CreatedAt time.Time `bun:"created_at"             json:"created_at"`
	UpdatedAt time.Time `bun:"updated_at"             json:"updated_at"`

	Items []*Item `bun:"rel:has-many,join:id=plan_id" json:"items"`
}

// Item is one change of one account.
type Item struct {
	bun.BaseModel `bun:"table:access_plan_items,alias:api"`

	ID            uuid.UUID `bun:"id,pk,type:uuid"          json:"id"`
	PlanID        uuid.UUID `bun:"plan_id,type:uuid"        json:"-"`
	Place         int       `bun:"place"                    json:"-"`
	ApplicationID uuid.UUID `bun:"application_id,type:uuid" json:"application_id"`
	// Application and ApplicationName are the system's code and name.
	Application     string `bun:"application,scanonly"      json:"application"`
	ApplicationName string `bun:"application_name,scanonly" json:"application_name"`
	Operation       string `bun:"operation"                 json:"operation"`
	Username        string `bun:"username"                  json:"username"`
	// Descriptor is all a connector is told of an account to make.
	Descriptor map[string]any `bun:"descriptor,type:jsonb"     json:"descriptor,omitempty"`
	Reasons    []Reason       `bun:"reasons,type:jsonb"        json:"reasons"`
	// NotBefore is the day of an item whose time has not come; nil for now.
	NotBefore *time.Time `bun:"not_before"                json:"not_before,omitempty"`
	Status    string     `bun:"status"                    json:"status"`
	// Note says why the item failed or was dropped.
	Note string `bun:"note"                      json:"note,omitempty"`
	// Asked says the connector was asked, whatever came of it.
	Asked     bool      `bun:"asked"                     json:"-"`
	Failures  int       `bun:"failures"                  json:"-"`
	UpdatedAt time.Time `bun:"updated_at"                json:"updated_at"`
}

// Reason is why an account is to be so: an initiative, or that there is
// none any more.
type Reason struct {
	Kind  string     `json:"kind"`
	Rule  string     `json:"rule,omitempty"`
	Until *time.Time `json:"until,omitempty"`
}

// KindNone is the reason of an item that takes away what nothing gives.
const KindNone = "none"

// TakesAway says whether the item leaves the principal with less.
func (i *Item) TakesAway() bool { return i.Operation == OpBlock || i.Operation == OpDelete }

// Open says whether something is still to be done of the item.
func (i *Item) Open() bool { return i.Status != ItemDone && i.Status != ItemDropped }

// Due says whether the item's time has come.
func (i *Item) Due(now time.Time) bool {
	return i.Open() && (i.NotBefore == nil || !now.Before(*i.NotBefore))
}
