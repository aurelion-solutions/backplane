// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package inventory_discover

const (
	EventActorComponent = "engines.inventory_discover"

	// Lifecycle events this engine emits.
	EventRunDispatched = "inventory.discover.run_dispatched"
	EventRunCompleted  = "inventory.discover.run_completed"
	EventRunFailed     = "inventory.discover.run_failed"
	EventRunTimedOut   = "inventory.discover.run_timed_out"
)
