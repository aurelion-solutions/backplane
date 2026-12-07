// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package secretmanagers

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestFromEnvRefusesToGuessTheProvider(t *testing.T) {
	t.Setenv("AURELION_SECRET_PROVIDER", "")
	t.Setenv("AURELION_SECRETS_FILE", "")
	if _, err := FromEnv(); err == nil || !strings.Contains(err.Error(), "AURELION_SECRET_PROVIDER is not set") {
		t.Fatalf("err = %v, want AURELION_SECRET_PROVIDER is not set", err)
	}
}

func TestFromEnvRefusesTheFileProviderWithoutAPath(t *testing.T) {
	t.Setenv("AURELION_SECRET_PROVIDER", "file")
	t.Setenv("AURELION_SECRETS_FILE", "")
	if _, err := FromEnv(); err == nil || !strings.Contains(err.Error(), "AURELION_SECRETS_FILE is not set") {
		t.Fatalf("err = %v, want AURELION_SECRETS_FILE is not set", err)
	}
}

func TestFromEnvOpensTheFileTheEnvironmentNames(t *testing.T) {
	t.Setenv("AURELION_SECRET_PROVIDER", "file")
	t.Setenv("AURELION_SECRETS_FILE", filepath.Join(t.TempDir(), "secrets.json"))
	if _, err := FromEnv(); err != nil {
		t.Fatalf("FromEnv: %v", err)
	}
}
