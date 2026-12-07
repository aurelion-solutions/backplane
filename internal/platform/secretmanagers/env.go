// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package secretmanagers

import (
	"errors"
	"os"
)

// FromEnv opens the secret store the environment names: the provider in
// AURELION_SECRET_PROVIDER and, for the file provider, the path in
// AURELION_SECRETS_FILE. Nothing is assumed: a variable that is not set
// is an error naming it.
func FromEnv() (FullManager, error) {
	name := os.Getenv("AURELION_SECRET_PROVIDER")
	if name == "" {
		return nil, errors.New("AURELION_SECRET_PROVIDER is not set; nothing says where secrets come from. See .env.example")
	}
	f := NewFactory()
	RegisterFile(f, os.Getenv("AURELION_SECRETS_FILE"))
	RegisterVault(f)
	RegisterOpenBao(f)
	RegisterAkeyless(f)
	RegisterConjur(f)
	return f.Get(name)
}
