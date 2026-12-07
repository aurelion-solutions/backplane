// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package applications

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

type fixedTargets []ConnectorTarget

func (f fixedTargets) TargetsForTags(context.Context, []string) ([]ConnectorTarget, error) {
	return f, nil
}

var seen = time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

var linuxTarget = ConnectorTarget{Kind: "linux", LastSeenAt: seen, Fields: []TargetField{
	{Name: "hosts", Type: FieldList, Required: true},
	{Name: "port", Type: FieldInteger},
	{Name: "username", Type: FieldString, Required: true},
	{Name: "key", Type: FieldString, Secret: true},
	{Name: "insecure", Type: FieldBoolean},
}}

func newTargets(t *testing.T, connectors ...ConnectorTarget) (*Targets, *Service, uuid.UUID) {
	t.Helper()
	svc, _ := withSecrets(t)
	app, err := svc.Create(context.Background(), CreatePayload{Name: "Web 01", Code: "web01", RequiredConnectorTags: []string{"linux"}})
	if err != nil {
		t.Fatal(err)
	}
	return NewTargets(svc, fixedTargets(connectors)), svc, app.ID
}

// block decodes JSON as the route does, so numbers arrive as float64.
func block(t *testing.T, raw string) map[string]any {
	t.Helper()
	out := map[string]any{}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func field(v *TargetView, name string) TargetFieldView {
	for _, f := range v.Fields {
		if f.Name == name {
			return f
		}
	}
	return TargetFieldView{}
}

func TestATargetIsSplitIntoConfigAndSecretsAndTheSecretIsNeverShown(t *testing.T) {
	targets, svc, id := newTargets(t, linuxTarget)
	ctx := context.Background()

	got, err := targets.Set(ctx, id, block(t, `{"hosts":["10.0.0.5"],"port":22,"username":"reader","key":"PRIVATE"}`))
	if err != nil {
		t.Fatal(err)
	}
	shown, _ := json.Marshal(got)
	if strings.Contains(string(shown), "PRIVATE") || !field(got, "key").Set {
		t.Fatalf("shown as %s", shown)
	}
	if field(got, "port").Value != int64(22) {
		t.Fatalf("port kept as %#v", field(got, "port").Value)
	}

	_, input, err := svc.Open(ctx, "web01")
	if err != nil {
		t.Fatal(err)
	}
	var sent map[string]any
	if err := json.Unmarshal(input, &sent); err != nil {
		t.Fatal(err)
	}
	if sent["key"] != "PRIVATE" || sent["username"] != "reader" {
		t.Fatalf("a task would carry %s", input)
	}
}

func TestASecretLeftOutIsKeptAndANullClearsIt(t *testing.T) {
	targets, _, id := newTargets(t, linuxTarget)
	ctx := context.Background()
	if _, err := targets.Set(ctx, id, block(t, `{"hosts":["10.0.0.5"],"username":"reader","key":"PRIVATE"}`)); err != nil {
		t.Fatal(err)
	}

	got, err := targets.Set(ctx, id, block(t, `{"hosts":["10.0.0.6"],"username":"reader"}`))
	if err != nil {
		t.Fatal(err)
	}
	if !field(got, "key").Set {
		t.Fatal("changing the host lost the key")
	}

	got, err = targets.Set(ctx, id, block(t, `{"hosts":["10.0.0.6"],"username":"reader","key":null}`))
	if err != nil {
		t.Fatal(err)
	}
	if field(got, "key").Set {
		t.Fatal("null did not clear the key")
	}
	again, err := targets.Get(ctx, id)
	if err != nil || field(again, "key").Set {
		t.Fatalf("read back: %+v, %v", again, err)
	}
}

func TestAnOpenFieldLeftOutIsCleared(t *testing.T) {
	targets, _, id := newTargets(t, linuxTarget)
	ctx := context.Background()
	if _, err := targets.Set(ctx, id, block(t, `{"hosts":["10.0.0.5"],"username":"reader","insecure":true}`)); err != nil {
		t.Fatal(err)
	}
	got, err := targets.Set(ctx, id, block(t, `{"hosts":["10.0.0.5"],"username":"reader"}`))
	if err != nil {
		t.Fatal(err)
	}
	if field(got, "insecure").Set {
		t.Fatal("insecure stayed")
	}
}

func TestATargetTheConnectorWouldRefuseIsNotKept(t *testing.T) {
	cases := map[string]string{
		"unknown field":    `{"hosts":["h"],"username":"u","url":"https://x"}`,
		"wrong type":       `{"hosts":"h","username":"u"}`,
		"fractional port":  `{"hosts":["h"],"username":"u","port":22.5}`,
		"required missing": `{"hosts":["h"]}`,
		"required empty":   `{"hosts":["h"],"username":""}`,
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			targets, svc, id := newTargets(t, linuxTarget)
			if _, err := targets.Set(context.Background(), id, block(t, raw)); !errors.Is(err, ErrInvalid) {
				t.Fatalf("got %v", err)
			}
			app, _ := svc.Get(context.Background(), id)
			if len(app.Config) != 0 || app.HasSecrets {
				t.Fatalf("kept anyway: %+v", app)
			}
		})
	}
}

func TestWhoDescribesTheTarget(t *testing.T) {
	vcenter := ConnectorTarget{Kind: "vcenter", LastSeenAt: seen, Fields: []TargetField{{Name: "url", Type: FieldString}}}
	older := linuxTarget
	older.LastSeenAt = seen.Add(-time.Hour)
	older.Fields = linuxTarget.Fields[:1]
	neverHeard := ConnectorTarget{}

	t.Run("nobody heard from", func(t *testing.T) {
		targets, _, id := newTargets(t, neverHeard)
		if _, err := targets.Get(context.Background(), id); !errors.Is(err, ErrNoConnector) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("connectors of two kinds", func(t *testing.T) {
		targets, _, id := newTargets(t, linuxTarget, vcenter)
		if _, err := targets.Get(context.Background(), id); !errors.Is(err, ErrConnectorsDisagree) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("the one heard from last speaks", func(t *testing.T) {
		targets, _, id := newTargets(t, older, linuxTarget, neverHeard)
		got, err := targets.Get(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		if got.Kind != "linux" || len(got.Fields) != len(linuxTarget.Fields) {
			t.Fatalf("described as %+v", got)
		}
	})
}
