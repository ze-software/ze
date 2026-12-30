// Design: docs/architecture/plugin/rib-storage-design.md -- best-path replay completion and emit ordering
// Related: rib_bestchange.go -- replayBestPaths, publishBestChanges, bestChangeEmitMu
// Related: register.go -- ribBusSends declares bgp-rib:replay-complete

package rib

import (
	"bytes"
	"errors"
	"log/slog"
	"net/netip"
	"slices"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/replay"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/ze"
)

// replayHookBus is a minimal ze.EventBus for replay tests that need either an
// injected emit error or an in-flight callback during Emit.
type replayHookBus struct {
	mu     sync.Mutex
	events []testEvent
	onEmit func(namespace, eventType string, payload any) error
}

var _ ze.EventBus = (*replayHookBus)(nil)

func (b *replayHookBus) Emit(namespace, eventType string, payload any) (int, error) {
	b.mu.Lock()
	b.events = append(b.events, testEvent{Namespace: namespace, EventType: eventType, Payload: payload})
	hook := b.onEmit
	b.mu.Unlock()
	if hook != nil {
		if err := hook(namespace, eventType, payload); err != nil {
			return 0, err
		}
	}
	return 1, nil
}

func (b *replayHookBus) Subscribe(_, _ string, _ func(any)) func() {
	return func() {}
}

func (b *replayHookBus) snapshot() []testEvent {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.events)
}

func testIPv6UnicastAttrs(nh netip.Addr) []byte {
	nhBytes := nh.AsSlice()
	attrs := append([]byte{
		0x40, 1, 1, 0, // ORIGIN: IGP
		0x80, 14, 21, 0, 2, 1, 16, // MP_REACH_NLRI: AFI=2, SAFI=1, nhLen=16
	}, nhBytes...)
	return append(attrs, 0) // reserved byte
}

func restoreEventBus(t *testing.T) {
	t.Helper()
	prev := eventBusPtr.Load()
	t.Cleanup(func() { eventBusPtr.Store(prev) })
}

// VALIDATES: replayBestPaths emits (bgp-rib, replay-complete) carrying the
// request's ReplayID strictly after the final replay BestChange batch (both
// when multiple families hold routes and when the table is empty), and
// ribBusSends declares bgp-rib:replay-complete for forked authorization.
// PREVENTS: a BMP Loc-RIB dump never closing empty families or closing a dump
// before all batches have left the RIB.
func TestReplayBestPathsEmitsCompletionAfterBatches(t *testing.T) {
	wantSend := ribevents.Namespace + ":" + ribevents.EventReplayComplete
	require.True(t, slices.ContainsFunc(ribBusSends(), func(d rpc.MessageSendDecl) bool {
		return d.Message == wantSend
	}), "ribBusSends must declare bgp-rib:replay-complete")

	t.Run("non-empty-table", func(t *testing.T) {
		restoreEventBus(t)
		bus := newTestEventBus()
		r := newTestRIBManagerWithBus(bus)
		v4NH := netip.MustParseAddr("192.168.1.1")
		v6NH := netip.MustParseAddr("2001:db8::1")
		electionFixtureLocRIB(t, r, v4NH, v6NH)

		peerAddr := netip.MustParseAddr("192.0.2.1")
		r.peerMeta[1] = &peerMetadata{Address: peerAddr, PeerASN: 65001, LocalASN: 65000}
		r.bgpPeers[1] = storage.NewPeerRIB(peerAddr.String())

		v4Prefix := ipv4Prefix(24, 10, 0, 0)
		r.bgpPeers[1].Insert(family.IPv4Unicast, makeAttrBytes([4]byte{192, 168, 1, 1}), v4Prefix)
		_, okV4 := r.checkBestPathChange(family.IPv4Unicast, v4Prefix, false, nil)
		require.True(t, okV4)

		v6Prefix := []byte{48, 0x20, 0x01, 0x0d, 0xb8, 0x00, 0x01}
		r.bgpPeers[1].Insert(family.IPv6Unicast, testIPv6UnicastAttrs(v6NH), v6Prefix)
		_, okV6 := r.checkBestPathChange(family.IPv6Unicast, v6Prefix, false, nil)
		require.True(t, okV6)

		bus.mu.Lock()
		bus.events = nil
		bus.mu.Unlock()

		const token uint64 = 42
		r.replayBestPaths(&replay.Request{ReplayID: token})

		bus.mu.Lock()
		events := slices.Clone(bus.events)
		bus.mu.Unlock()

		require.Len(t, events, 3, "expected IPv4 batch, IPv6 batch, and replay-complete")
		seenFamilies := make(map[family.Family]bool, 2)
		for i := range 2 {
			assert.Equal(t, ribevents.Namespace, events[i].Namespace)
			assert.Equal(t, ribevents.EventBestChange, events[i].EventType)
			batch, ok := events[i].Payload.(*ribevents.BestChangeBatch)
			require.True(t, ok, "event %d payload type %T", i, events[i].Payload)
			assert.Equal(t, token, batch.ReplayID)
			assert.True(t, batch.IsReplay())
			seenFamilies[batch.Family] = true
		}
		assert.True(t, seenFamilies[family.IPv4Unicast], "missing IPv4 unicast replay batch")
		assert.True(t, seenFamilies[family.IPv6Unicast], "missing IPv6 unicast replay batch")

		last := events[2]
		assert.Equal(t, ribevents.Namespace, last.Namespace)
		assert.Equal(t, ribevents.EventReplayComplete, last.EventType)
		complete, ok := last.Payload.(*replay.Request)
		require.True(t, ok, "completion payload type %T", last.Payload)
		assert.Equal(t, token, complete.ReplayID)
	})

	t.Run("empty-table", func(t *testing.T) {
		restoreEventBus(t)
		bus := newTestEventBus()
		r := newTestRIBManagerWithBus(bus)

		const token uint64 = 7
		r.replayBestPaths(&replay.Request{ReplayID: token})

		bus.mu.Lock()
		events := slices.Clone(bus.events)
		bus.mu.Unlock()

		require.Len(t, events, 1, "empty table still emits replay-complete")
		assert.Equal(t, ribevents.Namespace, events[0].Namespace)
		assert.Equal(t, ribevents.EventReplayComplete, events[0].EventType)
		complete, ok := events[0].Payload.(*replay.Request)
		require.True(t, ok, "completion payload type %T", events[0].Payload)
		assert.Equal(t, token, complete.ReplayID)
	})

	t.Run("nil-request", func(t *testing.T) {
		restoreEventBus(t)
		bus := newTestEventBus()
		r := newTestRIBManagerWithBus(bus)

		r.replayBestPaths(nil)

		assert.Zero(t, bus.eventCount(), "nil request must emit nothing")
	})
}

