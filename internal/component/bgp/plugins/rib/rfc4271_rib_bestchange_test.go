package rib

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/memguard"
	"github.com/ze-software/ze/internal/core/replay"
	ribdistance "github.com/ze-software/ze/internal/core/rib/distance"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// testEvent records one event emitted on the in-memory test EventBus.
type testEvent struct {
	Namespace string
	EventType string
	Payload   any
}

// testEventBus is a minimal ze.EventBus implementation for unit tests.
// It records every Emit so test assertions can inspect the namespace,
// event-type, and payload. Subscribe stores handlers per-key and
// dispatches them synchronously on Emit.
type testEventBus struct {
	mu       sync.Mutex
	events   []testEvent
	handlers map[string][]func(any)
}

func newTestEventBus() *testEventBus {
	return &testEventBus{
		handlers: make(map[string][]func(any)),
	}
}

func (b *testEventBus) Emit(namespace, eventType string, payload any) (int, error) {
	b.mu.Lock()
	b.events = append(b.events, testEvent{Namespace: namespace, EventType: eventType, Payload: payload})
	hs := append([]func(any){}, b.handlers[namespace+"/"+eventType]...)
	b.mu.Unlock()
	for _, h := range hs {
		h(payload)
	}
	return 0, nil
}

func (b *testEventBus) Subscribe(namespace, eventType string, handler func(any)) func() {
	if handler == nil {
		return func() {}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	key := namespace + "/" + eventType
	b.handlers[key] = append(b.handlers[key], handler)
	return func() {}
}

func (b *testEventBus) firstEvent() *testEvent {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.events) == 0 {
		return nil
	}
	return &b.events[0]
}

func (b *testEventBus) lastBestChangeEvent() *testEvent {
	b.mu.Lock()
	defer b.mu.Unlock()
	for i := len(b.events) - 1; i >= 0; i-- {
		if b.events[i].EventType == ribevents.EventBestChange {
			return &b.events[i]
		}
	}
	return nil
}

func (b *testEventBus) eventCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.events)
}

// newTestRIBManagerWithBus creates a RIBManager with the test EventBus wired in.
// Name is preserved from the original test for traceability.
func newTestRIBManagerWithBus(eb *testEventBus) *RIBManager {
	SetEventBus(eb)
	return newRIBManager(nil)
}

// makeAttrBytes builds minimal attribute wire bytes for testing.
// ORIGIN(IGP) + NEXT_HOP(nhIP).
func makeAttrBytes(nhIP [4]byte) []byte {
	// ORIGIN: flags=0x40, type=1, len=1, value=0 (IGP)
	origin := []byte{0x40, 0x01, 0x01, 0x00}
	// NEXT_HOP: flags=0x40, type=3, len=4, value=nhIP
	nextHop := []byte{0x40, 0x03, 0x04, nhIP[0], nhIP[1], nhIP[2], nhIP[3]}
	return append(origin, nextHop...)
}

// ipv4Prefix builds wire-format NLRI bytes for an IPv4 prefix.
// Example: ipv4Prefix(24, 10, 0, 0) produces 10.0.0.0/24.
func ipv4Prefix(prefLen byte, octets ...byte) []byte {
	result := []byte{prefLen}
	return append(result, octets...)
}

// VALIDATES: AC-1 -- BGP UPDATE makes prefix best path change, RIB emits
// (rib, best-change) with action "add" and correct next-hop.
// PREVENTS: Best-path changes going undetected.
func TestRIBBestChangePublish(t *testing.T) {
	bus := newTestEventBus()
	r := newTestRIBManagerWithBus(bus)
	electionFixtureLocRIB(t, r, netip.MustParseAddr("192.168.1.1"))

	// Set up peer metadata for eBGP.
	peerAddr := netip.MustParseAddr("192.0.2.1")
	r.peerMeta[1] = &peerMetadata{Address: peerAddr, PeerASN: 65001, LocalASN: 65000}

	// Insert a route from peer.
	fam := family.Family{AFI: 1, SAFI: 1}
	prefix := ipv4Prefix(24, 10, 0, 0)
	attrs := makeAttrBytes([4]byte{192, 168, 1, 1})

	r.bgpPeers[1] = storage.NewPeerRIB(peerAddr.String())
	r.bgpPeers[1].Insert(fam, attrs, prefix)

	// Check best-path change under lock.
	change, ok := r.checkBestPathChange(fam, prefix, false, nil)

	require.True(t, ok, "should detect new best path")
	assert.Equal(t, ribevents.BestChangeAdd, change.Action)
	assert.Equal(t, netip.MustParsePrefix("10.0.0.0/24"), change.Prefix)
	assert.Equal(t, netip.MustParseAddr("192.168.1.1"), change.NextHop)
	assert.Equal(t, 20, change.Priority, "eBGP should have priority 20")

	// Publish and verify the EventBus event.
	r.publishBestChanges([]bestChangeEntry{change}, fam)

	evt := bus.firstEvent()
	require.NotNil(t, evt)
	assert.Equal(t, "bgp-rib", evt.Namespace)
	assert.Equal(t, ribevents.EventBestChange, evt.EventType)

	batchPtr, ok := evt.Payload.(*bestChangeBatch)
	require.True(t, ok, "expected *bestChangeBatch payload, got %T", evt.Payload)
	batch := *batchPtr
	assert.Equal(t, "bgp", batch.Protocol)
	assert.Equal(t, family.IPv4Unicast, batch.Family)
	require.Len(t, batch.Changes, 1)
	assert.Equal(t, ribevents.BestChangeAdd, batch.Changes[0].Action)
	assert.Equal(t, netip.MustParsePrefix("10.0.0.0/24"), batch.Changes[0].Prefix)
	assert.Equal(t, netip.MustParseAddr("192.168.1.1"), batch.Changes[0].NextHop)
}

// TestPurgeBestPrevForPeer validates that a peer-down purge drops every
// bestPrev record belonging to the departing peer, mirrors the
// withdrawals into locrib, and emits a best-change Withdraw event per
// purged prefix. Records belonging to a different peer must survive.
//
// VALIDATES: bestprev-purge on peer-DOWN; cross-protocol consumers see
// the withdrawal immediately instead of waiting for a later UPDATE per
// prefix.
// PREVENTS: a peer-DOWN handler regression that leaves stale best-path
// records referencing a departed peer -- the "show rib bgp | best"
// staleness reported at the TODO(bestprev-purge) removal.
func TestPurgeBestPrevForPeer(t *testing.T) {
	bus := newTestEventBus()
	r := newTestRIBManagerWithBus(bus)
	electionFixtureLocRIB(t, r, netip.MustParseAddr("192.168.1.1"), netip.MustParseAddr("192.168.2.2"))

	fam := family.Family{AFI: 1, SAFI: 1}
	leavingPeer := netip.MustParseAddr("192.0.2.1")
	survivingPeer := netip.MustParseAddr("192.0.2.2")

	// Seed two bestPrev records for the leaving peer, plus one for the
	// surviving peer. Go through checkBestPathChange so the interner
	// learns both peers naturally.
	r.peerUp[1] = true
	r.peerUp[2] = true
	r.peerMeta[1] = &peerMetadata{Address: leavingPeer, Session: 11, PeerASN: 65001, LocalASN: 65000}
	r.peerMeta[2] = &peerMetadata{Address: survivingPeer, Session: 11, PeerASN: 65002, LocalASN: 65000}
	r.bgpPeers[1] = storage.NewPeerRIB(leavingPeer.String())
	r.bgpPeers[2] = storage.NewPeerRIB(survivingPeer.String())

	leavingPrefixes := [][]byte{
		ipv4Prefix(24, 10, 0, 0), // 10.0.0.0/24
		ipv4Prefix(24, 10, 1, 0), // 10.1.0.0/24
		ipv4Prefix(24, 10, 2, 0), // 10.2.0.0/24
	}
	survivingPrefix := ipv4Prefix(24, 10, 3, 0) // 10.3.0.0/24

	attrsLeaving := makeAttrBytes([4]byte{192, 168, 1, 1})
	attrsSurviving := makeAttrBytes([4]byte{192, 168, 2, 2})

	for _, p := range leavingPrefixes {
		r.bgpPeers[1].Insert(fam, attrsLeaving, p)
		_, ok := r.checkBestPathChange(fam, p, false, nil)
		require.True(t, ok, "seed checkBestPathChange must record the prefix")
	}
	r.bgpPeers[2].Insert(fam, attrsSurviving, survivingPrefix)
	_, ok := r.checkBestPathChange(fam, survivingPrefix, false, nil)
	require.True(t, ok, "seed surviving prefix must record")

	// Sanity: four bestPrev records total across all shards for fam.
	depthsBefore := r.bestPrev.shardDepth(fam)
	totalBefore := 0
	for _, d := range depthsBefore {
		totalBefore += d
	}
	require.Equal(t, 4, totalBefore, "expected four bestPrev records before purge")

	// Trigger DOWN for the leaving peer. Use handleStructuredState so
	// the whole DOWN flow runs (ribInPool delete + peerMeta delete +
	// off-peer-lock purge).
	r.handleStructuredState(&rpc.StructuredEvent{
		PeerAddress: leavingPeer.String(), PeerOwner: 1, DestinationSession: 11,
		State: rpc.SessionStateDown,
	})

	// The surviving peer's one record must remain; the leaving peer's
	// three records must be gone. Total: one.
	depthsAfter := r.bestPrev.shardDepth(fam)
	totalAfter := 0
	for _, d := range depthsAfter {
		totalAfter += d
	}
	assert.Equal(t, 1, totalAfter, "only the surviving peer's record should remain")

	// Every purged prefix must have surfaced on the EventBus as a
	// Withdraw. The surviving prefix must NOT appear.
	require.GreaterOrEqual(t, bus.eventCount(), 1, "expected at least one best-change event")
	var withdrawnPrefixes []netip.Prefix
	bus.mu.Lock()
	for i := range bus.events {
		batch, ok := bus.events[i].Payload.(*bestChangeBatch)
		if !ok {
			continue
		}
		for _, c := range batch.Changes {
			if c.Action == ribevents.BestChangeWithdraw {
				withdrawnPrefixes = append(withdrawnPrefixes, c.Prefix)
			}
		}
	}
	bus.mu.Unlock()
	assert.ElementsMatch(t,
		[]netip.Prefix{netip.MustParsePrefix("10.0.0.0/24"), netip.MustParsePrefix("10.1.0.0/24"), netip.MustParsePrefix("10.2.0.0/24")},
		withdrawnPrefixes,
		"purge must emit a Withdraw for every leaving-peer prefix",
	)
	assert.NotContains(t, withdrawnPrefixes, netip.MustParsePrefix("10.3.0.0/24"), "surviving prefix must not be withdrawn")
}

// TestPurgeBestPrevForPeerUnknown validates the no-op path when the peer
// was never interned (no records could reference it).
func TestPurgeBestPrevForPeerUnknown(t *testing.T) {
	bus := newTestEventBus()
	r := newTestRIBManagerWithBus(bus)

	// No seed -- interner is empty.
	pending := r.purgeBestPrevForPeer("203.0.113.99")
	r.emitPurgedWithdraws(pending)

	assert.Zero(t, bus.eventCount(), "no events for a peer never interned")
}

