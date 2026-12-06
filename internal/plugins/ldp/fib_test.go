// Design: docs/architecture/ldp/mpls-ldp.md -- ldpFIB (mpls-fib, label-binding) and egress OpPop tests
package ldp

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net/netip"
	"slices"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/server"
	mplsfibevents "github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/core/replay"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/ze"
)

const (
	testPeerAKey = "10.0.0.1:0"
	testPeerBKey = "10.0.0.2:0"
)

// VALIDATES: concurrent label-binding updates and egress pop operations do not
// race when run under -race.
func TestLDPFIBConcurrentSameFEC(t *testing.T) {
	bus := &captureBus{}
	fib := newLDPFIB(bus, slogutil.DiscardLogger())
	lib := newLIB()
	fec := netip.MustParsePrefix("10.9.0.0/24")
	nh := netip.MustParseAddr("10.0.0.2")

	var wg sync.WaitGroup
	for range 32 {
		wg.Go(func() {
			fib.withReconcileLock(func() {
				lib.AddRemoteWithNextHops(fec, 17000, testPeerAKey, nh, []netip.Addr{nh})
				applyRemoteBinding(fib, fec, 17000, testPeerAKey, []netip.Addr{nh}, slogutil.DiscardLogger())
				withdrawRemoteBinding(fib, lib, fec, testPeerAKey, slogutil.DiscardLogger())
			})
			fib.programPop(fec, 18000)
			fib.removePop(fec, 18000)
		})
	}
	wg.Wait()
}

// captureBus records Emit calls so a test can assert the (namespace, eventType,
// payload) a producer publishes. Safe for concurrent use.
type captureBus struct {
	mu    sync.Mutex
	emits []capturedEmit
}

type capturedEmit struct {
	namespace string
	eventType string
	payload   any
}

func (c *captureBus) Emit(namespace, eventType string, payload any) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.emits = append(c.emits, capturedEmit{namespace: namespace, eventType: eventType, payload: payload})
	return 0, nil
}

func (c *captureBus) Subscribe(_, _ string, _ func(any)) func() { return func() {} }

func (c *captureBus) snapshot() []capturedEmit {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.emits)
}

func (c *captureBus) lastEntry(t *testing.T) mplsfibevents.Entry {
	t.Helper()
	emits := c.snapshot()
	require.NotEmpty(t, emits, "an event was emitted")
	last := emits[len(emits)-1]
	assert.Equal(t, mplsfibevents.Namespace, last.namespace)
	assert.Equal(t, mplsfibevents.EventEntry, last.eventType)
	batch, ok := last.payload.(*mplsfibevents.EntryBatch)
	require.True(t, ok, "payload is *EntryBatch")
	require.Len(t, batch.Entries, 1)
	return batch.Entries[0]
}

func (c *captureBus) lastBindingBatch(t *testing.T) *mplsfibevents.LabelBindingBatch {
	t.Helper()
	emits := c.snapshot()
	require.NotEmpty(t, emits, "a label-binding event was emitted")
	last := emits[len(emits)-1]
	assert.Equal(t, mplsfibevents.Namespace, last.namespace)
	assert.Equal(t, mplsfibevents.EventLabelBinding, last.eventType)
	batch, ok := last.payload.(*mplsfibevents.LabelBindingBatch)
	require.True(t, ok, "payload is *LabelBindingBatch")
	return batch
}

func (c *captureBus) assertNoPushEntries(t *testing.T) {
	t.Helper()
	for _, em := range c.snapshot() {
		batch, ok := em.payload.(*mplsfibevents.EntryBatch)
		if !ok {
			continue
		}
		for _, entry := range batch.Entries {
			assert.NotEqual(t, mplsfibevents.OpPush, entry.Op, "LDP must never emit table-0 OpPush on mpls-fib")
		}
	}
}

