// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package workflows

import (
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"sort"
	"strings"
)

var (
	templateRe = regexp.MustCompile(`\$\{(args(?:\.[a-zA-Z0-9_]+)+|steps\.[a-z][a-z0-9_]*\.result(?:\.[a-zA-Z0-9_]+)+|item(?:\.[a-zA-Z0-9_]+)*)\}`)
	secretRe   = regexp.MustCompile(`\$\{secrets\.([a-zA-Z0-9_]+)\}`)
)

// scope is what a template reads: what the run was given, what its steps
// answered so far, and, in a step of a for_each, the item it is done for.
type scope struct {
	args  map[string]any
	steps map[string]map[string]any
	item  any
}

// of is the scope of one item of a for_each: what the steps of the run
// answered, and what its own steps answered for this item.
func (s scope) of(item any, own map[string]map[string]any) scope {
	steps := maps.Clone(s.steps)
	maps.Copy(steps, own)
	return scope{args: s.args, steps: steps, item: item}
}

// eachString calls fn on every string in a value.
func eachString(v any, fn func(string)) {
	_, _ = mapStrings(v, func(s string) (any, error) { fn(s); return s, nil })
}

// mapStrings is the value with every string in it changed by fn.
func mapStrings(v any, fn func(string) (any, error)) (any, error) {
	switch t := v.(type) {
	case string:
		return fn(t)
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			y, err := mapStrings(x, fn)
			if err != nil {
				return nil, err
			}
			out[i] = y
		}
		return out, nil
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, x := range t {
			y, err := mapStrings(x, fn)
			if err != nil {
				return nil, err
			}
			out[k] = y
		}
		return out, nil
	}
	return v, nil
}

func matched(re *regexp.Regexp, v any) []string {
	var out []string
	eachString(v, func(s string) {
		for _, m := range re.FindAllStringSubmatch(s, -1) {
			out = append(out, m[1])
		}
	})
	sort.Strings(out)
	return out
}

func refsIn(v any) []string    { return matched(templateRe, v) }
func secretsIn(v any) []string { return matched(secretRe, v) }

// at is what a value has at a dotted path.
func at(v any, path string) (any, bool) {
	for _, key := range strings.Split(path, ".") {
		m, ok := v.(map[string]any)
		if !ok {
			return nil, false
		}
		if v, ok = m[key]; !ok {
			return nil, false
		}
	}
	return v, true
}

func (s scope) lookup(ref string) (any, error) {
	head, path, _ := strings.Cut(ref, ".")
	var v any
	var ok bool
	switch {
	case head == "item" && path == "":
		v, ok = s.item, s.item != nil
	case head == "item":
		v, ok = at(s.item, path)
	case head == "args":
		v, ok = at(s.args, path)
	default:
		name, rest, _ := strings.Cut(path, ".")
		v, ok = at(s.steps[name], strings.TrimPrefix(rest, "result."))
	}
	if !ok {
		return nil, fmt.Errorf("${%s} has no value", ref)
	}
	return v, nil
}

// resolve fills every template in a value. A string that is one template
// whole becomes the value itself — a number, a list; one inside other text
// is written into it.
func (s scope) resolve(v any) (any, error) {
	return mapStrings(v, func(text string) (any, error) {
		if m := templateRe.FindStringSubmatch(text); m != nil && m[0] == text {
			return s.lookup(m[1])
		}
		var failed error
		out := templateRe.ReplaceAllStringFunc(text, func(t string) string {
			x, err := s.lookup(t[2 : len(t)-1])
			if err != nil {
				failed = err
				return ""
			}
			return written(x)
		})
		return out, failed
	})
}

func (s scope) resolveMap(m map[string]any) (map[string]any, error) {
	v, err := s.resolve(m)
	if err != nil {
		return nil, err
	}
	out, _ := v.(map[string]any)
	if out == nil {
		out = map[string]any{}
	}
	return out, nil
}

// written is a value inside other text: a string as it is, else JSON.
func written(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	raw, _ := json.Marshal(v)
	return string(raw)
}

// isSomething says whether an `if` goes that way: anything but false,
// nothing, 0, and what is empty — a text, a list.
func isSomething(v any) bool {
	switch t := v.(type) {
	case nil:
		return false
	case bool:
		return t
	case string:
		return t != ""
	case float64:
		return t != 0
	case int:
		return t != 0
	case []any:
		return len(t) > 0
	}
	return true
}

// holds says whether a payload has all a match asks of it: every key with
// the same value, at any depth; of a list, every entry.
func holds(payload, match any) bool {
	switch m := match.(type) {
	case map[string]any:
		p, ok := payload.(map[string]any)
		if !ok {
			return false
		}
		for k, want := range m {
			if have, there := p[k]; !there || !holds(have, want) {
				return false
			}
		}
		return true
	case []any:
		p, ok := payload.([]any)
		if !ok {
			return false
		}
		for _, want := range m {
			any := false
			for _, have := range p {
				any = any || holds(have, want)
			}
			if !any {
				return false
			}
		}
		return true
	}
	switch payload.(type) {
	case map[string]any, []any:
		return false
	}
	return payload == match
}

// fillSecrets fills the secrets of a step's args in. hide puts their names
// back in whatever the action says.
func fillSecrets(args map[string]any, secrets map[string]string) (filled map[string]any, hide func(any) any, err error) {
	used := map[string]string{}
	for _, name := range secretsIn(args) {
		value, ok := secrets[name]
		if !ok || value == "" {
			return nil, nil, fmt.Errorf("there is no secret %s among the settings", name)
		}
		used[name] = value
	}
	v, err := mapStrings(args, func(s string) (any, error) {
		return secretRe.ReplaceAllStringFunc(s, func(t string) string { return used[secretRe.FindStringSubmatch(t)[1]] }), nil
	})
	if err != nil {
		return nil, nil, err
	}
	filled, _ = v.(map[string]any)
	names := make([]string, 0, len(used))
	for name := range used {
		names = append(names, name)
	}
	// The longest first: a secret that holds another is hidden whole.
	sort.Slice(names, func(i, j int) bool { return len(used[names[i]]) > len(used[names[j]]) })
	hide = func(v any) any {
		out, _ := mapStrings(v, func(s string) (any, error) {
			for _, name := range names {
				s = strings.ReplaceAll(s, used[name], "${secrets."+name+"}")
			}
			return s, nil
		})
		return out
	}
	return filled, hide, nil
}

// plain is a value as JSON has it: maps, lists, strings, float64, bool.
func plain(v any) (any, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var out any
	return out, json.Unmarshal(raw, &out)
}
