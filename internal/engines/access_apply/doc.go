// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Package access_apply carries out plans of access (inventory/access_plans):
// it has the connector of each system make, block, unblock or delete the
// account, and sees for itself that it is done.
//
// A plan that takes access away and that no person approved is refused.
// Before each item it looks whether the item is still wanted and whether
// it is done already, so carrying a plan out again does nothing twice.
package access_apply