// TestPurgeBestPrevForPeerLocRIB wires a real locrib.RIB and asserts the
// cross-protocol Loc-RIB is cleaned up alongside the bgp-rib bestPrev.
//
// VALIDATES: purgeBestPrevForPeer calls r.locRIB.Remove for every victim
// so cross-protocol consumers see the withdrawal at DOWN time rather than
// when a later UPDATE fires.
// PREVENTS: a regression that skips the locrib mirror.
func TestPurgeBestPrevForPeerLocRIB(t *testing.T) {
	bus := newTestEventBus()
	r := newTestRIBManagerWithBus(bus)
	loc := electionFixtureLocRIB(t, r, netip.MustParseAddr("192.168.7.7"))

	fam := family.Family{AFI: 1, SAFI: 1}
	peerAddr := netip.MustParseAddr("192.0.2.10")
	r.peerUp[1] = true
	r.peerMeta[1] = &peerMetadata{Address: peerAddr, Session: 11, PeerASN: 65001, LocalASN: 65000}
	r.bgpPeers[1] = storage.NewPeerRIB(peerAddr.String())

	prefix := ipv4Prefix(24, 10, 7, 0) // 10.7.0.0/24
	attrs := makeAttrBytes([4]byte{192, 168, 7, 7})
	r.bgpPeers[1].Insert(fam, attrs, prefix)
	_, ok := r.checkBestPathChange(fam, prefix, false, nil)
	require.True(t, ok, "seed must record prefix in bestPrev and locrib")

	// Confirm the prefix landed in locrib.
	parsedPfx := netip.MustParsePrefix("10.7.0.0/24")
	if _, ok := loc.Lookup(fam, parsedPfx); !ok {
		t.Fatal("locrib did not receive the BGP best path via the mirror")
	}

	// Trigger DOWN. Purge must walk + delete from locrib too.
	r.handleStructuredState(&rpc.StructuredEvent{PeerAddress: peerAddr.String(), PeerOwner: 1, DestinationSession: 11, State: rpc.SessionStateDown})

	if _, ok := loc.Lookup(fam, parsedPfx); ok {
		t.Fatal("locrib still holds the BGP best path after peer-down purge")
	}
}

// TestPurgeBestPrevForPeerAddPath exercises the purge walker under ADD-PATH.
// The leaving peer sends one prefix as paths 1 and 2, a surviving peer sends
// it as path 3. One best is recorded for the prefix (RFC 8277 Section 3.1),
// and when the leaving peer goes down the surviving path is elected.
//
// VALIDATES: purgeBestPrevForPeer drops the one per-prefix record, and
// emitPurgedWithdraws re-elects the prefix from the paths that remain before
// it publishes, so the survivor arrives as one Update.
// PREVENTS: a prefix left withdrawn after its winner leaves while another
// peer still holds a path to it, and a Withdraw published ahead of the
// survivor, which removes the route from the Loc-RIB and every consumer for
// the instant before the survivor's Add.
func TestPurgeBestPrevForPeerAddPath(t *testing.T) {
	bus := newTestEventBus()
	r := newTestRIBManagerWithBus(bus)
	electionFixtureLocRIB(t, r, netip.MustParseAddr("192.168.20.20"), netip.MustParseAddr("192.168.21.21"))

	fam := family.Family{AFI: 1, SAFI: 1}
	leavingPeer := netip.MustParseAddr("192.0.2.20")
	survivingPeer := netip.MustParseAddr("192.0.2.21")
	r.peerUp[1] = true
	r.peerUp[2] = true
	r.peerMeta[1] = &peerMetadata{Address: leavingPeer, Session: 11, PeerASN: 65001, LocalASN: 65000}
	r.peerMeta[2] = &peerMetadata{Address: survivingPeer, Session: 11, PeerASN: 65002, LocalASN: 65000}
	r.bgpPeers[1] = storage.NewPeerRIB(leavingPeer.String())
	r.bgpPeers[2] = storage.NewPeerRIB(survivingPeer.String())
	// Enable ADD-PATH on the per-peer FamilyRIB so the storage layer
	// keys inserts by (prefix, pathID) rather than collapsing all
	// pathIDs onto the same prefix key.
	r.bgpPeers[1].SetAddPath(fam, true)
	r.bgpPeers[2].SetAddPath(fam, true)

	// ADD-PATH wire NLRI = [pathID(4)][prefLen][octets...].
	apPrefix := func(pathID uint32, prefLen byte, a, b, c byte) []byte {
		return []byte{
			byte(pathID >> 24), byte(pathID >> 16), byte(pathID >> 8), byte(pathID),
			prefLen, a, b, c,
		}
	}

	// Two path-ids from the leaving peer on the same prefix.
	attrsLeaving := makeAttrBytes([4]byte{192, 168, 20, 20})
	attrsSurviving := makeAttrBytes([4]byte{192, 168, 21, 21})

	for _, pid := range []uint32{1, 2} {
		nlri := apPrefix(pid, 24, 10, 20, 0)
		r.bgpPeers[1].Insert(fam, attrsLeaving, nlri)
		_, ok := r.checkBestPathChange(fam, nlri, true, nil)
		require.Equal(t, pid == 1, ok, "path 1 is elected; path 2 ties and loses on the lowest path id")
	}
	// Third path-id from the surviving peer on the same prefix: it ties on
	// every attribute step and loses on the lower peer address.
	nlriSurviving := apPrefix(3, 24, 10, 20, 0)
	r.bgpPeers[2].Insert(fam, attrsSurviving, nlriSurviving)
	_, ok := r.checkBestPathChange(fam, nlriSurviving, true, nil)
	require.False(t, ok, "the surviving peer's path does not displace the best")

	totalRecords := func() int {
		total := 0
		for _, d := range r.bestPrev.shardDepth(fam) {
			total += d
		}
		return total
	}
	require.Equal(t, 1, totalRecords(), "one best record for the one prefix")

	bus.events = nil
	r.handleStructuredState(&rpc.StructuredEvent{PeerAddress: leavingPeer.String(), PeerOwner: 1, DestinationSession: 11, State: rpc.SessionStateDown})

	assert.Equal(t, 1, totalRecords(), "the prefix is re-elected from the surviving path")
	var got []bestChangeEntry
	for _, evt := range bus.events {
		if batch, isBatch := evt.Payload.(*bestChangeBatch); isBatch {
			got = append(got, batch.Changes...)
		}
	}
	require.Len(t, got, 1, "one change: the survivor replaces the departed best, with no withdrawal between them")
	assert.Equal(t, ribevents.BestChangeUpdate, got[0].Action, "the prefix never stops having a best")
	assert.Equal(t, uint32(3), got[0].PathID, "the survivor's path id is the new best")
	assert.Equal(t, netip.MustParseAddr("192.168.21.21"), got[0].NextHop, "the survivor's next hop is installed")
}

// TestBestChangeEntryPathIDPropagation validates that PathID flows from
// the ADD-PATH NLRI into the emitted BestChangeEntry on every code path
// that produces one: Add/Update (checkBestPathChange insert branch),
// Withdraw via checkBestPathChange (single peer, natural withdraw), and
// Withdraw via purgeBestPrevForPeer (peer-down purge).
//
// VALIDATES: each emitted BestChangeEntry carries the path id of the path
// that is best for the prefix, and the prefix has one best whatever the
// number of paths it was received as.
// PREVENTS: a best-change naming the path of the UPDATE that triggered the
// election rather than the path that won.
func TestBestChangeEntryPathIDPropagation(t *testing.T) {
	bus := newTestEventBus()
	r := newTestRIBManagerWithBus(bus)
	electionFixtureLocRIB(t, r, netip.MustParseAddr("192.168.30.30"))

	fam := family.Family{AFI: 1, SAFI: 1}
	leavingPeer := netip.MustParseAddr("192.0.2.30")
	r.peerUp[1] = true
	r.peerMeta[1] = &peerMetadata{Address: leavingPeer, Session: 11, PeerASN: 65001, LocalASN: 65000}
	r.bgpPeers[1] = storage.NewPeerRIB(leavingPeer.String())
	r.bgpPeers[1].SetAddPath(fam, true)

	apPrefix := func(pathID uint32, prefLen byte, a, b, c byte) []byte {
		return []byte{
			byte(pathID >> 24), byte(pathID >> 16), byte(pathID >> 8), byte(pathID),
			prefLen, a, b, c,
		}
	}

	attrs := makeAttrBytes([4]byte{192, 168, 30, 30})

	// Add path-id 7 for 10.30.0.0/24.
	nlri7 := apPrefix(7, 24, 10, 30, 0)
	r.bgpPeers[1].Insert(fam, attrs, nlri7)
	addEntry, ok := r.checkBestPathChange(fam, nlri7, true, nil)
	require.True(t, ok)
	assert.Equal(t, ribevents.BestChangeAdd, addEntry.Action)
	assert.Equal(t, netip.MustParsePrefix("10.30.0.0/24"), addEntry.Prefix)
	assert.Equal(t, uint32(7), addEntry.PathID, "Add must carry ADD-PATH pathID")

	// Natural withdraw (peer still up, attribute removed): Remove from the
	// PeerRIB then re-run checkBestPathChange. havePrev=true, newBest=nil.
	r.bgpPeers[1].Remove(fam, nlri7)
	withdrawEntry, ok := r.checkBestPathChange(fam, nlri7, true, nil)
	require.True(t, ok)
	assert.Equal(t, ribevents.BestChangeWithdraw, withdrawEntry.Action)
	assert.Equal(t, uint32(7), withdrawEntry.PathID, "natural Withdraw must carry ADD-PATH pathID")

	// Re-seed with two path-ids (22, then 11): one best for the prefix,
	// moving to path 11 when it arrives (equal attributes, lowest path id).
	nlri11 := apPrefix(11, 24, 10, 31, 0)
	nlri22 := apPrefix(22, 24, 10, 31, 0)
	r.bgpPeers[1].Insert(fam, attrs, nlri22)
	first, ok := r.checkBestPathChange(fam, nlri22, true, nil)
	require.True(t, ok)
	assert.Equal(t, uint32(22), first.PathID)
	r.bgpPeers[1].Insert(fam, attrs, nlri11)
	moved, ok := r.checkBestPathChange(fam, nlri11, true, nil)
	require.True(t, ok, "a move to another path of the same peer is a best change")
	assert.Equal(t, ribevents.BestChangeUpdate, moved.Action)
	assert.Equal(t, uint32(11), moved.PathID)
	_, ok = r.checkBestPathChange(fam, nlri22, true, nil)
	assert.False(t, ok, "re-running the election from path 22's UPDATE changes nothing")

	// DOWN: purgeBestPrevForPeer emits one Withdraw for the prefix, naming the best path.
	bus.events = nil // drop prior seed batches so we only see the DOWN batch
	r.handleStructuredState(&rpc.StructuredEvent{PeerAddress: leavingPeer.String(), PeerOwner: 1, DestinationSession: 11, State: rpc.SessionStateDown})

	// Collect every Withdraw entry across emitted batches for 10.31.0.0/24.
	var withdrawPathIDs []uint32
	for _, evt := range bus.events {
		batchPtr, ok := evt.Payload.(*bestChangeBatch)
		if !ok {
			continue
		}
		for _, c := range batchPtr.Changes {
			if c.Action != ribevents.BestChangeWithdraw {
				continue
			}
			if c.Prefix == netip.MustParsePrefix("10.31.0.0/24") {
				withdrawPathIDs = append(withdrawPathIDs, c.PathID)
			}
		}
	}
	slices.Sort(withdrawPathIDs)
	assert.Equal(t, []uint32{11}, withdrawPathIDs,
		"one Withdraw for the prefix, naming the path that was best")
}

// TestBestChangeEntryPathIDNonAddPath pins the contract that non-ADD-PATH
// families emit PathID=0 (which json:omitempty drops from the wire) -- so
// adding the PathID field is backwards-compatible with existing
// subscribers that ignore unknown fields on a plain unicast prefix.
//
// VALIDATES: PathID=0 + json:omitempty == unchanged wire format for
// non-ADD-PATH emissions.
// PREVENTS: a future rename or tag drift silently breaking the JSON
// contract with external plugin subscribers.
func TestBestChangeEntryPathIDNonAddPath(t *testing.T) {
	bus := newTestEventBus()
	r := newTestRIBManagerWithBus(bus)
	electionFixtureLocRIB(t, r, netip.MustParseAddr("192.168.40.40"))

	fam := family.Family{AFI: 1, SAFI: 1}
	peerAddr := netip.MustParseAddr("192.0.2.40")
	r.peerMeta[1] = &peerMetadata{Address: peerAddr, PeerASN: 65001, LocalASN: 65000}
	prefix := ipv4Prefix(24, 10, 40, 0)
	attrs := makeAttrBytes([4]byte{192, 168, 40, 40})

	r.bgpPeers[1] = storage.NewPeerRIB(peerAddr.String())
	r.bgpPeers[1].Insert(fam, attrs, prefix)

	entry, ok := r.checkBestPathChange(fam, prefix, false, nil)
	require.True(t, ok)
	assert.False(t, entry.AddPath, "non-ADD-PATH best-change has AddPath==false")
	assert.Zero(t, entry.PathID, "non-ADD-PATH best-change emits PathID==0")

	// json.Marshal the payload and confirm BOTH add-path and path-id are
	// absent (omitempty for a false bool and a zero uint32).
	raw, err := json.Marshal(entry)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "path-id",
		"PathID=0 must be omitted from JSON by omitempty tag")
	assert.NotContains(t, string(raw), "add-path",
		"AddPath=false must be omitted from JSON by omitempty tag")
}

