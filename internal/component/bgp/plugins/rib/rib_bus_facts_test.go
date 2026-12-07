// Design: docs/architecture/plugin/rib-storage-design.md -- bus rib facts, direct-row peer-up split, SelectedHeldBack, and prefix-restricted refresh-selected.
package rib

import (
	"context"
	"encoding/hex"
	"net/netip"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestSentHistoryReplayLeavesDirectRowsToReactor verifies design items 4 & 6:
//   - collectPeerUpReplay skips direct non-selected LocalOrigin rows (owned by
//     the reactor at session up) while retaining forwarded and selected rows;
//   - legacy refresh (peerUp == false, A-1) still collects direct rows;
//   - a peer with `rib-from-disable` gets no peer-up replay, no ROUTE-REFRESH
//     answer, and is skipped by `clear bgp rib out` (outboundResend).
//
// VALIDATES: spec design items 4 & 6, A-1, C-14 (rib_replay.go, rib.go, rib_structured.go, rib_commands.go).
// PREVENTS: bgp-rib replaying direct rows at session up or sending anything to a `rib from disable` peer.
func TestSentHistoryReplayLeavesDirectRowsToReactor(t *testing.T) {
	r := newTestRIBManager(t)
	destAddr := netip.MustParseAddr("192.0.2.10")
	srcAddr := netip.MustParseAddr("192.0.2.20")

	// Bring source peer 2 up with one stored route so forwarded rows are current.
	r.peerMu.Lock()
	r.peerUp[2] = true
	r.peerMeta[2] = &peerMetadata{Address: srcAddr}
	srcRIB := storage.NewPeerRIB(srcAddr.String())
	srcRIB.Insert(family.IPv4Unicast, []byte{0x40, 1, 1, 0}, []byte{24, 198, 51, 102})
	srcRIB.ModifyFamilyEntry(family.IPv4Unicast, []byte{24, 198, 51, 102}, func(e *storage.RouteEntry) {
		e.MsgID = 50
	})
	r.bgpPeers[2] = srcRIB

	// Seed peer 1's Adj-RIB-Out with five distinct row classes:
	//   198.51.100.0/24: reactor-tracked direct LocalOrigin (DirectOrigin=true) -> skipped on peer-up, kept on refresh
	//   198.51.101.0/24: ConfigStatic (LocalOrigin=true, ConfigStatic=true) -> skipped on peer-up, kept on refresh
	//   198.51.102.0/24: forwarded from peer 2 -> kept on peer-up and refresh
	//   198.51.103.0/24: selected LocalOrigin (Selected=true) -> kept on peer-up and refresh
	//   198.51.104.0/24: untracked direct LocalOrigin (e.g. operator direct, DirectOrigin=false) -> kept on peer-up and refresh
	r.peerMeta[1] = &peerMetadata{Address: destAddr}
	setTestRibOutFamilyMap(&r.ribOut, 1, map[family.Family]map[string]*Route{
		family.IPv4Unicast: {
			"198.51.100.0/24": {MsgID: 10, Family: family.IPv4Unicast, Prefix: "198.51.100.0/24", NextHop: "192.0.2.1"},
			"198.51.101.0/24": {MsgID: 11, Family: family.IPv4Unicast, Prefix: "198.51.101.0/24", NextHop: "192.0.2.1"},
			"198.51.102.0/24": {MsgID: 12, Family: family.IPv4Unicast, Prefix: "198.51.102.0/24", NextHop: "192.0.2.20", SourcePeer: srcAddr.String()},
			"198.51.103.0/24": {MsgID: 13, Family: family.IPv4Unicast, Prefix: "198.51.103.0/24", NextHop: "192.0.2.1"},
			"198.51.104.0/24": {MsgID: 14, Family: family.IPv4Unicast, Prefix: "198.51.104.0/24", NextHop: "192.0.2.1"},
		},
	})
	r.ribOut.UpdateFamily(1, family.IPv4Unicast, func(key ribOutKey, entry *ribOutEntry) (bool, bool) {
		switch key.Prefix.String() {
		case "198.51.100.0/24":
			entry.LocalOrigin = true
			entry.DirectOrigin = true
		case "198.51.101.0/24":
			entry.LocalOrigin = true
			entry.ConfigStatic = true
		case "198.51.102.0/24":
			entry.SourceOwner = 2
			entry.SourceMessageID = 50
		case "198.51.103.0/24":
			entry.LocalOrigin = true
			entry.Selected = true
		case "198.51.104.0/24":
			entry.LocalOrigin = true
		}
		return true, false
	})

	peerUpGroups := r.collectPeerUpReplay(1, true)
	refreshGroups := r.collectGroupedRibOutRoutesForFamily(1, family.IPv4Unicast)
	r.peerMu.Unlock()

	collectPrefixes := func(groups []replayGroup) []string {
		var out []string
		for _, g := range groups {
			out = append(out, g.Prefixes...)
		}
		return out
	}
	peerUpPrefixes := collectPrefixes(peerUpGroups)
	assert.NotContains(t, peerUpPrefixes, "198.51.100.0/24", "reactor-tracked direct row must be left to reactor at session up")
	assert.NotContains(t, peerUpPrefixes, "198.51.101.0/24", "config-static row must be left to reactor at session up")
	assert.Contains(t, peerUpPrefixes, "198.51.102.0/24", "forwarded row must remain in peer-up replay")
	assert.Contains(t, peerUpPrefixes, "198.51.103.0/24", "selected row must remain in peer-up replay")
	assert.Contains(t, peerUpPrefixes, "198.51.104.0/24", "untracked operator direct row must remain in peer-up replay")

	refreshPrefixes := collectPrefixes(refreshGroups)
	assert.Contains(t, refreshPrefixes, "198.51.100.0/24", "legacy refresh (A-1) must keep direct rows")
	assert.Contains(t, refreshPrefixes, "198.51.102.0/24")
	assert.Contains(t, refreshPrefixes, "198.51.104.0/24")

	// Now exercise a peer with `rib-from-disable`: UP sends zero routes,
	// ROUTE-REFRESH (structured & JSON) sends nothing, and outboundResend skips it.
	var updates []string
	var dispatched []string
	r.updateHook = func(cmd string, _ map[string]any) { updates = append(updates, cmd) }
	r.dispatchHook = func(cmd string) { dispatched = append(dispatched, cmd) }

	// Prior session so seenBefore becomes true.
	r.handleStructuredState(&rpc.StructuredEvent{
		PeerAddress: destAddr.String(), PeerOwner: 1, DestinationSession: 10, State: rpc.SessionStateUp, RIBFromDisable: true,
	})
	r.handleStructuredState(&rpc.StructuredEvent{
		PeerAddress: destAddr.String(), PeerOwner: 1, DestinationSession: 10, State: rpc.SessionStateDown,
	})
	updates, dispatched = nil, nil

	// Re-establish with rib-from-disable and an InitialReplay token: zero route
	// updates, still signals session ready to lower any replay fence.
	r.handleStructuredState(&rpc.StructuredEvent{
		PeerAddress: destAddr.String(), PeerOwner: 1, DestinationSession: 11,
		InitialReplay: 11, State: rpc.SessionStateUp, RIBFromDisable: true,
	})
	assert.Empty(t, updates, "rib-from-disable peer must receive no peer-up route replay")
	assert.Equal(t, []string{"request peer 192.0.2.10 plugin session ready session 11"}, dispatched)

	updates, dispatched = nil, nil
	// Structured ROUTE-REFRESH with RIBFromDisable must be ignored.
	r.handleRefreshStructured(&rpc.StructuredEvent{
		PeerAddress: destAddr.String(), PeerOwner: 1, DestinationSession: 11,
		RIBFromDisable: true,
		RawMessage:     &bgptypes.RawMessage{RawBytes: []byte{0, 1, 0, 1}},
	})
	// JSON ROUTE-REFRESH (even without flag on event, peer session remembers it) must be ignored.
	r.handleRefresh(&Event{
		PeerOwner:          1,
		DestinationSession: 11,
		AFI:                family.AFIIPv4,
		SAFI:               family.SAFIUnicast,
		Peer:               mustMarshal(t, map[string]any{"remote": map[string]any{"address": destAddr.String(), "as": uint32(65001)}}),
	})
	assert.Empty(t, updates, "rib-from-disable peer must receive no refresh routes from bgp-rib")
	assert.Empty(t, dispatched, "rib-from-disable peer must receive no refresh markers from bgp-rib")

	// clear bgp rib out (outboundResend) must skip the rib-from-disable peer.
	res, ok := r.outboundResend(destAddr.String(), "").(map[string]any)
	require.True(t, ok)
	assert.Equal(t, 0, res["peers"])
	assert.Equal(t, 0, res["resent"])
	assert.Empty(t, updates)
}

// TestSelectedHeldBackAndPrefixRefreshSelected verifies design item 5 and C-15:
//   - rpc.SelectedHeldBack settles cleanly without panic or retry loop, keeps
//     acknowledged[key].possible == true and heldBack == true, and reports
//     Announced=0 with RouteAdmissionSelected for a held-back local origin;
//   - prefix-restricted `request bgp rib refresh-selected ... prefix <key>`
//     re-offers ONLY the named key(s) with NO BoRR and NO EoRR, clearing
//     heldBack on write, and leaves keys with no RIB winner unwritten.
//
// VALIDATES: spec design item 5, C-15 (rib_selected_dispatch.go, rib_origins.go, rib_selected_refresh.go, rib_commands.go).
// PREVENTS: SelectedHeldBack panicking or spinning, or hand-back emitting BoRR/EoRR or re-sending unrelated prefixes.
func TestSelectedHeldBackAndPrefixRefreshSelected(t *testing.T) {
	ctx := selectedDispatchContext(t)
	peer := netip.MustParseAddr("192.0.2.90")
	const (
		owner   uint64 = 7
		session uint64 = 901
	)

	routeP1 := selectedDispatchRoute(1, 101) // 198.18.1.0/24
	routeP2 := selectedDispatchRoute(2, 102) // 198.18.2.0/24

	var (
		mu             sync.Mutex
		heldBackActive = true
		sentKeys       []string
		markerCalls    int
	)
	send := func(_ context.Context, input rpc.SelectRoutesInput) (*rpc.SelectRoutesOutput, error) {
		mu.Lock()
		defer mu.Unlock()
		out := &rpc.SelectRoutesOutput{Results: make([]rpc.SelectedRouteResult, len(input.Routes))}
		for i, rt := range input.Routes {
			k := hex.EncodeToString(rt.KeyNLRI)
			sentKeys = append(sentKeys, k)
			outcome := rpc.SelectedWritten
			if heldBackActive && k == hex.EncodeToString(routeP1.keyNLRI) {
				outcome = rpc.SelectedHeldBack
			}
			out.Results[i] = rpc.SelectedRouteResult{
				Family: rt.Family, KeyNLRI: rt.KeyNLRI,
				Revision: rt.Revision, CurrentRevision: rt.Revision, Outcome: outcome,
			}
		}
		return out, nil
	}
	refreshMarkers := func(_ context.Context, input rpc.SelectRefreshInput) (*rpc.SelectRefreshOutput, error) {
		mu.Lock()
		markerCalls++
		mu.Unlock()
		return &rpc.SelectRefreshOutput{
			Destination:        input.Destination,
			PeerOwner:          input.PeerOwner,
			DestinationSession: input.DestinationSession,
			Family:             input.Family,
			Action:             input.Action,
			Outcome:            rpc.SelectedRefreshWritten,
		}, nil
	}

	d, err := newSelectedDispatch(ctx, send, nil, nil)
	require.NoError(t, err)
	require.NoError(t, d.setRefreshSender(refreshMarkers))
	t.Cleanup(func() { require.NoError(t, d.stop(ctx)) })

	r := newTestRIBManager(t)
	r.selectedDispatch = d
	r.handleStructuredState(&rpc.StructuredEvent{
		PeerAddress:         peer.String(),
		PeerOwner:           owner,
		DestinationSession:  session,
		State:               rpc.SessionStateUp,
		SelectedDestination: true,
	})

	require.NoError(t, d.publish(&routeP1))
	require.NoError(t, d.publish(&routeP2))
	require.NoError(t, d.barrier(ctx, peer))

	// Verify P1 settled as heldBack with possible=true and no retry loop.
	d.mu.Lock()
	dest := d.destinations[selectedDestinationID{peer: peer, session: session}]
	require.NotNil(t, dest)
	ackP1 := dest.acknowledged[routeP1.key]
	ackP2 := dest.acknowledged[routeP2.key]
	require.True(t, ackP1.possible, "held-back key must retain possible=true for hand-back/withdrawal")
	require.True(t, ackP1.heldBack, "held-back key must record heldBack=true")
	require.True(t, ackP2.possible)
	require.False(t, ackP2.heldBack)
	require.Empty(t, dest.pending, "held-back key must settle without spinning in pending")
	d.mu.Unlock()

	// Verify originResult reports Announced=0 and RouteAdmissionSelected when a
	// selected local origin settles with SelectedHeldBack.
	scope := originScope{peer: peer, owner: owner}
	origKey := selectedDispatchRoute(9, 0)
	origID := originIdentity{
		producer: rpc.OriginProducer{Kind: rpc.OriginProducerProcess, Name: "script-a"},
		kind:     rpc.OriginSourceLocalBGP,
	}
	origInput := rpc.OriginIntakeInput{
		Producer:      origID.producer,
		Source:        rpc.OriginSource{Kind: rpc.OriginSourceLocalBGP},
		Destination:   peer.String(),
		PeerOwner:     owner,
		OriginReceipt: 777,
		Route: rpc.OriginBuild{
			Family:  family.IPv4Unicast.String(),
			KeyNLRI: origKey.keyNLRI,
		},
	}
	d.mu.Lock()
	d.origins[origKey.key] = map[originIdentity]map[originScope]*originContribution{
		origID: {scope: {input: origInput}},
	}
	d.scoped[scope] = map[advertiseKey]originScopedWinner{
		origKey.key: {current: &selectedScopedRoute{wire: rpc.SelectedRoute{Revision: 42, OriginReceipt: 777}}},
	}
	dest.acknowledged[origKey.key] = selectedAcknowledgment{revision: 42, possible: true, heldBack: true}
	d.mu.Unlock()
	originOut, err := d.originResult(scope, origKey.key, origID, origInput, true)
	require.NoError(t, err)
	assert.Equal(t, uint32(0), originOut.Announced, "held-back origin must not claim an on-wire announcement")
	require.Len(t, originOut.Admissions, 1)
	assert.Equal(t, rpc.RouteAdmissionSelected, originOut.Admissions[0].Disposition)
	// Clean up synthetic origin before prefix refresh assertions.
	d.mu.Lock()
	delete(d.origins, origKey.key)
	delete(d.scoped[scope], origKey.key)
	delete(dest.acknowledged, origKey.key)
	d.mu.Unlock()

	// Now direct route withdraws: clear heldBackActive and issue prefix-restricted
	// refresh-selected for P1 using CIDR form, then again using hex native form.
	mu.Lock()
	heldBackActive = false
	sentKeys = nil
	mu.Unlock()

	status, _, err := r.refreshSelectedCommand(ribevents.RefreshSelectedCommand, []string{
		peer.String(), "owner", "7", "session", "901", "family", "ipv4/unicast",
		ribevents.RefreshSelectedPrefixArgument, "198.18.1.0/24",
	})
	require.NoError(t, err)
	assert.Equal(t, statusDone, status)

	mu.Lock()
	assert.Equal(t, 0, markerCalls, "prefix-restricted refresh-selected must emit no BoRR/EoRR")
	assert.Equal(t, []string{hex.EncodeToString(routeP1.keyNLRI)}, sentKeys, "only P1 must be re-sent")
	sentKeys = nil
	mu.Unlock()

	d.mu.Lock()
	ackP1After := dest.acknowledged[routeP1.key]
	d.mu.Unlock()
	assert.True(t, ackP1After.possible)
	assert.False(t, ackP1After.heldBack, "fresh write on hand-back must clear heldBack")

	// Hex-encoded native NLRI key form must match the same prefix.
	status, _, err = r.refreshSelectedCommand(ribevents.RefreshSelectedCommand, []string{
		peer.String(), "owner", "7", "session", "901", "family", "ipv4/unicast",
		ribevents.RefreshSelectedPrefixArgument, hex.EncodeToString(routeP1.keyNLRI),
	})
	require.NoError(t, err)
	assert.Equal(t, statusDone, status)
	mu.Lock()
	assert.Equal(t, 0, markerCalls)
	assert.Equal(t, []string{hex.EncodeToString(routeP1.keyNLRI)}, sentKeys)
	sentKeys = nil
	mu.Unlock()

	// Prefix with NO current RIB winner must settle as done without writing anything.
	status, _, err = r.refreshSelectedCommand(ribevents.RefreshSelectedCommand, []string{
		peer.String(), "owner", "7", "session", "901", "family", "ipv4/unicast",
		ribevents.RefreshSelectedPrefixArgument, "198.18.3.0/24",
	})
	require.NoError(t, err)
	assert.Equal(t, statusDone, status)
	mu.Lock()
	assert.Equal(t, 0, markerCalls)
	assert.Empty(t, sentKeys, "absent prefix must be left unwritten so reactor emits held-back withdrawal")
	mu.Unlock()

	// Invalid trailing prefix grammar must be refused with opererr.
	for _, badArgs := range [][]string{
		{peer.String(), "owner", "7", "session", "901", "family", "ipv4/unicast", "prefix"},
		{peer.String(), "owner", "7", "session", "901", "family", "ipv4/unicast", "bogus", "198.18.1.0/24"},
		{peer.String(), "owner", "7", "session", "901", "family", "ipv4/unicast", "prefix", "not-a-key!"},
	} {
		st, _, cmdErr := r.refreshSelectedCommand(ribevents.RefreshSelectedCommand, badArgs)
		assert.Equal(t, statusError, st)
		var oe *opererr.Error
		require.ErrorAs(t, cmdErr, &oe)
	}
}
