// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package tasks

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/aurelion-solutions/backplane/internal/integrations/connectors/wire"
	"github.com/labstack/echo/v4"
)

func call(e *echo.Echo, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

func TestATaskSentOverHTTPIsReadBackWithItsResult(t *testing.T) {
	f := newFixture(t)
	e := echo.New()
	RegisterRoutes(e.Group("/api/v0"), f.svc)

	rec := call(e, http.MethodPost, "/api/v0/connector-tasks",
		`{"connector":"mock.msk-1","operation":"create_account","target":{"username":"ivanov","password":"s3cret"}}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), "s3cret") {
		t.Fatal("the answer shows the input")
	}
	var sent TaskWire
	if err := json.Unmarshal(rec.Body.Bytes(), &sent); err != nil {
		t.Fatal(err)
	}
	if sent.Status != StatusSent || sent.Error != nil || sent.FinishedAt != nil {
		t.Fatalf("sent %+v", sent)
	}

	task := f.repo.tasks[uuidOf(t, sent.ID)]
	report := `{"payload":{"id":17},"resultStorageRef":null}`
	if _, err := f.svc.Accept(t.Context(), f.mock.answer(t, task.ID, wire.TypeResult, okResult(1, 1, report), testNow)); err != nil {
		t.Fatal(err)
	}

	rec = call(e, http.MethodGet, "/api/v0/connector-tasks/"+sent.ID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var detail TaskDetailWire
	if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if detail.Status != wire.StatusOK || len(detail.Results) != 1 || string(detail.Results[0].Report) != report {
		t.Fatalf("detail %s", rec.Body)
	}
	if strings.Contains(rec.Body.String(), "s3cret") {
		t.Fatal("the task shows the input")
	}

	rec = call(e, http.MethodGet, "/api/v0/connector-tasks?connector=mock.ber-1", "")
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("another connector's list: %d %s", rec.Code, rec.Body)
	}
}

func TestWhatCannotBeSentOrFoundOverHTTPSaysSo(t *testing.T) {
	f := newFixture(t)
	e := echo.New()
	RegisterRoutes(e.Group("/api/v0"), f.svc)

	cases := map[string]struct {
		method, path, body string
		want               int
	}{
		"a connector nobody registered": {http.MethodPost, "/api/v0/connector-tasks", `{"connector":"ghost","operation":"x"}`, http.StatusNotFound},
		"no operation":                  {http.MethodPost, "/api/v0/connector-tasks", `{"connector":"mock.msk-1"}`, http.StatusBadRequest},
		"not JSON":                      {http.MethodPost, "/api/v0/connector-tasks", `{`, http.StatusBadRequest},
		"a task nobody sent":            {http.MethodGet, "/api/v0/connector-tasks/019b0000-0000-7000-8000-000000000000", "", http.StatusNotFound},
		"an id that is not one":         {http.MethodGet, "/api/v0/connector-tasks/nope", "", http.StatusNotFound},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if rec := call(e, tc.method, tc.path, tc.body); rec.Code != tc.want {
				t.Fatalf("status %d, want %d: %s", rec.Code, tc.want, rec.Body)
			}
		})
	}
}

func TestAReaderThatKeepsItsPlaceGetsEndedTasksInTheOrderTheyEnded(t *testing.T) {
	f := newFixture(t)
	e := echo.New()
	RegisterRoutes(e.Group("/api/v0"), f.svc)
	send := func(target string) *Task {
		t.Helper()
		task, err := f.svc.Send(t.Context(), SendRequest{Connector: f.mock.name, Operation: "collect", TargetName: target})
		if err != nil {
			t.Fatal(err)
		}
		return task
	}
	end := func(task *Task, at time.Time) {
		t.Helper()
		*f.clock = at
		if _, err := f.svc.Accept(t.Context(), f.mock.answer(t, task.ID, wire.TypeResult, okResult(1, 1, `{}`), at)); err != nil {
			t.Fatal(err)
		}
	}
	first, second, open := send("vc-msk"), send("vc-spb"), send("vc-ekb")
	// The one sent later ends first.
	end(second, testNow.Add(time.Minute))
	end(first, testNow.Add(2*time.Minute))

	list := func(since time.Time) []TaskWire {
		t.Helper()
		rec := call(e, http.MethodGet, "/api/v0/connector-tasks?ended_since="+since.Format(time.RFC3339Nano), "")
		if rec.Code != http.StatusOK {
			t.Fatalf("status %d: %s", rec.Code, rec.Body)
		}
		var out []TaskWire
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	all := list(testNow)
	if len(all) != 2 || all[0].TargetName != "vc-spb" || all[1].TargetName != "vc-msk" {
		t.Fatalf("ended since the start: %+v, with %s still open", all, open.ID)
	}
	if later := list(testNow.Add(2 * time.Minute)); len(later) != 1 || later[0].ID != first.ID.String() {
		t.Fatalf("ended since the second minute: %+v", later)
	}

	if rec := call(e, http.MethodGet, "/api/v0/connector-tasks?ended_since=yesterday", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("a time that is none: status %d", rec.Code)
	}
}

func TestOverHTTPATaskWithNoConnectorToGoToSaysWhy(t *testing.T) {
	f := newFixture(t)
	e := echo.New()
	RegisterRoutes(e.Group("/api/v0"), f.svc)

	for body, want := range map[string]int{
		`{"application":"ad.msk","operation":"list_accounts"}`:              http.StatusAccepted,
		`{"application":"jira","operation":"list_accounts"}`:                http.StatusConflict,
		`{"application":"ghost","operation":"list_accounts"}`:               http.StatusNotFound,
		`{"application":"ad.msk","connector":"mock.msk-1","operation":"x"}`: http.StatusBadRequest,
	} {
		rec := call(e, http.MethodPost, "/api/v0/connector-tasks", body)
		if rec.Code != want {
			t.Errorf("%s: status %d, want %d: %s", body, rec.Code, want, rec.Body)
		}
		if want == http.StatusConflict && !strings.Contains(rec.Body.String(), "no connector carries the tags jira") {
			t.Errorf("%s: does not say why: %s", body, rec.Body)
		}
	}
}
