// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package send

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/aurelion-solutions/backplane/internal/core/orchestrator/registry"
	"github.com/aurelion-solutions/backplane/internal/integrations/connectors/tasks"
)

// catalog is the applications slice: the tags of each application in
// service, by code.
type catalog map[string][]string

func (c catalog) Carrying(_ context.Context, tags []string) ([]string, error) {
	out := []string{}
	for code, own := range c {
		carries := true
		for _, tag := range tags {
			carries = carries && slices.Contains(own, tag)
		}
		if carries {
			out = append(out, code)
		}
	}
	slices.Sort(out)
	return out, nil
}

// outbox is the tasks slice: what was sent, the connector each
// application's tasks go to, and the applications it cannot send to.
type outbox struct {
	sent []tasks.SendRequest
	to   map[string]string
	away map[string]string
}

func (o *outbox) Send(_ context.Context, req tasks.SendRequest) (*tasks.Task, error) {
	if why, ok := o.away[req.Application]; ok {
		return nil, errors.New(why)
	}
	o.sent = append(o.sent, req)
	return &tasks.Task{ID: uuid.New(), Connector: o.to[req.Application]}, nil
}

var estate = catalog{
	"web01": {"linux", "msk"},
	"web02": {"linux", "msk", "dmz"},
	"web03": {"linux", "spb"},
	"jira":  {"jira"},
}

var run = registry.ActionContext{Ctx: context.Background(), PipelineRunID: uuid.MustParse("019b0000-0000-7000-8000-000000000001")}

func TestEveryApplicationWithTheTagsGetsATaskUnderTheRunsID(t *testing.T) {
	out := &outbox{to: map[string]string{"web01": "linux.msk-1", "web02": "linux.msk-2"}}
	res, err := New(Deps{Applications: estate, Tasks: out})(Args{Operation: "collect", Tags: []string{"msk", "linux"}}, run)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Sent) != 2 || len(res.Failed) != 0 || res.Sent[1].Application != "web02" || res.Sent[1].Connector != "linux.msk-2" {
		t.Fatalf("result %+v", res)
	}
	for _, req := range out.sent {
		if req.Operation != "collect" || req.CorrelationID != run.PipelineRunID.String() || req.Connector != "" || len(req.Tags) != 0 {
			t.Fatalf("sent %+v", req)
		}
	}
}

func TestAnApplicationThatCannotBeSentToDoesNotStopTheOthers(t *testing.T) {
	out := &outbox{away: map[string]string{"gone": "application not found", "jira": "no connector carries the tags jira"}}
	res, err := New(Deps{Applications: estate, Tasks: out})(Args{Operation: "collect", Applications: []string{"gone", "web01", "jira"}}, run)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Sent) != 1 || res.Sent[0].Application != "web01" || res.Sent[0].TaskID == "" {
		t.Fatalf("sent %+v", res.Sent)
	}
	if len(res.Failed) != 2 || res.Failed[1].Application != "jira" || !strings.Contains(res.Failed[1].Error, "no connector carries") {
		t.Fatalf("failed %+v", res.Failed)
	}
}

func TestAStepThatSentNothingFails(t *testing.T) {
	for name, args := range map[string]Args{
		"no application has the tags": {Operation: "collect", Tags: []string{"windows"}},
		"none could be sent to":       {Operation: "collect", Applications: []string{"gone"}},
		"neither is named":            {Operation: "collect"},
		"both are named":              {Operation: "collect", Tags: []string{"linux"}, Applications: []string{"web01"}},
		"no operation":                {Applications: []string{"web01"}},
	} {
		t.Run(name, func(t *testing.T) {
			out := &outbox{away: map[string]string{"gone": "application not found"}}
			if _, err := New(Deps{Applications: estate, Tasks: out})(args, run); err == nil || len(out.sent) != 0 {
				t.Fatalf("err %v, sent %d", err, len(out.sent))
			}
		})
	}
}

func TestAProcessThatCannotSignSaysWhy(t *testing.T) {
	_, err := New(Deps{Applications: estate, Unable: "the signing key is not set"})(Args{Operation: "collect", Applications: []string{"web01"}}, run)
	if err == nil || !strings.Contains(err.Error(), "the signing key is not set") {
		t.Fatalf("got %v", err)
	}
}
