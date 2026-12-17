// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package access_apply_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"github.com/aurelion-solutions/backplane/internal/engines/access_apply"
	"github.com/aurelion-solutions/backplane/internal/integrations/connectors/tasks"
	"github.com/aurelion-solutions/backplane/internal/inventory/access_plans"
	"github.com/aurelion-solutions/backplane/internal/inventory/access_plans/planstest"
	"github.com/aurelion-solutions/backplane/internal/inventory/accounts"
	"github.com/aurelion-solutions/backplane/internal/inventory/initiatives"
	"github.com/aurelion-solutions/backplane/internal/inventory/principals"
)

// world is a system with a connector, and what the backplane keeps.
type world struct {
	t        *testing.T
	plans    planstest.Memory
	engine   *access_apply.Engine
	now      time.Time
	who, app uuid.UUID
	given    []*initiatives.Initiative
	system   map[string]bool // the accounts there, and are they active
	asked    []string        // what was asked of the connector, but to look
	answers  map[uuid.UUID]*tasks.Detail
	refuse   string // an operation the connector fails
	lie      bool   // it says done and does nothing
	kept     []*accounts.Account
}

func newWorld(t *testing.T) *world {
	w := &world{
		t: t, now: time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC), who: uuid.New(), app: uuid.New(),
		system: map[string]bool{}, answers: map[uuid.UUID]*tasks.Detail{},
	}
	clock := func() time.Time { return w.now }
	w.engine = access_apply.New(access_apply.Deps{
		InTx:        planstest.InTx,
		Lock:        func(context.Context, uuid.UUID) (func(), error) { return func() {}, nil },
		Plans:       w.plans.Service(clock),
		Initiatives: w, Principals: w, Accounts: w, Tasks: w,
		Now: clock, AskEvery: time.Millisecond,
	})
	return w
}

func (w *world) GetByID(context.Context, uuid.UUID) (*principals.Principal, error) {
	return &principals.Principal{ID: w.who}, nil
}

func (w *world) List(context.Context, bun.IDB, initiatives.ListFilter) ([]*initiatives.Initiative, int, error) {
	return w.given, len(w.given), nil
}

func (w *world) Provisioned(_ context.Context, _ bun.IDB, a *accounts.Account) error {
	w.kept = append(w.kept, a)
	return nil
}

func (w *world) Send(_ context.Context, req tasks.SendRequest) (*tasks.Task, error) {
	var target struct {
		Account struct {
			Username string `json:"username"`
		} `json:"account"`
	}
	if err := json.Unmarshal(req.Target, &target); err != nil {
		return nil, err
	}
	task := &tasks.Task{ID: uuid.New(), Status: "ok"}
	result := &tasks.Result{Status: "ok"}
	if req.Operation != "list_accounts" {
		w.asked = append(w.asked, req.Operation+" "+target.Account.Username)
	}
	switch {
	case req.Operation == w.refuse:
		task.Status, task.ErrorMessage = "failed", "no licences left"
	case req.Operation == "list_accounts":
		found := []map[string]any{}
		for name, active := range w.system {
			found = append(found, map[string]any{"identifier": "id-" + name, "username": name, "is_active": active})
		}
		result.Report, _ = json.Marshal(map[string]any{"payload": found})
	case w.lie:
	case req.Operation == "delete_account":
		delete(w.system, target.Account.Username)
	default:
		w.system[target.Account.Username] = req.Operation != "block_account"
	}
	w.answers[task.ID] = &tasks.Detail{Task: task, Results: []*tasks.Result{result}}
	return task, nil
}

func (w *world) Get(_ context.Context, id uuid.UUID) (*tasks.Detail, error) {
	return w.answers[id], nil
}

// plan makes a plan of one item and says what gives the account.
func (w *world) plan(operation, state string, notBefore *time.Time) uuid.UUID {
	w.t.Helper()
	w.given = nil
	if state != initiatives.StateNone {
		w.given = []*initiatives.Initiative{{ApplicationID: w.app, State: state}}
	}
	p := &access_plans.Plan{PrincipalID: w.who, Cause: uuid.NewString(), Items: []*access_plans.Item{{
		ApplicationID: w.app, Application: "jira", Operation: operation, Username: "anna", NotBefore: notBefore,
	}}}
	if err := w.plans.Service(nil).Make(w.t.Context(), nil, p); err != nil {
		w.t.Fatal(err)
	}
	return p.ID
}

func (w *world) approve(id uuid.UUID) {
	w.t.Helper()
	if _, err := w.plans.Service(nil).Approve(w.t.Context(), id, "olga"); err != nil {
		w.t.Fatal(err)
	}
}

// ran carries the plan out and says how its item and the plan ended.
func (w *world) ran(id uuid.UUID, item, plan string) *access_plans.Item {
	w.t.Helper()
	if _, err := w.engine.Run(w.t.Context(), id); err != nil {
		w.t.Fatal(err)
	}
	p, err := w.plans.Service(nil).Get(w.t.Context(), id)
	if err != nil {
		w.t.Fatal(err)
	}
	if p.Items[0].Status != item || p.Status != plan {
		w.t.Fatalf("the item is %s (%s) and the plan %s, want %s and %s", p.Items[0].Status, p.Items[0].Note, p.Status, item, plan)
	}
	return p.Items[0]
}

