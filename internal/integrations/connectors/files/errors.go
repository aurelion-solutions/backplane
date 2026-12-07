// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package files

import "errors"

// ErrRefused is returned for a files message that must not be kept:
// not an envelope, from a name nobody registered, signed with another
// key, or not a files message.
var ErrRefused = errors.New("files: message refused")
