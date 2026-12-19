// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package cartridges

import (
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"

	"github.com/labstack/echo/v4"
)

// CartridgeListItem is one entry in GET /cartridges.
type CartridgeListItem struct {
	Ref
	WorkflowCount int `json:"workflow_count"`
	PolicyCount   int `json:"policy_count"`
}

// CartridgeDetail is the response of GET /cartridges/{id}.
type CartridgeDetail struct {
	Ref
	Root          string `json:"root"`
	WorkflowCount int    `json:"workflow_count"`
	PolicyCount   int    `json:"policy_count"`
}

// WorkflowFileItem is one entry in GET /cartridges/{id}/workflows.
type WorkflowFileItem struct {
	File string `json:"file"`
	Path string `json:"path"`
}

// RegisterRoutes mounts the cartridges read-only HTTP surface on g.
func RegisterRoutes(g *echo.Group, provider Provider) {
	g.GET("/cartridges", listHandler(provider))
	g.GET("/cartridges/:id", detailHandler(provider))
	g.GET("/cartridges/:id/policies", listPoliciesHandler(provider))
	g.GET("/cartridges/:id/workflows", listWorkflowsHandler(provider))
	g.GET("/cartridges/:id/app", appHandler(provider))
	g.GET("/products/:product/settings", productSettingsHandler(provider))
}

func listHandler(p Provider) echo.HandlerFunc {
	return func(c echo.Context) error {
		refs, err := p.List()
		if err != nil {
			return c.JSON(http.StatusInternalServerError, errorBody(err))
		}
		out := make([]CartridgeListItem, 0, len(refs))
		for _, ref := range refs {
			pipes, _ := p.Workflows(ref)
			pols, _ := p.Policies(ref)
			out = append(out, CartridgeListItem{
				Ref:           ref,
				WorkflowCount: len(pipes),
				PolicyCount:   len(pols),
			})
		}
		return c.JSON(http.StatusOK, out)
	}
}

func detailHandler(p Provider) echo.HandlerFunc {
	return func(c echo.Context) error {
		refs, err := p.List()
		if err != nil {
			return c.JSON(http.StatusInternalServerError, errorBody(err))
		}
		id := c.Param("id")
		at := slices.IndexFunc(refs, func(r Ref) bool { return r.ID == id })
		if at < 0 {
			return c.JSON(http.StatusNotFound, errorBody(fmt.Errorf("%w: %q", ErrNotFound, id)))
		}
		ref := refs[at]
		root, err := p.Materialize(ref)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, errorBody(err))
		}
		pipes, _ := p.Workflows(ref)
		pols, _ := p.Policies(ref)
		return c.JSON(http.StatusOK, CartridgeDetail{
			Ref:           ref,
			Root:          root,
			WorkflowCount: len(pipes),
			PolicyCount:   len(pols),
		})
	}
}

func listPoliciesHandler(p Provider) echo.HandlerFunc {
	return func(c echo.Context) error {
		ref := Ref{ID: c.Param("id")}
		pols, err := p.Policies(ref)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				return c.JSON(http.StatusNotFound, errorBody(err))
			}
			return c.JSON(http.StatusInternalServerError, errorBody(err))
		}
		out := make([]Manifest, 0, len(pols))
		for _, m := range pols {
			out = append(out, m)
		}
		return c.JSON(http.StatusOK, out)
	}
}

func listWorkflowsHandler(p Provider) echo.HandlerFunc {
	return func(c echo.Context) error {
		ref := Ref{ID: c.Param("id")}
		paths, err := p.Workflows(ref)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				return c.JSON(http.StatusNotFound, errorBody(err))
			}
			return c.JSON(http.StatusInternalServerError, errorBody(err))
		}
		out := make([]WorkflowFileItem, 0, len(paths))
		for _, p := range paths {
			out = append(out, WorkflowFileItem{
				File: filepath.Base(p),
				Path: p,
			})
		}
		return c.JSON(http.StatusOK, out)
	}
}

func appHandler(p Provider) echo.HandlerFunc {
	return func(c echo.Context) error {
		app, err := p.App(Ref{ID: c.Param("id")})
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				return c.JSON(http.StatusNotFound, errorBody(err))
			}
			return c.JSON(http.StatusInternalServerError, errorBody(err))
		}
		if app == nil {
			return c.JSON(http.StatusNotFound, errorBody(errors.New("the cartridge does not say how an application's accounts are made")))
		}
		return c.JSON(http.StatusOK, app)
	}
}

func errorBody(err error) map[string]string {
	return map[string]string{"detail": err.Error()}
}
