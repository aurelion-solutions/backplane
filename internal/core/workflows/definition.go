// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package workflows

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v5"
	"gopkg.in/yaml.v3"
)

// Kinds of a step.
const (
	StepCall = "call"
	StepWait = "wait_for_event"
)

// Sorts of a trigger.
const (
	TriggerSchedule = "schedule"
	TriggerMQ       = "mq"
)

// How a way is taken: always; when its `if` comes to something; when none
// of the step's ifs does.
const (
	OnAlways = "always"
	OnIf     = "if"
	OnElse   = "else"
)

const (
	onErrorFail     = "fail"
	onErrorContinue = "continue"

	// stepTimeout is how long the answer of a step with no timeout of its
	// own is waited for.
	stepTimeout = time.Hour
	// scheduledAt is the arg a schedule hands a run the moment it was due
	// in, when the workflow takes it.
	scheduledAt = "_scheduled_at"
	// runEvents starts the name of the event a run's end is told by.
	runEvents = "workflow.run."
	maxName   = 120
)

var (
	nameRe = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)*$`)
	stepRe = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	// labelRe is a worker's label: `mail`, `site=fra-1`.
	labelRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_.=-]{0,62}$`)
)

// Definition is a workflow as its file says it.
type Definition struct {
	Name    string `json:"name"`
	Version int    `json:"version"`
	// Args is the JSON Schema of what a run is given; nil for nothing.
	Args map[string]any `json:"args"`
	// ArgNames are the args in the order the file lists them.
	ArgNames []string  `json:"arg_names"`
	Triggers []Trigger `json:"triggers"`
	Steps    []Step    `json:"steps"`
}

// Trigger starts a run by itself.
type Trigger struct {
	Type            string            `json:"type"`
	Cron            string            `json:"cron,omitempty"`
	Every           string            `json:"every,omitempty"`
	RoutingKey      string            `json:"routing_key,omitempty"`
	Match           map[string]any    `json:"match,omitempty"`
	Args            map[string]any    `json:"args,omitempty"`
	ArgsFromPayload map[string]string `json:"args_from_payload,omitempty"`
}

// Step calls an action, or waits for an event.
type Step struct {
	Name string `json:"name"`
	Type string `json:"type"`
	// Of a call. Worker is the label its worker must bear, templates and
	// all.
	Engine string         `json:"engine,omitempty"`
	Action string         `json:"action,omitempty"`
	Args   map[string]any `json:"args,omitempty"`
	Worker string         `json:"worker,omitempty"`
	// Of a wait.
	Event string         `json:"event,omitempty"`
	Match map[string]any `json:"match,omitempty"`

	OnError        string `json:"on_error"`
	Next           []Way  `json:"next"`
	TimeoutSeconds int64  `json:"timeout_seconds"`
}

// Way leads from a step to one below it.
type Way struct {
	To string `json:"to"`
	On string `json:"on"`
	If any    `json:"if,omitempty"`
}

func (s Step) timeout() time.Duration { return time.Duration(s.TimeoutSeconds) * time.Second }

// action is the full name of what a step calls; empty for a wait.
func (s Step) action() string {
	if s.Type != StepCall {
		return ""
	}
	return s.Engine + "." + s.Action
}

func (d *Definition) step(name string) *Step {
	for i := range d.Steps {
		if d.Steps[i].Name == name {
			return &d.Steps[i]
		}
	}
	return nil
}

func (d *Definition) schedule() *Trigger {
	for i := range d.Triggers {
		if d.Triggers[i].Type == TriggerSchedule {
			return &d.Triggers[i]
		}
	}
	return nil
}

func bad(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrBadFile}, args...)...)
}

type fileOf struct {
	Workflow *struct {
		Name          string            `json:"name"`
		Version       int               `json:"version"`
		SchemaVersion int               `json:"schema_version"`
		Args          map[string]any    `json:"args"`
		Triggers      []json.RawMessage `json:"triggers"`
		Steps         []json.RawMessage `json:"steps"`
	} `json:"workflow"`
}

