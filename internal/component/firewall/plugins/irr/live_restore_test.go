// Design: docs/architecture/firewall/firewall-irr.md -- an owner swaps its restored copy under the cutover hold.
// Related: stored.go -- the current stored snapshot and interest publication.

package irr

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// VALIDATES: AC-7 prepares an isolated IRR firewall copy and acknowledges an exact rollback.
// PREVENTS: preparing from the destination cache, publishing a separate firewall batch, or retaining rejected inputs.
func TestFirewallIRRLiveRestoreRollsBackPreparedCopy(t *testing.T) {
	const set = "AS-RESTORE"
	native, staged := newFakeConsumerState(), newFakeConsumerState()
	before := netip.MustParsePrefix("192.0.2.0/24")
	after := netip.MustParsePrefix("198.51.100.0/24")
	native.storeList(t, set, before)
	staged.raise()
	staged.storeList(t, set, after)
	cfg := termConfig(set)
	plug, backend := startedPlugin(t, native, cfg)
	plug.reader.readAll()
	require.NoError(t, plug.reader.pass(t.Context()))
	priorApplies := backend.count()
	assert.ElementsMatch(t, []netip.Prefix{before}, restoreTestIPv4(plug, set))

	require.NoError(t, plug.prepareRestore(t.Context(), "restore", cfg, staged))
	assert.ElementsMatch(t, []netip.Prefix{before}, restoreTestIPv4(plug, set))
	require.NoError(t, plug.applyRestore(t.Context(), "restore"))
	require.NoError(t, plug.commitRestore(t.Context(), "restore"))
	assert.ElementsMatch(t, []netip.Prefix{after}, restoreTestIPv4(plug, set))
	assert.Equal(t, priorApplies, backend.count(), "only the complete central merge programs the firewall")
	require.NoError(t, plug.rollbackRestore(t.Context(), "restore"))
	assert.ElementsMatch(t, []netip.Prefix{before}, restoreTestIPv4(plug, set))
	require.NoError(t, plug.completeRestore(t.Context(), "restore", false))
	assert.Equal(t, priorApplies, backend.count())
}

func restoreTestIPv4(plug *irrPlugin, name string) []netip.Prefix {
	_, lists := plug.snapshot()
	return lists[name].IPv4
}
