package yang

import (
	"strings"
	"testing"
)

// TestMTUCmdSchemaOwnsShowMTU is the owner half of the self-containment
// invariant: the central show schema declares no `mtu` node, and this
// dedicated module declares the command, its host address and its exhaustive
// word (detail view lives on `| recursive`, not a `view` leaf). Dropping the
// module removes the whole surface. See ai/rules/plugins.md.
func TestMTUCmdSchemaOwnsShowMTU(t *testing.T) {
	for _, want := range []string{
		`ze:command "ze-mtu:show-mtu"`,
		"container mtu",
		"leaf host",
		"type zt:ip-address",
		"enum exhaustive",
	} {
		if !strings.Contains(ZeMtuCmd.SourceText(), want) {
			t.Errorf("ze-mtu-cmd.yang must declare %q so the mtu feature owns its whole command surface", want)
		}
	}
	for _, retired := range []string{"leaf view", "enum detail"} {
		if strings.Contains(ZeMtuCmd.SourceText(), retired) {
			t.Errorf("ze-mtu-cmd.yang must not declare retired %q; per-probe detail moved to | recursive", retired)
		}
	}
}