// TestBestChangeEntryAddPathZeroPathID pins the disambiguation contract
// for ADD-PATH pathID=0: AddPath MUST appear in JSON even though PathID
// is still elided by omitempty. A subscriber reading the batch can then
// distinguish "non-ADD-PATH prefix" (no add-path field) from "ADD-PATH
// prefix with pathID=0" (add-path=true, no path-id field -- pathID
// implicitly zero).
//
// VALIDATES: the AddPath flag disambiguates pathID=0 per RFC 7911 §3.
// PREVENTS: a subscriber collapsing (prefix, pathID=0) ADD-PATH records
// with non-ADD-PATH records because the JSON looks identical.
func TestBestChangeEntryAddPathZeroPathID(t *testing.T) {
	bus := newTestEventBus()
	r := newTestRIBManagerWithBus(bus)
	electionFixtureLocRIB(t, r, netip.MustParseAddr("192.168.41.41"))

	fam := family.Family{AFI: 1, SAFI: 1}
	peerAddr := netip.MustParseAddr("192.0.2.41")
	r.peerUp[1] = true
	r.peerMeta[1] = &peerMetadata{Address: peerAddr, PeerASN: 65001, LocalASN: 65000}
	r.bgpPeers[1] = storage.NewPeerRIB(peerAddr.String())
	r.bgpPeers[1].SetAddPath(fam, true)

	// ADD-PATH NLRI with pathID=0: [00 00 00 00][18 0a 29 00] = 10.41.0.0/24.
	nlri := []byte{0, 0, 0, 0, 24, 10, 41, 0}
	attrs := makeAttrBytes([4]byte{192, 168, 41, 41})
	r.bgpPeers[1].Insert(fam, attrs, nlri)

	entry, ok := r.checkBestPathChange(fam, nlri, true, nil)
	require.True(t, ok)
	assert.True(t, entry.AddPath, "ADD-PATH pathID=0 emit carries AddPath=true")
	assert.Equal(t, uint32(0), entry.PathID, "pathID is exactly 0")

	raw, err := json.Marshal(entry)
	require.NoError(t, err)
	assert.Contains(t, string(raw), `"add-path":true`,
		"AddPath=true must appear in JSON so subscribers can tell this apart from a non-ADD-PATH entry")
	assert.NotContains(t, string(raw), "path-id",
		"PathID=0 is still elided by omitempty; AddPath carries the disambiguation")
}

// TestPurgeBestPrevForPeerMultiFamily seeds records in two different
// families and asserts the walker visits both.
//
// VALIDATES: familyList iteration covers every family, not just the one
// under test.
// PREVENTS: a regression that early-exits after the first family or
// loops on the wrong familyList snapshot.
func TestPurgeBestPrevForPeerMultiFamily(t *testing.T) {
	bus := newTestEventBus()
	r := newTestRIBManagerWithBus(bus)
	electionFixtureLocRIB(t, r, netip.MustParseAddr("192.168.30.30"))

	family4 := family.Family{AFI: 1, SAFI: 1} // ipv4/unicast
	family6 := family.Family{AFI: 2, SAFI: 1} // ipv6/unicast
	peerAddr := netip.MustParseAddr("192.0.2.30")
	r.peerUp[1] = true
	r.peerMeta[1] = &peerMetadata{Address: peerAddr, Session: 11, PeerASN: 65001, LocalASN: 65000}
	r.bgpPeers[1] = storage.NewPeerRIB(peerAddr.String())

	// IPv4 NLRI.
	v4prefix := ipv4Prefix(24, 10, 30, 0)
	v4attrs := makeAttrBytes([4]byte{192, 168, 30, 30})
	r.bgpPeers[1].Insert(family4, v4attrs, v4prefix)
	_, ok := r.checkBestPathChange(family4, v4prefix, false, nil)
	require.True(t, ok, "v4 seed must record")

	// IPv6 NLRI: [prefLen(1)][octets...]; /32 = 4 bytes covered by one octet
	// above the wire min but NLRIToPrefix handles multi-byte v6 addresses.
	// Use a /64 for realism: prefLen 64 -> 8 octets.
	v6prefix := []byte{64, 0x20, 0x01, 0x0d, 0xb8, 0x00, 0x00, 0x00, 0x30}
	// IPv6 attrs include an MP_REACH_NLRI; for this test we just need a
	// seeded route, not wire accuracy. Use the same v4-shaped attrs --
	// gatherCandidates keys off ribInPool presence, not attr shape.
	r.bgpPeers[1].Insert(family6, v4attrs, v6prefix)
	_, ok = r.checkBestPathChange(family6, v6prefix, false, nil)
	require.True(t, ok, "v6 seed must record")

	// Before: one record per family.
	totalV4Before := 0
	for _, d := range r.bestPrev.shardDepth(family4) {
		totalV4Before += d
	}
	totalV6Before := 0
	for _, d := range r.bestPrev.shardDepth(family6) {
		totalV6Before += d
	}
	require.Equal(t, 1, totalV4Before, "v4 seeded record")
	require.Equal(t, 1, totalV6Before, "v6 seeded record")

	r.handleStructuredState(&rpc.StructuredEvent{PeerAddress: peerAddr.String(), PeerOwner: 1, DestinationSession: 11, State: rpc.SessionStateDown})

	totalV4After := 0
	for _, d := range r.bestPrev.shardDepth(family4) {
		totalV4After += d
	}
	totalV6After := 0
	for _, d := range r.bestPrev.shardDepth(family6) {
		totalV6After += d
	}
	assert.Equal(t, 0, totalV4After, "v4 record must be purged")
	assert.Equal(t, 0, totalV6After, "v6 record must be purged")
}

// TestPurgeBestPrevForPeerHandleState drives the non-structured DOWN
// path (handleState) to confirm the purge is wired there too, not only
// in handleStructuredState.
//
// VALIDATES: both handleState and handleStructuredState call
// purgeBestPrevForPeer on DOWN.
// PREVENTS: a regression that wires purge into one DOWN path but
// forgets the other.
func TestPurgeBestPrevForPeerHandleState(t *testing.T) {
	bus := newTestEventBus()
	r := newTestRIBManagerWithBus(bus)
	electionFixtureLocRIB(t, r, netip.MustParseAddr("192.168.40.40"))

	fam := family.Family{AFI: 1, SAFI: 1}
	peerAddr := netip.MustParseAddr("192.0.2.40")
	r.peerUp[1] = true
	r.peerMeta[1] = &peerMetadata{Address: peerAddr, Session: 11, PeerASN: 65001, LocalASN: 65000}
	r.bgpPeers[1] = storage.NewPeerRIB(peerAddr.String())

	prefix := ipv4Prefix(24, 10, 40, 0)
	attrs := makeAttrBytes([4]byte{192, 168, 40, 40})
	r.bgpPeers[1].Insert(fam, attrs, prefix)
	_, ok := r.checkBestPathChange(fam, prefix, false, nil)
	require.True(t, ok, "seed must record")

	// Drive the non-structured path. handleState takes *Event with the
	// peer encoded in Peer (JSON blob) + State.
	event := &Event{
		Message:   &MessageInfo{Type: rpc.EventKindState},
		PeerOwner: 1, DestinationSession: 11,
		Peer: mustMarshal(t, map[string]any{"remote": map[string]any{"address": peerAddr.String()}, "state": "down"}),
	}
	r.handleState(event)

	totalAfter := 0
	for _, d := range r.bestPrev.shardDepth(fam) {
		totalAfter += d
	}
	assert.Equal(t, 0, totalAfter, "handleState DOWN must purge bestPrev too")
}

// VALIDATES: AC-3 -- BGP UPDATE does not change best path, no event published.
// PREVENTS: Spurious EventBus events when best path is unchanged.
func TestRIBBestChangeNoPublishSameBest(t *testing.T) {
	bus := newTestEventBus()
	r := newTestRIBManagerWithBus(bus)
	electionFixtureLocRIB(t, r, netip.MustParseAddr("192.168.1.1"))

	peerAddr := netip.MustParseAddr("192.0.2.1")
	r.peerMeta[1] = &peerMetadata{Address: peerAddr, PeerASN: 65001, LocalASN: 65000}

	fam := family.Family{AFI: 1, SAFI: 1}
	prefix := ipv4Prefix(24, 10, 0, 0)
	attrs := makeAttrBytes([4]byte{192, 168, 1, 1})

	r.bgpPeers[1] = storage.NewPeerRIB(peerAddr.String())
	r.bgpPeers[1].Insert(fam, attrs, prefix)

	// First check: detects new best.
	_, ok1 := r.checkBestPathChange(fam, prefix, false, nil)
	require.True(t, ok1)

	// Re-insert same route (implicit withdraw + re-add with same attrs).
	r.bgpPeers[1].Insert(fam, attrs, prefix)

	// Second check: same best, no change.
	_, ok2 := r.checkBestPathChange(fam, prefix, false, nil)
	assert.False(t, ok2, "no change when best path is unchanged")
}

// VALIDATES: AC-2 -- BGP withdraws last route for prefix, RIB emits
// (rib, best-change) with action "withdraw".
// PREVENTS: Withdraw events not being published.
func TestRIBBestChangeWithdraw(t *testing.T) {
	bus := newTestEventBus()
	r := newTestRIBManagerWithBus(bus)
	electionFixtureLocRIB(t, r, netip.MustParseAddr("192.168.1.1"))

	peerAddr := netip.MustParseAddr("192.0.2.1")
	r.peerMeta[1] = &peerMetadata{Address: peerAddr, PeerASN: 65001, LocalASN: 65000}

	fam := family.Family{AFI: 1, SAFI: 1}
	prefix := ipv4Prefix(24, 10, 0, 0)
	attrs := makeAttrBytes([4]byte{192, 168, 1, 1})

	r.bgpPeers[1] = storage.NewPeerRIB(peerAddr.String())
	r.bgpPeers[1].Insert(fam, attrs, prefix)

	// Establish best path.
	r.checkBestPathChange(fam, prefix, false, nil)

	// Withdraw the route.
	r.bgpPeers[1].Remove(fam, prefix)

	change, ok := r.checkBestPathChange(fam, prefix, false, nil)

	require.True(t, ok, "should detect withdraw")
	assert.Equal(t, ribevents.BestChangeWithdraw, change.Action)
	assert.Equal(t, netip.MustParsePrefix("10.0.0.0/24"), change.Prefix)
	assert.Empty(t, change.NextHop, "withdraw should have no next-hop")
}

// VALIDATES: AC-11 -- Peer goes down, all its routes withdrawn. RIB emits
// single batch event with withdraws for all affected prefixes.
// PREVENTS: Peer-down producing individual events per prefix.
func TestRIBBestChangeBatchPeerDown(t *testing.T) {
	bus := newTestEventBus()
	r := newTestRIBManagerWithBus(bus)
	electionFixtureLocRIB(t, r, netip.MustParseAddr("192.168.1.1"))

	peerAddr := netip.MustParseAddr("192.0.2.1")
	r.peerMeta[1] = &peerMetadata{Address: peerAddr, PeerASN: 65001, LocalASN: 65000}

	fam := family.Family{AFI: 1, SAFI: 1}
	prefixes := [][]byte{
		ipv4Prefix(24, 10, 0, 0),
		ipv4Prefix(16, 172, 16),
		ipv4Prefix(8, 192),
	}
	attrs := makeAttrBytes([4]byte{192, 168, 1, 1})

	r.bgpPeers[1] = storage.NewPeerRIB(peerAddr.String())
	for _, p := range prefixes {
		r.bgpPeers[1].Insert(fam, attrs, p)
	}

	// Establish best paths for all prefixes.
	for _, p := range prefixes {
		r.checkBestPathChange(fam, p, false, nil)
	}

	// Simulate peer down: withdraw all routes.
	for _, p := range prefixes {
		r.bgpPeers[1].Remove(fam, p)
	}

	// Collect all changes in one batch (under lock).
	var changes []bestChangeEntry
	for _, p := range prefixes {
		if change, ok := r.checkBestPathChange(fam, p, false, nil); ok {
			changes = append(changes, change)
		}
	}

	// Publish as single batch.
	require.Len(t, changes, 3, "should have 3 withdraw changes")
	r.publishBestChanges(changes, fam)

	// Verify one best-change batch plus one generic redistribution batch.
	assert.Equal(t, 2, bus.eventCount(), "should emit best-change and redistribution batches")
	evt := bus.firstEvent()
	require.NotNil(t, evt)

	batchPtr, ok := evt.Payload.(*bestChangeBatch)
	require.True(t, ok, "expected *bestChangeBatch payload, got %T", evt.Payload)
	batch := *batchPtr
	assert.Len(t, batch.Changes, 3)
	for _, c := range batch.Changes {
		assert.Equal(t, ribevents.BestChangeWithdraw, c.Action)
	}
}

