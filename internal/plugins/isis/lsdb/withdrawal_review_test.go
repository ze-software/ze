// Design: docs/architecture/isis/isis-10-auth.md -- which withdrawals are owed, and at which sequence number.
// Related: origination.go -- RenewWithdrawals, EarlierPurges, Yielded
// Related: pseudonode.go -- PurgePseudonode, PseudonodeLive

package lsdb

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/plugins/isis/packet"
	"github.com/ze-software/ze/internal/plugins/isis/types"
)

// signedAlready accepts the authentication of every stored LSP.
func signedAlready([]byte) bool { return true }

// earlierLSPs originates the router LSP and one pseudo-node LSP of System ID sys, and
// returns their IDs. A test then uses another System ID, so both are earlier ones.
func earlierLSPs(t *testing.T, d *LSDB, o *Originator, sys types.SystemID) (router, pseudo types.LSPID) {
	t.Helper()
	return earlierLSPsFor(t, d, o, sys, DefaultMaxAge)
}

// earlierLSPsFor is earlierLSPs with another LSP lifetime than the default one.
func earlierLSPsFor(t *testing.T, d *LSDB, o *Originator, sys types.SystemID, lifetime time.Duration) (router, pseudo types.LSPID) {
	t.Helper()
	router = types.NewLSPID(types.NewSourceID(sys, 0), 0)
	pseudo = types.NewLSPID(types.NewSourceID(sys, 7), 0)
	seconds := uint16(lifetime.Seconds())
	o.Originate(Level1, NodeInfo{SystemID: sys, MaxLifetime: seconds}, LevelState{})
	o.OriginatePseudonode(Level1, PseudonodeInfo{SystemID: sys, PseudonodeID: 7, Members: pnMembers(1, 2), MaxLifetime: seconds})
	require.NotNil(t, d.Lookup(Level1, router))
	require.NotNil(t, d.Lookup(Level1, pseudo))
	return router, pseudo
}

// TestClaimedEarlierLSPAgesOutAndIsNotPurged gives a node two earlier System IDs.
// Another router claimed the LSPs of one of them, the pseudo-node LSP included. The
// LSPs live for exactly as long as the claim holds back a purge. The clock then runs
// until every LSP is out of the database.
//
// VALIDATES: the unclaimed LSPs are purged at once. The claimed ones are never
// replaced by a purge, not even in the second in which they age out, and Yielded names
// them, and only them, to the engine.
// PREVENTS: a node that withdraws the router which kept the shared System ID.
func TestClaimedEarlierLSPAgesOutAndIsNotPurged(t *testing.T) {
	clk := newFakeClock()
	d := New(clk.now)
	o := NewOriginator(d, clk.now)
	inUse := testSys(1)
	router, pseudo := earlierLSPsFor(t, d, o, testSys(2), ZeroAgeLifetime)
	freeRouter, freePseudo := earlierLSPsFor(t, d, o, testSys(3), ZeroAgeLifetime)
	claimed := []types.LSPID{router, pseudo}
	free := []types.LSPID{freeRouter, freePseudo}
	for _, id := range claimed {
		require.True(t, o.RaiseSequenceFloor(id, 40))
		assert.False(t, o.Yielded(id, testSys(2)), "an LSP ID under the System ID in use is never left to another router")
		assert.True(t, o.Yielded(id, inUse))
	}

	assert.ElementsMatch(t, free, o.RenewWithdrawals(Level1, inUse, signedAlready))
	assert.ElementsMatch(t, free, o.EarlierPurges(Level1, inUse))
	for _, id := range free {
		assert.True(t, d.Lookup(Level1, id).IsPurged())
		assert.False(t, o.Yielded(id, inUse))
	}
	stored := map[types.LSPID]*Entry{router: d.Lookup(Level1, router), pseudo: d.Lookup(Level1, pseudo)}
	for id, entry := range stored {
		require.False(t, entry.IsPurged(), "%s was purged", id)
	}

	for d.Len(Level1) > 0 {
		clk.advance(time.Second)
		d.Tick()
		require.Empty(t, o.RenewWithdrawals(Level1, inUse, signedAlready))
		for id, entry := range stored {
			if now := d.Lookup(Level1, id); now != nil {
				require.Same(t, entry, now, "%s was replaced", id)
			}
		}
		require.Less(t, clk.now().Sub(newFakeClock().now()), 2*DefaultMaxAge, "the LSPs never age out")
	}
	for _, id := range claimed {
		assert.True(t, o.Yielded(id, inUse), "the engine asks when the copy ages out")
	}
}

