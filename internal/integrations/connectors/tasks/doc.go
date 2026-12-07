// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Package tasks sends tasks to registered connectors and keeps what
// they answer.
//
// A task is one operation for one connector: signed by the backplane,
// its input sealed for that connector alone, good until it expires. The
// connector says it took the task and then sends its result — in one
// message or cut in parts. Every result is kept as it came: this is the
// archive the products read, and nothing here interprets a report.
package tasks
