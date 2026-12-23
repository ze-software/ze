// Design: docs/architecture/iface/management.md -- a PPPoE client that waits for the cleanup of its ended session
// Related: pppoe_pending.go -- the code under test
// Related: adoption_test.go -- windowRouter, which verifies, plans and applies each reload
// Related: engine_learned_test.go -- startEngine, which runs the workers of the component

package iface

import (
	"bytes"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	tx "github.com/ze-software/ze/internal/component/config/transaction"
)

const (
	pendingClient = `"ethernet":{"eth1":{}},"pppoe-client":{"wan0":{"source-interface":"eth1","authentication":{"username":"user","password":"pass"}}}`
	// pendingEarlier runs with wan0 in red, and pendingMade with wan0 in the default instance.
	pendingEarlier = `{"interface":{"backend":"test","dummy":{` + ruleDum0 + `},` + pendingClient + `}}`
	pendingMade    = `{"interface":{"backend":"test","dummy":{` + ruleDum0 + `,"dum5":{}},` + pendingClient + `}}`
)

// openedPendingWindow answers a router whose window took wan0 out of red. The end of its session
// leaves a cleanup that is pending.
func openedPendingWindow(t *testing.T) (*windowRouter, *PPPoEClient) {
	t.Helper()
	r := newCardRouter(t)
	r.networks = map[string]string{
		pendingEarlier: ruleInstance("red", "1001", "dum0", "wan0"),
		pendingMade:    ruleInstance("red", "1001", "dum0"),
	}
	require.NoError(t, r.reload(pendingEarlier, tx.ReloadApplies))
	require.NoError(t, r.window.Confirmed("alice", time.Hour, false, r.commit(pendingMade)))
	client := useSession(r, "wan0", instancePlace{})
	client.pendingCleanup = func() error { return ErrNativePPPPending }
	return r, client
}

// VALIDATES: a revert goes on without a PPPoE client whose ended session is not cleaned up. It
// warns with the name of the client and the command to type, and the client starts in its old
// instance once the cleanup is over.
// PREVENTS: a revert that fails because of one uplink, and an uplink that stays without a client.
//
// MUTATION: answer refusePendingSession from onPendingSession, and the revert fails. Drop the
// second reconcilePPPoEClients here, and the client is the old one: that call is what the worker
// makes.
func TestARevertGoesOnWithoutAPendingClient(t *testing.T) {
	r, client := openedPendingWindow(t)
	var out bytes.Buffer
	log := loggerPtr.Load()
	loggerPtr.Store(slog.New(slog.NewTextHandler(&out, nil)))
	t.Cleanup(func() { loggerPtr.Store(log) })

	require.NoError(t, r.window.Abort("alice"))
	r.wait(t)
	assert.Equal(t, "red", r.k.nameOf(r.k.ifaces["dum0"].masterIndex))
	assert.NotContains(t, r.k.ifaces, "dum5")
	assert.Same(t, client, r.sessions["wan0"], "it still waits")
	assert.True(t, client.stopped())
	assert.Equal(t, LinkStateDown, r.k.ifaces["wan0"].state)
	assert.Contains(t, out.String(), "the earlier config is back without this client")
	assert.Contains(t, out.String(), "name=wan0")
	assert.Contains(t, out.String(), pppoeCleanupDoctorCode)
	assert.Contains(t, out.String(), pppoeCleanupFix)

	previous := pppoeDialerVar
	SetPPPoEDialer(&timingDialer{})
	t.Cleanup(func() { pppoeDialerVar = previous })
	var mu sync.Mutex
	reconcilePPPoEClients(r.running, r.sessions, &mu, slog.Default(), nil)
	require.Same(t, client, r.sessions["wan0"], "no client starts before the cleanup is over")

	client.mu.Lock()
	client.pendingCleanup = func() error { return nil }
	client.mu.Unlock()
	reconcilePPPoEClients(r.running, r.sessions, &mu, slog.Default(), nil)
	started := r.sessions["wan0"]
	require.NotNil(t, started)
	t.Cleanup(func() { assert.NoError(t, started.Stop()) })
	require.NotSame(t, client, started)
	assert.Equal(t, "red", started.cfg.Instance)
	assert.Equal(t, uint32(1001), started.cfg.InstanceTable)
}

// VALIDATES: a commit of the operator that moves such a client is refused as before, in a window
// too.
// PREVENTS: the address of a session in another network instance after an ordinary commit.
//
// MUTATION: drop the test of comesBack from onPendingSession.
func TestACommitIsRefusedForAPendingClient(t *testing.T) {
	r, client := openedPendingWindow(t)
	require.Error(t, r.reload(pendingEarlier, tx.ReloadApplies))
	assert.Same(t, client, r.sessions["wan0"])
	assert.Equal(t, pendingMade, r.active)

	operator := &commitHold{record: adoptions.Load(), origin: tx.ReloadOrigin{Cause: tx.ReloadApplies, Trial: r.window.Trial()}}
	assertBondOperErr(t, operator.onPendingSession(slog.Default())("wan0", ErrNativePPPPending),
		"pppoe-client wan0 cannot change its network instance", pppoeCleanupFix)
}

