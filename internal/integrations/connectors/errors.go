// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package connectors

import "errors"

// ErrInstanceNotFound is returned when no connector is registered under
// the requested name.
var ErrInstanceNotFound = errors.New("connectors: instance not found")

// ErrNoMatchingInstance is returned when a task has no connector to go
// to: none that carries every required tag, announces the operation
// and is online. What wraps it says which of these failed.
var ErrNoMatchingInstance = errors.New("connectors: no connector to send to")

// ErrInvalidTags is returned for tags a connector cannot be given: too
// many of them, or one that is too long.
var ErrInvalidTags = errors.New("connectors: invalid tags")

// ErrInvalidName is returned when a connector is registered under a name
// that cannot be one: lower-case letters, digits, dots and dashes only.
var ErrInvalidName = errors.New("connectors: name must be lower-case letters, digits, dots and dashes")

// ErrHeartbeatRefused is returned for a heartbeat the registry must not
// act on: from a name nobody registered, signed with another key,
// announcing other keys than the registered ones, or not a heartbeat.
var ErrHeartbeatRefused = errors.New("connectors: heartbeat refused")
