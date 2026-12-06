// Design: docs/architecture/update-building.md -- low-allocation recovery owed records and chunk staging
// Related: adj_rib_out.go -- adjOutOwed, lazy doneCh, inline NLRI and slab allocation
// Related: adj_rib_out_store.go -- adjRIBOutOwedSlab and adjRIBOutOwedReclaimThreshold
// Related: recovery_owed.go -- recoveryWorker.snapshotChunk and reusable chunk buffers
// Related: relay_recovery.go -- admitRecovery ownership transfer and queueRecoveryWithdrawal
// Related: forward_bucket.go -- recoveryBucketMerge pooled packing
package reactor

import (
	"bytes"
	"context"
	"errors"
	"net/netip"
	"testing"
	"time"
	"unsafe"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/family"
)

// makeTestOwedKey constructs an adjOutKey for raw wire NLRI bytes in fam.
func makeTestOwedKey(t *testing.T, fam family.Family, raw []byte, addPath bool) adjOutKey {
	t.Helper()
	var scratch [nlrisplit.PrefixKeyScratchSize]byte
	key := adjOutKey{addPath: addPath}
	body := raw
	if addPath {
		require.GreaterOrEqual(t, len(raw), 4)
		body = raw[4:]
	}
	err := fwdPathKeyFor(&key.path, fam, 0, body, false, scratch[:])
	require.NoError(t, err)
	return key
}

// TestAdjOutOwedLazyDoneChannel verifies that explicit owes leave record.done
// nil (zero channel allocations), while doneCh lazily allocates one channel
// that closes promptly on removeOwed, dropOwed, and oweDeparture.
//
// VALIDATES: lazy adjOutOwed.doneCh allocation and safe nil-channel removal/drop.
// PREVENTS: allocating a chan struct{} per explicit withdrawal (41.5 MB at 300k
// keys) and nil-channel panics when removing or dropping owed records.
func TestAdjOutOwedLazyDoneChannel(t *testing.T) {
	session := NewSession(NewPeerSettings(netip.MustParseAddr("192.0.2.1"), 65000, 65001, 0x01020301))
	table := &adjRIBOut{session: session}

	k1 := makeTestOwedKey(t, family.IPv4Unicast, ipv4Slash24Wire(1), false)
	k2 := makeTestOwedKey(t, family.IPv4Unicast, ipv4Slash24Wire(2), false)
	k3 := makeTestOwedKey(t, family.IPv4Unicast, ipv4Slash24Wire(3), false)

	table.mu.Lock()
	r1 := table.owe(k1, session, family.IPv4Unicast, ipv4Slash24Wire(1))
	require.Nil(t, r1.done, "explicit owe must not allocate a done channel")
	// Removing a record whose done channel was never requested must not panic.
	table.removeOwed(k1, r1)
	require.Nil(t, r1.done)

	// Calling doneCh lazily allocates once and returns the exact same channel.
	r2 := table.owe(k2, session, family.IPv4Unicast, ipv4Slash24Wire(2))
	require.Nil(t, r2.done)
	chA := r2.doneCh()
	chB := r2.doneCh()
	require.NotNil(t, chA)
	require.Equal(t, chA, chB, "repeated doneCh calls must return the same channel")

	select {
	case <-chA:
		t.Fatal("doneCh must stay open while the key is owed")
	default:
	}
	table.removeOwed(k2, r2)
	select {
	case <-chA:
	default:
		t.Fatal("removeOwed must close doneCh immediately")
	}

	// dropOwed must handle a mix of nil-done and waiter-allocated records.
	r3 := table.owe(k3, session, family.IPv4Unicast, ipv4Slash24Wire(3))
	r4 := table.owe(k1, session, family.IPv4Unicast, ipv4Slash24Wire(1))
	ch4 := r4.doneCh()
	require.Nil(t, r3.done)
	table.dropOwed()
	table.mu.Unlock()

	select {
	case <-ch4:
	default:
		t.Fatal("dropOwed must close every allocated doneCh")
	}

	// End-to-end oweDeparture initializes doneCh so recoverNLRIBatch unblocks on
	// decision without hanging.
	rail := newOwedRail(t)
	p := []byte{24, 192, 0, 2}
	rail.forward(t, false, p)
	rail.source.advanceForwardGeneration()
	done := rail.departure(t, rail.source.Settings().Address, rail.source.sourceOwner, "192.0.2.0/24")
	rail.request(t)
	rail.release <- nil
	require.NoError(t, departureResult(t, done))
}

