// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package noop

import "github.com/aurelion-solutions/backplane/internal/core/workflows/registry"

// Register wires the noop actions into r. cmd/worker calls it at startup.
//
// echo, sleep, constant and fail are repeatable: done twice they leave
// what doing them once would. emit is not: every dispatch publishes a
// fresh envelope with a new event_id.
func Register(r *registry.Registry) {
	registry.MustRegister[EchoArgs, EchoResult](r, "noop", "echo", true, echo)
	registry.MustRegister[SleepArgs, SleepResult](r, "noop", "sleep", true, sleep)
	registry.MustRegister[FailArgs, FailResult](r, "noop", "fail", true, failAction)
	registry.MustRegister[ConstantArgs, ConstantResult](r, "noop", "constant", true, constant)
	registry.MustRegister[EmitArgs, EmitResult](r, "noop", "emit", false, emit)
}
