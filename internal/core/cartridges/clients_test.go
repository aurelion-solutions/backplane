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
	dir := filepath.Join(root, "shared", "products", "glyph")
	writeClient(t, dir, "client.yaml", "client_id: glyph-admin\n")
	writeClient(t, dir, "spa.client.yaml", `
client_id: glyph-spa
name: Demo SPA
type: public
grant_types: [authorization_code]
scopes: [openid, profile]
redirect_uris: [http://localhost:3004/callback]
`)
	writeClient(t, dir, ".old.client.yaml", "client_id: ignored\n")
	writeClient(t, dir, "manifest.yaml", "id: glyph\n")

	p := NewFilesystemProvider(root)
	got, err := p.Clients(Ref{ID: "products.glyph"})
	if err != nil {
		t.Fatalf("Clients: %v", err)
	}
	if _, ok := got["glyph-admin"]; len(got) != 2 || !ok {
		t.Fatalf("got %v, want glyph-admin and glyph-spa alone", got)
	}
	c, ok := got["glyph-spa"]
	if !ok {
		t.Fatal("glyph-spa missing")
	}
	if c.Type != "public" || len(c.GrantTypes) != 1 || c.RedirectURIs[0] != "http://localhost:3004/callback" {
		t.Fatalf("bad manifest: %+v", c)
	}
}

func TestFilesystemProvider_Clients_MissingID(t *testing.T) {
	root := t.TempDir()
	writeClient(t, filepath.Join(root, "shared", "products", "glyph"), "client.yaml", "name: no id here\n")
	_, err := NewFilesystemProvider(root).Clients(Ref{ID: "products.glyph"})
	if !errors.Is(err, ErrInvalidClient) {
		t.Fatalf("err = %v, want ErrInvalidClient", err)
	}
}
