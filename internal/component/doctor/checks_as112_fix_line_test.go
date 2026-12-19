// Detail: checks_as112_coordination.go -- the fix lines of the AS112 checks

package doctor

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
)

// TestCheckAS112WatchdogWithdraw_FixIsASetLine checks the fix of a named
// update block under a peer.
//
// VALIDATES: the fix is a set-form line, its path written as words.
// PREVENTS: a fix holding a slash path (`set bgp/peer/peer1/update/u1 ...`),
// which no config parser reads.
func TestCheckAS112WatchdogWithdraw_FixIsASetLine(t *testing.T) {
	tree := config.NewTree()
	bgp := tree.GetOrCreateContainer("bgp")
	peer := config.NewTree()
	peer.AddListEntry("update", "u1", newAS112UpdateTree("add", "2001:4:112::/48", ""))
	bgp.AddListEntry("peer", "peer1", peer)

	diags := checkAS112WatchdogWithdraw(tree)
	require.Len(t, diags, 1)
	assert.Equal(t, "set bgp peer peer1 update u1 watchdog withdraw true", diags[0].Fix)
}

// TestCheckAS112WatchdogWithdraw_RepeatedUpdateBlock checks two update blocks
// written with no name under one peer, the second of which the tree stores
// under a generated key.
//
// VALIDATES: the message names each block by the key it was written under,
// and each fix addresses its own block: the second by its storage key, quoted
// as one word, the only address that reaches it.
// PREVENTS: a message naming a key no operator wrote (`update/default#1`), and
// two fixes that both address the first block.
func TestCheckAS112WatchdogWithdraw_RepeatedUpdateBlock(t *testing.T) {
	tree := config.NewTree()
	bgp := tree.GetOrCreateContainer("bgp")
	peer := config.NewTree()
	peer.AddListEntry("update", config.KeyDefault, newAS112UpdateTree("add", "192.175.48.0/24", ""))
	peer.AddListEntry("update", config.KeyDefault, newAS112UpdateTree("add", "192.31.196.0/24", ""))
	require.Equal(t, config.KeyDefault, peer.ListEntryKey("update", "default#1"), "the second block is stored under a generated key")
	bgp.AddListEntry("peer", "peer1", peer)

	diags := checkAS112WatchdogWithdraw(tree)
	require.Len(t, diags, 2)
	for _, diag := range diags {
		assert.Contains(t, diag.Message, "bgp/peer/peer1/update/default: ")
		assert.NotContains(t, diag.Message, "#1")
	}
	assert.Equal(t, "set bgp peer peer1 update default watchdog withdraw true", diags[0].Fix)
	assert.Equal(t, `set bgp peer peer1 update "default#1" watchdog withdraw true`, diags[1].Fix)
}
