// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package estate

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
)

// RegisterRoutes mounts /estate under g; linked says which objects a
// system is made of.
func RegisterRoutes(g *echo.Group, svc *Service, linked Linked) {
	g.GET("/estate/discovered", discoveredHandler(svc, linked))
	g.GET("/estate/changes", changesHandler(svc))
	g.GET("/estate/landings", landingsHandler(svc))
	g.GET("/estate/sightings", sightingsHandler(svc))
	g.PUT("/estate/sites", giveHandler(svc))
	g.POST("/estate/sites/rename", renameSiteHandler(svc))
}

func bad(c echo.Context, detail string) error {
	return c.JSON(http.StatusBadRequest, map[string]string{"detail": detail})
}

func failed(c echo.Context, err error) error {
	return c.JSON(http.StatusInternalServerError, map[string]string{"detail": err.Error()})
}

// paged reads where a read begins or goes on, and how much of it is
// asked for; a detail when the query says neither rightly.
func paged(c echo.Context, page, most int) (since *int64, after string, limit int, detail string) {
	rawSince, after := c.QueryParam("since"), c.QueryParam("after")
	if rawSince != "" && after != "" {
		return nil, "", 0, "since begins a read and after goes on with one: give one of them"
	}
	if rawSince != "" {
		n, err := strconv.ParseInt(rawSince, 10, 64)
		if err != nil || n < 0 {
			return nil, "", 0, "since is a whole number of seconds since 1970-01-01 UTC"
		}
		since = &n
	}
	limit = page
	if raw := c.QueryParam("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > most {
			return nil, "", 0, "limit is 1 to " + strconv.Itoa(most)
		}
		limit = n
	}
	return since, after, limit, ""
}

func changesHandler(svc *Service) echo.HandlerFunc {
	return func(c echo.Context) error {
		since, after, limit, detail := paged(c, FeedPage, FeedPageMost)
		if detail != "" {
			return bad(c, detail)
		}
		changes, next, err := svc.Changes(c.Request().Context(), since, after, limit)
		if errors.Is(err, ErrBadCursor) {
			return bad(c, "after is not a page this gave")
		}
		if err != nil {
			return failed(c, err)
		}
		out := ChangesWire{Changes: changes}
		if next != "" {
			out.Next = &next
		}
		return c.JSON(http.StatusOK, out)
	}
}

func sightingsHandler(svc *Service) echo.HandlerFunc {
	return func(c echo.Context) error {
		since, after, limit, detail := paged(c, SightingsPage, SightingsPageMost)
		if detail != "" {
			return bad(c, detail)
		}
		seen, next, err := svc.Sightings(c.Request().Context(), since, after, limit)
		if errors.Is(err, ErrBadCursor) {
			return bad(c, "after is not a page this gave")
		}
		if err != nil {
			return failed(c, err)
		}
		out := SightingsWire{Sightings: seen}
		if next != "" {
			out.Next = &next
		}
		return c.JSON(http.StatusOK, out)
	}
}

// The most tasks one read of the landings may name.
const landingsMost = 200

func landingsHandler(svc *Service) echo.HandlerFunc {
	return func(c echo.Context) error {
		raw := c.QueryParams()["task"]
		if len(raw) == 0 || len(raw) > landingsMost {
			return bad(c, "task names the tasks, 1 to "+strconv.Itoa(landingsMost))
		}
		tasks := make([]uuid.UUID, 0, len(raw))
		for _, r := range raw {
			id, err := uuid.Parse(r)
			if err != nil {
				return bad(c, "task is a task's id")
			}
			tasks = append(tasks, id)
		}
		landed, err := svc.Landings(c.Request().Context(), tasks)
		if err != nil {
			return failed(c, err)
		}
		out := LandingsWire{Landings: make([]LandingWire, 0, len(landed))}
		for _, l := range landed {
			out.Landings = append(out.Landings, newLandingWire(l))
		}
		return c.JSON(http.StatusOK, out)
	}
}

func giveHandler(svc *Service) echo.HandlerFunc {
	return func(c echo.Context) error {
		var req GiveRequest
		if err := c.Bind(&req); err != nil || len(req.IDs) == 0 {
			return bad(c, "ids are the objects to give the site to")
		}
		given, err := svc.Give(c.Request().Context(), req.IDs, req.Site, req.By)
		if errors.Is(err, ErrBadSite) {
			return bad(c, "site is a name, or null to take it back")
		}
		if err != nil {
			return failed(c, err)
		}
		return c.JSON(http.StatusOK, GivenWire{Given: given})
	}
}

func renameSiteHandler(svc *Service) echo.HandlerFunc {
	return func(c echo.Context) error {
		var req RenameSiteRequest
		if err := c.Bind(&req); err != nil {
			return bad(c, "from and to are the site's names")
		}
		err := svc.RenameSite(c.Request().Context(), req.From, req.To)
		if errors.Is(err, ErrBadSite) {
			return bad(c, "from and to are the site's names")
		}
		if err != nil {
			return failed(c, err)
		}
		return c.NoContent(http.StatusNoContent)
	}
}

func discoveredHandler(svc *Service, linked Linked) echo.HandlerFunc {
	return func(c echo.Context) error {
		found, err := svc.Discovered(c.Request().Context(), linked)
		if err != nil {
			return failed(c, err)
		}
		return c.JSON(http.StatusOK, DiscoveredListWire{Discovered: found})
	}
}
