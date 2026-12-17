// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package teams

import "errors"

var (
	// ErrNotFound is returned when no team matches.
	ErrNotFound = errors.New("teams: team not found")
	// ErrNameTaken is returned when another team has the name, its case aside.
	ErrNameTaken = errors.New("teams: another team has this name")
	// ErrInvalid is returned when a field is malformed.
	ErrInvalid = errors.New("teams: invalid")
	// ErrUnknownMember is returned when a member is not a person of the
	// directory.
	ErrUnknownMember = errors.New("teams: no such person")
)
