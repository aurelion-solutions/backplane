// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Package estate keeps what connectors found: the objects of the
// infrastructure and the relations between them.
//
// A connector's report is landed here (Service.Land): its objects as
// they are now, the relations it brought, a machine's packages. An
// object two connectors report is one object; a machine cloned with
// another's machine-id is a machine of its own; a relation to an object
// no report has brought yet waits for it. A complete report is all its
// source has: what it brought before and brings no more is forgotten,
// and an object no source sees any more is gone — kept, and marked so.
//
// Where an object is, no report says: a person gives a site to the
// lowest thing seen of a column, and what stands on it is there too.
//
// A product says what it expects to be there and no report has brought
// (Service.Expect): a VM of a plan. It waits beside the estate, may be
// labelled and given a site, and once a report brings one of its name it
// is let go and what it was given passes on.
//
// People and products put labels on objects (Service.Relabel); every
// product sees them all.
//
// Products read the estate as a feed of what changed (Service.Changes):
// each object once, as it is now, in the order it last changed.
package estate
