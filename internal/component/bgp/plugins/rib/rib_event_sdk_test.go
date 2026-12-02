// Design: docs/architecture/plugin/rib-storage-design.md -- forked RIB replay chunking and completion order
// Related: rib_event_sdk.go -- sdkEventBus.Emit cuts oversized BestChangeBatch frames under emitMu
// Related: rib_bestchange.go -- replayBestPaths emits BestChange batches followed by ReplayComplete

package rib

import (
	"encoding/json"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/replay"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// VALIDATES: AC-6 -- when a forked bgp-rib answers replayBestPaths over
// sdkEventBus for a family exceeding ribevents.FrameEntriesMax, every chunk
// preserves both `"replay":true` and `"replay-id"` on the JSON wire, every
// stored route appears once across the chunks, and bgp-rib/replay-complete
// carrying the same replay-id arrives strictly after the final chunk.
// PREVENTS: forked chunk splitting stripping the dump correlation token or
// delivering replay-complete ahead of the final BestChange chunk.
func TestDumpForkedRIBChunksPrecedeCompletion(t *testing.T) {
	restoreEventBus(t)

	r := newRIBManager(nil)
	electionFixtureLocRIB(t, r, netip.MustParseAddr("192.168.1.1"))
	peerAddr := netip.MustParseAddr("192.0.2.1")
	r.peerMeta[1] = &peerMetadata{Address: peerAddr, PeerASN: 65001, LocalASN: 65000}
	fam := family.IPv4Unicast
	attrs := makeAttrBytes([4]byte{192, 168, 1, 1})
	r.bgpPeers[1] = storage.NewPeerRIB(peerAddr.String())

	const total = ribevents.FrameEntriesMax + 5
	for i := range total {
		pfxWire := ipv4Prefix(24, 10, byte(i>>8), byte(i))
		r.bgpPeers[1].Insert(fam, attrs, pfxWire)
		_, ok := r.checkBestPathChange(fam, pfxWire, false, nil)
		require.True(t, ok, "route %d must elect as best path", i)
	}

	var (
		mu       sync.Mutex
		received []rpc.EmitEventInput
	)
	bus := burstSDKBus(t, func(input rpc.EmitEventInput) error {
		mu.Lock()
		received = append(received, input)
		mu.Unlock()
		return nil
	})
	SetEventBus(bus)

	const token uint64 = 4242
	r.replayBestPaths(&replay.Request{ReplayID: token})

	mu.Lock()
	frames := slices.Clone(received)
	mu.Unlock()

	require.GreaterOrEqual(t, len(frames), 3,
		"expected at least two best-change chunks followed by replay-complete")

	seen := make(map[netip.Prefix]bool, total)
	for i := range len(frames) - 1 {
		frame := frames[i]
		require.Equal(t, ribevents.Namespace, frame.Namespace, "frame %d namespace", i)
		require.Equal(t, ribevents.EventBestChange, frame.EventType,
			"frame %d must be best-change before replay-complete", i)
		assert.True(t, strings.Contains(frame.Event, `"replay":true`),
			"chunk %d must carry \"replay\":true", i)
		assert.True(t, strings.Contains(frame.Event, `"replay-id":4242`),
			"chunk %d must carry \"replay-id\":4242", i)

		var batch ribevents.BestChangeBatch
		require.NoError(t, json.Unmarshal([]byte(frame.Event), &batch), "chunk %d decode", i)
		assert.Equal(t, token, batch.ReplayID, "chunk %d ReplayID", i)
		assert.True(t, batch.IsReplay(), "chunk %d IsReplay()", i)
		assert.NotEmpty(t, batch.Changes, "chunk %d must not be empty", i)
		assert.LessOrEqual(t, len(batch.Changes), ribevents.FrameEntriesMax,
			"chunk %d exceeded FrameEntriesMax", i)
		for _, ch := range batch.Changes {
			assert.False(t, seen[ch.Prefix], "duplicate prefix %s in chunk %d", ch.Prefix, i)
			seen[ch.Prefix] = true
		}
	}
	assert.Len(t, seen, total, "every stored route must arrive once across all chunks")

	last := frames[len(frames)-1]
	assert.Equal(t, ribevents.Namespace, last.Namespace)
	assert.Equal(t, ribevents.EventReplayComplete, last.EventType,
		"replay-complete must arrive strictly after the final best-change chunk")
	var complete replay.Request
	require.NoError(t, json.Unmarshal([]byte(last.Event), &complete))
	assert.Equal(t, token, complete.ReplayID)
}