// TestLDPBindingsEmitLabelBindingAndKeepEgressPop validates the full LDP
// remote-binding and egress-pop split.
//
// VALIDATES: AC-2, AC-9, AC-11 -- remote non-Implicit-NULL bindings emit
// (mpls-fib, label-binding) LabelBindingAdd with masked FEC and deduplicated
// NextHops (covering targeted/loopback sessions), Implicit NULL and Label
// Withdraw emit LabelBindingWithdraw, peer-down and shutdown emit
// LabelBindingWithdrawPeer, (mpls-fib, binding-replay-request) replays all
// active remote non-Implicit-NULL bindings over the SDK envelope path, and
// local egress OpPop stays on synchronous mplsfib.Apply with ldp-label-entries
// reporting refused pops.
func TestLDPBindingsEmitLabelBindingAndKeepEgressPop(t *testing.T) {
	t.Run("remote add, implicit-null withdraw, label withdraw, and peer-down", func(t *testing.T) {
		bus := &captureBus{}
		fib := newLDPFIB(bus, slogutil.DiscardLogger())
		lib := newLIB()

		// Unmasked FEC input must be emitted masked so sysrib validates it cleanly.
		unmaskedFEC := netip.MustParsePrefix("10.9.0.5/24")
		maskedFEC := netip.MustParsePrefix("10.9.0.0/24")
		fec2 := netip.MustParsePrefix("10.10.0.0/24")

		// Targeted/loopback session: PeerAddr (loopback 192.0.2.2) differs from the
		// directly connected interface address (10.0.0.2) and another advertised address.
		linkNH := netip.MustParseAddr("10.0.0.2")
		altNH := netip.MustParseAddr("10.0.1.2")
		loopbackPeer := netip.MustParseAddr("192.0.2.2")
		peerAddrs := []netip.Addr{linkNH, altNH, linkNH}
		localPrefixes := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/24")}

		picked := pickNextHop(loopbackPeer, peerAddrs, localPrefixes)
		nextHops := bindingNextHops(picked, peerAddrs, loopbackPeer)
		require.Equal(t, []netip.Addr{linkNH, altNH, loopbackPeer}, nextHops)

		fib.withReconcileLock(func() {
			lib.AddRemoteWithNextHops(unmaskedFEC, 17000, testPeerAKey, loopbackPeer, nextHops)
			applyRemoteBinding(fib, unmaskedFEC, 17000, testPeerAKey, nextHops, slogutil.DiscardLogger())
		})
		addBatch := bus.lastBindingBatch(t)
		require.Len(t, addBatch.Bindings, 1)
		assert.Equal(t, mplsfibevents.LabelBinding{
			Action:   mplsfibevents.LabelBindingAdd,
			FEC:      maskedFEC,
			PeerID:   testPeerAKey,
			NextHops: []netip.Addr{linkNH, altNH, loopbackPeer},
			Label:    17000,
		}, addBatch.Bindings[0])

		// Relabeling to Implicit NULL withdraws the prior label binding and never
		// publishes label 3.
		fib.withReconcileLock(func() {
			lib.AddRemoteWithNextHops(unmaskedFEC, ImplicitNull, testPeerAKey, loopbackPeer, nil)
			applyRemoteBinding(fib, unmaskedFEC, ImplicitNull, testPeerAKey, nil, slogutil.DiscardLogger())
		})
		impBatch := bus.lastBindingBatch(t)
		require.Len(t, impBatch.Bindings, 1)
		assert.Equal(t, mplsfibevents.LabelBinding{
			Action: mplsfibevents.LabelBindingWithdraw,
			FEC:    maskedFEC,
			PeerID: testPeerAKey,
		}, impBatch.Bindings[0])

		// Add another FEC then withdraw it explicitly.
		fib.withReconcileLock(func() {
			lib.AddRemoteWithNextHops(fec2, 17001, testPeerAKey, loopbackPeer, nextHops)
			applyRemoteBinding(fib, fec2, 17001, testPeerAKey, nextHops, slogutil.DiscardLogger())
			removed := withdrawRemoteBinding(fib, lib, fec2, testPeerAKey, slogutil.DiscardLogger())
			require.NotNil(t, removed)
		})
		wdBatch := bus.lastBindingBatch(t)
		require.Len(t, wdBatch.Bindings, 1)
		assert.Equal(t, mplsfibevents.LabelBinding{
			Action: mplsfibevents.LabelBindingWithdraw,
			FEC:    fec2,
			PeerID: testPeerAKey,
		}, wdBatch.Bindings[0])

		// Peer down drops all bindings for that peer and emits one withdraw-peer.
		fib.withReconcileLock(func() {
			lib.AddRemoteWithNextHops(fec2, 17002, testPeerAKey, loopbackPeer, nextHops)
		})
		removed := reconcilePeerDown(fib, lib, testPeerAKey, slogutil.DiscardLogger())
		require.Len(t, removed, 2)
		peerDownBatch := bus.lastBindingBatch(t)
		require.Len(t, peerDownBatch.Bindings, 1)
		assert.Equal(t, mplsfibevents.LabelBinding{
			Action: mplsfibevents.LabelBindingWithdrawPeer,
			PeerID: testPeerAKey,
		}, peerDownBatch.Bindings[0])

		bus.assertNoPushEntries(t)
	})

	t.Run("binding-replay-request and shutdown withdraw-peer over SDK emitter", func(t *testing.T) {
		var emitted []*mplsfibevents.LabelBindingBatch
		fib := newLDPFIBWithBindingEmitter(nil, slogutil.DiscardLogger(), func(batch *mplsfibevents.LabelBindingBatch) error {
			emitted = append(emitted, batch)
			return nil
		})
		lib := newLIB()

		fecA := netip.MustParsePrefix("10.1.0.0/24")
		fecB := netip.MustParsePrefix("10.2.0.0/24")
		fecImplicit := netip.MustParsePrefix("10.3.0.0/24")
		nhA := []netip.Addr{netip.MustParseAddr("10.0.0.1"), netip.MustParseAddr("192.0.2.1")}
		nhB := []netip.Addr{netip.MustParseAddr("10.0.0.2")}

		lib.AddRemoteWithNextHops(fecA, 16001, testPeerAKey, nhA[1], nhA)
		lib.AddRemoteWithNextHops(fecImplicit, ImplicitNull, testPeerAKey, nhA[1], nil)
		lib.AddRemoteWithNextHops(fecB, 16002, testPeerBKey, nhB[0], nhB)

		// Replay request with zero token is ignored.
		zeroEnv, err := json.Marshal(rpc.EventEnvelope{
			Namespace: mplsfibevents.Namespace,
			Event:     mplsfibevents.EventBindingReplayRequest,
			Payload:   json.RawMessage(`{"replay-id":0}`),
		})
		require.NoError(t, err)
		require.NoError(t, handleBindingReplayEvent(fib, lib, string(zeroEnv)))
		assert.Empty(t, emitted)

		// Broadcast replay request re-emits all active non-Implicit-NULL bindings
		// in deterministic order, omitting Implicit NULL.
		reqPayload, err := json.Marshal(mplsfibevents.BindingReplayRequest{ReplayID: replay.Broadcast})
		require.NoError(t, err)
		envJSON, err := json.Marshal(rpc.EventEnvelope{
			Namespace: mplsfibevents.Namespace,
			Event:     mplsfibevents.EventBindingReplayRequest,
			Payload:   reqPayload,
		})
		require.NoError(t, err)
		require.NoError(t, handleBindingReplayEvent(fib, lib, string(envJSON)))
		require.Len(t, emitted, 1)
		assert.Equal(t, []mplsfibevents.LabelBinding{
			{
				Action:   mplsfibevents.LabelBindingAdd,
				FEC:      fecA,
				PeerID:   testPeerAKey,
				NextHops: nhA,
				Label:    16001,
			},
			{
				Action:   mplsfibevents.LabelBindingAdd,
				FEC:      fecB,
				PeerID:   testPeerBKey,
				NextHops: nhB,
				Label:    16002,
			},
		}, emitted[0].Bindings)

		// Shutdown withdraws all active peers once and is idempotent on repeat.
		withdrawAllPeerBindings(fib, lib)
		require.Len(t, emitted, 2)
		assert.Equal(t, []mplsfibevents.LabelBinding{
			{Action: mplsfibevents.LabelBindingWithdrawPeer, PeerID: testPeerAKey},
			{Action: mplsfibevents.LabelBindingWithdrawPeer, PeerID: testPeerBKey},
		}, emitted[1].Bindings)
		assert.Zero(t, lib.Len())

		withdrawAllPeerBindings(fib, lib)
		assert.Len(t, emitted, 2, "second shutdown withdrawal is a no-op")
	})

	t.Run("local egress OpPop stays on mplsfib.Apply and reports refusals", func(t *testing.T) {
		refusal := errors.New("fib-dummy: refusing MPLS entry")
		writer := &labelWriter{refusal: refusal}
		bus := newLabelBus(t, writer)
		fib := newLDPFIB(bus, slogutil.DiscardLogger())
		localFEC := netip.MustParsePrefix("10.255.0.1/32")

		fib.programPop(localFEC, 18000)

		require.Len(t, writer.batches, 1)
		require.Len(t, writer.batches[0].Entries, 1)
		assert.Equal(t, mplsfibevents.OpPop, writer.batches[0].Entries[0].Op)
		assert.Equal(t, uint32(18000), writer.batches[0].Entries[0].InLabel)

		findings := fib.labelDoctorFindings()
		require.Len(t, findings, 1)
		assert.Equal(t, mplsfibevents.CodeDoctorNoWriter, findings[0].Code)
		assert.Contains(t, findings[0].Message, "in-label 18000")
		assert.Contains(t, findings[0].Message, refusal.Error())
	})
}

