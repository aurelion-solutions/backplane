// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package environments

import (
	"fmt"
	"strings"
)

const maxName = 64

// NamePayload is the body of every request that names an environment or a
// system.
type NamePayload struct {
	Name string `json:"name"`
}

// ListResponse is the GET /environments envelope: every environment there is.
type ListResponse struct {
	Items []*Environment `json:"items"`
}

// ResourcesPayload is the body of PUT /resources: every resource there
// is, an empty list for none.
type ResourcesPayload struct {
	Resources []Resource `json:"resources"`
}

// ResourcesResponse is the GET /resources envelope.
type ResourcesResponse struct {
	Items []Resource `json:"items"`
}

const maxObjectID = 512

func cleanName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" || len([]rune(name)) > maxName {
		return "", fmt.Errorf("%w: name is 1 to %d characters", ErrInvalid, maxName)
	}
	return name, nil
}
