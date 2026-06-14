// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package auth_session

const (
	// EventActorComponent identifies this engine as the event actor.
	EventActorComponent = "engines.auth_session"

	// EventCreated signals a new browser-bound session was minted by a
	// successful login. Carries: session_id, tenant_id, subject_id,
	// username, remember_me, expires_at.
	EventCreated = "auth.session.created"

	// EventRevoked signals a session was killed (logout / admin revoke).
	// Carries: session_id, tenant_id, subject_id, username.
	EventRevoked = "auth.session.revoked"
)
