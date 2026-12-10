// Design: docs/architecture/bgp/structural-forwarding.md -- zero-alloc sent UPDATE DirectBridge path
// Related: events.go -- onMessageSent, sentScratchPool, deliverSentToMonitors

package server

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func newDirectBridgeStructuredProc(t *testing.T, name string, delivered *atomic.Int64) *process.Process {
	t.Helper()
	ready := make(chan struct{})
	stop := make(chan struct{})
	require.NoError(t, registry.Register(registry.Registration{
		Name:       name,
		CLIHandler: func([]string) int { return 0 },
		RunEngine: func(conn net.Conn) int {
			defer conn.Close() //nolint:errcheck // test owns connection lifetime
			bridged, ok := conn.(rpc.Bridger)
			if !ok {
				return 1
			}
			bridge := bridged.Bridge()
			bridge.SetDeliverStructured(func(values []any) error {
				delivered.Add(int64(len(values)))
				return nil
			})
			bridge.SetDeliverEvents(func([]string) error {
				return errors.New("unexpected text delivery on DirectBridge structured proc")
			})
			bridge.SetDispatchRPC(func(context.Context, string, json.RawMessage) (json.RawMessage, error) {
				return nil, errors.New("unexpected RPC in test fixture")
			})
			bridge.SetReady()
			close(ready)
			<-stop
			return 0
		},
	}))
	proc := process.NewProcess(plugin.PluginConfig{
		Name:     name,
		Internal: true,
		Encoder:  plugin.EncodingJSON,
	})
	require.NoError(t, proc.StartWithContext(t.Context()))
	require.NoError(t, proc.InitConns())
	proc.StartDelivery(t.Context())
	t.Cleanup(func() {
		close(stop)
		proc.Stop()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		require.NoError(t, proc.Wait(ctx))
	})
	select {
	case <-ready:
	case <-time.After(5 * time.Second):
		t.Fatal("DirectBridge test process did not become ready")
	}
	require.True(t, proc.HasStructuredHandler(), "test process must use DirectBridge structured delivery")
	return proc
}

// TestOnMessageSentDirectBridgeAvoidsSentScratchAlloc verifies that
// onMessageSent with only DirectBridge structured subscribers and zero monitors
// does not allocate a 4 KB sentScratch buffer per call.
//
// VALIDATES: DirectBridge-only sent UPDATE delivery avoids acquiring or
// heap-escaping a 4096-byte text-formatting scratch buffer.
//
// PREVENTS: Regression of the ~157 MB per 20k UPDATEs sentScratch heap escape
// in internal/component/bgp/server/events.go onMessageSent.
func TestOnMessageSentDirectBridgeAvoidsSentScratchAlloc(t *testing.T) {
	state := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(state) })

	srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	srv.SetProcessManagerForTest(process.NewProcessManager(nil))
	require.NoError(t, srv.StartWithContext(t.Context()))
	t.Cleanup(func() { srv.Stop() })
	var delivered atomic.Int64
	proc := newDirectBridgeStructuredProc(t, "hotpath-direct-sent", &delivered)

	srv.Subscriptions().Add(proc, &pluginserver.Subscription{
		Namespace: events.LookupNamespaceID(bgpevents.Namespace),
		EventType: events.LookupEventTypeID(bgpevents.EventUpdate),
		Direction: events.DirSent,
	})

	peerAddr := netip.MustParseAddr("192.0.2.50")
	peer := &plugin.PeerInfo{
		Address:    peerAddr,
		AddressStr: peerAddr.String(),
		Name:       "peer-50",
		LocalAS:    65001,
		PeerAS:     rpc.RemoteASOf(65002),
	}
	attachForDelivery(t, srv, peer, proc.Name())

	require.Len(t, srv.PeerScopedProcs(
		events.LookupNamespaceID(bgpevents.Namespace),
		events.LookupEventTypeID(bgpevents.EventUpdate),
		events.DirSent,
		peer.AddrStr(),
		peer.Name,
	), 1, "PeerScopedProcs must match subscribed DirectBridge proc")

	dispatcher := NewEventDispatcher(srv)
	updateBody := []byte{0, 0, 0, 4, 0x40, 1, 1, 0}
	wu := wireu.NewWireUpdate(updateBody, 0)
	attrs, err := wu.Attrs()
	require.NoError(t, err)
	msg := bgptypes.RawMessage{
		Type:       msgtype.TypeUPDATE,
		RawBytes:   updateBody,
		Direction:  rpc.DirectionSent,
		MessageID:  1,
		WireUpdate: wu,
		AttrsWire:  attrs,
	}

	// Warm up once and confirm the structured handler receives the event.
	dispatcher.OnMessageSent(peer, msg)
	require.Eventually(t, func() bool {
		return delivered.Load() >= 1
	}, 2*time.Second, 5*time.Millisecond, "DirectBridge structured handler must receive sent UPDATE")

	res := testing.Benchmark(func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			dispatcher.OnMessageSent(peer, msg)
		}
	})
	assert.Less(t, res.AllocedBytesPerOp(), int64(2048),
		"DirectBridge-only onMessageSent must not allocate a 4096-byte sentScratch buffer per call (got %d B/op)",
		res.AllocedBytesPerOp())
}
