package yang

import (
	"strings"
	"testing"
)

func TestMPLSCmdSchemaOwnsShowCommands(t *testing.T) {
	for _, want := range []string{
		`ze:command "ze-mpls:show-forwarding"`,
		`augment "/clishowcmd:show"`,
		"container mpls",
	} {
		if !strings.Contains(ZeMPLSCmd.SourceText(), want) {
			t.Errorf("ze-mpls-cmd.yang must declare %q so removing MPLS removes its show surface", want)
		}
	}
}
