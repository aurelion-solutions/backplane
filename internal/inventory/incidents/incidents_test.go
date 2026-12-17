// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package incidents

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v4"

	"github.com/aurelion-solutions/backplane/internal/platform/itsm"
)

func TestAGraphThatCannotBeGoneByIsRefused(t *testing.T) {
	for name, g := range map[string]Graph{
		"no stages":          {Start: "Open"},
		"an unknown start":   {Start: "New", Stages: []Stage{{Name: "Open"}}},
		"a closed start":     {Start: "Open", Stages: []Stage{{Name: "Open", Closed: true}}},
		"a stage twice":      {Start: "Open", Stages: []Stage{{Name: "Open"}, {Name: "open "}}},
		"a way to itself":    {Start: "Open", Stages: []Stage{{Name: "Open", Next: []string{"Open"}}}},
		"a way to nowhere":   {Start: "Open", Stages: []Stage{{Name: "Open", Next: []string{"Done"}}}},
		"a name with colon":  {Start: ":a", Stages: []Stage{{Name: ":a"}}},
		"a way listed twice": {Start: "A", Stages: []Stage{{Name: "A", Next: []string{"B", "B"}}, {Name: "B"}}},
	} {
		if err := g.check(); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAnIncidentGoesByTheStagesItWasOpenedOn(t *testing.T) {
	w := newWorld(t, nil)
	i := w.open(t, OpenPayload{By: "anna"})
	if _, err := w.SaveGraph(ctx, tenant, GraphPayload{Start: "New", Stages: []Stage{{Name: "New"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Move(ctx, tenant, i.Number, MovePayload{Way: "Resolved", By: "anna"}); !errors.Is(err, ErrNoWay) {
		t.Fatalf("skipped a stage: %v", err)
	}
	for _, to := range []string{"In progress", "Resolved"} {
		var err error
		if i, err = w.Move(ctx, tenant, i.Number, MovePayload{Way: to, By: "anna"}); err != nil {
			t.Fatal(err)
		}
	}
	h, _ := w.History(ctx, tenant, i.Number)
	if !i.Closed || len(h.Moves) != 3 || h.Moves[0].From != nil || *h.Moves[2].From != "In progress" {
		t.Fatalf("closed %v, moves %+v", i.Closed, h.Moves)
	}
	if next := w.open(t, OpenPayload{}); next.Stage != "New" {
		t.Fatalf("the next one opened in %s", next.Stage)
	}
}

func TestAnIncidentIsPutOnlyToThoseWhoCanOpenTheProduct(t *testing.T) {
	w := newWorld(t, nil)
	for name, in := range map[string]OpenPayload{
		"suspended":    {Title: "x", Assignee: w.gone.ID.String()},
		"no role":      {Title: "x", Assignee: w.guest.ID.String()},
		"nobody":       {Title: "x", Assignee: "someone"},
		"unknown team": {Title: "x", Team: w.anna.ID.String()},
	} {
		if _, err := w.Open(ctx, tenant, "atlas", in); !errors.Is(err, ErrNotTaken) {
			t.Errorf("%s: %v", name, err)
		}
	}
	i := w.open(t, OpenPayload{Assignee: w.anna.ID.String(), Team: w.team.ID.String()})
	if i.assignee().Name != "Anna" || i.team().Name != "Billing" {
		t.Fatalf("put to %v of %v", i.assignee(), i.team())
	}
}

func TestEveryChangeIsKeptWithWhatItWas(t *testing.T) {
	w := newWorld(t, nil)
	i := w.open(t, OpenPayload{Assignee: w.anna.ID.String(), Objects: []Object{{ID: "vm-1"}, {ID: "vm-2"}}})
	title := "Disk is nearly full"
	if _, err := w.Patch(ctx, tenant, i.Number, PatchPayload{Title: &title, Assignee: Given{Set: true}, By: "bob"}); err != nil {
		t.Fatal(err)
	}
	i, err := w.ChangeObjects(ctx, tenant, i.Number, ObjectsPayload{Add: []Object{{ID: "vm-3"}}, Remove: []string{"vm-1"}, By: "bob"})
	if err != nil {
		t.Fatal(err)
	}
	h, _ := w.History(ctx, tenant, i.Number)
	var what []string
	for _, e := range h.Edits {
		what = append(what, e.What)
	}
	if !slices.Equal(what, []string{EditTitle, EditAssignee, EditObjectAdded, EditObjectRemoved}) {
		t.Fatalf("kept %v", what)
	}
	if a := h.Edits[1]; *a.Before != "Anna" || a.After != nil || a.By != "bob" {
		t.Fatalf("assignee: %+v", a)
	}
}

func TestATextChangedThereMeanwhileIsNotWrittenOver(t *testing.T) {
	d := &desk{has: map[string]*itsm.Incident{}}
	w := newWorld(t, d)
	i := w.open(t, OpenPayload{Description: "one\ntwo"})
	d.has[i.Ref].Description = "one\r\ntwo\r\n"
	text := "three"
	if _, err := w.Patch(ctx, tenant, i.Number, PatchPayload{Description: &text, DescriptionWas: &i.Description}); err != nil {
		t.Fatalf("line ends are no change: %v", err)
	}
	d.has[i.Ref].Description = "theirs"
	if _, err := w.Patch(ctx, tenant, i.Number, PatchPayload{Description: &text, DescriptionWas: &text}); !errors.Is(err, ErrChangedThere) {
		t.Fatalf("got %v", err)
	}
	if kept, _ := w.Get(ctx, tenant, i.Number); kept.Description != "theirs" {
		t.Fatalf("the copy says %q", kept.Description)
	}
}

func TestAMoveThereIsToldWhatItAsks(t *testing.T) {
	d := &desk{has: map[string]*itsm.Incident{}}
	w := newWorld(t, d)
	i := w.open(t, OpenPayload{})
	if _, err := w.Move(ctx, tenant, i.Number, MovePayload{Way: "7"}); !errors.Is(err, ErrNoWay) {
		t.Fatalf("without the code: %v", err)
	}
	i, err := w.Move(ctx, tenant, i.Number, MovePayload{Way: "7", Told: map[string]string{"code": "1"}})
	if err != nil || !i.Closed {
		t.Fatalf("closed %v, %v", i, err)
	}
	if _, err := w.Move(ctx, tenant, i.Number, MovePayload{Way: "7", Told: map[string]string{"code": "1"}}); !errors.Is(err, ErrNoWay) {
		t.Fatalf("a way that is gone: %v", err)
	}
}

func TestASyncTakesWhatChangedThere(t *testing.T) {
	d := &desk{has: map[string]*itsm.Incident{}}
	w := newWorld(t, d)
	for range syncedAtOnce + 1 {
		w.open(t, OpenPayload{})
	}
	// The oldest, on the second page.
	first := d.has["r1"]
	first.Stage, first.Closed, first.MovedBy = "Done", true, "Olga"
	if n, err := w.Sync(ctx, tenant); n != 1 || err != nil {
		t.Fatalf("changed %d, %v", n, err)
	}
	i, _ := w.Get(ctx, tenant, "D-1")
	h, _ := w.History(ctx, tenant, "D-1")
	if !i.Closed || h.Moves[1].By != "Olga" || len(h.Edits) != 0 {
		t.Fatalf("%+v, %+v", i, h)
	}
	if n, err := w.Sync(ctx, tenant); n != 0 || err != nil {
		t.Fatalf("again: changed %d, %v", n, err)
	}
	if !d.since.Equal(start.Add(-5 * time.Minute)) {
		t.Fatalf("asked since %v", d.since)
	}
}

func TestAnIncidentOfAKeyFollowsWhatIsWrong(t *testing.T) {
	w := newWorld(t, nil)
	keep := func(objects ...KeptObject) Kept {
		t.Helper()
		kept, err := w.Keep(ctx, tenant, "atlas", KeepPayload{
			Key: "drift:prod", Title: "Drift", Team: "billing", Assignee: "ANNA@acme.com", Objects: objects,
			Close: ClosePayload{To: "resolved"}, By: "drift watch",
		})
		// ANNA's email is found whatever its case by the directory; the
		// fake one is told it as it is kept.
		if err != nil {
			t.Fatal(err)
		}
		return kept
	}
	w.anna.Email = "ANNA@acme.com"
	if k := keep(); k.Did != DidNothing {
		t.Fatalf("with nothing wrong: %+v", k)
	}
	if k := keep(KeptObject{ID: "vm-1", Off: "cpu 2"}); k.Did != DidOpen || k.Number != "INC-1" {
		t.Fatalf("first: %+v", k)
	}
	if k := keep(KeptObject{ID: "vm-1", Off: "cpu 2"}); k.Did != DidLeave {
		t.Fatalf("the same: %+v", k)
	}
	if k := keep(KeptObject{ID: "vm-1", Off: "cpu 4"}); k.Did != DidChange {
		t.Fatalf("another note: %+v", k)
	}
	if k := keep(); k.Did != DidNotClose || k.Why == "" {
		t.Fatalf("from Open, which leads to no Resolved: %+v", k)
	}
	if _, moved, err := w.MoveKeyed(ctx, tenant, "atlas", MoveKeyedPayload{Key: "drift:prod", To: "in progress"}); !moved || err != nil {
		t.Fatalf("moved %v, %v", moved, err)
	}
	if k := keep(); k.Did != DidClose {
		t.Fatalf("nothing left: %+v", k)
	}
	many := make([]KeptObject, maxObjects+3)
	for n := range many {
		many[n].ID = strings.Repeat("x", n+1)
	}
	if k := keep(many...); k.Did != DidOpen || k.Number != "INC-2" || k.LeftOut != 3 {
		t.Fatalf("wrong again: %+v", k)
	}
	if i, _ := w.Get(ctx, tenant, "INC-2"); i.AssigneeName != "Anna" || i.TeamName != "Billing" {
		t.Fatalf("put to %q of %q", i.AssigneeName, i.TeamName)
	}
}

func TestAKeyIsItsProductsOwn(t *testing.T) {
	w := newWorld(t, nil)
	in := KeepPayload{Key: "k", Title: "x", Objects: []KeptObject{{ID: "1"}}}
	for _, product := range []string{"atlas", "mint"} {
		if k, err := w.Keep(ctx, tenant, product, in); err != nil || k.Did != DidOpen {
			t.Fatalf("%s: %+v, %v", product, k, err)
		}
	}
}

func TestAnOutsideIncidentOfAKeySaysWhatIsOffAndClosesWithTheAnswers(t *testing.T) {
	d := &desk{has: map[string]*itsm.Incident{}}
	w := newWorld(t, d)
	in := KeepPayload{Key: "k", Title: "Drift", Description: "Of prod.", Objects: []KeptObject{{ID: "1", Name: "vm-a", Off: "cpu 2"}}}
	if _, err := w.Keep(ctx, tenant, "atlas", in); err != nil {
		t.Fatal(err)
	}
	if got := d.has["r1"].Description; got != "Of prod.\n\nWhat is off:\n- vm-a: cpu 2" {
		t.Fatalf("it says %q", got)
	}
	in.Objects = nil
	if k, err := w.Keep(ctx, tenant, "atlas", in); err != nil || k.Did != DidNotClose || !strings.Contains(k.Why, "one of Fixed") {
		t.Fatalf("without the code: %+v, %v", k, err)
	}
	in.Close.Answers = map[string]string{"code": "fixed"}
	if k, err := w.Keep(ctx, tenant, "atlas", in); err != nil || k.Did != DidClose || !d.has["r1"].Closed {
		t.Fatalf("with it: %+v, %v", k, err)
	}
}

func TestIncidentsOverHTTP(t *testing.T) {
	w := newWorld(t, nil)
	e := echo.New()
	RegisterRoutes(e.Group(""), w.Service, tenant, func(echo.Context) Caller { return Caller{Product: "atlas", Subject: "atlas"} })
	call := func(method, path, body string, want int) map[string]any {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body)
		}
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return out
	}
	anna := w.anna.ID.String()
	made := call(http.MethodPost, "/incidents", `{"title":"Disk is full","assignee":"`+anna+`"}`, http.StatusCreated)
	if made["product"] != "atlas" || made["number"] != "INC-1" {
		t.Fatalf("made %v", made)
	}
	if got := call(http.MethodPatch, "/incidents/INC-1", `{"title":"Full"}`, http.StatusOK); got["assignee"] == nil {
		t.Fatal("what was not sent was taken off")
	}
	if got := call(http.MethodPatch, "/incidents/INC-1", `{"assignee":null}`, http.StatusOK); got["assignee"] != nil {
		t.Fatalf("null left %v", got["assignee"])
	}
	call(http.MethodGet, "/incidents/INC-9", "", http.StatusNotFound)
	call(http.MethodPost, "/incidents", `{"title":" "}`, http.StatusBadRequest)
	call(http.MethodPatch, "/incidents/INC-1", `{"assignee":"`+w.gone.ID.String()+`"}`, http.StatusUnprocessableEntity)
	if got := call(http.MethodPost, "/incidents/INC-1/moves", `{"way":"Resolved"}`, http.StatusConflict); got["detail"] != "Open does not lead to Resolved" {
		t.Fatalf("said %v", got)
	}
	call(http.MethodPost, "/incidents", `{"title":"Second"}`, http.StatusCreated)
	page := call(http.MethodGet, "/incidents?limit=1", "", http.StatusOK)
	if page["next"] != "INC-2" || page["total"] != float64(2) {
		t.Fatalf("page %v", page)
	}
	if rest := call(http.MethodGet, "/incidents?limit=1&after=INC-2", "", http.StatusOK); rest["next"] != nil || len(rest["items"].([]any)) != 1 {
		t.Fatalf("rest %v", rest)
	}
}
