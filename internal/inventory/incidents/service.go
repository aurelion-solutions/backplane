// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package incidents

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"github.com/aurelion-solutions/backplane/internal/core/correlation"
	"github.com/aurelion-solutions/backplane/internal/core/events"
	"github.com/aurelion-solutions/backplane/internal/inventory/directory_users"
	"github.com/aurelion-solutions/backplane/internal/inventory/shared"
	"github.com/aurelion-solutions/backplane/internal/inventory/teams"
	"github.com/aurelion-solutions/backplane/internal/platform/itsm"
)

// EventSink mirrors core/events.Sink.
type EventSink interface {
	Emit(ctx context.Context, env events.Envelope) error
}

// People are those the backplane's own incidents are put to:
// *directory_users.Service.
type People interface {
	Get(ctx context.Context, tenantID, id uuid.UUID) (*directory_users.DirectoryUser, error)
	List(ctx context.Context, tenantID uuid.UUID, f directory_users.Filter) ([]*directory_users.DirectoryUser, int, error)
}

// Teams are those the backplane's own incidents are put to:
// *teams.Service.
type Teams interface {
	List(ctx context.Context, tenantID uuid.UUID) ([]*teams.Team, error)
}

// InTx runs fn in one database transaction.
type InTx func(ctx context.Context, fn func(ctx context.Context, db bun.IDB) error) error

// Deps bundles what the Service needs.
type Deps struct {
	Repo   Repository
	InTx   InTx
	People People
	Teams  Teams
	// Outside is the system that keeps the incidents; nil when the
	// backplane keeps them itself.
	Outside itsm.System
	Sink    EventSink
	Now     func() time.Time
	Log     *slog.Logger
}

// Service is the only writer of incidents.
type Service struct {
	d Deps
	// system is what the incidents kept now are filed under.
	system string
}

// NewService wires the Service.
func NewService(d Deps) *Service {
	if d.Now == nil {
		d.Now = func() time.Time { return time.Now().UTC() }
	}
	if d.Log == nil {
		d.Log = slog.Default()
	}
	s := &Service{d: d, system: own}
	if d.Outside != nil {
		s.system = d.Outside.Name()
	}
	return s
}

// Keeper tells who keeps the incidents.
func (s *Service) Keeper() Keeper {
	if s.d.Outside == nil {
		return Keeper{TakesTeams: true}
	}
	return Keeper{System: s.system, TakesTeams: s.d.Outside.HasGroups()}
}

// Graph returns a version of the stage graph, the latest for 0. An outside
// system keeps its stages itself: ErrNotFound.
func (s *Service) Graph(ctx context.Context, tenantID uuid.UUID, version int) (g *Graph, err error) {
	if s.d.Outside != nil {
		return nil, fault(ErrNotFound, "%s keeps its own stages", s.system)
	}
	err = s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error {
		g, err = s.d.Repo.Graph(ctx, db, tenantID, version)
		return err
	})
	return g, err
}

// SaveGraph keeps a new version, for the incidents opened from now on.
func (s *Service) SaveGraph(ctx context.Context, tenantID uuid.UUID, in GraphPayload) (*Graph, error) {
	if s.d.Outside != nil {
		return nil, fault(ErrInvalid, "%s keeps its own stages", s.system)
	}
	g := &Graph{TenantID: tenantID, Start: in.Start, Stages: in.Stages, SavedBy: in.By, SavedAt: s.d.Now()}
	if err := g.check(); err != nil {
		return nil, err
	}
	return g, s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error { return s.d.Repo.SaveGraph(ctx, db, g) })
}

// Get returns one incident.
func (s *Service) Get(ctx context.Context, tenantID uuid.UUID, number string) (i *Incident, err error) {
	err = s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error {
		i, err = s.d.Repo.Get(ctx, db, tenantID, s.system, number)
		return err
	})
	return i, err
}

// List returns a page of incidents, the newest first, and how many there
// are in all.
func (s *Service) List(ctx context.Context, tenantID uuid.UUID, f Filter) (rows []*Incident, total int, err error) {
	err = s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error {
		rows, total, err = s.d.Repo.List(ctx, db, tenantID, s.system, f)
		return err
	})
	return rows, total, err
}

// Tally counts a product's open incidents; everyone's for "".
func (s *Service) Tally(ctx context.Context, tenantID uuid.UUID, product string) (t Tally, err error) {
	err = s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error {
		t, err = s.d.Repo.Tally(ctx, db, tenantID, s.system, product)
		return err
	})
	return t, err
}

