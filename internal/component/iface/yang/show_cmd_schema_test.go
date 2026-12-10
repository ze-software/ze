package yang

import (
	"strings"
	"testing"
)

// TestIfaceShowCmdSchemaOwnsKernelReads is the owner half of the
// self-containment invariant: the central show schema must NOT declare the
// kernel-table reads (show route, show neighbor, show arp), and this package
// MUST. The commands are object-rooted, so there is no shared `ip` container.
// See ai/rules/plugins.md and
// docs/architecture/cli/command-namespacing.md.
func TestIfaceShowCmdSchemaOwnsKernelReads(t *testing.T) {
	for _, want := range []string{
		`ze:command "ze-iface:show-route"`,
		`ze:command "ze-iface:show-route-lookup"`,
		`ze:command "ze-iface:show-neighbor"`,
		`ze:command "ze-iface:show-arp"`,
		"container route",
		"container neighbor",
		"container arp",
	} {
		if !strings.Contains(ZeIfaceShowCmd.SourceText(), want) {
			t.Errorf("ze-iface-show-cmd.yang must declare %q so removing the iface kernel reads removes the surface", want)
		}
	}
}

// TestIfaceMonitorCmdSchemaOwnsNetlink is the owner half of the
// self-containment invariant for `monitor system netlink`: the central
// monitor schema must NOT declare it, and this package MUST.
// See ai/rules/plugins.md.
func TestIfaceMonitorCmdSchemaOwnsNetlink(t *testing.T) {
	for _, want := range []string{
		`ze:command "ze-iface:monitor-system-netlink"`,
		"container monitor",
		"container system",
		"container netlink",
	} {
		if !strings.Contains(ZeIfaceMonitorCmd.SourceText(), want) {
			t.Errorf("ze-iface-monitor-cmd.yang must declare %q so removing iface removes the netlink monitor surface", want)
		}
	}
}

// TestIfaceInterfaceCmdSchemaOwnsInterface is the owner half of the
// self-containment invariant for the `show interface` family,
// `monitor interface rate`, and `clear interface counters`: the central show,
// monitor, and clear schemas must NOT declare any of them, and this package
// MUST. See ai/rules/plugins.md.
func TestIfaceInterfaceCmdSchemaOwnsInterface(t *testing.T) {
	src := ZeIfaceInterfaceCmd.SourceText()
	for _, want := range []string{
		`ze:command "ze-iface:show-interface"`,
		`ze:command "ze-iface:show-interface-rate"`,
		`ze:command "ze-iface:show-interface-scan"`,
		`ze:command "ze-iface:show-interface-pppoe-client"`,
		`ze:command "ze-iface:show-interface-delegated-prefix"`,
		`ze:command "ze-iface:monitor-interface-rate"`,
		`ze:command "ze-iface:clear-interface-counters"`,
		"container interface",
		"container clear",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("ze-iface-interface-cmd.yang must declare %q so removing iface removes the interface surface", want)
		}
	}
	for _, retired := range []string{
		`ze:command "ze-iface:show-interface-brief"`,
		`ze:command "ze-iface:show-interface-errors"`,
		`ze:command "ze-iface:show-interface-counters"`,
	} {
		if strings.Contains(src, retired) {
			t.Errorf("ze-iface-interface-cmd.yang must not declare retired command %q", retired)
		}
	}
}
