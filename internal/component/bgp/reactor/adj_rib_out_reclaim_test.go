// Design: docs/architecture/update-building.md -- Adj-RIB-Out slot sizing and mass-withdrawal reclamation
// Related: adj_rib_out.go -- adjRIBOutRoute, maybeReclaimLocked and compactLocked
// Related: adj_rib_out_store.go -- adjRIBOutEntries and adjRIBOutReclaimThreshold
// Related: session_ownership_bench_test.go -- TestAdjOutForwardedWriteAllocations zero-alloc guard
package reactor

import (
	"bufio"
	"context"
	"net/netip"
	"testing"
	"unsafe"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
)

// reclaimWriteFixture drives source-bound forwarded writes directly into one
// destination peer's adjRIBOut without depending on !race benchmark helpers.
type reclaimWriteFixture struct {
	target *Peer
	source *Peer
	item   fwdItem
	bodies [1][]byte
}

func newReclaimWriteFixture(t *testing.T) *reclaimWriteFixture {
	t.Helper()
	ip := netip.MustParseAddr("10.0.0.2")
	settings := NewPeerSettings(ip, 65000, 65001, 0x01020302)
	target := NewPeer(settings)
	target.state.Store(int32(PeerStateEstablished))
	target.negotiated.Store(&NegotiatedCapabilities{
		families: map[family.Family]bool{family.IPv4Unicast: true},
	})
	session := NewSession(settings)
	for _, ev := range []fsm.Event{fsm.EventManualStart, fsm.EventTCPConnectionConfirmed, fsm.EventBGPOpen, fsm.EventKeepaliveMsg} {
		require.NoError(t, session.fsm.Event(ev))
	}
	conn := &discardConn{}
	session.conn = conn
	session.bufWriter = bufio.NewWriterSize(conn, 4096)
	session.adjOut = &target.adjOut
	ctx := bgpctx.EncodingContextForASN4(true)
	ctxID, err := bgpctx.Registry.Register(ctx)
	require.NoError(t, err)
	session.sendCtxID = ctxID
	target.session = session
	return &reclaimWriteFixture{target: target, source: makeForwardSourcePeer(t, ctx, ctxID)}
}

func (f *reclaimWriteFixture) write(body []byte) error {
	f.item = fwdItem{peer: f.target, session: f.target.session, authority: adjOutForwarded}
	f.item.receivedPeer = f.source
	f.item.receivedGeneration = f.source.forwardGeneration.Load()
	f.item.sourcePolicyEpoch = f.source.sourcePolicyEpoch.Load()
	f.bodies[0] = body
	f.item.rawBodies = f.bodies[:]
	handled, delivered, dst := tryDirectWriteNoFlush(&f.item)
	if !handled {
		return errAdjOutSession
	}
	if !delivered {
		return errAdjOutProvenance
	}
	dst.writeMu.Lock()
	defer dst.writeMu.Unlock()
	return dst.flushWrites()
}

func appendReclaimPrefixes(body []byte, start, count int) []byte {
	for i := start; i < start+count; i++ {
		body = append(body, 24, 10, byte(i>>8), byte(i))
	}
	return body
}

func reclaimAnnounceBody(start, count int) []byte {
	attrs := []byte{
		0x40, 1, 1, 0, // ORIGIN = IGP
		0x40, 2, 6, 2, 1, 0, 0, 0xfd, 0xe9, // AS_PATH = AS_SEQUENCE [65001]
		0x40, 3, 4, 10, 0, 0, 1, // NEXT_HOP = 10.0.0.1
	}
	body := make([]byte, 0, 4+len(attrs)+4*count)
	body = append(body, 0, 0, 0, byte(len(attrs)))
	body = append(body, attrs...)
	return appendReclaimPrefixes(body, start, count)
}

