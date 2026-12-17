// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Package incidents keeps incidents: something wrong that a person or a
// workflow opened in a product, with the objects it touches, put to a team
// and a person and moved from stage to stage.
//
// They are kept by the backplane itself, moving by a stage graph it keeps
// in versions, or by an outside system (platform/itsm). Of an outside
// system's, the backplane keeps copies of those opened through it: reads
// are of the copies, a change is written there only after the incident is
// read afresh, and Sync brings the copies up to what the system has. The
// objects an incident touches are the backplane's alone, never sent.
//
// Service is the only writer and the only emitter of incident events.
package incidents
