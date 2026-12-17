// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package workflows

import "errors"

var (
	// ErrNotFound: there is no such workflow, run or step.
	ErrNotFound = errors.New("not found")
	// ErrBadFile: the file is not a workflow.
	ErrBadFile = errors.New("not a workflow")
	// ErrUnfit: what was given does not fit — the args of a run, an
	// action's declaration.
	ErrUnfit = errors.New("does not fit")
	// ErrBroken: the workflow's file cannot be run as it is.
	ErrBroken = errors.New("the workflow cannot be run")
	// ErrStale: the step is not the caller's any more — it is over, it was
	// handed out again, or it never was.
	ErrStale = errors.New("the step is not yours any more")
	// ErrOver: the run, or the step, is over already.
	ErrOver = errors.New("it is over already")
	// ErrForbidden: the action or the event is another's.
	ErrForbidden = errors.New("not yours")
	// errStarted: the event has started a run of this workflow already.
	errStarted = errors.New("started already")
)
