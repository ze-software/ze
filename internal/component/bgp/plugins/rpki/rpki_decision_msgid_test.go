// Design: docs/architecture/plugin/rib-storage-design.md -- Validation eligibility
// Related: rpki.go -- handleStructuredUpdate, handleEvent, validateNLRIs, buildDecisions
package rpki

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bgp "github.com/ze-software/ze/internal/component/bgp"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestRPKIDecisionCarriesEventMessageID validates A-1: bgp-rpki copies the
// incoming UPDATE event's non-zero MessageID, PeerOwner, and ConnectionID into
// every validation decision on both the structured and JSON event paths.
//
// VALIDATES: A-1 -- no in-tree RPKI event path builds a msgID-0 decision when
// the reactor event carries a non-zero MessageID.
// PREVENTS: bgp-rpki emitting unversioned decisions that would be dropped when
// racing ahead of bgp-adj-rib-in ingestion.
func TestRPKIDecisionCarriesEventMessageID(t *testing.T) {
	newPlugin := func(t *testing.T) *rPKIPlugin {
		t.Helper()
		rp := newTestBatchPlugin(t)
		rp.originTracker = newOriginTracker()
		rp.aspaTracker = newASPATracker()
		rp.active.Store(true)
		return rp
	}

	t.Run("structured UPDATE", func(t *testing.T) {
		rp := newPlugin(t)
		ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
		require.NoError(t, err)

		// Minimal IPv4 UPDATE: ORIGIN=IGP, AS_PATH=[65001], NEXT_HOP=192.0.2.1, NLRI=10.0.0.0/24.
		attrs := []byte{
			0x40, 1, 1, 0,
			0x40, 2, 6, 2, 1, 0, 0, 0xfd, 0xe9,
			0x40, 3, 4, 192, 0, 2, 1,
		}
		body := append([]byte{0, 0, 0, byte(len(attrs))}, attrs...)
		body = append(body, 24, 10, 0, 0)
		wu := wireu.NewWireUpdate(body, ctxID)
		attrsWire, err := wu.Attrs()
		require.NoError(t, err)

		rp.handleStructuredUpdate(&rpc.StructuredEvent{
			EventType:    rpc.EventKindUpdate,
			PeerAddress:  "192.0.2.1",
			PeerAS:       rpc.RemoteASOf(65001),
			LocalAS:      65000,
			MessageID:    4242,
			PeerOwner:    1701,
			ConnectionID: 41,
			RawMessage: &bgptypes.RawMessage{
				Type:       msgtype.TypeUPDATE,
				MessageID:  4242,
				WireUpdate: wu,
				AttrsWire:  attrsWire,
			},
		})

		require.Len(t, rp.validateCh, 1)
		req := <-rp.validateCh
		decisions := rp.buildDecisions([]validationRequest{req})
		require.Len(t, decisions, 1)
		assert.Equal(t, uint64(4242), decisions[0].MsgID)
		assert.Equal(t, uint64(1701), decisions[0].PeerOwner)
		assert.Equal(t, uint64(41), decisions[0].ConnectionID)
	})

	t.Run("JSON UPDATE", func(t *testing.T) {
		rp := newPlugin(t)
		peerRaw, err := json.Marshal(bgp.PeerInfoJSON{
			Remote: bgp.PeerRemoteInfo{Address: "192.0.2.1", AS: 65001},
			Local:  &bgp.PeerLocalInfo{Address: "192.0.2.2", AS: 65000},
		})
		require.NoError(t, err)

		rp.handleEvent(&bgp.Event{
			Message:      &bgp.MessageInfo{Type: rpc.EventKindUpdate, ID: 9001},
			Peer:         peerRaw,
			PeerOwner:    1702,
			ConnectionID: 55,
			ASPath:       []uint32{65001},
			FamilyOps: map[family.Family][]bgp.FamilyOperation{
				family.IPv4Unicast: {
					{Action: routeaction.Add, NextHop: "192.0.2.1", NLRIs: []any{"10.0.1.0/24"}},
				},
			},
		})

		require.Len(t, rp.validateCh, 1)
		req := <-rp.validateCh
		decisions := rp.buildDecisions([]validationRequest{req})
		require.Len(t, decisions, 1)
		assert.Equal(t, uint64(9001), decisions[0].MsgID)
		assert.Equal(t, uint64(1702), decisions[0].PeerOwner)
		assert.Equal(t, uint64(55), decisions[0].ConnectionID)
	})
}
