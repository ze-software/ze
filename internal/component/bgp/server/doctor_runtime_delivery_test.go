// Design: docs/architecture/doctor-and-health-checks.md -- the recipient named by BGP doctor is the actual delivery recipient.
package server

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/format"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

type cacheDeliveryProbe map[string]bool

func (p cacheDeliveryProbe) NoteCacheDelivery(_ uint64, name string, reserved bool) {
	if reserved {
		p[name] = true
	} else {
		delete(p, name)
	}
}

// VALIDATES: both delivery routes name a retained UPDATE's actual cache
// recipients. A subscribed consumer excluded by the graph and an ordinary
// subscriber that received the same UPDATE neither owe an acknowledgement.
func TestDoctorCacheDeliveryRecipients(t *testing.T) {
	srv := newTestServer(t)
	peer := testPeerInfo()
	for _, name := range []string{"owed", "observer", "excluded"} {
		proc, conn := newTestProcWithConn(t, name)
		proc.SetCacheConsumer(name != "observer")
		srv.Subscriptions().Add(proc, &pluginserver.Subscription{
			Namespace: events.LookupNamespaceID(bgpevents.Namespace),
			EventType: events.LookupEventTypeID(bgpevents.EventUpdate), Direction: events.DirReceived,
		})
		go mockPluginResponder(t.Context(), conn, 0)
	}
	attachForDelivery(t, srv, peer, "owed", "observer")
	encoder := format.NewJSONEncoder("test")
	for _, batch := range []bool{false, true} {
		names := cacheDeliveryProbe{}
		msg := bgptypes.RawMessage{MessageID: 1, Type: msgtype.TypeUPDATE, Direction: rpc.DirectionReceived,
			RawBytes: []byte{0, 0, 0, 0}, CacheDelivery: names}
		if batch {
			require.Equal(t, []int{1}, onMessageBatchReceived(srv, encoder, peer, []bgptypes.RawMessage{msg}))
		} else {
			require.Equal(t, 1, onMessageReceived(srv, encoder, peer, msg))
		}
		require.Equal(t, cacheDeliveryProbe{"owed": true}, names)
	}
}

type peerUpProbe struct {
	expected []string
	accepted []string
	refused  bool
}

func (p *peerUpProbe) ExpectPeerUp(name string)      { p.expected = append(p.expected, name) }
func (p *peerUpProbe) AcknowledgePeerUp(name string) { p.accepted = append(p.accepted, name) }
func (p *peerUpProbe) PeerUpRefused()                { p.refused = true }

// VALIDATES: the report follows this physical UP event's own receipt and a
// failed delivery keeps its endpoint name even after the count is lowered.
func TestDoctorPeerUpDeliveryRecipients(t *testing.T) {
	barrier, plain := registerBarrierTestPlugins(t)
	for _, fail := range []bool{false, true} {
		srv, _ := newBarrierTestServer(t)
		peer := testPeerInfo()
		receipt := &peerUpProbe{}
		peer.PeerUpReceipt = receipt
		for _, name := range []string{barrier, plain} {
			proc, conn := newTestProcWithConn(t, name)
			subscribeState(srv, proc)
			if name == barrier && fail {
				require.NoError(t, conn.Close())
			} else {
				go mockPluginResponder(t.Context(), conn, 0)
			}
		}
		attachForDelivery(t, srv, peer, barrier, plain)
		onPeerStateChange(srv, peer, rpc.SessionStateUp, "")
		require.Equal(t, []string{barrier}, receipt.expected)
		require.Equal(t, fail, receipt.refused)
		if fail {
			require.Empty(t, receipt.accepted)
		} else {
			require.Equal(t, []string{barrier}, receipt.accepted)
		}
	}
}

// A formatting refusal happens before any handoff to the process. Its error
// names the precise UPDATE and receiver, even if that receiver has a live pipe.
func TestDoctorUpdateEnvelopeRefusal(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	proc, _ := newTestProcWithConn(t, "enveloped-reader")
	proc.SetEnvelope(true)
	proc.SetEncoding(plugin.EncodingJSON)
	proc.SetFormat(plugin.FormatParsed)
	message := &bgptypes.RawMessage{Type: msgtype.TypeUPDATE, MessageID: 17}
	var cache updateEnvelopeCache
	for range 2 {
		_, err := cache.wrap(testPeerInfo(), message, proc, "{")
		require.Error(t, err)
	}
	issues := report.Errors(0)
	require.Len(t, issues, 1)
	require.Equal(t, CodeDoctorBGPPluginEventsUndelivered, issues[0].Code)
	require.Contains(t, issues[0].Message, "enveloped-reader")
	require.Contains(t, issues[0].Message, "UPDATE 17")
	require.Equal(t, PluginEventsUndeliveredFix, issues[0].Fix)
}
