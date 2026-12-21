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
	// ErrNotStanding is returned when the system is not in the environment.
	ErrNotStanding = errors.New("environments: the system is not in this environment")
	// ErrSystemHasModules is returned when an instance of a module of the
	// system stands in the environment: it goes first.
	ErrSystemHasModules = errors.New("environments: an instance of a module of the system is in this environment")
	// ErrModuleNotFound is returned when no module matches.
	ErrModuleNotFound = errors.New("environments: module not found")
	// ErrModuleNameTaken is returned when another module of the system has
	// the name, its case aside.
	ErrModuleNameTaken = errors.New("environments: the system has another module of this name")
	// ErrModuleHasInstances is returned when an instance of the module
	// stands somewhere: it goes first.
	ErrModuleHasInstances = errors.New("environments: an instance of the module stands in an environment")
	// ErrNotPlaced is returned for a resource of a system that does not
	// stand in its environment, or of an instance that is not of that
	// system there.
	ErrNotPlaced = errors.New("environments: a resource names a system not in its environment, or an instance not of it there")
	// ErrInvalid is returned when a field is malformed.
	ErrInvalid = errors.New("environments: invalid")
)
