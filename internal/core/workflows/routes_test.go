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

// asked sends a request as a product's token would, and reads the answer.
func (w *world) asked(product, method, path, body string) (int, map[string]any) {
	w.t.Helper()
	e := echo.New()
	RegisterRoutes(e.Group(""), w.svc, func(echo.Context) string { return product })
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
	w := newWorld(t, compareFile)
	const body = `{"args":{"environment":"PROD"},"cause":"report-1"}`
	_, first := w.asked("atlas", http.MethodPost, "/workflows/estate.check/runs", body)
	code, again := w.asked("atlas", http.MethodPost, "/workflows/estate.check/runs", body)
	if code != http.StatusOK || again["id"] != first["id"] {
		t.Errorf("said again: %d, run %v, want 200 and %v", code, again["id"], first["id"])
	}
	if code, other := w.asked("mint", http.MethodPost, "/workflows/estate.check/runs", body); code != http.StatusCreated || other["id"] == first["id"] {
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
