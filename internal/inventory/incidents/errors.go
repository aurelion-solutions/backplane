// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package incidents

import (
	"errors"
	"fmt"
)

// The kinds of Error.
var (
	// ErrNotFound: there is no such incident, or stage graph.
	ErrNotFound = errors.New("incidents: not found")
	// ErrInvalid: what was sent does not hold.
	ErrInvalid = errors.New("incidents: invalid")
	// ErrNotTaken: it cannot be put to this person or team.
	ErrNotTaken = errors.New("incidents: cannot be put to them")
	// ErrNoWay: its stage does not lead there, or the way asks for more.
	ErrNoWay = errors.New("incidents: no such way")
	// ErrChangedThere: the outside system has another text by now.
	ErrChangedThere = errors.New("incidents: changed in the outside system")
)

// Error is why something was not done, told to the person who asked.
type Error struct {
	Kind error
	Said string
}

func (e *Error) Error() string { return e.Said }

func (e *Error) Unwrap() error { return e.Kind }

func fault(kind error, format string, args ...any) error {
	return &Error{Kind: kind, Said: fmt.Sprintf(format, args...)}
}

func noIncident(number string) error { return fault(ErrNotFound, "there is no incident %s", number) }
