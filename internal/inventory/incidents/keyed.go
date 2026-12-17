// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package incidents

import (
	"context"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"github.com/aurelion-solutions/backplane/internal/inventory/directory_users"
	"github.com/aurelion-solutions/backplane/internal/platform/itsm"
)

// An incident a workflow keeps goes by a key: the workflow's own name for
// it in its product, as `drift:prod:vm_team_B`. The newest incident of the
// key is the one kept up to date, until it is closed; then the next
// objects the key has open a new one.

// What became of the incident of a key.
const (
	DidOpen     = "opened"
	DidChange   = "changed"
	DidNothing  = "nothing"
	DidLeave    = "unchanged"
	DidClose    = "closed"
	DidNotClose = "not_closed"
)

const (
	// listedMax is how much of an outside incident's description its list
	// of what is off may take.
	listedMax = 8000
	// teamsLookedAt is how many teams holding a name are looked at to find
	// the one of that name.
	teamsLookedAt = 50
)

// KeepPayload is the body of PUT /incidents/keyed: what is wrong under the
// key now. Team goes by its name and Assignee by their email; with the
// title and the description they are only what a new incident is opened
// with.
type KeepPayload struct {
	Key         string       `json:"key"`
	Title       string       `json:"title"`
	Description string       `json:"description"`
	Team        string       `json:"team"`
	Assignee    string       `json:"assignee"`
	Objects     []KeptObject `json:"objects"`
	Close       ClosePayload `json:"close"`
	By          string       `json:"by"`
}

// KeptObject is an object, the name it is listed by in an outside system,
// and what is off on it.
type KeptObject struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Off  string `json:"off"`
}

// ClosePayload is how the incident is closed once nothing is wrong: the
// closed stage it goes to — the first a way leads to when To is empty —
// and what that way asks, by key.
type ClosePayload struct {
	To      string            `json:"to"`
	Answers map[string]string `json:"answers"`
}

// Kept is what became of the incident of a key.
type Kept struct {
	// Number is empty when the key has no incident.
	Number string `json:"number,omitempty"`
	Did    string `json:"did"`
	// LeftOut is how many objects it could not hold.
	LeftOut int `json:"left_out"`
	// Why says why it was not closed.
	Why string `json:"why,omitempty"`
}

// MoveKeyedPayload is the body of POST /incidents/keyed/moves.
type MoveKeyedPayload struct {
	Key     string            `json:"key"`
	To      string            `json:"to"`
	Answers map[string]string `json:"answers"`
	By      string            `json:"by"`
}

// PatchKeyedPayload is the body of PATCH /incidents/keyed: what is absent
// stays; a team by name and an assignee by email, null for none.
type PatchKeyedPayload struct {
	Key         string  `json:"key"`
	Description *string `json:"description"`
	Team        Given   `json:"team"`
	Assignee    Given   `json:"assignee"`
	By          string  `json:"by"`
}

// Keep brings the incident of a key up to what is wrong now: opens it when
// there is something and none is open, makes its objects these while it is,
// and closes it when there is nothing left. Done twice, it changes nothing
// the second time.
func (s *Service) Keep(ctx context.Context, tenantID uuid.UUID, product string, in KeepPayload) (Kept, error) {
	i, err := s.keyed(ctx, tenantID, product, &in.Key)
	if err != nil {
		return Kept{}, err
	}
	var kept Kept
	if i != nil {
		kept.Number = i.Number
	}
	open := i != nil && !i.Closed
	if len(in.Objects) == 0 {
		if !open {
			kept.Did = DidNothing
			return kept, nil
		}
		kept.Did = DidClose
		if kept.Why, err = s.close(ctx, i, in); kept.Why != "" {
			kept.Did = DidNotClose
		}
		return kept, err
	}
	held := in.Objects
	if len(held) > maxObjects {
		held, kept.LeftOut = held[:maxObjects], len(held)-maxObjects
	}
	objects := make([]Object, 0, len(held))
	for _, o := range held {
		objects = append(objects, Object{ID: o.ID, Note: cut(o.Off, maxNote)})
	}
	if !open {
		kept.Did = DidOpen
		kept.Number, err = s.openKeyed(ctx, tenantID, product, in, held, objects)
		return kept, err
	}
	want, err := withObjects(nil, objects, nil)
	if err != nil {
		return Kept{}, err
	}
	change := ObjectsPayload{By: in.By}
	for _, o := range want {
		if !has(i.Objects, o) {
			change.Add = append(change.Add, o)
		}
	}
	for _, o := range i.Objects {
		if !holds(want, o.ID) {
			change.Remove = append(change.Remove, o.ID)
		}
	}
	if len(change.Add)+len(change.Remove) == 0 {
		kept.Did = DidLeave
		return kept, nil
	}
	kept.Did = DidChange
	_, err = s.ChangeObjects(ctx, tenantID, i.Number, change)
	return kept, err
}

