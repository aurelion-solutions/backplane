// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package packages

import (
	"errors"
	"io"
	"net/http"

	"github.com/labstack/echo/v4"
)

// formOverhead is what a multipart body may weigh beyond its file.
const formOverhead = 1 << 20

// RegisterRoutes mounts /connector-packages under g.
func RegisterRoutes(g *echo.Group, svc *Service) {
	g.POST("/connector-packages", addHandler(svc))
	g.GET("/connector-packages", listHandler(svc))
	g.DELETE("/connector-packages/:sha256", deleteHandler(svc))
}

// addHandler takes a multipart form with one part, "file".
func addHandler(svc *Service) echo.HandlerFunc {
	return func(c echo.Context) error {
		req := c.Request()
		req.Body = http.MaxBytesReader(c.Response(), req.Body, MaxBytes+formOverhead)
		header, err := c.FormFile("file")
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				return c.JSON(http.StatusRequestEntityTooLarge, errorBody(ErrInvalidPackage))
			}
			return c.JSON(http.StatusBadRequest, map[string]string{"detail": "packages: the form needs a file part named file"})
		}
		file, err := header.Open()
		if err != nil {
			return c.JSON(http.StatusBadRequest, errorBody(err))
		}
		defer func() { _ = file.Close() }()
		content, err := io.ReadAll(file)
		if err != nil {
			return c.JSON(http.StatusBadRequest, errorBody(err))
		}
		p, err := svc.Add(req.Context(), header.Filename, content)
		switch {
		case errors.Is(err, ErrInvalidPackage):
			return c.JSON(http.StatusBadRequest, errorBody(err))
		case err != nil:
			return c.JSON(http.StatusInternalServerError, errorBody(err))
		}
		return c.JSON(http.StatusCreated, NewPackageWire(p))
	}
}

func listHandler(svc *Service) echo.HandlerFunc {
	return func(c echo.Context) error {
		found, err := svc.List(c.Request().Context())
		if err != nil {
			return c.JSON(http.StatusInternalServerError, errorBody(err))
		}
		out := make([]PackageWire, 0, len(found))
		for _, p := range found {
			out = append(out, NewPackageWire(p))
		}
		return c.JSON(http.StatusOK, out)
	}
}

func deleteHandler(svc *Service) echo.HandlerFunc {
	return func(c echo.Context) error {
		err := svc.Delete(c.Request().Context(), c.Param("sha256"))
		switch {
		case errors.Is(err, ErrPackageNotFound):
			return c.JSON(http.StatusNotFound, errorBody(err))
		case err != nil:
			return c.JSON(http.StatusInternalServerError, errorBody(err))
		}
		return c.NoContent(http.StatusNoContent)
	}
}

func errorBody(err error) map[string]string {
	return map[string]string{"detail": err.Error()}
}
