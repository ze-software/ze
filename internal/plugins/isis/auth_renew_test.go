// Design: docs/architecture/isis/isis-10-auth.md -- purges signed again, and the ISH.
// Related: lsdb_wiring.go -- ageOnce, renewWithdrawals
// Related: ish_auth.go -- verifyISHFrame

package isis

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/plugins/isis/adjacency"
	"github.com/ze-software/ze/internal/plugins/isis/lsdb"
	"github.com/ze-software/ze/internal/plugins/isis/packet"
	"github.com/ze-software/ze/internal/plugins/isis/transport"
	"github.com/ze-software/ze/internal/plugins/isis/types"
)

// TestStoredPurgeIsSignedAgainAfterAKeyChange replaces the key after a pseudo-node was
// purged.
//
// VALIDATES: the stored purge is held, and the aging tick signs it with the new key at
// the same sequence number, so the flooder may send it.
// PREVENTS: a purge held for good, and a peer that keeps the pseudo-node.
func TestStoredPurgeIsSignedAgainAfterAKeyChange(t *testing.T) {
	eng, _ := idleEngine(t, oneChainConfig(t, windowedKey(1, firstSecret, "", "")))
	pnid := eng.allocatePseudonodeID("eth0", lsdb.Level1)
	id := ownLSPID(eng, pnid)
	eng.originatePseudonode(eng.circuitByName["eth0"], adjacency.Level1, lsdb.Level1, pnid)
	eng.purgeLocalPseudonode(lsdb.Level1, "eth0")
	entry := eng.lsdb.Lookup(lsdb.Level1, id)
	require.NotNil(t, entry)
	require.True(t, entry.IsPurged())
	require.False(t, holdsStored(t, eng, id))
	before := entry.Sequence()

	eng.setConfig(oneChainConfig(t, windowedKey(1, secondSecret, "", "")))
	require.True(t, holdsStored(t, eng, id), "a purge with the old signature may still go out")
	eng.ageOnce()

	entry = eng.lsdb.Lookup(lsdb.Level1, id)
	require.NotNil(t, entry)
	assert.True(t, entry.IsPurged())
	assert.Equal(t, before, entry.Sequence())
	assert.NoError(t, packet.VerifyPDU(entry.Raw(), []packet.Key{sha256Key(1, secondSecret)}))
	assert.False(t, holdsStored(t, eng, id))
}

// TestReelectTickSignsThePseudonodeAgain lets the re-election tick alone keep a
// pseudo-node LSP, and moves the clock from the first key into a time with no valid
// key, then into the second key. Members and role never change.
//
// VALIDATES: with no valid key the stored LSP stays as it is and is held. The first
// tick with the second key signs it again, once, and it may go out.
// PREVENTS: a tick that sees the same members and keeps the old signature until the
// next refresh, so peers that dropped the old key lose the LAN.
func TestReelectTickSignsThePseudonodeAgain(t *testing.T) {
	eng, clock := idleEngine(t, oneChainConfig(t,
		windowedKey(1, firstSecret, "", keyWindowRoll), windowedKey(2, secondSecret, keyWindowEnd, "")))
	id := ownLSPID(eng, eng.allocatePseudonodeID("eth0", lsdb.Level1))
	eng.reelectTick()
	eng.reelectTick()
	first := eng.lsdb.Lookup(lsdb.Level1, id)
	require.NotNil(t, first)
	require.NoError(t, packet.VerifyPDU(first.Raw(), []packet.Key{sha256Key(1, firstSecret)}))
	require.False(t, holdsStored(t, eng, id))
	before := first.Sequence()

	clock.set(t, keyWindowRoll, time.Hour)
	eng.reelectTick()
	blocked := eng.lsdb.Lookup(lsdb.Level1, id)
	require.NotNil(t, blocked)
	assert.Equal(t, before, blocked.Sequence())
	assert.True(t, holdsStored(t, eng, id), "an LSP with the old signature may still go out")

	clock.set(t, keyWindowEnd, time.Hour)
	require.True(t, holdsStored(t, eng, id))
	eng.reelectTick()
	eng.reelectTick()
	second := eng.lsdb.Lookup(lsdb.Level1, id)
	require.NotNil(t, second)
	assert.NoError(t, packet.VerifyPDU(second.Raw(), []packet.Key{sha256Key(2, secondSecret)}))
	assert.Equal(t, before+1, second.Sequence(), "want exactly one new LSP")
	assert.False(t, holdsStored(t, eng, id))
}