// History returns an incident's moves and edits.
func (s *Service) History(ctx context.Context, tenantID uuid.UUID, number string) (h History, err error) {
	err = s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error {
		i, err := s.d.Repo.Get(ctx, db, tenantID, s.system, number)
		if err != nil {
			return err
		}
		h, err = s.d.Repo.History(ctx, db, i.ID)
		return err
	})
	return h, err
}

// FindPeople finds whom an incident of the product may be put to by a part
// of the name, of one team's when it is named: those with a role in the
// product who may sign in, or the outside system's own.
func (s *Service) FindPeople(ctx context.Context, tenantID uuid.UUID, product, part, team string, limit int) ([]itsm.Person, error) {
	if s.d.Outside != nil {
		return s.d.Outside.People(ctx, part, limit, team)
	}
	f := directory_users.Filter{Query: part, ClientID: product, NotSuspended: true, Limit: limit}
	if team != "" {
		id, err := uuid.Parse(team)
		if err != nil {
			return nil, nil
		}
		f.TeamID = id
	}
	users, _, err := s.d.People.List(ctx, tenantID, f)
	people := make([]itsm.Person, 0, len(users))
	for _, u := range users {
		people = append(people, itsm.Person{ID: u.ID.String(), Name: shown(u)})
	}
	return people, err
}

// FindTeams finds the teams an incident may be put to by a part of the
// name; none where it takes no team.
func (s *Service) FindTeams(ctx context.Context, tenantID uuid.UUID, part string, limit int) ([]itsm.Group, error) {
	if s.d.Outside != nil {
		if !s.d.Outside.HasGroups() {
			return nil, nil
		}
		return s.d.Outside.Groups(ctx, part, limit)
	}
	all, err := s.d.Teams.List(ctx, tenantID)
	found := []itsm.Group{}
	for _, t := range all {
		if len(found) < limit && strings.Contains(strings.ToLower(t.Name), strings.ToLower(part)) {
			found = append(found, itsm.Group{ID: t.ID.String(), Name: t.Name})
		}
	}
	return found, err
}

func shown(u *directory_users.DirectoryUser) string {
	for _, name := range []string{u.DisplayName, u.Email} {
		if name != "" {
			return name
		}
	}
	return u.Username
}

// mayTake refuses a person or a team the incident cannot be put to; both
// are empty for none. An outside system judges its own.
func (s *Service) mayTake(ctx context.Context, tenantID uuid.UUID, product, team, person string) error {
	if s.d.Outside != nil {
		if team != "" && !s.d.Outside.HasGroups() {
			return fault(ErrNotTaken, "%s puts an incident to a person, not to a team", s.system)
		}
		return nil
	}
	if team != "" {
		all, err := s.d.Teams.List(ctx, tenantID)
		if err != nil {
			return err
		}
		there := false
		for _, t := range all {
			there = there || t.ID.String() == team
		}
		if !there {
			return fault(ErrNotTaken, "there is no such team")
		}
	}
	if person == "" {
		return nil
	}
	id, err := uuid.Parse(person)
	if err != nil {
		return fault(ErrNotTaken, "there is no such person")
	}
	u, err := s.d.People.Get(ctx, tenantID, id)
	switch {
	case errors.Is(err, directory_users.ErrNotFound):
		return fault(ErrNotTaken, "there is no such person")
	case err != nil:
		return err
	case u.Status == directory_users.StatusSuspended:
		return fault(ErrNotTaken, "%s is suspended", shown(u))
	case u.Roles[product] == "":
		return fault(ErrNotTaken, "%s has no role in %s", shown(u), product)
	}
	return nil
}

