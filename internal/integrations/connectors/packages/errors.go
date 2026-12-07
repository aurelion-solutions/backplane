// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package packages

import "errors"

// ErrPackageNotFound is returned when no package has the requested hash.
var ErrPackageNotFound = errors.New("packages: package not found")

// ErrInvalidPackage is returned for a file that cannot be kept: no
// name, a name that is a path, no content, or more than MaxBytes.
var ErrInvalidPackage = errors.New("packages: invalid package")

// ErrFetchRefused is returned for a fetch that must not be answered:
// from a name nobody registered, signed with another key, sent too long
// ago, or naming no hash.
var ErrFetchRefused = errors.New("packages: fetch refused")