func reclaimWithdrawBody(start, count int) []byte {
	length := 4 * count
	body := make([]byte, 0, 4+length)
	body = append(body, byte(length>>8), byte(length))
	body = appendReclaimPrefixes(body, start, count)
	return append(body, 0, 0)
}

func reclaimPrefixKey(t *testing.T, index int) adjOutKey {
	t.Helper()
	raw := []byte{24, 10, byte(index >> 8), byte(index)}
	var key adjOutKey
	var scratch [nlrisplit.PrefixKeyScratchSize]byte
	require.NoError(t, fwdPathKeyFor(&key.path, family.IPv4Unicast, 0, raw, false, scratch[:]))
	return key
}

// VALIDATES: adjRIBOutRoute stays compact (<= 152 bytes) with selection as an
// optional pointer that remains nil on RS-forwarded routes and supports safe
// zero-value helpers.
// PREVENTS: embedding 144-byte selectedOutput inline on every Adj-RIB-Out slot,
// which doubled memory footprint for pure RS-forwarded tables.
func TestAdjRIBOutRouteSizeAndSelectionPointer(t *testing.T) {
	size := unsafe.Sizeof(adjRIBOutRoute{})
	t.Logf("sizeof(adjRIBOutRoute) = %d bytes", size)
	assert.LessOrEqual(t, size, uintptr(152), "adjRIBOutRoute must stay <= 152 bytes (down from 280)")

	var route adjRIBOutRoute
	assert.False(t, route.hasSelection())
	assert.Equal(t, selectedOutput{}, route.selectionValue())
	route.clearSelection()
	assert.Nil(t, route.selection)

	// Setting a zero selectedOutput must not allocate.
	route.setSelection(selectedOutput{})
	assert.Nil(t, route.selection)
	assert.False(t, route.hasSelection())

	lifetime, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	owner, err := plugin.NewSelectedOwner(plugin.SenderOf(keytest.Default("bgp-rib")), lifetime.Done(), nil)
	require.NoError(t, err)
	key := reclaimPrefixKey(t, 42)
	want := selectedOutput{
		owner:    owner,
		key:      key.path,
		revision: 7,
		attempt:  3,
		kind:     filterapi.ExportOrdinaryLearned,
	}
	route.setSelection(want)
	require.NotNil(t, route.selection)
	assert.True(t, route.hasSelection())
	assert.Equal(t, want, route.selectionValue())

	route.clearSelection()
	assert.Nil(t, route.selection)
	assert.False(t, route.hasSelection())
	assert.Equal(t, selectedOutput{}, route.selectionValue())
}

// VALIDATES: installing 10,000 routes and withdrawing all of them reclaims all
// adjRIBOutEntries chunks and resets routes to nil while preserving live
// tombstones until those tombstones themselves are cleared.
// PREVENTS: mass peer withdrawals permanently pinning tens of megabytes of
// entry chunks and empty Go map bucket arrays per destination peer.
func TestAdjRIBOutReclaimOnFullWithdrawal(t *testing.T) {
	const totalRoutes = 10_000
	const batchSize = 1_000

	f := newReclaimWriteFixture(t)
	for off := 0; off < totalRoutes; off += batchSize {
		require.NoError(t, f.write(reclaimAnnounceBody(off, batchSize)))
	}

	table := &f.target.adjOut
	table.mu.Lock()
	require.Len(t, table.routes, totalRoutes)
	for _, entry := range table.routes {
		require.Nil(t, entry.selection, "RS-forwarded route must leave selection nil")
	}
	table.mu.Unlock()

	for off := 0; off < totalRoutes; off += batchSize {
		require.NoError(t, f.write(reclaimWithdrawBody(off, batchSize)))
	}

	table.mu.Lock()
	assert.Nil(t, table.entries.chunk, "full mass withdrawal must drop entry chunks")
	assert.Zero(t, table.entries.cut)
	assert.Empty(t, table.entries.freed, "full mass withdrawal must clear freed list")
	assert.Nil(t, table.routes, "full mass withdrawal must nil oversized routes map")
	assert.Zero(t, table.peakRoutes)
	assert.Len(t, table.tombstones, totalRoutes, "live tombstones must remain intact for stale-announcement fencing")
	table.mu.Unlock()

	// Re-announcing every tombstoned prefix clears all tombstones and reclaims
	// the oversized tombstones map once empty.
	for off := 0; off < totalRoutes; off += batchSize {
		require.NoError(t, f.write(reclaimAnnounceBody(off, batchSize)))
	}

	table.mu.Lock()
	assert.Len(t, table.routes, totalRoutes)
	assert.Nil(t, table.tombstones, "empty oversized tombstones map must be reclaimed")
	assert.Zero(t, table.peakTombstones)
	table.mu.Unlock()
}