type triggerSchedule struct {
	Type  string         `json:"type"`
	Cron  string         `json:"cron"`
	Every string         `json:"every"`
	Args  map[string]any `json:"args"`
}

type triggerMQ struct {
	Type            string            `json:"type"`
	RoutingKey      string            `json:"routing_key"`
	Match           map[string]any    `json:"match"`
	Args            map[string]any    `json:"args"`
	ArgsFromPayload map[string]string `json:"args_from_payload"`
}

type callStep struct {
	Name    string         `json:"name"`
	Engine  string         `json:"engine"`
	Action  string         `json:"action"`
	Args    map[string]any `json:"args"`
	OnError string         `json:"on_error"`
	Next    []any          `json:"next"`
	Worker  string         `json:"worker"`
	Timeout string         `json:"timeout"`
}

type waitStep struct {
	Name      string         `json:"name"`
	Type      string         `json:"type"`
	Event     string         `json:"event"`
	Match     map[string]any `json:"match"`
	Timeout   string         `json:"timeout"`
	OnTimeout string         `json:"on_timeout"`
	Next      []any          `json:"next"`
}

// strictly decodes JSON that may say nothing the shape does not know.
func strictly(raw []byte, into any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(into); err != nil {
		return fmt.Errorf("%s", strings.TrimPrefix(err.Error(), "json: "))
	}
	return nil
}

func typeOf(raw json.RawMessage) string {
	var t struct {
		Type string `json:"type"`
	}
	_ = json.Unmarshal(raw, &t)
	return t.Type
}

// Parse reads a workflow's file and checks all of it that does not depend
// on the actions there are: its shape, the names of its steps, where each
// leads, and what its templates read — a step reads only the answers of
// steps every way to it goes through. The first thing wrong is said.
func Parse(body []byte) (*Definition, error) {
	var tree any
	if err := yaml.Unmarshal(body, &tree); err != nil {
		return nil, bad("%s", strings.TrimPrefix(err.Error(), "yaml: "))
	}
	raw, err := json.Marshal(tree)
	if err != nil {
		return nil, bad("%s", err)
	}
	var file fileOf
	if err := strictly(raw, &file); err != nil {
		return nil, bad("%s", err)
	}
	w := file.Workflow
	switch {
	case w == nil:
		return nil, bad("the file has no workflow")
	case !nameRe.MatchString(w.Name) || len(w.Name) > maxName:
		return nil, bad("name %q is not lowercase words joined by dots", w.Name)
	case w.Version < 1:
		return nil, bad("version is a number from 1")
	case w.SchemaVersion != 1:
		return nil, bad("schema_version is 1")
	case len(w.Steps) == 0:
		return nil, bad("it has no steps")
	}
	d := &Definition{Name: w.Name, Version: w.Version, Args: w.Args, ArgNames: argNames(body), Triggers: []Trigger{}, Steps: []Step{}}
	for i, raw := range w.Steps {
		s, err := readStep(raw)
		if err != nil {
			return nil, bad("step %d: %s", i+1, err)
		}
		d.Steps = append(d.Steps, *s)
	}
	for i, raw := range w.Triggers {
		t, err := d.readTrigger(raw)
		if err != nil {
			return nil, bad("trigger %d: %s", i+1, err)
		}
		if t.Type == TriggerSchedule && d.schedule() != nil {
			return nil, bad("a workflow has one schedule at most")
		}
		d.Triggers = append(d.Triggers, *t)
	}
	if d.Args != nil {
		if _, err := compile(d.Args); err != nil {
			return nil, bad("args is no JSON Schema: %s", err)
		}
	}
	if err := d.checkSteps(); err != nil {
		return nil, err
	}
	return d, d.checkTriggers()
}

