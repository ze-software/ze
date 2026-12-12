// Design: docs/architecture/plugin/rib-storage-design.md -- bus rib-from-disable and rib-to-disable handling in bgp-adj-rib-in.
package adj_rib_in

import (
	"context"
	"encoding/hex"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/seqmap"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestAdjRIBInSkipsReplayForRIBFromDisabledPeer verifies AC-22: when a peer's
// UP event carries `rib-from-disable`, bgp-adj-rib-in skips both stored-route
// and FlowSpec automatic peer-up replay, still calls signalSessionReady so
// End-of-RIB is not held, and refuses `request bgp adj-rib-in replay peer <peer>`
// naming the peer and the `rib from` line to remove.
//
// VALIDATES: spec design item 6, AC-22 (adj_rib_in/rib.go, source_state.go, rib_commands.go).
// PREVENTS: learned routes or FlowSpec rules reaching a `rib from disable` peer, or EOR stalling.
func TestAdjRIBInSkipsReplayForRIBFromDisabledPeer(t *testing.T) {
	const (
		sourceAddr = "10.0.0.1"
		targetAddr = "10.0.0.2"
	)

	t.Cleanup(func() { ribevents.RegisterFlowSpecLookup(nil, nil, nil, nil) })
	fsFamily := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIFlowSpec}
	fsKey := ribevents.ValidationRoute{
		Peer:         netip.MustParseAddr(sourceAddr),
		PeerOwner:    1,
		ConnectionID: 11,
		Family:       fsFamily,
		NLRI:         string([]byte{0x04, 0x01, 0x18, 0x0a, 0x00, 0x00}),
	}
	ribevents.RegisterFlowSpecLookup(
		func(ribevents.ValidationRoute, uint64) bool { return true },
		func(ribevents.ValidationRoute) bool { return true },
		func(k ribevents.ValidationRoute) (ribevents.FlowSpecPath, bool) {
			if k == fsKey {
				return ribevents.FlowSpecPath{Attributes: []byte{0x40, 0x01, 0x01, 0x00}}, true
			}
			return ribevents.FlowSpecPath{}, false
		},
		func() []ribevents.ValidationRoute { return []ribevents.ValidationRoute{fsKey} },
	)

	newSeededManager := func(t *testing.T) (*AdjRIBInManager, *int, *[]string) {
		t.Helper()
		r := newTestManager(t)
		m := seqmap.New[compactRouteKey, *RawRoute]()
		m.Put(routeKeyFromStrings(family.IPv4Unicast, "198.51.100.0/24", 0), 1, &RawRoute{
			Family: family.IPv4Unicast, AttrHex: "40010100",
			NHopHex: "0a000001", NLRIHex: "18c63364",
			SourceOwner: 1, ConnectionID: 11, MsgID: 1,
		})
		r.ribIn[receivedPeer{address: netip.MustParseAddr(sourceAddr), owner: 1}] = m

		relayed := 0
		r.routeRelayer = func(_ string, routes []rpc.StoredRoute) error {
			relayed += len(routes)
			return nil
		}
		var readyCmds []string
		r.dispatchSessionReady = func(_ context.Context, cmd string) error {
			readyCmds = append(readyCmds, cmd)
			return nil
		}
		return r, &relayed, &readyCmds
	}

	t.Run("structured UP skips stored and FlowSpec replay and signals session ready", func(t *testing.T) {
		r, relayed, readyCmds := newSeededManager(t)
		r.handleStructuredState(&rpc.StructuredEvent{
			EventType:      rpc.EventKindState,
			PeerAddress:    targetAddr,
			PeerOwner:      2,
			ConnectionID:   22,
			State:          rpc.SessionStateUp,
			InitialReplay:  55,
			RIBFromDisable: true,
		})
		assert.Equal(t, 0, *relayed, "no stored route or FlowSpec rule may be replayed to a rib-from-disable peer")
		require.Equal(t, []string{"request peer 10.0.0.2 plugin session ready session 55"}, *readyCmds)

		status, _, err := r.replayCommand([]string{targetAddr})
		assert.Equal(t, statusError, status)
		require.Error(t, err)
		var oe *opererr.Error
		require.ErrorAs(t, err, &oe)
		assert.Contains(t, err.Error(), targetAddr)
		assert.Contains(t, err.Error(), "rib")
		assert.Contains(t, oe.Fix(), "bus { participant")

		// DOWN clears the session fact so a later session without the line can replay.
		r.handleStructuredState(&rpc.StructuredEvent{
			EventType:    rpc.EventKindState,
			PeerAddress:  targetAddr,
			PeerOwner:    2,
			ConnectionID: 22,
			State:        rpc.SessionStateDown,
		})
		assert.False(t, r.peerRIBFromDisabled(netip.MustParseAddr(targetAddr)))
	})

	t.Run("JSON UP skips stored and FlowSpec replay and signals session ready", func(t *testing.T) {
		r, relayed, readyCmds := newSeededManager(t)
		r.handleState(&bgp.Event{
			Type:           "state",
			State:          "up",
			PeerOwner:      2,
			ConnectionID:   23,
			InitialReplay:  56,
			RIBFromDisable: true,
			Peer: mustMarshal(t, bgp.PeerInfoJSON{
				Remote: bgp.PeerRemoteInfo{Address: targetAddr, AS: 65002},
			}),
		})
		assert.Equal(t, 0, *relayed)
		require.Equal(t, []string{"request peer 10.0.0.2 plugin session ready session 56"}, *readyCmds)

		status, _, err := r.replayCommand([]string{targetAddr})
		assert.Equal(t, statusError, status)
		require.Error(t, err)
		assert.Contains(t, err.Error(), targetAddr)
	})
}