// VALIDATES: LDP source tag differs from RSVP-TE so fib-kernel can attribute
// ownership of each MPLS entry.
func TestLDPFIBSourceTag(t *testing.T) {
	assert.Equal(t, uint16(2), mplsSourceLDP)
}

// VALIDATES: AC-3 -- a local FEC binding becomes an egress pop entry keyed by the
// advertised in-label, with no out-labels (disposition) and the FEC for diagnostics.
func TestLDPFIBProgramPop(t *testing.T) {
	bus := &captureBus{}
	fib := newLDPFIB(bus, slogutil.DiscardLogger())
	fec := netip.MustParsePrefix("10.1.0.0/24")

	fib.programPop(fec, 18000)

	e := bus.lastEntry(t)
	assert.Equal(t, mplsfibevents.ActionAdd, e.Action)
	assert.Equal(t, mplsfibevents.OpPop, e.Op)
	assert.Equal(t, uint32(18000), e.InLabel)
	assert.Equal(t, fec, e.FEC)
	assert.Empty(t, e.OutLabels)
	assert.Equal(t, mplsSourceLDP, e.Source)
}

// VALIDATES: AC-3 -- engine shutdown removes the egress pop entry keyed by in-label.
func TestLDPFIBRemovePop(t *testing.T) {
	bus := &captureBus{}
	fib := newLDPFIB(bus, slogutil.DiscardLogger())
	fec := netip.MustParsePrefix("10.1.0.0/24")

	fib.removePop(fec, 18000)

	e := bus.lastEntry(t)
	assert.Equal(t, mplsfibevents.ActionRemove, e.Action)
	assert.Equal(t, mplsfibevents.OpPop, e.Op)
	assert.Equal(t, uint32(18000), e.InLabel)
	assert.Equal(t, mplsSourceLDP, e.Source)
}

