// Design: docs/architecture/memory/lifetime-contracts.md -- batch received UPDATE snapshot ownership and allocation bounds
// Related: events.go -- onMessageBatchReceived, snapshotRawMessageInPlace, deliverSentToMonitors

package server

import (
	"net/netip"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/format"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestOnMessageBatchReceivedInPlaceSnapshotIsolationAndAllocs verifies that
// onMessageBatchReceived snapshots borrowed UPDATEs in place without allocating
// a per-message bgptypes.RawMessage copy on the heap, while keeping borrowed
// receive buffers fully isolated across concurrent subscribers under -race.
//
// VALIDATES: In-place batch snapshotting preserves payload immutability when
// callers overwrite borrowed buffers immediately after onMessageBatchReceived
// returns; already-owned WireUpdates are reused without copying; owned batches
// incur minimal per-message allocations on the zero-monitor DirectBridge path.
//
// PREVENTS: Regression of the per-message snapshotMsg RawMessage heap escape
// and monitor closure fmtCache escape in onMessageBatchReceived.
func TestOnMessageBatchReceivedInPlaceSnapshotIsolationAndAllocs(t *testing.T) {
	state := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(state) })

	srv := newTestServer(t)
	encoder := format.NewJSONEncoder("batch-alloc")
	peer := &plugin.PeerInfo{
		Address:    netip.MustParseAddr("192.0.2.55"),
		AddressStr: "192.0.2.55",
		Name:       "peer-55",
		LocalAS:    65001,
		PeerAS:     rpc.RemoteASOf(65002),
	}

	var delivered atomic.Int64
	proc := newDirectBridgeStructuredProc(t, "batch-inplace-alloc", &delivered)
	proc.SetCacheConsumer(true)
	srv.Subscriptions().Add(proc, &pluginserver.Subscription{
		Namespace: bgpNS(),
		EventType: events.LookupEventTypeID(bgpevents.EventUpdate),
		Direction: events.DirReceived,
	})
	attachForDelivery(t, srv, peer, proc.Name())

	const batchSize = 16
	baseBody := []byte{0, 0, 0, 4, 0x40, 1, 1, 0}

	// Isolation check: overwrite borrowed bodies immediately after return and
	// verify every snapshotted entry in batch retained the original ORIGIN=0 byte.
	borrowedBufs := make([][]byte, batchSize)
	borrowedBatch := make([]bgptypes.RawMessage, batchSize)
	for i := range batchSize {
		buf := slices.Clone(baseBody)
		borrowedBufs[i] = buf
		wu := wireu.NewWireUpdate(buf, 0)
		wu.SetMessageID(uint64(i + 1))
		attrs, err := wu.Attrs()
		require.NoError(t, err)
		borrowedBatch[i] = bgptypes.RawMessage{
			Direction:  rpc.DirectionReceived,
			Type:       msgtype.TypeUPDATE,
			MessageID:  uint64(i + 1),
			WireUpdate: wu,
			RawBytes:   wu.Payload(),
			AttrsWire:  attrs,
		}
	}

	counts := onMessageBatchReceived(srv, encoder, peer, borrowedBatch)
	for i := range batchSize {
		borrowedBufs[i][len(baseBody)-1] = 2 // Simulate receive-buffer reuse.
		require.Equal(t, 1, counts[i])
		require.True(t, borrowedBatch[i].WireUpdate.OwnsPayload(), "borrowed UPDATE must be promoted to owned in place")
		got, err := borrowedBatch[i].AttrsWire.GetRaw(attribute.AttrOrigin)
		require.NoError(t, err)
		require.Equal(t, []byte{0}, got, "snapshotted payload must remain isolated after receive buffer overwrite")
	}

	require.Eventually(t, func() bool {
		return delivered.Load() >= batchSize
	}, 2*time.Second, 5*time.Millisecond)

	// Allocation bound on already-owned batch (isolates onMessageBatchReceived
	// overhead from WireUpdate.Snapshot): with in-place snapshotting and gated
	// monitor delivery, a 16-message batch must not allocate 16x ~240B
	// snapshotMsg copies + fmtCache closure escapes.
	ownedWires := make([]*wireu.WireUpdate, batchSize)
	ownedAttrs := make([]*attribute.AttributesWire, batchSize)
	for i := range batchSize {
		wu := wireu.NewOwnedWireUpdate(slices.Clone(baseBody), 0)
		wu.SetMessageID(uint64(100 + i))
		attrs, err := wu.Attrs()
		require.NoError(t, err)
		ownedWires[i] = wu
		ownedAttrs[i] = attrs
	}

	batch := make([]bgptypes.RawMessage, batchSize)
	res := testing.Benchmark(func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			for i := range batchSize {
				batch[i] = bgptypes.RawMessage{
					Direction:  rpc.DirectionReceived,
					Type:       msgtype.TypeUPDATE,
					MessageID:  uint64(100 + i),
					WireUpdate: ownedWires[i],
					RawBytes:   ownedWires[i].Payload(),
					AttrsWire:  ownedAttrs[i],
				}
			}
			_ = onMessageBatchReceived(srv, encoder, peer, batch)
		}
	})
	// Previously: 16 * ~256B snapshotMsg (~4096 B) + counts + fmtCache escape.
	// With in-place snapshotting + zero-monitor guard, per-batch heap bytes stay
	// well under 2048 B for 16 owned messages.
	assert.Less(t, res.AllocedBytesPerOp(), int64(2048),
		"16-message owned batch must not heap-allocate per-message RawMessage copies (got %d B/op)",
		res.AllocedBytesPerOp())
}

