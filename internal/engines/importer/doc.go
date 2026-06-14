// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Package importer is the migration-tooling engine that ingests another
// product's identity export into Glyph. The replacement wedge for a team
// leaving a competing IdP.
//
// The engine is provider-based: one provider per real source product
// (keycloak today, others later). A provider's only job is to decode that
// product's export into the neutral import Payload (an IR). The engine
// consumes the Payload and lands it across Glyph's inventory — directory
// users and OAuth-client cartridge scaffolding this cut — knowing nothing
// about any source product. Providers are wired at the composition root; the
// engine never imports them, so adding a product means adding a provider, not
// a new engine.
//
// Acquisition is decoupled from ingestion. A provider parses raw bytes; where
// those bytes come from (an export file the operator uploads, or — for a
// product with no export — a separate browser-automation scraper) is the
// caller's concern, never the engine's.
//
// The engine writes the directory through a narrow DirectorySink port and
// client scaffolding through CartridgeWriter / SecretWriter, so it imports
// neither inventory nor bun.
package importer
