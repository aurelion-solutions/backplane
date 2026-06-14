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

func writeClient(t *testing.T, dir, file, body string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, file), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestFilesystemProvider_Clients_Happy(t *testing.T) {
	root := t.TempDir()
	clientsDir := filepath.Join(root, "glyph", clientsSubdir)
	writeClient(t, clientsDir, "spa.yaml", `
client_id: glyph-spa
name: Demo SPA
type: public
grant_types: [authorization_code]
scopes: [openid, profile]
redirect_uris: [http://localhost:3004/callback]
`)
	writeClient(t, clientsDir, ".hidden.yaml", "client_id: ignored\n")
	writeClient(t, clientsDir, "notes.txt", "not yaml\n")

	p := NewFilesystemProvider(root)
	got, err := p.Clients(Ref{ID: "glyph"})
	if err != nil {
		t.Fatalf("Clients: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d clients, want 1 (hidden + non-yaml ignored)", len(got))
	}
	c, ok := got["glyph-spa"]
	if !ok {
		t.Fatal("glyph-spa missing")
	}
	if c.Type != "public" || len(c.GrantTypes) != 1 || c.RedirectURIs[0] != "http://localhost:3004/callback" {
		t.Fatalf("bad manifest: %+v", c)
	}
}

func TestFilesystemProvider_Clients_NoDir(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := NewFilesystemProvider(root).Clients(Ref{ID: "empty"})
	if err != nil {
		t.Fatalf("Clients: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("got %d, want 0 for a bundle with no clients/ dir", len(got))
	}
}

func TestFilesystemProvider_Clients_MissingID(t *testing.T) {
	root := t.TempDir()
	writeClient(t, filepath.Join(root, "glyph", clientsSubdir), "bad.yaml", "name: no id here\n")
	_, err := NewFilesystemProvider(root).Clients(Ref{ID: "glyph"})
	if !errors.Is(err, ErrInvalidClient) {
		t.Fatalf("err = %v, want ErrInvalidClient", err)
	}
}