// TestClaimHoldsAPurgeForTheZeroAgeLifetimeOnly answers a claim that nobody repeats,
// changes the System ID some time later, and runs one aging tick each second. A router
// meets its own LSP from before a restart as such a claim.
//
// VALIDATES: the purge is written in the first second in which the claim is older than
// ZeroAgeLifetime and the System ID is another one, above the claimed sequence number.
// Until then the LSP is live and no purge is written. A refresh does not extend the hold.
// PREVENTS: a hold that lasts longer than the LSP it holds. That LSP ages out, its purge
// is never sent, and peers keep a router that is gone.
func TestClaimHoldsAPurgeForTheZeroAgeLifetimeOnly(t *testing.T) {
	const holdEnds = int(ZeroAgeLifetime/time.Second) + 1
	for name, tc := range map[string]struct {
		changed   int  // the second, after the answer, in which the System ID changes
		refreshed bool // whether the LSPs are refreshed in that second, before the change
		purged    int
		want      types.SequenceNumber
	}{
		"changed at once, never refreshed":   {purged: holdEnds, want: 42},
		"refreshed while the claim counts":   {changed: 30, refreshed: true, purged: holdEnds, want: 43},
		"changed later, never refreshed":     {changed: 600, purged: 601, want: 42},
		"refreshed after the claim is over":  {changed: 900, refreshed: true, purged: 901, want: 43},
		"changed in the last second of hold": {changed: holdEnds - 1, purged: holdEnds, want: 42},
	} {
		t.Run(name, func(t *testing.T) {
			clk := newFakeClock()
			d := New(clk.now)
			o := NewOriginator(d, clk.now)
			router, pseudo := earlierLSPs(t, d, o, testSys(2))
			ids := []types.LSPID{router, pseudo}
			for _, id := range ids {
				require.True(t, o.RaiseSequenceFloor(id, 40))
			}
			earlierLSPs(t, d, o, testSys(2)) // the answer, above the claim
			require.Equal(t, types.SequenceNumber(41), d.Lookup(Level1, router).Sequence())

			for second := 1; second <= tc.purged; second++ {
				clk.advance(time.Second)
				d.Tick()
				sys := testSys(1)
				if second <= tc.changed {
					sys = testSys(2)
				}
				if second == tc.changed && tc.refreshed {
					earlierLSPs(t, d, o, sys)
				}
				written := o.RenewWithdrawals(Level1, sys, signedAlready)
				if second == tc.purged {
					assert.ElementsMatch(t, ids, written)
					break
				}
				require.Empty(t, written, "a purge was written in second %d", second)
				for _, id := range ids {
					require.False(t, d.Lookup(Level1, id).IsPurged(), "%s is purged in second %d", id, second)
				}
			}
			for _, id := range ids {
				entry := d.Lookup(Level1, id)
				assert.True(t, saysWithdrawn(entry.Raw()), "the bytes to flood for %s are no purge", id)
				assert.Equal(t, tc.want, entry.Sequence())
			}
		})
	}
}

