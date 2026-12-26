// Design: docs/architecture/cli/command-verbs.md -- a clear that acts on a set takes an explicit selector.
// Related: rib.go -- the clear bgp rib out forwarder under test.

package rib

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

// TestClearBgpRibOutFamilyBeforeSelector proves the readings of a family
// typed without its keyword beside the selector, in either order, on the
// command the daemon loads. Method: load every builtin RPC at its YANG path
// and dispatch two bare words to clear bgp rib out.
//
// VALIDATES: `clear bgp rib out ipv4/unicast *`, whose `*` is no family, has
// one reading and is refused with the fix `clear bgp rib out * family
// ipv4/unicast`; `clear bgp rib out ipv4/unicast ipv6/unicast`, whose two
// words are both families and both possible peer selectors, gets the
// selector guard's refusal naming the keyword family and the fix `clear bgp
// rib out <selector>`, with no word guessed as the selector.
// PREVENTS: the refusal reading the first bare word as the selector by its
// position (`clear bgp rib out ipv4/unicast family ipv6/unicast`), a fix that
// replays the Adj-RIB-Out of a peer the operator may never have named.
func TestClearBgpRibOutFamilyBeforeSelector(t *testing.T) {
	d, _ := ribClearDispatcher(t)
	assertLeftoverRefusal(t, d, cmdRibClearOut+" ipv4/unicast *", cmdRibClearOut, "ipv4/unicast",
		"; ipv4/unicast is a value of family, typed after its keyword",
		cmdRibClearOut+" * family ipv4/unicast")

	resp, err := d.Dispatch(&plugindispatch.CommandContext{}, cmdRibClearOut+" ipv4/unicast ipv6/unicast")
	require.Error(t, err)
	assert.Nil(t, resp)
	assertSelectorRefusal(t, err, cmdRibClearOut, "ipv4/unicast ipv6/unicast are 2 values typed without a keyword,"+
		" so none is taken as the selector, and each other value is typed after its keyword: family."+
		" This command needs selector: ", cmdRibClearOut+" <selector>")
}
