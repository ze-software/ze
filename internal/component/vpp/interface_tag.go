// Design: docs/research/vpp-deployment-reference.md -- the interfaces Ze finds when it connects
// Related: internal/plugins/iface/vpp/kept.go -- writes the ze:<name> tag on created interfaces
// Related: internal/plugins/firewall/vpp/nat_linux.go -- reads the ze:<name> tag to resolve the NAT outside interface

package vpp

import "strings"

// InterfaceTagPrefix marks a VPP interface tag as Ze's configured name.
// Operators and VPP startup.conf may tag interfaces with other prefixes.
const InterfaceTagPrefix = "ze:"

// InterfaceTag builds the VPP interface tag that records Ze's configured name.
func InterfaceTag(name string) string {
	return InterfaceTagPrefix + name
}

// InterfaceTagName extracts the Ze interface name from a VPP interface tag,
// trimming NUL C-string padding. Returns false when tag does not carry Ze's
// prefix or has an empty name after the prefix.
func InterfaceTagName(tag string) (string, bool) {
	if i := strings.IndexByte(tag, 0); i >= 0 {
		tag = tag[:i]
	}
	name, ours := strings.CutPrefix(tag, InterfaceTagPrefix)
	if !ours {
		return "", false
	}
	if name == "" {
		return "", false
	}
	return name, true
}
