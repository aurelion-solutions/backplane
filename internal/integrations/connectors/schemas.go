// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package connectors

import "github.com/aurelion-solutions/backplane/internal/integrations/connectors/wire"

// RegisterRequest is the body of POST /connector-instances.
type RegisterRequest struct {
	// Name is what the connector is registered under: its queue, its
	// routing key and its instance_id.
	Name string `json:"name"`
	// Tags say what the connector may be sent: a task goes only to a
	// connector that carries every tag asked for. Left out, a name
	// registered before keeps the tags it has.
	Tags []string `json:"tags"`
}

// TagsRequest is the body of PATCH /connector-instances/:instance_id.
type TagsRequest struct {
	// Tags take the place of the ones the connector has; [] leaves it
	// with none.
	Tags []string `json:"tags"`
}

// InstanceWire is the JSON shape returned by the connector-instances
// endpoints. Kept exported because cross-slice adapters (e.g. the
// applications matching endpoint) need to serialise the same shape.
// It carries no key material.
type InstanceWire struct {
	ID         string   `json:"id"`
	InstanceID string   `json:"instance_id"`
	Kind       string   `json:"kind"`
	Software   string   `json:"software"`
	Tags       []string `json:"tags"`
	Operations []string `json:"operations"`
	// EveryInstance is set for a connector whose every running instance
	// takes each task and answers for itself.
	EveryInstance bool `json:"every_instance"`
	// Target is what a target of the connector holds, as its last
	// heartbeat said: [] until the first one.
	Target   []wire.TargetField `json:"target"`
	IsOnline bool               `json:"is_online"`
	// LastSeenAt is null until the first heartbeat is accepted.
	LastSeenAt *string `json:"last_seen_at"`
	CreatedAt  string  `json:"created_at"`
	UpdatedAt  string  `json:"updated_at"`
}

// RegisterResponse is the answer to a registration: the instance and
// its registration string. The string is shown this once — the
// backplane does not keep it and cannot show it again.
type RegisterResponse struct {
	InstanceWire
	Registration string `json:"registration"`
}

const wireTime = "2006-01-02T15:04:05.999999Z07:00"

// NewInstanceWire converts a domain instance into the JSON shape.
func NewInstanceWire(inst *ConnectorInstance) InstanceWire {
	out := InstanceWire{
		ID:            inst.ID.String(),
		InstanceID:    inst.InstanceID,
		Kind:          inst.Kind,
		Software:      inst.Software,
		Tags:          orEmpty(inst.Tags),
		Operations:    orEmpty(inst.Operations),
		EveryInstance: inst.EveryInstance,
		Target:        orNoFields(inst.Target),
		IsOnline:      inst.IsOnline(),
		CreatedAt:     inst.CreatedAt.UTC().Format(wireTime),
		UpdatedAt:     inst.UpdatedAt.UTC().Format(wireTime),
	}
	if !inst.LastSeenAt.IsZero() {
		seen := inst.LastSeenAt.UTC().Format(wireTime)
		out.LastSeenAt = &seen
	}
	return out
}

func orEmpty(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}