// VALIDATES: installing 10,000 routes and withdrawing 9,990 compacts
// adjRIBOutEntries and routes while preserving exact owner, revision,
// signature, exactNLRI, contested bit, and selection on all 10 survivors.
// PREVENTS: partial mass withdrawal pinning 99.9% dead chunks or losing
// per-route metadata during compaction.
func TestAdjRIBOutCompactOnPartialWithdrawal(t *testing.T) {
	const totalRoutes = 10_000
	const survivors = 10
	const batchSize = 1_000

	type survivorSnapshot struct {
		key          adjOutKey
		owner        adjOutPath
		revision     uint64
		signature    []byte
		exactNLRI    []byte
		contested    bool
		initialRelay bool
		selection    selectedOutput
		selected     bool
	}

	runCase := func(t *testing.T, chunked bool) {
		t.Helper()
		f := newReclaimWriteFixture(t)
		for off := 0; off < totalRoutes; off += batchSize {
			require.NoError(t, f.write(reclaimAnnounceBody(off, batchSize)))
		}

		lifetime, cancel := context.WithCancel(t.Context())
		t.Cleanup(cancel)
		selOwner, err := plugin.NewSelectedOwner(plugin.SenderOf(keytest.Default("bgp-rib")), lifetime.Done(), nil)
		require.NoError(t, err)

		table := &f.target.adjOut
		expected := make([]survivorSnapshot, survivors)
		table.mu.Lock()
		for i := range survivors {
			key := reclaimPrefixKey(t, i)
			entry := table.routes[key]
			require.NotNil(t, entry)
			entry.revision = uint64(1000 + i)
			entry.signature = []byte{0xaa, byte(i)}
			entry.exactNLRI = []byte{24, 10, 0, byte(i)}
			entry.contested = i%2 == 0
			entry.initialRelay = i%3 == 0
			var sel selectedOutput
			isSelected := i < 5
			if isSelected {
				sel = selectedOutput{
					owner:    selOwner,
					key:      key.path,
					revision: uint64(500 + i),
					attempt:  uint64(10 + i),
					kind:     filterapi.ExportOrdinaryLearned,
				}
				table.setSelected(key, entry, sel)
			}
			expected[i] = survivorSnapshot{
				key:          key,
				owner:        entry.owner,
				revision:     entry.revision,
				signature:    entry.signature,
				exactNLRI:    entry.exactNLRI,
				contested:    entry.contested,
				initialRelay: entry.initialRelay,
				selection:    sel,
				selected:     isSelected,
			}
		}
		table.mu.Unlock()

		if chunked {
			for off := survivors; off < totalRoutes; off += batchSize {
				n := min(batchSize, totalRoutes-off)
				require.NoError(t, f.write(reclaimWithdrawBody(off, n)))
			}
		} else {
			caps := []capability.Capability{
				&capability.Multiprotocol{AFI: capability.AFIIPv4, SAFI: capability.SAFIUnicast},
				&capability.ASN4{ASN: 65001},
				&capability.ExtendedMessage{},
			}
			neg := capability.Negotiate(caps, caps, capability.PeerIdentity{LocalASN: 65000, PeerASN: 65001})
			f.target.session.negotiated = neg
			f.target.session.writeBuf.Resize(neg.ExtendedMessageSend)
			require.NoError(t, f.write(reclaimWithdrawBody(survivors, totalRoutes-survivors)))
		}

		table.mu.Lock()
		defer table.mu.Unlock()
		require.Len(t, table.routes, survivors)
		if chunked {
			assert.Less(t, len(table.entries.freed), adjRIBOutReclaimThreshold,
				"chunked mass withdrawal must compact dead chunks below threshold")
		} else {
			assert.Empty(t, table.entries.freed, "single-batch mass withdrawal must compact freed list to empty")
			assert.Equal(t, survivors, table.entries.cut, "compacted store must occupy exactly the surviving slots")
		}
		assert.Len(t, table.selectedPaths, 5, "selectedPaths index must remain intact for surviving selected routes")

		for _, want := range expected {
			entry := table.routes[want.key]
			require.NotNil(t, entry)
			assert.Equal(t, want.owner, entry.owner)
			assert.Equal(t, want.revision, entry.revision)
			assert.Equal(t, want.signature, entry.signature)
			assert.Equal(t, want.exactNLRI, entry.exactNLRI)
			assert.Equal(t, want.contested, entry.contested)
			assert.Equal(t, want.initialRelay, entry.initialRelay)
			assert.Equal(t, want.selected, entry.hasSelection())
			assert.Equal(t, want.selection, entry.selectionValue())
			if want.selected {
				_, indexed := table.selectedPaths[want.key.path]
				assert.True(t, indexed, "selected survivor must remain indexed in selectedPaths")
			} else {
				assert.Nil(t, entry.selection, "unselected survivor must keep nil selection pointer")
			}
		}
	}

	t.Run("single-batch-9990-withdrawal", func(t *testing.T) {
		runCase(t, false)
	})
	t.Run("chunked-1000-batch-withdrawal", func(t *testing.T) {
		runCase(t, true)
	})
}