// TestApplyRemoteBindingRealLabel and TestApplyRemoteBindingImplicitNull live
// in rfc3031_label_test.go, which carries their RFC 3031 Section 3.16 tags.

// VALIDATES: explicit-null (0) is a real on-wire label and is published via
// (mpls-fib, label-binding) like any other label.
func TestApplyRemoteBindingExplicitNull(t *testing.T) {
	bus := &captureBus{}
	fib := newLDPFIB(bus, slogutil.DiscardLogger())
	fec := netip.MustParsePrefix("10.9.0.0/24")
	peer := netip.MustParseAddr("10.0.0.1")

	applyRemoteBinding(fib, fec, ExplicitNull, testPeerAKey, []netip.Addr{peer}, slogutil.DiscardLogger())

	batch := bus.lastBindingBatch(t)
	require.Len(t, batch.Bindings, 1)
	assert.Equal(t, mplsfibevents.LabelBindingAdd, batch.Bindings[0].Action)
	assert.Equal(t, fec, batch.Bindings[0].FEC)
	assert.Equal(t, testPeerAKey, batch.Bindings[0].PeerID)
	assert.Equal(t, ExplicitNull, batch.Bindings[0].Label)
	assert.Equal(t, []netip.Addr{peer}, batch.Bindings[0].NextHops)
	bus.assertNoPushEntries(t)
}

// VALIDATES: AC-2 -- a real -> implicit-null relabel emits LabelBindingWithdraw
// so sysrib clears the prior label and forwards the FEC as plain IP.
func TestApplyRemoteBindingRelabelToImplicitNull(t *testing.T) {
	bus := &captureBus{}
	fib := newLDPFIB(bus, slogutil.DiscardLogger())
	fec := netip.MustParsePrefix("10.9.0.0/24")
	peer := netip.MustParseAddr("10.0.0.1")

	applyRemoteBinding(fib, fec, 17000, testPeerAKey, []netip.Addr{peer}, slogutil.DiscardLogger())
	applyRemoteBinding(fib, fec, ImplicitNull, testPeerAKey, nil, slogutil.DiscardLogger())

	require.Len(t, bus.snapshot(), 2, "expected add then withdraw binding")
	last := bus.lastBindingBatch(t)
	require.Len(t, last.Bindings, 1)
	assert.Equal(t, mplsfibevents.LabelBindingWithdraw, last.Bindings[0].Action)
	assert.Equal(t, fec, last.Bindings[0].FEC)
	assert.Equal(t, testPeerAKey, last.Bindings[0].PeerID)
	bus.assertNoPushEntries(t)
}

