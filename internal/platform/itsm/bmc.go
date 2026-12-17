// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package itsm

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// BMCConfig is how BMC Helix ITSM is reached — the AR System REST API's
// address, a user's name and password — and how an incident is opened
// there: whom for, the support group it is put to, and its impact and
// urgency as BMC words them («4-Minor/Localized», «4-Low»).
type BMCConfig struct {
	ServerURL           string `json:"server_url"`
	Username            string `json:"username"`
	Password            string `json:"password"`
	CustomerFirstName   string `json:"customer_first_name"`
	CustomerLastName    string `json:"customer_last_name"`
	SupportCompany      string `json:"support_company"`
	SupportOrganization string `json:"support_organization"`
	SupportGroup        string `json:"support_group"`
	Impact              string `json:"impact"`
	Urgency             string `json:"urgency"`
}

// BMC Helix ITSM: an incident is an entry of the `HPD:Help Desk` form,
// opened through `HPD:IncidentInterface_Create` and read and changed
// through the AR System REST API, by its Incident Number. The user's name
// and password are traded for a token that signs the calls for an hour; it
// is traded again a little before, and once more when it is turned away.
//
// BMC does not say which moves its process allows, nor give a link to an
// incident: every status but the one it is in is offered, Pending asks why
// and Resolved asks why and how, and BMC turns away what its process does
// not allow, in its own words. An incident Resolved, Closed or Cancelled is
// closed.
//
// Its group is its support group, by its Support Group ID. The assignee is
// let go when the group changes: BMC keeps an assignee only of the group.
//
// The form and field names are those BMC documents; what an installation
// changed it says when it refuses.
type BMC struct {
	api api
	cfg BMCConfig

	mu       sync.Mutex
	token    string
	tradedAt time.Time
}

const (
	// bmcToken is how long a token is used before another is traded for:
	// BMC's last an hour.
	bmcToken = 50 * time.Minute
	// bmcSummary is how many characters BMC's summary of an incident holds.
	bmcSummary = 100

	bmcHelpDesk = "HPD:Help Desk"
	bmcPeople   = "CTM:People"
	bmcGroups   = "CTM:Support Group"
)

// bmcStatuses are in the order the process goes through them.
var bmcStatuses = []string{"New", "Assigned", "In Progress", "Pending", "Resolved", "Closed", "Cancelled"}

const bmcFields = "Incident Number,Description,Detailed Decription,Status,Status_Reason," +
	"Assigned Support Company,Assigned Support Organization,Assigned Group,Assigned Group ID," +
	"Assignee,Assignee Login ID,Submit Date,Last Modified Date,Last Modified By"

func bmcDone(status string) bool {
	return status == "Resolved" || status == "Closed" || status == "Cancelled"
}

// NewBMC builds the bmc backend.
func NewBMC(cfg BMCConfig) (*BMC, error) {
	err := filled("bmc", [2]string{"username", cfg.Username}, [2]string{"password", cfg.Password},
		[2]string{"customer_first_name", cfg.CustomerFirstName}, [2]string{"customer_last_name", cfg.CustomerLastName},
		[2]string{"support_company", cfg.SupportCompany}, [2]string{"support_organization", cfg.SupportOrganization},
		[2]string{"support_group", cfg.SupportGroup}, [2]string{"impact", cfg.Impact}, [2]string{"urgency", cfg.Urgency})
	if err != nil {
		return nil, err
	}
	a, err := newAPI("BMC Helix", cfg.ServerURL, bmcSaid)
	if err != nil {
		return nil, err
	}
	return &BMC{api: a, cfg: cfg}, nil
}

type bmcEntry struct {
	Values map[string]any `json:"values"`
	Links  struct {
		Self []struct {
			Href string `json:"href"`
		} `json:"self"`
	} `json:"_links"`
}

func (e bmcEntry) text(field string) string {
	s, _ := e.Values[field].(string)
	return s
}

// Name implements System.
func (b *BMC) Name() string { return "BMC Helix" }

// HasGroups implements System.
func (b *BMC) HasGroups() bool { return true }

