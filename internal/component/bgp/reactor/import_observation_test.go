// Design: docs/architecture/plugin/rib-storage-design.md -- original received UPDATEs.
package reactor

import (
	"bytes"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/importobserve"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

type preImportTestBus struct{}

func (*preImportTestBus) Emit(string, string, any) (int, error)      { return 0, nil }
func (*preImportTestBus) Subscribe(string, string, func(any)) func() { return func() {} }

// TestPreImportObservationPrecedesPolicyRewrite proves the receive entry
// point reaches the observer before the ingress step edits the UPDATE.
// Accepted delivery still sees only the rewritten payload. The observation
// names the remote AS the session negotiated, which `show rib bgp |
// limit asn <N> | pre-policy` selects by.
func TestPreImportObservationPrecedesPolicyRewrite(t *testing.T) {
	addr := netip.MustParseAddr("192.0.2.9")
	enc := bgpctx.EncodingContextForASN4(true)
	ctxID, err := bgpctx.Registry.Register(enc)
	require.NoError(t, err)
	source := wkPeer(t, addr.String(), 65001, enc, ctxID)
	session := source.newSession()
	session.negotiatedPeerAS.Store(65001)
	source.establishedSession.Store(session)

	attrs := []byte{
		0x40, 1, 1, 0,
		0x40, 2, 6, 2, 1, 0, 0, 0xFD, 0xE9,
		0x40, 3, 4, 192, 0, 2, 9,
		0x80, 4, 4, 0, 0, 0, 100,
	}
	prefix := []byte{24, 198, 51, 100}
	original := buildUpdatePayload(attrs, prefix)
	editedAttrs := bytes.Clone(attrs)
	editedAttrs[len(editedAttrs)-1] = 10
	edited := buildUpdatePayload(editedAttrs, prefix)
	var observed, delivered [][]byte
	bus := &preImportTestBus{}
	stop, err := importobserve.Subscribe(bus, func(observation importobserve.Message) {
		require.Equal(t, session.connectionID, observation.Session.Connection)
		require.Equal(t, rpc.RemoteASOf(65001), observation.Session.AS, "the observation names the negotiated remote AS")
		observed = append(observed, bytes.Clone(observation.Update.Payload()))
	})
	require.NoError(t, err)
	t.Cleanup(stop)
	filter := func(_ filterapi.PeerFilterInfo, _ []byte, _ map[string]any) (bool, []byte) {
		return true, edited
	}
	r := &Reactor{
		clock:               source.clock,
		eventBus:            bus,
		config:              &Config{LocalAS: 65000},
		peers:               map[netip.AddrPort]*Peer{source.Settings().PeerKey(): source},
		recentUpdates:       newRecentUpdateCache(100),
		attrModHandlers:     attrModHandlersWithDefaults(),
		orderedIngressSteps: []orderedIngressStep{{name: "rewrite", inproc: filter}},
		messageReceiver: &testDeliveryReceiver{consumerCount: 1, onReceived: func(_ plugin.PeerInfo, msg bgptypes.RawMessage) {
			delivered = append(delivered, bytes.Clone(msg.WireUpdate.Payload()))
		}},
	}
	wu := wireu.NewWireUpdate(original, ctxID)
	wu.SetSourceID(source.SourceID())
	r.notifyMessageReceiverFrom(source, session, addr, msgtype.TypeUPDATE, original, wu, ctxID, rpc.DirectionReceived,
		BufHandle{ID: noPoolBufID, Buf: original}, nil, "", 0)
	require.Equal(t, [][]byte{original}, observed)
	require.Equal(t, [][]byte{edited}, delivered)
}
