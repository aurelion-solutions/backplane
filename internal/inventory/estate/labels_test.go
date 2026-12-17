// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package estate

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
)

func (w *world) relabel(change Relabeling, ids ...string) []string {
	w.t.Helper()
	changed, err := w.svc.Relabel(context.Background(), ids, change)
	if err != nil {
		w.t.Fatalf("relabel: %v", err)
	}
	return changed
}

const (
	esx1 = "vsphere:dc1:host-1"
	web1 = "vsphere:dc1:vm-7"
)

func TestOnlyWhatALabelChangesIsToldAgain(t *testing.T) {
	w := newWorld(t)
	w.land(vsphereReport)
	w.relabel(Relabeling{Set: map[string]string{"team": "billing"}}, web1)
	before := w.stamps()

	changed := w.relabel(Relabeling{Set: map[string]string{"team": "billing"}}, web1, esx1, "no-such")

	if !slices.Equal(changed, []string{esx1}) {
		t.Errorf("changed = %v, want the host alone", changed)
	}
	after := w.stamps()
	if !after[web1].Equal(before[web1]) {
		t.Error("the VM bore the label already, and is told as changed")
	}
	if !after[esx1].After(before[esx1]) {
		t.Error("the host took the label, and the feed does not tell it")
	}
	if len(w.repo.labels["no-such"]) != 0 {
		t.Error("an object the estate does not hold was labelled")
	}
}

func TestALabelIsTakenOffAndTheOthersStay(t *testing.T) {
	w := newWorld(t)
	w.land(vsphereReport)
	w.relabel(Relabeling{Set: map[string]string{"team": "billing", "tier": "1", "old": "yes"}}, web1)

	w.relabel(Relabeling{Set: map[string]string{"tier": "2"}, Remove: []string{"old", "tier", "none"}}, web1)

	want := map[string]string{"team": "billing", "tier": "2"}
	if got := w.changes()[web1].Labels; !maps.Equal(got, want) {
		t.Errorf("labels = %v, want %v", got, want)
	}
}

func TestAReportLeavesLabelsAsTheyWere(t *testing.T) {
	w := newWorld(t)
	w.land(vsphereReport)
	w.relabel(Relabeling{Set: map[string]string{"team": "billing"}}, web1)

	w.land(strings.ReplaceAll(vsphereReport, `"name":"web1"`, `"name":"web1-new"`))

	if got := w.changes()[web1]; got.Name != "web1-new" || got.Labels["team"] != "billing" {
		t.Errorf("after a report: %s with %v, want the new name and the label kept", got.Name, got.Labels)
	}
}

func TestAChangeNoLabelMayHaveIsRefusedWhole(t *testing.T) {
	w := newWorld(t)
	w.land(vsphereReport)
	for name, change := range map[string]Relabeling{
		"nothing to change":  {},
		"a key with a space": {Set: map[string]string{"team": "a", "my team": "b"}},
		"a key too long":     {Remove: []string{strings.Repeat("k", 64)}},
		"a value too long":   {Set: map[string]string{"team": strings.Repeat("я", 257)}},
	} {
		if _, err := w.svc.Relabel(context.Background(), []string{web1}, change); !errors.Is(err, ErrBadLabels) {
			t.Errorf("%s: %v, want it refused", name, err)
		}
	}
	if got := w.changes()[web1].Labels; len(got) != 0 {
		t.Errorf("labels = %v after refused changes, want none", got)
	}
}

func TestLabelsRouteSaysWhichChanged(t *testing.T) {
	w := newWorld(t)
	w.land(vsphereReport)
	e := echo.New()
	RegisterRoutes(e.Group(""), w.svc, linkedTo{}, fromAtlas)
	patch := func(body string) (int, string) {
		req := httptest.NewRequest(http.MethodPatch, "/estate/labels", strings.NewReader(body))
		req.Header.Set("content-type", "application/json")
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		return rec.Code, strings.TrimSpace(rec.Body.String())
	}

	if code, body := patch(`{"ids":["` + web1 + `"],"set":{"team":"billing"}}`); code != http.StatusOK || body != `{"changed":["`+web1+`"]}` {
		t.Errorf("answered %d %s", code, body)
	}
	if code, body := patch(`{"ids":["` + web1 + `"],"set":{"team":"billing"}}`); code != http.StatusOK || body != `{"changed":[]}` {
		t.Errorf("the second time answered %d %s, want an empty list", code, body)
	}
	for _, body := range []string{`{"set":{"team":"a"}}`, `{"ids":["x"],"set":{"a b":"c"}}`, `{"ids":["x"],"set":{"a":1}}`} {
		if code, _ := patch(body); code != http.StatusBadRequest {
			t.Errorf("%s answered %d, want 400", body, code)
		}
	}
}
