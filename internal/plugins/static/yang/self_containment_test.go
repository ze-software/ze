// Design: docs/architecture/static-routes.md -- the hidden show static rib command
// Related: ze-static-cmd.yang -- the command schema this test reads

package yang

import (
	"strings"
	"testing"
)

// VALIDATES: the static command YANG owns the hidden command the static
// provider of show rib answers through, and no longer declares show static.
// PREVENTS: the provider's RPC living outside the plugin, so removing static
// would leave its surface behind, and the deleted show static coming back.
func TestStaticCmdSchemaOwnsShowRIBProvider(t *testing.T) {
	source := ZeStaticCmd.SourceText()
	for _, want := range []string{
		`ze:command "ze-static:show-rib"`,
		"container static",
		"container rib",
		"ze:hidden true",
	} {
		if !strings.Contains(source, want) {
			t.Errorf("ze-static-cmd.yang must declare %q so removing static removes the surface", want)
		}
	}
	if strings.Contains(source, "ze-static:show-static") {
		t.Error("ze-static-cmd.yang still declares the deleted show static command ze-static:show-static")
	}
}
