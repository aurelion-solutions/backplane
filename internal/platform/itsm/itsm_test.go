// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package itsm

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

var ctx = context.Background()

// far is an outside system that answers each request as it is written
// here, by «METHOD path», and remembers the last body each was sent.
type far struct {
	*httptest.Server
	answers map[string]string
	sent    map[string]string
	asked   []string
}

func newFar(t *testing.T, answers map[string]string) *far {
	t.Helper()
	f := &far{answers: answers, sent: map[string]string{}}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		at := r.Method + " " + r.URL.Path
		body, _ := io.ReadAll(r.Body)
		f.sent[at] = string(body)
		f.asked = append(f.asked, at+"?"+r.URL.RawQuery)
		answer, ok := f.answers[at]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if status, body, refused := strings.Cut(answer, "!"); refused && status == "400" {
			w.WriteHeader(http.StatusBadRequest)
			answer = body
		}
		_, _ = io.WriteString(w, answer)
	}))
	t.Cleanup(f.Close)
	return f
}

// body is what was last sent to at, as JSON.
func (f *far) body(t *testing.T, at string) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal([]byte(f.sent[at]), &out); err != nil {
		t.Fatalf("%s was sent %q", at, f.sent[at])
	}
	return out
}

func TestJiraRaisesARequestAndReadsTheIssue(t *testing.T) {
	f := newFar(t, map[string]string{
		"GET /rest/servicedeskapi/servicedesk":               `{"values":[{"id":"1","projectKey":"HR"},{"id":"4","projectKey":"OPS"}]}`,
		"GET /rest/servicedeskapi/servicedesk/4/requesttype": `{"values":[{"id":"9","name":"Report an incident"}]}`,
		"POST /rest/servicedeskapi/request":                  `{"issueId":"10010"}`,
		"GET /rest/api/2/issue/10010": `{"id":"10010","key":"OPS-12","fields":{"summary":"Disk is full","description":null,
			"status":{"name":"In progress","statusCategory":{"key":"indeterminate"}},"assignee":{"accountId":"a1","displayName":"Anna"},
			"created":"2026-12-01T10:00:00.000+0300","updated":"2026-12-01T11:00:00.000+0300"},
			"changelog":{"histories":[
				{"created":"2026-12-01T11:00:00.000+0300","author":{"displayName":"Olga"},"items":[{"field":"status"}]},
				{"created":"2026-12-01T10:30:00.000+0300","author":{"displayName":"Ivan"},"items":[{"field":"status"}]}]}}`,
		"GET /rest/api/2/issue/10010/transitions": `{"transitions":[
			{"id":"5","name":"Resolve","to":{"name":"Done","statusCategory":{"key":"done"}},"fields":{
				"resolution":{"required":true,"name":"Resolution","allowedValues":[{"id":"1","name":"Fixed"}]},
				"comment":{"required":false,"name":"Comment"}}},
			{"id":"6","name":"Hidden","isAvailable":false,"to":{"name":"X"}}]}`,
		"POST /rest/api/2/issue/10010/transitions": ``,
	})
	j, err := NewJira(JiraConfig{SiteURL: f.URL, Email: "a@acme.com", APIToken: "t", Project: "OPS", RequestType: "report an incident"})
	if err != nil {
		t.Fatal(err)
	}
	i, err := j.Open(ctx, Draft{Title: "Disk is full"})
	if err != nil {
		t.Fatal(err)
	}
	if i.Number != "OPS-12" || i.Closed || i.Assignee.Name != "Anna" || i.MovedBy != "Olga" ||
		i.URL != f.URL+"/browse/OPS-12" || !i.CreatedAt.Equal(time.Date(2026, 12, 1, 7, 0, 0, 0, time.UTC)) {
		t.Fatalf("read %+v", i)
	}
	if sent := f.body(t, "POST /rest/servicedeskapi/request"); sent["serviceDeskId"] != "4" || sent["requestTypeId"] != "9" {
		t.Fatalf("raised %v", sent)
	}
	ways, err := j.Ways(ctx, i)
	if err != nil || len(ways) != 1 || !ways[0].Closes || len(ways[0].Asks) != 1 {
		t.Fatalf("ways %+v, %v", ways, err)
	}
	if _, err := j.Move(ctx, i, ways[0], map[string]string{"resolution": "1", "other": "x"}); err != nil {
		t.Fatal(err)
	}
	if sent := f.sent["POST /rest/api/2/issue/10010/transitions"]; sent != `{"fields":{"resolution":{"id":"1"}},"transition":{"id":"5"}}` {
		t.Fatalf("moved with %s", sent)
	}
}

