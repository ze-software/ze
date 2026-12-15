// Design: docs/architecture/address-group-owner.md -- YANG schema self-containment checks

package yang

import (
	"strings"
	"testing"
)

// TestAddressGroupSchemaOwnsItsSurface proves the address-group plugin's YANG
// modules declare its complete config and command surface.
//
// VALIDATES: ze-address-group-conf.yang and ze-address-group-cmd.yang declare
// all policy address-group source leaves, system defaults, and show/update/clear
// commands so removing the plugin removes its entire schema surface.
// PREVENTS: config leaves or operational commands leaking into central YANG
// modules or drifting from registered RPC names.
func TestAddressGroupSchemaOwnsItsSurface(t *testing.T) {
	for _, want := range []string{
		`ze:command "ze-address-group:show"`,
		`ze:command "ze-address-group:update"`,
		`ze:command "ze-address-group:clear"`,
	} {
		if !strings.Contains(ZeAddressGroupCmd.SourceText(), want) {
			t.Errorf("ze-address-group-cmd.yang must declare %q", want)
		}
	}
	for _, want := range []string{
		`augment "/policy:policy/policy:address-group"`,
		"leaf url",
		`pattern 'https?://.+'`,
		"leaf refresh-interval",
		"leaf retry-interval",
		"leaf-list dns",
		"leaf ttl-floor",
		`augment "/sys:system"`,
		"container address-group",
		`default "3600"`,
		`default "60"`,
	} {
		if !strings.Contains(ZeAddressGroupConf.SourceText(), want) {
			t.Errorf("ze-address-group-conf.yang must declare %q", want)
		}
	}
}
