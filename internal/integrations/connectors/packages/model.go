// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package packages

import (
	"time"

	"github.com/uptrace/bun"
)

// MaxBytes is the largest file kept: a scanner is near 30 MB.
const MaxBytes = 64 << 20

// PartBytes is how much of a file one message carries: far below a
// broker's limit on a message, base64 and envelope included.
const PartBytes = 1 << 20

// Package is one file kept, without its content. SHA256 is the hash of
// the content in hex: the same file added twice is kept once, under the
// name it came with first.
type Package struct {
	bun.BaseModel `bun:"table:connector_packages,alias:cp"`

	SHA256  string    `bun:"sha256,pk"`
	Name    string    `bun:"name,notnull"`
	Size    int64     `bun:"size,notnull"`
	AddedAt time.Time `bun:"added_at,notnull"`
}
