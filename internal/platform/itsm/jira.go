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
	"slices"
	"strings"
	"sync"
	"time"
)

// JiraConfig is how Jira Service Management Cloud is reached: the site, an
// account's email and API token, the service project's key and the request
// type an incident is raised as.
type JiraConfig struct {
	SiteURL     string `json:"site_url"`
	Email       string `json:"email"`
	APIToken    string `json:"api_token"`
	Project     string `json:"project"`
	RequestType string `json:"request_type"`
}

// Jira: an incident is a request of the request type the settings name,
// raised in their service project through the service desk API, then read,
// moved, put to someone and said anew through Jira's REST API version 2,
// whose text is plain — version 3 speaks the Atlassian document format. It
// goes by the issue's id, which stays when the issue moves to another
// project and its key changes.
//
// A move is one of the transitions Jira offers from the status an issue is
// in, asking for the fields its screen requires; a person is one Jira lets
// be assigned in the project. An issue whose status is of the Done
// category is closed. Jira has no group to put an issue to.
type Jira struct {
	api api
	cfg JiraConfig

	mu   sync.Mutex
	desk *jiraDesk
}

// jiraDesk is where requests are raised.
type jiraDesk struct{ desk, requestType string }

// jiraSearched is the most issues one search asks for.
const jiraSearched = 100

var jiraFields = []string{"summary", "description", "status", "assignee", "created", "updated"}

// NewJira builds the jira backend.
func NewJira(cfg JiraConfig) (*Jira, error) {
	err := filled("jira", [2]string{"email", cfg.Email}, [2]string{"api_token", cfg.APIToken},
		[2]string{"project", cfg.Project}, [2]string{"request_type", cfg.RequestType})
	if err != nil {
		return nil, err
	}
	a, err := newAPI("Jira", cfg.SiteURL, jiraSaid)
	if err != nil {
		return nil, err
	}
	return &Jira{api: a, cfg: cfg}, nil
}

type jiraUser struct {
	AccountID   string `json:"accountId"`
	DisplayName string `json:"displayName"`
	Email       string `json:"emailAddress"`
}

func (u jiraUser) person() Person {
	return Person{ID: u.AccountID, Name: firstOf(u.DisplayName, u.AccountID)}
}

type jiraStatus struct {
	Name     string `json:"name"`
	Category struct {
		Key string `json:"key"`
	} `json:"statusCategory"`
}

func (s jiraStatus) done() bool { return s.Category.Key == "done" }

type jiraIssue struct {
	ID     string `json:"id"`
	Key    string `json:"key"`
	Fields struct {
		Summary     string     `json:"summary"`
		Description string     `json:"description"`
		Status      jiraStatus `json:"status"`
		Assignee    *jiraUser  `json:"assignee"`
		Created     string     `json:"created"`
		Updated     string     `json:"updated"`
	} `json:"fields"`
	Changelog struct {
		Histories []struct {
			Created string   `json:"created"`
			Author  jiraUser `json:"author"`
			Items   []struct {
				Field string `json:"field"`
			} `json:"items"`
		} `json:"histories"`
	} `json:"changelog"`
}

// Name implements System.
func (j *Jira) Name() string { return "Jira" }

// HasGroups implements System.
func (j *Jira) HasGroups() bool { return false }

// Open implements System.
func (j *Jira) Open(ctx context.Context, d Draft) (*Incident, error) {
	at, err := j.where(ctx)
	if err != nil {
		return nil, err
	}
	var made struct {
		IssueID string `json:"issueId"`
	}
	err = j.ask(ctx, http.MethodPost, "/rest/servicedeskapi/request", map[string]any{
		"serviceDeskId":      at.desk,
		"requestTypeId":      at.requestType,
		"requestFieldValues": map[string]string{"summary": d.Title, "description": d.Description},
		"isAdfRequest":       false,
	}, &made)
	if err != nil {
		return nil, err
	}
	if made.IssueID == "" {
		return nil, j.api.refused(0, "Jira raised the request but gave no issue back")
	}
	if d.Assignee != "" {
		if err := j.ask(ctx, http.MethodPut, j.issue(made.IssueID)+"/assignee", map[string]any{"accountId": d.Assignee}, nil); err != nil {
			return nil, err
		}
	}
	return j.must(ctx, made.IssueID)
}