// Open opens an incident in the start stage of the latest graph, or in the
// outside system. Its opening is its first move.
func (s *Service) Open(ctx context.Context, tenantID uuid.UUID, product string, in OpenPayload) (*Incident, error) {
	if err := errors.Join(cleanTitle(&in.Title), cleanDescription(&in.Description), cleanKey(&in.Key)); err != nil {
		return nil, err
	}
	objects, err := withObjects(nil, in.Objects, nil)
	if err != nil {
		return nil, err
	}
	if err := s.mayTake(ctx, tenantID, product, in.Team, in.Assignee); err != nil {
		return nil, err
	}
	now := s.d.Now()
	i := &Incident{
		ID: uuid.New(), TenantID: tenantID, System: s.system, Product: product, Key: in.Key,
		Title: in.Title, Description: in.Description, TeamID: in.Team, AssigneeID: in.Assignee,
		Objects: objects, CreatedAt: now, UpdatedAt: now,
	}
	if s.d.Outside != nil {
		// Once it is opened there, its copy is kept whether or not whoever
		// asked still waits.
		ctx = context.WithoutCancel(ctx)
		made, err := s.d.Outside.Open(ctx, itsm.Draft{Title: in.Title, Description: in.Description, Group: in.Team, Assignee: in.Assignee})
		if err != nil {
			return nil, err
		}
		i.take(made)
	}
	err = s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error {
		if s.d.Outside == nil {
			g, err := s.d.Repo.Graph(ctx, db, tenantID, 0)
			if err != nil {
				return err
			}
			i.Stage, i.Graph = g.Start, g.Version
			if i.Number, err = s.d.Repo.NextNumber(ctx, db); err != nil {
				return err
			}
		}
		if err := s.d.Repo.Insert(ctx, db, i); err != nil {
			return err
		}
		if err := s.d.Repo.AddMove(ctx, db, Move{IncidentID: i.ID, At: now, By: in.By, To: i.Stage}); err != nil {
			return err
		}
		i, err = s.d.Repo.Get(ctx, db, tenantID, s.system, i.Number)
		return err
	})
	if err != nil {
		return nil, err
	}
	s.emit(ctx, shared.EventIncidentOpened, i)
	return i, nil
}

// Ways are the ways the incident may move from the stage it is in.
func (s *Service) Ways(ctx context.Context, tenantID uuid.UUID, number string) ([]itsm.Way, error) {
	i, err := s.Get(ctx, tenantID, number)
	if err != nil {
		return nil, err
	}
	return s.waysOf(ctx, i)
}

func (s *Service) waysOf(ctx context.Context, i *Incident) ([]itsm.Way, error) {
	if s.d.Outside != nil {
		return s.d.Outside.Ways(ctx, &itsm.Incident{Ref: i.Ref, Number: i.Number, Stage: i.Stage, Closed: i.Closed})
	}
	g, err := s.Graph(ctx, i.TenantID, i.Graph)
	if err != nil {
		return nil, err
	}
	ways := []itsm.Way{}
	for _, to := range g.stage(i.Stage).Next {
		// A way of the backplane's own is the stage it leads to, and asks
		// nothing.
		ways = append(ways, itsm.Way{ID: to, To: to, Closes: g.stage(to).Closed, Asks: []itsm.Ask{}})
	}
	return ways, nil
}

// Move takes the incident one of its ways, told what the way asks.
func (s *Service) Move(ctx context.Context, tenantID uuid.UUID, number string, in MovePayload) (*Incident, error) {
	if s.d.Outside != nil {
		return s.there(ctx, tenantID, number, in.By, func(ctx context.Context, fresh *itsm.Incident) (*itsm.Incident, error) {
			ways, err := s.d.Outside.Ways(ctx, fresh)
			if err != nil {
				return nil, err
			}
			for _, w := range ways {
				if w.ID != in.Way {
					continue
				}
				for _, a := range w.Asks {
					if a.Required && strings.TrimSpace(in.Told[a.Key]) == "" {
						return nil, fault(ErrNoWay, "%s asks for %s", w.To, a.Label)
					}
				}
				return s.d.Outside.Move(ctx, fresh, w, in.Told)
			}
			return nil, fault(ErrNoWay, "it is %s in %s now, and that way is not one it goes from there", fresh.Stage, s.system)
		})
	}
	return s.here(ctx, tenantID, number, in.By, func(ctx context.Context, db bun.IDB, i *Incident) error {
		g, err := s.d.Repo.Graph(ctx, db, tenantID, i.Graph)
		if err != nil {
			return err
		}
		for _, to := range g.stage(i.Stage).Next {
			if to == in.Way {
				i.Stage, i.Closed = to, g.stage(to).Closed
				return nil
			}
		}
		return fault(ErrNoWay, "%s does not lead to %s", i.Stage, in.Way)
	})
}