// Open implements System.
func (b *BMC) Open(ctx context.Context, d Draft) (*Incident, error) {
	values := map[string]any{
		"First_Name":                    b.cfg.CustomerFirstName,
		"Last_Name":                     b.cfg.CustomerLastName,
		"Description":                   cut(d.Title, bmcSummary),
		"Detailed_Decription":           d.Description,
		"Impact":                        b.cfg.Impact,
		"Urgency":                       b.cfg.Urgency,
		"Reported Source":               "Direct Input",
		"Service_Type":                  "User Service Restoration",
		"Status":                        "Assigned",
		"Assigned Support Company":      b.cfg.SupportCompany,
		"Assigned Support Organization": b.cfg.SupportOrganization,
		"Assigned Group":                b.cfg.SupportGroup,
		"z1D_Action":                    "CREATE",
	}
	if d.Group != "" {
		group, err := b.group(ctx, d.Group)
		if err != nil {
			return nil, err
		}
		for k, v := range group {
			values[k] = v
		}
	}
	number := "fields=" + url.QueryEscape("values(Incident Number)")
	var made bmcEntry
	header, err := b.ask(ctx, http.MethodPost, bmcForm("HPD:IncidentInterface_Create")+"?"+number, map[string]any{"values": values}, &made)
	if err != nil {
		return nil, err
	}
	if at, err := url.Parse(header.Get("Location")); made.text("Incident Number") == "" && err == nil && at.Path != "" {
		// The number is on the entry made, where BMC says it is.
		if _, err := b.ask(ctx, http.MethodGet, at.EscapedPath()+"?"+number, nil, &made); err != nil {
			return nil, err
		}
	}
	ref := made.text("Incident Number")
	if ref == "" {
		return nil, b.api.refused(0, "BMC Helix made the incident but gave no Incident Number back")
	}
	i, err := b.must(ctx, ref)
	if err != nil || d.Assignee == "" {
		return i, err
	}
	return b.Assign(ctx, i, d.Assignee)
}

// Get implements System.
func (b *BMC) Get(ctx context.Context, ref string) (*Incident, error) {
	e, err := b.entry(ctx, ref)
	if err != nil || e == nil {
		return nil, err
	}
	return bmcIncident(*e), nil
}

// Changed implements System.
func (b *BMC) Changed(ctx context.Context, refs []string, since time.Time) ([]*Incident, error) {
	if len(refs) == 0 {
		return nil, nil
	}
	which := make([]string, 0, len(refs))
	for _, r := range refs {
		which = append(which, "'Incident Number' = "+inQuotes(r))
	}
	q := "(" + strings.Join(which, " OR ") + ")"
	if !since.IsZero() {
		q += " AND 'Last Modified Date' >= " + inQuotes(since.UTC().Format(time.RFC3339))
	}
	entries, err := b.find(ctx, bmcHelpDesk, q, bmcFields, "", len(refs))
	found := make([]*Incident, 0, len(entries))
	for _, e := range entries {
		found = append(found, bmcIncident(e))
	}
	return found, err
}

// Ways implements System.
func (b *BMC) Ways(_ context.Context, i *Incident) ([]Way, error) {
	ways := make([]Way, 0, len(bmcStatuses))
	for _, to := range bmcStatuses {
		if i.Stage == to || strings.HasPrefix(i.Stage, to+" — ") {
			continue
		}
		w := Way{ID: to, To: to, Closes: bmcDone(to), Asks: []Ask{}}
		if to == "Pending" || to == "Resolved" {
			w.Asks = append(w.Asks, Ask{Key: "Status_Reason", Label: "Status reason", Required: true})
		}
		if to == "Resolved" {
			w.Asks = append(w.Asks, Ask{Key: "Resolution", Label: "Resolution", Required: true})
		}
		ways = append(ways, w)
	}
	return ways, nil
}

// Move implements System.
func (b *BMC) Move(ctx context.Context, i *Incident, w Way, told map[string]string) (*Incident, error) {
	values := map[string]any{"Status": w.ID}
	for k, v := range answersTo(w, told) {
		values[k] = v
	}
	return b.change(ctx, i, values)
}

// Assign implements System.
func (b *BMC) Assign(ctx context.Context, i *Incident, person string) (*Incident, error) {
	if person == "" {
		return b.change(ctx, i, map[string]any{"Assignee Login ID": nil, "Assignee": nil})
	}
	found, err := b.find(ctx, bmcPeople, "'Remedy Login ID' = "+inQuotes(person), "Full Name", "", 1)
	if err != nil {
		return nil, err
	}
	if len(found) == 0 || found[0].text("Full Name") == "" {
		return nil, b.api.refused(0, "BMC Helix has no person %s", person)
	}
	return b.change(ctx, i, map[string]any{"Assignee Login ID": person, "Assignee": found[0].text("Full Name")})
}

