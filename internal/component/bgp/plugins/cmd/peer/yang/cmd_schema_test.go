package yang

import (
	"strings"
	"testing"
)

// TestPeerCmdSchemaOwnsCarvedVerbs is the owner half of the self-containment
// invariant for the BGP peer command surface that was relocated out of the
// central show/delete schemas: the central verb schemas must NOT declare these
// tokens, and this package MUST. Removing the BGP peer command owner must
// remove the `show bgp` overview and `delete bgp peer` command with no
// dangling node. See ai/rules/plugins.md.
func TestPeerCmdSchemaOwnsCarvedVerbs(t *testing.T) {
	for _, want := range []string{
		`ze:command "ze-bgp:overview"`,
		`ze:command "ze-bgp:peer-delete"`,
		`ze:command "ze-bgp:update-peer-prefix"`,
		"container show",
		"container delete",
		"container update",
	} {
		if !strings.Contains(ZePeerCmd.SourceText(), want) {
			t.Errorf("ze-peer-cmd.yang must declare %q so removing the BGP peer command owner removes that surface", want)
		}
	}
	for _, retired := range []string{`ze:command "ze-bgp:show-health"`, "container health {"} {
		if strings.Contains(ZePeerCmd.SourceText(), retired) {
			t.Errorf("ze-peer-cmd.yang must not restore the retired show bgp health surface via %q", retired)
		}
	}
}
