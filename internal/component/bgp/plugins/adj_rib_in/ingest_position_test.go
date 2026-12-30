// Design: docs/architecture/core-design.md -- Adj-RIB-In ingest position
// Related: rib.go -- noteIngested / ingestPosition under test

package adj_rib_in

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// storePositionRoute stores one route of UPDATE msgID, and then notes the UPDATE, in
// the order live ingest does it.
func storePositionRoute(r *AdjRIBInManager, prefix string, msgID uint64) {
	r.mu.Lock()
	source := receivedPeer{address: netip.MustParseAddr("192.0.2.1")}
	if r.ribIn[source] == nil {
		r.ribIn[source] = newSeqMap()
	}
	r.seqCounter++
	r.ribIn[source].Put(routeKeyFromStrings(family.IPv4Unicast, prefix, 0), r.seqCounter, &RawRoute{
		Family: family.IPv4Unicast, AttrHex: "40010100", NHopHex: "0a000001", NLRIHex: "180a0000", MsgID: msgID,
	})
	r.mu.Unlock()
	r.noteIngested(msgID)
}

// VALIDATES: the position in a replay answer covers only what the answer holds. An
// UPDATE that is stored after the walk and before the answer leaves is not claimed,
// so the replay owner reads on.
// PREVENTS: "empty and covered" for a route that was stored in between. The owner
// would stop there, and the live rail does not send that route either.
// Method: UPDATE 41 is stored. The builder walks the store, and UPDATE 42 is stored
// before it returns. The next page then holds the route and claims the UPDATE.
func TestReplayPageClaimsNoUpdateItDoesNotHold(t *testing.T) {
	r := newTestManager(t)
	r.ingestTracked = true
	storePositionRoute(r, "10.0.0.0/24", 41)
	target := netip.MustParseAddr("192.0.2.9")
	page, err := r.pageAtPosition(func() (ribevents.ReplayPage, error) {
		built := r.buildReplayPage(target, 1, replayUpTo(42), ribevents.ReplayPageBudget)
		storePositionRoute(r, "10.0.1.0/24", 42)
		return built, nil
	})
	require.NoError(t, err)
	require.Empty(t, page.Routes)
	require.NotNil(t, page.IngestedMsgID)
	require.Equal(t, uint64(41), *page.IngestedMsgID)

	status, answer, err := r.replayRoutesCommand([]string{"192.0.2.9", "1", "42"})
	require.NoError(t, err)
	require.Equal(t, statusDone, status)
	next, ok := answer.(ribevents.ReplayPage)
	require.True(t, ok)
	require.Len(t, next.Routes, 1)
	require.Equal(t, uint64(42), *next.IngestedMsgID)
}

// VALIDATES: `request bgp adj-rib-in replay peer`, which relays its routes itself,
// claims no UPDATE that was stored while it relayed.
// PREVENTS: the same "covered" answer for a route that the command did not send.
func TestReplayPeerClaimsNoUpdateItDidNotSend(t *testing.T) {
	r := newTestManager(t)
	r.ingestTracked = true
	storePositionRoute(r, "10.0.0.0/24", 41)
	relayed := 0
	r.routeRelayer = func(_ string, routes []rpc.StoredRoute) error {
		relayed += len(routes)
		storePositionRoute(r, "10.0.1.0/24", 42)
		return nil
	}
	status, answer, err := r.handleCommand("request bgp adj-rib-in replay peer", []string{"192.0.2.9", "0", "42"}, "")
	require.NoError(t, err)
	require.Equal(t, statusDone, status)
	require.Equal(t, 1, relayed)
	result, ok := answer.(map[string]any)
	require.True(t, ok)
	require.Equal(t, uint64(41), result["ingested-msg-id"])
}

// TestNoteIngestedIsAMonotonicMax pins the advance rule for the ingest position.
//
// VALIDATES: the position only ever moves forward, and reflects the newest
// MessageID this plugin has taken delivery of.
//
// PREVENTS: a late, low-numbered UPDATE pulling the position back below a cut a
// peer is already waiting on. MessageIDs are allocated per receive across ALL
// peers, so this plugin genuinely observes them out of numeric order; a plain
// store would let bgp-rs's replay conclude "covered" and then un-conclude it.
func TestNoteIngestedIsAMonotonicMax(t *testing.T) {
	r := &AdjRIBInManager{ingestTracked: true}

	for _, step := range []struct {
		note uint64
		want uint64
	}{
		{note: 5, want: 5},
		{note: 8, want: 8},
		{note: 3, want: 8}, // out-of-order arrival must not rewind
		{note: 8, want: 8}, // repeat is a no-op
		{note: 9, want: 9},
	} {
		r.noteIngested(step.note)
		got, tracked := r.ingestPosition()
		if !tracked {
			t.Fatal("position must be tracked on the in-process path")
		}
		if got != step.want {
			t.Fatalf("after noteIngested(%d): position = %d, want %d", step.note, got, step.want)
		}
	}
}

// TestIngestPositionTrackingIsPresenceNotValue pins the distinction the whole
// signal rests on.
//
// VALIDATES: "not tracked" is carried separately from the position's value, so
// a position of 0 is reportable as a real answer.
//
// PREVENTS: collapsing the two. Zero is the position of a plugin that has
// ingested nothing yet -- precisely the state in which bgp-rs must WAIT -- while
// "not tracked" means the responder stores no MessageIDs at all, so its replay
// is unbounded and bgp-rs must NOT wait. Same presence-vs-value lesson as
// replayCut (replay_cut.go).
func TestIngestPositionTrackingIsPresenceNotValue(t *testing.T) {
	t.Run("tracked and zero is a real answer", func(t *testing.T) {
		r := &AdjRIBInManager{ingestTracked: true}
		got, tracked := r.ingestPosition()
		if !tracked || got != 0 {
			t.Fatalf("ingestPosition() = (%d, %v), want (0, true)", got, tracked)
		}
	})

	t.Run("untracked reports no signal even after notes", func(t *testing.T) {
		r := &AdjRIBInManager{ingestTracked: false}
		r.noteIngested(42)
		_, tracked := r.ingestPosition()
		if tracked {
			t.Fatal("a plugin that stores no MessageIDs must report no ingest signal")
		}
	})
}
