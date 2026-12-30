// Design: docs/guide/graceful-restart.md -- a reconnect during the long-lived period
// RFC: standards/rfc/short/rfc9494.md -- Section 4.2, removal on re-establishment
// Overview: gr.go -- handleStructuredState, which hands the refused families to endStaleFamilies
// Related: rfc9494_llgr_reconnect_test.go -- the same decision, read from the state manager alone
// Related: real_rib_test.go -- the registered RIB engine these tests read routes from

package gr

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
)

// The one route of each family that connection 41 delivers.
const (
	llgrReconnectIPv4 = "198.51.100.0/24"
	llgrReconnectIPv6 = "2001:db8::/32"
)

// reconnectInLongLivedPeriod retains one IPv4 and one IPv6 route of connection 41 in
// their long-lived period, and brings connection 42 up with the capabilities that its
// OPEN carried. A nil capability was not in the OPEN. It reads the routes before the
// reconnect, so that a route that is gone afterwards went because of it.
func reconnectInLongLivedPeriod(t *testing.T, newGR *grPeerCap, newLLGR *llgrPeerCap) *realGRRIB {
	t.Helper()
	gp, rib := newGRWithRealRIB(t)
	first := rib.source
	gp.peerCaps[first.owner] = testCap(0, famIPv4, famIPv6)
	declared := llgrReconnectCap(
		llgrCapFamily{Family: family.IPv4Unicast, ForwardState: true, LLST: 3600},
		llgrCapFamily{Family: family.IPv6Unicast, ForwardState: true, LLST: 3600},
	)
	declared.connectionID = first.connectionID
	gp.peerLLGRCaps[first.owner] = declared
	declareLocalLLGR(gp, first, family.IPv4Unicast, family.IPv6Unicast)
	rib.received("18c63364", grReceivedAttrs)
	rib.receivedIPv6()

	rfc9494Down(t, gp, true)
	rib.down()
	requireLLGRStale(t, rib, llgrReconnectIPv4)
	requireLLGRStale(t, rib, llgrReconnectIPv6)

	second := grFixtureSource(t, testPeer, first.owner, 42)
	delete(gp.peerCaps, second.owner)
	delete(gp.peerLLGRCaps, second.owner)
	if newGR != nil {
		newGR.connectionID = second.connectionID
		gp.peerCaps[second.owner] = newGR
	}
	if newLLGR != nil {
		newLLGR.connectionID = second.connectionID
		gp.peerLLGRCaps[second.owner] = newLLGR
	}
	declareLocalLLGR(gp, second, family.IPv4Unicast, family.IPv6Unicast)
	gp.handleStateEvent(second, map[string]any{"state": "up"})
	rib.reconnect(second, 142)
	return rib
}

// Goal: the stale routes that RFC 9494 orders gone at a reconnect leave the RIB.
// Method: reconnect in the long-lived period and read the routes of the registered
// bgp-rib, before any End-of-RIB and long before the Long-Lived Stale Time ends.
//
// VALIDATES: RFC 9494 Section 4.2: "once the LLGR Period begins, the Helper MUST
// immediately remove all the stale routes from the peer that it is retaining for that
// address family if any of the following occur".
// PREVENTS: a decision that is right and reaches no route, because the list of
// families is not sent to bgp-rib or names the wrong connection.
//
// RFC requirement: RFC9494-4.2-8 positive -- a peer reconnects while one IPv4 and one IPv6 unicast route of its old connection are long-lived stale in the registered bgp-rib. The IPv4 route is gone after the UP when the new LLGR Capability clears the F bit of ipv4/unicast or omits the family, and the IPv6 route, whose family has F set in both capabilities, stays. Both routes are gone when the new session has GR without LLGR, or neither.
func TestRFC9494ReconnectInLongLivedPeriodRemovesRoutes(t *testing.T) {
	keepsIPv6 := llgrCapFamily{Family: family.IPv6Unicast, ForwardState: true, LLST: 3600}
	clearsIPv4 := llgrCapFamily{Family: family.IPv4Unicast, ForwardState: false, LLST: 3600}
	for _, tc := range []struct {
		name      string
		gr        *grPeerCap
		llgr      *llgrPeerCap
		ipv6Stays bool
	}{
		{"F bit clear", testCap(0, famIPv4, famIPv6), llgrReconnectCap(clearsIPv4, keepsIPv6), true},
		{"family omitted", testCap(0, famIPv4, famIPv6), llgrReconnectCap(keepsIPv6), true},
		{"no LLGR Capability", testCap(0, famIPv4, famIPv6), nil, false},
		{"neither capability", nil, nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rib := reconnectInLongLivedPeriod(t, tc.gr, tc.llgr)

			require.Empty(t, rib.routes(llgrReconnectIPv4), "the stale IPv4 route")
			if tc.ipv6Stays {
				requireLLGRStale(t, rib, llgrReconnectIPv6)
				return
			}
			require.Empty(t, rib.routes(llgrReconnectIPv6), "the stale IPv6 route")
		})
	}
}

// Goal: a reconnect that meets no condition of the clause removes nothing.
// Method: the reconnect of the test above, with the F bit of both families set in both
// capabilities.
//
// VALIDATES: RFC 9494 Section 4.2: the removal is ordered only "if any of the following
// occur".
// PREVENTS: a reconnect that drops every retained route, which obeys the order to remove
// and breaks the retention.
//
// RFC requirement: RFC9494-4.2-8 negative -- a peer reconnects in the long-lived period with the F bit of ipv4/unicast and ipv6/unicast set in both capabilities, and the stale route of each family is still in the registered bgp-rib, long-lived stale, after the UP.
func TestRFC9494ReconnectInLongLivedPeriodKeepsRoutes(t *testing.T) {
	rib := reconnectInLongLivedPeriod(t, testCap(0, famIPv4, famIPv6), llgrReconnectCap(
		llgrCapFamily{Family: family.IPv4Unicast, ForwardState: true, LLST: 3600},
		llgrCapFamily{Family: family.IPv6Unicast, ForwardState: true, LLST: 3600},
	))

	requireLLGRStale(t, rib, llgrReconnectIPv4)
	requireLLGRStale(t, rib, llgrReconnectIPv6)
}