// PutToGroup implements System.
func (b *BMC) PutToGroup(ctx context.Context, i *Incident, group string) (*Incident, error) {
	values := map[string]any{
		"Assigned Support Company": nil, "Assigned Support Organization": nil, "Assigned Group": nil, "Assigned Group ID": nil,
	}
	if group != "" {
		var err error
		if values, err = b.group(ctx, group); err != nil {
			return nil, err
		}
	}
	values["Assignee Login ID"], values["Assignee"] = nil, nil
	return b.change(ctx, i, values)
}

// Retitle implements System.
func (b *BMC) Retitle(ctx context.Context, i *Incident, title string) (*Incident, error) {
	return b.change(ctx, i, map[string]any{"Description": cut(title, bmcSummary)})
}

// Describe implements System.
func (b *BMC) Describe(ctx context.Context, i *Incident, description string) (*Incident, error) {
	return b.change(ctx, i, map[string]any{"Detailed Decription": description})
}

// People implements System.
func (b *BMC) People(ctx context.Context, part string, limit int, group string) ([]Person, error) {
	form, login, q := bmcPeople, "Remedy Login ID", `'Support Staff' = "Yes" AND 'Profile Status' = "Enabled"`
	if group != "" {
		form, login, q = "CTM:Support Group Association", "Login ID", "'Support Group ID' = "+inQuotes(group)
	}
	found, err := b.named(ctx, form, q, login, "Full Name", part, limit)
	people := make([]Person, 0, len(found))
	for _, g := range found {
		people = append(people, Person(g))
	}
	return people, err
}

// Groups implements System.
func (b *BMC) Groups(ctx context.Context, part string, limit int) ([]Group, error) {
	return b.named(ctx, bmcGroups, `'Status' = "Enabled"`, "Support Group ID", "Support Group Name", part, limit)
}

// PersonByEmail implements System.
func (b *BMC) PersonByEmail(ctx context.Context, email string) (*Person, error) {
	q := "'Internet E-mail' = " + inQuotes(email) + ` AND 'Profile Status' = "Enabled"`
	found, err := b.named(ctx, bmcPeople, q, "Remedy Login ID", "Full Name", "", 2)
	if err != nil || len(found) != 1 {
		return nil, err
	}
	p := Person(found[0])
	return &p, nil
}

// named finds the entries of a form whose name holds part, by name.
func (b *BMC) named(ctx context.Context, form, q, id, name, part string, limit int) ([]Group, error) {
	if part != "" {
		q += " AND '" + name + "' LIKE " + inQuotes("%"+part+"%")
	}
	entries, err := b.find(ctx, form, q, id+","+name, name+".asc", limit)
	found := make([]Group, 0, len(entries))
	for _, e := range entries {
		if v := e.text(id); v != "" {
			found = append(found, Group{ID: v, Name: firstOf(e.text(name), v)})
		}
	}
	return found, err
}

// group is what an incident is put to this support group by: its id, its
// name and where it belongs.
func (b *BMC) group(ctx context.Context, id string) (map[string]any, error) {
	found, err := b.find(ctx, bmcGroups, "'Support Group ID' = "+inQuotes(id), "Support Group ID,Support Group Name,Company,Support Organization", "", 1)
	if err != nil {
		return nil, err
	}
	if len(found) == 0 || found[0].text("Support Group ID") == "" {
		return nil, b.api.refused(0, "BMC Helix has no support group %s", id)
	}
	return map[string]any{
		"Assigned Support Company":      found[0].text("Company"),
		"Assigned Support Organization": found[0].text("Support Organization"),
		"Assigned Group":                found[0].text("Support Group Name"),
		"Assigned Group ID":             found[0].text("Support Group ID"),
	}, nil
}

func (b *BMC) change(ctx context.Context, i *Incident, values map[string]any) (*Incident, error) {
	e, err := b.entry(ctx, i.Ref)
	if err != nil {
		return nil, err
	}
	if e == nil || len(e.Links.Self) == 0 {
		return nil, b.api.refused(0, "BMC Helix has no incident %s", i.Ref)
	}
	self, err := url.Parse(e.Links.Self[0].Href)
	if err != nil {
		return nil, b.api.refused(0, "BMC Helix gave an address of %s that does not read", i.Ref)
	}
	if _, err := b.ask(ctx, http.MethodPut, self.EscapedPath(), map[string]any{"values": values}, nil); err != nil {
		return nil, err
	}
	return b.must(ctx, i.Ref)
}