// VALIDATES: the worker is woken at once for a stopped client, and then with a wait that doubles
// up to a minute. A client that runs wakes nobody.
// PREVENTS: a log that gets a line each second while a cleanup is pending.
//
// MUTATION: drop the test of retryAt from tick, and it wakes each second. Drop min, and the wait
// passes a minute.
func TestPPPoERetryWaitsLonger(t *testing.T) {
	now := time.Unix(1000, 0)
	retry := newPPPoERetry()
	retry.now = func() time.Time { return now }
	client := NewPPPoEClient(PPPoEClientConfig{Name: "wan0"}, nil, slog.Default())
	active := map[string]*PPPoEClient{"wan0": client}
	var mu sync.Mutex
	woken := func() bool {
		retry.tick(active, &mu)
		select {
		case <-retry.wake:
			return true
		default:
			return false
		}
	}
	require.False(t, woken(), "it runs")
	require.NoError(t, client.Stop())
	require.True(t, woken())
	for _, wait := range []int{5, 10, 20, 40, 60, 60} {
		now = now.Add(time.Duration(wait-1) * time.Second)
		require.False(t, woken(), "before %d seconds", wait)
		now = now.Add(time.Second)
		require.True(t, woken(), "after %d seconds", wait)
	}
	delete(active, "wan0")
	require.False(t, woken())
	active["wan0"] = client
	require.True(t, woken(), "another wait starts from nothing")
}

// VALIDATES: the workers of the component start a client again that a reload left stopped.
// PREVENTS: an uplink that waits for the next commit.
//
// MUTATION: drop sessions.tick or the case of sessions.wake from runEngine, and no client starts.
func TestEngineStartsAStoppedClientAgain(t *testing.T) {
	newDHCPClientRecorder(t)
	previous := pppoeDialerVar
	SetPPPoEDialer(&timingDialer{})
	t.Cleanup(func() { pppoeDialerVar = previous }) // It runs after the engine stopped.
	startEngine(t, newEngineKernel(t), &engineBus{recordingEventBus: newRecordingEventBus()}, `"ethernet":{"eth9":{}}`,
		`"pppoe-client":{"wan0":{"source-interface":"eth9","authentication":{"username":"user","password":"pass"}}}`)
	set := globalPPPoEClients.Load()
	require.NotNil(t, set)
	session := func() *PPPoEClient { return snapshotPPPoEClients(set.active, set.mu)["wan0"] }
	first := session()
	require.NotNil(t, first)
	require.NoError(t, first.Stop())
	require.Eventually(t, func() bool {
		now := session()
		return now != nil && now != first && !now.stopped()
	}, engineWait, enginePoll, "no client started")
}

// VALIDATES: when a config comes back while the cleanup of an ended PPPoE session is pending, the
// address of that session goes before its device is in the instance. One with a peer goes by both.
// PREVENTS: an address of one network instance in another one.
//
// MUTATION: drop the loop over endedSessions from readAddresses, and wan0 keeps the address. Call
// RemoveAddress in place of removeHeld, and the last assertion fails.
func TestTheAddressOfAPendingSessionDoesNotJoin(t *testing.T) {
	r, _ := openedPendingWindow(t)
	set := globalPPPoEClients.Swap(&pppoeClientSet{mu: &sync.Mutex{}, active: r.sessions})
	t.Cleanup(func() { globalPPPoEClients.Store(set) })
	r.k.addrs["wan0"] = []string{ruleSessionAddress}
	watch := r.k.watch
	r.k.watch = func() {
		watch()
		if r.k.nameOf(r.k.ifaces["wan0"].masterIndex) == "red" {
			assert.Empty(t, r.k.addrs["wan0"], "%v", r.k.log)
		}
	}
	require.NoError(t, r.window.Abort("alice"))
	r.wait(t)
	assert.Empty(t, r.k.addrs["wan0"], "%v", r.k.log)

	k := &peerKernel{ruleKernel: r.k}
	p := &instancePlacer{backend: k, state: &instanceState{links: map[string]*InterfaceInfo{"wan0": {
		Name: "wan0", Addresses: []AddrInfo{{Address: "100.64.0.9", PrefixLength: 32, Settings: "peer 100.64.0.1/32 noprefixroute"}},
	}}}}
	require.NoError(t, p.removeHeld("wan0", ruleSessionAddress))
	assert.Equal(t, []string{"wan0", ruleSessionAddress, "100.64.0.1/32"}, k.removed)
}

// peerKernel records the last address that is removed with its peer.
type peerKernel struct {
	*ruleKernel
	removed []string
}

func (k *peerKernel) RemoveAddressP2P(device, local, peer string) error {
	k.removed = []string{device, local, peer}
	return nil
}