// VALIDATES: AC-6 -- eBGP route has protocol-type "ebgp" in best-change entry.
// PREVENTS: sysrib unable to distinguish eBGP from iBGP for admin distance.
func TestRIBBestChangeEBGPMetadata(t *testing.T) {
	bus := newTestEventBus()
	r := newTestRIBManagerWithBus(bus)
	electionFixtureLocRIB(t, r, netip.MustParseAddr("192.168.1.1"))

	peerAddr := netip.MustParseAddr("192.0.2.1")
	r.peerMeta[1] = &peerMetadata{Address: peerAddr, PeerASN: 65001, LocalASN: 65000}

	fam := family.Family{AFI: 1, SAFI: 1}
	prefix := ipv4Prefix(24, 10, 0, 0)
	attrs := makeAttrBytes([4]byte{192, 168, 1, 1})

	r.bgpPeers[1] = storage.NewPeerRIB(peerAddr.String())
	r.bgpPeers[1].Insert(fam, attrs, prefix)

	change, ok := r.checkBestPathChange(fam, prefix, false, nil)

	require.True(t, ok)
	assert.Equal(t, routeaction.ProtocolEBGP, change.ProtocolType, "eBGP route must have protocol-type ebgp")

	// Verify it survives JSON round-trip (sysrib reads this from payload).
	data, err := json.Marshal(change)
	require.NoError(t, err)
	var decoded bestChangeEntry
	require.NoError(t, json.Unmarshal(data, &decoded))
	assert.Equal(t, routeaction.ProtocolEBGP, decoded.ProtocolType)
}

// VALIDATES: AC-7 -- iBGP route has protocol-type "ibgp" in best-change entry.
// PREVENTS: sysrib unable to distinguish iBGP from eBGP for admin distance.
func TestRIBBestChangeIBGPMetadata(t *testing.T) {
	bus := newTestEventBus()
	r := newTestRIBManagerWithBus(bus)
	electionFixtureLocRIB(t, r, netip.MustParseAddr("192.168.1.1"))

	peerAddr := netip.MustParseAddr("192.0.2.1")
	r.peerMeta[1] = &peerMetadata{Address: peerAddr, PeerASN: 65000, LocalASN: 65000} // same AS = iBGP

	fam := family.Family{AFI: 1, SAFI: 1}
	prefix := ipv4Prefix(24, 10, 0, 0)
	attrs := makeAttrBytes([4]byte{192, 168, 1, 1})

	r.bgpPeers[1] = storage.NewPeerRIB(peerAddr.String())
	r.bgpPeers[1].Insert(fam, attrs, prefix)

	change, ok := r.checkBestPathChange(fam, prefix, false, nil)

	require.True(t, ok)
	assert.Equal(t, routeaction.ProtocolIBGP, change.ProtocolType, "iBGP route must have protocol-type ibgp")
}

// VALIDATES: AC-1 (eBGP priority) -- eBGP routes published with priority 20.
// PREVENTS: Wrong admin distance for eBGP routes.
func TestRIBBestChangeEBGPPriority(t *testing.T) {
	bus := newTestEventBus()
	r := newTestRIBManagerWithBus(bus)
	electionFixtureLocRIB(t, r, netip.MustParseAddr("192.168.1.1"))

	peerAddr := netip.MustParseAddr("192.0.2.1")
	r.peerMeta[1] = &peerMetadata{Address: peerAddr, PeerASN: 65001, LocalASN: 65000}

	fam := family.Family{AFI: 1, SAFI: 1}
	prefix := ipv4Prefix(24, 10, 0, 0)
	attrs := makeAttrBytes([4]byte{192, 168, 1, 1})

	r.bgpPeers[1] = storage.NewPeerRIB(peerAddr.String())
	r.bgpPeers[1].Insert(fam, attrs, prefix)

	change, ok := r.checkBestPathChange(fam, prefix, false, nil)

	require.True(t, ok)
	assert.Equal(t, 20, change.Priority, "eBGP admin distance should be 20")
}

// VALIDATES: AC-1 (iBGP priority) -- iBGP routes published with priority 200.
// PREVENTS: Wrong admin distance for iBGP routes.
func TestRIBBestChangeIBGPPriority(t *testing.T) {
	bus := newTestEventBus()
	r := newTestRIBManagerWithBus(bus)
	electionFixtureLocRIB(t, r, netip.MustParseAddr("192.168.1.1"))

	peerAddr := netip.MustParseAddr("192.0.2.1")
	r.peerMeta[1] = &peerMetadata{Address: peerAddr, PeerASN: 65000, LocalASN: 65000} // same AS = iBGP

	fam := family.Family{AFI: 1, SAFI: 1}
	prefix := ipv4Prefix(24, 10, 0, 0)
	attrs := makeAttrBytes([4]byte{192, 168, 1, 1})

	r.bgpPeers[1] = storage.NewPeerRIB(peerAddr.String())
	r.bgpPeers[1].Insert(fam, attrs, prefix)

	change, ok := r.checkBestPathChange(fam, prefix, false, nil)

	require.True(t, ok)
	assert.Equal(t, 200, change.Priority, "iBGP admin distance should be 200")
}

// VALIDATES: AC-1 -- Best path changes when a better route arrives from another peer.
// PREVENTS: Best-path update events not being detected.
func TestRIBBestChangeUpdate(t *testing.T) {
	bus := newTestEventBus()
	r := newTestRIBManagerWithBus(bus)
	electionFixtureLocRIB(t, r, netip.MustParseAddr("10.0.0.1"), netip.MustParseAddr("10.0.0.2"))

	fam := family.Family{AFI: 1, SAFI: 1}
	prefix := ipv4Prefix(24, 10, 0, 0)

	// Peer 1: iBGP route.
	peer1 := netip.MustParseAddr("192.0.2.1")
	r.peerMeta[1] = &peerMetadata{Address: peer1, PeerASN: 65000, LocalASN: 65000}
	r.bgpPeers[1] = storage.NewPeerRIB(peer1.String())
	r.bgpPeers[1].Insert(fam, makeAttrBytes([4]byte{10, 0, 0, 1}), prefix)

	change1, ok1 := r.checkBestPathChange(fam, prefix, false, nil)
	require.True(t, ok1)
	assert.Equal(t, ribevents.BestChangeAdd, change1.Action)

	// Peer 2: eBGP route (better -- eBGP preferred over iBGP).
	peer2 := netip.MustParseAddr("192.0.2.2")
	r.peerMeta[2] = &peerMetadata{Address: peer2, PeerASN: 65001, LocalASN: 65000}
	r.bgpPeers[2] = storage.NewPeerRIB(peer2.String())
	r.bgpPeers[2].Insert(fam, makeAttrBytes([4]byte{10, 0, 0, 2}), prefix)

	change2, ok2 := r.checkBestPathChange(fam, prefix, false, nil)

	require.True(t, ok2, "should detect best-path update")
	assert.Equal(t, ribevents.BestChangeUpdate, change2.Action)
	assert.Equal(t, netip.MustParseAddr("10.0.0.2"), change2.NextHop, "should switch to eBGP next-hop")
	assert.Equal(t, 20, change2.Priority, "eBGP priority")
	_ = bus
}

// VALIDATES: AC-23 -- System RIB subscribes after BGP RIB has computed best paths.
// Protocol RIB replays current best-path table as batch event.
// PREVENTS: Late-starting subscribers missing the initial state.
func TestRIBReplayOnSubscribe(t *testing.T) {
	bus := newTestEventBus()
	r := newTestRIBManagerWithBus(bus)
	electionFixtureLocRIB(t, r, netip.MustParseAddr("192.168.1.1"))

	// Set up a peer with a route and establish best path.
	peerAddr := netip.MustParseAddr("192.0.2.1")
	r.peerMeta[1] = &peerMetadata{Address: peerAddr, PeerASN: 65001, LocalASN: 65000}

	fam := family.Family{AFI: 1, SAFI: 1}
	prefix := ipv4Prefix(24, 10, 0, 0)
	attrs := makeAttrBytes([4]byte{192, 168, 1, 1})

	r.bgpPeers[1] = storage.NewPeerRIB(peerAddr.String())
	r.bgpPeers[1].Insert(fam, attrs, prefix)

	r.checkBestPathChange(fam, prefix, false, nil)

	// Clear emitted events from the initial insert.
	bus.mu.Lock()
	bus.events = nil
	bus.mu.Unlock()

	// Now trigger replay (simulating a late subscriber requesting it). This hop
	// is broadcast, so the request carries the broadcast token.
	r.replayBestPaths(&replay.Request{ReplayID: replay.Broadcast})

	// Should have published a replay batch.
	evt := bus.lastBestChangeEvent()
	require.NotNil(t, evt, "should publish replay batch")
	assert.Equal(t, "bgp-rib", evt.Namespace)
	assert.Equal(t, ribevents.EventBestChange, evt.EventType)

	batchPtr, ok := evt.Payload.(*bestChangeBatch)
	require.True(t, ok, "expected *bestChangeBatch payload, got %T", evt.Payload)
	batch := *batchPtr
	assert.Equal(t, "bgp", batch.Protocol)
	assert.True(t, batch.IsReplay(), "replay batch must report IsReplay()")
	require.Len(t, batch.Changes, 1)
	assert.Equal(t, ribevents.BestChangeAdd, batch.Changes[0].Action)
	assert.Equal(t, netip.MustParseAddr("192.168.1.1"), batch.Changes[0].NextHop)
}

// TestRIBReplayCarriesASPath proves a replayed best path carries the AS_PATH the
// live election published for it.
//
// Method: one route with AS_PATH [65010] is elected, the live event is checked
// for the path, then a replay is requested and its entry must carry the same
// path and origin AS. The packed best-path record stores no AS_PATH, so a replay
// built from the record alone answered an empty path, and BMP's Loc-RIB dump to
// a collector that connected after the route arrived (RFC 9069 Section 5) showed
// every route as locally originated.
func TestRIBReplayCarriesASPath(t *testing.T) {
	bus := newTestEventBus()
	r := newTestRIBManagerWithBus(bus)
	electionFixtureLocRIB(t, r, netip.MustParseAddr("192.168.1.1"))

	peerAddr := netip.MustParseAddr("192.0.2.1")
	r.peerMeta[1] = &peerMetadata{Address: peerAddr, PeerASN: 65001, LocalASN: 65000}
	fam := family.Family{AFI: 1, SAFI: 1}
	prefix := ipv4Prefix(24, 10, 0, 0)
	attrs := append(makeAttrBytes([4]byte{192, 168, 1, 1}), wireASPath(65010)...)
	r.bgpPeers[1] = storage.NewPeerRIB(peerAddr.String())
	r.bgpPeers[1].Insert(fam, attrs, prefix)
	live, elected := r.checkBestPathChange(fam, prefix, false, nil)
	require.True(t, elected, "the election must produce a change")
	require.Equal(t, []uint32{65010}, live.ASPath, "the live change is the baseline the replay must match")

	bus.mu.Lock()
	bus.events = nil
	bus.mu.Unlock()
	r.replayBestPaths(&replay.Request{ReplayID: replay.Broadcast})

	evt := bus.lastBestChangeEvent()
	require.NotNil(t, evt, "should publish replay batch")
	batch, ok := evt.Payload.(*bestChangeBatch)
	require.True(t, ok, "expected *bestChangeBatch payload, got %T", evt.Payload)
	require.Len(t, batch.Changes, 1)
	assert.Equal(t, []uint32{65010}, batch.Changes[0].ASPath, "replay must carry the winner's AS_PATH")
	assert.Equal(t, uint32(65010), batch.Changes[0].OriginAS, "replay must carry the winner's origin AS")
}

