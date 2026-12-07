// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package applications

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/google/uuid"

	"github.com/aurelion-solutions/backplane/internal/platform/secretmanagers"
)

// ErrNoConnector is returned for the target of an application no
// connector heard from serves: nobody has said what it holds.
var ErrNoConnector = errors.New("applications: no connector that carries the application's tags has been heard from")

// ErrConnectorsDisagree is returned when the connectors an application's
// tags choose are of more than one kind: each wants another target.
var ErrConnectorsDisagree = errors.New("applications: the connectors the application's tags choose are of different kinds")

// The types a target's field may have; FieldList is a list of strings.
const (
	FieldString  = "string"
	FieldInteger = "integer"
	FieldBoolean = "boolean"
	FieldList    = "list"
)

// TargetField is one field of a connector's target, as its heartbeat
// announces it. Secret fields are kept in the secret manager.
type TargetField struct {
	Name     string
	Type     string
	Secret   bool
	Required bool
}

// ConnectorTarget is what one connector says its target holds.
type ConnectorTarget struct {
	Kind       string
	LastSeenAt time.Time
	Fields     []TargetField
}

// TargetSource returns what each registered connector whose tags cover
// requiredTags says its target holds, online or not. Implemented by the
// connectors slice through an adapter in the composition root.
type TargetSource interface {
	TargetsForTags(ctx context.Context, requiredTags []string) ([]ConnectorTarget, error)
}

// TargetView is an application's target as a person sees it: every
// field its connector announces, the open ones with their value, the
// secret ones only as set or not.
type TargetView struct {
	Kind   string            `json:"kind"`
	Fields []TargetFieldView `json:"fields"`
}

// TargetFieldView is one field of TargetView. Value is left out for a
// secret field and for one not set.
type TargetFieldView struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Secret   bool   `json:"secret"`
	Required bool   `json:"required"`
	Set      bool   `json:"set"`
	Value    any    `json:"value,omitempty"`
}

// Targets reads and writes an application's target: the open fields in
// its config, the secret ones in the secret manager, as the connector
// its tags choose describes them.
type Targets struct {
	apps       *Service
	connectors TargetSource
}

// NewTargets wires the use case.
func NewTargets(apps *Service, connectors TargetSource) *Targets {
	return &Targets{apps: apps, connectors: connectors}
}

// Get returns the application's target. Errors: ErrNotFound,
// ErrNoConnector, ErrConnectorsDisagree.
func (t *Targets) Get(ctx context.Context, id uuid.UUID) (*TargetView, error) {
	app, desc, err := t.open(ctx, id)
	if err != nil {
		return nil, err
	}
	secrets, err := t.secretsOf(app)
	if err != nil {
		return nil, err
	}
	return view(desc, app.Config, secrets), nil
}

// Set writes the application's target from block, field by field as the
// connector describes them. Open fields are replaced: one left out is
// cleared. A secret field given is set, given null is cleared, left out
// is kept — so a password need not be typed again to change a host.
// Errors: ErrNotFound, ErrNoConnector, ErrConnectorsDisagree, ErrInvalid
// for a field the connector does not announce, of the wrong type, or a
// required one missing.
func (t *Targets) Set(ctx context.Context, id uuid.UUID, block map[string]any) (*TargetView, error) {
	app, desc, err := t.open(ctx, id)
	if err != nil {
		return nil, err
	}
	kept, err := t.secretsOf(app)
	if err != nil {
		return nil, err
	}
	config, secrets, err := split(desc, block, kept)
	if err != nil {
		return nil, err
	}
	updated, err := t.apps.Update(ctx, id, PatchPayload{Config: config, Secrets: secrets})
	if err != nil {
		return nil, err
	}
	return view(desc, updated.Config, secrets), nil
}

func (t *Targets) open(ctx context.Context, id uuid.UUID) (*Application, ConnectorTarget, error) {
	app, err := t.apps.Get(ctx, id)
	if err != nil {
		return nil, ConnectorTarget{}, err
	}
	found, err := t.connectors.TargetsForTags(ctx, app.RequiredConnectorTags)
	if err != nil {
		return nil, ConnectorTarget{}, err
	}
	desc, err := describe(found)
	return app, desc, err
}

