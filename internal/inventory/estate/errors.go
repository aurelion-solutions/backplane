// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package estate

import "errors"

var (
	// ErrBadReport is a report that cannot be landed: it names no
	// source, or holds an object or a relation of a kind nobody knows.
	ErrBadReport = errors.New("estate: not a report of objects")
	// ErrBadCursor is a page asked for that no read gave.
	ErrBadCursor = errors.New("estate: not a page this gave")
	// ErrBadSite is a site with no name.
	ErrBadSite = errors.New("estate: a site has a name")
	// ErrNotFound is an object the estate holds none of.
	ErrNotFound = errors.New("estate: no such object")
)
