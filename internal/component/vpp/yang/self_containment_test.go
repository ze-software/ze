// Design: docs/architecture/command-ownership.md -- VPP command schema self-containment

package yang

import (
	"strings"
	"testing"
)

// TestVPPStatusSchemaOwnsShowVPP enforces the owner half of the command
// self-containment invariant for `show vpp`.
//
// VALIDATES: internal/component/vpp/yang owns the `ze-vpp:show-vpp` command
// node via container merge onto `container show { container vpp }`.
// PREVENTS: `show vpp` silently vanishing or drifting into the central show
// schema, which would break compile-out under ze_vpp.
func TestVPPStatusSchemaOwnsShowVPP(t *testing.T) {
	for _, want := range []string{
		`ze:command "ze-vpp:show-vpp"`,
		"container show",
		"container vpp",
	} {
		if !strings.Contains(ZeVPPStatusCmd.SourceText(), want) {
			t.Errorf("ze-vpp-status-cmd.yang must declare %q so removing ze_vpp removes the command", want)
		}
	}
}