// TestAdjOutOwedInlineNLRIAndOverflow verifies that adjOutOwed stores small
// NLRIs (IPv4, IPv6, ADD-PATH, up to 24 octets) inline in the slab slot with
// zero separate slice allocation, overflows cleanly to a detached heap slice
// above 24 octets, isolates caller buffers, and keeps nlri readable after
// removeOwed and slab reclamation.
//
// VALIDATES: inline NLRI storage, overflow fallback, copy isolation, and
// post-removeOwed immutability.
// PREVENTS: per-prefix heap slice allocations for IPv4/IPv6/ADD-PATH owes,
// aliasing pooled writer buffers, and use-after-free of inline slices.
func TestAdjOutOwedInlineNLRIAndOverflow(t *testing.T) {
	session := NewSession(NewPeerSettings(netip.MustParseAddr("192.0.2.2"), 65000, 65001, 0x01020302))
	table := &adjRIBOut{session: session}

	cases := []struct {
		name   string
		fam    family.Family
		raw    []byte
		inline bool
	}{
		{
			name:   "ipv4-slash24-4B",
			fam:    family.IPv4Unicast,
			raw:    []byte{24, 10, 1, 2},
			inline: true,
		},
		{
			name:   "ipv4-slash32-5B",
			fam:    family.IPv4Unicast,
			raw:    []byte{32, 10, 1, 2, 3},
			inline: true,
		},
		{
			name:   "ipv4-addpath-9B",
			fam:    family.IPv4Unicast,
			raw:    []byte{0, 0, 0, 7, 32, 10, 1, 2, 4},
			inline: true,
		},
		{
			name:   "ipv6-slash48-7B",
			fam:    family.IPv6Unicast,
			raw:    []byte{48, 0x20, 0x01, 0x0d, 0xb8, 0x00, 0x01},
			inline: true,
		},
		{
			name:   "ipv6-slash128-17B",
			fam:    family.IPv6Unicast,
			raw:    []byte{128, 0x20, 0x01, 0x0d, 0xb8, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1},
			inline: true,
		},
		{
			name:   "ipv6-slash128-addpath-21B",
			fam:    family.IPv6Unicast,
			raw:    []byte{0, 0, 0, 9, 128, 0x20, 0x01, 0x0d, 0xb8, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 2},
			inline: true,
		},
		{
			name:   "inline-boundary-24B",
			fam:    family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIFlowSpec},
			raw:    bytes.Repeat([]byte{0x42}, 24),
			inline: true,
		},
		{
			name:   "overflow-25B-flowspec-evpn",
			fam:    family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIFlowSpec},
			raw:    bytes.Repeat([]byte{0x55}, 25),
			inline: false,
		},
		{
			name:   "overflow-48B-evpn",
			fam:    family.Family{AFI: family.AFIL2VPN, SAFI: family.SAFIEVPN},
			raw:    bytes.Repeat([]byte{0x7A}, 48),
			inline: false,
		},
	}

	var kept []*adjOutOwed
	var wants [][]byte
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			input := append([]byte(nil), tc.raw...)
			want := append([]byte(nil), tc.raw...)
			key := adjOutKey{path: fwdPathKey{family: tc.fam, length: 1, nlri: [fwdPathNLRIMax]byte{byte(i)}}}

			table.mu.Lock()
			rec := table.owe(key, session, tc.fam, input)
			table.mu.Unlock()

			// Mutating caller input must never corrupt record.nlri.
			for j := range input {
				input[j] ^= 0xFF
			}
			require.Equal(t, want, rec.nlri)

			inlinePtr := unsafe.SliceData(rec.nlriInline[:])
			nlriPtr := unsafe.SliceData(rec.nlri)
			if tc.inline {
				require.Equal(t, inlinePtr, nlriPtr, "NLRI <= %d octets must alias nlriInline", len(rec.nlriInline))
			} else {
				require.NotEqual(t, inlinePtr, nlriPtr, "NLRI > %d octets must allocate overflow slice", len(rec.nlriInline))
			}

			kept = append(kept, rec)
			wants = append(wants, want)
		})
	}

	// Dropping the owed set and slab must leave previously retained record.nlri
	// slices valid and uncorrupted while callers still reference them.
	table.mu.Lock()
	table.dropOwed()
	table.mu.Unlock()
	for i, rec := range kept {
		require.Equal(t, wants[i], rec.nlri, "retained nlri %d must remain intact after dropOwed", i)
	}
}