// VALIDATES: AC-13 -- when any BestChange.Emit fails during replayBestPaths,
// the RIB logs a warning naming the replay token, the error, and the
// registered doctor code, and withholds (bgp-rib, replay-complete).
// PREVENTS: asserting a completed dump (End-of-RIB, RFC 7854 Section 3.3)
// after a replay batch failed to leave the RIB.
func TestReplayBestPathsWithholdsCompletionAfterFailedEmit(t *testing.T) {
	restoreEventBus(t)
	prevLogger := loggerPtr.Load()
	t.Cleanup(func() { loggerPtr.Store(prevLogger) })

	var logBuf bytes.Buffer
	SetLogger(slog.New(slog.NewJSONHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelWarn})))

	injectedErr := errors.New("injected best-change emit failure")
	bus := &replayHookBus{
		onEmit: func(_, eventType string, payload any) error {
			if eventType != ribevents.EventBestChange {
				return nil
			}
			batch, ok := payload.(*ribevents.BestChangeBatch)
			if !ok {
				return nil
			}
			if batch.Family == family.IPv6Unicast {
				return injectedErr
			}
			return nil
		},
	}
	SetEventBus(bus)
	r := newRIBManager(nil)
	v4NH := netip.MustParseAddr("192.168.1.1")
	v6NH := netip.MustParseAddr("2001:db8::1")
	electionFixtureLocRIB(t, r, v4NH, v6NH)

	peerAddr := netip.MustParseAddr("192.0.2.1")
	r.peerMeta[1] = &peerMetadata{Address: peerAddr, PeerASN: 65001, LocalASN: 65000}
	r.bgpPeers[1] = storage.NewPeerRIB(peerAddr.String())

	v4Prefix := ipv4Prefix(24, 10, 0, 0)
	r.bgpPeers[1].Insert(family.IPv4Unicast, makeAttrBytes([4]byte{192, 168, 1, 1}), v4Prefix)
	_, okV4 := r.checkBestPathChange(family.IPv4Unicast, v4Prefix, false, nil)
	require.True(t, okV4)

	v6Prefix := []byte{48, 0x20, 0x01, 0x0d, 0xb8, 0x00, 0x01}
	r.bgpPeers[1].Insert(family.IPv6Unicast, testIPv6UnicastAttrs(v6NH), v6Prefix)
	_, okV6 := r.checkBestPathChange(family.IPv6Unicast, v6Prefix, false, nil)
	require.True(t, okV6)

	const token uint64 = 77
	r.replayBestPaths(&replay.Request{ReplayID: token})

	bestChangeCount := 0
	for _, ev := range bus.snapshot() {
		if ev.EventType == ribevents.EventBestChange {
			bestChangeCount++
		}
		assert.NotEqual(t, ribevents.EventReplayComplete, ev.EventType,
			"replay-complete must be withheld when any batch emit failed")
	}
	assert.Equal(t, 2, bestChangeCount, "both families should have been attempted")

	logged := logBuf.String()
	assert.Contains(t, logged, `"replay-id":77`, "warning must name the replay token")
	assert.Contains(t, logged, codeDoctorBGPRIBEventNotEmitted, "warning must carry the doctor code")
	assert.Contains(t, logged, injectedErr.Error(), "warning must carry the emit error")
}