func (w *world) wasAsked(want ...string) {
	w.t.Helper()
	if !slices.Equal(w.asked, want) {
		w.t.Fatalf("the connector was asked %q, want %q", w.asked, want)
	}
}

func TestEachOperationIsDoneSeenAndKept(t *testing.T) {
	for _, c := range []struct {
		operation, state, asked, kept string
		before                        map[string]bool
	}{
		{"create", "active", "create_account anna", "active", map[string]bool{}},
		{"block", "blocked", "block_account anna", "blocked", map[string]bool{"anna": true}},
		{"unblock", "active", "unblock_account anna", "active", map[string]bool{"anna": false}},
		{"delete", "", "delete_account anna", "not_exist", map[string]bool{"anna": true}},
	} {
		t.Run(c.operation, func(t *testing.T) {
			w := newWorld(t)
			w.system = c.before
			id := w.plan(c.operation, c.state, nil)
			w.approve(id)
			w.ran(id, "done", "done")
			w.wasAsked(c.asked)
			if len(w.kept) != 1 || w.kept[0].EffectiveState != c.kept || *w.kept[0].PrincipalID != w.who {
				t.Fatalf("kept %+v", w.kept)
			}
		})
	}
}

func TestNothingIsTakenAwayWithoutAPersonsApproval(t *testing.T) {
	w := newWorld(t)
	w.system["anna"] = true
	id := w.plan("delete", "", nil)
	if _, err := w.engine.Run(t.Context(), id); !errors.Is(err, access_plans.ErrNotApproved) {
		t.Fatalf("an unapproved plan: %v", err)
	}
	w.wasAsked()
	w.approve(id)
	w.ran(id, "done", "done")
}

func TestAnEarlierPlanIsNotCarriedOut(t *testing.T) {
	w := newWorld(t)
	old := w.plan("delete", "", nil)
	w.plan("create", "active", nil)
	if _, err := w.engine.Run(t.Context(), old); !errors.Is(err, access_plans.ErrSuperseded) {
		t.Fatalf("a superseded plan: %v", err)
	}
	w.wasAsked()
}

func TestAnItemNobodyWantsAnyMoreIsDropped(t *testing.T) {
	w := newWorld(t)
	w.system["anna"] = true
	id := w.plan("delete", "", nil)
	w.approve(id)
	w.given = []*initiatives.Initiative{{ApplicationID: w.app, State: "active"}} // hired back meanwhile
	w.ran(id, "dropped", "done")
	w.wasAsked()
}

func TestAnItemWaitsForItsDay(t *testing.T) {
	w := newWorld(t)
	w.system["anna"] = true
	end := w.now.AddDate(0, 0, 3)
	id := w.plan("delete", "", &end)
	w.approve(id)
	w.ran(id, "planned", "ready")
	if done, err := w.engine.RunDue(t.Context()); err != nil || len(done) != 0 {
		t.Fatalf("before its day: %v, %v", done, err)
	}
	w.now = end
	if done, err := w.engine.RunDue(t.Context()); err != nil || len(done) != 1 || done[0].Status != "done" {
		t.Fatalf("on its day: %v, %v", done, err)
	}
	w.wasAsked("delete_account anna")
}

func TestAFailureIsSaidAndTriedAgain(t *testing.T) {
	w := newWorld(t)
	id := w.plan("create", "active", nil)
	w.refuse = "create_account"
	if i := w.ran(id, "failed", "failed"); i.Note != "create_account: failed: no licences left" {
		t.Fatalf("it says %q", i.Note)
	}
	w.refuse = ""
	w.ran(id, "done", "done")
	w.wasAsked("create_account anna", "create_account anna")
}

func TestTheConnectorsWordIsNotEnough(t *testing.T) {
	w := newWorld(t)
	w.lie = true
	w.ran(w.plan("create", "active", nil), "failed", "failed")
	if len(w.kept) != 0 {
		t.Fatalf("kept an account nobody saw: %+v", w.kept)
	}
}

func TestAnAccountOfTheSameNameIsNotGivenAway(t *testing.T) {
	w := newWorld(t)
	w.system["anna"] = true // somebody's, and nobody told whose
	id := w.plan("create", "active", nil)
	w.ran(id, "failed", "failed")
	w.ran(id, "failed", "failed")
	w.wasAsked()
}

// The worker died after the connector made the account and before it was
// written down: a second go finds the account and does not make another.
func TestAnAccountMadeBeforeACrashIsTakenAsMade(t *testing.T) {
	w := newWorld(t)
	id := w.plan("create", "active", nil)
	p, err := w.plans.Service(nil).Get(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.plans.Service(nil).Begin(t.Context(), p.Items[0]); err != nil {
		t.Fatal(err)
	}
	w.system["anna"] = true
	w.ran(id, "done", "done")
	w.wasAsked()
}