func has(objects []Object, o Object) bool {
	for _, h := range objects {
		if h.ID == o.ID {
			return h.Note == o.Note
		}
	}
	return false
}

func (s *Service) openKeyed(ctx context.Context, tenantID uuid.UUID, product string, in KeepPayload, held []KeptObject, objects []Object) (string, error) {
	open := OpenPayload{Title: in.Title, Description: in.Description, Objects: objects, Key: in.Key, By: in.By}
	if s.d.Outside != nil {
		// An outside system is not sent the objects: what is off on them
		// goes in the description, as it is now.
		open.Description = withList(in.Description, held)
	}
	var err error
	if open.Team, err = s.teamNamed(ctx, tenantID, in.Team); err != nil {
		return "", err
	}
	if open.Assignee, err = s.personOf(ctx, tenantID, product, in.Assignee); err != nil {
		return "", err
	}
	i, err := s.Open(ctx, tenantID, product, open)
	if err != nil {
		return "", err
	}
	return i.Number, nil
}

// close moves the incident to a closed stage, and answers why it cannot be
// when it cannot.
func (s *Service) close(ctx context.Context, i *Incident, in KeepPayload) (why string, err error) {
	ways, err := s.waysOf(ctx, i)
	if err != nil {
		return "", err
	}
	for _, w := range ways {
		if !w.Closes || in.Close.To != "" && !sameStage(w.To, in.Close.To) {
			continue
		}
		told, why := answered(w, in.Close.Answers, "Nothing is wrong under "+in.Key+" any more.")
		if why != "" {
			return why, nil
		}
		_, err := s.Move(ctx, i.TenantID, i.Number, MovePayload{Way: w.ID, Told: told, By: in.By})
		return "", err
	}
	return strings.TrimSpace(i.Stage + " leads to no closed stage " + in.Close.To), nil
}

// MoveKeyed moves the incident of a key to a stage, told what the way there
// asks; moved is false when it was there already.
func (s *Service) MoveKeyed(ctx context.Context, tenantID uuid.UUID, product string, in MoveKeyedPayload) (i *Incident, moved bool, err error) {
	if i, err = s.mustKeyed(ctx, tenantID, product, &in.Key); err != nil || sameStage(i.Stage, in.To) {
		return i, false, err
	}
	ways, err := s.waysOf(ctx, i)
	if err != nil {
		return nil, false, err
	}
	for _, w := range ways {
		if !sameStage(w.To, in.To) {
			continue
		}
		told, why := answered(w, in.Answers, "")
		if why != "" {
			return nil, false, fault(ErrNoWay, "%s: %s", i.Number, why)
		}
		i, err = s.Move(ctx, tenantID, i.Number, MovePayload{Way: w.ID, Told: told, By: in.By})
		return i, true, err
	}
	return nil, false, fault(ErrNoWay, "%s is %s, which leads to no %s", i.Number, i.Stage, in.To)
}

// PatchKeyed says the incident of a key anew, or puts it to another team or
// person.
func (s *Service) PatchKeyed(ctx context.Context, tenantID uuid.UUID, product string, in PatchKeyedPayload) (*Incident, error) {
	i, err := s.mustKeyed(ctx, tenantID, product, &in.Key)
	if err != nil {
		return nil, err
	}
	if in.Team.Value, err = s.teamNamed(ctx, tenantID, in.Team.Value); err != nil {
		return nil, err
	}
	if in.Assignee.Value, err = s.personOf(ctx, tenantID, product, in.Assignee.Value); err != nil {
		return nil, err
	}
	return s.Patch(ctx, tenantID, i.Number, PatchPayload{Description: in.Description, Team: in.Team, Assignee: in.Assignee, By: in.By})
}

// keyed is the newest incident of the key, closed or not; nil when there
// is none.
func (s *Service) keyed(ctx context.Context, tenantID uuid.UUID, product string, key *string) (*Incident, error) {
	if err := cleanKey(key); err != nil {
		return nil, err
	}
	if *key == "" {
		return nil, fault(ErrInvalid, "a key is 1 to %d characters", maxKey)
	}
	var found []*Incident
	err := s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) (err error) {
		found, _, err = s.d.Repo.List(ctx, db, tenantID, s.system, Filter{Product: product, Key: *key, Limit: 1})
		return err
	})
	if err != nil || len(found) == 0 {
		return nil, err
	}
	return found[0], nil
}