// TestRIBBestChangeCarriesTheWinnerAttributes proves a best change carries the
// winning path's stored attribute set, live and replayed, so a consumer that
// conveys the Loc-RIB route (BMP, RFC 9069 Section 5.4) writes the route's own
// ORIGIN and the rest rather than a constant.
//
// Method: one route with ORIGIN INCOMPLETE, a NEXT_HOP and a COMMUNITY is
// elected; the live entry and the replayed entry must both carry those
// attributes in type-code order.
func TestRIBBestChangeCarriesTheWinnerAttributes(t *testing.T) {
	bus := newTestEventBus()
	r := newTestRIBManagerWithBus(bus)
	electionFixtureLocRIB(t, r, netip.MustParseAddr("192.168.1.1"))

	peerAddr := netip.MustParseAddr("192.0.2.1")
	r.peerMeta[1] = &peerMetadata{Address: peerAddr, PeerASN: 65001, LocalASN: 65000}
	fam := family.Family{AFI: 1, SAFI: 1}
	prefix := ipv4Prefix(24, 10, 0, 0)
	stored := []byte{
		0x40, 0x01, 0x01, 0x02, // ORIGIN INCOMPLETE
		0x40, 0x03, 0x04, 192, 168, 1, 1, // NEXT_HOP
		0xc0, 0x08, 0x04, 0xfd, 0xe9, 0x00, 0x07, // COMMUNITY 65001:7
	}
	r.bgpPeers[1] = storage.NewPeerRIB(peerAddr.String())
	r.bgpPeers[1].Insert(fam, stored, prefix)
	live, elected := r.checkBestPathChange(fam, prefix, false, nil)
	require.True(t, elected, "the election must produce a change")
	assert.Equal(t, stored, live.Attributes, "the live change must carry the winner's attributes")

	bus.mu.Lock()
	bus.events = nil
	bus.mu.Unlock()
	r.replayBestPaths(&replay.Request{ReplayID: replay.Broadcast})

	evt := bus.lastBestChangeEvent()
	require.NotNil(t, evt, "should publish replay batch")
	batch, ok := evt.Payload.(*bestChangeBatch)
	require.True(t, ok, "expected *bestChangeBatch payload, got %T", evt.Payload)
	require.Len(t, batch.Changes, 1)
	assert.Equal(t, stored, batch.Changes[0].Attributes, "replay must carry the winner's attributes")
}

// TestRIBBestChangeOnAttributeOnlyChange pins that a winner whose attributes
// change, with its peer, path, next hop and MED unchanged, publishes a best
// change carrying the new set. The same-best short circuit compared everything
// but the attribute set, so BMP's Loc-RIB kept the old COMMUNITY forever.
// Method: elect one path, re-insert it with a different COMMUNITY, elect again.
func TestRIBBestChangeOnAttributeOnlyChange(t *testing.T) {
	bus := newTestEventBus()
	r := newTestRIBManagerWithBus(bus)
	electionFixtureLocRIB(t, r, netip.MustParseAddr("192.168.1.1"))

	peerAddr := netip.MustParseAddr("192.0.2.1")
	r.peerMeta[1] = &peerMetadata{Address: peerAddr, PeerASN: 65001, LocalASN: 65000}
	fam := family.Family{AFI: 1, SAFI: 1}
	prefix := ipv4Prefix(24, 10, 0, 0)
	first := []byte{
		0x40, 0x01, 0x01, 0x02, // ORIGIN INCOMPLETE
		0x40, 0x03, 0x04, 192, 168, 1, 1, // NEXT_HOP
		0xc0, 0x08, 0x04, 0xfd, 0xe9, 0x00, 0x07, // COMMUNITY 65001:7
	}
	second := []byte{
		0x40, 0x01, 0x01, 0x02, // ORIGIN INCOMPLETE
		0x40, 0x03, 0x04, 192, 168, 1, 1, // NEXT_HOP
		0xc0, 0x08, 0x04, 0xfd, 0xe9, 0x00, 0x08, // COMMUNITY 65001:8
	}
	r.bgpPeers[1] = storage.NewPeerRIB(peerAddr.String())
	r.bgpPeers[1].Insert(fam, first, prefix)
	_, elected := r.checkBestPathChange(fam, prefix, false, nil)
	require.True(t, elected, "the first election must produce a change")

	r.bgpPeers[1].Insert(fam, second, prefix)
	change, elected := r.checkBestPathChange(fam, prefix, false, nil)
	require.True(t, elected, "an attribute-only change of the winner must publish a best change")
	assert.Equal(t, second, change.Attributes, "the change must carry the winner's new attributes")

	_, elected = r.checkBestPathChange(fam, prefix, false, nil)
	assert.False(t, elected, "an unchanged winner must still publish nothing")
}

// TestRIBBroadcastReplayCharacterization pins AC-3/A-4 at the bgp-rib hop: a
// broadcast replay request makes the RIB emit its full best-path table as a
// batch that reports IsReplay() and whose marshaled wire still carries
// "replay":true. It exercises the token-carrying request path end to end and
// asserts behavior identical to the pre-migration full-table replay.
func TestRIBBroadcastReplayCharacterization(t *testing.T) {
	bus := newTestEventBus()
	r := newTestRIBManagerWithBus(bus)
	electionFixtureLocRIB(t, r, netip.MustParseAddr("192.168.1.1"))

	// Two prefixes so the assertion is a genuine full-table walk, not a single
	// entry that could pass by coincidence.
	fam := family.Family{AFI: 1, SAFI: 1}
	peerAddr := netip.MustParseAddr("192.0.2.1")
	r.peerMeta[1] = &peerMetadata{Address: peerAddr, PeerASN: 65001, LocalASN: 65000}
	r.bgpPeers[1] = storage.NewPeerRIB(peerAddr.String())
	for _, oct := range []byte{0, 1} {
		prefix := ipv4Prefix(24, 10, oct, 0)
		r.bgpPeers[1].Insert(fam, makeAttrBytes([4]byte{192, 168, 1, 1}), prefix)
		r.checkBestPathChange(fam, prefix, false, nil)
	}

	bus.mu.Lock()
	bus.events = nil
	bus.mu.Unlock()

	r.replayBestPaths(&replay.Request{ReplayID: replay.Broadcast})

	evt := bus.lastBestChangeEvent()
	require.NotNil(t, evt, "should publish replay batch")
	batchPtr, ok := evt.Payload.(*bestChangeBatch)
	require.True(t, ok, "expected *bestChangeBatch payload, got %T", evt.Payload)
	assert.True(t, batchPtr.IsReplay(), "full-table replay batch must report IsReplay()")
	require.Len(t, batchPtr.Changes, 2, "replay must emit the entire best-path table")

	// The historical wire marker survives the token-derived-marker migration.
	out, err := json.Marshal(batchPtr)
	require.NoError(t, err)
	assert.Contains(t, string(out), `"replay":true`, "replay batch must marshal replay:true")
}

// VALIDATES: AC-4 -- packed bestPathRecord round-trips through pack/unpack.
// PREVENTS: Bit-layout regressions that silently corrupt stored records.
func TestBestPathRecordPackUnpack(t *testing.T) {
	cases := []struct {
		name                                 string
		metricIdx, peerIdx, nhIdx, flagsBits uint16
	}{
		{"all-zero", 0, 0, 0, 0},
		{"all-max", 0xFFFF, 0xFFFF, 0xFFFF, 0xFFFF},
		{"typical-ebgp", 3, 42, 17, flagEBGP},
		{"typical-ibgp", 0, 7, 0, 0},
		{"distinct-fields", 0x1234, 0x5678, 0x9ABC, 0xDEF0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := packBestPath(tc.metricIdx, tc.peerIdx, tc.nhIdx, tc.flagsBits)
			assert.Equal(t, tc.metricIdx, rec.metricIdx(), "metric idx round-trip")
			assert.Equal(t, tc.peerIdx, rec.peerIdx(), "peer idx round-trip")
			assert.Equal(t, tc.nhIdx, rec.nextHopIdx(), "next-hop idx round-trip")
			assert.Equal(t, tc.flagsBits, rec.Flags(), "flags round-trip")
			assert.Equal(t, tc.flagsBits&flagEBGP != 0, rec.IsEBGP(), "IsEBGP matches flag bit 0")
		})
	}
}

// VALIDATES: AC-4 -- packed bestPathRecord equality is a single uint64 compare.
// PREVENTS: Same-best short-circuit breaking when fields differ.
func TestBestPathRecordEquality(t *testing.T) {
	base := packBestPath(3, 42, 17, flagEBGP)
	same := packBestPath(3, 42, 17, flagEBGP)
	assert.Equal(t, base, same, "identical fields compare equal")

	diffMetric := packBestPath(4, 42, 17, flagEBGP)
	diffPeer := packBestPath(3, 43, 17, flagEBGP)
	diffNH := packBestPath(3, 42, 18, flagEBGP)
	diffFlags := packBestPath(3, 42, 17, 0)
	assert.NotEqual(t, base, diffMetric, "metric differs")
	assert.NotEqual(t, base, diffPeer, "peer differs")
	assert.NotEqual(t, base, diffNH, "next-hop differs")
	assert.NotEqual(t, base, diffFlags, "flags differ (ebgp vs ibgp)")
}

// VALIDATES: AC-6 -- interner dedupes on repeat and grows the reverse table
// only on first sighting.
// PREVENTS: Reverse table bloating on every checkBestPathChange call.
func TestBestPrevInternerDedup(t *testing.T) {
	ir := newBestPrevInterner()

	p1, ok := ir.internPeer(bestPeer{address: "192.0.2.1"})
	require.True(t, ok)
	p2, ok := ir.internPeer(bestPeer{address: "192.0.2.2"})
	require.True(t, ok)
	p1dup, ok := ir.internPeer(bestPeer{address: "192.0.2.1"})
	require.True(t, ok)

	assert.NotEqual(t, p1, p2, "distinct peers get distinct indices")
	assert.Equal(t, p1, p1dup, "repeat returns the same index")
	assert.Len(t, ir.peers, 2, "reverse table grows only on new values")

	nh := netip.MustParseAddr("10.0.0.1")
	nhIdx, ok := ir.internNextHop(nh)
	require.True(t, ok)
	nhDupIdx, ok := ir.internNextHop(nh)
	require.True(t, ok)
	assert.Equal(t, nhIdx, nhDupIdx)
	assert.Len(t, ir.nextHops, 1)

	m1, ok := ir.internMetric(bestPathMetrics{MED: 100})
	require.True(t, ok)
	m2, ok := ir.internMetric(bestPathMetrics{MED: 200})
	require.True(t, ok)
	mDup, ok := ir.internMetric(bestPathMetrics{MED: 100})
	require.True(t, ok)
	assert.NotEqual(t, m1, m2)
	assert.Equal(t, m1, mDup)
	assert.Len(t, ir.metrics, 2)
}

