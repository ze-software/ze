// Design: docs/architecture/api/process-protocol.md -- bus rib event facts and peer-up delivery tracking.
package server

import (
	"net/netip"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp"
	"github.com/ze-software/ze/internal/component/bgp/format"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

type recordingPeerUpTracker struct {
	events []string
	// onAck, when not nil, runs at the end of each AcknowledgeProcessPeerUp.
	onAck func()
}

func (r *recordingPeerUpTracker) ExpectPeerUp(name string) {
	r.events = append(r.events, "expect:"+name)
}

func (r *recordingPeerUpTracker) AcknowledgePeerUp(name string) {
	r.events = append(r.events, "ack-barrier:"+name)
}

func (r *recordingPeerUpTracker) PeerUpRefused() {
	r.events = append(r.events, "refused")
}

func (r *recordingPeerUpTracker) BeginPeerUpDelivery(name string) {
	r.events = append(r.events, "begin:"+name)
}

func (r *recordingPeerUpTracker) EndPeerUpDelivery(name string) {
	r.events = append(r.events, "end:"+name)
}

func (r *recordingPeerUpTracker) AcknowledgeProcessPeerUp(name string) {
	r.events = append(r.events, "ack-proc:"+name)
	if r.onAck != nil {
		r.onAck()
	}
}

func (r *recordingPeerUpTracker) ForgetProcessPeerUp(name string) {
	r.events = append(r.events, "forget-proc:"+name)
}

// TestStateProjectionCarriesLearnedReplayFact verifies that peer-level
// `rib-from-disable` and `rib-to-disable` facts project onto UP state events
// (and `rib-from-disable` onto received ROUTE-REFRESH events) across structured,
// JSON, and text encodings, and clear on DOWN or uncaptured sessions.
//
// VALIDATES: spec design items 6 & 9 (selected_state.go, events.go, format/, event.go).
// PREVENTS: bus rib facts being dropped when SelectedOwner is empty or leaking across DOWN.
func TestStateProjectionCarriesLearnedReplayFact(t *testing.T) {
	base := &plugin.PeerInfo{
		Name:               "migrated-peer",
		Address:            netip.MustParseAddr("192.0.2.10"),
		LocalAddress:       netip.MustParseAddr("192.0.2.1"),
		LocalAS:            65000,
		PeerAS:             rpc.RemoteASOf(65001),
		PeerOwner:          17,
		ConnectionID:       29,
		DestinationSession: 42,
		SelectedOwner:      "",
		RIBFromDisable:     true,
		RIBToDisable:       true,
	}

	t.Run("UP projects both facts even without an ordinary owner", func(t *testing.T) {
		up := selectedStatePeer(base, "bgp-adj-rib-in", rpc.SessionStateUp, "")
		assert.True(t, up.RIBFromDisable)
		assert.True(t, up.RIBToDisable)
		assert.False(t, up.OrdinaryReplayOwned)
		assert.False(t, up.SelectedDestination)

		se := getStructuredStateEvent(&up, rpc.SessionStateUp, "", nil)
		defer rpc.PutStructuredEvent(se)
		assert.True(t, se.RIBFromDisable)
		assert.True(t, se.RIBToDisable)
		assert.False(t, se.OrdinaryReplayOwned)

		jsonBytes := format.AppendStateChange(nil, &up, rpc.SessionStateUp, "", nil, plugin.EncodingJSON)
		parsed, err := bgp.ParseEvent(jsonBytes)
		require.NoError(t, err)
		assert.True(t, parsed.RIBFromDisable)
		assert.True(t, parsed.RIBToDisable)
		assert.False(t, parsed.OrdinaryReplayOwned)

		textLine := string(format.AppendStateChange(nil, &up, rpc.SessionStateUp, "", nil, plugin.EncodingText))
		assert.Contains(t, textLine, " rib-from-disable true")
		assert.Contains(t, textLine, " rib-to-disable true")
	})

	t.Run("DOWN and uncaptured sessions clear both facts", func(t *testing.T) {
		down := selectedStatePeer(base, "bgp-adj-rib-in", rpc.SessionStateDown, "closed")
		assert.False(t, down.RIBFromDisable)
		assert.False(t, down.RIBToDisable)

		uncaptured := *base
		uncaptured.DestinationSession = 0
		upUncaptured := selectedStatePeer(&uncaptured, "bgp-adj-rib-in", rpc.SessionStateUp, "")
		assert.False(t, upUncaptured.RIBFromDisable)
		assert.False(t, upUncaptured.RIBToDisable)

		jsonBytes := format.AppendStateChange(nil, &down, rpc.SessionStateDown, "closed", nil, plugin.EncodingJSON)
		assert.NotContains(t, string(jsonBytes), "rib-from-disable")
		assert.NotContains(t, string(jsonBytes), "rib-to-disable")
	})

	t.Run("received ROUTE-REFRESH carries rib-from-disable across all formats", func(t *testing.T) {
		rrPeer := selectedRefreshPeer(base, "bgp-rib", rpc.DirectionReceived)
		assert.True(t, rrPeer.RIBFromDisable)
		assert.False(t, rrPeer.RIBToDisable)
		assert.False(t, rrPeer.SelectedDestination)

		sentRRPeer := selectedRefreshPeer(base, "bgp-rib", rpc.DirectionSent)
		assert.False(t, sentRRPeer.RIBFromDisable)

		msg := &bgptypes.RawMessage{
			Type:      msgtype.TypeROUTEREFRESH,
			Direction: rpc.DirectionReceived,
			MessageID: 101,
		}
		se := getStructuredEvent(&rrPeer, msg)
		defer rpc.PutStructuredEvent(se)
		assert.True(t, se.RIBFromDisable)
		assert.False(t, se.RIBToDisable)

		decoded := format.DecodedRouteRefresh{
			SubtypeName: "refresh",
			Family:      family.IPv4Unicast,
		}
		enc := format.NewJSONEncoder("")
		jsonStr := enc.RouteRefresh(&rrPeer, decoded, rpc.DirectionReceived, 101)
		parsed, err := bgp.ParseEvent([]byte(jsonStr))
		require.NoError(t, err)
		assert.True(t, parsed.RIBFromDisable)
		assert.False(t, parsed.RIBToDisable)

		textStr := string(format.AppendRouteRefresh(nil, &rrPeer, decoded, rpc.DirectionReceived, 101))
		assert.Contains(t, textStr, " rib-from-disable true")
		assert.False(t, strings.Contains(textStr, "rib-to-disable"))
	})
}

// TestDeliverPeerStateTracksPerProcessUpDelivery verifies that deliverPeerState
// brackets each process's UP delivery with BeginPeerUpDelivery / EndPeerUpDelivery
// and records AcknowledgeProcessPeerUp on success, even when the process declares
// no PeerUpBarrier.
//
// VALIDATES: spec cluster 7 (peerUpProcessTracker in bgp/server/events.go).
// PREVENTS: origin offers before bgp-rib admits a session racing ahead, or a
// plugin announcing from its own peer-up handler deadlocking against bgp-rib.
func TestDeliverPeerStateTracksPerProcessUpDelivery(t *testing.T) {
	snapshot := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snapshot) })
	obs := make(chan selectedStateObservation, 4)
	proc := selectedStateBridgeProcess(t, "test-peer-up-tracker-proc", obs)

	tracker := &recordingPeerUpTracker{}
	peer := &plugin.PeerInfo{
		Name:               "peer1",
		Address:            netip.MustParseAddr("192.0.2.20"),
		LocalAddress:       netip.MustParseAddr("192.0.2.1"),
		LocalAS:            65000,
		PeerAS:             rpc.RemoteASOf(65001),
		DestinationSession: 51,
		PeerUpReceipt:      tracker,
	}

	srv := newTestServer(t)
	var fmtCache formatCache
	var scratch [512]byte
	deliverPeerState(srv, peer, []*process.Process{proc}, nil, rpc.SessionStateUp, "", false, &fmtCache, &scratch)

	require.Equal(t, []string{
		"begin:test-peer-up-tracker-proc",
		"end:test-peer-up-tracker-proc",
		"ack-proc:test-peer-up-tracker-proc",
	}, tracker.events)

	tracker.events = nil
	deliverPeerState(srv, peer, []*process.Process{proc}, nil, rpc.SessionStateDown, "closed", false, &fmtCache, &scratch)
	assert.Empty(t, tracker.events, "DOWN delivery must not invoke UP process tracking")
}

