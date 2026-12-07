// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Package estate is the inventory_normalize.estate orchestrator action.
// A pipeline fires it on a schedule; each time it reads the connector
// tasks that ended since the reading before, in the order they ended,
// and lands the reports of every collect and sweep among them in the
// estate (internal/inventory/estate).
//
// A collect reports objects. A sweep reports the devices it found on a
// range; each lands as a network device known by what it answered with,
// in a report that is not complete — a range is not all there is.
//
// A task is landed once: one whose reports were taken in, or could not
// be read, is passed by. Other operations bring no objects.
package estate
