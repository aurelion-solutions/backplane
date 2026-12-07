// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package inventory_discover

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/aurelion-solutions/backplane/internal/core/events"
	"github.com/google/uuid"
)

type memRepo struct{ runs map[uuid.UUID]*DiscoverRun }

func (r *memRepo) Insert(_ context.Context, run *DiscoverRun) error {
	c := *run
	r.runs[run.ID] = &c
	return nil
}

func (r *memRepo) Update(_ context.Context, run *DiscoverRun) error {
	c := *run
	r.runs[run.ID] = &c
	return nil
}

func (r *memRepo) SetConnector(_ context.Context, id uuid.UUID, connector string) error {
	r.runs[id].ConnectorInstanceID = connector
	return nil
}

func (r *memRepo) GetByID(_ context.Context, id uuid.UUID) (*DiscoverRun, error) {
	run, ok := r.runs[id]
	if !ok {
		return nil, ErrNotFound
	}
	c := *run
	return &c, nil
}

func (r *memRepo) GetByCorrelationID(_ context.Context, correlationID string) (*DiscoverRun, error) {
	for _, run := range r.runs {
		if run.CorrelationID == correlationID {
			c := *run
			return &c, nil
		}
	}
	return nil, ErrNotFound
}

func (r *memRepo) List(context.Context, int, int) ([]*DiscoverRun, int, error) {
	return nil, 0, nil
}

func (r *memRepo) TimeOut(_ context.Context, status RunStatus, before, now time.Time, why string) ([]*DiscoverRun, error) {
	var out []*DiscoverRun
	for _, run := range r.runs {
		if run.Status != status || !run.StartedAt.Before(before) {
			continue
		}
		run.Status, run.Error, run.CompletedAt = StatusTimedOut, &why, &now
		c := *run
		out = append(out, &c)
	}
	return out, nil
}

type dispatch struct {
	sent []Command
	err  error
}

func (d *dispatch) Dispatch(_ context.Context, cmd Command) (string, error) {
	d.sent = append(d.sent, cmd)
	if d.err != nil {
		return "", d.err
	}
	return "mock.msk-1", nil
}

type sink struct{ types []string }

func (s *sink) Emit(_ context.Context, env events.Envelope) error {
	s.types = append(s.types, env.EventType)
	return nil
}

type fixture struct {
	svc      *Service
	dispatch *dispatch
	sink     *sink
	clock    *time.Time
}

func newFixture() fixture {
	start := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	f := fixture{dispatch: &dispatch{}, sink: &sink{}, clock: &start}
	f.svc = NewService(Deps{
		Repo:       &memRepo{runs: map[uuid.UUID]*DiscoverRun{}},
		Dispatch:   f.dispatch,
		Sink:       f.sink,
		Now:        func() time.Time { return *f.clock },
		TakeWithin: 6 * time.Minute,
		EndWithin:  time.Hour,
	})
	return f
}

func (f fixture) later(d time.Duration) { *f.clock = f.clock.Add(d) }

