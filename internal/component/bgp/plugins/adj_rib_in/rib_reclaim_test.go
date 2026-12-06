// Design: docs/architecture/plugin/rib-storage-design.md -- seqmap reclaim on withdrawal and disconnect.
// Related: rib_eligibility.go -- removeInstalled drains routes so seqmap reclaims peak buckets.
package adj_rib_in

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
)

// TestRemoveInstalledDrainsPeerMapAndAllowsReuse verifies that withdrawing all
// installed routes for a peer drains its seqmap (allowing seqmap.Delete to
// reclaim peak map buckets) while keeping the peer's map shell usable for
// subsequent Put calls.
//
// VALIDATES: removeInstalled removes every withdrawn key so routes.Len()
// reaches 0 while preserving a valid r.ribIn[peer] container for later inserts.
// PREVENTS: Regression where draining all routes leaves stale entries or breaks
// direct Put after mass withdrawal.
func TestRemoveInstalledDrainsPeerMapAndAllowsReuse(t *testing.T) {
	r := newTestManager(t)
	peer := receivedPeer{address: netip.MustParseAddr("192.0.2.10"), owner: 7}
	k1 := compactRouteKey{Fam: family.IPv4Unicast, Prefix: netip.MustParsePrefix("10.1.0.0/24")}
	k2 := compactRouteKey{Fam: family.IPv4Unicast, Prefix: netip.MustParsePrefix("10.2.0.0/24")}

	r.mu.Lock()
	routes := newSeqMap()
	routes.Put(k1, 1, &RawRoute{ConnectionID: 11, SourceOwner: 7, Family: family.IPv4Unicast, MsgID: 1})
	routes.Put(k2, 2, &RawRoute{ConnectionID: 11, SourceOwner: 7, Family: family.IPv4Unicast, MsgID: 2})
	r.ribIn[peer] = routes

	r.removeInstalled(peer, k1)
	require.Contains(t, r.ribIn, peer, "peer entry stays while routes remain")
	assert.Equal(t, 1, r.ribIn[peer].Len())

	r.removeInstalled(peer, k2)
	require.Contains(t, r.ribIn, peer, "peer seqmap shell remains usable for subsequent Put")
	assert.Equal(t, 0, r.ribIn[peer].Len(), "drained peer map reports length 0")
	r.ribIn[peer].Put(k1, 3, &RawRoute{ConnectionID: 11, SourceOwner: 7, Family: family.IPv4Unicast, MsgID: 3})
	assert.Equal(t, 1, r.ribIn[peer].Len())
	r.mu.Unlock()
}

// TestRetireValidationConnectionDrainsPeerMap verifies that an authenticated
// peer DOWN drains all installed routes for the retiring connection so
// seqmap.Delete reclaims its peak bucket allocation.
//
// VALIDATES: retireValidationConnectionLocked removes every route for the
// retiring connection via removeInstalled.
// PREVENTS: Retiring connection routes remaining pinned in r.ribIn after peer disconnect.
func TestRetireValidationConnectionDrainsPeerMap(t *testing.T) {
	r := newTestManager(t)
	source := receivedPeer{address: netip.MustParseAddr("192.0.2.20"), owner: 9}
	k1 := compactRouteKey{Fam: family.IPv4Unicast, Prefix: netip.MustParsePrefix("10.10.0.0/24")}
	k2 := compactRouteKey{Fam: family.IPv4Unicast, Prefix: netip.MustParsePrefix("10.11.0.0/24")}

	r.mu.Lock()
	routes := newSeqMap()
	routes.Put(k1, 1, &RawRoute{ConnectionID: 21, SourceOwner: 9, Family: family.IPv4Unicast, MsgID: 1})
	routes.Put(k2, 2, &RawRoute{ConnectionID: 21, SourceOwner: 9, Family: family.IPv4Unicast, MsgID: 2})
	r.ribIn[source] = routes

	r.retireValidationConnectionLocked(source, 21, nil)
	assert.Equal(t, 0, r.ribIn[source].Len(), "retiring connection with no retained families must drain r.ribIn entry")
	r.mu.Unlock()
}