// Patch titles an incident anew, says anew what is wrong, and puts it to a
// team and a person. An outside system is asked for one after another, in
// that order: what it took before it refused stays.
func (s *Service) Patch(ctx context.Context, tenantID uuid.UUID, number string, in PatchPayload) (*Incident, error) {
	if in.Title != nil {
		if err := cleanTitle(in.Title); err != nil {
			return nil, err
		}
	}
	if in.Description != nil {
		if err := cleanDescription(in.Description); err != nil {
			return nil, err
		}
	}
	i, err := s.Get(ctx, tenantID, number)
	if err != nil {
		return nil, err
	}
	if err := s.mayTake(ctx, tenantID, i.Product, in.Team.Value, in.Assignee.Value); err != nil {
		return nil, err
	}
	if s.d.Outside == nil {
		return s.here(ctx, tenantID, number, in.By, func(_ context.Context, _ bun.IDB, i *Incident) error {
			if in.Title != nil {
				i.Title = *in.Title
			}
			if in.Description != nil {
				i.Description = *in.Description
			}
			if in.Team.Set {
				i.TeamID = in.Team.Value
			}
			if in.Assignee.Set {
				i.AssigneeID = in.Assignee.Value
			}
			return nil
		})
	}
	if in.Team.Set && !s.d.Outside.HasGroups() {
		return nil, fault(ErrNotTaken, "%s puts an incident to a person, not to a team", s.system)
	}
	was := i.Description
	if in.DescriptionWas != nil {
		was = *in.DescriptionWas
	}
	type step = func(context.Context, *itsm.Incident) (*itsm.Incident, error)
	var steps []step
	if in.Title != nil {
		steps = append(steps, func(ctx context.Context, o *itsm.Incident) (*itsm.Incident, error) {
			return s.d.Outside.Retitle(ctx, o, *in.Title)
		})
	}
	if in.Description != nil {
		steps = append(steps, func(ctx context.Context, o *itsm.Incident) (*itsm.Incident, error) {
			if plain(o.Description) != plain(was) {
				return nil, fault(ErrChangedThere, "the description was changed in %s meanwhile: look at it again", s.system)
			}
			return s.d.Outside.Describe(ctx, o, *in.Description)
		})
	}
	if in.Team.Set {
		steps = append(steps, func(ctx context.Context, o *itsm.Incident) (*itsm.Incident, error) {
			return s.d.Outside.PutToGroup(ctx, o, in.Team.Value)
		})
	}
	if in.Assignee.Set {
		steps = append(steps, func(ctx context.Context, o *itsm.Incident) (*itsm.Incident, error) {
			return s.d.Outside.Assign(ctx, o, in.Assignee.Value)
		})
	}
	for _, step := range steps {
		if i, err = s.there(ctx, tenantID, number, in.By, step); err != nil {
			return nil, err
		}
	}
	return i, nil
}

// plain is a text as two systems that each end lines and trim their own way
// both say it.
func plain(text string) string {
	return strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n"))
}

// ChangeObjects adds objects to those an incident touches and takes others
// off: the backplane's alone, whoever keeps the incident.
func (s *Service) ChangeObjects(ctx context.Context, tenantID uuid.UUID, number string, in ObjectsPayload) (*Incident, error) {
	return s.here(ctx, tenantID, number, in.By, func(ctx context.Context, db bun.IDB, i *Incident) (err error) {
		if i.Objects, err = withObjects(i.Objects, in.Add, in.Remove); err != nil {
			return err
		}
		return s.d.Repo.SetObjects(ctx, db, i)
	})
}

// here changes an incident where it is kept here, and keeps what became
// otherwise.
func (s *Service) here(ctx context.Context, tenantID uuid.UUID, number, by string, change func(context.Context, bun.IDB, *Incident) error) (*Incident, error) {
	var was Incident
	var now *Incident
	err := s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error {
		i, err := s.d.Repo.Get(ctx, db, tenantID, s.system, number)
		if err != nil {
			return err
		}
		if i, err = s.d.Repo.Lock(ctx, db, i.ID); err != nil {
			return err
		}
		was = *i
		if err := change(ctx, db, i); err != nil {
			return err
		}
		if s.d.Outside == nil {
			i.UpdatedAt = s.d.Now()
		}
		now, err = s.store(ctx, db, &was, i, by, s.d.Now())
		return err
	})
	if err != nil {
		return nil, err
	}
	s.told(ctx, &was, now)
	return now, nil
}