// TestWrongPurgeIsAnsweredByTheRouterThatUsesTheID gives two routers one System ID. The
// first takes another one, hears nothing from the second for longer than the hold, and
// purges the LSP. The purge and the answer are then handed over as received LSPs.
//
// VALIDATES: the router that uses the ID refuses the purge, keeps its LSP, and
// originates it again above the purge (ISO/IEC 10589 clause 7.3.16.4 c). The first
// router stores that LSP and does not purge it again.
// PREVENTS: a hold that ends too early withdrawing a router for good.
func TestWrongPurgeIsAnsweredByTheRouterThatUsesTheID(t *testing.T) {
	clk := newFakeClock()
	shared := testSys(2)
	left, stays := New(clk.now), New(clk.now)
	leaving, staying := NewOriginator(left, clk.now), NewOriginator(stays, clk.now)
	id := ownFrag0(shared)
	staying.Originate(Level1, NodeInfo{SystemID: shared}, LevelState{})
	leaving.Originate(Level1, NodeInfo{SystemID: shared}, LevelState{})
	require.True(t, leaving.RaiseSequenceFloor(id, stays.Lookup(Level1, id).Sequence()))
	leaving.Originate(Level1, NodeInfo{SystemID: shared}, LevelState{})

	clk.advance(ZeroAgeLifetime + time.Second)
	require.Equal(t, []types.LSPID{id}, leaving.RenewWithdrawals(Level1, testSys(1), signedAlready))
	purge := left.Lookup(Level1, id)
	received, err := purge.Decode()
	require.NoError(t, err)
	res := stays.Receive(Level1, &received, purge.Raw(), true)
	require.True(t, res.OwnConflict)
	assert.False(t, stays.Lookup(Level1, id).IsPurged())
	require.True(t, staying.RaiseSequenceFloor(id, res.ConflictSequence))
	staying.Originate(Level1, NodeInfo{SystemID: shared}, LevelState{})

	answer := stays.Lookup(Level1, id)
	assert.Equal(t, purge.Sequence()+1, answer.Sequence())
	live, err := answer.Decode()
	require.NoError(t, err)
	assert.True(t, left.Receive(Level1, &live, answer.Raw(), false).Stored)
	assert.Empty(t, leaving.RenewWithdrawals(Level1, testSys(1), signedAlready))
	assert.False(t, left.Lookup(Level1, id).IsPurged())
}

// TestPurgeIsAboveTheHigherSequenceNumber purges an LSP whose stored sequence number
// and whose assigned one differ, in both directions and through both purge paths.
//
// VALIDATES: the purge is one above the higher of the two.
// PREVENTS: a purge that peers holding a newer LSP ignore.
func TestPurgeIsAboveTheHigherSequenceNumber(t *testing.T) {
	const stored, assigned types.SequenceNumber = 5, 9
	pseudo := types.NewLSPID(types.NewSourceID(testSys(2), 7), 0)
	purges := map[string]func(*Originator) []types.LSPID{
		"System ID changed": func(o *Originator) []types.LSPID {
			return o.RenewWithdrawals(Level1, testSys(1), signedAlready)
		},
		"pseudo-node given up": func(o *Originator) []types.LSPID {
			return o.PurgePseudonode(Level1, testSys(2), 7)
		},
	}
	states := map[string]struct {
		lastSeq types.SequenceNumber // zero: the originator holds no state for the ID
		want    types.SequenceNumber
	}{
		"assigned is higher":            {lastSeq: assigned, want: assigned + 1},
		"stored is higher":              {lastSeq: 2, want: stored + 1},
		"the sequence state was freed":  {want: stored + 1},
		"the last number is in use now": {lastSeq: types.MaxSequenceNumber, want: types.MaxSequenceNumber},
	}
	for purgeName, purge := range purges {
		for stateName, state := range states {
			t.Run(purgeName+", "+stateName, func(t *testing.T) {
				d := New(nil)
				o := NewOriginator(d, nil)
				lsp, raw := buildLSP(t, packet.PDUTypeL1LSP, pseudo, stored, 1000, nil)
				d.Insert(Level1, lsp, raw)
				if state.lastSeq != 0 {
					o.lastSeq[pseudo] = state.lastSeq
				}
				require.Equal(t, []types.LSPID{pseudo}, purge(o))
				entry := d.Lookup(Level1, pseudo)
				assert.True(t, entry.IsPurged())
				assert.Equal(t, state.want, entry.Sequence())
			})
		}
	}
}

