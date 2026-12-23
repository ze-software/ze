package yang

import (
	"strings"
	"testing"
)

func TestAAACmdSchemaOwnsShowCommands(t *testing.T) {
	for _, want := range []string{
		`ze:command "ze-aaa:show-accounting"`,
		`ze:command "ze-aaa:show-servers"`,
		`clishowcmd:show`,
		"container aaa",
	} {
		if !strings.Contains(ZeAAACmd.SourceText(), want) {
			t.Errorf("ze-aaa-cmd.yang must declare %q so removing AAA removes its show surface", want)
		}
	}
}
