// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package estate

// The layers objects run on, from the ground up.
const (
	LayerHardware       = "hardware"
	LayerVirtualization = "virtualization"
	LayerOS             = "os"
	LayerContainer      = "container"
	LayerComponent      = "component"
)

// The kinds of relation: an object on the one it runs on, filed under
// a group, on a segment, and a segment on the one that carries it.
const (
	StandsOn   = "stands_on"
	MemberOf   = "member_of"
	AttachedTo = "attached_to"
	ConnectsTo = "connects_to"
)

// running are the objects that run, by the layer they run on.
var running = map[string]string{
	"host":      LayerHardware,
	"storage":   LayerHardware,
	"netdevice": LayerHardware,
	"vm":        LayerVirtualization,
	"machine":   LayerOS,
	"container": LayerContainer,
	"component": LayerComponent,
	"java":      LayerComponent,
}

// groups are the administrative divisions objects are filed under, by
// the layer of what they hold. A group runs nothing.
var groups = map[string]string{
	"cluster":     LayerHardware,
	"vcenter":     LayerVirtualization,
	"vcd":         LayerVirtualization,
	"ovdc":        LayerVirtualization,
	"vapp":        LayerVirtualization,
	"kubernetes":  LayerContainer,
	"namespace":   LayerContainer,
	"deployment":  LayerContainer,
	"replicaset":  LayerContainer,
	"statefulset": LayerContainer,
	"daemonset":   LayerContainer,
	"cronjob":     LayerContainer,
	"job":         LayerContainer,
	"pod":         LayerContainer,
}

// segments are the networks objects are attached to: on no layer.
var segments = map[string]bool{
	"vlan": true, "vswitch": true, "switch": true, "ovdcnetwork": true, "vappnetwork": true,
}

var relationKinds = map[string]bool{StandsOn: true, MemberOf: true, AttachedTo: true, ConnectsTo: true}

// IsKind reports whether kind is one an object can be of.
func IsKind(kind string) bool {
	_, runs := running[kind]
	_, files := groups[kind]
	return runs || files || segments[kind]
}

// LayerOf is the layer a kind runs on or holds objects of; empty for a
// segment, which is on none.
func LayerOf(kind string) string {
	if l, ok := running[kind]; ok {
		return l
	}
	return groups[kind]
}

// IsGroup reports whether kind is an administrative division.
func IsGroup(kind string) bool {
	_, ok := groups[kind]
	return ok
}

// IsPlaceable reports whether a site can be given to an object of this
// kind: what may be the lowest thing seen of a column — hardware, a VM
// whose host nobody reports, a machine with nothing known under it —
// and the networks.
func IsPlaceable(kind string) bool {
	switch kind {
	case "host", "storage", "netdevice", "vm", "machine":
		return true
	}
	return segments[kind]
}