// TestDeliverBatchAndSentToMonitorsPreservesOutput verifies that guarding
// monitor delivery on hasMonitors and copying PeerInfo locally inside the
// monitor helpers still delivers complete JSON events to active CLI monitors.
//
// VALIDATES: Both onMessageBatchReceived and EventDispatcher.OnMessageSent
// deliver formatted JSON to active CLI monitors matching the event direction.
//
// PREVENTS: Regression where moving monitor delivery behind hasMonitors or
// copying PeerInfo breaks CLI monitor event delivery.
func TestDeliverBatchAndSentToMonitorsPreservesOutput(t *testing.T) {
	srv := newTestServer(t)
	encoder := format.NewJSONEncoder("monitor-test")
	peer := &plugin.PeerInfo{
		Address:    netip.MustParseAddr("192.0.2.56"),
		AddressStr: "192.0.2.56",
		Name:       "peer-56",
		LocalAS:    65001,
		PeerAS:     rpc.RemoteASOf(65002),
	}

	sub := &pluginserver.Subscription{
		Namespace: bgpNS(),
		EventType: events.LookupEventTypeID(bgpevents.EventUpdate),
		Direction: events.DirBoth,
	}
	mc := pluginserver.NewMonitorClient(t.Context(), "mon-batch-sent", nil, []*pluginserver.Subscription{sub}, 4)
	srv.Monitors().Add(mc)
	t.Cleanup(func() { srv.Monitors().Remove("mon-batch-sent") })

	body := []byte{0, 0, 0, 4, 0x40, 1, 1, 0}
	wu := wireu.NewOwnedWireUpdate(slices.Clone(body), 0)
	wu.SetMessageID(501)
	attrs, err := wu.Attrs()
	require.NoError(t, err)

	recvMsg := bgptypes.RawMessage{
		Direction:  rpc.DirectionReceived,
		Type:       msgtype.TypeUPDATE,
		MessageID:  501,
		WireUpdate: wu,
		RawBytes:   wu.Payload(),
		AttrsWire:  attrs,
	}
	_ = onMessageBatchReceived(srv, encoder, peer, []bgptypes.RawMessage{recvMsg})

	select {
	case out := <-mc.EventChan:
		assert.Contains(t, out, "192.0.2.56")
		assert.Contains(t, out, `"received"`)
	case <-time.After(2 * time.Second):
		t.Fatal("CLI monitor did not receive batch UPDATE")
	}

	sentMsg := recvMsg
	sentMsg.Direction = rpc.DirectionSent
	onMessageSent(srv, encoder, peer, sentMsg)

	select {
	case out := <-mc.EventChan:
		assert.Contains(t, out, "192.0.2.56")
		assert.Contains(t, out, `"sent"`)
	case <-time.After(2 * time.Second):
		t.Fatal("CLI monitor did not receive sent UPDATE")
	}
}
