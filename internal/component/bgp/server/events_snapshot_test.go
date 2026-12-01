// Design: docs/architecture/memory/lifetime-contracts.md — received UPDATE ownership.
package server

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/format"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestStructuredUpdateSnapshotOwnership validates that an owned rewrite shares
// its parse state and a borrowed UPDATE survives recycling of its input.
func TestStructuredUpdateSnapshotOwnership(t *testing.T) {
	t.Parallel()
	body := []byte{0, 0, 0, 4, 0x40, 1, 1, 0}
	owned := wireu.NewOwnedWireUpdate(slices.Clone(body), 0)
	attrs, err := owned.Attrs()
	require.NoError(t, err)
	snapshot := structuredUpdateSnapshot(&bgptypes.RawMessage{WireUpdate: owned, RawBytes: owned.Payload(), AttrsWire: attrs})
	require.Same(t, owned, snapshot.WireUpdate)
	require.Same(t, attrs, snapshot.AttrsWire)

	borrowed := wireu.NewWireUpdate(body, 0)
	borrowed.SetMessageID(7)
	borrowed.SetSourceReceipt(41)
	attrs, err = borrowed.Attrs()
	require.NoError(t, err)
	snapshot = structuredUpdateSnapshot(&bgptypes.RawMessage{WireUpdate: borrowed, RawBytes: body, AttrsWire: attrs})
	require.NotSame(t, borrowed, snapshot.WireUpdate)
	require.NotSame(t, attrs, snapshot.AttrsWire)
	require.Equal(t, uint64(7), snapshot.WireUpdate.MessageID())
	require.Equal(t, uint64(41), snapshot.WireUpdate.SourceReceipt())
	body[len(body)-1] = 2
	got, err := snapshot.AttrsWire.GetRaw(attribute.AttrOrigin)
	require.NoError(t, err)
	require.Equal(t, []byte{0}, got)
}

// TestStructuredUpdateQueuedConsumersAfterReceiveReuse validates that real
// delivery workers keep their UPDATE bodies after the producer recycles input.
func TestStructuredUpdateQueuedConsumersAfterReceiveReuse(t *testing.T) {
	state := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(state) })
	srv := newTestServer(t)
	peer := testPeerInfo()
	names := []string{"snapshot-reader-one", "snapshot-reader-two"}
	observed := make(chan *bgptypes.RawMessage, 4)
	recycled := make(chan struct{})
	for _, name := range names {
		proc := selectedStateBridgeProcess(t, name, make(chan selectedStateObservation, 1))
		proc.Bridge().SetDeliverStructured(func(values []any) error {
			select {
			case <-recycled:
			case <-t.Context().Done():
				return t.Context().Err()
			}
			for _, value := range values {
				event, ok := value.(*rpc.StructuredEvent)
				if !ok {
					return errors.New("expected a structured event")
				}
				msg, ok := event.RawMessage.(*bgptypes.RawMessage)
				if !ok {
					return errors.New("expected an UPDATE snapshot")
				}
				observed <- msg
			}
			return nil
		})
		proc.SetCacheConsumer(true)
		srv.Subscriptions().Add(proc, &pluginserver.Subscription{
			Namespace: bgpNS(), EventType: events.LookupEventTypeID(bgpevents.EventUpdate),
			Direction: events.DirBoth,
		})
	}
	attachForDelivery(t, srv, peer, names...)

	body := []byte{0, 0, 0, 4, 0x40, 1, 1, 0}
	borrowed := wireu.NewWireUpdate(body, 0)
	owned := wireu.NewOwnedWireUpdate(slices.Clone(body), 0)
	var batch []bgptypes.RawMessage
	for i, wire := range []*wireu.WireUpdate{borrowed, owned} {
		wire.SetMessageID(uint64(i + 1))
		attrs, err := wire.Attrs()
		require.NoError(t, err)
		batch = append(batch, bgptypes.RawMessage{
			Direction: rpc.DirectionReceived, Type: msgtype.TypeUPDATE, MessageID: wire.MessageID(),
			WireUpdate: wire, RawBytes: wire.Payload(), AttrsWire: attrs,
		})
	}
	counts := onMessageBatchReceived(srv, format.NewJSONEncoder(t.Name()), peer, batch)
	body[len(body)-1] = 2 // The receive pool can now give the buffer to a new writer.
	close(recycled)
	require.Equal(t, []int{2, 2}, counts)

	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	deliveries := make(map[uint64]int, 2)
	for range 4 {
		select {
		case msg := <-observed:
			raw, err := msg.AttrsWire.GetRaw(attribute.AttrOrigin)
			require.NoError(t, err)
			require.Equal(t, []byte{0}, raw)
			deliveries[msg.MessageID]++
			if msg.MessageID == owned.MessageID() {
				require.Same(t, owned, msg.WireUpdate)
			}
		case <-timer.C:
			t.Fatal("a queued UPDATE did not reach its consumer")
		}
	}
	require.Equal(t, map[uint64]int{1: 2, 2: 2}, deliveries)
}
