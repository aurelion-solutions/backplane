// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package estate

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
)

func fromAtlas(echo.Context) string { return "atlas" }

var monday = time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)

// vmExpected is a VM of a plan, expected since monday.
func vmExpected(name string, names ...string) Expectation {
	return Expectation{ID: "expected:" + name, Kind: "vm", Name: name, Names: names, Since: monday}
}

func (w *world) expect(product string, expected ...Expectation) {
	w.t.Helper()
	if err := w.svc.Expect(context.Background(), product, expected); err != nil {
		w.t.Fatalf("expect: %v", err)
	}
}

func TestAnExpectedObjectIsToldWithWhoExpectsIt(t *testing.T) {
	w := newWorld(t)
	w.land(vsphereReport)

	w.expect("atlas", vmExpected("db9"), vmExpected("WEB 1"))

	told := w.changes()
	o := told["expected:db9"]
	if o == nil || o.Expected == nil || o.Expected.By != "atlas" || o.Expected.Since != "2026-11-02T09:00:00Z" || o.Gone {
		t.Fatalf("told as %+v, want it expected by atlas since monday", o)
	}
	if _, waits := told["expected:WEB 1"]; waits {
		t.Error("web1 is there already, and is expected all the same")
	}
	if told[web1].Expected != nil {
		t.Error("a VM a report brought is told as expected")
	}
	if got := discoveredIDs(t, w, linkedTo{}); got["expected:db9"] {
		t.Error("an object nobody found is listed as found")
	}
	if _, err := w.svc.Found(context.Background(), "expected:db9"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a system could be made of an object that is not there: %v", err)
	}
}

func TestWhatIsExpectedNoMoreIsTakenOutAndTheRestWaitsAsItDid(t *testing.T) {
	w := newWorld(t)
	w.expect("atlas", vmExpected("db8"), vmExpected("db9"))
	w.expect("wellspring", vmExpected("other"))
	w.relabel(Relabeling{Set: map[string]string{"team": "billing"}}, "expected:db8", "expected:db9")
	before := w.stamps()

	later := vmExpected("db9")
	later.Since = monday.AddDate(0, 0, 7)
	w.expect("atlas", later)

	told := w.changes()
	if o, is := told["expected:db8"]; !is || o != nil {
		t.Errorf("db8 told as %+v, want it told as taken out", o)
	}
	if o := told["expected:db9"]; o.Expected.Since != "2026-11-02T09:00:00Z" || o.Labels["team"] != "billing" {
		t.Errorf("db9 = %+v, want it expected since it first was, its label kept", o)
	}
	if !w.stamps()["expected:db9"].Equal(before["expected:db9"]) {
		t.Error("db9 waits as it did, and is told as changed")
	}
	if told["expected:other"] == nil {
		t.Error("what another product expects was taken out")
	}

	// Expected anew, it begins anew.
	w.expect("atlas", func() Expectation { e := vmExpected("db8"); e.Since = later.Since; return e }())
	if o := w.changes()["expected:db8"]; o == nil || o.Expected.Since != "2026-11-09T09:00:00Z" || len(o.Labels) != 0 {
		t.Errorf("db8 expected anew = %+v, want it from its new day and with no label", o)
	}
}

func TestAReportedVMTakesWhatTheExpectedOneWasGiven(t *testing.T) {
	w := newWorld(t)
	w.expect("atlas", vmExpected("billing-web", "WEB1"), vmExpected("db9"))
	site := "Frankfurt"
	if given, err := w.svc.Give(context.Background(), []string{"expected:billing-web"}, &site, "anna"); err != nil || given != 1 {
		t.Fatalf("give: %d, %v", given, err)
	}
	w.relabel(Relabeling{Set: map[string]string{"team": "billing"}}, "expected:billing-web")

	w.land(vsphereReport)

	told := w.changes()
	if o := told["expected:billing-web"]; o != nil {
		t.Errorf("the VM is there, and is expected still: %+v", o)
	}
	vm := told[web1]
	if vm.Labels["team"] != "billing" || vm.Site == nil || *vm.Site != site {
		t.Errorf("the VM has %v at %v, want the label and the site given while it was expected", vm.Labels, vm.Site)
	}
	if told["expected:db9"] == nil {
		t.Error("db9 was let go, and nothing brought it")
	}
}

func TestAReportedVMIsKnownByTheHostnameOfItsGuest(t *testing.T) {
	w := newWorld(t)
	w.expect("atlas", vmExpected("db9"))
	w.land(`{"source":"vcd:a","complete":true,"relations":[],
	  "objects":[{"id":"vcd:a:vm","kind":"vm","name":"vm-4711","attrs":{"hostname":"DB9"}}]}`)
	if o := w.changes()["expected:db9"]; o != nil {
		t.Errorf("still expected: %+v", o)
	}
}

func TestExpectRouteRefusesWhatIsNotAnExpectedObject(t *testing.T) {
	w := newWorld(t)
	w.expect("wellspring", vmExpected("other"))
	e := echo.New()
	from := "atlas"
	RegisterRoutes(e.Group(""), w.svc, linkedTo{}, func(echo.Context) string { return from })
	put := func(objects string) int {
		req := httptest.NewRequest(http.MethodPut, "/estate/expected", strings.NewReader(`{"objects":`+objects+`}`))
		req.Header.Set("content-type", "application/json")
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		return rec.Code
	}
	const db9 = `{"id":"expected:db9","kind":"vm","name":"db9","since":"2026-11-02T09:00:00Z"}`
	for objects, want := range map[string]int{
		`[` + db9 + `]`:             http.StatusNoContent,
		`[` + db9 + `,` + db9 + `]`: http.StatusBadRequest,
		`null`:                      http.StatusBadRequest,
		`[{"id":"vcd:a:vm","kind":"vm","name":"a","since":"2026-11-02T09:00:00Z"}]`:           http.StatusBadRequest,
		`[{"id":"expected:a","kind":"spoon","name":"a","since":"2026-11-02T09:00:00Z"}]`:      http.StatusBadRequest,
		`[{"id":"expected:a","kind":"vm","name":"a"}]`:                                        http.StatusBadRequest,
		`[{"id":"expected:other","kind":"vm","name":"other","since":"2026-11-02T09:00:00Z"}]`: http.StatusConflict,
	} {
		if got := put(objects); got != want {
			t.Errorf("%s answered %d, want %d", objects, got, want)
		}
	}
	from = ""
	if got := put(`[]`); got != http.StatusBadRequest {
		t.Errorf("from no product: %d, want 400", got)
	}
}
