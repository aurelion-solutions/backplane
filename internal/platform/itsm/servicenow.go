// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package itsm

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ServiceNowConfig is how ServiceNow is reached: the instance, an
// integration user's name and password, and the user_name of the caller an
// incident is raised for, empty for none.
type ServiceNowConfig struct {
	InstanceURL string `json:"instance_url"`
	Username    string `json:"username"`
	Password    string `json:"password"`
	Caller      string `json:"caller"`
}

// ServiceNow: an incident is a row of the `incident` table, opened, read
// and changed through the Table API by its sys_id. Every field is read with
// its value and the label it is shown by; a date's value is UTC.
//
// ServiceNow does not say which moves its rules allow: every state its
// `incident.state` choices hold is offered, and a move its rules turn away
// comes back refused in its words. On Hold asks the reason; Resolved and
// Closed ask the resolution code and notes, which ServiceNow requires. An
// incident Resolved, Closed or Canceled is closed.
//
// Its group is the assignment group, an active one of `sys_user_group`.
// The assignee is let go when the group changes, as ServiceNow's own form
// does.
type ServiceNow struct {
	api api
	cfg ServiceNowConfig

	mu      sync.Mutex
	choices map[string][]Choice
	caller  string
}

// The states that ask something or are closed, by their value in a
// baseline instance.
const (
	snowOnHold   = "3"
	snowResolved = "6"
	snowClosed   = "7"
	snowCanceled = "8"
)

func snowDone(state string) bool {
	return state == snowResolved || state == snowClosed || state == snowCanceled
}

const snowShown = "sysparm_display_value=all&sysparm_exclude_reference_link=true&sysparm_fields=" +
	"sys_id,number,short_description,description,state,hold_reason,assignment_group,assigned_to," +
	"sys_created_on,sys_updated_on,sys_updated_by"

// NewServiceNow builds the servicenow backend.
func NewServiceNow(cfg ServiceNowConfig) (*ServiceNow, error) {
	if err := filled("servicenow", [2]string{"username", cfg.Username}, [2]string{"password", cfg.Password}); err != nil {
		return nil, err
	}
	a, err := newAPI("ServiceNow", cfg.InstanceURL, snowSaid)
	if err != nil {
		return nil, err
	}
	return &ServiceNow{api: a, cfg: cfg, choices: map[string][]Choice{}}, nil
}

// snowRow is a row with each field as sysparm_display_value=all gives it.
type snowRow map[string]struct {
	Value   string `json:"value"`
	Display string `json:"display_value"`
}

func (r snowRow) ref(field string) (id, name string) {
	f := r[field]
	return f.Value, firstOf(f.Display, f.Value)
}

func (r snowRow) time(field string) time.Time {
	t, _ := time.Parse(time.DateTime, r[field].Value)
	return t
}

// Name implements System.
func (s *ServiceNow) Name() string { return "ServiceNow" }

// HasGroups implements System.
func (s *ServiceNow) HasGroups() bool { return true }

// Open implements System.
func (s *ServiceNow) Open(ctx context.Context, d Draft) (*Incident, error) {
	fields := map[string]string{"short_description": d.Title, "description": d.Description}
	if s.cfg.Caller != "" {
		caller, err := s.callerID(ctx)
		if err != nil {
			return nil, err
		}
		fields["caller_id"] = caller
	}
	if d.Group != "" {
		fields["assignment_group"] = d.Group
	}
	if d.Assignee != "" {
		fields["assigned_to"] = d.Assignee
	}
	return s.write(ctx, http.MethodPost, "/api/now/table/incident?"+snowShown, fields)
}

// Get implements System.
func (s *ServiceNow) Get(ctx context.Context, ref string) (*Incident, error) {
	var body struct {
		Result snowRow `json:"result"`
	}
	err := s.ask(ctx, http.MethodGet, "/api/now/table/incident/"+url.PathEscape(ref)+"?"+snowShown, nil, &body)
	if err != nil || body.Result == nil {
		return nil, err
	}
	return s.incident(body.Result), nil
}

// Changed implements System.
func (s *ServiceNow) Changed(ctx context.Context, refs []string, since time.Time) ([]*Incident, error) {
	if len(refs) == 0 {
		return nil, nil
	}
	query := "sys_idIN" + bare(strings.Join(refs, ","))
	if !since.IsZero() {
		query += fmt.Sprintf("^sys_updated_onRELATIVEGE@minute@ago@%d", minutesSince(since))
	}
	var body struct {
		Result []snowRow `json:"result"`
	}
	path := "/api/now/table/incident?sysparm_query=" + url.QueryEscape(query) + "&sysparm_limit=" + strconv.Itoa(len(refs)) + "&" + snowShown
	if err := s.ask(ctx, http.MethodGet, path, nil, &body); err != nil {
		return nil, err
	}
	found := make([]*Incident, 0, len(body.Result))
	for _, row := range body.Result {
		found = append(found, s.incident(row))
	}
	return found, nil
}

