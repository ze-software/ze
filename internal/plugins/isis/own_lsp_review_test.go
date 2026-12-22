// Design: docs/architecture/isis/isis-10-auth.md -- the hold answer, and the purges a System ID change owes.
// Related: auth_memory.go -- ownAuthMemory
// Related: lsdb_wiring.go -- holdOwnLSP, finishWithdrawals, refloodPurge
// Related: dis_wiring.go -- purgeLocalPseudonode

package isis

import (
	"bytes"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/plugins/isis/adjacency"
	"github.com/ze-software/ze/internal/plugins/isis/lsdb"
	"github.com/ze-software/ze/internal/plugins/isis/transport"
	"github.com/ze-software/ze/internal/plugins/isis/types"
)

// TestHoldAnswerIsRememberedAndNeverStale asks holdOwnLSP about one stored LSP again
// and again while the level gets another secret, key ID or algorithm, each one alone, a
// timed rollover, no valid key, or no chain, and gets its first key back each time.
//
// VALIDATES: a repeated question allocates nothing, which a decode or a digest does, and
// the first question after each of these changes gets the new answer.
// PREVENTS: a digest for every own LSP on every flood tick, and an LSP that goes out
// under an answer given for another key.
func TestHoldAnswerIsRememberedAndNeverStale(t *testing.T) {
	first := windowedKey(1, firstSecret, "", keyWindowRoll)
	second := windowedKey(2, secondSecret, keyWindowRoll, "")
	otherAlgorithm := first
	otherAlgorithm.Algorithm = "hmac-sha-512"
	eng, clock := idleEngine(t, oneChainConfig(t, first, second))
	eng.originate()
	id := ownLSPID(eng, 0)
	stored := eng.lsdb.Lookup(lsdb.Level1, id)
	require.NotNil(t, stored)
	raw := stored.Raw()

	require.False(t, eng.holdOwnLSP(lsdb.Level1, raw))
	assert.Zero(t, testing.AllocsPerRun(100, func() { eng.holdOwnLSP(lsdb.Level1, raw) }))

	restore := func() {
		clock.set(t, keyWindowStart, time.Hour)
		eng.setConfig(oneChainConfig(t, first, second))
	}
	for name, change := range map[string]func(){
		"another secret":    func() { eng.setConfig(oneChainConfig(t, windowedKey(1, secondSecret, "", keyWindowRoll), second)) },
		"another key ID":    func() { eng.setConfig(oneChainConfig(t, windowedKey(3, firstSecret, "", keyWindowRoll), second)) },
		"another algorithm": func() { eng.setConfig(oneChainConfig(t, otherAlgorithm, second)) },
		"timed rollover":    func() { clock.set(t, keyWindowRoll, time.Hour) },
		"no valid key":      func() { eng.setConfig(oneChainConfig(t, windowedKey(1, firstSecret, "", keyWindowStart))) },
		"no key chain now":  func() { eng.setConfig(openChainConfig(t)) },
	} {
		change()
		assert.True(t, eng.holdOwnLSP(lsdb.Level1, raw), "%s: an LSP with the old signature may still go out", name)
		assert.True(t, eng.holdOwnLSP(lsdb.Level1, raw), "%s: the second answer differs", name)
		restore()
		assert.False(t, eng.holdOwnLSP(lsdb.Level1, raw), "%s: the LSP stays held after the key is back", name)
	}
	assert.Same(t, stored, eng.lsdb.Lookup(lsdb.Level1, id), "the LSP was replaced, so the answers prove nothing")
}

// TestHoldDoesNoWorkWithoutAKeyChain asks holdOwnLSP about the own LSP of a node that
// never had a key chain.
//
// VALIDATES: the LSP is not held, the question allocates nothing, and no answer is
// remembered.
func TestHoldDoesNoWorkWithoutAKeyChain(t *testing.T) {
	eng, _ := idleEngine(t, openChainConfig(t))
	eng.originate()
	entry := eng.lsdb.Lookup(lsdb.Level1, ownLSPID(eng, 0))
	require.NotNil(t, entry)
	raw := entry.Raw()
	assert.False(t, eng.holdOwnLSP(lsdb.Level1, raw))
	assert.Zero(t, testing.AllocsPerRun(100, func() { eng.holdOwnLSP(lsdb.Level1, raw) }))
	for level := range eng.ownAuth.levels {
		assert.Empty(t, eng.ownAuth.levels[level].answers)
	}
}

