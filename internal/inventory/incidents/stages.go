// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package incidents

import (
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// Graph is the stages incidents move through. It is kept in versions, and
// an incident goes by the version it was opened on to its end: a change is
// a new version, for the incidents opened from then on.
type Graph struct {
	bun.BaseModel `bun:"table:incident_graphs,alias:ig"`

	TenantID uuid.UUID `bun:"tenant_id,pk,type:uuid" json:"-"`
	Version  int       `bun:"version,pk"             json:"version"`
	// Start is the stage an incident opens in.
	Start   string    `bun:"start,notnull"             json:"start"`
	Stages  []Stage   `bun:"stages,type:jsonb,notnull" json:"stages"`
	SavedBy string    `bun:"saved_by,notnull"          json:"saved_by"`
	SavedAt time.Time `bun:"saved_at,notnull"          json:"saved_at"`
}

// Stage is a stage and the stages it may move to. An incident in a closed
// one is done with.
type Stage struct {
	Name   string   `json:"name"`
	Next   []string `json:"next"`
	Closed bool     `json:"closed"`
}

const (
	maxStages    = 50
	maxStageName = 40
)

func (g *Graph) stage(name string) Stage {
	i := slices.IndexFunc(g.Stages, func(s Stage) bool { return s.Name == name })
	if i < 0 {
		return Stage{Name: name}
	}
	return g.Stages[i]
}

// check trims the names and returns the first thing wrong with the graph.
func (g *Graph) check() error {
	trimmed := func(name *string) error {
		*name = strings.TrimSpace(*name)
		if *name == "" || utf8.RuneCountInString(*name) > maxStageName || strings.HasPrefix(*name, ":") {
			return fault(ErrInvalid, "a stage's name is 1 to %d characters and does not begin with a colon", maxStageName)
		}
		return nil
	}
	if len(g.Stages) == 0 || len(g.Stages) > maxStages {
		return fault(ErrInvalid, "there are 1 to %d stages", maxStages)
	}
	if err := trimmed(&g.Start); err != nil {
		return err
	}
	seen, names := map[string]bool{}, map[string]bool{}
	for n := range g.Stages {
		s := &g.Stages[n]
		if err := trimmed(&s.Name); err != nil {
			return err
		}
		if seen[strings.ToLower(s.Name)] {
			return fault(ErrInvalid, "%s is listed twice", s.Name)
		}
		seen[strings.ToLower(s.Name)], names[s.Name] = true, true
	}
	if !names[g.Start] {
		return fault(ErrInvalid, "the start, %s, is not among the stages", g.Start)
	}
	if g.stage(g.Start).Closed {
		return fault(ErrInvalid, "the start, %s, is a closed stage: every incident would open done with", g.Start)
	}
	for n := range g.Stages {
		s := &g.Stages[n]
		if s.Next == nil {
			s.Next = []string{}
		}
		for m := range s.Next {
			if err := trimmed(&s.Next[m]); err != nil {
				return err
			}
			switch to := s.Next[m]; {
			case to == s.Name:
				return fault(ErrInvalid, "%s leads to itself", s.Name)
			case !names[to]:
				return fault(ErrInvalid, "%s leads to %s, which is not among the stages", s.Name, to)
			case slices.Contains(s.Next[:m], to):
				return fault(ErrInvalid, "%s names %s twice", s.Name, to)
			}
		}
	}
	return nil
}