// Ways implements System.
func (s *ServiceNow) Ways(ctx context.Context, i *Incident) ([]Way, error) {
	states, err := s.choicesOf(ctx, "state")
	if err != nil {
		return nil, err
	}
	ways := make([]Way, 0, len(states))
	for _, state := range states {
		if i.Stage == state.Label || strings.HasPrefix(i.Stage, state.Label+" — ") {
			continue
		}
		w := Way{ID: state.Value, To: state.Label, Closes: snowDone(state.Value), Asks: []Ask{}}
		switch state.Value {
		case snowOnHold:
			err = s.asks(ctx, &w, "hold_reason", "On hold reason")
		case snowResolved, snowClosed:
			err = s.asks(ctx, &w, "close_code", "Resolution code")
			w.Asks = append(w.Asks, Ask{Key: "close_notes", Label: "Resolution notes", Required: true})
		}
		if err != nil {
			return nil, err
		}
		ways = append(ways, w)
	}
	return ways, nil
}

// asks adds an ask of one of a field's choices; an instance that keeps
// none for it takes the words as they are typed.
func (s *ServiceNow) asks(ctx context.Context, w *Way, key, label string) error {
	choices, err := s.choicesOf(ctx, key)
	w.Asks = append(w.Asks, Ask{Key: key, Label: label, Required: true, Choices: choices})
	return err
}

// Move implements System.
func (s *ServiceNow) Move(ctx context.Context, i *Incident, w Way, told map[string]string) (*Incident, error) {
	fields := answersTo(w, told)
	fields["state"] = w.ID
	return s.change(ctx, i, fields)
}

// Assign implements System.
func (s *ServiceNow) Assign(ctx context.Context, i *Incident, person string) (*Incident, error) {
	return s.change(ctx, i, map[string]string{"assigned_to": person})
}

// PutToGroup implements System.
func (s *ServiceNow) PutToGroup(ctx context.Context, i *Incident, group string) (*Incident, error) {
	return s.change(ctx, i, map[string]string{"assignment_group": group, "assigned_to": ""})
}

// Retitle implements System.
func (s *ServiceNow) Retitle(ctx context.Context, i *Incident, title string) (*Incident, error) {
	return s.change(ctx, i, map[string]string{"short_description": title})
}

// Describe implements System.
func (s *ServiceNow) Describe(ctx context.Context, i *Incident, description string) (*Incident, error) {
	return s.change(ctx, i, map[string]string{"description": description})
}

// People implements System: the group's members when one is named, each by
// the fields of the user the membership names.
func (s *ServiceNow) People(ctx context.Context, part string, limit int, group string) ([]Person, error) {
	table, query, user := "sys_user", "", ""
	if group != "" {
		table, query, user = "sys_user_grmember", "group="+bare(group)+"^", "user."
	}
	rows, err := s.named(ctx, table, query, user, part, limit)
	people := make([]Person, 0, len(rows))
	for _, r := range rows {
		people = append(people, Person(r))
	}
	return people, err
}

// Groups implements System.
func (s *ServiceNow) Groups(ctx context.Context, part string, limit int) ([]Group, error) {
	return s.named(ctx, "sys_user_group", "", "", part, limit)
}

// PersonByEmail implements System.
func (s *ServiceNow) PersonByEmail(ctx context.Context, email string) (*Person, error) {
	found, err := s.rows(ctx, "sys_user", "active=true^email="+bare(email), "", 2)
	if err != nil || len(found) != 1 {
		return nil, err
	}
	p := Person(found[0])
	return &p, nil
}

// named finds the active rows of a table whose name holds part, by name;
// prefix is the way to the record the name is of.
func (s *ServiceNow) named(ctx context.Context, table, query, prefix, part string, limit int) ([]Group, error) {
	query += prefix + "active=true"
	if part != "" {
		query += "^" + prefix + "nameLIKE" + bare(part)
	}
	return s.rows(ctx, table, query+"^ORDERBY"+prefix+"name", prefix, limit)
}

