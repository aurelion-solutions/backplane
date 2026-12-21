// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package workflows

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
)

const compareFile = `
workflow:
  name: estate.check
  version: 1
  schema_version: 1
  args:
    type: object
    required: [environment]
    properties: { environment: { type: string } }
  steps:
    - { name: compare, engine: atlas.estate, action: compare, args: { environment: "${args.environment}" } }
`

// bothFile calls an action of atlas and one of mint: both products see it.
const bothFile = `
workflow:
  name: estate.bill
  version: 1
  schema_version: 1
  steps:
    - { name: charge, engine: mint.account, action: charge }
`

// studio is the platform's own client in these tests: it sees every workflow.
const studio = "studio"

// asked sends a request as a product's token would, and reads the answer.
func (w *world) asked(product, method, path, body string) (int, map[string]any) {
	w.t.Helper()
	e := echo.New()
	viewer := func(echo.Context) Viewer {
		if product == studio {
			return Everyone
		}
		return Viewer{Product: product}
	}
	RegisterRoutes(e.Group(""), w.svc, func(echo.Context) string { return product }, viewer)
	req := httptest.NewRequestWithContext(w.t.Context(), method, path, strings.NewReader(body))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	told := map[string]any{}
	if rec.Body.Len() > 0 {
		w.must(json.Unmarshal(rec.Body.Bytes(), &told))
	}
	return rec.Code, told
}

func TestARunIsToldAsAPersonsOnlyWhenOneIsNamed(t *testing.T) {
	w := newWorld(t, compareFile)
	for body, want := range map[string]string{
		`{"args":{"environment":"PROD"},"by":"anna"}`: ByHand,
		`{"args":{"environment":"PROD"}}`:             ByEvent,
	} {
		code, run := w.asked("atlas", http.MethodPost, "/workflows/estate.check/runs", body)
		if code != http.StatusCreated || run["trigger"] != want {
			t.Errorf("%s: %d, started by %v, want %s", body, code, run["trigger"], want)
		}
	}
}

func TestAnOccasionSaidAgainAnswersTheRunItStartedForItsOwnProductOnly(t *testing.T) {
	w := newWorld(t, bothFile)
	const body = `{"cause":"report-1"}`
	_, first := w.asked("atlas", http.MethodPost, "/workflows/estate.bill/runs", body)
	code, again := w.asked("atlas", http.MethodPost, "/workflows/estate.bill/runs", body)
	if code != http.StatusOK || again["id"] != first["id"] {
		t.Errorf("said again: %d, run %v, want 200 and %v", code, again["id"], first["id"])
	}
	if code, other := w.asked("mint", http.MethodPost, "/workflows/estate.bill/runs", body); code != http.StatusCreated || other["id"] == first["id"] {
		t.Errorf("another product's occasion of the same name: %d, run %v, want a run of its own", code, other["id"])
	}
}

func TestAProductIsTurnedAwayFromWhatIsNotIts(t *testing.T) {
	w := newWorld(t, compareFile)
	w.start("estate.check", map[string]any{"environment": "PROD"})
	code, work := w.asked("atlas", http.MethodPost, "/workflow-steps/claim", `{"worker":"a-1","wait_seconds":0}`)
	if code != http.StatusOK {
		t.Fatalf("atlas was handed nothing: %d %v", code, work)
	}
	step, _ := work["step"].(string)
	const event = `{"id":"0197b1a0-0000-7000-8000-000000000001","event":"atlas.estate.changed","payload":{}}`
	for name, c := range map[string]struct {
		product, method, path, body string
		want                        int
	}{
		"another's actions":             {"mint", http.MethodPut, "/workflow-actions/atlas", `{"actions":[]}`, http.StatusForbidden},
		"another's event":               {"mint", http.MethodPost, "/workflow-events", event, http.StatusForbidden},
		"its own event":                 {"atlas", http.MethodPost, "/workflow-events", event, http.StatusAccepted},
		"the backplane's own steps":     {Own, http.MethodPost, "/workflow-steps/claim", `{"worker":"x","wait_seconds":0}`, http.StatusForbidden},
		"steps, with no product known":  {"", http.MethodPost, "/workflow-steps/claim", `{"worker":"x","wait_seconds":0}`, http.StatusForbidden},
		"a claim when all is another's": {"mint", http.MethodPost, "/workflow-steps/claim", `{"worker":"m-1","wait_seconds":0}`, http.StatusNoContent},
	} {
		if code, told := w.asked(c.product, c.method, c.path, c.body); code != c.want {
			t.Errorf("%s: %d %v, want %d", name, code, told, c.want)
		}
	}
	// Another's step may not be answered: the run would go on with a forged answer.
	if code, _ := w.asked("mint", http.MethodPost, "/workflow-steps/"+step+"/result", `{"attempt":1,"ok":true,"result":{"found":0}}`); code < 400 {
		t.Errorf("mint answered atlas's step: %d", code)
	}
	if code, told := w.asked("atlas", http.MethodPost, "/workflow-steps/"+step+"/result", `{"attempt":1,"ok":true,"result":{"found":0}}`); code != http.StatusNoContent {
		t.Errorf("atlas's own answer: %d %v, want 204", code, told)
	}
}