// describe picks the description of the connectors an application's
// tags choose: they must be of one kind, and the one heard from last
// speaks for it. A connector never heard from has not said what it is: it is left out.
func describe(found []ConnectorTarget) (ConnectorTarget, error) {
	heard := make([]ConnectorTarget, 0, len(found))
	for _, c := range found {
		if !c.LastSeenAt.IsZero() {
			heard = append(heard, c)
		}
	}
	if len(heard) == 0 {
		return ConnectorTarget{}, ErrNoConnector
	}
	latest := heard[0]
	for _, c := range heard[1:] {
		if c.Kind != latest.Kind {
			return ConnectorTarget{}, fmt.Errorf("%w: %s and %s", ErrConnectorsDisagree, latest.Kind, c.Kind)
		}
		if c.LastSeenAt.After(latest.LastSeenAt) {
			latest = c
		}
	}
	return latest, nil
}

func (t *Targets) secretsOf(app *Application) (map[string]any, error) {
	if !app.HasSecrets || t.apps.secrets == nil {
		return map[string]any{}, nil
	}
	raw, err := t.apps.secrets.Get(SecretKey(app.ID))
	if errors.Is(err, secretmanagers.ErrNotFound) {
		return map[string]any{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("applications: read the secrets of %s: %w", app.ID, err)
	}
	out := map[string]any{}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, fmt.Errorf("applications: the secrets of %s are not a JSON object: %w", app.ID, err)
	}
	return out, nil
}

// split checks block against the description and returns the config and
// the secrets to keep. Keys the description does not name are dropped
// from both: the target is what the connector reads.
func split(desc ConnectorTarget, block, kept map[string]any) (config, secrets map[string]any, err error) {
	known := make(map[string]TargetField, len(desc.Fields))
	for _, f := range desc.Fields {
		known[f.Name] = f
	}
	var unknown []string
	for name := range block {
		if _, ok := known[name]; !ok {
			unknown = append(unknown, name)
		}
	}
	if unknown != nil {
		sort.Strings(unknown)
		return nil, nil, fmt.Errorf("%w: a %s target has no field %q", ErrInvalid, desc.Kind, unknown[0])
	}
	config, secrets = map[string]any{}, map[string]any{}
	for _, f := range desc.Fields {
		value, given := block[f.Name]
		if given && value != nil {
			if value, err = typed(f, value); err != nil {
				return nil, nil, err
			}
		}
		switch {
		case f.Secret && !given:
			if old, ok := kept[f.Name]; ok {
				secrets[f.Name] = old
			}
		case f.Secret && value != nil:
			secrets[f.Name] = value
		case !f.Secret && value != nil:
			config[f.Name] = value
		}
		into := config
		if f.Secret {
			into = secrets
		}
		if f.Required && !present(into[f.Name]) {
			return nil, nil, fmt.Errorf("%w: %s is required", ErrInvalid, f.Name)
		}
	}
	return config, secrets, nil
}

// typed checks a value against its field's type and returns it as kept:
// an integer as a whole number, a list as strings.
func typed(f TargetField, value any) (any, error) {
	bad := fmt.Errorf("%w: %s must be a %s", ErrInvalid, f.Name, f.Type)
	switch f.Type {
	case FieldString:
		if _, ok := value.(string); ok {
			return value, nil
		}
	case FieldBoolean:
		if _, ok := value.(bool); ok {
			return value, nil
		}
	case FieldInteger:
		if n, ok := value.(float64); ok && n == math.Trunc(n) {
			return int64(n), nil
		}
	case FieldList:
		items, ok := value.([]any)
		if !ok {
			return nil, bad
		}
		out := make([]string, 0, len(items))
		for _, item := range items {
			s, ok := item.(string)
			if !ok {
				return nil, bad
			}
			out = append(out, s)
		}
		return out, nil
	}
	return nil, bad
}

func present(value any) bool {
	switch v := value.(type) {
	case nil:
		return false
	case string:
		return v != ""
	case []string:
		return len(v) > 0
	case []any:
		return len(v) > 0
	}
	return true
}

func view(desc ConnectorTarget, config, secrets map[string]any) *TargetView {
	out := &TargetView{Kind: desc.Kind, Fields: make([]TargetFieldView, 0, len(desc.Fields))}
	for _, f := range desc.Fields {
		fv := TargetFieldView{Name: f.Name, Type: f.Type, Secret: f.Secret, Required: f.Required}
		if f.Secret {
			fv.Set = present(secrets[f.Name])
		} else if v, ok := config[f.Name]; ok && v != nil {
			fv.Set, fv.Value = true, v
		}
		out.Fields = append(out.Fields, fv)
	}
	return out
}