func TestServiceNowReadsARowAndSaysItsRefusal(t *testing.T) {
	const row = `{"sys_id":{"value":"abc"},"number":{"value":"INC001"},"short_description":{"value":"Disk is full"},
		"state":{"value":"3","display_value":"On Hold"},"hold_reason":{"value":"5","display_value":"Awaiting Vendor"},
		"assignment_group":{"value":"g1","display_value":"Network"},"assigned_to":{"value":"","display_value":""},
		"sys_created_on":{"value":"2026-12-01 07:00:00","display_value":"2026-12-01 10:00:00"}}`
	f := newFar(t, map[string]string{
		"POST /api/now/table/incident":      `{"result":` + row + `}`,
		"GET /api/now/table/incident":       `{"result":[` + row + `]}`,
		"PATCH /api/now/table/incident/abc": `400!{"error":{"message":"Operation Failed","detail":"Data Policy Exception"}}`,
		"GET /api/now/table/sys_choice":     `{"result":[{"value":"3","label":"On Hold"},{"value":"6","label":"Resolved"}]}`,
	})
	s, err := NewServiceNow(ServiceNowConfig{InstanceURL: f.URL, Username: "u", Password: "p"})
	if err != nil {
		t.Fatal(err)
	}
	i, err := s.Open(ctx, Draft{Title: "Disk is full", Group: "g1"})
	if err != nil {
		t.Fatal(err)
	}
	if i.Stage != "On Hold — Awaiting Vendor" || i.Group.Name != "Network" || i.Assignee != nil || i.CreatedAt.Hour() != 7 {
		t.Fatalf("read %+v", i)
	}
	ways, err := s.Ways(ctx, i)
	if err != nil || len(ways) != 1 || ways[0].To != "Resolved" || len(ways[0].Asks) != 2 {
		t.Fatalf("ways %+v, %v", ways, err)
	}
	_, err = s.Move(ctx, i, ways[0], nil)
	var refused *RefusedError
	if !errors.As(err, &refused) || refused.Said != "ServiceNow answered 400: Operation Failed: Data Policy Exception" {
		t.Fatalf("said %v", err)
	}
	if _, err := s.Changed(ctx, []string{"abc", "def^active=true"}, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if last := f.asked[len(f.asked)-1]; !strings.Contains(last, "sys_idINabc%2Cdefactive%3Dtrue&") {
		t.Fatalf("a value got out of its query: %s", last)
	}
	if i, err := s.Get(ctx, "gone"); i != nil || err != nil {
		t.Fatalf("one that is not there: %v, %v", i, err)
	}
}

func TestBMCSignsInAgainWhenItsTokenIsTurnedAway(t *testing.T) {
	signed, changed := 0, ""
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/jwt/login", func(w http.ResponseWriter, _ *http.Request) {
		signed++
		_, _ = io.WriteString(w, strings.Repeat("t", signed))
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "AR-JWT tt" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Method == http.MethodPut {
			raw, _ := io.ReadAll(r.Body)
			changed = r.URL.EscapedPath() + " " + string(raw)
			return
		}
		_, _ = io.WriteString(w, `{"entries":[{"values":{"Incident Number":"INC01","Status":"Resolved","Status_Reason":"No Further Action",
			"Assigned Group":"Desk","Assigned Group ID":"G1"},
			"_links":{"self":[{"href":"https://inside.example/api/arsys/v1/entry/HPD:Help%20Desk/01%7C01"}]}}]}`)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	b, err := NewBMC(BMCConfig{
		ServerURL: srv.URL, Username: "u", Password: "p", CustomerFirstName: "A", CustomerLastName: "B",
		SupportCompany: "C", SupportOrganization: "O", SupportGroup: "G", Impact: "4-Minor/Localized", Urgency: "4-Low",
	})
	if err != nil {
		t.Fatal(err)
	}
	i, err := b.Get(ctx, "INC01")
	if err != nil || signed != 2 {
		t.Fatalf("signed in %d times, %v", signed, err)
	}
	if !i.Closed || i.Stage != "Resolved — No Further Action" || i.Group.ID != "G1" {
		t.Fatalf("read %+v", i)
	}
	if _, err := b.Retitle(ctx, i, strings.Repeat("я", 150)); err != nil {
		t.Fatal(err)
	}
	want := `/api/arsys/v1/entry/HPD:Help%20Desk/01%7C01 {"values":{"Description":"` + strings.Repeat("я", 100) + `"}}`
	if changed != want {
		t.Fatalf("changed %s", changed)
	}
}