// VALIDATES: AC-9 / R-4 -- bestChangeEmitMu serializes replayBestPaths
// (exclusive lock across collectBestPaths, BestChange.Emit, and
// ReplayComplete.Emit) against concurrent incremental withdrawals in
// publishBestChanges (shared lock around BestChange.Emit).
// PREVENTS: a concurrent incremental withdrawal overtaking a replay Add on
// (bgp-rib, best-change) and leaving a withdrawn route alive on BMP or other
// consumers.
func TestReplayBestPathsOrdersAgainstIncrementalWithdraw(t *testing.T) {
	restoreEventBus(t)

	r := newRIBManager(nil)
	electionFixtureLocRIB(t, r, netip.MustParseAddr("192.168.1.1"))
	peerAddr := netip.MustParseAddr("192.0.2.1")
	r.peerMeta[1] = &peerMetadata{Address: peerAddr, PeerASN: 65001, LocalASN: 65000}
	fam := family.IPv4Unicast
	prefix := ipv4Prefix(24, 10, 0, 0)
	r.bgpPeers[1] = storage.NewPeerRIB(peerAddr.String())
	r.bgpPeers[1].Insert(fam, makeAttrBytes([4]byte{192, 168, 1, 1}), prefix)
	_, ok := r.checkBestPathChange(fam, prefix, false, nil)
	require.True(t, ok)

	const token uint64 = 99
	var (
		wg               sync.WaitGroup
		withdrawStarted  bool
		withdrawReady    = make(chan struct{})
		unlockedOnBatch  bool
		unlockedOnFinish bool
	)
	bus := &replayHookBus{
		onEmit: func(namespace, eventType string, payload any) error {
			if namespace != ribevents.Namespace {
				return nil
			}
			if eventType == ribevents.EventReplayComplete {
				if bestChangeEmitMu.TryRLock() {
					unlockedOnFinish = true
					bestChangeEmitMu.RUnlock()
				}
				return nil
			}
			if eventType != ribevents.EventBestChange {
				return nil
			}
			batch, ok := payload.(*ribevents.BestChangeBatch)
			if !ok {
				return nil
			}
			if batch.ReplayID != token {
				return nil
			}
			if withdrawStarted {
				return nil
			}
			withdrawStarted = true
			if bestChangeEmitMu.TryRLock() {
				unlockedOnBatch = true
				bestChangeEmitMu.RUnlock()
			}
			// Elect and attempt to publish the withdrawal while replayBestPaths
			// is mid-emit. bestChangeEmitMu must hold the incremental emit
			// until replayBestPaths finishes ReplayComplete and unlocks.
			wg.Go(func() {
				r.bgpPeers[1].Withdraw(fam, prefix)
				change, changed := r.checkBestPathChange(fam, prefix, false, nil)
				if !changed {
					close(withdrawReady)
					return
				}
				close(withdrawReady)
				r.publishBestChanges([]bestChangeEntry{change}, fam)
			})
			<-withdrawReady
			return nil
		},
	}
	SetEventBus(bus)

	r.replayBestPaths(&replay.Request{ReplayID: token})
	wg.Wait()

	require.True(t, withdrawStarted, "replay batch callback must have fired")
	assert.False(t, unlockedOnBatch, "bestChangeEmitMu must be held exclusively during replay BestChange.Emit")
	assert.False(t, unlockedOnFinish, "bestChangeEmitMu must be held exclusively during ReplayComplete.Emit")

	var ribEvs []testEvent
	for _, ev := range bus.snapshot() {
		if ev.Namespace == ribevents.Namespace {
			ribEvs = append(ribEvs, ev)
		}
	}
	require.Len(t, ribEvs, 3, "expected replay Add, ReplayComplete, then incremental Withdraw")

	assert.Equal(t, ribevents.EventBestChange, ribEvs[0].EventType)
	replayBatch, ok := ribEvs[0].Payload.(*ribevents.BestChangeBatch)
	require.True(t, ok)
	assert.Equal(t, token, replayBatch.ReplayID)
	require.Len(t, replayBatch.Changes, 1)
	assert.Equal(t, ribevents.BestChangeAdd, replayBatch.Changes[0].Action)
	assert.Equal(t, netip.MustParsePrefix("10.0.0.0/24"), replayBatch.Changes[0].Prefix)

	assert.Equal(t, ribevents.EventReplayComplete, ribEvs[1].EventType)
	complete, ok := ribEvs[1].Payload.(*replay.Request)
	require.True(t, ok)
	assert.Equal(t, token, complete.ReplayID)

	assert.Equal(t, ribevents.EventBestChange, ribEvs[2].EventType)
	withdrawBatch, ok := ribEvs[2].Payload.(*ribevents.BestChangeBatch)
	require.True(t, ok)
	assert.Zero(t, withdrawBatch.ReplayID)
	require.Len(t, withdrawBatch.Changes, 1)
	assert.Equal(t, ribevents.BestChangeWithdraw, withdrawBatch.Changes[0].Action)
	assert.Equal(t, netip.MustParsePrefix("10.0.0.0/24"), withdrawBatch.Changes[0].Prefix)
}
