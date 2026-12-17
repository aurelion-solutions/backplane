// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package incidents

import (
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"github.com/aurelion-solutions/backplane/internal/platform/itsm"
)

// own is the System of the incidents the backplane keeps itself.
const own = "local"

// Incident is one incident: the backplane's own, or the copy of one an
// outside system keeps.
type Incident struct {
	bun.BaseModel `bun:"table:incidents,alias:i"`

	ID       uuid.UUID `bun:"id,pk,type:uuid"`
	TenantID uuid.UUID `bun:"tenant_id,type:uuid,notnull"`
	// System is who keeps it: own, or the name of an outside system.
	System string `bun:"system,notnull"`
	// Number is what it is shown by: INC-1, or the outside system's own.
	Number string `bun:"number,notnull"`
	// Ref is what the outside system's API calls it by; empty for own.
	Ref string `bun:"ref,nullzero"`
	URL string `bun:"url,nullzero"`
	// Product is the OAuth client it was opened by.
	Product string `bun:"product,notnull"`
	// Key is the name a workflow keeps it under; empty when a person
	// opened it.
	Key         string `bun:"key,nullzero"`
	Title       string `bun:"title,notnull"`
	Description string `bun:"description,notnull"`
	Stage       string `bun:"stage,notnull"`
	Closed      bool   `bun:"closed,notnull"`
	// Graph is the version of the stage graph it was opened on and goes by
	// to its end; 0 for an outside system's.
	Graph int `bun:"graph,nullzero"`
	// Of its own, only the ids are kept, and a read fills the names in.
	TeamID       string    `bun:"team_id,nullzero"`
	TeamName     string    `bun:"team_name,nullzero"`
	AssigneeID   string    `bun:"assignee_id,nullzero"`
	AssigneeName string    `bun:"assignee_name,nullzero"`
	CreatedAt    time.Time `bun:"created_at,notnull"`
	UpdatedAt    time.Time `bun:"updated_at,notnull"`

	// Objects are what it touches, by id; the repository fills them on
	// every read.
	Objects []Object `bun:"-"`
}

// Object is something an incident touches, by its id in the product, with
// what is off on it, when a workflow says.
type Object struct {
	bun.BaseModel `bun:"table:incident_objects,alias:io"`

	IncidentID uuid.UUID `bun:"incident_id,pk,type:uuid" json:"-"`
	ID         string    `bun:"object,pk"                json:"id"`
	Note       string    `bun:"note,nullzero"            json:"note,omitempty"`
}

// Move is one move from stage to stage; From is nil for the opening.
type Move struct {
	bun.BaseModel `bun:"table:incident_moves,alias:im"`

	IncidentID uuid.UUID `bun:"incident_id,type:uuid" json:"-"`
	At         time.Time `bun:"at,notnull"            json:"at"`
	By         string    `bun:"moved_by,notnull"      json:"by"`
	From       *string   `bun:"from_stage"            json:"from"`
	To         string    `bun:"to_stage,notnull"      json:"to"`
}

// What an Edit changed.
const (
	EditTitle         = "title"
	EditDescription   = "description"
	EditTeam          = "team"
	EditAssignee      = "assignee"
	EditObjectAdded   = "object_added"
	EditObjectRemoved = "object_removed"
)

// Edit is a change made through the backplane to anything but the stage:
// the title or description as text, the team and assignee by the name they
// had, an object by its id; nil for none.
type Edit struct {
	bun.BaseModel `bun:"table:incident_edits,alias:ie"`

	IncidentID uuid.UUID `bun:"incident_id,type:uuid" json:"-"`
	At         time.Time `bun:"at,notnull"            json:"at"`
	By         string    `bun:"edited_by,notnull"     json:"by"`
	What       string    `bun:"what,notnull"          json:"what"`
	Before     *string   `bun:"before"                json:"before"`
	After      *string   `bun:"after"                 json:"after"`
}

// take brings the copy up to the incident as the outside system has it and
// reports whether anything was otherwise.
func (i *Incident) take(o *itsm.Incident) bool {
	was := *i
	i.Ref, i.Number, i.URL = o.Ref, o.Number, o.URL
	i.Title, i.Description = o.Title, o.Description
	i.Stage, i.Closed = o.Stage, o.Closed
	i.TeamID, i.TeamName, i.AssigneeID, i.AssigneeName = "", "", "", ""
	if o.Group != nil {
		i.TeamID, i.TeamName = o.Group.ID, o.Group.Name
	}
	if o.Assignee != nil {
		i.AssigneeID, i.AssigneeName = o.Assignee.ID, o.Assignee.Name
	}
	i.CreatedAt, i.UpdatedAt = o.CreatedAt, o.UpdatedAt
	return i.Ref != was.Ref || i.Number != was.Number || i.URL != was.URL ||
		i.Title != was.Title || i.Description != was.Description ||
		i.Stage != was.Stage || i.Closed != was.Closed ||
		i.TeamID != was.TeamID || i.TeamName != was.TeamName ||
		i.AssigneeID != was.AssigneeID || i.AssigneeName != was.AssigneeName ||
		!i.CreatedAt.Equal(was.CreatedAt) || !i.UpdatedAt.Equal(was.UpdatedAt)
}

// team is whom it is put to; nil for none, and for a team that is gone.
func (i *Incident) team() *itsm.Group {
	if i.TeamID == "" || i.TeamName == "" {
		return nil
	}
	return &itsm.Group{ID: i.TeamID, Name: i.TeamName}
}

func (i *Incident) assignee() *itsm.Person {
	switch {
	case i.AssigneeID == "":
		return nil
	case i.AssigneeName == "":
		return &itsm.Person{ID: i.AssigneeID, Name: "someone gone"}
	}
	return &itsm.Person{ID: i.AssigneeID, Name: i.AssigneeName}
}

// editsOf is what became otherwise from was to now. An outside system may
// have changed more than was asked: the assignee let go with the team, say.
func editsOf(was, now *Incident, by string, at time.Time) []Edit {
	var edits []Edit
	said := func(what string, before, after *string) {
		if before == nil && after == nil || before != nil && after != nil && *before == *after {
			return
		}
		edits = append(edits, Edit{IncidentID: now.ID, At: at, By: by, What: what, Before: before, After: after})
	}
	name := func(text string) *string {
		if text == "" {
			return nil
		}
		return &text
	}
	said(EditTitle, &was.Title, &now.Title)
	said(EditDescription, &was.Description, &now.Description)
	said(EditTeam, name(was.TeamName), name(now.TeamName))
	said(EditAssignee, name(was.AssigneeName), name(now.AssigneeName))
	for _, o := range now.Objects {
		if !holds(was.Objects, o.ID) {
			said(EditObjectAdded, nil, &o.ID)
		}
	}
	for _, o := range was.Objects {
		if !holds(now.Objects, o.ID) {
			said(EditObjectRemoved, &o.ID, nil)
		}
	}
	return edits
}

func holds(objects []Object, id string) bool {
	for _, o := range objects {
		if o.ID == id {
			return true
		}
	}
	return false
}
