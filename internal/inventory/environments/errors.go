// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package environments

import "errors"

var (
	// ErrNotFound is returned when no environment matches.
	ErrNotFound = errors.New("environments: environment not found")
	// ErrSystemNotFound is returned when no system matches.
	ErrSystemNotFound = errors.New("environments: system not found")
	// ErrNameTaken is returned when another environment has the name, its
	// case aside.
	ErrNameTaken = errors.New("environments: another environment has this name")
	// ErrSystemNameTaken is returned when another system has the name, its
	// case aside.
	ErrSystemNameTaken = errors.New("environments: another system has this name")
	// ErrStandsAlready is returned when the system is in the environment.
	ErrStandsAlready = errors.New("environments: the system is in this environment already")
	// ErrInvalid is returned when a field is malformed.
	ErrInvalid = errors.New("environments: invalid")
)