// TestAdjOutOwedSlabReclaimAndAllocs verifies that bulk owe allocates in slab
// chunks with inline NLRI and lazy done (far fewer than one allocation per
// key), reclaims map buckets and slab memory once drained past
// adjRIBOutOwedReclaimThreshold, and reuses slab slots with zero allocations
// across small steady-state cycles.
//
// VALIDATES: Finding #4a slab chunking, map/slab reclaim, and steady-state
// zero-allocation reuse.
// PREVENTS: 300k individual adjOutOwed, nlri, and chan struct{} allocations
// and retained oversized table.owed maps after mass teardown.
func TestAdjOutOwedSlabReclaimAndAllocs(t *testing.T) {
	session := NewSession(NewPeerSettings(netip.MustParseAddr("192.0.2.3"), 65000, 65001, 0x01020303))

	const bulkKeys = 2000
	keys := make([]adjOutKey, bulkKeys)
	raws := make([][]byte, bulkKeys)
	for i := range bulkKeys {
		raws[i] = ipv4Slash24Wire(i)
		keys[i] = makeTestOwedKey(t, family.IPv4Unicast, raws[i], false)
	}

	// Before this fix, 2,000 owes performed >= 6,000 allocations (2,000 structs
	// + 2,000 channels + 2,000 NLRI slices + map growth). With slab chunking,
	// inline NLRI, and lazy done, 2,000 owes should take < 150 allocations
	// total (including map bucket growth from nil to 2,000 entries).
	allocs := testing.AllocsPerRun(5, func() {
		table := &adjRIBOut{session: session}
		table.mu.Lock()
		for i := range bulkKeys {
			table.owe(keys[i], session, family.IPv4Unicast, raws[i])
		}
		for i := range bulkKeys {
			table.removeOwed(keys[i], table.owed[keys[i]])
		}
		table.mu.Unlock()
	})
	require.Less(t, allocs, float64(150),
		"bulk owe+remove of %d keys allocated %.0f objects (expected slab+map only, < 150)", bulkKeys, allocs)

	// Reclaim check: draining >= adjRIBOutOwedReclaimThreshold resets owed,
	// owedSlab, and peakOwed so Go GC reclaims hash buckets and slab chunks.
	table := &adjRIBOut{session: session}
	table.mu.Lock()
	for i := range bulkKeys {
		table.owe(keys[i], session, family.IPv4Unicast, raws[i])
	}
	require.Equal(t, bulkKeys, table.peakOwed)
	for i := range bulkKeys {
		table.removeOwed(keys[i], table.owed[keys[i]])
	}
	require.Nil(t, table.owed, "table.owed must be nil after draining >= %d keys", adjRIBOutOwedReclaimThreshold)
	require.Nil(t, table.owedSlab.chunk, "table.owedSlab must be cleared after draining >= %d keys", adjRIBOutOwedReclaimThreshold)
	require.Zero(t, table.peakOwed)

	// Small steady-state cycle below threshold reuses remaining slots in the
	// initial 16-slot slab chunk with zero allocations. AllocsPerRun(1, ...)
	// runs one warm-up plus one measured iteration, so 7 keys per run uses
	// slots 1..14 of the 16-slot chunk without triggering a new chunk.
	rec0 := table.owe(keys[0], session, family.IPv4Unicast, raws[0])
	table.removeOwed(keys[0], rec0)
	require.NotNil(t, table.owed, "small steady-state cycle keeps map")
	require.Equal(t, adjRIBOutOwedChunkMin, len(table.owedSlab.chunk))
	const steadyBatch = (adjRIBOutOwedChunkMin - 2) / 2
	steadyAllocs := testing.AllocsPerRun(1, func() {
		for i := 1; i <= steadyBatch; i++ {
			rec := table.owe(keys[i], session, family.IPv4Unicast, raws[i])
			table.removeOwed(keys[i], rec)
		}
	})
	table.mu.Unlock()
	require.Zero(t, steadyAllocs, "steady-state owes within one slab chunk must allocate 0 objects")
}

