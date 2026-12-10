// VALIDATES: the show ddos command surface is declared inside the ddos-observe
// plugin's own YANG, not a central schema.
// PREVENTS: the command outliving the plugin -- removing internal/plugins/ddos/
// observe/ must remove the command nodes, their handlers, and this schema
// together (ai/rules/plugins.md).

package yang

import (
	"strings"
	"testing"
)

func TestDdosCmdSchemaOwnsShowDdos(t *testing.T) {
	src := ZeDdosCmd.SourceText()
	for _, want := range []string{
		`ze:command "ze-ddos:show-ddos"`,
		"container show",
		"container ddos",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("ze-ddos-cmd.yang must declare %q so removing the ddos-observe plugin removes the show ddos command surface", want)
		}
	}
	for _, retired := range []string{
		`ze:command "ze-ddos:show-status"`,
		`ze:command "ze-ddos:show-incidents"`,
	} {
		if strings.Contains(src, retired) {
			t.Errorf("ze-ddos-cmd.yang must not declare retired %q", retired)
		}
	}
}
