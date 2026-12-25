// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package config

import (
	"fmt"

	"github.com/aurelion-solutions/backplane/internal/platform/secretmanagers"
)

// DefaultWorker is the entry of Workers a worker takes when it is started
// with no name.
const DefaultWorker = "default"

const defaultWorkerSlots = 4

// Workers are the kinds of worker (cmd/worker), each by its name: one is
// started as `worker <name>`.
type Workers map[string]Worker

// Worker is one kind of worker.
type Worker struct {
	// Slots is how many steps it carries out at once.
	Slots int `json:"slots"`
	// Tags are the labels it wears: a step that asks for one goes only to
	// a worker that has it.
	Tags []string `json:"tags"`
}

// Named is the worker of that name. The default one needs no entry.
func (w Workers) Named(name string) (Worker, error) {
	worker, ok := w[name]
	if !ok && name != DefaultWorker {
		return Worker{}, fmt.Errorf("config: no worker %q in the section workers", name)
	}
	if worker.Slots == 0 {
		worker.Slots = defaultWorkerSlots
	}
	if worker.Slots < 0 {
		return Worker{}, fmt.Errorf("config: workers.%s.slots is %d", name, worker.Slots)
	}
	return worker, nil
}

func loadWorkers(sm secretmanagers.Manager) (Workers, error) {
	w := Workers{}
	if err := decodeOptional(sm, "workers", &w); err != nil {
		return nil, err
	}
	return w, nil
}
