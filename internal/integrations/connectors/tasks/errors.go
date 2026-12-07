// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package tasks

import "errors"

// ErrTaskNotFound is returned when no task has the requested id.
var ErrTaskNotFound = errors.New("tasks: task not found")

// ErrInvalidTask is returned for a task that cannot be sent: not one of
// application, tags and connector named, no operation, an input that
// is not a JSON object, a lifetime the protocol does not allow, or an
// application out of service.
var ErrInvalidTask = errors.New("tasks: invalid task")

// ErrApplicationNotFound is returned for a task for an application
// that is not there.
var ErrApplicationNotFound = errors.New("tasks: application not found")

// ErrAnswerRefused is returned for a message off the results exchange
// that must not be acted on: from a name nobody registered, signed with
// another key, or answering a task that is not that connector's.
var ErrAnswerRefused = errors.New("tasks: answer refused")
