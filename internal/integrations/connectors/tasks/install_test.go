// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package tasks

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/aurelion-solutions/backplane/internal/integrations/connectors"
	"github.com/google/uuid"
)

// agentDesk registers agents and keeps the packages offered.
type agentDesk struct {
	registered []string
	offered    []Offer
}

func (d *agentDesk) RegisterAgent(_ context.Context, name string) (string, error) {
	d.registered = append(d.registered, name)
	return "registration-of-" + name, nil
}

func (d *agentDesk) AgentPackages(context.Context) ([]Offer, error) { return d.offered, nil }

func installFixture(t *testing.T, offered ...Offer) (*Service, *agentDesk, *queue, fakeConnector) {
	t.Helper()
	linux := newConnector(t, "linux.msk-1", 0x04)
	inst := linux.instance("linux")
	inst.Operations = []string{"collect", OperationInstall}
	reg := registry{rows: map[string]*connectors.ConnectorInstance{linux.name: inst}}
	apps := catalog{"web1": {Code: "web1", Tags: []string{"linux"}, Input: json.RawMessage(`{"hosts":["10.0.0.5"],"key":"k"}`), Active: true}}
	q := &queue{}
	svc, err := NewService(&memRepo{tasks: map[uuid.UUID]*Task{}}, reg, apps, q, centerKey, func() time.Time { return testNow })
	if err != nil {
		t.Fatal(err)
	}
	desk := &agentDesk{offered: offered}
	svc.Installs(desk, desk)
	return svc, desk, q, linux
}

func TestInstallSendsTheSystemsConnectorTheAgentsRegistrationAndEveryPackage(t *testing.T) {
	deb := Offer{Name: "aurelion-agent_0.2.0-1_amd64.deb", Format: "deb", Arch: "amd64", Version: "0.2.0", SHA256: "ab", Size: 10}
	svc, desk, q, linux := installFixture(t, deb)

	task, err := svc.Install(context.Background(), "web1")
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	if task.Operation != OperationInstall || task.Connector != linux.name || task.TargetName != "web1" {
		t.Errorf("task = %+v, want an install for web1 sent to its connector", task)
	}
	if len(desk.registered) != 1 || desk.registered[0] != "agent.web1" {
		t.Errorf("registered = %v, want the agent of web1", desk.registered)
	}
	_, _, raw := linux.open(t, q.sent[0])
	var target struct {
		Hosts        []string `json:"hosts"`
		Registration string   `json:"registration"`
		Packages     []Offer  `json:"packages"`
	}
	if err := json.Unmarshal(raw, &target); err != nil {
		t.Fatal(err)
	}
	if len(target.Hosts) != 1 || target.Registration != "registration-of-agent.web1" || len(target.Packages) != 1 || target.Packages[0] != deb {
		t.Errorf("the connector got %s", raw)
	}
}

func TestInstallWithNoAgentPackageRegistersNothing(t *testing.T) {
	svc, desk, q, _ := installFixture(t)

	if _, err := svc.Install(context.Background(), "web1"); !errors.Is(err, ErrNoAgentPackage) {
		t.Errorf("err = %v, want ErrNoAgentPackage", err)
	}
	if len(desk.registered) != 0 || len(q.sent) != 0 {
		t.Errorf("registered %v, sent %d: want nothing done", desk.registered, len(q.sent))
	}
}
