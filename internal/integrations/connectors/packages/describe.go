// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package packages

import (
	"regexp"
	"strings"
)

// Described is what a package's file name says of it: the product, the
// version, and the machine it is for.
type Described struct {
	Product string
	Version string
	// Format is how the machine takes it: deb, rpm, apk, msi, tar.gz or zip.
	Format string
	// Arch is amd64 or arm64.
	Arch string
}

// The names packages are built under: deb's, rpm's, and the archives
// and installers named <product>-<version>[-r<n>]-[<os>-]<arch>.
var (
	debName     = regexp.MustCompile(`^(.+?)_([0-9][^_]*)_([a-z0-9_]+)\.deb$`)
	rpmName     = regexp.MustCompile(`^(.+)-([0-9][^-]*)-[^-]+\.([a-z0-9_]+)\.rpm$`)
	archiveName = regexp.MustCompile(`^(.+?)[-_]v?([0-9][0-9A-Za-z.+~]*)(?:-r[0-9]+)?[-_.](?:(?:linux|windows)[-_])?([a-z0-9_]+)\.(tar\.gz|zip|msi|apk)$`)
)

// arches are the names an architecture goes by, as the connectors call it.
var arches = map[string]string{
	"amd64": "amd64", "x86_64": "amd64", "x64": "amd64",
	"arm64": "arm64", "aarch64": "arm64",
}

// Describe reads a package's file name; false for a name that says no
// version or machine it is for. A deb's revision, 1.2.0-1, is left out
// of its version.
func Describe(name string) (Described, bool) {
	var product, version, arch, format string
	if m := debName.FindStringSubmatch(name); m != nil {
		product, version, arch, format = m[1], m[2], m[3], "deb"
		if base, _, cut := strings.Cut(version, "-"); cut {
			version = base
		}
	} else if m := rpmName.FindStringSubmatch(name); m != nil {
		product, version, arch, format = m[1], m[2], m[3], "rpm"
	} else if m := archiveName.FindStringSubmatch(name); m != nil {
		product, version, arch, format = m[1], m[2], m[3], m[4]
	} else {
		return Described{}, false
	}
	a, ok := arches[arch]
	if !ok {
		return Described{}, false
	}
	return Described{Product: product, Version: version, Format: format, Arch: a}, true
}