// VALIDATES: small steady-state announce/withdraw cycles (10 and 1,000 keys,
// matching TestAdjOutForwardedWriteAllocations) stay below the reclaim
// threshold and reuse entry chunks and routes-map buckets without reallocation.
// PREVENTS: mass-withdrawal reclamation breaking the 0-alloc steady-state
// fast-path contract on small batches.
func TestAdjRIBOutSmallCycleReusesSlotsAndBuckets(t *testing.T) {
	for _, n := range []int{10, 1_000} {
		f := newReclaimWriteFixture(t)
		announce := reclaimAnnounceBody(0, n)
		withdraw := reclaimWithdrawBody(0, n)

		require.NoError(t, f.write(announce))
		table := &f.target.adjOut
		table.mu.Lock()
		initialChunk := table.entries.chunk
		require.NotNil(t, initialChunk)
		for _, entry := range table.routes {
			require.Nil(t, entry.selection)
		}
		table.mu.Unlock()

		for range 3 {
			require.NoError(t, f.write(withdraw))
			table.mu.Lock()
			assert.Empty(t, table.routes)
			assert.NotNil(t, table.routes, "small cycle (%d keys) must retain routes map for reuse", n)
			assert.Same(t, initialChunk, table.entries.chunk, "small cycle (%d keys) must retain entry chunk", n)
			assert.Len(t, table.entries.freed, n, "small cycle (%d keys) must retain freed slots for reuse", n)
			table.mu.Unlock()

			require.NoError(t, f.write(announce))
			table.mu.Lock()
			assert.Len(t, table.routes, n)
			assert.Same(t, initialChunk, table.entries.chunk, "re-announce (%d keys) must reuse existing chunk", n)
			assert.Empty(t, table.entries.freed, "re-announce (%d keys) must consume all freed slots", n)
			table.mu.Unlock()
		}
	}
}
