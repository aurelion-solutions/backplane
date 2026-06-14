// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package sign_in_attempts

import (
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// Outcome values.
const (
	OutcomeSuccess = "success"
	OutcomeFailed  = "failed"
)

// SignInAttempt is one recorded authentication attempt.
//
// Username is whatever the client submitted — it may name no real user
// (a failed attempt against a guessed account); that is recorded as-is,
// since spotting those is the point. Method is the factor used
// ("password" today). No credential material is ever stored here.
type SignInAttempt struct {
	bun.BaseModel `bun:"table:sign_in_attempts,alias:sia"`

	ID        uuid.UUID `bun:"id,pk,type:uuid"`
	TenantID  uuid.UUID `bun:"tenant_id,type:uuid,notnull"`
	Username  string    `bun:"username,notnull"`
	Method    string    `bun:"method,notnull"`
	Outcome   string    `bun:"outcome,notnull"`
	IP        string    `bun:"ip,nullzero"`
	UserAgent string    `bun:"user_agent,nullzero"`
	At        time.Time `bun:"at,notnull"`
}
