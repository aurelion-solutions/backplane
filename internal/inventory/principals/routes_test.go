// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package principals

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"

	"github.com/aurelion-solutions/backplane/internal/inventory/shared"
)

func TestListNarrowedToOneEmployment(t *testing.T) {
	hers, his := uuid.New(), uuid.New()
	anna := &Principal{ID: uuid.New(), Kind: shared.PrincipalKindEmployment, PrincipalEmploymentID: &hers}
	boris := &Principal{ID: uuid.New(), Kind: shared.PrincipalKindEmployment, PrincipalEmploymentID: &his}
	e := echo.New()
	RegisterRoutes(e.Group(""), NewService(Deps{Repo: &memRepo{rows: map[uuid.UUID]*Principal{anna.ID: anna, boris.ID: boris}}}))

	for asked, want := range map[string][]uuid.UUID{hers.String(): {anna.ID}, uuid.NewString(): {}} {
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/principals?employment_id="+asked, nil))
		var got ListResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("answered %d %s", rec.Code, rec.Body)
		}
		if len(got.Items) != len(want) || got.Total != len(want) || (len(want) == 1 && got.Items[0].ID != want[0]) {
			t.Errorf("employment %s: got %s", asked, rec.Body)
		}
	}
}
