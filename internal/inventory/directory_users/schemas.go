// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package directory_users

import (
	"fmt"
	"net/mail"
	"strings"
	"time"

	"github.com/google/uuid"
)

// A password is 8 to 72 bytes: bcrypt reads no further than 72.
const (
	minPassword = 8
	maxPassword = 72
	maxName     = 255
)

// Filter narrows List. The zero value is everyone.
type Filter struct {
	// Query is a part of a username, email or display name, any case.
	Query string
	// TeamID keeps the members of one team.
	TeamID uuid.UUID
	// ClientID keeps those who have a role in one product.
	ClientID string
	// Status keeps one status.
	Status string
	// NotSuspended leaves out those kept out of every product.
	NotSuspended bool
	Limit        int
	Offset       int
}

// CreatePayload is the POST /directory-users body. Username defaults to
// the email. With no password the person is invited: they get in by a
// sign-in link and may set a password then.
type CreatePayload struct {
	Username    string `json:"username"`
	Email       string `json:"email"`
	DisplayName string `json:"display_name"`
	Password    string `json:"password"`
	// Roles is the person's role in each product: client id → role.
	Roles map[string]string `json:"roles"`
}

// PatchPayload is the PATCH /directory-users/{id} body; an absent field
// stays as it is.
type PatchPayload struct {
	Email       *string `json:"email"`
	DisplayName *string `json:"display_name"`
	Password    *string `json:"password"`
	// Suspended keeps the person out of every product.
	Suspended *bool `json:"suspended"`
}

// RolePayload is the PUT /directory-users/{id}/roles/{client_id} body.
type RolePayload struct {
	Role string `json:"role"`
}

// UserView is a DirectoryUser as the API tells it: everything but the
// password hash.
type UserView struct {
	ID          uuid.UUID         `json:"id"`
	Username    string            `json:"username"`
	Email       string            `json:"email,omitempty"`
	DisplayName string            `json:"display_name,omitempty"`
	Status      string            `json:"status"`
	Roles       map[string]string `json:"roles"`
	CreatedAt   time.Time         `json:"created_at"`
	SignedInAt  *time.Time        `json:"signed_in_at"`
}

// ListResponse is the GET /directory-users envelope.
type ListResponse struct {
	Items  []UserView `json:"items"`
	Total  int        `json:"total"`
	Limit  int        `json:"limit"`
	Offset int        `json:"offset"`
}

func cleanEmail(raw string) (string, error) {
	email := strings.ToLower(strings.TrimSpace(raw))
	// ParseAddress also takes «Name <a@b>»; only the bare address is one here.
	if a, err := mail.ParseAddress(email); err != nil || a.Address != email || len(email) > maxName {
		return "", fmt.Errorf("%w: %q is not an email address", ErrInvalid, raw)
	}
	return email, nil
}

func cleanDisplayName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if len(name) > maxName {
		return "", fmt.Errorf("%w: display_name is at most %d bytes", ErrInvalid, maxName)
	}
	return name, nil
}

func cleanUsername(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" || len(name) > maxName || strings.ContainsAny(name, " \t\r\n") {
		return "", fmt.Errorf("%w: username is 1 to %d bytes with no spaces", ErrInvalid, maxName)
	}
	return name, nil
}

func checkPassword(p string) error {
	if len(p) < minPassword || len(p) > maxPassword {
		return fmt.Errorf("%w: a password is %d to %d bytes", ErrInvalid, minPassword, maxPassword)
	}
	return nil
}