// TestStoreTakesNothingFromRIBToDisabledPeer verifies AC-26: a peer whose UP
// carries `rib-to-disable` has any pre-UP routes purged, stores nothing from
// subsequent structured or JSON UPDATEs, ignores validation decisions without
// buffering early decisions or incrementing droppedValidationDecisions, and
// answers `routeEligible == true` so live forwarding is not blocked when RPKI
// validation is active.
//
// VALIDATES: spec design item 9, AC-26 (adj_rib_in/rib.go, source_state.go, rib_eligibility.go).
// PREVENTS: routes from a `rib to disable` peer entering Adj-RIB-In or being blocked by RPKI eligibility.
func TestStoreTakesNothingFromRIBToDisabledPeer(t *testing.T) {
	peerA := netip.MustParseAddr("10.0.0.1")
	peerB := netip.MustParseAddr("10.0.0.2")
	peerC := netip.MustParseAddr("10.0.0.3")

	r := newTestManager(t)
	r.mu.Lock()
	r.validationEnabled = true
	// Seed a pre-UP route for peerA (owner 10) to prove UP with ribToDisable purges it.
	srcA := receivedPeer{address: peerA, owner: 10}
	m := seqmap.New[compactRouteKey, *RawRoute]()
	preKey := routeKeyFromStrings(family.IPv4Unicast, "198.51.100.0/24", 0)
	m.Put(preKey, 1, &RawRoute{
		Family: family.IPv4Unicast, AttrHex: "40010100",
		NHopHex: "0a000001", NLRIHex: "18c63364",
		SourceOwner: 10, ConnectionID: 101, MsgID: 5,
	})
	r.ribIn[srcA] = m
	r.mu.Unlock()

	// UP with rib-to-disable purges the pre-UP route and records the fact.
	r.handleStructuredState(&rpc.StructuredEvent{
		EventType:    rpc.EventKindState,
		PeerAddress:  peerA.String(),
		PeerOwner:    10,
		ConnectionID: 101,
		State:        rpc.SessionStateUp,
		RIBToDisable: true,
	})
	// Normal peer C without rib-to-disable.
	r.handleStructuredState(&rpc.StructuredEvent{
		EventType:    rpc.EventKindState,
		PeerAddress:  peerC.String(),
		PeerOwner:    30,
		ConnectionID: 301,
		State:        rpc.SessionStateUp,
	})

	r.mu.RLock()
	assert.Nil(t, r.ribIn[srcA], "pre-UP routes must be purged when UP carries rib-to-disable")
	r.mu.RUnlock()

	// Deliver a structured UPDATE from peerA: must store nothing.
	body := []byte{0, 0, 0, 14, 0x40, 1, 1, 0, 0x40, 2, 0, 0x40, 3, 4, 10, 0, 0, 1, 24, 203, 0, 113}
	ctxID, _ := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	wu := wireu.NewWireUpdate(body, ctxID)
	attrs, err := wu.Attrs()
	require.NoError(t, err)
	r.handleReceivedStructured(&rpc.StructuredEvent{
		EventType:    rpc.EventKindUpdate,
		PeerAddress:  peerA.String(),
		PeerOwner:    10,
		ConnectionID: 101,
		PeerAS:       rpc.RemoteASOf(65001),
		LocalAS:      65000,
		RawMessage: &bgptypes.RawMessage{
			MessageID:  20,
			WireUpdate: wu,
			AttrsWire:  attrs,
		},
	})

	// Deliver a JSON UPDATE from peerA: must store nothing.
	r.handleReceived(&bgp.Event{
		Type:          "update",
		MsgID:         21,
		PeerOwner:     10,
		ConnectionID:  101,
		Peer:          mustMarshal(t, bgp.PeerInfoJSON{Remote: bgp.PeerRemoteInfo{Address: peerA.String(), AS: 65001}}),
		RawAttributes: hex.EncodeToString(attrs.Packed()),
		FamilyOps: map[family.Family][]bgp.FamilyOperation{
			family.IPv4Unicast: {{Action: routeaction.Add, NextHop: "10.0.0.1", NLRIs: []any{"203.0.113.0/24"}}},
		},
	})

	r.mu.RLock()
	assert.Nil(t, r.ribIn[srcA], "no installed route may be stored for a rib-to-disable peer")
	assert.Empty(t, r.pending, "no pending route may be held for a rib-to-disable peer")
	r.mu.RUnlock()

	routes, _ := r.buildReplayRoutes(peerB, 0, unboundedReplay())
	assert.Empty(t, routes, "replay to peer B must contain nothing from rib-to-disable peer A")

	// Validation decisions for peerA must be ignored with zero early-decision
	// buffering and zero droppedValidationDecisions increment.
	rk := routeKeyFromStrings(family.IPv4Unicast, "203.0.113.0/24", 0)
	r.mu.Lock()
	versionedOutcome := r.applyDecision(srcA, rk, &rpc.ValidationDecision{
		ConnectionID: 101, MsgID: 20, Accept: true, ValState: ValidationValid,
	})
	unversionedOutcome := r.applyDecision(srcA, rk, &rpc.ValidationDecision{
		ConnectionID: 101, MsgID: 0, Accept: true, ValState: ValidationValid,
	})
	earlyLen := len(r.earlyDecisions)
	dropped := r.droppedValidationDecisions
	r.mu.Unlock()
	assert.Equal(t, decisionIgnored, versionedOutcome)
	assert.Equal(t, decisionIgnored, unversionedOutcome)
	assert.Equal(t, 0, earlyLen)
	assert.Equal(t, uint64(0), dropped)

	// routeEligible MUST return true for excluded peerA despite empty ribIn,
	// and false for normal peerC with empty ribIn.
	pfx := netip.MustParsePrefix("203.0.113.0/24")
	assert.True(t, r.routeEligible(ribevents.ValidationRoute{
		Peer: peerA, PeerOwner: 10, ConnectionID: 101, Family: family.IPv4Unicast, Prefix: pfx,
	}, 20), "excluded rib-to-disable peer must remain eligible for live forwarding")
	assert.False(t, r.routeEligible(ribevents.ValidationRoute{
		Peer: peerC, PeerOwner: 30, ConnectionID: 301, Family: family.IPv4Unicast, Prefix: pfx,
	}, 20), "normal peer with empty ribIn stays ineligible")
}
