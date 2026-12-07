// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package connectors

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func inst(id string, tags ...string) *ConnectorInstance {
	return &ConnectorInstance{ID: uuid.New(), InstanceID: id, Tags: tags}
}

// live is a connector that carries tags, announces operations and was
// heard from a moment before testNow.
func live(id string, tags []string, operations ...string) *ConnectorInstance {
	c := inst(id, tags...)
	c.Operations = operations
	c.LastSeenAt = testNow.Add(-time.Second)
	return c
}

func TestWithNoRequiredTagsNoConnectorMatches(t *testing.T) {
	pool := []*ConnectorInstance{inst("a"), inst("b", "x"), inst("c", "y", "z")}
	if got := Matching(pool, nil); len(got) != 0 {
		t.Fatalf("want no matches, got %d", len(got))
	}
}

func TestAConnectorMatchesWhenItCarriesEveryRequiredTag(t *testing.T) {
	pool := []*ConnectorInstance{
		inst("a", "salesforce"),
		inst("b", "salesforce", "prod"),
		inst("c", "salesforce", "prod", "eu"),
		inst("d", "github"),
	}
	got := Matching(pool, []string{"salesforce", "prod"})
	if len(got) != 2 || got[0].InstanceID != "b" || got[1].InstanceID != "c" {
		t.Fatalf("want b and c, got %s", names(got))
	}
}

func TestATaskGoesToTheFirstLiveConnectorWithTheTagsThatAnnouncesTheOperation(t *testing.T) {
	silent := live("a.linux", []string{"linux", "msk"}, "collect")
	silent.LastSeenAt = testNow.Add(-time.Hour)
	pool := []*ConnectorInstance{
		silent,
		live("b.accounts", []string{"linux", "msk"}, "list_accounts"),
		live("c.linux", []string{"linux", "msk", "spare"}, "collect", "install"),
		live("d.linux", []string{"linux", "msk"}, "collect"),
		live("e.linux", []string{"linux", "spb"}, "collect"),
	}
	got, err := Choose(pool, []string{"linux", "msk"}, "collect", testNow)
	if err != nil || got.InstanceID != "c.linux" {
		t.Fatalf("collect went to %v, %v", got, err)
	}
	// The same machine, another operation: another program takes it.
	got, err = Choose(pool, []string{"linux", "msk"}, "list_accounts", testNow)
	if err != nil || got.InstanceID != "b.accounts" {
		t.Fatalf("list_accounts went to %v, %v", got, err)
	}
}

func TestWithNoConnectorToSendToTheErrorSaysWhy(t *testing.T) {
	silent := live("linux.old", []string{"linux"}, "collect")
	silent.LastSeenAt = testNow.Add(-time.Hour)
	pool := []*ConnectorInstance{silent, live("ad.msk", []string{"ad"}, "list_accounts")}
	for _, tc := range []struct {
		why       string
		tags      []string
		operation string
	}{
		{"no connector tags are named", nil, "collect"},
		{"no connector carries the tags jira", []string{"jira"}, "collect"},
		{`announces "collect": ad.msk`, []string{"ad"}, "collect"},
		{"silent: linux.old", []string{"linux"}, "collect"},
	} {
		got, err := Choose(pool, tc.tags, tc.operation, testNow)
		if got != nil || !errors.Is(err, ErrNoMatchingInstance) || !strings.Contains(err.Error(), tc.why) {
			t.Errorf("%v %s: got %v, %v; want it to say %q", tc.tags, tc.operation, got, err, tc.why)
		}
	}
}

func TestTagsAreTrimmedAndKeptOnceInTheOrderGiven(t *testing.T) {
	got, err := NormalizeTags([]string{" linux ", "msk", "", "linux", "  "})
	if err != nil || len(got) != 2 || got[0] != "linux" || got[1] != "msk" {
		t.Fatalf("got %q, %v", got, err)
	}
	if _, err := NormalizeTags([]string{strings.Repeat("x", 65)}); !errors.Is(err, ErrInvalidTags) {
		t.Fatalf("a tag of 65 characters: %v", err)
	}
	many := make([]string, 33)
	for i := range many {
		many[i] = "t" + string(rune('A'+i))
	}
	if _, err := NormalizeTags(many); !errors.Is(err, ErrInvalidTags) {
		t.Fatalf("33 tags: %v", err)
	}
}
