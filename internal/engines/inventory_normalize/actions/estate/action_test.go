// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package estate

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/aurelion-solutions/backplane/internal/core/orchestrator/registry"
	"github.com/aurelion-solutions/backplane/internal/integrations/connectors/tasks"
	"github.com/aurelion-solutions/backplane/internal/integrations/connectors/wire"
	inventory "github.com/aurelion-solutions/backplane/internal/inventory/estate"
	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

var t0 = time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)

// fakeTasks answers as the tasks repository does: those ended at a
// moment or later, in the order they ended.
type fakeTasks struct {
	tasks   []*tasks.Task
	results map[uuid.UUID][]*tasks.Result
}

func (f *fakeTasks) List(_ context.Context, filter tasks.ListFilter) ([]*tasks.Task, error) {
	out := []*tasks.Task{}
	for _, t := range f.tasks {
		if !t.FinishedAt.Before(filter.EndedSince) && len(out) < filter.Limit {
			out = append(out, t)
		}
	}
	return out, nil
}

func (f *fakeTasks) Results(_ context.Context, id uuid.UUID) ([]*tasks.Result, error) {
	return f.results[id], nil
}

func (f *fakeTasks) add(operation string, endedAfter time.Duration, reports ...string) uuid.UUID {
	t := &tasks.Task{ID: uuid.New(), Operation: operation, Status: wire.StatusOK, SentAt: t0, FinishedAt: t0.Add(endedAfter)}
	f.tasks = append(f.tasks, t)
	for _, r := range reports {
		f.results[t.ID] = append(f.results[t.ID], &tasks.Result{TaskID: t.ID, Status: wire.StatusOK, Report: json.RawMessage(r)})
	}
	return t.ID
}

// fakeEstate keeps what was landed and refused, by task.
type fakeEstate struct {
	readTo  time.Time
	landed  map[uuid.UUID]int
	reports map[uuid.UUID][]*inventory.Report
	refused map[uuid.UUID]string
}

func (f *fakeEstate) ReadTo(context.Context, bun.IDB) (time.Time, error) { return f.readTo, nil }

func (f *fakeEstate) SetReadTo(_ context.Context, _ bun.IDB, to time.Time) error {
	f.readTo = to
	return nil
}

func (f *fakeEstate) Landed(_ context.Context, _ bun.IDB, ids []uuid.UUID) (map[uuid.UUID]bool, error) {
	out := map[uuid.UUID]bool{}
	for _, id := range ids {
		_, landed := f.landed[id]
		_, refused := f.refused[id]
		out[id] = landed || refused
	}
	return out, nil
}

func (f *fakeEstate) Land(_ context.Context, _ bun.IDB, in inventory.Landing) (inventory.Tally, error) {
	f.landed[in.TaskID] += len(in.Reports)
	if f.reports != nil {
		f.reports[in.TaskID] = append(f.reports[in.TaskID], in.Reports...)
	}
	return inventory.Tally{}, nil
}

func (f *fakeEstate) Refuse(_ context.Context, _ bun.IDB, task uuid.UUID, why string) error {
	f.refused[task] = why
	return nil
}

