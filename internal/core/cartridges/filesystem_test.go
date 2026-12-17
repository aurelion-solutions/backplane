// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package cartridges

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// buildFixture writes a minimal cartridges tree under tmpRoot and
// returns the root path. Layout:
//
//	<root>/
//	  shared/
//	    platform/workflows/        first.yaml, second.yaml
//	    checks/alpha/policies/bucket/
//	      rule_one.meta.json
//	      rule_one.cedar           (sibling — handler-loaded, not by provider)
//	      rule_two.meta.json
//	    checks/empty/              (listed, holds nothing)
//	    checks/.hidden/            (skipped)
//	  clients/
//	    acme/checks/alpha/policies/flat.meta.json
//	    acme/platform/
func buildFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()

	mustMkdir := func(rel string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(root, rel), 0o755); err != nil {
			t.Fatalf("mkdir %q: %v", rel, err)
		}
	}
	mustWrite := func(rel, body string) {
		t.Helper()
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("mkdir %q: %v", filepath.Dir(path), err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatalf("write %q: %v", rel, err)
		}
	}

	mustMkdir("shared/platform/workflows")
	mustWrite("shared/platform/workflows/first.yaml", "workflow: {}\n")
	mustWrite("shared/platform/workflows/second.yaml", "workflow: {}\n")
	mustWrite("shared/platform/workflows/.gitkeep", "")

	mustWrite("shared/checks/alpha/policies/bucket/rule_one.meta.json",
		`{"rule_id":"alpha.one","version":1,"name":"One","mechanism":"cedar"}`)
	mustWrite("shared/checks/alpha/policies/bucket/rule_one.cedar", "permit (principal, action, resource);\n")
	mustWrite("shared/checks/alpha/policies/bucket/rule_two.meta.json",
		`{"rule_id":"alpha.two","version":1,"name":"Two","mechanism":"sod"}`)

	mustWrite("clients/acme/checks/alpha/policies/flat.meta.json",
		`{"rule_id":"beta.flat","version":1,"name":"Flat","mechanism":"risk_scoring"}`)

	mustMkdir("shared/checks/empty")
	mustMkdir("shared/checks/.hidden")
	mustMkdir("clients/acme/platform")

	return root
}

// The shared ones come first: where a customer's cartridge stands in for a
// shared one, the last to be read wins.
func TestListNamesCartridgesByWhereTheyStandSharedFirst(t *testing.T) {
	refs, err := NewFilesystemProvider(buildFixture(t)).List()
	if err != nil {
		t.Fatal(err)
	}
	want := []Ref{
		{ID: "checks.alpha", Kind: KindChecks, Name: "alpha"},
		{ID: "checks.empty", Kind: KindChecks, Name: "empty"},
		{ID: "platform", Kind: KindPlatform, Name: "platform"},
		{ID: "acme.checks.alpha", Customer: "acme", Kind: KindChecks, Name: "alpha"},
		{ID: "acme.platform", Customer: "acme", Kind: KindPlatform, Name: "platform"},
	}
	if !slices.Equal(refs, want) {
		t.Fatalf("List = %+v, want %+v", refs, want)
	}
}

func TestListRefusesAFolderWhereNoCartridgeMayBe(t *testing.T) {
	for name, folders := range map[string][]string{
		"a cartridge off the shelves": {"shared/journey/policies"},
		"a misspelt shelf":            {"clients/acme/chekcs/identity"},
		"two of one id":               {"shared/checks/platform", "clients/checks/platform"},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			for _, f := range folders {
				if err := os.MkdirAll(filepath.Join(root, f), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			if refs, err := NewFilesystemProvider(root).List(); !errors.Is(err, ErrInvalidLayout) {
				t.Fatalf("List = %+v, %v; want ErrInvalidLayout", refs, err)
			}
		})
	}
}

// An id comes from a URL, so it must not lead out of the cartridges.
func TestMaterializeFindsOnlyWhatIsListed(t *testing.T) {
	root := buildFixture(t)
	p := NewFilesystemProvider(root)
	if dir, err := p.Materialize(Ref{ID: "acme.checks.alpha"}); err != nil || dir != filepath.Join(root, "clients", "acme", "checks", "alpha") {
		t.Fatalf("Materialize = %q, %v", dir, err)
	}
	for _, id := range []string{"", "..", "shared/platform", "checks", "checks...", "checks.no-such"} {
		if dir, err := p.Materialize(Ref{ID: id}); !errors.Is(err, ErrNotFound) {
			t.Errorf("Materialize(%q) = %q, %v; want ErrNotFound", id, dir, err)
		}
	}
}

func TestFilesystemProvider_List_MissingRoot(t *testing.T) {
	p := NewFilesystemProvider(filepath.Join(t.TempDir(), "absent"))
	refs, err := p.List()
	if err != nil {
		t.Fatalf("missing root should not error, got %v", err)
	}
	if len(refs) != 0 {
		t.Fatalf("missing root should yield empty list, got %v", refs)
	}
}

func TestFilesystemProvider_Policies(t *testing.T) {
	p := NewFilesystemProvider(buildFixture(t))
	got, err := p.Policies(Ref{ID: "checks.alpha"})
	if err != nil {
		t.Fatalf("Policies(alpha): %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("Policies(alpha) count = %d, want 2", len(got))
	}
	if _, ok := got["alpha.one"]; !ok {
		t.Fatalf("missing rule alpha.one in %v", got)
	}
	if got["alpha.one"].Mechanism != "cedar" {
		t.Fatalf("alpha.one.mechanism = %q, want cedar", got["alpha.one"].Mechanism)
	}
	if got["alpha.one"].BasePath == "" {
		t.Fatalf("alpha.one.BasePath empty, want absolute path to .meta.json")
	}
}

func TestFilesystemProvider_Policies_Empty(t *testing.T) {
	p := NewFilesystemProvider(buildFixture(t))
	got, err := p.Policies(Ref{ID: "checks.empty"})
	if err != nil {
		t.Fatalf("Policies(empty): %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("Policies(empty) = %v, want 0", got)
	}
}

func TestFilesystemProvider_Workflows(t *testing.T) {
	p := NewFilesystemProvider(buildFixture(t))
	got, err := p.Workflows(Ref{ID: "platform"})
	if err != nil {
		t.Fatalf("Workflows(platform): %v", err)
	}
	bases := make([]string, 0, len(got))
	for _, path := range got {
		bases = append(bases, filepath.Base(path))
	}
	want := []string{"first.yaml", "second.yaml"}
	if !slices.Equal(bases, want) {
		t.Fatalf("Workflows(platform) basenames = %v, want %v", bases, want)
	}
}

func TestFilesystemProvider_Workflows_NoDir(t *testing.T) {
	p := NewFilesystemProvider(buildFixture(t))
	got, err := p.Workflows(Ref{ID: "checks.empty"})
	if err != nil {
		t.Fatalf("Workflows(empty): %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("Workflows(empty) = %v, want 0", got)
	}
}

func TestLoadManifest_RejectsMissingFields(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bad.meta.json")
	if err := os.WriteFile(path, []byte(`{"rule_id":"x","version":1,"name":"X"}`), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	_, err := loadManifest(path)
	if !errors.Is(err, ErrInvalidManifest) {
		t.Fatalf("want ErrInvalidManifest (missing mechanism), got %v", err)
	}
}
