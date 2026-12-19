// Design: docs/architecture/api/process-protocol.md -- a refused UPDATE forwarding receipt.
// Related: server.go -- dispatchText releases the UPDATE whose receipt it refuses.
package rs

import (
	"testing"

	"github.com/stretchr/testify/require"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestRefusedReceiptReleasesItsUpdate sends whole envelopes to the text
// dispatcher of a forked route server.
//
// VALIDATES: an envelope whose receipt is refused, for one unreadable target or
// for a missing member, reaches no worker, is reported, and releases the cache
// entry its payload names. An envelope whose payload is no text releases nothing.
// PREVENTS: the engine keeping the UPDATE cached for a route server that dropped
// it, and the release of an UPDATE that a worker still has to forward.
func TestRefusedReceiptReleasesItsUpdate(t *testing.T) {
	readable := rsFixtureTarget("10.0.0.3:179", 3, 203)
	for _, tc := range []struct {
		name     string
		envelope func(t *testing.T) string
		queued   bool
		released []uint64
	}{
		{name: "one target names session 0", released: []uint64{40}, envelope: func(t *testing.T) string {
			return receiptEnvelope(t, receiptMessage(t), func(metadata map[string]any) {
				metadata["fast-path-skipped"] = []rpc.ForwardTarget{readable, rsFixtureTarget("10.0.0.2:179", 2, 0)}
			})
		}},
		{name: "no forwarding decision", released: []uint64{40}, envelope: func(t *testing.T) string {
			return receiptEnvelope(t, receiptMessage(t), func(metadata map[string]any) {
				delete(metadata, "reactor-forwarded")
			})
		}},
		{name: "payload is no text", envelope: func(*testing.T) string {
			return `{"namespace":"bgp","event":"update","payload":{},"metadata":{}}`
		}},
		{name: "accepted", queued: true, envelope: func(t *testing.T) string {
			return receiptEnvelope(t, receiptMessage(t), func(metadata map[string]any) {
				metadata["fast-path-skipped"] = []rpc.ForwardTarget{readable}
			})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rs := newTestRouteServer(t)
			rs.workers.Stop()
			items := make(chan workItem, 1)
			rs.workers = newWorkerPool(func(_ workerKey, item workItem) { items <- item }, poolConfig{chanSize: 1})
			published, queue := startRSDoctorQueue(t, rs)
			var released []uint64
			rs.releaseCachedHook = func(ids []uint64) { released = append(released, ids...) }
			rs.peers[rsFixtureKey("10.0.0.1", 1, 101)] = &PeerState{Up: true, RSClient: true, StateSeen: true, DestinationSession: 201}

			rs.dispatchText(tc.envelope(t))
			rs.workers.Stop()
			queue.Flush()

			require.Equal(t, tc.released, released)
			issues := published.snapshot()
			if tc.queued {
				require.Len(t, items, 1)
				require.Empty(t, issues)
				return
			}
			require.Empty(t, items, "a refused receipt must reach no worker")
			require.Len(t, issues, 1)
			require.Equal(t, diagnostic.CodeDoctorInternalDefect, issues[0].Code)
			require.Contains(t, issues[0].Message, "received UPDATE envelope rejected")
		})
	}
}

// receiptMessage is UPDATE 40 as the engine received it.
func receiptMessage(t *testing.T) *bgptypes.RawMessage {
	t.Helper()
	message := fastPathServedAnnounce(t)
	message.Type, message.Direction, message.MessageID = msgtype.TypeUPDATE, rpc.DirectionReceived, 40
	return message
}
