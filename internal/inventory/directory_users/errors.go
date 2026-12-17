// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package directory_users

import "errors"

var (
	// ErrNotFound is returned when no user matches.
	ErrNotFound = errors.New("directory_users: user not found")
	// ErrNameTaken is returned when a username or email already signs
	// somebody else in.
	ErrNameTaken = errors.New("directory_users: the username or email is already somebody's")
	// ErrInvalid is returned when a field is malformed.
	ErrInvalid = errors.New("directory_users: invalid")
	// ErrUnknownClient is returned when a role is given in a product that
	// is not registered.
	ErrUnknownClient = errors.New("directory_users: no such product")
	// ErrUnknownRole is returned when the product does not declare the role.
	ErrUnknownRole = errors.New("directory_users: the product has no such role")
)
