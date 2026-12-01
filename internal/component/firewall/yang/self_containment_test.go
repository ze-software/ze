package yang

import (
	"strings"
	"testing"
)

func TestFirewallCmdSchemaOwnsShowCommands(t *testing.T) {
	for _, want := range []string{
		`ze:command "ze-firewall:show-ruleset"`,
		`ze:command "ze-firewall:show-group"`,
		`ze:command "ze-firewall:show-trace"`,
		`ze:command "ze-firewall:show-system-conntrack"`,
		"container show {",
		"container firewall {",
		"container trace {",
		"container conntrack {",
		"container system {",
	} {
		if !strings.Contains(ZeFirewallCmd.SourceText(), want) {
			t.Errorf("ze-firewall-cmd.yang must declare %q so removing firewall removes its show surface", want)
		}
	}
}