// TestDeliverPeerStateForgetsAnEndedProcess verifies that an acknowledgement is
// dropped again when the process's runtime cleanup begins right after it.
//
// VALIDATES: the order in deliverPeerState: acknowledge, read whether the cleanup
// began, forget.
// PREVENTS: a process that ends right after it handled a state up staying listed
// as told, so that its replacement is never told of that session.
func TestDeliverPeerStateForgetsAnEndedProcess(t *testing.T) {
	const name = "test-peer-up-ended-proc"
	snapshot := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snapshot) })
	proc := selectedStateBridgeProcess(t, name, make(chan selectedStateObservation, 4))

	// The cleanup begins as soon as the acknowledgement is recorded, so a
	// delivery that read the flag before it acknowledged forgets nothing.
	tracker := &recordingPeerUpTracker{}
	tracker.onAck = func() { proc.RunRuntimeCleanupOnce(func() {}) }
	peer := &plugin.PeerInfo{
		Name:               "peer1",
		Address:            netip.MustParseAddr("192.0.2.20"),
		LocalAddress:       netip.MustParseAddr("192.0.2.1"),
		LocalAS:            65000,
		PeerAS:             rpc.RemoteASOf(65001),
		DestinationSession: 51,
		PeerUpReceipt:      tracker,
	}
	var fmtCache formatCache
	var scratch [512]byte
	deliverPeerState(newTestServer(t), peer, []*process.Process{proc}, nil, rpc.SessionStateUp, "", false, &fmtCache, &scratch)

	require.Equal(t, []string{"begin:" + name, "end:" + name, "ack-proc:" + name, "forget-proc:" + name}, tracker.events)
}
