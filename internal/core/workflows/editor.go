// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package workflows

import (
	"context"
	_ "embed"
	"encoding/json"
)

//go:embed schema.json
var editorSchema []byte

// EditorSchema is what an editor checks a workflow's file by: its grammar,
// with the args and the answer of every action there is under
// $defs.action_args and $defs.action_results.
func (s *Service) EditorSchema(ctx context.Context) (map[string]any, error) {
	var out map[string]any
	if err := json.Unmarshal(editorSchema, &out); err != nil {
		return nil, err
	}
	rows, err := s.Actions(ctx)
	if err != nil {
		return nil, err
	}
	args, results := map[string]any{}, map[string]any{}
	for _, a := range rows {
		args[a.Name], results[a.Name] = a.ArgsSchema, a.ResultSchema
	}
	defs := out["$defs"].(map[string]any)
	defs["action_args"], defs["action_results"] = args, results
	return out, nil
}
