// Design: docs/architecture/isis/isis-10-auth.md -- a PDU that cannot be signed.
// Related: origination.go -- encodeAndSign
// Related: flooding.go -- signSNP, SetOwnLSPHold

package lsdb

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/plugins/isis/packet"
	"github.com/ze-software/ze/internal/plugins/isis/types"
)

func refuseToSign([]byte) []byte { return nil }

// TestLSPTheSignerRefusesIsNotStored originates and purges with a signer that
// refuses, then with one that signs.
//
// VALIDATES: a refusal stores nothing, reports nothing to flood and uses no
// sequence number, and the next call does the work.
// PREVENTS: an unsigned LSP in the database, and a purge lost for good.
func TestLSPTheSignerRefusesIsNotStored(t *testing.T) {
	d := New(nil)
	o := NewOriginator(d, nil)
	info := PseudonodeInfo{SystemID: testSys(1), PseudonodeID: 7, Members: pnMembers(1, 2)}
	node := NodeInfo{SystemID: testSys(1)}
	own := types.NewLSPID(types.NewSourceID(testSys(1), 0), 0)
	pseudo := types.NewLSPID(types.NewSourceID(testSys(1), 7), 0)

	o.SetSigner(refuseToSign)
	assert.Empty(t, o.Originate(Level1, node, LevelState{}).Originated)
	assert.Empty(t, o.OriginatePseudonode(Level1, info).Originated)
	assert.Nil(t, d.Lookup(Level1, own))
	assert.Nil(t, d.Lookup(Level1, pseudo))

	o.SetSigner(nil)
	assert.Equal(t, []types.LSPID{own}, o.Originate(Level1, node, LevelState{}).Originated)
	assert.Equal(t, []types.LSPID{pseudo}, o.OriginatePseudonode(Level1, info).Originated)
	assert.Equal(t, types.SequenceNumber(1), d.Lookup(Level1, own).Sequence())
	live := d.Lookup(Level1, pseudo).Sequence()

	o.SetSigner(refuseToSign)
	assert.Empty(t, o.PurgePseudonode(Level1, testSys(1), 7))
	assert.False(t, d.Lookup(Level1, pseudo).IsPurged())

	o.SetSigner(nil)
	assert.Equal(t, []types.LSPID{pseudo}, o.PurgePseudonode(Level1, testSys(1), 7))
	assert.True(t, d.Lookup(Level1, pseudo).IsPurged())
	assert.Equal(t, live+1, d.Lookup(Level1, pseudo).Sequence())
}

// TestWrapWaitsForItsPurgeToBeSigned reaches the last sequence number while the
// signer refuses.
//
// VALIDATES: the wrap and its suspension start only when the purge is stored.
// PREVENTS: an LSP ID suspended while peers still hold the live LSP.
func TestWrapWaitsForItsPurgeToBeSigned(t *testing.T) {
	d := New(nil)
	o := NewOriginator(d, nil)
	node := NodeInfo{SystemID: testSys(1)}
	own := types.NewLSPID(types.NewSourceID(testSys(1), 0), 0)
	o.Originate(Level1, node, LevelState{})
	require.True(t, o.RaiseSequenceFloor(own, types.MaxSequenceNumber))

	o.SetSigner(refuseToSign)
	assert.False(t, o.Originate(Level1, node, LevelState{}).Wrapped)
	o.SetSigner(nil)
	assert.True(t, o.Originate(Level1, node, LevelState{}).Wrapped)
	assert.True(t, d.Lookup(Level1, own).IsPurged())
}

// TestSNPTheSignerRefusesIsNotSent sends a CSNP for an empty and a filled database,
// and a PSNP.
//
// VALIDATES: no SNP goes out while the signer refuses.
func TestSNPTheSignerRefusesIsNotSent(t *testing.T) {
	d := New(nil)
	tx := &recordingTx{}
	f := NewFlooder(d, tx.tx, nil)
	f.SetSigner(refuseToSign)
	c := p2pCircuit("eth0", 1)

	f.SendCSNP(c, Level1, ownSrc())
	id := types.NewLSPID(types.NewSourceID(testSys(2), 0), 0)
	lsp, raw := buildLSP(t, packet.PDUTypeL1LSP, id, 1, 1000, nil)
	require.True(t, f.ReceiveLSP(c.ID, true, lsp, raw).Stored)
	f.SendCSNP(c, Level1, ownSrc())
	f.SendPSNP(c, Level1, ownSrc())
	assert.Zero(t, tx.count())

	f.SetSigner(nil)
	f.SendCSNP(c, Level1, ownSrc())
	assert.Equal(t, 1, tx.count())
}

