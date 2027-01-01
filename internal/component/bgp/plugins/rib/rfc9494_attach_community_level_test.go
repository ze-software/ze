// Design: docs/architecture/plugin/rib-storage-design.md -- Stale Route Tracking, which attached community raises the level
// RFC: standards/rfc/short/rfc9494.md -- Section 4.3, attaching LLGR_STALE makes a route least preferred
// Related: rib_commands_community.go -- attachCommunityCommand and isLLGRStaleCommunity
// Related: rib_source_commands.go -- attachPhysicalSourceCommunityCommand
// Related: rib_sent_lifecycle.go -- attachSentSourceCommunityLocked
// Related: rfc9494_llgr_self_attach_test.go -- selfAttachWinner, and the LLGR_STALE half through the peer command

package rib

import (
	"context"
	"encoding/hex"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/core/family"
)

const (
	attachLevelSource      = uint64(801) // the neighbor whose session is lost
	attachLevelConnection  = uint64(151)
	attachLevelReceipt     = uint64(101)
	attachLevelCompetitor  = uint64(802) // the neighbor whose session stays up
	attachLevelDestination = uint64(811) // the neighbor both routes were sent to
	attachLevelStale       = byte(60)    // 60.0.0.0/8, stale when the attach runs
	attachLevelFresh       = byte(61)    // 61.0.0.0/8, fresh when the attach runs
)

var attachLevelAddress = netip.MustParseAddr("192.0.2.1")

func attachLevelNLRI(prefix byte) []byte { return []byte{8, prefix} }

func attachLevelSentKey(prefix byte) ribOutKey {
	return ribOutKey{Prefix: netip.PrefixFrom(netip.AddrFrom4([4]byte{prefix}), 8)}
}

// attachLevelRIB stores 60.0.0.0/8 and 61.0.0.0/8 from one lost connection at
// LOCAL_PREF 200, one sent copy of each, and a competing 60.0.0.0/8 at
// LOCAL_PREF 100 from a neighbor that stays up. mark then runs a registered
// mark-stale command, and the 61.0.0.0/8 route and copy are put back to fresh,
// as a refresh of the route leaves them.
func attachLevelRIB(t *testing.T, mark func(t *testing.T, r *RIBManager)) *RIBManager {
	t.Helper()
	r, _ := sourceLeaseTestRIB(t, true)
	t.Cleanup(r.ribOut.ReleaseAll)

	attrs := concatBytes(testWireOriginIGP, testWireASPath65001, testWireNextHop, testWireLocalPref200)
	received, err := storage.NewAddressPeerRIB(attachLevelAddress)
	require.NoError(t, err)
	r.bgpPeers[attachLevelSource] = received
	r.peerMeta[attachLevelSource] = &peerMetadata{
		Address: attachLevelAddress, ConnectionID: attachLevelConnection, Session: attachLevelReceipt,
	}
	sent := testRibOutMap(map[string]*Route{
		"60.0.0.0/8": {MsgID: 401, NextHop: "192.0.2.9"},
		"61.0.0.0/8": {MsgID: 402, NextHop: "192.0.2.9"},
	})
	for _, prefix := range []byte{attachLevelStale, attachLevelFresh} {
		message := 1000 + uint64(prefix)
		reference, acquireErr := r.sourceLeases.acquire(context.Background(), attachLevelAddress,
			attachLevelSource, attachLevelReceipt, attachLevelConnection)
		require.NoError(t, acquireErr)
		entry, parseErr := storage.ParseAttributes(attrs)
		require.NoError(t, parseErr)
		entry.MsgID = message
		entry.SourceReceipt = attachLevelReceipt
		entry.SetSourceReference(reference)
		require.NoError(t, received.InsertEntry(family.IPv4Unicast, entry, 0, uint32(len(attrs)), attachLevelNLRI(prefix)))
		entry.Release()
		reference.Release()

		copied := sent[attachLevelSentKey(prefix)]
		copied.SourceOwner = attachLevelSource
		copied.SourceConnectionID = attachLevelConnection
		copied.SourceMessageID = message
		sent[attachLevelSentKey(prefix)] = copied
	}
	setTestRibOutEntries(&r.ribOut, attachLevelDestination, family.IPv4Unicast, sent)

	competitor := storage.NewPeerRIB("192.0.2.2")
	competitor.Insert(family.IPv4Unicast,
		concatBytes(testWireOriginIGP, testWireASPath65001, testWireNextHop, testWireLocalPref100),
		attachLevelNLRI(attachLevelStale))
	r.bgpPeers[attachLevelCompetitor] = competitor
	r.peerMeta[attachLevelCompetitor] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.2")}

	mark(t, r)

	require.True(t, received.ModifyFamilyEntry(family.IPv4Unicast, attachLevelNLRI(attachLevelFresh),
		func(entry *storage.RouteEntry) { entry.StaleLevel = storage.StaleLevelFresh }))
	refreshed, present := r.ribOut.Get(attachLevelDestination, family.IPv4Unicast, attachLevelSentKey(attachLevelFresh))
	require.True(t, present)
	refreshed.StaleLevel = storage.StaleLevelFresh
	r.ribOut.Set(attachLevelDestination, family.IPv4Unicast, attachLevelSentKey(attachLevelFresh), refreshed)
	return r
}

