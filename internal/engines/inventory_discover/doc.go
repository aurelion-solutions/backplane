// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Package inventory_discover asks a connector to run a discover
// operation on an application and tracks the run.
//
// The engine creates a DiscoverRun row, sends a signed task for the
// application through the connector tasks slice — which chooses the
// connector by the application's tags — without waiting for its
// result, and is told later where the task got (Service.Advance):
// taken → running, a result ok → completed, any other result → failed.
// A run the connector is silent about is marked timed_out by a sweep.
//
// What this engine is NOT:
//   - it does not read or parse the connector's report — the raw
//     report is kept by the tasks slice,
//   - it does not write to the lake,
//
// The correlation_id stamped on the DiscoverRun is the task's, so the
// run's task and its results are found by it.
package inventory_discover
