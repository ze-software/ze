package yang

import (
	"strings"
	"testing"
)

func TestGNMICmdSchemaOwnsShowCommands(t *testing.T) {
	for _, want := range []string{
		`ze:command "ze-gnmi:show-gnmi"`,
		`clishowcmd:show`,
		"container gnmi",
	} {
		if !strings.Contains(ZeGNMICmd.SourceText(), want) {
			t.Errorf("ze-gnmi-cmd.yang must declare %q so removing gNMI removes its show surface", want)
		}
	}
}