// Get implements System.
func (j *Jira) Get(ctx context.Context, ref string) (*Incident, error) {
	var issue jiraIssue
	path := j.issue(ref) + "?fields=" + strings.Join(jiraFields, ",") + "&expand=changelog"
	if err := j.ask(ctx, http.MethodGet, path, nil, &issue); err != nil || issue.ID == "" {
		return nil, err
	}
	return j.incident(issue), nil
}

// Changed implements System.
func (j *Jira) Changed(ctx context.Context, refs []string, since time.Time) ([]*Incident, error) {
	back := ""
	if !since.IsZero() {
		back = fmt.Sprintf(` AND updated >= "-%dm"`, minutesSince(since))
	}
	var found []*Incident
	for ids := range slices.Chunk(refs, jiraSearched) {
		token := ""
		for {
			body := map[string]any{
				"jql":        "id in (" + strings.Join(ids, ", ") + ")" + back + " ORDER BY id",
				"fields":     jiraFields,
				"expand":     "changelog",
				"maxResults": jiraSearched,
			}
			if token != "" {
				body["nextPageToken"] = token
			}
			var page struct {
				Issues    []jiraIssue `json:"issues"`
				NextToken string      `json:"nextPageToken"`
			}
			if err := j.ask(ctx, http.MethodPost, "/rest/api/2/search/jql", body, &page); err != nil {
				return nil, err
			}
			for _, issue := range page.Issues {
				found = append(found, j.incident(issue))
			}
			if token = page.NextToken; token == "" {
				break
			}
		}
	}
	return found, nil
}

// Ways implements System.
func (j *Jira) Ways(ctx context.Context, i *Incident) ([]Way, error) {
	type field struct {
		Required bool   `json:"required"`
		Name     string `json:"name"`
		Allowed  []struct {
			ID    string `json:"id"`
			Name  string `json:"name"`
			Value string `json:"value"`
		} `json:"allowedValues"`
	}
	type transition struct {
		ID        string           `json:"id"`
		Name      string           `json:"name"`
		To        jiraStatus       `json:"to"`
		Available *bool            `json:"isAvailable"`
		Fields    map[string]field `json:"fields"`
	}
	var body struct {
		Transitions []transition `json:"transitions"`
	}
	if err := j.ask(ctx, http.MethodGet, j.issue(i.Ref)+"/transitions?expand=transitions.fields", nil, &body); err != nil {
		return nil, err
	}
	offered := slices.DeleteFunc(body.Transitions, func(t transition) bool { return t.Available != nil && !*t.Available })
	to := map[string]int{}
	for _, t := range offered {
		to[firstOf(t.To.Name, t.Name)]++
	}
	ways := make([]Way, 0, len(offered))
	for _, t := range offered {
		w := Way{ID: t.ID, To: firstOf(t.To.Name, t.Name), Closes: t.To.done(), Asks: []Ask{}}
		if to[w.To] > 1 {
			// Two transitions to one status are told apart by their own names.
			w.To += " (" + t.Name + ")"
		}
		for key, f := range t.Fields {
			if !f.Required {
				continue
			}
			ask := Ask{Key: key, Label: firstOf(f.Name, key), Required: true}
			if f.Allowed != nil {
				ask.Choices = []Choice{}
			}
			for _, v := range f.Allowed {
				if v.ID != "" {
					ask.Choices = append(ask.Choices, Choice{Value: v.ID, Label: firstOf(v.Name, v.Value, v.ID)})
				}
			}
			w.Asks = append(w.Asks, ask)
		}
		slices.SortFunc(w.Asks, func(a, b Ask) int { return strings.Compare(a.Key, b.Key) })
		ways = append(ways, w)
	}
	return ways, nil
}