// TestRememberedAnswersAreBounded asks about more LSPs than the memory holds.
//
// VALIDATES: the memory never holds more than its bound, and still answers.
func TestRememberedAnswersAreBounded(t *testing.T) {
	var memory ownAuthMemory
	unsigned := authTestLSP(levelOne)
	for range maxRememberedLSPs + 1 {
		require.True(t, memory.signed(levelOne, pduSigner{state: signingOff}, bytes.Clone(unsigned)))
		require.LessOrEqual(t, len(memory.levels[levelOne].answers), maxRememberedLSPs)
	}
}

// TestSecondPseudonodePurgeOwesNothing gives up the same pseudo-node twice.
//
// VALIDATES: the second call keeps the stored purge as it is and records no purge that
// is still to send.
// PREVENTS: an aging tick that writes the purge again every second, with a sequence
// number that peers ignore.
func TestSecondPseudonodePurgeOwesNothing(t *testing.T) {
	eng, _ := idleEngine(t, oneChainConfig(t, windowedKey(1, firstSecret, "", "")))
	pnid := eng.allocatePseudonodeID("eth0", lsdb.Level1)
	eng.originatePseudonode(eng.circuitByName["eth0"], adjacency.Level1, lsdb.Level1, pnid)
	id := ownLSPID(eng, pnid)
	live := eng.lsdb.Lookup(lsdb.Level1, id)
	require.NotNil(t, live)
	eng.purgeLocalPseudonode(lsdb.Level1, "eth0")
	purge := eng.lsdb.Lookup(lsdb.Level1, id)
	require.True(t, purge.IsPurged())
	require.Equal(t, live.Sequence()+1, purge.Sequence())

	eng.purgeLocalPseudonode(lsdb.Level1, "eth0")
	assert.Same(t, purge, eng.lsdb.Lookup(lsdb.Level1, id))
	assert.Empty(t, eng.pnPurgeOwed)
}

// systemIDConfig is a node with one LAN circuit and the given last System ID octet.
func systemIDConfig(last string) string {
	return `{"isis":{"net":"49.0001.0000.0000.00` + last + `.00","level":"l1","interfaces":{"interface":{` +
		`"eth0":{"level":"l1","hello-interval":"3600"}}}}}`
}

// originateRouterAndLAN stores the router LSP and the pseudo-node LSP of eth0, and
// returns their IDs.
func originateRouterAndLAN(t *testing.T, eng *engine) []types.LSPID {
	t.Helper()
	eng.originate()
	pnid := eng.allocatePseudonodeID("eth0", lsdb.Level1)
	eng.electMu.Lock()
	eng.originatePseudonode(protocolLiveCircuit(t, eng, "eth0"), adjacency.Level1, lsdb.Level1, pnid)
	eng.electMu.Unlock()
	ids := []types.LSPID{ownLSPID(eng, 0), ownLSPID(eng, pnid)}
	for _, id := range ids {
		require.NotNil(t, eng.lsdb.Lookup(lsdb.Level1, id))
	}
	return ids
}

// TestReconcileFloodsThePurgesOfTheEarlierSystemID commits a new System ID on an open
// circuit, which replaces the circuit. It then clears the flood flags of a purge that
// is already stored, as closing a circuit does when the aging tick wrote the purge
// meanwhile, and reconciles again.
//
// VALIDATES: the reconcile itself purges the router LSP and the pseudo-node LSP, and
// each is to be flooded on the new circuit, also when the purge was written earlier.
// PREVENTS: a purge that no peer ever gets, so peers keep the old router.
func TestReconcileFloodsThePurgesOfTheEarlierSystemID(t *testing.T) {
	eng, _ := protocolEngine(t, systemIDConfig("01"))
	earlier := originateRouterAndLAN(t, eng)
	cid := eng.circuitIDFor("eth0")

	require.NoError(t, reconcileTo(t, eng, systemIDConfig("09")).err)
	for _, id := range earlier {
		entry := eng.lsdb.Lookup(lsdb.Level1, id)
		require.NotNil(t, entry)
		assert.True(t, entry.IsPurged(), "%s is still live", id)
		assert.True(t, eng.lsdb.SRM(lsdb.Level1, id, cid), "%s is not flooded", id)
	}
	current := eng.lsdb.Lookup(lsdb.Level1, ownLSPID(eng, 0))
	require.NotNil(t, current)
	assert.False(t, current.IsPurged())

	eng.lsdb.ClearCircuit(cid)
	require.NoError(t, reconcileTo(t, eng, systemIDConfig("09")).err)
	for _, id := range earlier {
		assert.True(t, eng.lsdb.SRM(lsdb.Level1, id, cid), "%s lost its flood", id)
	}
}

