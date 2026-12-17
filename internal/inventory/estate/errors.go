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
	// ErrBadLabels is a change of labels that says nothing, or names a
	// key or a value no label may have.
	ErrBadLabels = errors.New("estate: not a change of labels")
	// ErrBadExpected is an expected object that does not say what it is.
	ErrBadExpected = errors.New("estate: not an expected object")
	// ErrExpectedElsewhere is an id another product expects an object under.
	ErrExpectedElsewhere = errors.New("estate: another product expects it")
	// ErrNotFound is an object the estate holds none of.
	ErrNotFound = errors.New("estate: no such object")
)
