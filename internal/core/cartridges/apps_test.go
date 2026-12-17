// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package cartridges

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// validManifest, validAccount and validDescriptor are the canonical
// minimal YAML payloads used by tests. Individual cases substitute
// one of them with a broken variant to assert each validation rule.
const (
	validManifest = `
id: microsoft_ad
name: Microsoft Active Directory
version: 0.1.0
connector: ad
config:
  domain: ~
  ou_active: "OU=Users"
`
	validAccount = `
states: [not_exist, pending, active]
initial_state: not_exist
transitions:
  - { from: not_exist, to: pending }
  - { from: pending,   to: active }
`
	validDescriptor = `
username: userPrincipalName
fields:
  userPrincipalName:
    template: "{{ .Principal.Firstname }}@{{ .Application.Domain }}"
    transforms: [lower]
    on_collision: username_numeric_suffix
  userAccountControl:
    by_state:
      active: 512
      pending: 546
`
)

// writeApp materialises an app cartridge directory under root with
// the three files. Empty body skips the file (lets a test exercise
// "missing file" paths).
func writeApp(t *testing.T, root, id, manifest, account, descriptor string) {
	t.Helper()
	dir := filepath.Join(root, "shared", "apps", id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %q: %v", dir, err)
	}
	write := func(name, body string) {
		if body == "" {
			return
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatalf("write %q: %v", name, err)
		}
	}
	write(appManifestFile, manifest)
	write(appAccountFile, account)
	write(appDescriptorFile, descriptor)
}

func TestFilesystemProvider_App_Happy(t *testing.T) {
	root := t.TempDir()
	writeApp(t, root, "microsoft_ad", validManifest, validAccount, validDescriptor)

	p := NewFilesystemProvider(root)
	app, err := p.App(Ref{ID: "apps.microsoft_ad"})
	if err != nil || app == nil {
		t.Fatalf("App = %v, %v", app, err)
	}
	if app.Manifest.Connector != "ad" {
		t.Fatalf("connector = %q, want ad", app.Manifest.Connector)
	}
	if app.Account.InitialState != "not_exist" {
		t.Fatalf("initial_state = %q, want not_exist", app.Account.InitialState)
	}
	if len(app.Account.Transitions) != 2 {
		t.Fatalf("transitions count = %d, want 2", len(app.Account.Transitions))
	}

	upn, ok := app.Descriptor.Fields["userPrincipalName"]
	if !ok {
		t.Fatalf("missing field userPrincipalName")
	}
	if upn.OnCollision != "username_numeric_suffix" {
		t.Fatalf("on_collision = %q, want username_numeric_suffix", upn.OnCollision)
	}

	uac, ok := app.Descriptor.Fields["userAccountControl"]
	if !ok {
		t.Fatalf("missing field userAccountControl")
	}
	if uac.ByState["active"] != 512 {
		t.Fatalf("uac.by_state[active] = %v, want 512", uac.ByState["active"])
	}

	if app.BasePath == "" || !strings.HasSuffix(app.BasePath, "microsoft_ad") {
		t.Fatalf("BasePath = %q, want suffix microsoft_ad", app.BasePath)
	}
}

// An application may be there only for people to sign in to.
func TestAppIsNilWhenNothingSaysHowAccountsAreMade(t *testing.T) {
	root := t.TempDir()
	writeClient(t, filepath.Join(root, "clients", "acme", "apps", "wiki"), "client.yaml", "client_id: wiki\n")
	app, err := NewFilesystemProvider(root).App(Ref{ID: "acme.apps.wiki"})
	if app != nil || err != nil {
		t.Fatalf("App = %+v, %v; want neither", app, err)
	}
}

func TestFilesystemProvider_App_DirNameMismatch(t *testing.T) {
	root := t.TempDir()
	writeApp(t, root, "wrong_dir", validManifest, validAccount, validDescriptor)

	p := NewFilesystemProvider(root)
	_, err := p.App(Ref{ID: "apps.wrong_dir"})
	if !errors.Is(err, ErrInvalidApp) {
		t.Fatalf("want ErrInvalidApp, got %v", err)
	}
}

func TestFilesystemProvider_App_InvalidCases(t *testing.T) {
	cases := []struct {
		name       string
		manifest   string
		account    string
		descriptor string
	}{
		{
			name:       "missing manifest connector",
			manifest:   "id: microsoft_ad\nname: AD\nversion: 0.1.0\n",
			account:    validAccount,
			descriptor: validDescriptor,
		},
		{
			name:     "initial_state not in states",
			manifest: validManifest,
			account: `
states: [a, b]
initial_state: c
transitions: []
`,
			descriptor: validDescriptor,
		},
		{
			name:     "transition references unknown state",
			manifest: validManifest,
			account: `
states: [a, b]
initial_state: a
transitions:
  - { from: a, to: c }
`,
			descriptor: validDescriptor,
		},
		{
			name:     "descriptor field has neither template nor by_state",
			manifest: validManifest,
			account:  validAccount,
			descriptor: `
username: login
fields:
  login: { template: "x" }
  bad:
    transforms: [lower]
`,
		},
		{
			name:     "descriptor field has both template and by_state",
			manifest: validManifest,
			account:  validAccount,
			descriptor: `
username: login
fields:
  login: { template: "x" }
  bad:
    template: "x"
    by_state:
      active: "y"
`,
		},
		{
			name:       "no field is the account's name",
			manifest:   validManifest,
			account:    validAccount,
			descriptor: "fields:\n  login: { template: \"x\" }\n",
		},
		{
			name:     "by_state references unknown state",
			manifest: validManifest,
			account:  validAccount,
			descriptor: `
username: login
fields:
  login: { template: "x" }
  bad:
    by_state:
      nonsense: 1
`,
		},
		{
			name:       "broken YAML",
			manifest:   "id: microsoft_ad\nname: [unbalanced\n",
			account:    validAccount,
			descriptor: validDescriptor,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			writeApp(t, root, "microsoft_ad", tc.manifest, tc.account, tc.descriptor)

			p := NewFilesystemProvider(root)
			_, err := p.App(Ref{ID: "apps.microsoft_ad"})
			if !errors.Is(err, ErrInvalidApp) {
				t.Fatalf("want ErrInvalidApp, got %v", err)
			}
		})
	}
}

func TestFilesystemProvider_App_MissingFile(t *testing.T) {
	root := t.TempDir()
	// account.yaml deliberately omitted
	writeApp(t, root, "microsoft_ad", validManifest, "", validDescriptor)

	p := NewFilesystemProvider(root)
	_, err := p.App(Ref{ID: "apps.microsoft_ad"})
	if !errors.Is(err, ErrInvalidApp) {
		t.Fatalf("want ErrInvalidApp, got %v", err)
	}
}