func (s *ServiceNow) rows(ctx context.Context, table, query, prefix string, limit int) ([]Group, error) {
	var body struct {
		Result []map[string]string `json:"result"`
	}
	path := "/api/now/table/" + table + "?sysparm_query=" + url.QueryEscape(query) +
		"&sysparm_fields=" + prefix + "sys_id," + prefix + "name&sysparm_limit=" + strconv.Itoa(limit)
	if err := s.ask(ctx, http.MethodGet, path, nil, &body); err != nil {
		return nil, err
	}
	found := make([]Group, 0, len(body.Result))
	for _, r := range body.Result {
		if id := r[prefix+"sys_id"]; id != "" {
			found = append(found, Group{ID: id, Name: firstOf(r[prefix+"name"], id)})
		}
	}
	return found, nil
}

// choicesOf are the choices an incident's field holds, in their order, read
// once.
func (s *ServiceNow) choicesOf(ctx context.Context, element string) ([]Choice, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if had, ok := s.choices[element]; ok {
		return had, nil
	}
	var body struct {
		Result []Choice `json:"result"`
	}
	query := "name=incident^element=" + element + "^inactive=false^language=en^ORDERBYsequence"
	path := "/api/now/table/sys_choice?sysparm_query=" + url.QueryEscape(query) + "&sysparm_fields=value,label"
	if err := s.ask(ctx, http.MethodGet, path, nil, &body); err != nil {
		return nil, err
	}
	var choices []Choice
	for _, c := range body.Result {
		choices = append(choices, Choice{Value: c.Value, Label: firstOf(c.Label, c.Value)})
	}
	s.choices[element] = choices
	return choices, nil
}

// callerID is the sys_id of the caller the settings name, found once.
func (s *ServiceNow) callerID(ctx context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.caller != "" {
		return s.caller, nil
	}
	found, err := s.rows(ctx, "sys_user", "user_name="+bare(s.cfg.Caller), "", 1)
	if err != nil {
		return "", err
	}
	if len(found) == 0 {
		return "", s.api.refused(0, "ServiceNow has no user %s to raise incidents for", s.cfg.Caller)
	}
	s.caller = found[0].ID
	return s.caller, nil
}

func (s *ServiceNow) change(ctx context.Context, i *Incident, fields map[string]string) (*Incident, error) {
	return s.write(ctx, http.MethodPatch, "/api/now/table/incident/"+url.PathEscape(i.Ref)+"?"+snowShown, fields)
}

func (s *ServiceNow) write(ctx context.Context, method, path string, fields map[string]string) (*Incident, error) {
	var body struct {
		Result snowRow `json:"result"`
	}
	if err := s.ask(ctx, method, path, fields, &body); err != nil {
		return nil, err
	}
	if body.Result == nil {
		return nil, s.api.refused(0, "ServiceNow answered without the incident")
	}
	return s.incident(body.Result), nil
}

func (s *ServiceNow) incident(r snowRow) *Incident {
	id := r["sys_id"].Value
	state, stage := r.ref("state")
	if held := r["hold_reason"].Display; state == snowOnHold && held != "" {
		stage += " — " + held
	}
	i := &Incident{
		Ref: id, Number: firstOf(r["number"].Value, id), URL: s.api.base + "/incident.do?sys_id=" + id,
		Title: r["short_description"].Value, Description: r["description"].Value,
		Stage: stage, Closed: snowDone(state), MovedBy: r["sys_updated_by"].Value,
		CreatedAt: r.time("sys_created_on"), UpdatedAt: r.time("sys_updated_on"),
	}
	if id, name := r.ref("assignment_group"); id != "" {
		i.Group = &Group{ID: id, Name: name}
	}
	if id, name := r.ref("assigned_to"); id != "" {
		i.Assignee = &Person{ID: id, Name: name}
	}
	return i
}

func (s *ServiceNow) ask(ctx context.Context, method, path string, body, out any) error {
	var sent any
	if fields, ok := body.(map[string]string); ok {
		sent = fields
	}
	_, err := s.api.call(ctx, method, path, func(r *http.Request) { r.SetBasicAuth(s.cfg.Username, s.cfg.Password) }, sent, out)
	return err
}

// bare is a value put into an encoded query, which `^` would end.
func bare(text string) string { return strings.ReplaceAll(text, "^", "") }

func snowSaid(body []byte) string {
	var b struct {
		Error struct {
			Message string `json:"message"`
			Detail  string `json:"detail"`
		} `json:"error"`
	}
	_ = json.Unmarshal(body, &b)
	if b.Error.Message != "" && b.Error.Detail != "" {
		return b.Error.Message + ": " + b.Error.Detail
	}
	return firstOf(b.Error.Message, b.Error.Detail)
}