func readStep(raw json.RawMessage) (*Step, error) {
	s := &Step{OnError: onErrorFail, TimeoutSeconds: int64(stepTimeout / time.Second)}
	var next []any
	timeout := ""
	switch kind := typeOf(raw); kind {
	case "":
		var c callStep
		if err := strictly(raw, &c); err != nil {
			return nil, err
		}
		s.Name, s.Type, s.Engine, s.Action, s.Args, s.Worker = c.Name, StepCall, c.Engine, c.Action, c.Args, c.Worker
		next, timeout = c.Next, c.Timeout
		if c.Engine == "" || c.Action == "" {
			return nil, fmt.Errorf("it names an engine and an action")
		}
		if c.OnError != "" {
			s.OnError = c.OnError
		}
		if s.OnError != onErrorFail && s.OnError != onErrorContinue {
			return nil, fmt.Errorf("on_error is fail or continue")
		}
		if s.Args == nil {
			s.Args = map[string]any{}
		}
		// One with a template in it is checked when the step begins.
		if s.Worker != "" && !strings.Contains(s.Worker, "${") && !labelRe.MatchString(s.Worker) {
			return nil, fmt.Errorf("%q is no worker's label", s.Worker)
		}
	case StepWait:
		var w waitStep
		if err := strictly(raw, &w); err != nil {
			return nil, err
		}
		s.Name, s.Type, s.Event, s.Match = w.Name, StepWait, w.Event, w.Match
		next, timeout = w.Next, w.Timeout
		switch {
		case w.Event == "":
			return nil, fmt.Errorf("it names the event it waits for")
		case w.Timeout == "":
			return nil, fmt.Errorf("a wait has a timeout")
		case w.OnTimeout != "" && w.OnTimeout != onErrorFail:
			return nil, fmt.Errorf("on_timeout is fail")
		}
		if s.Match == nil {
			s.Match = map[string]any{}
		}
	default:
		return nil, fmt.Errorf("type is %s, or left out", StepWait)
	}
	if !stepRe.MatchString(s.Name) {
		return nil, fmt.Errorf("name %q is not lowercase letters, digits and _", s.Name)
	}
	if timeout != "" {
		t, err := span(timeout)
		if err != nil {
			return nil, fmt.Errorf("timeout: %w", err)
		}
		s.TimeoutSeconds = int64(t / time.Second)
	}
	s.Next = []Way{}
	for _, n := range next {
		way, err := readWay(n)
		if err != nil {
			return nil, err
		}
		s.Next = append(s.Next, way)
	}
	return s, nil
}

// readWay reads a way: a step's name, or the name over how it is taken —
// `tell: { if: … }`, `all_clear: else`.
func readWay(raw any) (Way, error) {
	if to, ok := raw.(string); ok && stepRe.MatchString(to) {
		return Way{To: to, On: OnAlways}, nil
	}
	m, _ := raw.(map[string]any)
	if len(m) == 1 {
		for to, how := range m {
			if !stepRe.MatchString(to) {
				break
			}
			if how == nil {
				return Way{To: to, On: OnAlways}, nil
			}
			if how == OnElse {
				return Way{To: to, On: OnElse}, nil
			}
			cond, _ := how.(map[string]any)
			if v, ok := cond[OnIf]; ok && len(cond) == 1 {
				return Way{To: to, On: OnIf, If: v}, nil
			}
			return Way{}, fmt.Errorf("next %s says if or else, and nothing more", to)
		}
	}
	return Way{}, fmt.Errorf("next says a step's name, or one name over its if or else")
}

func (d *Definition) readTrigger(raw json.RawMessage) (*Trigger, error) {
	switch typeOf(raw) {
	case TriggerSchedule:
		var t triggerSchedule
		if err := strictly(raw, &t); err != nil {
			return nil, err
		}
		if (t.Cron == "") == (t.Every == "") {
			return nil, fmt.Errorf("a schedule says cron or every, one of them")
		}
		if _, err := nextAfter(t.Every, t.Cron, time.Unix(0, 0)); err != nil {
			return nil, err
		}
		return &Trigger{Type: t.Type, Cron: t.Cron, Every: t.Every, Args: t.Args}, nil
	case TriggerMQ:
		var t triggerMQ
		if err := strictly(raw, &t); err != nil {
			return nil, err
		}
		if t.RoutingKey == "" {
			return nil, fmt.Errorf("it has no routing_key")
		}
		// Its own end would start it again, and that run's end again.
		if of, said := t.Match["workflow"]; strings.HasPrefix(t.RoutingKey, runEvents) && (!said || of == d.Name) {
			return nil, fmt.Errorf("a workflow is not started by its own runs")
		}
		return &Trigger{Type: t.Type, RoutingKey: t.RoutingKey, Match: t.Match, Args: t.Args, ArgsFromPayload: t.ArgsFromPayload}, nil
	}
	return nil, fmt.Errorf("type is %s or %s", TriggerSchedule, TriggerMQ)
}

