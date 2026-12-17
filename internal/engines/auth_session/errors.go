// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package auth_session

import "errors"

var (
	// ErrInvalidSession means the token matches no live session —
	// unknown, or revoked. Indistinguishable on purpose (no oracle for
	// "this token once existed").
	ErrInvalidSession = errors.New("auth_session: invalid session")
	// ErrSessionExpired means the session exists but has crossed its idle
	// or absolute timeout. Separate from ErrInvalidSession so the caller
	// can tell the user "your session timed out" vs "please sign in".
	ErrSessionExpired = errors.New("auth_session: session expired")
	// ErrSubjectRefused — the person may not sign in, whatever they proved:
	// suspended, or gone.
	ErrSubjectRefused = errors.New("auth_session: subject refused")
)