func TestAProductNeitherSeesNorRunsAWorkflowNotShownToIt(t *testing.T) {
	w := newWorld(t, compareFile)
	run := w.start("estate.check", map[string]any{"environment": "PROD"})
	id := run.ID.String()
	for name, c := range map[string]struct {
		product, method, path, body string
		want                        int
	}{
		"its own workflow":            {"atlas", http.MethodGet, "/workflows/estate.check", "", http.StatusOK},
		"another's workflow":          {"mint", http.MethodGet, "/workflows/estate.check", "", http.StatusNotFound},
		"the platform's own client":   {studio, http.MethodGet, "/workflows/estate.check", "", http.StatusOK},
		"a run of another's workflow": {"mint", http.MethodPost, "/workflows/estate.check/runs", `{"args":{"environment":"PROD"}}`, http.StatusNotFound},
		"another's run":               {"mint", http.MethodGet, "/workflow-runs/" + id, "", http.StatusNotFound},
		"its own run":                 {"atlas", http.MethodGet, "/workflow-runs/" + id, "", http.StatusOK},
		"another's run again":         {"mint", http.MethodPost, "/workflow-runs/" + id + "/again", "", http.StatusNotFound},
		"another's run stopped":       {"mint", http.MethodPost, "/workflow-runs/" + id + "/cancel", "", http.StatusNotFound},
	} {
		if code, told := w.asked(c.product, c.method, c.path, c.body); code != c.want {
			t.Errorf("%s: %d %v, want %d", name, code, told, c.want)
		}
	}
	// Asking a list for another product's gets one's own: here nothing.
	for _, path := range []string{"/workflows?product=atlas", "/workflow-runs?product=atlas&newest=true"} {
		if _, told := w.asked("mint", http.MethodGet, path, ""); len(told["items"].([]any)) != 0 {
			t.Errorf("mint read %s: %v", path, told["items"])
		}
	}
	if _, told := w.asked(studio, http.MethodGet, "/workflow-runs?product=atlas&newest=true", ""); len(told["items"].([]any)) != 1 {
		t.Errorf("the platform's own client read %v, want atlas's one run", told["items"])
	}
}

func TestAWorkflowsFileShowsItToTheProductsItNames(t *testing.T) {
	w := newWorld(t, `
workflow:
  name: estate.assess
  version: 1
  schema_version: 1
  shown_to: [mint]
  steps:
    - { name: echo, engine: noop, action: echo }
`)
	_, run := w.asked("mint", http.MethodPost, "/workflows/estate.assess/runs", "")
	id, _ := run["id"].(string)
	if code, told := w.asked("mint", http.MethodGet, "/workflow-runs/"+id, ""); code != http.StatusOK {
		t.Errorf("mint following the run it started: %d %v", code, told)
	}
	if code, _ := w.asked("journey", http.MethodGet, "/workflows/estate.assess", ""); code != http.StatusNotFound {
		t.Errorf("a product the file does not name: %d, want 404", code)
	}
}
