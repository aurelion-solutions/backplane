// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package packages

import "time"

// PackageWire is a package as the endpoints answer it.
type PackageWire struct {
	SHA256  string `json:"sha256"`
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	AddedAt string `json:"added_at"`
	// Format, Arch and Version are what the file's name says of the
	// machine it is for; null when it says none (see Describe).
	Format  *string `json:"format"`
	Arch    *string `json:"arch"`
	Version *string `json:"version"`
}

// NewPackageWire renders p for an endpoint.
func NewPackageWire(p *Package) PackageWire {
	w := PackageWire{SHA256: p.SHA256, Name: p.Name, Size: p.Size, AddedAt: p.AddedAt.UTC().Format(time.RFC3339)}
	if d, ok := Describe(p.Name); ok {
		w.Format, w.Arch, w.Version = &d.Format, &d.Arch, &d.Version
	}
	return w
}
