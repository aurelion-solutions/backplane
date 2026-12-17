// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Package itsm speaks to an outside system that keeps incidents — Jira
// Service Management, ServiceNow, BMC Helix ITSM. One is in use at a time,
// named in the settings; with none, the backplane keeps incidents itself
// (inventory/incidents).
package itsm

import (
	"context"
	"time"
)

// Person is someone of the system's an incident is put to.
type Person struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Group is a group of the system's an incident is put to: a ServiceNow
// assignment group, a BMC support group.
type Group struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Incident is an incident as the system has it.
type Incident struct {
	// Ref is what the system's API calls it by: a sys_id, an issue id, an
	// Incident Number.
	Ref string
	// Number is what it is shown by there: INC0010001, OPS-12.
	Number string
	// URL is where it is shown there; empty when the system gives no link.
	URL         string
	Title       string
	Description string
	// Stage is its status, with the reason when the system gives one:
	// «On Hold — Awaiting Vendor».
	Stage string
	// Closed is whether the system counts it as done.
	Closed   bool
	Group    *Group
	Assignee *Person
	// MovedBy is who moved it to the stage it is in, by name; who changed
	// it last when the system does not say that.
	MovedBy   string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Draft is an incident to be opened there. Group and Assignee are ids of
// the system's own, empty for none.
type Draft struct {
	Title       string
	Description string
	Group       string
	Assignee    string
}

// Choice is one of the values an ask may be given, and what it is shown as.
type Choice struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// Ask is something a move asks to be told: the code an incident is
// resolved with, say.
type Ask struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Required bool   `json:"required"`
	// Choices are the values it may be given; nil for free text.
	Choices []Choice `json:"choices"`
}

// Way is a way an incident may move from the stage it is in.
type Way struct {
	ID string `json:"id"`
	// To is the stage it leads to, and Closes whether that one is closed.
	To     string `json:"to"`
	Closes bool   `json:"closes"`
	Asks   []Ask  `json:"asks"`
}

// System is an outside system. Every change answers the incident as the
// system has it after the change. A refusal, or no answer, is a
// *RefusedError in the system's own words.
type System interface {
	// Name is what the system goes by on the screens: Jira, ServiceNow.
	Name() string
	// HasGroups is whether it puts an incident to a group as well as to a
	// person.
	HasGroups() bool

	Open(ctx context.Context, d Draft) (*Incident, error)
	// Get answers nil when the system has none by that ref.
	Get(ctx context.Context, ref string) (*Incident, error)
	// Changed answers, of the incidents of these refs, those changed at or
	// after since; every one of them when since is zero.
	Changed(ctx context.Context, refs []string, since time.Time) ([]*Incident, error)

	// Ways are those the incident may take from the stage it is in now.
	Ways(ctx context.Context, i *Incident) ([]Way, error)
	// Move takes it that way, told what the way asks by the asks' keys.
	Move(ctx context.Context, i *Incident, w Way, told map[string]string) (*Incident, error)
	// Assign puts it to a person by id, or to nobody when empty.
	Assign(ctx context.Context, i *Incident, person string) (*Incident, error)
	// PutToGroup puts it to a group by id, or to none when empty. Its
	// assignee is let go: one of a group stays in it.
	PutToGroup(ctx context.Context, i *Incident, group string) (*Incident, error)
	Retitle(ctx context.Context, i *Incident, title string) (*Incident, error)
	Describe(ctx context.Context, i *Incident, description string) (*Incident, error)

	// People finds whom an incident may be put to by a part of the name, of
	// one group's when it is named.
	People(ctx context.Context, part string, limit int, group string) ([]Person, error)
	// PersonByEmail answers nil when no one person has the email.
	PersonByEmail(ctx context.Context, email string) (*Person, error)
	// Groups finds groups by a part of the name.
	Groups(ctx context.Context, part string, limit int) ([]Group, error)
}

// RefusedError is the system's refusal, or that it did not answer. It is
// told to the person who asked, and never holds a credential.
type RefusedError struct {
	Said string
	// Status is what the system answered; 0 when it did not.
	Status int
}

func (e *RefusedError) Error() string { return e.Said }
