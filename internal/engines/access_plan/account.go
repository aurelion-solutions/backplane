// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package access_plan

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/aurelion-solutions/backplane/internal/core/cartridges"
	"github.com/aurelion-solutions/backplane/internal/core/descriptor"
	"github.com/aurelion-solutions/backplane/internal/integrations/applications"
)

// resolverNumericSuffix is the on_collision of a recipe that takes
// john.doe2 when john.doe is somebody else's.
const resolverNumericSuffix = "username_numeric_suffix"

// maxSuffix is how many of a name there may be.
const maxSuffix = 999

// taken says whether a name is somebody else's in the application.
type taken func(ctx context.Context, name string) (bool, error)

// recipes are how accounts are made, by application. A customer's own
// cartridge of an application stands in for the shared one.
func recipes(p cartridges.Provider) (map[string]cartridges.AppCartridge, error) {
	refs, err := p.List()
	if err != nil {
		return nil, err
	}
	out := map[string]cartridges.AppCartridge{}
	for _, ref := range refs {
		app, err := p.App(ref)
		if err != nil {
			return nil, fmt.Errorf("cartridge %q: %w", ref.ID, err)
		}
		if app != nil {
			out[app.ID] = *app
		}
	}
	return out, nil
}

// recipeOf is the app cartridge an application's accounts are made by:
// the one of its code, or else of one of its connector tags. Two
// directories of one company are two applications of one cartridge.
func recipeOf(all map[string]cartridges.AppCartridge, app *applications.Application) (cartridges.AppCartridge, bool) {
	for _, id := range append([]string{app.Code}, app.RequiredConnectorTags...) {
		if r, ok := all[id]; ok {
			return r, true
		}
	}
	return cartridges.AppCartridge{}, false
}

// account renders the account an app cartridge makes of the principal:
// its name, and all a connector is told to make it.
func account(ctx context.Context, recipe cartridges.AppCartridge, app *applications.Application, principal map[string]any, isTaken taken) (string, map[string]any, error) {
	r, err := descriptor.NewRenderer(recipe, descriptor.ResolverRegistry{resolverNumericSuffix: numericSuffix(isTaken)})
	if err != nil {
		return "", nil, err
	}
	config := maps.Clone(recipe.Manifest.Config)
	if config == nil {
		config = map[string]any{}
	}
	maps.Copy(config, app.Config)
	// What nobody filled in is missing, not empty: a recipe that needs it fails.
	maps.DeleteFunc(config, func(_ string, v any) bool { return v == nil })
	out, err := r.Render(ctx, descriptor.Inputs{Principal: principal, Application: config, TargetState: "active"})
	if err != nil {
		return "", nil, err
	}
	username, _ := out.Fields[recipe.Descriptor.Username].(string)
	if strings.Trim(username, " .@_-") == "" {
		return "", nil, fmt.Errorf("field %q comes out empty", recipe.Descriptor.Username)
	}
	return username, out.Fields, nil
}

// numericSuffix puts 2, 3, … at the end of a name, or of a mail address
// before its @, until nobody else has it.
func numericSuffix(isTaken taken) descriptor.ResolverFunc {
	return func(ctx context.Context, in descriptor.ResolverInput) (string, error) {
		local, domain, mail := strings.Cut(in.Value, "@")
		if mail {
			domain = "@" + domain
		}
		for n := 1; n <= maxSuffix; n++ {
			name := in.Value
			if n > 1 {
				suffix := strconv.Itoa(n) + domain
				cut := []rune(local)
				if room := in.MaxLength - len([]rune(suffix)); in.MaxLength > 0 && len(cut) > room {
					cut = cut[:max(room, 0)]
				}
				name = string(cut) + suffix
			}
			used, err := isTaken(ctx, name)
			if err != nil {
				return "", err
			}
			if !used {
				return name, nil
			}
		}
		return "", fmt.Errorf("%s and %d more like it are taken", in.Value, maxSuffix-1)
	}
}

// splitName parts a full name at its last space: what is before it are
// the given names.
func splitName(full string) (first, last string) {
	parts := strings.Fields(full)
	if len(parts) < 2 {
		return strings.Join(parts, ""), ""
	}
	return strings.Join(parts[:len(parts)-1], " "), parts[len(parts)-1]
}

// sortedIDs gives the applications an order that does not change.
func sortedIDs(ids map[uuid.UUID]bool) []uuid.UUID {
	return slices.SortedFunc(maps.Keys(ids), func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) })
}