// TestLSPThatArrivesWhileAPurgeIsSignedIsKept lets a newer LSP from another router
// arrive in the middle of RenewWithdrawals, while the purge is signed.
//
// VALIDATES: the received LSP stays stored, byte for byte, and no purge is reported.
// PREVENTS: a purge that overwrites an LSP read as this node's own a moment earlier.
func TestLSPThatArrivesWhileAPurgeIsSignedIsKept(t *testing.T) {
	d := New(nil)
	o := NewOriginator(d, nil)
	earlier := lspID(2, 0)
	o.Originate(Level1, NodeInfo{SystemID: testSys(2)}, LevelState{})
	newer, newerRaw := buildLSP(t, packet.PDUTypeL1LSP, earlier, 30, 1000, nil)
	arrived := false
	o.SetSigner(func(pdu []byte) []byte {
		if !arrived {
			arrived = true
			assert.True(t, d.Receive(Level1, newer, newerRaw, false).Stored)
		}
		return pdu
	})

	assert.Empty(t, o.RenewWithdrawals(Level1, testSys(1), signedAlready))
	require.True(t, arrived, "no purge was signed")
	entry := d.Lookup(Level1, earlier)
	require.NotNil(t, entry)
	assert.False(t, entry.IsPurged())
	assert.Equal(t, newerRaw, entry.Raw())
	assert.Empty(t, o.RenewWithdrawals(Level1, testSys(1), signedAlready), "the LSP is not this node's own any more")
}

// TestPurgedPseudonodeIsNotPurgedAgain gives up the same pseudo-node twice.
//
// VALIDATES: the second call writes nothing and reports nothing, so the purge keeps
// the sequence number that beats the live LSP.
// PREVENTS: a second purge at sequence number 1, which every peer ignores.
func TestPurgedPseudonodeIsNotPurgedAgain(t *testing.T) {
	d := New(nil)
	o := NewOriginator(d, nil)
	_, pseudo := earlierLSPs(t, d, o, testSys(1))
	require.Equal(t, []types.LSPID{pseudo}, o.PurgePseudonode(Level1, testSys(1), 7))
	purge := d.Lookup(Level1, pseudo)
	require.Equal(t, types.SequenceNumber(2), purge.Sequence())

	assert.Empty(t, o.PurgePseudonode(Level1, testSys(1), 7))
	assert.Same(t, purge, d.Lookup(Level1, pseudo))
}

// TestPseudonodeLive follows one pseudo-node from nothing to its purge.
//
// VALIDATES: the answer is true exactly while a fragment is stored and not purged, a
// refused purge included, and pseudonode 0, the router itself, is never one.
func TestPseudonodeLive(t *testing.T) {
	d := New(nil)
	o := NewOriginator(d, nil)
	sys := testSys(1)
	assert.False(t, o.PseudonodeLive(Level1, sys, 7), "nothing is stored")

	earlierLSPs(t, d, o, sys)
	assert.True(t, o.PseudonodeLive(Level1, sys, 7))
	assert.False(t, o.PseudonodeLive(Level2, sys, 7), "another level")
	assert.False(t, o.PseudonodeLive(Level1, sys, 0), "the router LSP is live, and it is no pseudo-node")

	o.SetSigner(refuseToSign)
	o.PurgePseudonode(Level1, sys, 7)
	assert.True(t, o.PseudonodeLive(Level1, sys, 7), "the purge could not be signed")

	o.SetSigner(nil)
	o.PurgePseudonode(Level1, sys, 7)
	assert.False(t, o.PseudonodeLive(Level1, sys, 7))
}
