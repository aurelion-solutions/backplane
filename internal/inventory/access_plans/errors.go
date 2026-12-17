// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package access_plans

import "errors"

var (
	ErrNotFound    = errors.New("access plan not found")
	ErrNotApproved = errors.New("access plan takes access away and no person has approved it")
	ErrSuperseded  = errors.New("a later access plan took this one's place")
	ErrNoApprover  = errors.New("by is required: who approves the plan")
	ErrBadFilter   = errors.New("access plans filter")
)
