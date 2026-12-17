// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package incidents

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"github.com/aurelion-solutions/backplane/internal/inventory/directory_users"
	"github.com/aurelion-solutions/backplane/internal/inventory/teams"
	"github.com/aurelion-solutions/backplane/internal/platform/itsm"
)

var (
	ctx    = context.Background()
	tenant = uuid.New()
	start  = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
)

// memRepo keeps everything in memory, the incidents in the order they were
// opened.
type memRepo struct {
	graphs []*Graph
	rows   []*Incident
	moves  []Move
	edits  []Edit
	synced time.Time
	names  map[string]string
}

func (m *memRepo) Graph(_ context.Context, _ bun.IDB, _ uuid.UUID, version int) (*Graph, error) {
	if version == 0 {
		version = len(m.graphs)
	}
	if version < 1 || version > len(m.graphs) {
		return nil, fault(ErrNotFound, "no such version")
	}
	return m.graphs[version-1], nil
}

func (m *memRepo) SaveGraph(_ context.Context, _ bun.IDB, g *Graph) error {
	m.graphs = append(m.graphs, g)
	g.Version = len(m.graphs)
	return nil
}

func (m *memRepo) NextNumber(context.Context, bun.IDB) (string, error) {
	return fmt.Sprintf("INC-%d", len(m.rows)+1), nil
}

func (m *memRepo) told(i *Incident) *Incident {
	cp := *i
	cp.Objects = slices.Clone(i.Objects)
	if i.System == own {
		cp.TeamName, cp.AssigneeName = m.names[i.TeamID], m.names[i.AssigneeID]
	}
	return &cp
}

func (m *memRepo) find(is func(*Incident) bool) (*Incident, error) {
	if n := slices.IndexFunc(m.rows, is); n >= 0 {
		return m.told(m.rows[n]), nil
	}
	return nil, noIncident("it")
}

func (m *memRepo) Get(_ context.Context, _ bun.IDB, _ uuid.UUID, system, number string) (*Incident, error) {
	return m.find(func(i *Incident) bool { return i.System == system && i.Number == number })
}

func (m *memRepo) Lock(_ context.Context, _ bun.IDB, id uuid.UUID) (*Incident, error) {
	return m.find(func(i *Incident) bool { return i.ID == id })
}

func (m *memRepo) List(_ context.Context, _ bun.IDB, _ uuid.UUID, system string, f Filter) ([]*Incident, int, error) {
	var page []*Incident
	total, past := 0, f.After == ""
	for _, i := range slices.Backward(m.rows) {
		if i.System != system || f.Product != "" && i.Product != f.Product || f.Key != "" && i.Key != f.Key ||
			f.Under != "" && !strings.HasPrefix(i.Key, f.Under+":") {
			continue
		}
		total++
		if past && (f.Limit == 0 || len(page) < f.Limit) {
			page = append(page, m.told(i))
		}
		past = past || i.Number == f.After
	}
	return page, total, nil
}

func (m *memRepo) Tally(context.Context, bun.IDB, uuid.UUID, string, string) (Tally, error) {
	return Tally{}, nil
}

func (m *memRepo) Insert(_ context.Context, _ bun.IDB, i *Incident) error {
	m.rows = append(m.rows, m.told(i))
	return nil
}

func (m *memRepo) Update(_ context.Context, _ bun.IDB, i *Incident) error {
	for n, r := range m.rows {
		if r.ID == i.ID {
			objects := r.Objects
			m.rows[n] = m.told(i)
			m.rows[n].Objects = objects
		}
	}
	return nil
}

func (m *memRepo) SetObjects(_ context.Context, _ bun.IDB, i *Incident) error {
	for _, r := range m.rows {
		if r.ID == i.ID {
			r.Objects = slices.Clone(i.Objects)
		}
	}
	return nil
}

func (m *memRepo) AddMove(_ context.Context, _ bun.IDB, v Move) error {
	m.moves = append(m.moves, v)
	return nil
}

func (m *memRepo) AddEdits(_ context.Context, _ bun.IDB, e []Edit) error {
	m.edits = append(m.edits, e...)
	return nil
}

func (m *memRepo) History(_ context.Context, _ bun.IDB, id uuid.UUID) (History, error) {
	h := History{Moves: []Move{}, Edits: []Edit{}}
	for _, v := range m.moves {
		if v.IncidentID == id {
			h.Moves = append(h.Moves, v)
		}
	}
	for _, e := range m.edits {
		if e.IncidentID == id {
			h.Edits = append(h.Edits, e)
		}
	}
	return h, nil
}

func (m *memRepo) SyncedAt(context.Context, bun.IDB, uuid.UUID, string) (time.Time, error) {
	return m.synced, nil
}

func (m *memRepo) SetSyncedAt(_ context.Context, _ bun.IDB, _ uuid.UUID, _ string, at time.Time) error {
	m.synced = at
	return nil
}

// folk are the platform's people and teams.
type folk struct {
	users []*directory_users.DirectoryUser
	teams []*teams.Team
}

func (f folk) Get(_ context.Context, _, id uuid.UUID) (*directory_users.DirectoryUser, error) {
	for _, u := range f.users {
		if u.ID == id {
			return u, nil
		}
	}
	return nil, directory_users.ErrNotFound
}

