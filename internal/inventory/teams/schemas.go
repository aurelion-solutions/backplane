// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package teams

import (
	"fmt"
	"strings"

	"github.com/google/uuid"
)

const maxName = 64

// Payload is the body of POST /teams and PUT /teams/{id}: the whole team,
// its members in place of those it had.
type Payload struct {
	Name    string      `json:"name"`
	Members []uuid.UUID `json:"members"`
}

// ListResponse is the GET /teams envelope: every team there is.
type ListResponse struct {
	Items []*Team `json:"items"`
}

func cleanName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" || len([]rune(name)) > maxName {
		return "", fmt.Errorf("%w: name is 1 to %d characters", ErrInvalid, maxName)
	}
	return name, nil
}
