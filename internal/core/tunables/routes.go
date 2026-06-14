// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package tunables

import (
	"net/http"
	"sort"
	"time"

	"github.com/labstack/echo/v4"
)

// ValueDTO is one key's effective value plus its provenance, as served
// over HTTP. Durations are rendered as their string form ("30m") so the
// console can show what an operator would write in a cartridge.
type ValueDTO struct {
	Value  any    `json:"value"`
	Source string `json:"source"`
}

// ConfigResponse is the body of GET /config: section → key → value.
type ConfigResponse struct {
	Sections map[string]map[string]ValueDTO `json:"sections"`
}

// RegisterRoutes mounts the read-only tunable-config surface on g. There
// is no mutation endpoint by design — config changes through git only
// (ADR-011); the console is a read-only mirror with provenance.
func RegisterRoutes(g *echo.Group, svc *Service) {
	g.GET("/config", func(c echo.Context) error {
		return c.JSON(http.StatusOK, render(svc.Snapshot()))
	})
}

func render(eff Effective) ConfigResponse {
	out := ConfigResponse{Sections: make(map[string]map[string]ValueDTO, len(eff))}
	for section, keys := range eff {
		dto := make(map[string]ValueDTO, len(keys))
		for key, v := range keys {
			dto[key] = ValueDTO{Value: jsonValue(v.Value), Source: v.Source}
		}
		out.Sections[section] = dto
	}
	return out
}

// jsonValue renders a typed value for JSON: durations as strings,
// everything else as-is.
func jsonValue(v any) any {
	if d, ok := v.(time.Duration); ok {
		return d.String()
	}
	return v
}

// SectionNames returns the sorted section names in an effective config —
// a small helper for callers that want a stable listing.
func SectionNames(eff Effective) []string {
	out := make([]string, 0, len(eff))
	for s := range eff {
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}