func (f folk) List(_ context.Context, _ uuid.UUID, q directory_users.Filter) ([]*directory_users.DirectoryUser, int, error) {
	var found []*directory_users.DirectoryUser
	for _, u := range f.users {
		if strings.Contains(u.Email, q.Query) && u.Roles[q.ClientID] != "" &&
			(!q.NotSuspended || u.Status != directory_users.StatusSuspended) {
			found = append(found, u)
		}
	}
	return found, len(found), nil
}

type crews struct{ folk }

func (c crews) List(context.Context, uuid.UUID) ([]*teams.Team, error) { return c.teams, nil }

// desk is an outside system that keeps its incidents in memory. From New
// one goes to Done, asking for a code.
type desk struct {
	itsm.System
	has   map[string]*itsm.Incident
	since time.Time
}

func (d *desk) Name() string    { return "Desk" }
func (d *desk) HasGroups() bool { return false }

func (d *desk) Open(_ context.Context, in itsm.Draft) (*itsm.Incident, error) {
	n := len(d.has) + 1
	i := &itsm.Incident{
		Ref: fmt.Sprintf("r%d", n), Number: fmt.Sprintf("D-%d", n), Title: in.Title, Description: in.Description,
		Stage: "New", CreatedAt: start, UpdatedAt: start,
	}
	d.has[i.Ref] = i
	return d.Get(ctx, i.Ref)
}

func (d *desk) Get(_ context.Context, ref string) (*itsm.Incident, error) {
	i, ok := d.has[ref]
	if !ok {
		return nil, nil
	}
	cp := *i
	return &cp, nil
}

func (d *desk) Changed(_ context.Context, refs []string, since time.Time) ([]*itsm.Incident, error) {
	d.since = since
	var found []*itsm.Incident
	for _, r := range refs {
		if i, ok := d.has[r]; ok && !i.UpdatedAt.Before(since) {
			cp := *i
			found = append(found, &cp)
		}
	}
	return found, nil
}

func (d *desk) Ways(_ context.Context, i *itsm.Incident) ([]itsm.Way, error) {
	if i.Closed {
		return nil, nil
	}
	return []itsm.Way{{ID: "7", To: "Done", Closes: true, Asks: []itsm.Ask{
		{Key: "code", Label: "Resolution code", Required: true, Choices: []itsm.Choice{{Value: "1", Label: "Fixed"}}},
	}}}, nil
}

func (d *desk) Move(_ context.Context, i *itsm.Incident, w itsm.Way, _ map[string]string) (*itsm.Incident, error) {
	d.has[i.Ref].Stage, d.has[i.Ref].Closed = w.To, w.Closes
	return d.Get(ctx, i.Ref)
}

func (d *desk) Describe(_ context.Context, i *itsm.Incident, text string) (*itsm.Incident, error) {
	d.has[i.Ref].Description = text
	return d.Get(ctx, i.Ref)
}

type world struct {
	*Service
	repo  *memRepo
	anna  *directory_users.DirectoryUser
	gone  *directory_users.DirectoryUser
	guest *directory_users.DirectoryUser
	team  *teams.Team
}

func newWorld(t *testing.T, outside itsm.System) world {
	t.Helper()
	person := func(name, status string, roles map[string]string) *directory_users.DirectoryUser {
		return &directory_users.DirectoryUser{
			ID: uuid.New(), DisplayName: name, Email: strings.ToLower(name) + "@acme.com", Status: status, Roles: roles,
		}
	}
	w := world{
		anna:  person("Anna", directory_users.StatusActive, map[string]string{"atlas": "viewer"}),
		gone:  person("Gone", directory_users.StatusSuspended, map[string]string{"atlas": "viewer"}),
		guest: person("Guest", directory_users.StatusActive, map[string]string{"mint": "viewer"}),
		team:  &teams.Team{ID: uuid.New(), Name: "Billing"},
	}
	f := folk{users: []*directory_users.DirectoryUser{w.anna, w.gone, w.guest}, teams: []*teams.Team{w.team}}
	w.repo = &memRepo{names: map[string]string{w.team.ID.String(): "Billing", w.anna.ID.String(): "Anna"}}
	w.Service = NewService(Deps{
		Repo: w.repo,
		InTx: func(ctx context.Context, fn func(context.Context, bun.IDB) error) error {
			return fn(ctx, nil)
		},
		People: f, Teams: crews{f}, Outside: outside,
		Now: func() time.Time { return start },
	})
	if outside == nil {
		if _, err := w.SaveGraph(ctx, tenant, GraphPayload{Start: "Open", Stages: []Stage{
			{Name: "Open", Next: []string{"In progress"}},
			{Name: "In progress", Next: []string{"Resolved"}},
			{Name: "Resolved", Next: []string{"In progress"}, Closed: true},
		}}); err != nil {
			t.Fatal(err)
		}
	}
	return w
}

func (w world) open(t *testing.T, in OpenPayload) *Incident {
	t.Helper()
	if in.Title == "" {
		in.Title = "Disk is full"
	}
	i, err := w.Open(ctx, tenant, "atlas", in)
	if err != nil {
		t.Fatal(err)
	}
	return i
}