// TestAdjOutOwedElectableExcludedZeroAlloc verifies that electableExcluded
// returns nil with zero allocations when no excluded source applies, and
// returns the exact unlifted sources when exclusions apply.
//
// VALIDATES: Finding #4b zero-alloc fast path in adjOutOwed.electableExcluded.
// PREVENTS: per-record slice allocation during snapshotChunk for explicit
// withdrawals or lifted exclusions.
func TestAdjOutOwedElectableExcludedZeroAlloc(t *testing.T) {
	empty := &adjOutOwed{}
	require.Nil(t, empty.electableExcluded())
	require.Zero(t, testing.AllocsPerRun(100, func() {
		if got := empty.electableExcluded(); got != nil {
			t.Fatalf("expected nil, got %v", got)
		}
	}))

	liveSource := NewPeer(NewPeerSettings(netip.MustParseAddr("192.0.2.10"), 65000, 65002, 0x0102030a))
	liveSource.state.Store(int32(PeerStateEstablished))
	liveSource.advanceForwardGeneration()
	gen := liveSource.forwardGeneration.Load()

	lifted := &adjOutOwed{
		excluded:   []adjOutExclusion{{source: liveSource.sourceOwner, generation: gen}},
		announcers: []adjOutAnnouncer{{source: liveSource, generation: gen}},
	}
	require.Nil(t, lifted.electableExcluded())
	require.Zero(t, testing.AllocsPerRun(100, func() {
		if got := lifted.electableExcluded(); got != nil {
			t.Fatalf("expected nil when all exclusions lifted, got %v", got)
		}
	}))

	active := &adjOutOwed{
		excluded: []adjOutExclusion{{source: liveSource.sourceOwner, generation: gen}},
	}
	require.Equal(t, []uint64{liveSource.sourceOwner}, active.electableExcluded())
}

