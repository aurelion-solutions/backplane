// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package workflows

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v5"
	"gopkg.in/yaml.v3"
)

const drift = `
workflow:
  name: drift.watch
  version: 3
  schema_version: 1
  args:
    type: object
    required: [environment]
    properties:
      environment: { type: string }
      team: { type: string }
      _scheduled_at: { type: string }
  triggers:
    - { type: schedule, cron: "0 5 * * *", args: { environment: PROD } }
    - type: mq
      routing_key: atlas.estate.walked
      match: { site: fra }
      args: { team: VM }
      args_from_payload: { environment: where.environment }
  steps:
    - name: compare
      engine: atlas.estate
      action: compare
      worker: site=fra-1
      timeout: 5m
      args: { environment: "${args.environment}" }
      next:
        - tell: { if: "${steps.compare.result.found}" }
        - all_clear: else
    - name: tell
      engine: noop
      action: echo
      args: { message: "${steps.compare.result.found} off" }
      on_error: continue
      next: [done]
    - name: all_clear
      engine: noop
      action: echo
      next: [done]
    - name: done
      type: wait_for_event
      event: atlas.drift.seen
      match: { environment: "${args.environment}" }
      timeout: 1h
`

func TestAFileReadsAsWhatItSays(t *testing.T) {
	d, err := Parse([]byte(drift))
	if err != nil {
		t.Fatal(err)
	}
	if d.Name != "drift.watch" || d.Version != 3 || !reflect.DeepEqual(d.ArgNames, []string{"environment", "team", "_scheduled_at"}) {
		t.Fatalf("read as %+v", d)
	}
	compare := d.Steps[0]
	if compare.action() != "atlas.estate.compare" || compare.Worker != "site=fra-1" || compare.timeout() != 5*time.Minute || compare.OnError != "fail" {
		t.Fatalf("compare reads as %+v", compare)
	}
	if want := []Way{{To: "tell", On: OnIf, If: "${steps.compare.result.found}"}, {To: "all_clear", On: OnElse}}; !reflect.DeepEqual(compare.Next, want) {
		t.Fatalf("its ways read as %+v", compare.Next)
	}
	if d.Steps[1].OnError != "continue" || d.Steps[1].timeout() != time.Hour || d.Steps[3].Type != StepWait {
		t.Fatalf("the rest reads as %+v", d.Steps[1:])
	}
}

// one step that echoes, with whatever more the test writes.
func file(more string) string {
	return "workflow:\n  name: one.step\n  version: 1\n  schema_version: 1\n" + more
}

const echoes = "    - { name: a, engine: noop, action: echo"

func TestAWorkflowMaySayItsRunsAreKept(t *testing.T) {
	steps := "  steps:\n" + echoes + " }\n"
	for body, want := range map[string]bool{file("  keep_runs: true\n" + steps): true, file(steps): false} {
		d, err := Parse([]byte(body))
		if err != nil {
			t.Fatal(err)
		}
		if d.KeepRuns != want {
			t.Errorf("kept %v, want %v, of\n%s", d.KeepRuns, want, body)
		}
	}
}

func TestAFileThatIsNoWorkflowIsRefusedWithWhy(t *testing.T) {
	for _, tc := range []struct{ why, body string }{
		{"has no workflow", "{}"},
		{"unknown field", strings.Replace(drift, "timeout: 5m", "retry: 3", 1)},
		{"unknown field", "pipeline: { name: a.b }"},
		{"joined by dots", strings.Replace(drift, "drift.watch", "Drift Watch", 1)},
		{"schema_version is 1", strings.Replace(drift, "schema_version: 1", "schema_version: 2", 1)},
		{"no steps", file("  steps: []")},
		{"two steps are named a", file("  steps:\n" + echoes + " }\n" + echoes + " }")},
		{"no step below it", file("  steps:\n" + echoes + ", next: [a] }")},
		{"no step below it", file("  steps:\n" + echoes + ", next: [nowhere] }")},
		{"names b twice", file("  steps:\n" + echoes + ", next: [b, b] }\n    - { name: b, engine: noop, action: echo }")},
		{"only beside an if", file("  steps:\n" + echoes + ", next: [{ b: else }] }\n    - { name: b, engine: noop, action: echo }")},
		{"if or else, and nothing more", file("  steps:\n" + echoes + ", next: [{ b: { when: 1 } }] }\n    - { name: b, engine: noop, action: echo }")},
		{"not among the workflow's args", file("  steps:\n" + echoes + `, args: { m: "${args.who}" } }`)},
		{"may not have run", strings.Replace(drift, "type: wait_for_event\n      event: atlas.drift.seen\n      match: { environment: \"${args.environment}\" }\n      timeout: 1h", "engine: noop\n      action: echo\n      args: { m: \"${steps.tell.result.message}\" }", 1)},
		{"a wait has a timeout", strings.Replace(drift, "timeout: 1h", "on_timeout: fail", 1)},
		{"no span of time", strings.Replace(drift, "timeout: 1h", "timeout: soon", 1)},
		{"no worker's label", strings.Replace(drift, "site=fra-1", "Site Fra", 1)},
		{"cron or every", strings.Replace(drift, `cron: "0 5 * * *"`, `cron: "0 5 * * *", every: 1h`, 1)},
		{"does not read", strings.Replace(drift, "0 5 * * *", "0 5 * *", 1)},
		{"args do not fit", strings.Replace(drift, "args: { environment: PROD }", "args: { environment: 7 }", 1)},
		{"nobody is not among", strings.Replace(drift, "args: { team: VM }", "args: { nobody: VM }", 1)},
		{"by its own runs", strings.Replace(drift, "atlas.estate.walked", "workflow.run.completed", 1)},
	} {
		_, err := Parse([]byte(tc.body))
		if !errors.Is(err, ErrBadFile) || !strings.Contains(err.Error(), tc.why) {
			t.Errorf("want %q, got: %v", tc.why, err)
		}
	}
}