// Move implements System.
func (j *Jira) Move(ctx context.Context, i *Incident, w Way, told map[string]string) (*Incident, error) {
	body := map[string]any{"transition": map[string]string{"id": w.ID}}
	given := answersTo(w, told)
	fields := map[string]any{}
	for _, a := range w.Asks {
		v, ok := given[a.Key]
		switch {
		case !ok:
		case a.Choices == nil:
			fields[a.Key] = v
		default:
			fields[a.Key] = map[string]string{"id": v}
		}
	}
	if len(fields) > 0 {
		body["fields"] = fields
	}
	return j.change(ctx, http.MethodPost, i.Ref, "/transitions", body)
}

// Assign implements System.
func (j *Jira) Assign(ctx context.Context, i *Incident, person string) (*Incident, error) {
	body := map[string]any{"accountId": nil}
	if person != "" {
		body["accountId"] = person
	}
	return j.change(ctx, http.MethodPut, i.Ref, "/assignee", body)
}

// PutToGroup implements System: Jira has none.
func (j *Jira) PutToGroup(context.Context, *Incident, string) (*Incident, error) {
	return nil, j.api.refused(0, "Jira puts an issue to a person, not to a group")
}

// Retitle implements System.
func (j *Jira) Retitle(ctx context.Context, i *Incident, title string) (*Incident, error) {
	return j.change(ctx, http.MethodPut, i.Ref, "", map[string]any{"fields": map[string]string{"summary": title}})
}

// Describe implements System.
func (j *Jira) Describe(ctx context.Context, i *Incident, description string) (*Incident, error) {
	return j.change(ctx, http.MethodPut, i.Ref, "", map[string]any{"fields": map[string]string{"description": description}})
}

// People implements System. Jira finds nobody by nothing: the list waits
// for a letter.
func (j *Jira) People(ctx context.Context, part string, limit int, _ string) ([]Person, error) {
	if part == "" {
		return nil, nil
	}
	users, err := j.assignable(ctx, part, limit)
	if err != nil {
		return nil, err
	}
	people := make([]Person, 0, len(users))
	for _, u := range users {
		people = append(people, u.person())
	}
	return people, nil
}

// PersonByEmail implements System. Jira hides an email its owner keeps
// private: the one person it then finds by it is taken.
func (j *Jira) PersonByEmail(ctx context.Context, email string) (*Person, error) {
	users, err := j.assignable(ctx, email, 10)
	if err != nil {
		return nil, err
	}
	same := slices.DeleteFunc(slices.Clone(users), func(u jiraUser) bool { return !strings.EqualFold(u.Email, email) })
	if len(same) == 0 && len(users) == 1 && users[0].Email == "" {
		same = users
	}
	if len(same) != 1 {
		return nil, nil
	}
	p := same[0].person()
	return &p, nil
}

// Groups implements System: Jira has none.
func (j *Jira) Groups(context.Context, string, int) ([]Group, error) { return nil, nil }

func (j *Jira) assignable(ctx context.Context, query string, limit int) (users []jiraUser, err error) {
	q := url.Values{"project": {j.cfg.Project}, "query": {query}, "maxResults": {fmt.Sprint(limit)}}
	err = j.ask(ctx, http.MethodGet, "/rest/api/2/user/assignable/search?"+q.Encode(), nil, &users)
	return users, err
}