// TestRecoverySnapshotChunkMultiFamilyAndPartialClear verifies that
// snapshotChunk extracts bounded single-family chunks into a reusable buffer,
// clears movers and announced ONLY on extracted records, ignores foreign
// sessions and tearing-down sessions, and drains multi-family owed sets cleanly.
//
// VALIDATES: Finding #4b bounded chunk snapshotting and selective mark clearing.
// PREVENTS: full-table snapshot allocations, clearing movers/announced on
// unextracted keys, and starving a second address family.
func TestRecoverySnapshotChunkMultiFamilyAndPartialClear(t *testing.T) {
	peer := NewPeer(NewPeerSettings(netip.MustParseAddr("192.0.2.4"), 65000, 65001, 0x01020304))
	session := NewSession(peer.Settings())
	otherSession := NewSession(peer.Settings())
	peer.adjOut.session = session

	const v4Count = 600
	const v6Count = 400
	table := &peer.adjOut
	table.mu.Lock()
	for i := range v4Count {
		raw := ipv4Slash24Wire(i)
		key := makeTestOwedKey(t, family.IPv4Unicast, raw, false)
		rec := table.owe(key, session, family.IPv4Unicast, raw)
		rec.announced = true
		rec.movers = append(rec.movers, adjOutPath{received: uint32(i)})
	}
	for i := range v6Count {
		raw := ipv6Slash48Wire(i)
		key := makeTestOwedKey(t, family.IPv6Unicast, raw, false)
		rec := table.owe(key, session, family.IPv6Unicast, raw)
		rec.announced = true
		rec.movers = append(rec.movers, adjOutPath{received: uint32(i)})
	}
	// Inject a foreign-session record to verify snapshotChunk skips it.
	foreignRaw := ipv4Slash24Wire(9999)
	foreignKey := makeTestOwedKey(t, family.IPv4Unicast, foreignRaw, false)
	table.owe(foreignKey, otherSession, family.IPv4Unicast, foreignRaw)
	table.mu.Unlock()

	w := &recoveryWorker{peer: peer, session: session}
	const limit = 200
	seen := make(map[adjOutKey]bool, v4Count+v6Count)
	seenV4 := 0
	seenV6 := 0
	rounds := 0

	for {
		fam, chunk, more := w.snapshotChunk(w.snapshotBuf, limit)
		w.snapshotBuf = chunk[:0]
		if len(chunk) == 0 {
			require.False(t, more, "empty chunk must not report more")
			break
		}
		rounds++
		require.LessOrEqual(t, len(chunk), limit)

		// Verify extracted records had movers/announced cleared, while unextracted
		// records for this session still retain theirs.
		extractedSet := make(map[adjOutKey]bool, len(chunk))
		for i := range chunk {
			require.Equal(t, fam, chunk[i].record.family, "all keys in one chunk must share a family")
			require.False(t, seen[chunk[i].key], "key must not be extracted twice once removed")
			seen[chunk[i].key] = true
			extractedSet[chunk[i].key] = true
			if fam == family.IPv4Unicast {
				seenV4++
			} else {
				seenV6++
			}
		}

		table.mu.Lock()
		for key, rec := range table.owed {
			if rec.session != session {
				continue
			}
			if extractedSet[key] {
				require.False(t, rec.announced, "extracted record must have announced cleared")
				require.Empty(t, rec.movers, "extracted record must have movers cleared")
			} else {
				require.True(t, rec.announced, "unextracted record must keep announced intact")
				require.NotEmpty(t, rec.movers, "unextracted record must keep movers intact")
			}
		}
		for i := range chunk {
			table.removeOwed(chunk[i].key, chunk[i].record)
		}
		remaining := 0
		for _, rec := range table.owed {
			if rec.session == session {
				remaining++
			}
		}
		table.mu.Unlock()

		clear(chunk)
		if remaining > 0 {
			require.True(t, more, "more must be true while %d keys remain for this session", remaining)
		}
	}

	require.Equal(t, v4Count, seenV4, "every IPv4 key must be drained")
	require.Equal(t, v6Count, seenV6, "every IPv6 key must be drained")
	require.GreaterOrEqual(t, rounds, 5, "1,000 keys at limit 200 requires at least 5 bounded chunks")

	// When tearingDown is set, snapshotChunk returns empty without touching owed.
	raw := ipv4Slash24Wire(42)
	key := makeTestOwedKey(t, family.IPv4Unicast, raw, false)
	table.mu.Lock()
	table.owe(key, session, family.IPv4Unicast, raw)
	table.mu.Unlock()
	session.tearingDown.Store(true)
	_, chunk, more := w.snapshotChunk(w.snapshotBuf, limit)
	require.Empty(t, chunk)
	require.False(t, more)
}

