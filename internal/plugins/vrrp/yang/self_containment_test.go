// Design: docs/architecture/vrrp/vrrp-first-hop-redundancy.md -- VRRP YANG schema self-containment and parent backend-gate inheritance

package yang

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config/yang/model"
)

// TestVRRPCmdSchemaOwnsShowVRRP is the plugin OWNER half of the
// plugin-self-containment invariant (ai/rules/plugins.md): the
// vrrp command schema declares every `show vrrp ...` / `clear vrrp ...` node, so
// removing the vrrp plugin removes the whole command surface with it. The
// central show/clear schema packages assert the mirror image (they declare none
// of these).
//
// VALIDATES: spec-vrrp-5 -- the show/clear command tree is owned in-plugin.
// PREVENTS: a regression where a vrrp command node is declared centrally (which
// would leave a handler-less command after the plugin is removed) or dropped
// from the plugin schema (which would unwire the command).
func TestVRRPCmdSchemaOwnsShowVRRP(t *testing.T) {
	src := ZeVrrpCmd.SourceText()
	for _, want := range []string{
		`ze:command "ze-vrrp:show-vrrp"`,
		`ze:command "ze-vrrp:clear-statistics"`,
		"container vrrp",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("ze-vrrp-cmd.yang must declare %q so removing vrrp removes the surface", want)
		}
	}
	for _, retired := range []string{
		`ze:command "ze-vrrp:show-interface"`,
		`ze:command "ze-vrrp:show-statistics"`,
	} {
		if strings.Contains(src, retired) {
			t.Errorf("ze-vrrp-cmd.yang must not declare retired %q", retired)
		}
	}
}

// TestVRRPConfSchemaInheritsParentBackendGates proves that ze-vrrp-conf.yang
// attaches vrrp containers to its augmented interface families without adding
// any `ze:backend` annotation of its own, so `walkBackendNode`'s narrowest-wins
// inheritance keeps `veth` and `bridge` kernel-only while allowing `ethernet`,
// `bond`, and `dummy` on both `kernel` and `vpp` (spec-vrrp-7 AC-1 / AC-2).
//
// VALIDATES: spec-vrrp-7 AC-1, AC-2 -- vrrp inherits each parent interface's
// ze:backend gate rather than hardcoding kernel or overriding veth/bridge.
// PREVENTS: re-introducing `ze:backend "kernel"` (which blocks VPP ethernet,
// bond, and dummy) or adding `ze:backend "kernel vpp"` (which under
// narrowest-wins would suppress veth and bridge's `ze:backend "kernel"` gate).
func TestVRRPConfSchemaInheritsParentBackendGates(t *testing.T) {
	if len(ZeVrrpConf.Grafts) < 10 {
		t.Fatalf("ze-vrrp-conf.yang has %d grafts, want >= 10 (5 interface kinds x 2 families)", len(ZeVrrpConf.Grafts))
	}
	var vrrpContainers int
	var walk func(nodes []*model.Node, path string)
	walk = func(nodes []*model.Node, path string) {
		for _, n := range nodes {
			here := path + "/" + n.Name
			if n.Name == "vrrp" {
				vrrpContainers++
			}
			for _, ext := range n.Extensions {
				if ext.Name.Local == "backend" {
					t.Errorf("%s carries ze:backend %q; vrrp schema must carry no ze:backend annotation so parent interface gates apply", here, ext.Argument)
				}
			}
			walk(n.Children, here)
		}
	}
	for _, g := range ZeVrrpConf.Grafts {
		walk(g.Nodes, "")
	}
	if vrrpContainers < 10 {
		t.Errorf("ze-vrrp-conf.yang defines %d grafted vrrp containers, want >= 10", vrrpContainers)
	}
}