func (d *Definition) checkSteps() error {
	place := map[string]int{}
	for i, s := range d.Steps {
		if _, twice := place[s.Name]; twice {
			return bad("two steps are named %s", s.Name)
		}
		place[s.Name] = i
	}
	into := map[string][]string{}
	for i, s := range d.Steps {
		ifs, elses := 0, 0
		seen := map[string]bool{}
		for _, way := range s.Next {
			if to, there := place[way.To]; !there || to <= i {
				return bad("step %s: next %s is no step below it", s.Name, way.To)
			}
			if seen[way.To] {
				return bad("step %s: next names %s twice", s.Name, way.To)
			}
			seen[way.To] = true
			into[way.To] = append(into[way.To], s.Name)
			switch way.On {
			case OnIf:
				ifs++
			case OnElse:
				elses++
			}
		}
		if elses > 1 || elses == 1 && ifs == 0 {
			return bad("step %s: one else, and only beside an if", s.Name)
		}
	}
	// The steps every way to a step goes through, itself among them: what
	// the ways on from it may read the answers of.
	through := map[string]map[string]bool{}
	for _, s := range d.Steps {
		before := map[string]bool{}
		for n, from := range into[s.Name] {
			if n == 0 {
				for name := range through[from] {
					before[name] = true
				}
				continue
			}
			for name := range before {
				if !through[from][name] {
					delete(before, name)
				}
			}
		}
		if err := d.readable([]any{s.Args, s.Match, s.Worker}, before); err != nil {
			return bad("step %s: %s", s.Name, err)
		}
		before[s.Name] = true
		through[s.Name] = before
		for _, way := range s.Next {
			if err := d.readable(way.If, before); err != nil {
				return bad("step %s: next %s: %s", s.Name, way.To, err)
			}
		}
	}
	return nil
}

func (d *Definition) declares(arg string) bool {
	properties, _ := d.Args["properties"].(map[string]any)
	_, ok := properties[arg]
	return ok
}

// readable refuses a template that reads an arg the workflow does not
// take, or a step that may not have run.
func (d *Definition) readable(v any, ran map[string]bool) error {
	for _, ref := range refsIn(v) {
		parts := strings.Split(ref, ".")
		if parts[0] == "args" && !d.declares(parts[1]) {
			return fmt.Errorf("${%s} is not among the workflow's args", ref)
		}
		if parts[0] == "steps" && !ran[parts[1]] {
			return fmt.Errorf("${%s} reads a step that may not have run", ref)
		}
	}
	return nil
}

func (d *Definition) checkTriggers() error {
	for i, t := range d.Triggers {
		if t.Type == TriggerSchedule {
			if err := d.CheckArgs(d.scheduledArgs(t, time.Unix(0, 0))); err != nil {
				return bad("trigger %d: its args do not fit the workflow's: %s", i+1, err)
			}
			continue
		}
		for arg := range t.Args {
			if !d.declares(arg) {
				return bad("trigger %d: %s is not among the workflow's args", i+1, arg)
			}
		}
		for arg := range t.ArgsFromPayload {
			if !d.declares(arg) {
				return bad("trigger %d: %s is not among the workflow's args", i+1, arg)
			}
		}
	}
	return nil
}

// Check says what keeps the workflow from running with the actions there
// are: one nobody has, a secret where it would not be filled in.
func (d *Definition) Check(actions map[string]*Action) error {
	for _, s := range d.Steps {
		a := actions[s.action()]
		if s.Type == StepCall && a == nil {
			return fmt.Errorf("step %s: there is no action %s", s.Name, s.action())
		}
		reads := []any{s.Worker, s.Match}
		if a == nil || !a.Secrets {
			reads = append(reads, s.Args)
		}
		for _, way := range s.Next {
			reads = append(reads, way.If)
		}
		if stray := secretsIn(reads); len(stray) > 0 {
			return fmt.Errorf("step %s: ${secrets.%s} is filled in only in the args of an action that takes secrets, as http.request does", s.Name, stray[0])
		}
	}
	return nil
}

