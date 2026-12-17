// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Package workflows runs processes written as files.
//
// A workflow is a YAML file of a cartridge (<cartridge>/workflows/*.yaml):
// steps, each calling one action, and the ways between them in `next`. It
// is started by a person, by a schedule or by an event.
//
// The backplane decides which step is next and keeps all there is to know
// of a run. Whoever carries a step out only does it and answers: the
// platform's worker its own actions, a product those it declared — it asks
// for work over HTTP, so the backplane never calls a product.
//
// Every change of a run is made in one transaction that holds the run's
// row: two answers at once are taken one after the other, whichever
// process took them. The end of a run is put down to be told in that
// transaction too, so it is told once the broker is there.
//
//   - definition.go, templates.go, schedule.go — the file and what it means
//   - catalog.go — the files of the cartridges, read again when they change
//   - service.go — starting a run, moving it on, ending it
//   - steps.go — handing steps out and taking their answers
//   - beat.go — schedules, steps whose time is up, steps gone silent
//   - listen.go — events off the broker
//   - worker.go — the platform's own worker
package workflows
