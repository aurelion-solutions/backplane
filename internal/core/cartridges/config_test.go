// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package cartridges

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestFilesystem_Config_ParsesFragment(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "shared", "platform")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	yaml := "" +
		"session:\n" +
		"  idle_timeout: 45m\n" +
		"  remember_me: true\n" +
		"oauth:\n" +
		"  access_token_ttl: 1h\n"
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(yaml), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	p := NewFilesystemProvider(root)
	frag, err := p.Config(Ref{ID: "platform"})
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	if frag["session"]["idle_timeout"] != "45m" {
		t.Fatalf("idle_timeout = %v, want 45m", frag["session"]["idle_timeout"])
	}
	if frag["session"]["remember_me"] != true {
		t.Fatalf("remember_me = %v, want true", frag["session"]["remember_me"])
	}
	if frag["oauth"]["access_token_ttl"] != "1h" {
		t.Fatalf("access_token_ttl = %v, want 1h", frag["oauth"]["access_token_ttl"])
	}
}

func TestFilesystem_Config_MissingFileIsEmpty(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "shared", "products", "bare"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	frag, err := NewFilesystemProvider(root).Config(Ref{ID: "products.bare"})
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	if frag == nil || len(frag) != 0 {
		t.Fatalf("missing config.yaml should yield empty non-nil fragment, got %v", frag)
	}
}

func TestFilesystem_Config_InvalidYAML(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "shared", "products", "broken")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	// a scalar where a section map is expected
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("session: 5\n"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	_, err := NewFilesystemProvider(root).Config(Ref{ID: "products.broken"})
	if !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("want ErrInvalidConfig, got %v", err)
	}
}

func TestFilesystem_Config_UnknownCartridge(t *testing.T) {
	_, err := NewFilesystemProvider(t.TempDir()).Config(Ref{ID: "ghost"})
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}