// Products are the products whose actions it calls.
func (d *Definition) Products(actions map[string]*Action) []string {
	out := []string{}
	for _, s := range d.Steps {
		if a := actions[s.action()]; a != nil && a.Owner != Own && !slices.Contains(out, a.Owner) {
			out = append(out, a.Owner)
		}
	}
	slices.Sort(out)
	return out
}

// CheckArgs refuses args a run may not be given.
func (d *Definition) CheckArgs(args map[string]any) error {
	if d.Args == nil {
		if len(args) > 0 {
			return fmt.Errorf("the workflow takes no args")
		}
		return nil
	}
	return fits(d.Args, args)
}

// scheduledArgs is what a schedule gives a run: its args, and the moment
// it was due when the workflow takes one.
func (d *Definition) scheduledArgs(t Trigger, due time.Time) map[string]any {
	args := map[string]any{}
	for k, v := range t.Args {
		args[k] = v
	}
	if d.declares(scheduledAt) {
		args[scheduledAt] = due.UTC().Format(time.RFC3339)
	}
	return args
}

// leadsTo says which steps a run goes on to from one that is over: from
// one that answered, every way always taken and every if that comes to
// something, or its else when none does; from one that failed and let the
// run go on, the ways always taken alone; from one passed over, none.
func (s Step) leadsTo(status string, sc scope) (map[string]bool, error) {
	out := map[string]bool{}
	if status != StepCompleted && status != StepFailed {
		return out, nil
	}
	took := false
	for _, way := range s.Next {
		if way.On == OnIf && status == StepCompleted {
			v, err := sc.resolve(way.If)
			if err != nil {
				return nil, fmt.Errorf("next %s: %w", way.To, err)
			}
			if isSomething(v) {
				out[way.To], took = true, true
			}
		}
	}
	for _, way := range s.Next {
		if way.On == OnAlways || way.On == OnElse && status == StepCompleted && !took {
			out[way.To] = true
		}
	}
	return out, nil
}

// argNames are the workflow's args in the order its file lists them.
func argNames(body []byte) []string {
	var file struct {
		Workflow struct {
			Args struct {
				Properties yaml.Node `yaml:"properties"`
			} `yaml:"args"`
		} `yaml:"workflow"`
	}
	names := []string{}
	if yaml.Unmarshal(body, &file) != nil {
		return names
	}
	for i := 0; i < len(file.Workflow.Args.Properties.Content); i += 2 {
		names = append(names, file.Workflow.Args.Properties.Content[i].Value)
	}
	return names
}

func compile(schema map[string]any) (*jsonschema.Schema, error) {
	raw, err := json.Marshal(schema)
	if err != nil {
		return nil, err
	}
	c := jsonschema.NewCompiler()
	c.Draft = jsonschema.Draft2020
	if err := c.AddResource("mem://schema.json", bytes.NewReader(raw)); err != nil {
		return nil, err
	}
	return c.Compile("mem://schema.json")
}

// fits holds a value against a JSON Schema and says the first thing that
// does not fit.
func fits(schema map[string]any, value map[string]any) error {
	s, err := compile(schema)
	if err != nil {
		return err
	}
	v, err := plain(value)
	if err != nil {
		return err
	}
	if v == nil {
		v = map[string]any{}
	}
	err = s.Validate(v)
	if e, ok := err.(*jsonschema.ValidationError); ok {
		for len(e.Causes) > 0 {
			e = e.Causes[0]
		}
		where := strings.ReplaceAll(strings.TrimPrefix(e.InstanceLocation, "/"), "/", ".")
		if where == "" {
			return fmt.Errorf("%s", e.Message)
		}
		return fmt.Errorf("%s: %s", where, e.Message)
	}
	return err
}