func (b *BMC) must(ctx context.Context, ref string) (*Incident, error) {
	i, err := b.Get(ctx, ref)
	if err == nil && i == nil {
		err = b.api.refused(0, "BMC Helix has no incident %s", ref)
	}
	return i, err
}

func (b *BMC) entry(ctx context.Context, number string) (*bmcEntry, error) {
	found, err := b.find(ctx, bmcHelpDesk, "'Incident Number' = "+inQuotes(number), bmcFields, "", 1)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	return &found[0], nil
}

func (b *BMC) find(ctx context.Context, form, q, fields, sort string, limit int) ([]bmcEntry, error) {
	query := url.Values{"q": {q}, "fields": {"values(" + fields + ")"}, "limit": {strconv.Itoa(limit)}}
	if sort != "" {
		query.Set("sort", sort)
	}
	var body struct {
		Entries []bmcEntry `json:"entries"`
	}
	_, err := b.ask(ctx, http.MethodGet, bmcForm(form)+"?"+query.Encode(), nil, &body)
	return body.Entries, err
}

func bmcForm(name string) string { return "/api/arsys/v1/entry/" + url.PathEscape(name) }

func bmcIncident(e bmcEntry) *Incident {
	status, number := e.text("Status"), e.text("Incident Number")
	i := &Incident{
		Ref: number, Number: number,
		Title: e.text("Description"), Description: e.text("Detailed Decription"),
		Stage: status, Closed: bmcDone(status), MovedBy: e.text("Last Modified By"),
		CreatedAt: offsetTime(e.text("Submit Date")), UpdatedAt: offsetTime(e.text("Last Modified Date")),
	}
	if reason := e.text("Status_Reason"); reason != "" {
		i.Stage += " — " + reason
	}
	if group := e.text("Assigned Group"); group != "" {
		i.Group = &Group{ID: firstOf(e.text("Assigned Group ID"), group), Name: group}
	}
	if login := e.text("Assignee Login ID"); login != "" {
		i.Assignee = &Person{ID: login, Name: firstOf(e.text("Assignee"), login)}
	}
	return i
}

// ask signs the call with the token; one BMC let go of before its hour is
// traded for another, once.
func (b *BMC) ask(ctx context.Context, method, path string, body, out any) (http.Header, error) {
	for again := false; ; again = true {
		token, err := b.signed(ctx, again)
		if err != nil {
			return nil, err
		}
		header, err := b.api.call(ctx, method, path, func(r *http.Request) { r.Header.Set("Authorization", "AR-JWT "+token) }, body, out)
		var refused *RefusedError
		if !again && errors.As(err, &refused) && refused.Status == http.StatusUnauthorized {
			continue
		}
		return header, err
	}
}

func (b *BMC) signed(ctx context.Context, fresh bool) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !fresh && b.token != "" && time.Since(b.tradedAt) < bmcToken {
		return b.token, nil
	}
	form := url.Values{"username": {b.cfg.Username}, "password": {b.cfg.Password}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.api.base+"/api/jwt/login", strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	status, _, raw, err := b.api.do(req)
	if err != nil {
		return "", err
	}
	token := strings.TrimSpace(string(raw))
	if status < 200 || status > 299 || token == "" {
		return "", b.api.refused(status, "BMC Helix did not let %s sign in (it answered %d)", b.cfg.Username, status)
	}
	b.token, b.tradedAt = token, time.Now()
	return token, nil
}

// inQuotes is a value in a qualification: in double quotes, a quote in it
// doubled.
func inQuotes(v string) string { return `"` + strings.ReplaceAll(v, `"`, `""`) + `"` }

func cut(text string, max int) string {
	if r := []rune(text); len(r) > max {
		return string(r[:max])
	}
	return text
}

func bmcSaid(body []byte) string {
	type message struct {
		Text     string `json:"messageText"`
		Appended string `json:"messageAppendedText"`
		Message  string `json:"message"`
	}
	var many []message
	if json.Unmarshal(body, &many) != nil {
		var one message
		_ = json.Unmarshal(body, &one)
		many = []message{one}
	}
	var words []string
	for _, m := range many {
		for _, w := range []string{m.Text, m.Appended, m.Message} {
			if w != "" {
				words = append(words, w)
			}
		}
	}
	return strings.Join(words, ": ")
}