// there changes an incident in the outside system, read afresh first, and
// keeps its copy as the system answers.
func (s *Service) there(ctx context.Context, tenantID uuid.UUID, number, by string, change func(context.Context, *itsm.Incident) (*itsm.Incident, error)) (*Incident, error) {
	// Once something is changed there, its copy is kept whether or not
	// whoever asked still waits.
	ctx = context.WithoutCancel(ctx)
	i, err := s.Get(ctx, tenantID, number)
	if err != nil {
		return nil, err
	}
	fresh, err := s.d.Outside.Get(ctx, i.Ref)
	if err != nil {
		return nil, err
	}
	if fresh == nil {
		return nil, fault(ErrNotFound, "%s has %s no more", s.system, number)
	}
	if _, err := s.seen(ctx, i.ID, fresh); err != nil {
		return nil, err
	}
	changed, err := change(ctx, fresh)
	if err != nil {
		return nil, err
	}
	was, now, err := s.keep(ctx, i.ID, changed, by, s.d.Now())
	if err != nil {
		return nil, err
	}
	s.told(ctx, was, now)
	return now, nil
}

// seen brings the copy up to what the outside system has and reports
// whether it was otherwise. A move it finds is kept as made by whoever the
// system says made it.
func (s *Service) seen(ctx context.Context, id uuid.UUID, o *itsm.Incident) (bool, error) {
	was, now, err := s.keep(ctx, id, o, "", o.UpdatedAt)
	if err != nil || was == nil {
		return false, err
	}
	s.told(ctx, was, now)
	return true, nil
}

// keep stores the copy as the outside system has it: changed here by by,
// or there when by is empty. was is nil when nothing was otherwise and by
// is empty.
func (s *Service) keep(ctx context.Context, id uuid.UUID, o *itsm.Incident, by string, at time.Time) (was, now *Incident, err error) {
	err = s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error {
		i, err := s.d.Repo.Lock(ctx, db, id)
		if err != nil {
			return err
		}
		before := *i
		if !i.take(o) && by == "" {
			return nil
		}
		was = &before
		now, err = s.store(ctx, db, was, i, by, at, o.MovedBy)
		return err
	})
	return was, now, err
}

// store writes a changed incident, its move when its stage is another, and
// its edits when by made them here. movers are who moved it when by did
// not.
func (s *Service) store(ctx context.Context, db bun.IDB, was, i *Incident, by string, at time.Time, movers ...string) (*Incident, error) {
	if err := s.d.Repo.Update(ctx, db, i); err != nil {
		return nil, err
	}
	now, err := s.d.Repo.Get(ctx, db, i.TenantID, i.System, i.Number)
	if err != nil {
		return nil, err
	}
	if was.Stage != now.Stage {
		mover := by
		for _, m := range append(movers, s.system) {
			if mover == "" {
				mover = m
			}
		}
		if err := s.d.Repo.AddMove(ctx, db, Move{IncidentID: i.ID, At: at, By: mover, From: &was.Stage, To: now.Stage}); err != nil {
			return nil, err
		}
	}
	if by == "" {
		return now, nil
	}
	return now, s.d.Repo.AddEdits(ctx, db, editsOf(was, now, by, at))
}

// told emits what a change was.
func (s *Service) told(ctx context.Context, was, now *Incident) {
	if was.Stage != now.Stage {
		s.emit(ctx, shared.EventIncidentMoved, now)
	}
	if len(editsOf(was, now, "", time.Time{})) > 0 {
		s.emit(ctx, shared.EventIncidentUpdated, now)
	}
}

// emit tells what was done. The change is committed by now, so a broker
// that does not answer is logged, not returned as a failed change.
func (s *Service) emit(ctx context.Context, eventType string, i *Incident) {
	if s.d.Sink == nil {
		return
	}
	_, cid := correlation.Ensure(ctx)
	env, err := events.NewEnvelope(events.EnvelopeInput{
		EventType:     eventType,
		CorrelationID: cid,
		Payload: map[string]any{
			"number": i.Number, "system": i.System, "product": i.Product, "key": i.Key,
			"title": i.Title, "stage": i.Stage, "closed": i.Closed,
		},
		ActorKind: events.ParticipantComponent,
		ActorID:   shared.EventActorComponentIncidents,
	})
	if err == nil {
		err = s.d.Sink.Emit(ctx, env)
	}
	if err != nil {
		s.d.Log.Error("incidents: event not sent", slog.String("event", eventType), slog.Any("err", err))
	}
}