// requireAttachLevel asserts the stale level of the received route and of its
// sent copy, and the COMMUNITIES value each holds; nil means no COMMUNITIES.
func requireAttachLevel(t *testing.T, r *RIBManager, prefix byte, level uint8, communities []byte) {
	t.Helper()
	route, found := r.bgpPeers[attachLevelSource].Lookup(family.IPv4Unicast, attachLevelNLRI(prefix))
	require.True(t, found, "received route")
	require.Equal(t, level, route.StaleLevel, "received route's stale level")
	bundle := route.GetBundle()
	require.Equal(t, communities != nil, bundle.HasCommunities(), "received route holds COMMUNITIES")
	if communities != nil {
		held, err := pool.Communities.Get(bundle.Communities)
		require.NoError(t, err)
		require.Equal(t, communities, held, "received route's COMMUNITIES")
	}

	copied, found := r.ribOut.Get(attachLevelDestination, family.IPv4Unicast, attachLevelSentKey(prefix))
	require.True(t, found, "sent copy")
	require.Equal(t, level, copied.StaleLevel, "sent copy's stale level")
	wire, err := pool.SentBlock(copied.AttrHandle)
	require.NoError(t, err)
	want := packTestRouteAttrs(&Route{NextHop: "192.0.2.9"})
	if communities != nil {
		want = appendAttr(want, 8, 0xc0, communities)
	}
	require.Equal(t, want, wire, "sent copy's attributes")
}