// TestSystemIDChangePurgesTheEarlierLSPs changes the System ID of an engine that
// stores its own LSP and a pseudo-node LSP.
//
// VALIDATES: the aging tick purges both under the earlier System ID, signed with the
// key in use, and keeps the LSP under the new one.
// PREVENTS: peers that keep a router and a LAN that no longer exist until they age out.
func TestSystemIDChangePurgesTheEarlierLSPs(t *testing.T) {
	cfg := oneChainConfig(t, windowedKey(1, firstSecret, "", ""))
	eng, _ := idleEngine(t, cfg)
	pnid := eng.allocatePseudonodeID("eth0", lsdb.Level1)
	earlier := []types.LSPID{ownLSPID(eng, 0), ownLSPID(eng, pnid)}
	eng.originate()
	eng.originatePseudonode(eng.circuitByName["eth0"], adjacency.Level1, lsdb.Level1, pnid)

	changed := cfg
	changed.SystemID = types.SystemID{0, 0, 0, 0, 0, 9}
	require.NotEqual(t, cfg.SystemID, changed.SystemID)
	eng.setConfig(changed)
	eng.originate()
	eng.ageOnce()

	for _, id := range earlier {
		entry := eng.lsdb.Lookup(lsdb.Level1, id)
		require.NotNil(t, entry)
		assert.True(t, entry.IsPurged(), "%s is still live", id)
		assert.NoError(t, packet.VerifyPDU(entry.Raw(), []packet.Key{sha256Key(1, firstSecret)}))
	}
	current := eng.lsdb.Lookup(lsdb.Level1, ownLSPID(eng, 0))
	require.NotNil(t, current)
	assert.False(t, current.IsPurged())
}

// TestISHNeedsAReceiveKeyOfTheCircuit receives an unsigned ISH on a circuit whose
// chain holds only an HMAC key.
//
// VALIDATES: the ISH is accepted while that key is valid for receiving, refused once
// it is not, and refused when the frame belongs to no circuit.
// PREVENTS: discovery that goes on while every Hello of the circuit is discarded.
func TestISHNeedsAReceiveKeyOfTheCircuit(t *testing.T) {
	eng, clock := idleEngine(t, oneChainConfig(t, windowedKey(1, firstSecret, "", keyWindowRoll)))
	ish := protocolPeerISH(t, "")
	assert.True(t, eng.verifyISHFrame(transport.RawFrame{IfIndex: 10, PDU: ish}))
	assert.False(t, eng.verifyISHFrame(transport.RawFrame{IfIndex: 11, PDU: ish}), "no circuit")
	clock.set(t, keyWindowRoll, time.Hour)
	assert.False(t, eng.verifyISHFrame(transport.RawFrame{IfIndex: 10, PDU: ish}), "no key valid for receiving")
}

// TestHelloWithNoCircuitIsRefused receives an unsigned Hello whose interface index
// belongs to no circuit.
//
// VALIDATES: it is refused, because no circuit means no chain to ask about.
func TestHelloWithNoCircuitIsRefused(t *testing.T) {
	eng, _ := idleEngine(t, oneChainConfig(t, windowedKey(1, firstSecret, "", "")))
	assert.False(t, eng.verifyFrame(transport.RawFrame{IfIndex: 11, PDU: authTestLANHello()}))
}

// TestDoctorReportsAChainTheCommitRefuses reads the finding from the config alone.
//
// VALIDATES: a window that ends before it starts is one error, with the fix of the
// commit, and no warning about the same chain beside it.
func TestDoctorReportsAChainTheCommitRefuses(t *testing.T) {
	now, err := time.Parse(time.RFC3339, keyWindowRoll)
	require.NoError(t, err)
	diags := checkKeyChains(oneChainConfig(t, windowedKey(4, firstSecret, keyWindowEnd, keyWindowStart)), now)
	require.Len(t, diags, 1)
	assert.Equal(t, codeNoUsableKey, diags[0].Code)
	assert.Equal(t, diagnostic.SeverityError, diags[0].Severity)
	assert.Contains(t, diags[0].Fix, "isis key-chains area key 4 send-lifetime end")
}