// where finds the project's service desk and the request type, once.
func (j *Jira) where(ctx context.Context) (*jiraDesk, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.desk != nil {
		return j.desk, nil
	}
	var desks struct {
		Values []struct {
			ID         string `json:"id"`
			ProjectKey string `json:"projectKey"`
		} `json:"values"`
	}
	if err := j.ask(ctx, http.MethodGet, "/rest/servicedeskapi/servicedesk?limit=100", nil, &desks); err != nil {
		return nil, err
	}
	at := jiraDesk{}
	for _, d := range desks.Values {
		if d.ProjectKey == j.cfg.Project {
			at.desk = d.ID
		}
	}
	if at.desk == "" {
		return nil, j.api.refused(0, "Jira has no service project %s", j.cfg.Project)
	}
	var types struct {
		Values []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"values"`
	}
	q := url.Values{"searchQuery": {j.cfg.RequestType}, "limit": {"50"}}
	path := "/rest/servicedeskapi/servicedesk/" + url.PathEscape(at.desk) + "/requesttype?" + q.Encode()
	if err := j.ask(ctx, http.MethodGet, path, nil, &types); err != nil {
		return nil, err
	}
	for _, t := range types.Values {
		if strings.EqualFold(t.Name, j.cfg.RequestType) {
			at.requestType = t.ID
		}
	}
	if at.requestType == "" {
		return nil, j.api.refused(0, "the service project %s has no request type %q", j.cfg.Project, j.cfg.RequestType)
	}
	j.desk = &at
	return j.desk, nil
}

func (j *Jira) issue(ref string) string { return "/rest/api/2/issue/" + url.PathEscape(ref) }

func (j *Jira) change(ctx context.Context, method, ref, path string, body any) (*Incident, error) {
	if err := j.ask(ctx, method, j.issue(ref)+path, body, nil); err != nil {
		return nil, err
	}
	return j.must(ctx, ref)
}

func (j *Jira) must(ctx context.Context, ref string) (*Incident, error) {
	i, err := j.Get(ctx, ref)
	if err == nil && i == nil {
		err = j.api.refused(0, "Jira has no issue %s", ref)
	}
	return i, err
}

func (j *Jira) incident(issue jiraIssue) *Incident {
	f := issue.Fields
	i := &Incident{
		Ref: issue.ID, Number: issue.Key, URL: j.api.base + "/browse/" + issue.Key,
		Title: f.Summary, Description: f.Description,
		Stage: f.Status.Name, Closed: f.Status.done(),
		CreatedAt: offsetTime(f.Created), UpdatedAt: offsetTime(f.Updated),
	}
	if f.Assignee != nil {
		p := f.Assignee.person()
		i.Assignee = &p
	}
	// Who moved it to the status it is in: the latest change of status Jira
	// kept.
	var last time.Time
	for _, h := range issue.Changelog.Histories {
		at := offsetTime(h.Created)
		for _, item := range h.Items {
			if item.Field == "status" && !at.Before(last) {
				last, i.MovedBy = at, h.Author.DisplayName
			}
		}
	}
	return i
}

func (j *Jira) ask(ctx context.Context, method, path string, body, out any) error {
	_, err := j.api.call(ctx, method, path, func(r *http.Request) { r.SetBasicAuth(j.cfg.Email, j.cfg.APIToken) }, body, out)
	return err
}

// offsetTime reads a time whose zone may be +0000, as Jira's and BMC's
// are, or +00:00. One that does not read is zero.
func offsetTime(text string) time.Time {
	for _, layout := range []string{"2006-01-02T15:04:05.999999999-0700", time.RFC3339Nano} {
		if t, err := time.Parse(layout, text); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

// jiraSaid is what Jira said went wrong: its messages, and each field's.
func jiraSaid(body []byte) string {
	var b struct {
		Messages []string          `json:"errorMessages"`
		Errors   map[string]string `json:"errors"`
		Message  string            `json:"errorMessage"`
	}
	_ = json.Unmarshal(body, &b)
	words := b.Messages
	fields := make([]string, 0, len(b.Errors))
	for field, why := range b.Errors {
		fields = append(fields, field+": "+why)
	}
	slices.Sort(fields)
	words = append(words, fields...)
	if b.Message != "" {
		words = append(words, b.Message)
	}
	return strings.Join(words, "; ")
}