func (f fixture) sweep(t *testing.T, run *DiscoverRun) *DiscoverRun {
	t.Helper()
	ctx := context.Background()
	if _, err := f.svc.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	got, err := f.svc.Get(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func (f fixture) fetch(t *testing.T) *DiscoverRun {
	t.Helper()
	run, err := f.svc.Fetch(context.Background(), FetchPayload{
		ApplicationID: ad.String(), Operation: "list_accounts", DatasetType: "accounts",
	})
	if err != nil {
		t.Fatal(err)
	}
	return run
}

var ad = uuid.MustParse("28f88f93-3502-4ef2-a820-d6399ce04df3")

func (f fixture) advance(t *testing.T, run *DiscoverRun, to RunStatus, why string) *DiscoverRun {
	t.Helper()
	ctx := context.Background()
	if err := f.svc.Advance(ctx, run.CorrelationID, to, why); err != nil {
		t.Fatal(err)
	}
	got, err := f.svc.Get(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestARunFollowsItsTaskToCompleted(t *testing.T) {
	f := newFixture()
	run := f.fetch(t)
	if run.Status != StatusDispatched || f.dispatch.sent[0].CorrelationID != run.CorrelationID ||
		f.dispatch.sent[0].ApplicationID != ad || run.ConnectorInstanceID != "mock.msk-1" {
		t.Fatalf("run %+v, sent %+v", run, f.dispatch.sent)
	}
	if kept, _ := f.svc.Get(context.Background(), run.ID); kept.ConnectorInstanceID != "mock.msk-1" || kept.ApplicationID != ad {
		t.Fatalf("kept %+v", kept)
	}

	if got := f.advance(t, run, StatusRunning, ""); got.Status != StatusRunning || got.CompletedAt != nil {
		t.Fatalf("after taken: %+v", got)
	}
	got := f.advance(t, run, StatusCompleted, "")
	if got.Status != StatusCompleted || got.CompletedAt == nil || got.Error != nil {
		t.Fatalf("after ok: %+v", got)
	}
	if last := f.sink.types[len(f.sink.types)-1]; last != EventRunCompleted {
		t.Fatalf("last event %q", last)
	}
}

func TestARunWhoseTaskDidNotEndOkFailsWithWhy(t *testing.T) {
	f := newFixture()
	run := f.fetch(t)

	// The connector refused without taking: no "running" in between.
	got := f.advance(t, run, StatusFailed, "the connector answered refused: unknown operation")
	if got.Status != StatusFailed || got.CompletedAt == nil || got.Error == nil || *got.Error != "the connector answered refused: unknown operation" {
		t.Fatalf("%+v", got)
	}
	if last := f.sink.types[len(f.sink.types)-1]; last != EventRunFailed {
		t.Fatalf("last event %q", last)
	}
}

func TestARunThatEndedStaysAsItEnded(t *testing.T) {
	f := newFixture()
	run := f.fetch(t)
	f.advance(t, run, StatusCompleted, "")
	emitted := len(f.sink.types)

	// The same news again, a late "taken", and a second run of the task that failed.
	f.advance(t, run, StatusCompleted, "")
	f.advance(t, run, StatusRunning, "")
	got := f.advance(t, run, StatusFailed, "the connector answered failed: account exists")

	if got.Status != StatusCompleted || got.Error != nil {
		t.Fatalf("the ended run was rewritten: %+v", got)
	}
	if len(f.sink.types) != emitted {
		t.Fatalf("events said twice: %v", f.sink.types)
	}
}

func TestNewsOfATaskThatIsNoRunsIsIgnored(t *testing.T) {
	f := newFixture()
	if err := f.svc.Advance(context.Background(), "0193a1b2-0000-7000-8000-000000000001", StatusCompleted, ""); err != nil {
		t.Fatal(err)
	}
}

func TestARunThatCouldNotBeSentFails(t *testing.T) {
	f := newFixture()
	f.dispatch.err = errors.New("broker is away")

	run, err := f.svc.Fetch(context.Background(), FetchPayload{
		ApplicationID: ad.String(), Operation: "list_accounts", DatasetType: "accounts",
	})
	if !errors.Is(err, ErrDispatch) || run == nil || run.Status != StatusFailed {
		t.Fatalf("run %+v, err %v", run, err)
	}
}

func TestARunNobodyTookInTimeIsTimedOut(t *testing.T) {
	f := newFixture()
	run := f.fetch(t)

	f.later(5 * time.Minute)
	if got := f.sweep(t, run); got.Status != StatusDispatched {
		t.Fatalf("timed out while the task could still be taken: %+v", got)
	}
	f.later(2 * time.Minute)
	got := f.sweep(t, run)
	if got.Status != StatusTimedOut || got.CompletedAt == nil || got.Error == nil {
		t.Fatalf("%+v", got)
	}
	if last := f.sink.types[len(f.sink.types)-1]; last != EventRunTimedOut {
		t.Fatalf("last event %q", last)
	}
	emitted := len(f.sink.types)
	f.sweep(t, run)
	if len(f.sink.types) != emitted {
		t.Fatalf("timed out twice: %v", f.sink.types)
	}
}

func TestATakenRunWaitsLongerAndThenIsTimedOut(t *testing.T) {
	f := newFixture()
	run := f.fetch(t)
	f.advance(t, run, StatusRunning, "")

	f.later(30 * time.Minute)
	if got := f.sweep(t, run); got.Status != StatusRunning {
		t.Fatalf("timed out while the connector may still be working: %+v", got)
	}
	f.later(31 * time.Minute)
	if got := f.sweep(t, run); got.Status != StatusTimedOut {
		t.Fatalf("%+v", got)
	}
}

func TestWhatTheConnectorSaysLaterStandsOverTimedOut(t *testing.T) {
	f := newFixture()
	run := f.fetch(t)
	f.later(7 * time.Minute)
	f.sweep(t, run)

	// The answer waited in the queue while the backplane was down.
	got := f.advance(t, run, StatusCompleted, "")
	if got.Status != StatusCompleted || got.Error != nil {
		t.Fatalf("%+v", got)
	}
}

func TestARunMustNameAnApplicationByItsID(t *testing.T) {
	f := newFixture()
	for _, ref := range []string{"", "microsoft_ad"} {
		_, err := f.svc.Fetch(context.Background(), FetchPayload{ApplicationID: ref, Operation: "list_accounts", DatasetType: "accounts"})
		if !errors.Is(err, ErrInvalidEnvelope) {
			t.Errorf("%q: %v", ref, err)
		}
	}
	if len(f.dispatch.sent) != 0 {
		t.Fatalf("sent %d", len(f.dispatch.sent))
	}
}