func (s *Service) mustKeyed(ctx context.Context, tenantID uuid.UUID, product string, key *string) (*Incident, error) {
	i, err := s.keyed(ctx, tenantID, product, key)
	if err == nil && i == nil {
		err = noIncident("under the key " + *key)
	}
	return i, err
}

// teamNamed is the id of the one team of this name; "" for "".
func (s *Service) teamNamed(ctx context.Context, tenantID uuid.UUID, name string) (string, error) {
	if name = strings.TrimSpace(name); name == "" {
		return "", nil
	}
	if !s.Keeper().TakesTeams {
		return "", fault(ErrNotTaken, "%s puts an incident to a person, not to a team", s.system)
	}
	found, err := s.FindTeams(ctx, tenantID, name, teamsLookedAt)
	if err != nil {
		return "", err
	}
	id := ""
	for _, t := range found {
		if !strings.EqualFold(t.Name, name) {
			continue
		}
		if id != "" {
			return "", fault(ErrNotTaken, "there is more than one team %s", name)
		}
		id = t.ID
	}
	if id == "" {
		return "", fault(ErrNotTaken, "there is no team %s", name)
	}
	return id, nil
}

// personOf is the id of the one person of this email; "" for "".
func (s *Service) personOf(ctx context.Context, tenantID uuid.UUID, product, email string) (string, error) {
	if email = strings.TrimSpace(email); email == "" {
		return "", nil
	}
	if s.d.Outside != nil {
		p, err := s.d.Outside.PersonByEmail(ctx, email)
		if err != nil {
			return "", err
		}
		if p == nil {
			return "", fault(ErrNotTaken, "%s has no one person of the email %s to put it to", s.system, email)
		}
		return p.ID, nil
	}
	users, _, err := s.d.People.List(ctx, tenantID, directory_users.Filter{Query: email, ClientID: product, NotSuspended: true})
	if err != nil {
		return "", err
	}
	for _, u := range users {
		if strings.EqualFold(u.Email, email) {
			return u.ID.String(), nil
		}
	}
	return "", fault(ErrNotTaken, "nobody with a role in %s has the email %s", product, email)
}

// sameStage compares a stage with a name for it, its case aside:
// ServiceNow's «On Hold — Awaiting Vendor» is On Hold.
func sameStage(stage, name string) bool {
	stage, name = strings.ToLower(stage), strings.ToLower(strings.TrimSpace(name))
	return stage == name || strings.HasPrefix(stage, name+" — ")
}

// answered is what a way is told out of the answers given: a choice by its
// value or the label it is shown by, a text as it is — or note, for a text
// not given. why says what it asks for and was not given.
func answered(w itsm.Way, answers map[string]string, note string) (told map[string]string, why string) {
	told = map[string]string{}
	for _, a := range w.Asks {
		given := strings.TrimSpace(answers[a.Key])
		if a.Choices == nil && given == "" {
			given = note
		}
		if given == "" {
			if !a.Required {
				continue
			}
			why = w.To + " asks for " + a.Label + " (" + a.Key + ")"
			if a.Choices != nil {
				why += ": one of " + labels(a.Choices)
			}
			return nil, why
		}
		if a.Choices != nil {
			value := ""
			for _, c := range a.Choices {
				if c.Value == given || strings.EqualFold(c.Label, given) {
					value = c.Value
					break
				}
			}
			if value == "" {
				return nil, a.Label + " (" + a.Key + ") is one of " + labels(a.Choices) + ", not " + given
			}
			given = value
		}
		told[a.Key] = given
	}
	return told, ""
}

func labels(choices []itsm.Choice) string {
	names := make([]string, 0, len(choices))
	for _, c := range choices {
		names = append(names, c.Label)
	}
	return strings.Join(names, ", ")
}

// withList is the description with what is off on each object under it, a
// line each, as long as it may grow.
func withList(description string, objects []KeptObject) string {
	var lines []string
	for _, o := range objects {
		if o.Off == "" {
			continue
		}
		name := o.Name
		if name == "" {
			name = o.ID
		}
		lines = append(lines, "- "+name+": "+o.Off)
	}
	if len(lines) == 0 {
		return description
	}
	text := description + "\n\nWhat is off:"
	for n, line := range lines {
		if utf8.RuneCountInString(text)+utf8.RuneCountInString(line) > listedMax {
			return text + "\n…and " + strconv.Itoa(len(lines)-n) + " more."
		}
		text += "\n" + line
	}
	return strings.TrimSpace(text)
}

func cut(text string, max int) string {
	if r := []rune(text); len(r) > max {
		return string(r[:max])
	}
	return text
}