func TestAnActionNobodyHasAndASecretOutOfPlaceKeepAWorkflowFromRunning(t *testing.T) {
	actions := map[string]*Action{"noop.echo": {Name: "noop.echo", Owner: Own}, "http.request": {Name: "http.request", Owner: Own, Secrets: true}}
	for body, why := range map[string]string{
		file("  steps:\n    - { name: a, engine: nobody, action: home }"):                                                     "there is no action nobody.home",
		file("  steps:\n" + echoes + `, args: { message: "${secrets.jira}" } }`):                                              "${secrets.jira} is filled in only",
		file("  steps:\n    - { name: a, engine: http, action: request, args: { url: \"https://x/${secrets.jira}\" } }"):      "",
		file("  steps:\n    - { name: a, engine: http, action: request, worker: \"${secrets.jira}\", args: { url: \"x\" } }"): "${secrets.jira} is filled in only",
	} {
		d, err := Parse([]byte(body))
		if err != nil {
			t.Fatal(err)
		}
		if err := d.Check(actions); why == "" && err != nil || why != "" && (err == nil || !strings.Contains(err.Error(), why)) {
			t.Errorf("want %q, got: %v", why, err)
		}
	}
}

// An editor must not mark as wrong what the backplane takes.
func TestTheEditorsSchemaTakesAGoodFile(t *testing.T) {
	var tree any
	if err := yaml.Unmarshal([]byte(drift), &tree); err != nil {
		t.Fatal(err)
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource("w.json", strings.NewReader(string(editorSchema))); err != nil {
		t.Fatal(err)
	}
	s, err := c.Compile("w.json")
	if err != nil {
		t.Fatal(err)
	}
	v, _ := plain(tree)
	if err := s.Validate(v); err != nil {
		t.Fatal(err)
	}
}

func TestTemplatesTakeAWholeValueAsItIsAndOthersAsText(t *testing.T) {
	sc := scope{
		args:  map[string]any{"who": map[string]any{"email": "a@b.c"}, "n": 3.0},
		steps: map[string]map[string]any{"s": {"list": []any{"x"}, "deep": map[string]any{"ok": true}}},
	}
	got, err := sc.resolve(map[string]any{
		"whole": "${steps.s.result.list}", "text": "n=${args.n}, ${steps.s.result.deep}", "in": []any{"${args.who.email}"}, "left": "${other} $5",
	})
	want := map[string]any{"whole": []any{"x"}, "text": `n=3, {"ok":true}`, "in": []any{"a@b.c"}, "left": "${other} $5"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v (%v), want %v", got, err, want)
	}
	if _, err := sc.resolve("x ${steps.s.result.none}"); err == nil || !strings.Contains(err.Error(), "${steps.s.result.none} has no value") {
		t.Fatalf("a template with no value: %v", err)
	}
}

func TestAnEventHoldsWhatATriggerAsksAtAnyDepth(t *testing.T) {
	read := func(s string) (v any) {
		if err := json.Unmarshal([]byte(s), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	payload := read(`{"run": 1, "args": {"name": "PROD", "sites": ["fra", "lab"]}}`)
	for match, want := range map[string]bool{
		`{}`: true, `{"args": {"name": "PROD"}}`: true, `{"args": {"sites": ["lab"]}}`: true, `{"run": 1}`: true,
		`{"run": "1"}`: false, `{"args": {"name": "TEST"}}`: false, `{"args": {"sites": ["ber"]}}`: false, `{"other": null}`: false, `{"args": "PROD"}`: false,
	} {
		if holds(payload, read(match)) != want {
			t.Errorf("%s: want %v", match, want)
		}
	}
}

func TestAScheduleComesRoundOnTheClock(t *testing.T) {
	after := time.Date(2026, 12, 1, 10, 7, 30, 0, time.UTC)
	for _, tc := range []struct{ every, cron, want string }{
		{every: "15m", want: "2026-12-01T10:15:00Z"},
		{cron: "0 5 * * *", want: "2026-12-02T05:00:00Z"},
	} {
		got, err := nextAfter(tc.every, tc.cron, after)
		if err != nil || got.Format(time.RFC3339) != tc.want {
			t.Errorf("%+v: got %s (%v)", tc, got, err)
		}
	}
}

func TestSecretsAreFilledInAndTheirNamesPutBack(t *testing.T) {
	secrets := map[string]string{"token": "abc", "longer": "abcdef"}
	args, hide, err := fillSecrets(map[string]any{"headers": map[string]any{"a": "Bearer ${secrets.longer}", "b": "${secrets.token}"}}, secrets)
	if err != nil || !reflect.DeepEqual(args["headers"], map[string]any{"a": "Bearer abcdef", "b": "abc"}) {
		t.Fatalf("filled in as %v (%v)", args, err)
	}
	if got := hide("said abcdef and abc"); got != "said ${secrets.longer} and ${secrets.token}" {
		t.Fatalf("hidden as %v", got)
	}
	if _, _, err := fillSecrets(map[string]any{"a": "${secrets.none}"}, secrets); err == nil {
		t.Fatal("a secret there is none of was let through")
	}
}
