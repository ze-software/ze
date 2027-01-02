// Design: docs/architecture/plugin/rib-storage-design.md -- the deadline bgp-rib keeps for retained routes
// RFC: standards/rfc/short/rfc9494.md -- Section 4.2, the Long-Lived Stale Time
// Related: rib_source_mutation.go -- expirePhysicalFamily

package rib

import (
	"net/netip"
	"strconv"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
)

// TestLLGRExpiryBeforeOutputJoin holds the withdrawal for the first connection
// while the second still owns routes of the same family and a later family.
//
// VALIDATES: RFC 9494 Section 4.2, both IPv4 routes leave at the first
// deadline and IPv6 at the next, before the IPv4 writer is released.
// PREVENTS: an output join extending the next retention.
// MUTATION: join each connection's output immediately in expirePhysicalFamily.
//
// RFC requirement: RFC9494-4.2-3 positive -- with no GR plugin to purge, bgp-rib itself deletes the
// stale IPv4 routes of both retained connections when the Long-Lived Stale Time of IPv4 expires, and
// the stale IPv6 route when that of IPv6 does.
func TestLLGRExpiryBeforeOutputJoin(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, _ := sourceLeaseTestRIB(t, true)
		address := netip.MustParseAddr("192.0.2.251")
		mark := func(connection uint64, fam string, seconds time.Duration) {
			t.Helper()
			grSourceCommandRun(t, r, "mark-stale", 1270, connection, "restart-time", "0",
				"stale-level", "2", "long-lived-remaining", strconv.FormatInt((seconds*time.Second).Nanoseconds(), 10), "family", fam)
		}
		grSourceCommandRoute(t, r, address, 1270, 41, 8270, 70, nil)
		grSourceCommandRun(t, r, "retain-routes", 1270, 41, "on-down", "families", "ipv4/unicast")
		mark(41, "ipv4/unicast", 2)
		grSourceCommandRoute(t, r, address, 1270, 42, 8272, 72, nil)
		entry := grSourceCommandRead(t, r, 1270, 72)
		require.NoError(t, r.bgpPeers[1270].InsertEntry(family.IPv6Unicast, entry, 0, 0, []byte{32, 0x20, 1, 0x0d, 0xb8}))
		grSourceCommandRun(t, r, "retain-routes", 1270, 42, "on-down", "families", "ipv4/unicast", "ipv6/unicast")
		mark(42, "ipv4/unicast", 2)
		mark(42, "ipv6/unicast", 3)
		grAuxSent(t, r, false, 2270, 91, 1270, 41, 9270, 170, 70)
		entered, release := make(chan struct{}), make(chan struct{})
		defer func() {
			close(release)
			synctest.Wait()
			r.peerMu.Lock()
			r.stopGRExpiryLocked(r.grState[1270])
			r.peerMu.Unlock()
			r.grTimers.Wait()
		}()
		r.updateHook = func(string, map[string]any) {
			close(entered)
			<-release
		}
		require.Equal(t, 3, r.bgpPeers[1270].StaleCount())
		<-time.After(2 * time.Second)
		synctest.Wait()
		select {
		case <-entered:
		default:
			t.Fatal("the first connection's withdrawal did not reach its writer")
		}
		require.Equal(t, 1, r.bgpPeers[1270].StaleCount())
		require.Zero(t, r.bgpPeers[1270].FamilyLen(family.IPv4Unicast), "both IPv4 routes are gone")
		require.Equal(t, 1, r.bgpPeers[1270].FamilyLen(family.IPv6Unicast), "the IPv6 route has a second left")
		<-time.After(time.Second)
		synctest.Wait()
		require.Nil(t, r.bgpPeers[1270])
	})
}
