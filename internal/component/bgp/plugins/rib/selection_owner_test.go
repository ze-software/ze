// Design: docs/architecture/plugin/rib-storage-design.md -- RFC 4724 Section 4.1: which session an event of a hold belongs to
// Related: selection_deferral.go -- onPeerNegotiated, onPeerEOR, onPeerDown
// Related: selection_reload_test.go -- reloadRig, the running hold that the tests use
package rib

import (
	"fmt"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// ownerRail delivers the End-of-RIB and the down of one session to bgp-rib in one
// event form.
type ownerRail struct {
	endOfRIB func(t *testing.T, rp *ribPlugin, owner uint64, peer netip.Addr)
	down     func(t *testing.T, rp *ribPlugin, owner uint64, peer netip.Addr)
}

var ownerRails = map[string]ownerRail{
	"text": {
		endOfRIB: func(_ *testing.T, rp *ribPlugin, owner uint64, peer netip.Addr) {
			rp.dispatchText(fmt.Sprintf(`{"type":"bgp","bgp":{"message":{"type":"eor"},"peer":{"remote":{"address":"%s","as":65001}},"peer-owner":%d,"eor":{"family":"ipv4/unicast"}}}`, peer, owner))
		},
		down: func(_ *testing.T, rp *ribPlugin, owner uint64, peer netip.Addr) {
			rp.dispatchText(fmt.Sprintf(`{"type":"state","peer-owner":%d,"destination-session":"9","peer":{"address":"%s","remote":{"address":"%s","as":65001}},"state":"down"}`, owner, peer, peer))
		},
	},
	"structured": {
		endOfRIB: func(t *testing.T, rp *ribPlugin, owner uint64, peer netip.Addr) {
			t.Helper()
			event := vrfLeakUpdateEvent(t, "", owner, 1, peer, netip.MustParseAddr("198.51.100.1"), netip.MustParsePrefix("10.171.0.0/24"))
			msg, ok := event.RawMessage.(*bgptypes.RawMessage)
			require.True(t, ok)
			ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
			require.NoError(t, err)
			// RFC 4724 Section 2: "An UPDATE message with no reachable Network Layer
			// Reachability Information (NLRI) and empty withdrawn NLRI is specified as
			// the End-of-RIB marker".
			msg.WireUpdate, msg.AttrsWire = wireu.NewWireUpdate([]byte{0, 0, 0, 0}, ctxID), nil
			rp.dispatchStructured(event)
		},
		down: func(_ *testing.T, rp *ribPlugin, owner uint64, peer netip.Addr) {
			rp.dispatchStructured(&rpc.StructuredEvent{
				EventType: rpc.EventKindState, PeerOwner: owner, DestinationSession: 9,
				PeerAddress: peer.String(), State: rpc.SessionStateDown,
			})
		},
	},
}

func negotiateOwner(rp *ribPlugin, owner uint64, peer netip.Addr) {
	rp.dispatchText(fmt.Sprintf(`{"type":"bgp","bgp":{"message":{"type":"negotiated"},"peer":{"remote":{"address":"%s","as":65001}},"peer-owner":%d,"negotiated":{"families":["ipv4/unicast"],"graceful-restart":{"restart-state":false,"restart-time":120}}}}`, peer, owner))
}

// TestHoldIgnoresEventsOfReplacedPeer proves that a hold counts only the events of
// the session that negotiated last. A reload replaced the neighbor, and the old Peer
// delivers its last events after the new one negotiated.
//
// VALIDATES: a late End-of-RIB and a late negotiated event of the old Peer release
// nothing and forget nothing, a late down does not forget the new session, and the
// End-of-RIB of the new session ends the hold. This holds for the text and the
// structured event form. A down of the new session itself is still obeyed.
//
// PREVENTS: a router that selects routes before the neighbor sent its table again,
// and one that waits for the whole bound although the neighbor did.
func TestHoldIgnoresEventsOfReplacedPeer(t *testing.T) {
	peer := netip.MustParseAddr("192.0.2.91")
	// The two owners are one apart above 2^53, where a float64 cannot tell them apart.
	const oldOwner uint64 = 1 << 53
	const newOwner = oldOwner + 1

	for name, rail := range ownerRails {
		start := func(t *testing.T) (*reloadRig, *RIBManager) {
			t.Helper()
			newSelectionLog(t)
			rig := newReloadRig(t, deferralSpec{maxDelay: "120", peer: peer.String()}, nil)
			negotiateOwner(rig.rp, oldOwner, peer)
			negotiateOwner(rig.rp, newOwner, peer)
			main := deferralManager(t, rig.rp, "")
			require.True(t, main.selectionDefer.isHolding())
			return rig, main
		}
		t.Run(name+", late End-of-RIB", func(t *testing.T) {
			rig, main := start(t)
			rail.endOfRIB(t, rig.rp, oldOwner, peer)
			require.True(t, main.selectionDefer.isHolding(), "the new session still owes its End-of-RIB")
			rail.endOfRIB(t, rig.rp, newOwner, peer)
			assert.False(t, main.selectionDefer.isHolding())
		})
		t.Run(name+", late down", func(t *testing.T) {
			rig, main := start(t)
			rail.down(t, rig.rp, oldOwner, peer)
			rail.endOfRIB(t, rig.rp, newOwner, peer)
			assert.False(t, main.selectionDefer.isHolding(), "the new session sent its End-of-RIB")
		})
		t.Run(name+", late negotiated", func(t *testing.T) {
			rig, main := start(t)
			negotiateOwner(rig.rp, oldOwner, peer)
			rail.endOfRIB(t, rig.rp, newOwner, peer)
			assert.False(t, main.selectionDefer.isHolding(), "the new session sent its End-of-RIB")
		})
		t.Run(name+", down of the new session", func(t *testing.T) {
			rig, main := start(t)
			rail.down(t, rig.rp, newOwner, peer)
			rail.endOfRIB(t, rig.rp, newOwner, peer)
			require.True(t, main.selectionDefer.isHolding(), "a session that ended owes a new marker")
			// The same Peer connects again.
			negotiateOwner(rig.rp, newOwner, peer)
			rail.endOfRIB(t, rig.rp, newOwner, peer)
			assert.False(t, main.selectionDefer.isHolding())
		})
		t.Run(name+", End-of-RIB with no owner", func(t *testing.T) {
			rig, main := start(t)
			rail.endOfRIB(t, rig.rp, 0, peer)
			require.True(t, main.selectionDefer.isHolding(), "an event that names no session counts for none")
			rig.clk.Add(120 * time.Second)
			assert.False(t, main.selectionDefer.isHolding(), "the bound still ends the hold")
		})
	}
}