// VALIDATES: withdrawing a real binding removes the LIB entry and emits
// LabelBindingWithdraw for (FEC, PeerID).
func TestWithdrawRemoteBindingRealLabel(t *testing.T) {
	bus := &captureBus{}
	fib := newLDPFIB(bus, slogutil.DiscardLogger())
	lib := newLIB()
	fec := netip.MustParsePrefix("10.9.0.0/24")
	peer := netip.MustParseAddr("10.0.0.1")
	lib.AddRemote(fec, 17000, testPeerAKey, peer, peer)

	removed := withdrawRemoteBinding(fib, lib, fec, testPeerAKey, slogutil.DiscardLogger())
	require.NotNil(t, removed)
	assert.Equal(t, uint32(17000), removed.Label)
	assert.Zero(t, lib.Len(), "binding should be gone from LIB")

	batch := bus.lastBindingBatch(t)
	require.Len(t, batch.Bindings, 1)
	assert.Equal(t, mplsfibevents.LabelBindingWithdraw, batch.Bindings[0].Action)
	assert.Equal(t, fec, batch.Bindings[0].FEC)
	assert.Equal(t, testPeerAKey, batch.Bindings[0].PeerID)
	bus.assertNoPushEntries(t)
}

// VALIDATES: withdrawing an implicit-null binding removes the LIB entry and
// emits LabelBindingWithdraw (never LabelBindingAdd or OpPush).
func TestWithdrawRemoteBindingImplicitNull(t *testing.T) {
	bus := &captureBus{}
	fib := newLDPFIB(bus, slogutil.DiscardLogger())
	lib := newLIB()
	fec := netip.MustParsePrefix("10.9.0.0/24")
	lib.AddRemote(fec, ImplicitNull, testPeerAKey, netip.MustParseAddr("10.0.0.1"), netip.Addr{})

	removed := withdrawRemoteBinding(fib, lib, fec, testPeerAKey, slogutil.DiscardLogger())
	require.NotNil(t, removed)
	assert.Zero(t, lib.Len())

	batch := bus.lastBindingBatch(t)
	require.Len(t, batch.Bindings, 1)
	assert.Equal(t, mplsfibevents.LabelBindingWithdraw, batch.Bindings[0].Action)
	assert.Equal(t, fec, batch.Bindings[0].FEC)
	assert.Equal(t, testPeerAKey, batch.Bindings[0].PeerID)
	bus.assertNoPushEntries(t)
}

// VALIDATES: two peers withdrawing the same FEC concurrently (each under the
// reconcile lock) remove both bindings from the LIB and emit one withdrawal
// per peer without racing. Run under -race.
func TestReconcileConcurrentWithdraw(t *testing.T) {
	bus := &captureBus{}
	fib := newLDPFIB(bus, slogutil.DiscardLogger())
	lib := newLIB()
	fec := netip.MustParsePrefix("10.9.0.0/24")
	a := netip.MustParseAddr("10.0.0.1")
	b := netip.MustParseAddr("10.0.0.2")
	lib.AddRemote(fec, 17000, testPeerAKey, a, a)
	lib.AddRemote(fec, 18000, testPeerBKey, b, b)

	var wg sync.WaitGroup
	for _, pk := range []string{testPeerAKey, testPeerBKey} {
		wg.Go(func() {
			fib.withReconcileLock(func() {
				withdrawRemoteBinding(fib, lib, fec, pk, slogutil.DiscardLogger())
			})
		})
	}
	wg.Wait()

	assert.Zero(t, lib.Len(), "both peers withdrawn from LIB")
	emits := bus.snapshot()
	require.Len(t, emits, 2)
	bus.assertNoPushEntries(t)
}