// TestAttachCommunityDepreferencesOnlyLLGRStale runs both registered
// attach-community commands over a route in its conventional GR period (stale
// level 1), once with LLGR_STALE and once with each of two other communities.
//
// RFC 9494 Section 4.3: "A BGP speaker that has advertised the Long-Lived
// Graceful Restart Capability to a neighbor MUST perform the following upon
// receiving a route from that neighbor with the LLGR_STALE community or upon
// attaching the LLGR_STALE community itself per Section 4.2:
// * Treat the route as the least preferred in route selection (see below)."
//
// VALIDATES: the community lands on the received route and on its sent copy;
// LLGR_STALE raises both to level 2 and the route loses best path to a
// LOCAL_PREF 100 route, while any other community leaves both at level 1 and
// the route wins on its LOCAL_PREF 200. A fresh route and its copy take
// neither the community nor a level.
// PREVENTS: an operator's ordinary community turning a conventional GR route
// into a long-lived stale one, and a sent copy of a level 1 route missing the
// community its received route took.
//
// RFC requirement: RFC9494-4.3-1 negative -- attaching fde80064 or ffff0007 through `request bgp rib attach-community` or `request bgp rib source attach-community` leaves a level 1 route and its sent copy at level 1, and SelectBestExplain over the gathered candidates is decided at BestStepLocalPref for that LOCAL_PREF 200 route over a fresh LOCAL_PREF 100 route.
// RFC requirement: RFC9494-4.3-1 positive -- attaching ffff0006 through either command raises the same route and its sent copy to level 2, and SelectBestExplain is decided at BestStepStale for the fresh LOCAL_PREF 100 route.
// RFC requirement: RFC9494-4.2-6 positive -- `request bgp rib source attach-community` with ffff0006, the command bgp-gr dispatches when a lost source enters its LLGR period, raises that source's level 1 route to level 2, and SelectBestExplain over the gathered candidates prefers the fresh LOCAL_PREF 100 route: the depreference procedure of Section 4.3.
// RFC requirement: RFC9494-4.2-6 negative -- the same route in its conventional GR period, at level 1, to which the same command attaches fde80064 or ffff0007 instead, stays at level 1 and wins on its LOCAL_PREF 200.
func TestAttachCommunityDepreferencesOnlyLLGRStale(t *testing.T) {
	commands := []struct {
		name   string
		mark   func(t *testing.T, r *RIBManager)
		attach func(t *testing.T, r *RIBManager, community string)
	}{
		{
			name: "peer",
			mark: func(t *testing.T, r *RIBManager) {
				t.Helper()
				status, _, err := r.handleCommand("request bgp rib mark-stale", "*",
					[]string{attachLevelAddress.String(), "0"})
				require.NoError(t, err)
				require.Equal(t, statusDone, status)
			},
			attach: func(t *testing.T, r *RIBManager, community string) {
				t.Helper()
				status, _, err := r.handleCommand("request bgp rib attach-community", "*",
					[]string{attachLevelAddress.String(), "ipv4/unicast", community})
				require.NoError(t, err)
				require.Equal(t, statusDone, status)
			},
		},
		{
			name: "source",
			mark: func(t *testing.T, r *RIBManager) {
				t.Helper()
				grSourceCommandRun(t, r, "retain-routes", attachLevelSource, attachLevelConnection,
					"on-down", "families", "ipv4/unicast")
				grSourceCommandRun(t, r, "mark-stale", attachLevelSource, attachLevelConnection, "restart-time", "0")
			},
			attach: func(t *testing.T, r *RIBManager, community string) {
				t.Helper()
				grSourceCommandRun(t, r, "attach-community", attachLevelSource, attachLevelConnection,
					"family", "ipv4/unicast", "community", community)
			},
		},
	}
	communities := []struct {
		name  string
		hex   string
		level uint8
		step  BestStep
		best  string
	}{
		{"llgr-stale", "ffff0006", storage.DepreferenceThreshold, BestStepStale, "192.0.2.2"},
		{"ordinary", "fde80064", 1, BestStepLocalPref, "192.0.2.1"},
		{"no-llgr", "ffff0007", 1, BestStepLocalPref, "192.0.2.1"},
	}
	for _, command := range commands {
		for _, tc := range communities {
			t.Run(command.name+"/"+tc.name, func(t *testing.T) {
				r := attachLevelRIB(t, command.mark)
				requireAttachLevel(t, r, attachLevelStale, 1, nil)
				requireAttachLevel(t, r, attachLevelFresh, storage.StaleLevelFresh, nil)
				community, err := hex.DecodeString(tc.hex)
				require.NoError(t, err)

				command.attach(t, r, tc.hex)

				requireAttachLevel(t, r, attachLevelStale, tc.level, community)
				requireAttachLevel(t, r, attachLevelFresh, storage.StaleLevelFresh, nil)
				explanation := selfAttachWinner(t, r, attachLevelNLRI(attachLevelStale))
				require.Equal(t, tc.step, explanation.Steps[0].Step)
				require.Equal(t, tc.best, explanation.Winner.PeerAddr)
			})
		}
	}
}