// TestRecoveryWorkerStuckKeysAndEarlyCancelRaceFree verifies that re-owed keys
// converge without spinning, idle buffers are released when the owed set
// drains, and canceling w.ctx while an admission is in flight on the forward
// worker leaves the in-flight slices untouched so no data race occurs under
// -race.
//
// VALIDATES: retry convergence, idle buffer release, and race-free early
// cancellation ownership transfer.
// PREVENTS: infinite spinning on retried keys, idle memory retention on
// recoveryWorker, and use-after-free / data races on ctx.Done().
func TestRecoveryWorkerStuckKeysAndEarlyCancelRaceFree(t *testing.T) {
	t.Run("reowed-keys-converge-and-release-idle-buffers", func(t *testing.T) {
		rail := newOwedRail(t)
		const keys = 8
		prefixes := make([][]byte, keys)
		for i := range keys {
			prefixes[i] = ipv4Slash24Wire(i + 1)
			rail.forward(t, false, prefixes[i])
		}
		for i := range keys {
			rail.forward(t, true, prefixes[i])
		}
		// Hold the first lookup, bump epoch on the in-flight key to force a
		// retry (recoveryKeyLeftOwed), then release lookups until all keys
		// settle.
		first := rail.request(t)
		require.NotEmpty(t, first.Keys)

		table := &rail.destination.adjOut
		bumped := false
		table.mu.Lock()
		for _, rec := range table.owed {
			if bytes.Equal(rec.nlri, first.Keys[0].NLRI) {
				rec.epoch++
				bumped = true
				break
			}
		}
		table.mu.Unlock()
		require.True(t, bumped, "in-flight key must still be owed while lookup is held")

		rail.release <- nil
		// Retry round for the epoch-bumped key (and any remaining chunks).
		deadline := time.Now().Add(5 * time.Second)
		for len(rail.owed()) != 0 && time.Now().Before(deadline) {
			select {
			case <-rail.requests:
				rail.release <- nil
			case <-time.After(10 * time.Millisecond):
			}
		}
		require.Empty(t, rail.owed(), "all keys including the retried key must settle")

		worker := rail.destination.currentSession().recovery.Load()
		require.NotNil(t, worker)
		rail.destination.currentSession().joinRecovery()
		require.Nil(t, worker.snapshotBuf)
		require.Nil(t, worker.reqKeysBuf)
		require.Nil(t, worker.admitKeysBuf)
		require.Nil(t, worker.itemsBuf)
		require.Nil(t, worker.itemKeysBuf)
	})

	t.Run("early-ctx-cancel-no-race", func(t *testing.T) {
		entered := make(chan struct{}, 1)
		unblock := make(chan struct{})
		finished := make(chan struct{}, 1)
		r, source, destination, _, _ := newSyncOrderRailWith(t, func(key fwdKey, items []fwdItem) {
			hasRecovery := false
			for i := range items {
				if items[i].recovery != nil {
					hasRecovery = true
					break
				}
			}
			if hasRecovery {
				select {
				case entered <- struct{}{}:
				default:
				}
				<-unblock
				fwdBatchHandler(key, items)
				select {
				case finished <- struct{}{}:
				default:
				}
				return
			}
			fwdBatchHandler(key, items)
		})
		r.clock = clock.RealClock{}
		r.api = flowForwardPluginServer(t, New(&Config{ListenAddr: "127.0.0.1:0"}))
		lowEventually(t, func() bool {
			command := r.api.Dispatcher().Registry().Lookup(recoveryCommandName)
			return command != nil && command.Process != nil
		}, "recovery command owner registered")
		destination.reactor = r
		destination.testInitialSync().sendingInitialRoutes.Store(0)
		attachRecoveryOwner(t, r, source)

		owner := ribevents.PublishRecovery(func(request ribevents.RecoveryRequest) ([]ribevents.RecoveryOutcome, error) {
			return recoveryWithdrawAnswer(request), nil
		})
		t.Cleanup(owner.Close)

		// Install two prefixes so recovery has real work to admit.
		p0 := ipv4Slash24Wire(100)
		p1 := ipv4Slash24Wire(101)
		require.NoError(t, ownershipWriterForward(t, destination, source,
			ownershipRailBody(family.IPv4Unicast, false, p0, 0), false))
		require.NoError(t, ownershipWriterForward(t, destination, source,
			ownershipRailBody(family.IPv4Unicast, false, p1, 0), false))

		session := destination.currentSession()
		table := &destination.adjOut
		k0 := makeTestOwedKey(t, family.IPv4Unicast, p0, false)
		k1 := makeTestOwedKey(t, family.IPv4Unicast, p1, false)
		table.mu.Lock()
		r0 := table.owe(k0, session, family.IPv4Unicast, p0)
		r1 := table.owe(k1, session, family.IPv4Unicast, p1)
		table.mu.Unlock()

		ctx, cancel := context.WithCancel(t.Context())
		w := &recoveryWorker{
			adapter: &reactorAPIAdapter{r: r},
			peer:    destination,
			session: session,
			ctx:     ctx,
			cancel:  cancel,
		}
		// Pre-populate worker buffers so cancel must detach rather than reuse them.
		w.admitKeysBuf = make([]recoveryAdmitKey, 0, 4)
		w.itemsBuf = make([]fwdItem, 0, 4)
		w.itemKeysBuf = make([]int, 0, 4)

		errCh := make(chan error, 1)
		go func() {
			errCh <- w.decide(family.IPv4Unicast, []recoveryOwedKey{
				{key: k0, record: r0, epoch: r0.epoch},
			})
		}()

		// Wait until the forward worker has the first admission in hand, then
		// cancel the context while the forward worker is still blocked.
		<-entered
		cancel()
		err := <-errCh
		require.True(t, errors.Is(err, context.Canceled), "early cancel must return context.Canceled, got %v", err)

		// Worker MUST have nil'd its buffer fields so a subsequent decide on
		// fresh buffers never races with the still-blocked first admission.
		require.Nil(t, w.admitKeysBuf)
		require.Nil(t, w.itemsBuf)
		require.Nil(t, w.itemKeysBuf)

		// Unblock the first admission while running a second decide concurrently
		// to exercise -race across both admissions.
		w.ctx = t.Context()
		close(unblock)
		err2 := w.decide(family.IPv4Unicast, []recoveryOwedKey{
			{key: k1, record: r1, epoch: r1.epoch},
		})
		require.NoError(t, err2)
		<-finished

		// After the normal second decide completes, the worker reclaimed its
		// fresh buffers with capacity ready for reuse.
		require.NotNil(t, w.admitKeysBuf)
		require.NotNil(t, w.itemsBuf)
		require.NotNil(t, w.itemKeysBuf)
	})
}