// VALIDATES: peer teardown removes only that peer's bindings from the LIB,
// keeps other peers' bindings intact, and emits a single withdraw-peer event.
func TestReconcilePeerDown(t *testing.T) {
	bus := &captureBus{}
	fib := newLDPFIB(bus, slogutil.DiscardLogger())
	lib := newLIB()
	shared := netip.MustParsePrefix("10.1.0.0/24")
	soloP := netip.MustParsePrefix("10.2.0.0/24")
	pAddr := netip.MustParseAddr("10.0.0.1")
	qAddr := netip.MustParseAddr("10.0.0.2")
	lib.AddRemote(shared, 17000, testPeerAKey, pAddr, pAddr)
	lib.AddRemote(soloP, 17001, testPeerAKey, pAddr, pAddr)
	lib.AddRemote(shared, 18000, testPeerBKey, qAddr, qAddr)

	removed := reconcilePeerDown(fib, lib, testPeerAKey, slogutil.DiscardLogger())

	assert.Len(t, removed, 2, "both of peerA's bindings removed")
	surviving, ok := lib.LookupRemote(shared, testPeerBKey)
	require.True(t, ok, "shared FEC should still have peerB's binding")
	assert.Equal(t, uint32(18000), surviving.Label)
	_, soloStillPresent := lib.LookupRemote(soloP, testPeerAKey)
	assert.False(t, soloStillPresent)

	require.Len(t, bus.snapshot(), 1, "peer-down emits one withdraw-peer batch")
	batch := bus.lastBindingBatch(t)
	require.Len(t, batch.Bindings, 1)
	assert.Equal(t, mplsfibevents.LabelBindingWithdrawPeer, batch.Bindings[0].Action)
	assert.Equal(t, testPeerAKey, batch.Bindings[0].PeerID)
	bus.assertNoPushEntries(t)
}

// VALIDATES: a peer teardown running concurrently with another session's
// binding update does not race under -race.
func TestReconcilePeerDownConcurrent(t *testing.T) {
	bus := &captureBus{}
	fib := newLDPFIB(bus, slogutil.DiscardLogger())
	lib := newLIB()
	a := netip.MustParseAddr("10.0.0.1")
	for i := range 8 {
		fec := netip.PrefixFrom(netip.AddrFrom4([4]byte{10, 3, byte(i), 0}), 24)
		lib.AddRemote(fec, uint32(17000+i), testPeerAKey, a, a)
	}
	other := netip.MustParsePrefix("10.9.0.0/24")
	b := netip.MustParseAddr("10.0.0.2")

	var wg sync.WaitGroup
	wg.Go(func() { reconcilePeerDown(fib, lib, testPeerAKey, slogutil.DiscardLogger()) })
	wg.Go(func() {
		fib.withReconcileLock(func() {
			lib.AddRemote(other, 19000, testPeerBKey, b, b)
			applyRemoteBinding(fib, other, 19000, testPeerBKey, []netip.Addr{b}, slogutil.DiscardLogger())
		})
	})
	wg.Wait()

	got, ok := lib.LookupRemote(other, testPeerBKey)
	require.True(t, ok, "the unrelated peer's binding remains in LIB")
	assert.Equal(t, uint32(19000), got.Label)
}

// VALIDATES: ldpFIB with no bus does not panic (degraded mode, e.g. tests or
// pre-start).
func TestLDPFIBNilBus(t *testing.T) {
	fib := newLDPFIB(nil, slogutil.DiscardLogger())
	lib := newLIB()
	fec := netip.MustParsePrefix("10.9.0.0/24")
	nh := netip.MustParseAddr("10.0.0.2")
	assert.NotPanics(t, func() {
		applyRemoteBinding(fib, fec, 17000, testPeerAKey, []netip.Addr{nh}, slogutil.DiscardLogger())
		applyRemoteBinding(fib, fec, ImplicitNull, testPeerAKey, nil, slogutil.DiscardLogger())
		withdrawRemoteBinding(fib, lib, fec, testPeerAKey, slogutil.DiscardLogger())
		reconcilePeerDown(fib, lib, testPeerAKey, slogutil.DiscardLogger())
		fib.programPop(netip.MustParsePrefix("10.1.0.0/24"), 18000)
		fib.removePop(netip.MustParsePrefix("10.1.0.0/24"), 18000)
	})
}

// labelWriter stands in for a data plane's label writer (fib-kernel,
// fib-vpp) on the production bus: it consumes the batches that address the
// replay token it holds, records them and acknowledges with refusal.
type labelWriter struct {
	mu      sync.Mutex
	held    uint64
	refusal error
	batches []mplsfibevents.EntryBatch
}

