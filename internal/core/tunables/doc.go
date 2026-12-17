// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Package tunables is the platform's runtime-tunable config plane.
//
// It is the third config plane, distinct from the other two:
//
//   - core/config.Settings — immutable bootstrap/infra config, built once
//     per process from the secret manager; changing it means a restart.
//   - core/policies, core/workflows — declarative *rules* and processes
//     read from cartridges and hot-reloaded.
//   - tunables (this package) — declarative *settings*: session timeouts,
//     remember-me, browser-binding mode, token TTLs. Operator-tunable,
//     hot-reloaded, but still git-sourced (IaC/CaC).
//
// Design (ADR-011):
//
//   - A cartridge contributes a config.yaml fragment, namespaced by
//     engine/domain section ("session:", "oauth:"), never by product.
//   - Each engine registers the schema (known keys, types, defaults) for
//     its own section into a Registry. Central mechanism, decentralised
//     schemas — no god-schema.
//   - Resolution layers code defaults under cartridge fragments. A
//     fragment overriding a default is normal. Two cartridges setting the
//     same key to DIFFERENT values is a fail-closed error naming both
//     cartridges, the key, and the two values — no "last writer wins".
//   - The effective config is provenance-bearing: every key carries
//     {value, source} so an operator can answer "why is my timeout 45m,
//     and which cartridge set it".
//   - Config is read-only at runtime. The mechanism is delivered through
//     a Service whose Snapshot the read-only HTTP surface renders. There
//     is no mutation endpoint — by design.
//
// The package interprets nothing about what a section means; it only
// knows kinds (duration/bool/int/string), defaults, precedence, and
// provenance. Engines own meaning.
package tunables