// TestRecoveryChunkStagingAndMergeAllocs verifies Finding #2 and Finding #4b
// allocation reductions using testing.AllocsPerRun on 500-key chunks:
//   - snapshotChunk into a reused buffer allocates 0 times;
//   - queueRecoveryWithdrawal + mark into worker-reused slices allocates 0 times;
//   - recoveryBucketMerge packs 500 withdrawals in <= 6 allocations total.
//
// VALIDATES: zero-alloc chunk snapshot, zero-alloc withdrawal staging, and
// bounded constant-alloc packing in recoveryBucketMerge.
// PREVENTS: regressing to 10x fwdItem growslice per chunk (390.7 MB) or
// full-table snapshot allocation (74.4 MB).
func TestRecoveryChunkStagingAndMergeAllocs(t *testing.T) {
	const totalKeys = 5000
	const chunkSize = recoveryLookupKeysMax

	peer := NewPeer(NewPeerSettings(netip.MustParseAddr("192.0.2.5"), 65000, 65001, 0x01020305))
	session := NewSession(peer.Settings())
	peer.adjOut.session = session

	nlris := make([][]byte, chunkSize)
	for i := range chunkSize {
		nlris[i] = ipv4Slash24Wire(i)
	}

	table := &peer.adjOut
	table.mu.Lock()
	for i := range totalKeys {
		raw := ipv4Slash24Wire(i)
		key := makeTestOwedKey(t, family.IPv4Unicast, raw, false)
		table.owe(key, session, family.IPv4Unicast, raw)
	}
	table.mu.Unlock()

	// 1. Bounded snapshotChunk into a pre-sized worker buffer allocates 0 times.
	w := &recoveryWorker{peer: peer, session: session}
	_, warmChunk, more := w.snapshotChunk(w.snapshotBuf, chunkSize)
	require.Len(t, warmChunk, chunkSize)
	require.True(t, more)
	clear(warmChunk)
	w.snapshotBuf = warmChunk[:0]

	snapAllocs := testing.AllocsPerRun(20, func() {
		_, chunk, hasMore := w.snapshotChunk(w.snapshotBuf, chunkSize)
		if len(chunk) != chunkSize {
			t.Fatalf("chunk len = %d, want %d", len(chunk), chunkSize)
		}
		if !hasMore {
			t.Fatal("expected more == true")
		}
		clear(chunk)
		w.snapshotBuf = chunk[:0]
	})
	require.Zero(t, snapAllocs, "snapshotChunk into reused snapshotBuf must allocate 0 objects")

	// 2. Staging 500 withdrawals into worker-reused itemsBuf and itemKeysBuf
	// allocates 0 times (down from 10 fwdItem growslice allocations / 642 KB
	// per chunk).
	w.itemsBuf = make([]fwdItem, 0, chunkSize)
	w.itemKeysBuf = make([]int, 0, chunkSize)
	admission := recoveryAdmission{
		peer:    peer,
		session: session,
		keys:    make([]recoveryAdmitKey, chunkSize),
	}
	for k := range admission.keys {
		admission.keys[k].outcome = recoveryKeyWrite
	}

	stageAllocs := testing.AllocsPerRun(50, func() {
		admission.items = w.takeItems(chunkSize)
		admission.itemKeys = w.takeItemKeys(chunkSize)
		for k := range chunkSize {
			if err := queueRecoveryWithdrawal(peer, nlris[k], family.IPv4Unicast, &admission, false); err != nil {
				t.Fatalf("queueRecoveryWithdrawal: %v", err)
			}
			admission.mark(k)
		}
		clear(admission.items)
		w.itemsBuf = admission.items[:0]
		w.itemKeysBuf = admission.itemKeys[:0]
	})
	require.Zero(t, stageAllocs, "staging %d withdrawals into reused buffers must allocate 0 objects", chunkSize)

	// 3. recoveryBucketMerge packs 500 IPv4 /24 withdrawals into 1 UPDATE with
	// constant allocations (sections, staged, flatStaged, 1 rawBodies slice,
	// 1 wire body = 5 allocs; no per-item growslice).
	admission.items = w.takeItems(chunkSize)
	admission.itemKeys = w.takeItemKeys(chunkSize)
	for k := range chunkSize {
		require.NoError(t, queueRecoveryWithdrawal(peer, nlris[k], family.IPv4Unicast, &admission, false))
		admission.mark(k)
	}
	maxBody := fwdBucketMaxBodySize(false)
	// Warm recoveryPackBufPool once before measuring.
	secs, stg := recoveryBucketMerge(&admission, maxBody)
	require.Len(t, secs, 1)
	require.Len(t, stg[0], chunkSize)

	mergeAllocs := testing.AllocsPerRun(50, func() {
		sections, staged := recoveryBucketMerge(&admission, maxBody)
		if len(sections) != 1 {
			t.Fatalf("sections = %d, want 1", len(sections))
		}
		if len(staged[0]) != chunkSize {
			t.Fatalf("staged[0] = %d, want %d", len(staged[0]), chunkSize)
		}
	})
	require.LessOrEqual(t, mergeAllocs, float64(6),
		"recoveryBucketMerge of %d withdrawals allocated %.0f objects, want <= 6", chunkSize, mergeAllocs)
}
