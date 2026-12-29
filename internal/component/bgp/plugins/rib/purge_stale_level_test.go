// Design: docs/architecture/plugin/rib-storage-design.md -- purge-stale from a stale level up
// Related: rib_commands.go -- purgeStaleCommand
// Related: rfc9494_rib_gr_test.go -- setupGRTestRIB

package rib

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPurgeStaleFromALevel purges one family of a peer from the long-lived stale
// level up, first with its route in the ordinary restart time, then with the route
// in the long-lived period.
//
// VALIDATES: the level-1 route stays and keeps the record of its restart time. The
// level-2 route goes. Another family at level 2 stays.
// PREVENTS: a commit that ends the long-lived retention of a family and takes the
// routes of its ordinary restart time, or of another family, with it.
// MUTATION: purgeStaleCommand compares with StaleLevelFresh and not with lowest.
func TestPurgeStaleFromALevel(t *testing.T) {
	t.Parallel()
	r := setupGRTestRIB(t)
	purge := func() any {
		t.Helper()
		status, data, err := r.handleCommand("request bgp rib purge-stale", "*", []string{"192.0.2.1", "ipv4/unicast", "2"})
		require.NoError(t, err)
		require.Equal(t, statusDone, status)
		return data
	}
	_, _, err := r.handleCommand("request bgp rib mark-stale", "*", []string{"192.0.2.1", "120"})
	require.NoError(t, err)
	require.Equal(t, map[string]any{"purged": 0}, purge())
	require.Equal(t, 2, r.bgpPeers[1].StaleCount())
	require.NotNil(t, r.grState[1], "the purge ended the restart time")

	_, _, err = r.handleCommand("request bgp rib mark-stale", "*", []string{"192.0.2.1", "120", "2"})
	require.NoError(t, err)
	require.Equal(t, map[string]any{"purged": 1}, purge())
	require.Equal(t, 1, r.bgpPeers[1].StaleCount(), "the other family went too")
}

// TestPurgeStaleRefusesABadLevel names levels that are none.
//
// VALIDATES: each is refused and nothing is purged.
// PREVENTS: level 0, which means fresh, purging routes that are not stale.
// MUTATION: purgeStaleCommand without its check of level 0.
func TestPurgeStaleRefusesABadLevel(t *testing.T) {
	t.Parallel()
	r := setupGRTestRIB(t)
	for _, level := range []string{"0", "256", "two"} {
		status, _, err := r.handleCommand("request bgp rib purge-stale", "*", []string{"192.0.2.1", "ipv4/unicast", level})
		require.Error(t, err, level)
		require.Equal(t, statusError, status)
	}
	require.Equal(t, 2, r.bgpPeers[1].Len())
}
