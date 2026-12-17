// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package teams

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
	"github.com/uptrace/bun"
)

// memRepo keeps teams in memory and knows one person.
type memRepo struct {
	teams  map[uuid.UUID]*Team
	person uuid.UUID
}

func (m *memRepo) List(context.Context, bun.IDB, uuid.UUID) ([]*Team, error) { return nil, nil }

func (m *memRepo) Get(_ context.Context, _ bun.IDB, _, id uuid.UUID) (*Team, error) {
	if t, ok := m.teams[id]; ok {
		return t, nil
	}
	return nil, ErrNotFound
}

func (m *memRepo) Save(_ context.Context, _ bun.IDB, t *Team) error {
	for _, other := range m.teams {
		if other.ID != t.ID && strings.EqualFold(other.Name, t.Name) {
			return ErrNameTaken
		}
	}
	m.teams[t.ID] = t
	return nil
}

func (m *memRepo) SetMembers(_ context.Context, _ bun.IDB, t *Team) error {
	if slices.ContainsFunc(t.Members, func(id uuid.UUID) bool { return id != m.person }) {
		return ErrUnknownMember
	}
	return nil
}

func (m *memRepo) Delete(_ context.Context, _ bun.IDB, id uuid.UUID) error {
	delete(m.teams, id)
	return nil
}

func newService() (*Service, *memRepo) {
	repo := &memRepo{teams: map[uuid.UUID]*Team{}, person: uuid.New()}
	return NewService(Deps{Repo: repo, InTx: func(ctx context.Context, fn func(context.Context, bun.IDB) error) error {
		return fn(ctx, nil)
	}}), repo
}

func TestAPersonNamedTwiceIsInTheTeamOnce(t *testing.T) {
	svc, repo := newService()
	team, err := svc.Create(context.Background(), uuid.New(), Payload{Name: " Billing ", Members: []uuid.UUID{repo.person, repo.person}})
	if err != nil {
		t.Fatal(err)
	}
	if team.Name != "Billing" || len(team.Members) != 1 {
		t.Fatalf("got %+v", team)
	}
}

func TestTeamsOverHTTP(t *testing.T) {
	svc, repo := newService()
	tenant := uuid.New()
	billing, err := svc.Create(context.Background(), tenant, Payload{Name: "Billing"})
	if err != nil {
		t.Fatal(err)
	}
	e := echo.New()
	RegisterRoutes(e.Group("/api/v0"), svc, tenant)
	one := "/api/v0/teams/" + billing.ID.String()
	for _, tc := range []struct {
		method, path, body string
		want               int
	}{
		{http.MethodPost, "/api/v0/teams", `{"name":"billing"}`, http.StatusConflict},
		{http.MethodPost, "/api/v0/teams", `{"name":" "}`, http.StatusBadRequest},
		{http.MethodPut, one, `{"name":"Billing","members":["` + repo.person.String() + `"]}`, http.StatusOK},
		{http.MethodPut, one, `{"name":"Billing","members":["` + uuid.NewString() + `"]}`, http.StatusBadRequest},
		{http.MethodPut, "/api/v0/teams/" + uuid.NewString(), `{"name":"x"}`, http.StatusNotFound},
		{http.MethodDelete, one, "", http.StatusNoContent},
		{http.MethodGet, one, "", http.StatusNotFound},
	} {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Errorf("%s %s %s = %d %s, want %d", tc.method, tc.path, tc.body, rec.Code, rec.Body, tc.want)
		}
	}
}
