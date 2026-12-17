// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Package noop ships the small actions that belong to the workflows
// themselves rather than to any engine:
//
//	noop.echo     — copies the message arg into the result
//	noop.sleep    — sleeps for the requested duration
//	noop.fail     — raises a deliberate handler error with a supplied
//	                message
//	noop.constant — returns an arbitrary JSON object, useful to stub
//	                a producer step before the real action exists
//	noop.emit     — publishes a domain envelope through
//	                ActionContext.Events; lets a workflow publish
//	                the event another one starts by or waits for
//
// They have no business meaning and never touch a business table.
// emit is the only one with a side effect; the rest are pure.
package noop
