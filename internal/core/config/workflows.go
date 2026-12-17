// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package config

import "github.com/aurelion-solutions/backplane/internal/platform/secretmanagers"

// Workflows is the settings of the workflows.
type Workflows struct {
	// Secrets are what a workflow's file names as ${secrets.<name>}. The
	// worker fills them in just before it calls an outside service.
	Secrets map[string]string `json:"secrets"`
}

func loadWorkflows(sm secretmanagers.Manager) (Workflows, error) {
	var w Workflows
	return w, decodeOptional(sm, "workflows", &w)
}