// VALIDATES: AC-6 -- reverse-table lookups return the originally interned value.
// PREVENTS: Emission path emitting stale or wrong values.
func TestBestPrevInternerReverse(t *testing.T) {
	ir := newBestPrevInterner()

	peers := []string{"192.0.2.1", "192.0.2.2", "198.51.100.7"}
	peerIdxs := make([]uint16, len(peers))
	for i, p := range peers {
		idx, ok := ir.internPeer(bestPeer{address: p})
		require.True(t, ok)
		peerIdxs[i] = idx
	}
	for i, idx := range peerIdxs {
		assert.Equal(t, peers[i], ir.peers[idx])
	}

	nhs := []netip.Addr{
		netip.MustParseAddr("10.0.0.1"),
		netip.MustParseAddr("2001:db8::1"),
		{}, // zero / invalid -- must round-trip via interner
	}
	nhIdxs := make([]uint16, len(nhs))
	for i, nh := range nhs {
		idx, ok := ir.internNextHop(nh)
		require.True(t, ok)
		nhIdxs[i] = idx
	}
	for i, idx := range nhIdxs {
		assert.Equal(t, nhs[i], ir.nextHops[idx])
	}

	metrics := []uint32{0, 100, 42, 1<<31 - 1}
	metricIdxs := make([]uint16, len(metrics))
	for i, m := range metrics {
		idx, ok := ir.internMetric(bestPathMetrics{MED: m})
		require.True(t, ok)
		metricIdxs[i] = idx
	}
	for i, idx := range metricIdxs {
		assert.Equal(t, metrics[i], ir.metrics[idx].MED)
	}
}

// VALIDATES: AC-7 -- an interner saturated at 65536 entries returns (0, false)
// without panicking; subsequent checkBestPathChange calls return (zero, false)
// for the affected record. No panic is permitted in this path.
// PREVENTS: Architectural-unreachable overflow becoming a crash.
func TestBestPrevInternerOverflow(t *testing.T) {
	// Part 1: bare interner overflow on each table, no RIB involved.
	t.Run("bare-intern-overflow", func(t *testing.T) {
		ir := newBestPrevInterner()
		for i := range internerCap {
			_, ok := ir.internMetric(bestPathMetrics{MED: uint32(i)})
			require.True(t, ok, "insertion %d within cap must succeed", i)
		}
		assert.Len(t, ir.metrics, internerCap)

		// Re-inserting an already-known value still succeeds (forward map hit).
		idx, ok := ir.internMetric(bestPathMetrics{})
		require.True(t, ok, "dedup hit bypasses the cap check")
		assert.Equal(t, uint16(0), idx)

		// A brand-new value must be rejected without panic.
		require.NotPanics(t, func() {
			_, ok := ir.internMetric(bestPathMetrics{MED: 0xFFFFFFFF})
			assert.False(t, ok, "overflow returns (_, false)")
		})
	})

	// Part 2: checkBestPathChange drops a record when its peer cannot be
	// interned. Saturate the peer table with synthetic keys, then introduce
	// one more distinct peer and confirm the call returns (zero, false)
	// without panicking.
	t.Run("checkBestPathChange-drops-on-overflow", func(t *testing.T) {
		bus := newTestEventBus()
		r := newTestRIBManagerWithBus(bus)

		// Saturate the peer reverse table with distinct synthetic keys.
		for i := range internerCap {
			_, ok := r.bestPathInterner.internPeer(bestPeer{address: syntheticPeerKey(i)})
			require.True(t, ok)
		}

		peerAddr := netip.MustParseAddr("192.0.2.1")
		r.peerMeta[1] = &peerMetadata{Address: peerAddr, PeerASN: 65001, LocalASN: 65000}
		fam := family.Family{AFI: 1, SAFI: 1}
		prefix := ipv4Prefix(24, 10, 0, 0)
		attrs := makeAttrBytes([4]byte{192, 168, 1, 1})
		r.bgpPeers[1] = storage.NewPeerRIB(peerAddr.String())
		r.bgpPeers[1].Insert(fam, attrs, prefix)

		require.NotPanics(t, func() {
			entry, ok := r.checkBestPathChange(fam, prefix, false, nil)
			assert.False(t, ok, "overflow returns (zero, false)")
			assert.Equal(t, bestChangeEntry{}, entry)
		})
	})

	// Part 3: saturation logs an slog.Error exactly once per table. Repeated
	// saturated calls on the same table are silent -- this prevents the
	// per-UPDATE log flood a deployed-at-cap daemon would otherwise produce.
	t.Run("overflow-logs-once-per-table", func(t *testing.T) {
		var logBuf bytes.Buffer
		prior := logger()
		h := slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelError})
		SetLogger(slog.New(h))
		defer SetLogger(prior)

		ir := newBestPrevInterner()
		for i := range internerCap {
			if _, ok := ir.internMetric(bestPathMetrics{MED: uint32(i)}); !ok {
				t.Fatalf("fill %d: metric interner unexpectedly rejected within cap", i)
			}
		}

		// First overflow on metrics: MUST emit one log line.
		_, ok := ir.internMetric(bestPathMetrics{MED: 0xFFFFFFFF})
		require.False(t, ok)
		assert.Equal(t, 1, strings.Count(logBuf.String(), "best-path interner saturated"),
			"first saturation logs once")
		assert.Contains(t, logBuf.String(), "table=metrics")

		// Second overflow on the same table: MUST NOT emit another log line.
		_, ok = ir.internMetric(bestPathMetrics{MED: 0xFFFFFFFE})
		require.False(t, ok)
		assert.Equal(t, 1, strings.Count(logBuf.String(), "best-path interner saturated"),
			"repeat saturation on same table is silent")

		// Overflow on a different table: MUST emit its own log line.
		for i := range internerCap {
			if _, ok := ir.internPeer(bestPeer{address: syntheticPeerKey(i)}); !ok {
				t.Fatalf("fill %d: peer interner unexpectedly rejected within cap", i)
			}
		}
		_, ok = ir.internPeer(bestPeer{address: "203.0.113.99"})
		require.False(t, ok)
		assert.Equal(t, 2, strings.Count(logBuf.String(), "best-path interner saturated"),
			"each table logs its own first saturation")
		assert.Contains(t, logBuf.String(), "table=peers")
	})
}

// TestBestPrevInternerReleasePeer proves that a slot remains stable while any
// record owns it, and is reused only after the final reference is released.
func TestBestPrevInternerReleasePeer(t *testing.T) {
	ir := newBestPrevInterner()
	idxA, ok := ir.internPeer(bestPeer{address: "192.0.2.1"})
	require.True(t, ok)
	idxAgain, ok := ir.internPeer(bestPeer{address: "192.0.2.1"})
	require.True(t, ok)
	require.Equal(t, idxA, idxAgain)
	ir.releasePeer(idxA)
	assert.Equal(t, "192.0.2.1", ir.peerAt(idxAgain))
	assert.Empty(t, ir.peersFree, "a remaining record still owns this slot")

	idxB, ok := ir.internPeer(bestPeer{address: "192.0.2.2"})
	require.True(t, ok)
	assert.NotEqual(t, idxAgain, idxB, "live records must not alias another peer")
	ir.releasePeer(idxAgain)
	assert.Equal(t, []uint16{idxA}, ir.peersFree)
	assert.Empty(t, ir.peers[idxA], "last release clears the borrowed address")
	idxC, ok := ir.internPeer(bestPeer{address: "192.0.2.3"})
	require.True(t, ok)
	assert.Equal(t, idxA, idxC, "a newcomer reuses the unowned slot")
	assert.Len(t, ir.peers, 2)
	_, present := ir.retainPeer(bestPeer{address: "198.51.100.99"})
	assert.False(t, present, "an absent peer cannot be pinned")
	ir.releasePeer(idxB)
	ir.releasePeer(idxC)
}

// TestBestPrevInternerChurnBounded validates that cycling many peers
// through intern + release keeps peers[] bounded by the concurrent-peer
// count, not by the total number of distinct peers seen.
//
// VALIDATES: the free-list is consumed in preference to growing peers[],
// so a daemon that has seen N * K unique peers (N concurrent, K flaps
// each) still only carries N slots.
// PREVENTS: the scenario Option D (a) in the handoff flagged: a long-
// running daemon accumulating slots until it hits the 65536 cap.
func TestBestPrevInternerChurnBounded(t *testing.T) {
	ir := newBestPrevInterner()

	const (
		concurrent = 8
		flaps      = 50
	)

	// First wave: intern concurrent peers. peers[] grows to 8.
	peers := make([]uint16, concurrent)
	for i := range concurrent {
		idx, ok := ir.internPeer(bestPeer{address: syntheticPeerKey(i)})
		require.True(t, ok)
		peers[i] = idx
	}
	require.Len(t, ir.peers, concurrent)

	// Churn: release all, intern a new batch, repeat. Each cycle should
	// consume the free-list rather than grow peers[].
	for f := range flaps {
		for _, p := range peers {
			ir.releasePeer(p)
		}
		assert.Len(t, ir.peersFree, concurrent, "cycle %d: release populates free-list", f)
		for i := range concurrent {
			idx, ok := ir.internPeer(bestPeer{address: syntheticPeerKey((f+1)*concurrent + i)})
			require.True(t, ok)
			peers[i] = idx
		}
		assert.Empty(t, ir.peersFree, "cycle %d: intern drains free-list", f)
		assert.Len(t, ir.peers, concurrent, "cycle %d: peers[] bounded by concurrent count", f)
	}
}

// TestPurgeBestPrevForPeerReclaimsInternerSlot is the integration-level
// assertion: calling purgeBestPrevForPeer (the real DOWN path) reclaims
// the peer's interner slot so a later peer arriving in the same session
// can reuse it.
//
// VALIDATES: the DOWN handler triggers slot reclaim end-to-end.
// PREVENTS: a future refactor omitting the removed record's release and leaking
// peer slots.
func TestPurgeBestPrevForPeerReclaimsInternerSlot(t *testing.T) {
	bus := newTestEventBus()
	r := newTestRIBManagerWithBus(bus)
	electionFixtureLocRIB(t, r, netip.MustParseAddr("192.168.9.9"))

	fam := family.Family{AFI: 1, SAFI: 1}
	peerA := netip.MustParseAddr("192.0.2.50")
	r.peerUp[1] = true
	r.peerMeta[1] = &peerMetadata{Address: peerA, Session: 11, PeerASN: 65001, LocalASN: 65000}
	r.bgpPeers[1] = storage.NewPeerRIB(peerA.String())

	prefix := ipv4Prefix(24, 10, 9, 0)
	attrs := makeAttrBytes([4]byte{192, 168, 9, 9})
	r.bgpPeers[1].Insert(fam, attrs, prefix)
	_, ok := r.checkBestPathChange(fam, prefix, false, nil)
	require.True(t, ok, "seed must intern peerA and store a bestPrev record")

	idxA, ok := r.bestPathInterner.peerIdxOf(bestPeer{owner: 1, address: peerA.String()})
	require.True(t, ok, "peerA must be in the interner forward map after seed")

	// DOWN path: handleStructuredState removes ribInPool entry and calls
	// purgeBestPrevForPeer, which releases the final record's peer slot.
	r.handleStructuredState(&rpc.StructuredEvent{PeerAddress: peerA.String(), PeerOwner: 1, DestinationSession: 11, State: rpc.SessionStateDown})

	_, stillThere := r.bestPathInterner.peerIdxOf(bestPeer{owner: 1, address: peerA.String()})
	assert.False(t, stillThere, "purge must release peerA from the forward map")
	assert.Contains(t, r.bestPathInterner.peersFree, idxA,
		"peerA's slot must be on the free-list after DOWN")

	// A brand-new peer arrives: it must reuse peerA's slot rather than
	// extending peers[].
	peerB := netip.MustParseAddr("192.0.2.51")
	sizeBefore := len(r.bestPathInterner.peers)
	idxB, ok := r.bestPathInterner.internPeer(bestPeer{address: peerB.String()})
	require.True(t, ok)
	assert.Equal(t, idxA, idxB, "newcomer reuses peerA's reclaimed slot")
	assert.Equal(t, sizeBefore, len(r.bestPathInterner.peers),
		"peers[] must not grow when the free-list has an entry")
}

