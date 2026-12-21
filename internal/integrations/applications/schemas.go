// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package applications

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"
)

// codeRe enforces a kebab/snake-friendly slug pattern: starts with
// lower-alnum, rest may include lower-alnum, underscore, hyphen.
var codeRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// CreatePayload is the POST /applications body.
type CreatePayload struct {
	Name   string         `json:"name"`
	Code   string         `json:"code"`
	Config map[string]any `json:"config,omitempty"`
	// Secrets is the secret half of a task's input: kept by the secret
	// manager and never shown.
	Secrets               map[string]any `json:"secrets,omitempty"`
	RequiredConnectorTags []string       `json:"required_connector_tags,omitempty"`
	IsActive              *bool          `json:"is_active,omitempty"`
	// ObjectID makes the system of an estate object found: its addresses
	// are the hosts of the config, unless the config names some.
	ObjectID *string `json:"object_id,omitempty"`
	// EnvironmentID and ModuleID make it an instance of that module in
	// that environment. Both or neither; the module's system must stand
	// there.
	EnvironmentID *uuid.UUID `json:"environment_id,omitempty"`
	ModuleID      *uuid.UUID `json:"module_id,omitempty"`
}

// Validate enforces the wire contract before the service layer runs.
func (p CreatePayload) Validate() error {
	name := strings.TrimSpace(p.Name)
	if name == "" || len(name) > 255 {
		return fmt.Errorf("%w: name must be 1..255 characters", ErrInvalid)
	}
	if !codeRe.MatchString(p.Code) {
		return fmt.Errorf("%w: code must match %s", ErrInvalid, codeRe.String())
	}
	if (p.EnvironmentID == nil) != (p.ModuleID == nil) {
		return fmt.Errorf("%w: an instance names both its environment_id and its module_id", ErrInvalid)
	}
	return nil
}

// PatchPayload is the PATCH /applications/{id} body. Every field is
// optional; the service rejects a payload with no fields set.
type PatchPayload struct {
	Name   *string        `json:"name,omitempty"`
	Code   *string        `json:"code,omitempty"`
	Config map[string]any `json:"config,omitempty"`
	// Secrets take the place of the ones kept; {} forgets them. Left
	// out, the secrets kept stay as they are.
	Secrets               map[string]any `json:"secrets,omitempty"`
	RequiredConnectorTags []string       `json:"required_connector_tags,omitempty"`
	IsActive              *bool          `json:"is_active,omitempty"`
}

// HasAny reports whether at least one mutable field is set.
func (p PatchPayload) HasAny() bool {
	return p.Name != nil || p.Code != nil || p.Config != nil || p.Secrets != nil ||
		p.RequiredConnectorTags != nil || p.IsActive != nil
}

// Validate enforces field constraints on the present fields only.
func (p PatchPayload) Validate() error {
	if !p.HasAny() {
		return ErrNoFields
	}
	if p.Name != nil {
		name := strings.TrimSpace(*p.Name)
		if name == "" || len(name) > 255 {
			return fmt.Errorf("%w: name must be 1..255 characters", ErrInvalid)
		}
	}
	if p.Code != nil && !codeRe.MatchString(*p.Code) {
		return fmt.Errorf("%w: code must match %s", ErrInvalid, codeRe.String())
	}
	return nil
}