// TestRenewWithdrawalsPurgesWhatPeersMustForget stores a purge, a live LSP under the
// System ID in use, one under an earlier System ID, and a neighbor's LSP.
//
// VALIDATES: a purge the caller refuses is written again at the same sequence number,
// the LSP under the earlier System ID is purged at the next one, the other two are
// left alone, and a second call that accepts the bytes writes nothing.
func TestRenewWithdrawalsPurgesWhatPeersMustForget(t *testing.T) {
	d := New(nil)
	o := NewOriginator(d, nil)
	f := NewFlooder(d, (&recordingTx{}).tx, nil)
	f.SetSystemID(testSys(1))
	lsp, raw := buildLSP(t, packet.PDUTypeL1LSP, lspID(3, 0), 5, 1000, nil)
	require.True(t, f.ReceiveLSP(1, true, lsp, raw).Stored)

	current := types.NewLSPID(types.NewSourceID(testSys(1), 0), 0)
	earlier := types.NewLSPID(types.NewSourceID(testSys(2), 0), 0)
	pseudo := types.NewLSPID(types.NewSourceID(testSys(1), 7), 0)
	o.Originate(Level1, NodeInfo{SystemID: testSys(1)}, LevelState{})
	o.Originate(Level1, NodeInfo{SystemID: testSys(2)}, LevelState{})
	o.OriginatePseudonode(Level1, PseudonodeInfo{SystemID: testSys(1), PseudonodeID: 7, Members: pnMembers(1, 2)})
	require.NotEmpty(t, o.PurgePseudonode(Level1, testSys(1), 7))
	purgeSeq := d.Lookup(Level1, pseudo).Sequence()
	earlierSeq := d.Lookup(Level1, earlier).Sequence()

	refuse := func([]byte) bool { return false }
	assert.ElementsMatch(t, []types.LSPID{pseudo, earlier}, o.RenewWithdrawals(Level1, testSys(1), refuse))
	assert.Equal(t, purgeSeq, d.Lookup(Level1, pseudo).Sequence())
	assert.True(t, d.Lookup(Level1, earlier).IsPurged())
	assert.Equal(t, earlierSeq+1, d.Lookup(Level1, earlier).Sequence())
	assert.False(t, d.Lookup(Level1, current).IsPurged())
	assert.False(t, d.Lookup(Level1, lspID(3, 0)).IsPurged())

	accept := func([]byte) bool { return true }
	assert.Empty(t, o.RenewWithdrawals(Level1, testSys(1), accept))
}

// TestHeldOwnLSPKeepsItsFloodObligation holds the own LSP for two flood ticks.
//
// VALIDATES: a held own LSP is not sent and keeps SRM, a neighbor's LSP is sent all
// the while, and the own LSP goes out when the hold ends.
func TestHeldOwnLSPKeepsItsFloodObligation(t *testing.T) {
	d := New(nil)
	tx := &recordingTx{}
	c := p2pCircuit("eth0", 1)
	f := NewFlooder(d, tx.tx, staticCircuits(c))
	f.SetSystemID(testSys(1))
	own := types.NewLSPID(types.NewSourceID(testSys(1), 0), 0)
	foreign := types.NewLSPID(types.NewSourceID(testSys(2), 0), 0)
	ownLSP, ownRaw := buildLSP(t, packet.PDUTypeL1LSP, own, 1, 1000, nil)
	d.Insert(Level1, ownLSP, ownRaw)
	foreignLSP, foreignRaw := buildLSP(t, packet.PDUTypeL1LSP, foreign, 1, 1000, nil)
	require.True(t, f.ReceiveLSP(c.ID, true, foreignLSP, foreignRaw).Stored)
	d.SetSRM(Level1, own, c.ID)
	d.SetSRM(Level1, foreign, c.ID)
	held := true
	f.SetOwnLSPHold(func(_ Level, raw []byte) bool {
		assert.Equal(t, ownRaw, raw, "the hold is asked about the own LSP, by the bytes that would go out")
		return held
	})
	f.FloodTick()
	f.FloodTick()
	assert.Equal(t, 2, tx.count(), "only the neighbor's LSP goes out")
	assert.True(t, d.SRM(Level1, own, c.ID))

	held = false
	tx.reset()
	f.FloodTick()
	assert.Equal(t, 2, tx.count())
}