// TestBestPrevInternerChurnStress runs many concurrent goroutines churning
// the interner through the full (intern + forget + re-intern + mixed-peer
// intern) cycle. Two invariants must hold under -race:
//   - no panic / data race (-race catches illegal interleavings)
//   - peers[] stays bounded by concurrent-peer cardinality, not by total
//     intern-count across all cycles (the free-list is honored)
//
// This is the "stress test for ISSUE 4" slot: it does not provoke the
// documented same-best-short-circuit race deterministically (doing so
// requires intercepting Phase 3 mid-call), but it exercises the exact
// concurrency surface the race lives on -- forgetPeer, internPeer
// free-list pop, and bounded peers[] growth -- at a scale that would
// surface any illegal interleaving.
//
// VALIDATES: interner correctness under concurrent churn + reclaim.
// PREVENTS: a future refactor that introduces a data race, an unbounded
// growth, or a free-list leak in the reclaim path.
func TestBestPrevInternerChurnStress(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping stress test in -short mode")
	}

	ir := newBestPrevInterner()

	const (
		concurrent    = 16
		iterations    = 500
		uniquePerWave = 4
	)

	var wg sync.WaitGroup
	for g := range concurrent {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := range iterations {
				// Every goroutine churns its own pool of peer strings so
				// inter-goroutine sharing is exercised via the interner's
				// internal locks (peerIdx map mutations concurrent with
				// reads from other goroutines). Every intern in this
				// iteration is paired with a matching release at the end
				// so the free-list keeps peers[] bounded rather than
				// letting it grow monotonically with total intern events.
				base := (g*iterations + i) * uniquePerWave
				peers := make([]string, uniquePerWave)
				for k := range uniquePerWave {
					peers[k] = syntheticPeerKey(base + k)
				}
				indices := make([]uint16, len(peers))
				for k, p := range peers {
					idx, ok := ir.internPeer(bestPeer{address: p})
					if !ok {
						t.Errorf("g=%d i=%d: internPeer(%q) rejected", g, i, p)
						return
					}
					indices[k] = idx
				}
				// Mixed reads that race with other goroutines' writes.
				for _, p := range peers {
					if idx, ok := ir.peerIdxOf(bestPeer{address: p}); ok {
						_ = ir.peerAt(idx)
					}
				}
				for _, idx := range indices {
					ir.releasePeer(idx)
				}
			}
		}(g)
	}
	wg.Wait()

	// Invariant: peers[] is bounded by the peak concurrent cardinality
	// of LIVE peers, NOT by total intern events (32 000 in this test).
	// With every intern paired to a release, peers[] should stay within
	// a small multiple of (concurrent * uniquePerWave) even though the
	// test interned 32 000 distinct strings. A missing free-list would
	// grow peers[] to ~32 000 and fail this cap by orders of magnitude.
	const generousCap = 8 * concurrent * uniquePerWave
	ir.peersMu.RLock()
	peersLen := len(ir.peers)
	liveMapSize := len(ir.peerIdx)
	freeLen := len(ir.peersFree)
	ir.peersMu.RUnlock()
	assert.LessOrEqual(t, peersLen, generousCap,
		"peers[] must stay bounded by concurrent cardinality, not total-ever-seen")
	// After the final release-heavy waves the map is much smaller than
	// the slice, and the free-list accounts for the difference.
	assert.Equal(t, peersLen, liveMapSize+freeLen,
		"peers[] slots == live peerIdx entries + peersFree entries (accounting invariant)")
}

// TestPurgeBestPrevForPeerRetainsIndependentOwner proves a purge releases only
// records it removes and its own scan pin, not a reference held by another user.
func TestPurgeBestPrevForPeerRetainsIndependentOwner(t *testing.T) {
	r := newTestRIBManagerWithBus(newTestEventBus())
	peerAddr := netip.MustParseAddr("192.0.2.77")
	idx, ok := r.bestPathInterner.internPeer(bestPeer{address: peerAddr.String()})
	require.True(t, ok)
	pending := r.purgeBestPrevForPeer(peerAddr.String())
	r.emitPurgedWithdraws(pending)
	assert.Equal(t, peerAddr.String(), r.bestPathInterner.peerAt(idx))
	assert.Empty(t, r.bestPathInterner.peersFree)
	r.bestPathInterner.releasePeer(idx)
	assert.NotContains(t, r.bestPathInterner.peerIdx, bestPeer{address: peerAddr.String()})
	assert.Contains(t, r.bestPathInterner.peersFree, idx)
}

// syntheticPeerKey builds a guaranteed-unique string for the overflow test
// without relying on net-parseable IP syntax -- the interner stores strings
// verbatim, so any distinct input drives a new index.
func syntheticPeerKey(i int) string {
	const hex = "0123456789abcdef"
	return string([]byte{
		hex[(i>>12)&0xF], hex[(i>>8)&0xF], hex[(i>>4)&0xF], hex[i&0xF],
	})
}

// VALIDATES: AC-5 -- resolve rebuilds BestChangeEntry payload fields from the
// packed record plus interner reverse tables.
// PREVENTS: Emission path regressions producing wrong priority / protocol-type.
func TestBestPathResolve(t *testing.T) {
	ir := newBestPrevInterner()
	peerIdx, _ := ir.internPeer(bestPeer{address: "192.0.2.1"})
	nhIdx, _ := ir.internNextHop(netip.MustParseAddr("10.0.0.1"))
	metricIdx, _ := ir.internMetric(bestPathMetrics{MED: 500})

	ebgpRec := packBestPath(metricIdx, peerIdx, nhIdx, flagEBGP)
	testPfx := netip.MustParsePrefix("10.0.0.0/24")
	ebgpEntry := ebgpRec.resolve(ir, ribevents.BestChangeAdd, testPfx, 0, false)
	assert.Equal(t, ribevents.BestChangeAdd, ebgpEntry.Action)
	assert.Equal(t, testPfx, ebgpEntry.Prefix)
	assert.False(t, ebgpEntry.AddPath, "non-ADD-PATH entry")
	assert.Equal(t, uint32(0), ebgpEntry.PathID, "no ADD-PATH -> zero PathID")
	assert.Equal(t, netip.MustParseAddr("10.0.0.1"), ebgpEntry.NextHop)
	assert.Equal(t, 20, ebgpEntry.Priority, "eBGP records resolve to priority 20")
	assert.Equal(t, uint32(500), ebgpEntry.Metric)
	assert.Equal(t, routeaction.ProtocolEBGP, ebgpEntry.ProtocolType)

	ibgpRec := packBestPath(metricIdx, peerIdx, nhIdx, 0)
	ibgpEntry := ibgpRec.resolve(ir, ribevents.BestChangeUpdate, testPfx, 7, true)
	assert.Equal(t, ribevents.BestChangeUpdate, ibgpEntry.Action)
	assert.True(t, ibgpEntry.AddPath, "ADD-PATH flag propagates through resolve")
	assert.Equal(t, uint32(7), ibgpEntry.PathID, "ADD-PATH id propagates through resolve")
	assert.Equal(t, 200, ibgpEntry.Priority, "iBGP records resolve to priority 200")
	assert.Equal(t, routeaction.ProtocolIBGP, ibgpEntry.ProtocolType)

	zeroNHIdx, _ := ir.internNextHop(netip.Addr{})
	zeroRec := packBestPath(metricIdx, peerIdx, zeroNHIdx, 0)
	zeroEntry := zeroRec.resolve(ir, ribevents.BestChangeWithdraw, netip.Prefix{}, 0, false)
	assert.Equal(t, netip.Addr{}, zeroEntry.NextHop)
}

// TestLocRIBMirror validates that BGP best-path changes are mirrored into
// the shared cross-protocol Loc-RIB (Phase 3b of plan/design-rib-unified.md).
//
// VALIDATES: SetLocRIB + checkBestPathChange publish the BGP best as a
// locrib.Path; withdrawal removes it.
// PREVENTS: Silent drift between BGP's internal best-path state and the
// unified Loc-RIB that non-BGP consumers observe.
// RFC requirement: RFC4271-9.1.2-2 positive -- the selected best route is installed in the
// Loc-RIB (internal/component/bgp/plugins/rib/rib_bestchange.go:797-830).
// RFC requirement: RFC4271-9.1.2-3 positive -- the immediate next-hop address installed with the
// route is the one carried in the NEXT_HOP attribute
// (internal/component/bgp/plugins/rib/rib_bestchange.go:1060-1090).
// RFC requirement: RFC4271-9.2-8 positive -- once the route is no longer feasible it is removed
// from the Loc-RIB (internal/component/bgp/plugins/rib/rib_bestchange.go:766-782).
func TestLocRIBMirror(t *testing.T) {
	r := newTestRIBManager(t)
	loc := electionFixtureLocRIB(t, r, netip.MustParseAddr("192.168.1.1"))

	peerAddr := netip.MustParseAddr("192.0.2.1")
	r.peerMeta[1] = &peerMetadata{Address: peerAddr, PeerASN: 65001, LocalASN: 65000}

	fam := family.Family{AFI: 1, SAFI: 1}
	prefix := ipv4Prefix(24, 10, 0, 0)
	attrs := makeAttrBytes([4]byte{192, 168, 1, 1})

	r.bgpPeers[1] = storage.NewPeerRIB(peerAddr.String())
	r.bgpPeers[1].Insert(fam, attrs, prefix)

	_, ok := r.checkBestPathChange(fam, prefix, false, nil)
	require.True(t, ok)

	best, found := loc.Best(fam, netip.MustParsePrefix("10.0.0.0/24"))
	require.True(t, found, "Loc-RIB must carry the BGP best after checkBestPathChange")
	assert.Equal(t, uint8(20), best.AdminDistance, "eBGP AdminDistance")
	assert.Equal(t, netip.MustParseAddr("192.168.1.1"), best.NextHop)

	// Withdraw: remove the route from the adj-rib-in, then re-run bestpath.
	r.bgpPeers[1].Remove(fam, prefix)
	_, ok = r.checkBestPathChange(fam, prefix, false, nil)
	require.True(t, ok)

	_, found = loc.Best(fam, netip.MustParsePrefix("10.0.0.0/24"))
	assert.False(t, found, "Loc-RIB must drop the prefix after BGP withdraws its best")
}

// TestLocRIBMirrorPropagatesForwardHandle validates that when rib passes a
// non-nil ForwardHandle to checkBestPathChange, the resulting locrib Change
// dispatched to subscribers carries that handle.
//
// VALIDATES: design-rib-rs-fastpath.md -- producer side is wired.
// PREVENTS: a subscriber seeing nil Forward when rib supplied a handle,
// which would regress the feature back to "library only" state.
func TestLocRIBMirrorPropagatesForwardHandle(t *testing.T) {
	r := newTestRIBManager(t)
	loc := electionFixtureLocRIB(t, r, netip.MustParseAddr("192.168.1.1"))

	var seen []locrib.Change
	loc.OnChange(func(c locrib.Change) { seen = append(seen, c) })

	peerAddr := netip.MustParseAddr("192.0.2.1")
	r.peerMeta[1] = &peerMetadata{Address: peerAddr, PeerASN: 65001, LocalASN: 65000}

	fam := family.Family{AFI: 1, SAFI: 1}
	prefix := ipv4Prefix(24, 10, 0, 0)
	attrs := makeAttrBytes([4]byte{192, 168, 1, 1})

	r.bgpPeers[1] = storage.NewPeerRIB(peerAddr.String())
	r.bgpPeers[1].Insert(fam, attrs, prefix)

	// Simulate the wire buffer as handleReceivedStructured would see it.
	wire := []byte{0xde, 0xad, 0xbe, 0xef, 0x01, 0x02, 0x03}
	forward := newForwardHandle(wire)
	require.NotNil(t, forward, "non-empty wire bytes must produce a handle")

	_, ok := r.checkBestPathChange(fam, prefix, false, forward)
	require.True(t, ok)

	require.Len(t, seen, 1, "BGP best-change must produce exactly one locrib Change")
	assert.Equal(t, locrib.ChangeAdd, seen[0].Kind)
	assert.Same(t, forward, seen[0].Forward, "Change must carry the handle rib passed in")

	// End-to-end: subscriber AddRef inside the handler, then reads the
	// retained bytes via the ForwardBytes optional interface. Proves
	// the locrib interface + rib implementation compose.
	seen[0].Forward.AddRef()
	reader, ok := seen[0].Forward.(locrib.ForwardBytes)
	require.True(t, ok, "rib handle must satisfy locrib.ForwardBytes")
	assert.Equal(t, wire, reader.Bytes(), "subscriber reads the retained wire payload")
	seen[0].Forward.Release()
}

