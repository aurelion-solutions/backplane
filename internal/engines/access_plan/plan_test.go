// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package access_plan

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/aurelion-solutions/backplane/internal/core/cartridges"
	"github.com/aurelion-solutions/backplane/internal/core/descriptor"
	"github.com/aurelion-solutions/backplane/internal/integrations/applications"
	"github.com/aurelion-solutions/backplane/internal/inventory/access_plans"
	"github.com/aurelion-solutions/backplane/internal/inventory/initiatives"
)

var (
	now  = time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	jira = uuid.New()
)

func day(n int) *time.Time { t := now.AddDate(0, 0, n); return &t }

// gives is an initiative for Jira that stands from one day to another.
func gives(kind, state string, from, until *time.Time) *initiatives.Initiative {
	i := &initiatives.Initiative{ApplicationID: jira, Kind: kind, State: state, ValidFrom: now.AddDate(-1, 0, 0), ValidUntil: until}
	if from != nil {
		i.ValidFrom = *from
	}
	return i
}

func said(items []*access_plans.Item) []string {
	out := []string{}
	for _, i := range items {
		s := i.Operation + " " + i.Username
		if i.NotBefore != nil {
			s += fmt.Sprintf(" in %d days", int(i.NotBefore.Sub(now).Hours()/24))
		}
		out = append(out, s)
	}
	return out
}