func (w *labelWriter) handle(batch *mplsfibevents.EntryBatch) {
	if !batch.Addresses(w.held) {
		return
	}
	w.mu.Lock()
	w.batches = append(w.batches, mplsfibevents.EntryBatch{Entries: slices.Clone(batch.Entries), ReplayID: batch.ReplayID})
	w.mu.Unlock()
	batch.Acknowledge(w.refusal)
}

func newLabelBus(t *testing.T, writers ...*labelWriter) ze.EventBus {
	t.Helper()
	bus, err := server.NewServer(&server.ServerConfig{}, nil)
	require.NoError(t, err)
	for _, w := range writers {
		t.Cleanup(mplsfibevents.EntryChange.Subscribe(bus, w.handle))
	}
	return bus
}

// TestLDPEmitLogsRefusal proves a label entry the writer refuses is logged
// with the entry and the cause, where the old bare Emit dropped it silently.
//
// VALIDATES: AC-11 -- LDP uses mplsfib.Apply for egress pops and logs the
// refused entry and its cause instead of dropping it.
// METHOD: a refusing writer on the production bus; the log record must carry
// the refusal text and the in-label of the refused pop.
func TestLDPEmitLogsRefusal(t *testing.T) {
	refusal := errors.New("vpp: mpls_route_add_del retval -6")
	bus := newLabelBus(t, &labelWriter{refusal: refusal})
	var logged bytes.Buffer
	fib := newLDPFIB(bus, slog.New(slog.NewTextHandler(&logged, nil)))

	fib.programPop(netip.MustParsePrefix("10.1.0.1/32"), 18000)

	out := logged.String()
	assert.Contains(t, out, "level=WARN")
	assert.Contains(t, out, refusal.Error(), "the cause is logged")
	assert.Contains(t, out, "in-label=18000", "the refused entry is logged")
	assert.True(t, fib.hasPop(18000), "a refused add stays wanted for the next replay")
}

// TestLDPReplayReappliesWantedEntries proves LDP answers a writer's replay
// request with every egress pop it wants installed, tagged with the request's
// token, so only the asking writer consumes it.
//
// VALIDATES: LDP re-applies every wanted egress pop tagged with the token;
// a withdrawn pop is not re-applied; a writer holding no token (fib-kernel)
// does not receive the replay batch.
// METHOD: two writers on the production bus, one holding a fresh token; LDP
// programs two pops, withdraws one, then answers a replay request emitted on
// the bus.
func TestLDPReplayReappliesWantedEntries(t *testing.T) {
	kernel := &labelWriter{}
	vpp := &labelWriter{held: mplsfibevents.NewReplayToken()}
	bus := newLabelBus(t, kernel, vpp)
	fib := newLDPFIB(bus, slogutil.DiscardLogger())
	t.Cleanup(mplsfibevents.ReplayRequest.Subscribe(bus, fib.replay))

	keptPop, gonePop := netip.MustParsePrefix("10.1.0.1/32"), netip.MustParsePrefix("10.1.0.0/24")
	fib.programPop(keptPop, 18000)
	fib.programPop(gonePop, 18001)
	fib.removePop(gonePop, 18001)
	kernelBefore, vppBefore := len(kernel.batches), len(vpp.batches)

	_, err := mplsfibevents.ReplayRequest.Emit(bus, &replay.Request{ReplayID: vpp.held})
	require.NoError(t, err)

	require.Len(t, vpp.batches, vppBefore+1, "the asking writer receives one replay batch")
	assert.Len(t, kernel.batches, kernelBefore, "a writer that did not ask receives nothing")
	answer := vpp.batches[len(vpp.batches)-1]
	assert.Equal(t, vpp.held, answer.ReplayID, "the batch carries the request's token")
	require.Len(t, answer.Entries, 1, "only the wanted egress pop is re-applied")
	got := answer.Entries[0]
	assert.Equal(t, mplsfibevents.ActionAdd, got.Action)
	assert.Equal(t, mplsfibevents.OpPop, got.Op)
	assert.Equal(t, mplsSourceLDP, got.Source)
	assert.Equal(t, uint32(18000), got.InLabel)
	assert.Equal(t, keptPop, got.FEC, "the egress pop names its FEC")

	// A request with the incremental token asks for nothing.
	_, err = mplsfibevents.ReplayRequest.Emit(bus, &replay.Request{})
	require.NoError(t, err)
	assert.Len(t, vpp.batches, vppBefore+1)
}