// TestForwardHandleEmptyBytes documents that an empty wire buffer
// yields a nil ForwardHandle; rib never dispatches a non-nil handle
// pointing at zero bytes.
//
// VALIDATES: newForwardHandle "no wire payload" short-circuit.
// PREVENTS: a subscriber AddRef-ing on a handle whose materialized
// copy would be empty.
func TestForwardHandleEmptyBytes(t *testing.T) {
	assert.Nil(t, newForwardHandle(nil))
	assert.Nil(t, newForwardHandle([]byte{}))
	assert.NotNil(t, newForwardHandle([]byte{1}))
}

// TestForwardHandleRefcount validates the AddRef / Release contract:
// N AddRefs + N Releases drive the refcount back to zero, and Release
// beyond AddRef is permitted (goes negative, observable).
//
// VALIDATES: ribForwardHandle refcount semantics.
// PREVENTS: silent drift between the refcount value and subscriber
// lifetime; catches a future change that moves AddRef logic around.
func TestForwardHandleRefcount(t *testing.T) {
	h, ok := newForwardHandle([]byte{0xaa, 0xbb}).(*ribForwardHandle)
	require.True(t, ok, "newForwardHandle must return *ribForwardHandle")
	assert.Zero(t, h.refs.Load(), "fresh handle starts at zero refs")

	h.AddRef()
	h.AddRef()
	h.AddRef()
	assert.Equal(t, int32(3), h.refs.Load())

	h.Release()
	h.Release()
	h.Release()
	assert.Zero(t, h.refs.Load(), "N AddRefs + N Releases returns to zero")

	// Unbalanced Release is not defended against -- documenting current
	// behavior so a future guard change updates this assertion.
	h.Release()
	assert.Equal(t, int32(-1), h.refs.Load(), "over-Release goes negative silently")
}

// TestForwardHandleBytesLazyCopy validates that the first AddRef copies
// source into an owned buffer, Bytes returns that copy, and the source
// slice is not aliased into buf.
//
// VALIDATES: ForwardBytes contract -- subscribers can read the wire
// bytes after AddRef without relying on the unsafe source slice.
// PREVENTS: regressions that silently alias source (reused after the
// producing handler returns) instead of copying.
func TestForwardHandleBytesLazyCopy(t *testing.T) {
	source := []byte{0x01, 0x02, 0x03, 0x04}
	h, ok := newForwardHandle(source).(*ribForwardHandle)
	require.True(t, ok)

	// Before AddRef, Bytes returns nil.
	assert.Nil(t, h.Bytes(), "Bytes before AddRef must be nil")

	h.AddRef()
	got := h.Bytes()
	require.NotNil(t, got)
	assert.Equal(t, source, got, "Bytes returns the copied payload")

	// Mutate source to prove buf is not aliased.
	source[0] = 0xff
	assert.Equal(t, byte(0x01), h.Bytes()[0], "buf must not alias source")

	// Second AddRef does NOT re-copy (sync.Once).
	h.AddRef()
	assert.Same(t, &got[0], &h.Bytes()[0], "subsequent AddRef reuses buf")

	h.Release()
	h.Release()
	// After full Release the behavior is build-variant: release builds leave buf
	// intact (GC decides lifetime), debug builds poison it as the contract-C
	// canary. This is added coverage, not a relaxation.
	if memguard.Enabled {
		assert.True(t, memguard.IsPoisonedForTest(h.Bytes()),
			"debug: buf is poisoned after final Release")
	} else {
		assert.Equal(t, byte(0x01), h.Bytes()[0],
			"release: Release does not zero buf; Bytes still returns the copy")
	}
}

// TestForwardHandleBytesAfterReleasePoisoned proves the contract-C canary: in
// debug builds the owned copy is poisoned on final Release, so a subscriber that
// reads Bytes() after its matching Release reads poison, not the live wire
// bytes. In release builds the same test asserts Bytes() still returns the copy.
// Against pre-canary code the debug branch fails (Release was a bare decrement).
//
// VALIDATES: Debug builds turn read-after-Release on a forward handle loud (AC-2).
//
// PREVENTS: A RIB Change subscriber silently reading recycled UPDATE bytes after
// releasing its reference.
func TestForwardHandleBytesAfterReleasePoisoned(t *testing.T) {
	source := []byte{0x01, 0x02, 0x03, 0x04}
	h, ok := newForwardHandle(source).(*ribForwardHandle)
	require.True(t, ok)

	h.AddRef()
	require.Equal(t, source, h.Bytes(), "before release, Bytes returns the owned copy")

	h.Release() // final release: refs 1 -> 0

	if memguard.Enabled {
		require.True(t, memguard.IsPoisonedForTest(h.Bytes()),
			"debug: Bytes() after final Release must be poisoned, not the live copy")
	} else {
		require.Equal(t, source, h.Bytes(),
			"release: Release does not zero buf; Bytes() still returns the copy")
	}
}

// TestObserveForwardHandlesLogsOnNonNil captures the observer's log
// output via a buffer-backed slog handler and verifies the observer
// emits "forward-handle observed" only when Change.Forward is non-nil.
// Asserts on the log message itself -- the observer's only externally
// visible effect.
//
// VALIDATES: observeForwardHandles actually logs the expected line.
// PREVENTS: regression where the observer silently no-ops (would have
// passed the previous counter-only assertion that did not look at log
// output).
func TestObserveForwardHandlesLogsOnNonNil(t *testing.T) {
	var buf bytes.Buffer
	prev := logger()
	SetLogger(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer SetLogger(prev)

	loc := locrib.NewRIB()
	unsub := observeForwardHandles(loc)
	defer unsub()

	p := locrib.Path{
		Source:        bgpProtocolID,
		Instance:      1,
		NextHop:       netip.MustParseAddr("192.0.2.1"),
		AdminDistance: 20,
	}

	// Insert WITHOUT a forward handle (non-BGP producer case): no log.
	loc.Insert(famUnicast(), netip.MustParsePrefix("10.0.0.0/24"), p)
	assert.NotContains(t, buf.String(), "forward-handle observed",
		"observer must stay silent when Change.Forward is nil")

	// InsertForward WITH a handle (BGP producer case): single log line.
	p2 := p
	p2.Instance = 2
	loc.InsertForward(famUnicast(), netip.MustParsePrefix("10.1.0.0/24"), p2,
		newForwardHandle([]byte{0x01, 0x02}))
	out := buf.String()
	assert.Contains(t, out, "forward-handle observed")
	assert.Contains(t, out, "prefix=10.1.0.0/24")
	assert.Contains(t, out, "kind=add")
}

// TestObserveForwardHandlesQuietWhenDebugOff validates the Enabled()
// gate: when the package logger filters out debug, the observer does
// nothing, and none of the Change fields are string-formatted.
//
// VALIDATES: debug-off path has zero formatting cost.
// PREVENTS: accidental removal of the Enabled() pre-check.
func TestObserveForwardHandlesQuietWhenDebugOff(t *testing.T) {
	var buf bytes.Buffer
	prev := logger()
	// Level higher than debug -- observer must skip entirely.
	SetLogger(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo})))
	defer SetLogger(prev)

	loc := locrib.NewRIB()
	unsub := observeForwardHandles(loc)
	defer unsub()

	loc.InsertForward(famUnicast(), netip.MustParsePrefix("10.2.0.0/24"),
		locrib.Path{Source: bgpProtocolID, Instance: 1, NextHop: netip.MustParseAddr("192.0.2.1"), AdminDistance: 20},
		newForwardHandle([]byte{0xaa}))
	assert.Empty(t, buf.String(), "observer must not emit at info level")
}

// famUnicast returns ipv4 unicast for the observer test without
// pulling in a full family-registry setup.
func famUnicast() family.Family { return family.Family{AFI: 1, SAFI: 1} }

// TestForwardHandleConcurrentAddRef validates that parallel AddRefs
// all see the same materialized buf and the final refcount matches
// the number of AddRefs.
//
// VALIDATES: sync.Once copy is visible to every goroutine that
// AddRef-ed.
// PREVENTS: data race on buf under concurrent AddRef.
func TestForwardHandleConcurrentAddRef(t *testing.T) {
	source := make([]byte, 256)
	for i := range source {
		source[i] = byte(i)
	}
	h, ok := newForwardHandle(source).(*ribForwardHandle)
	require.True(t, ok)

	const goroutines = 32
	var wg sync.WaitGroup
	wg.Add(goroutines)
	for range goroutines {
		go func() {
			defer wg.Done()
			h.AddRef()
			got := h.Bytes()
			assert.Equal(t, source, got)
		}()
	}
	wg.Wait()
	assert.Equal(t, int32(goroutines), h.refs.Load())
}

// TestBgpStampsTheDeclaredDistanceNotItsOwn covers AC-3 of
// spec-fixit-bgp-distance-declaration, and it is the test the whole spec turns
// on.
//
// locrib.selectBest (internal/core/rib/locrib/entry.go) ranks paths on the value
// stamped HERE, and (*sysRIB).run consumes one already-arbitrated best per
// prefix, so a distance resolved in sysrib alone can never change cross-protocol
// selection. The operator's `rib { distance { ebgp N } }` has to arrive at this
// stamp. Before 2026-09-04 it did not: this plugin owned a private
// `bgp { admin-distance }` container and stamped from its own atomics.
//
// PREVENTS: the declaration going back to deciding nothing, which passed every
// unit test the previous design had because each one asserted the constant.
func TestBgpStampsTheDeclaredDistanceNotItsOwn(t *testing.T) {
	ribdistance.Set(func(protocol string) (uint8, bool) {
		if protocol == "ebgp" {
			return 250, true
		}
		return 0, false
	})
	defer ribdistance.Set(nil)

	r := newTestRIBManager(t)
	loc := electionFixtureLocRIB(t, r, netip.MustParseAddr("192.168.1.1"))

	peerAddr := netip.MustParseAddr("192.0.2.1")
	r.peerMeta[1] = &peerMetadata{Address: peerAddr, PeerASN: 65001, LocalASN: 65000}

	fam := family.Family{AFI: 1, SAFI: 1}
	prefix := ipv4Prefix(24, 10, 0, 0)
	attrs := makeAttrBytes([4]byte{192, 168, 1, 1})

	r.bgpPeers[1] = storage.NewPeerRIB(peerAddr.String())
	r.bgpPeers[1].Insert(fam, attrs, prefix)

	_, ok := r.checkBestPathChange(fam, prefix, false, nil)
	require.True(t, ok)

	best, found := loc.Best(fam, netip.MustParsePrefix("10.0.0.0/24"))
	require.True(t, found)
	assert.Equal(t, uint8(250), best.AdminDistance,
		"the declaration must reach the stamp; 20 here means the operator's config decides nothing")

	// An OSPF path at the classical 110 now BEATS this eBGP route, which is the
	// operator-visible point of the whole change (User Story 2). Without the
	// seam the eBGP path would be stamped 20 and win.
	assert.Greater(t, best.AdminDistance, uint8(110),
		"eBGP raised to 250 must rank worse than OSPF's 110 inside the Loc-RIB")
}

// TestBgpFallsBackToItsBootstrapBeforeConfigure pins the other half: the seam is
// unset until sysrib's first configure, and an unset seam must NOT stamp zero.
// Zero is the best possible distance, the one `connected` holds, so a route
// stamped 0 by accident would beat every other protocol.
func TestBgpFallsBackToItsBootstrapBeforeConfigure(t *testing.T) {
	ribdistance.Set(nil)

	r := newTestRIBManager(t)
	loc := electionFixtureLocRIB(t, r, netip.MustParseAddr("192.168.1.1"))

	peerAddr := netip.MustParseAddr("192.0.2.1")
	r.peerMeta[1] = &peerMetadata{Address: peerAddr, PeerASN: 65001, LocalASN: 65000}

	fam := family.Family{AFI: 1, SAFI: 1}
	prefix := ipv4Prefix(24, 10, 0, 0)
	attrs := makeAttrBytes([4]byte{192, 168, 1, 1})

	r.bgpPeers[1] = storage.NewPeerRIB(peerAddr.String())
	r.bgpPeers[1].Insert(fam, attrs, prefix)

	_, ok := r.checkBestPathChange(fam, prefix, false, nil)
	require.True(t, ok)

	best, found := loc.Best(fam, netip.MustParsePrefix("10.0.0.0/24"))
	require.True(t, found)
	assert.Equal(t, uint8(20), best.AdminDistance,
		"an unset seam must give the classical 20, never 0")
}
