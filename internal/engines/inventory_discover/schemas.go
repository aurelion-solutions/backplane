// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package inventory_discover

import (
	"fmt"
	"strings"

	"github.com/google/uuid"
)

// FetchPayload is the POST /discover/runs body.
type FetchPayload struct {
	// ApplicationID is the application to collect from: its task goes to
	// the connector its tags choose, with its whole input.
	ApplicationID string `json:"application_id"`
	Operation     string `json:"operation"`
	DatasetType   string `json:"dataset_type"`
	// Payload adds fields to the task's input; where the application's
	// own input names one, the application's stands.
	Payload map[string]any `json:"payload,omitempty"`
}

// Validate enforces envelope shape.
func (p FetchPayload) Validate() error {
	if _, err := uuid.Parse(strings.TrimSpace(p.ApplicationID)); err != nil {
		return fmt.Errorf("%w: application_id must be an application's id", ErrInvalidEnvelope)
	}
	if err := validateIdentifier("operation", p.Operation, 128); err != nil {
		return err
	}
	if err := validateIdentifier("dataset_type", p.DatasetType, 128); err != nil {
		return err
	}
	return nil
}

// ListResponse is the GET /discover/runs envelope.
type ListResponse struct {
	Items  []*DiscoverRun `json:"items"`
	Total  int            `json:"total"`
	Limit  int            `json:"limit"`
	Offset int            `json:"offset"`
}

func validateIdentifier(field, value string, maxLen int) error {
	t := strings.TrimSpace(value)
	if t == "" {
		return fmt.Errorf("%w: %s is required", ErrInvalidEnvelope, field)
	}
	if len(t) > maxLen {
		return fmt.Errorf("%w: %s must be at most %d characters", ErrInvalidEnvelope, field, maxLen)
	}
	return nil
}