// TestFailedReconcileDoesNotWithdrawTheRouter commits a new System ID while the circuit
// cannot be opened again, then restores the previous config as the installer does. No
// aging or election loop runs, so each purge comes from a reconcile.
//
// VALIDATES: the router LSP of the previous System ID stays live through both, and the
// second reconcile purges the one the refused System ID originated and floods it.
// PREVENTS: a refused commit that withdraws this router from its peers, and one that
// leaves them a router that never ran.
func TestFailedReconcileDoesNotWithdrawTheRouter(t *testing.T) {
	backend := &isisRuntimeFailBackend{}
	eng := newEngine(transport.New(backend))
	eng.runtimeOnce.Do(func() {})
	t.Cleanup(eng.shutdown)
	require.NoError(t, reconcileTo(t, eng, systemIDConfig("01")).err)
	kept := ownLSPID(eng, 0)
	require.NotNil(t, eng.lsdb.Lookup(lsdb.Level1, kept))

	backend.failNext(1)
	require.Error(t, reconcileTo(t, eng, systemIDConfig("09")).err)
	refused := ownLSPID(eng, 0)
	require.NotEqual(t, kept, refused)
	require.NotNil(t, eng.lsdb.Lookup(lsdb.Level1, refused))
	assert.False(t, eng.lsdb.Lookup(lsdb.Level1, kept).IsPurged(), "the failed reconcile purged the running router")

	require.NoError(t, reconcileTo(t, eng, systemIDConfig("01")).err)
	assert.False(t, eng.lsdb.Lookup(lsdb.Level1, kept).IsPurged())
	assert.True(t, eng.lsdb.Lookup(lsdb.Level1, refused).IsPurged(), "the refused System ID is still live")
	assert.True(t, eng.lsdb.SRM(lsdb.Level1, refused, eng.circuitIDFor("eth0")), "its purge is not flooded")
}

// TestReconcileLeavesAClaimedSystemIDToItsRouter lets another router claim both LSPs
// before this node takes a new System ID.
//
// VALIDATES: neither LSP is purged or flooded by the reconcile, nor flooded when it
// ages out here, while an LSP nobody claimed is flooded then.
// PREVENTS: the repair of a duplicate System ID withdrawing the router that kept it.
func TestReconcileLeavesAClaimedSystemIDToItsRouter(t *testing.T) {
	eng, _ := protocolEngine(t, systemIDConfig("01"))
	claimed := originateRouterAndLAN(t, eng)
	for _, id := range claimed {
		require.True(t, eng.originator.RaiseSequenceFloor(id, 4096))
	}
	cid := eng.circuitIDFor("eth0")

	require.NoError(t, reconcileTo(t, eng, systemIDConfig("09")).err)
	eng.lsdb.ClearCircuit(cid)
	current := ownLSPID(eng, 0)
	for _, id := range append([]types.LSPID{current}, claimed...) {
		entry := eng.lsdb.Lookup(lsdb.Level1, id)
		require.NotNil(t, entry)
		assert.False(t, entry.IsPurged(), "%s was purged", id)
		eng.refloodPurge(lsdb.Level1, lsdb.PurgeEvent{LSPID: id.String(), Own: true})
	}
	assert.True(t, eng.lsdb.SRM(lsdb.Level1, current, cid))
	for _, id := range claimed {
		assert.False(t, eng.lsdb.SRM(lsdb.Level1, id, cid), "%s is flooded", id)
	}

	eng.finishWithdrawals()
	for _, id := range claimed {
		assert.False(t, eng.lsdb.SRM(lsdb.Level1, id, cid), "%s is flooded", id)
	}
}