func run(t *testing.T, deps Deps) Result {
	t.Helper()
	res, err := New(deps)(Args{}, registry.ActionContext{Ctx: context.Background(), Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	return res
}

const report = `{"source":"s","complete":true,"objects":[{"id":"s:a","kind":"host","name":"a","attrs":{}}],"relations":[]}`

func TestLandsEachEndedCollectOnce(t *testing.T) {
	ts := &fakeTasks{results: map[uuid.UUID][]*tasks.Result{}}
	est := &fakeEstate{landed: map[uuid.UUID]int{}, refused: map[uuid.UUID]string{}}
	deps := Deps{Tasks: ts, Estate: est}
	collect1 := ts.add("collect", time.Second, report, report)
	probe := ts.add("probe", 2*time.Second, `{"reachable":true}`)

	if res := run(t, deps); res.Landed != 1 || res.Refused != 0 {
		t.Fatalf("first run = %+v, want the collect landed", res)
	}
	if est.landed[collect1] != 2 {
		t.Errorf("the collect brought %d reports, want one from each instance that answered", est.landed[collect1])
	}
	if _, read := est.landed[probe]; read {
		t.Error("a probe was landed as objects")
	}
	if !est.readTo.Equal(t0.Add(2 * time.Second)) {
		t.Errorf("reading got to %v, want when the last task ended", est.readTo)
	}

	collect2 := ts.add("collect", 3*time.Second, report)
	if res := run(t, deps); res.Landed != 1 {
		t.Fatalf("second run = %+v, want only the new collect landed", res)
	}
	if est.landed[collect1] != 2 || est.landed[collect2] != 1 {
		t.Errorf("landed = %v", est.landed)
	}
}

func TestAReportThatCannotBeReadIsRefusedAndNotReadAgain(t *testing.T) {
	ts := &fakeTasks{results: map[uuid.UUID][]*tasks.Result{}}
	est := &fakeEstate{landed: map[uuid.UUID]int{}, refused: map[uuid.UUID]string{}}
	deps := Deps{Tasks: ts, Estate: est}
	bad := ts.add("collect", time.Second, `{"source":"s","objects":[{"id":"a","kind":"spaceship","name":"a"}]}`)

	if res := run(t, deps); res.Refused != 1 || res.Landed != 0 {
		t.Fatalf("run = %+v, want the task refused", res)
	}
	if est.refused[bad] == "" || len(est.landed) != 0 {
		t.Errorf("refused = %v, landed = %v", est.refused, est.landed)
	}
	if res := run(t, deps); res.Read != 0 {
		t.Errorf("a refused task was read again: %+v", res)
	}
}

func TestASweepLandsWhatItFoundAsNetworkDevices(t *testing.T) {
	ts := &fakeTasks{results: map[uuid.UUID][]*tasks.Result{}}
	est := &fakeEstate{landed: map[uuid.UUID]int{}, reports: map[uuid.UUID][]*inventory.Report{}, refused: map[uuid.UUID]string{}}
	found := ts.add("sweep", time.Second, `{"found":[{"protocol":"snmpv3","id":"80001f88","enterprise":2011,"maker":"Huawei","addresses":["10.0.0.1","10.0.1.1"]}]}`)

	if res := run(t, Deps{Tasks: ts, Estate: est}); res.Landed != 1 {
		t.Fatalf("run = %+v, want the sweep landed", res)
	}
	got := est.reports[found]
	if len(got) != 1 || got[0].Complete || len(got[0].Objects) != 1 {
		t.Fatalf("reports = %+v, want one report, not complete, of one object", got)
	}
	o := got[0].Objects[0]
	if o.ID != "snmpv3:80001f88" || o.Kind != "netdevice" || o.Name != "Huawei 10.0.0.1" {
		t.Errorf("object = %+v, want the device known by what it answered with", o)
	}
	if addrs, _ := o.Attrs["addresses"].([]string); len(addrs) != 2 {
		t.Errorf("addresses = %v, want both the device answered on", o.Attrs["addresses"])
	}
}

func TestASweepFoundDeviceWithNoAddressIsRefused(t *testing.T) {
	ts := &fakeTasks{results: map[uuid.UUID][]*tasks.Result{}}
	est := &fakeEstate{landed: map[uuid.UUID]int{}, refused: map[uuid.UUID]string{}}
	bad := ts.add("sweep", time.Second, `{"found":[{"protocol":"snmpv3","id":"80001f88","addresses":[]}]}`)

	if res := run(t, Deps{Tasks: ts, Estate: est}); res.Refused != 1 {
		t.Fatalf("run = %+v, want the sweep refused", res)
	}
	if est.refused[bad] == "" {
		t.Error("the refusal says nothing")
	}
}
