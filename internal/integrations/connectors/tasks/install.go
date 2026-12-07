// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package tasks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

// OperationInstall puts the agent on the machine a system is.
const OperationInstall = "install"

// ErrNoAgentPackage is an install asked for with no agent package kept.
var ErrNoAgentPackage = errors.New("tasks: no agent package is kept: add one first")

// Offer is an agent package a connector may install: the machine it is
// for, and the hash and size it is asked for by.
type Offer struct {
	Name    string `json:"name"`
	Format  string `json:"format"`
	Arch    string `json:"arch"`
	Version string `json:"version"`
	SHA256  string `json:"sha256"`
	Size    int64  `json:"size"`
}

// Agents registers the agent of a system and gives its registration
// string; a name registered before is registered anew.
type Agents interface {
	RegisterAgent(ctx context.Context, name string) (string, error)
}

// Offers are the agent packages kept, each with the machine it is for.
type Offers interface {
	AgentPackages(ctx context.Context) ([]Offer, error)
}

// Installs lets agents be installed: names the registrar and the
// packages offered.
func (s *Service) Installs(agents Agents, offers Offers) {
	s.agents, s.offers = agents, offers
}

// AgentName is what the agent on a system is registered as.
func AgentName(code string) string { return "agent." + code }

// Install puts the agent on the machine the application is: registers
// the agent anew as agent.<code> and sends the application's connector
// an install task with the registration and every agent package kept;
// the connector takes the one for the machine's platform.
//
// Errors: ErrApplicationNotFound, ErrNoAgentPackage, and those of Send.
func (s *Service) Install(ctx context.Context, application string) (*Task, error) {
	if s.agents == nil || s.offers == nil {
		return nil, fmt.Errorf("%w: agents are not installed from here", ErrInvalidTask)
	}
	app, err := s.application(ctx, application)
	if err != nil {
		return nil, err
	}
	offered, err := s.offers.AgentPackages(ctx)
	if err != nil {
		return nil, err
	}
	if len(offered) == 0 {
		return nil, ErrNoAgentPackage
	}
	registration, err := s.agents.RegisterAgent(ctx, AgentName(app.Code))
	if err != nil {
		return nil, err
	}
	target, err := json.Marshal(map[string]any{"registration": registration, "packages": offered})
	if err != nil {
		return nil, err
	}
	return s.Send(ctx, SendRequest{Application: application, Operation: OperationInstall, Target: target})
}