func TestChanges(t *testing.T) {
	birthright := gives("birthright", "active", nil, nil)
	open, shut := held{username: "anna"}, held{username: "anna", blocked: true}
	for name, c := range map[string]struct {
		rows      []*initiatives.Initiative
		have      []held
		locked    bool
		mayRemove bool
		want      []string
	}{
		"what is missing is made":                     {rows: []*initiatives.Initiative{birthright}, want: []string{"create "}},
		"what is there already stays":                 {rows: []*initiatives.Initiative{birthright}, have: []held{open}, want: []string{}},
		"a blocked account is opened, not made again": {rows: []*initiatives.Initiative{birthright}, have: []held{shut}, want: []string{"unblock anna"}},
		"someone who starts next week waits for it":   {rows: []*initiatives.Initiative{gives("birthright", "active", day(7), nil)}, want: []string{"create  in 7 days"}},
		"a leave blocks and does not delete":          {rows: []*initiatives.Initiative{gives("birthright", "blocked", nil, nil)}, have: []held{open}, want: []string{"block anna"}},
		"a leave makes nothing":                       {rows: []*initiatives.Initiative{gives("birthright", "blocked", nil, nil)}, want: []string{}},
		"nothing gives it any more":                   {have: []held{open}, mayRemove: true, want: []string{"delete anna"}},
		"nothing ever gave it":                        {have: []held{open}, want: []string{}},
		"a grace keeps it and then it goes":           {rows: []*initiatives.Initiative{gives("grace", "active", nil, day(3))}, have: []held{open}, want: []string{"delete anna in 3 days"}},
		"a grace makes no account":                    {rows: []*initiatives.Initiative{gives("grace", "active", nil, day(3))}, want: []string{}},
		"a grace opens no blocked account":            {rows: []*initiatives.Initiative{gives("grace", "active", nil, day(3))}, have: []held{shut}, want: []string{"delete anna in 3 days"}},
		"one who leaves in five days, with a grace of three": {
			rows: []*initiatives.Initiative{gives("birthright", "active", nil, day(5)), gives("grace", "active", day(5), day(8))},
			have: []held{open}, want: []string{"delete anna in 8 days"},
		},
		"one who is blocked on the last day and kept": {
			rows: []*initiatives.Initiative{gives("birthright", "active", nil, day(5)), gives("grace", "blocked", day(5), nil)},
			have: []held{open}, want: []string{"block anna in 5 days"},
		},
		"a locked principal is blocked whatever gives it": {rows: []*initiatives.Initiative{birthright}, have: []held{open}, locked: true, want: []string{"block anna"}},
		"a locked principal is given nothing":             {rows: []*initiatives.Initiative{birthright}, locked: true, want: []string{}},
	} {
		t.Run(name, func(t *testing.T) {
			if got := said(changes(c.rows, jira, c.have, now, c.locked, c.mayRemove)); !slices.Equal(got, c.want) {
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestANameTakenGetsANumberAndStillFits(t *testing.T) {
	used := map[string]bool{"anna.smith": true, "anna.smith2": true, "anna@acme.com": true, "christopher.montgome": true}
	isTaken := func(_ context.Context, name string) (bool, error) { return used[name], nil }
	for _, c := range []struct {
		value string
		limit int
		want  string
	}{
		{"boris.ivanov", 20, "boris.ivanov"},
		{"anna.smith", 0, "anna.smith3"},
		{"anna@acme.com", 0, "anna2@acme.com"},
		{"christopher.montgome", 20, "christopher.montgom2"},
	} {
		got, err := numericSuffix(isTaken).Resolve(t.Context(), descriptor.ResolverInput{Value: c.value, MaxLength: c.limit})
		if err != nil || got != c.want {
			t.Errorf("%s became %q, %v; want %q", c.value, got, err, c.want)
		}
	}
}

// recipe is an app cartridge whose mail address needs a setting.
var recipe = cartridges.AppCartridge{
	Manifest: cartridges.AppManifest{Config: map[string]any{"mail_domain": nil}},
	Descriptor: cartridges.Descriptor{Username: "login", Fields: map[string]cartridges.DescriptorField{
		"login": {Template: "{{ .Principal.Firstname }}", Transforms: []string{"lower"}},
		"mail":  {Template: "{{ .Descriptor.login }}@{{ .Application.mail_domain }}"},
	}},
}

func TestAnAccountIsMadeByTheRecipeAndTheApplicationsSettings(t *testing.T) {
	free := func(context.Context, string) (bool, error) { return false, nil }
	who := map[string]any{"Firstname": "Anna"}
	app := &applications.Application{Config: map[string]any{"mail_domain": "acme.com"}}
	name, fields, err := account(t.Context(), recipe, app, who, free)
	if err != nil || name != "anna" || fields["mail"] != "anna@acme.com" {
		t.Fatalf("made %q, %v, %v", name, fields, err)
	}
	if _, _, err := account(t.Context(), recipe, &applications.Application{}, who, free); err == nil {
		t.Error("made an account without the setting its address needs")
	}
	if _, _, err := account(t.Context(), recipe, app, map[string]any{"Firstname": ""}, free); err == nil {
		t.Error("made an account with no name")
	}
}

func TestTheRecipeIsTheApplicationsOwnOrOfItsTags(t *testing.T) {
	all := map[string]cartridges.AppCartridge{"microsoft_ad": {ID: "microsoft_ad"}}
	if r, ok := recipeOf(all, &applications.Application{Code: "ad-moscow", RequiredConnectorTags: []string{"dc:msk", "microsoft_ad"}}); !ok || r.ID != "microsoft_ad" {
		t.Errorf("by the tag: %v, %v", r.ID, ok)
	}
	if _, ok := recipeOf(all, &applications.Application{Code: "jira"}); ok {
		t.Error("found a recipe for an application that has none")
	}
}

func TestACustomersOwnRecipeStandsInForTheSharedOne(t *testing.T) {
	root := t.TempDir()
	for at, login := range map[string]string{"shared": "shared", "clients/acme": "acme"} {
		dir := filepath.Join(root, at, "apps", "jira")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for name, body := range map[string]string{
			"manifest.yaml":   "{ id: jira, connector: jira }",
			"account.yaml":    "{ states: [active], initial_state: active }",
			"descriptor.yaml": "{ username: login, fields: { login: { template: " + login + " } } }",
		} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	all, err := recipes(cartridges.NewFilesystemProvider(root))
	if err != nil {
		t.Fatal(err)
	}
	if got := all["jira"].Descriptor.Fields["login"].Template; len(all) != 1 || got != "acme" {
		t.Fatalf("the recipe of jira is %q's, want acme's", got)
	}
}
