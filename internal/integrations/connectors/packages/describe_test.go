// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package packages

import "testing"

func TestDescribeReadsWhatMachineAPackageIsFor(t *testing.T) {
	cases := map[string]Described{
		"aurelion-agent_0.2.0-1_amd64.deb":         {Product: "aurelion-agent", Version: "0.2.0", Format: "deb", Arch: "amd64"},
		"aurelion-agent-0.2.0-1.aarch64.rpm":       {Product: "aurelion-agent", Version: "0.2.0", Format: "rpm", Arch: "arm64"},
		"aurelion-agent-0.2.0-x64.msi":             {Product: "aurelion-agent", Version: "0.2.0", Format: "msi", Arch: "amd64"},
		"aurelion-agent_0.2.0_linux_arm64.tar.gz":  {Product: "aurelion-agent", Version: "0.2.0", Format: "tar.gz", Arch: "arm64"},
		"atlas-agent_0.2.0-r1_aarch64.apk":         {Product: "atlas-agent", Version: "0.2.0", Format: "apk", Arch: "arm64"},
		"syft_1.18.1_linux_amd64.tar.gz":           {Product: "syft", Version: "1.18.1", Format: "tar.gz", Arch: "amd64"},
		"aurelion-agent-v0.3.0-windows-x86_64.zip": {Product: "aurelion-agent", Version: "0.3.0", Format: "zip", Arch: "amd64"},
	}
	for name, want := range cases {
		got, ok := Describe(name)
		if !ok || got != want {
			t.Errorf("Describe(%q) = %+v, %v; want %+v", name, got, ok, want)
		}
	}
}

func TestDescribeRefusesANameThatSaysNoMachine(t *testing.T) {
	for _, name := range []string{"agent.deb", "notes.txt", "aurelion-agent_0.2.0_s390x.deb", "aurelion-agent.tar.gz"} {
		if got, ok := Describe(name); ok {
			t.Errorf("Describe(%q) = %+v, want refused", name, got)
		}
	}
}
