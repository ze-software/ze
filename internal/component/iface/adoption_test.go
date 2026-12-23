// Design: docs/architecture/config/apply-ordering.md -- a config that comes back releases what was adopted
// Related: adoption.go -- the code under test
// Related: adopted_test.go -- the same objects, when the commit itself is refused

package iface

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/confirm"
	tx "github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// otherAddress is on eth0 before the commit, and no config names it.
const otherAddress = "203.0.113.5/24"

var (
	errOtherPluginRefuses = errors.New("another plugin refuses")
	errZeStopped          = errors.New("Ze stopped")
)

// windowRouter is a router whose commits go through the confirm code of the daemon, and whose
// reloads go through the plan and the operations of the interface plugin.
type windowRouter struct {
	k       *ruleKernel
	window  *confirm.Window
	active  string
	running *ifaceConfig
	// refuse makes the next reload fail after its last operation, as another plugin does.
	refuse bool
	// refuseAt makes the next reload fail at the first operation of this type, and stopAt stops Ze
	// after it: then nothing is undone.
	refuseAt, stopAt tx.ConfigOperationType
	// standsDown makes that stop an orderly one: it says that the reload is not accepted, and
	// undoes nothing all the same.
	standsDown bool
	// networks has the `network` section that goes with a config, for one that has any.
	networks map[string]string
	// ended has the answer of each reload that the window started to bring a config back.
	ended chan error
	// live makes each reload use the loaded backend, and sessions are the PPPoE clients that run.
	live     bool
	sessions map[string]*PPPoEClient
	// endLost makes the end of the window an event that never comes, as when Ze stops before it.
	endLost bool
}

func (r *windowRouter) Save(confirm.Pending) error { return nil }

// Clear tells the component of the end, as the recorder of the daemon does.
func (r *windowRouter) Clear() error {
	if !r.endLost {
		windowEnded(r.window.Trial())
		dropEndedWindow()
	}
	return nil
}

func (r *windowRouter) bringBack(rollback []byte) error {
	err := r.reload(string(rollback), tx.ReloadReverts)
	r.ended <- err
	return err
}

// newWindowRouter answers a router that runs noInterfaces on a kernel with links.
func newWindowRouter(t *testing.T, addrs map[string][]string, links ...fakeIface) *windowRouter {
	t.Helper()
	k := newRuleKernel(t, links...)
	for device, held := range addrs {
		k.addrs[device] = held
	}
	useAsRunning(t, k, nil)
	record, ended := adoptions.Swap(nil), endedTrial.Swap(0) // The windows of each router count from 1.
	windowStored.Store(false)
	routesForLease.drop()
	t.Cleanup(func() {
		adoptions.Store(record)
		endedTrial.Store(ended)
		routesForLease.drop()
		windowStored.Store(false)
		setResolverConfig(&ifaceConfig{})
	})
	r := &windowRouter{k: k, active: noInterfaces, running: parsedConfig(t, noInterfaces, networkNone), ended: make(chan error, 8)}
	require.Empty(t, applyAndPublish(r.running, nil, k))
	k.log = nil
	r.window = confirm.NewWindow(r.bringBack, r)
	t.Cleanup(r.window.Stop)
	return r
}

// newHeldRouter answers a router with eth0 and dum0, which Ze did not make.
func newHeldRouter(t *testing.T) *windowRouter {
	t.Helper()
	return newWindowRouter(t,
		map[string][]string{"eth0": {managementAddress, otherAddress}, "dum0": {"10.0.0.1/24"}},
		fakeIface{name: "eth0", linkType: zeTypeEthernet, index: 2, state: LinkStateUp},
		fakeIface{name: "dum0", linkType: TypeDummy, index: 3, state: LinkStateUp})
}

func (r *windowRouter) networkOf(config string) string {
	if network, found := r.networks[config]; found {
		return network
	}
	return networkNone
}

// verified answers the config of candidate after its verify.
func (r *windowRouter) verified(candidate string) (*ifaceConfig, error) {
	next, err := parseResolvedIfaceSections([]sdk.ConfigSection{
		{Root: configRootInterface, Data: candidate},
		{Root: networkinstance.ConfigRoot, Data: r.networkOf(candidate)},
	})
	if err != nil {
		return nil, err
	}
	return next, next.readHeld(r.running)
}

// applySection applies the running config again as OnConfigApply does, which gets no origin. A
// commit that changes only `policy` does it.
func (r *windowRouter) applySection() error {
	next, err := r.verified(r.active)
	if err != nil {
		return err
	}
	run := &commitRun{k: r.k, running: r.running, candidate: next, journals: map[string]*sdk.Journal{}}
	if _, err := run.configure(tx.ReloadOrigin{Cause: originUnknown}); err != nil {
		return err
	}
	run.holds.end("tx-instance", true, r.k)
	r.running = next
	return nil
}

// reload brings the router to candidate, with the operations in the order of the planner. It
// reads the number of the window as the hub does. It runs on the worker of the window too, so it
// returns each error.
func (r *windowRouter) reload(candidate string, cause tx.ReloadCause) error {
	next, err := r.verified(candidate)
	if err != nil {
		return err
	}
	request := (&instanceChange{active: r.active, candidate: candidate, from: r.networkOf(r.active), to: r.networkOf(candidate)}).request()
	request.Diff.Changed = `{"interface":{}}`
	request.Origin = tx.ReloadOrigin{Cause: cause, Trial: r.window.Trial()}
	planned, err := decomposeIfaceOperations(r.k.t.Context(), request)
	if err != nil {
		return err
	}
	graph, err := tx.BuildOperationGraph(planned, tx.ConstraintRules())
	if err != nil {
		return err
	}
	ops, err := tx.TopologicalSort(graph)
	if err != nil {
		return err
	}
	for i := range ops {
		if err := verifyPendingOperation(&ops[i], next, r.running); err != nil {
			return err
		}
	}
	run := &commitRun{k: r.k, running: r.running, candidate: next, journals: map[string]*sdk.Journal{}, live: r.live, sessions: r.sessions}
	first := func(kind tx.ConfigOperationType) int {
		return slices.IndexFunc(ops, func(op tx.ConfigOperation) bool { return op.Type == kind })
	}
	if at := first(r.stopAt); at >= 0 {
		r.stopAt = ""
		run.applyAll(ops[:at+1])
		if r.standsDown {
			run.holds.cutOff(otherOperations{journals: run.journals, txID: "tx-instance"}, false)
			run.holds.end("tx-instance", false, r.k)
		}
		return errZeStopped
	}
	if at := first(r.refuseAt); at >= 0 {
		r.refuseAt = ""
		return errors.Join(append(run.undo(run.applyAll(ops[:at])), errOtherPluginRefuses)...)
	}
	done := run.applyAll(ops)
	if len(done) != len(ops) {
		return fmt.Errorf("%d of %d operations are applied: %v", len(done), len(ops), r.k.log)
	}
	if r.refuse {
		r.refuse = false
		return errors.Join(append(run.undo(done), errOtherPluginRefuses)...)
	}
	r.active, r.running = candidate, next
	run.holds.end("tx-instance", true, run.backend())
	return nil
}

func (r *windowRouter) commit(candidate string) confirm.Commit {
	return confirm.Commit{
		Snapshot: func() ([]byte, error) { return []byte(r.active), nil },
		Apply:    func() error { return r.reload(candidate, tx.ReloadApplies) },
	}
}

func (r *windowRouter) wait(t *testing.T) {
	t.Helper()
	select {
	case err := <-r.ended:
		require.NoError(t, err)
	case <-time.After(10 * time.Second):
		t.Fatal("the window did not bring the config back")
	}
	_, err := r.window.Timeouts() // The worker answers once the reload is over.
	require.NoError(t, err)
}

// assertAsFound asserts that eth0 and dum0 are as newHeldRouter made them, that no write ever
// took the address of the operator or dum0 away, and that what the commits made is gone.
func (r *windowRouter) assertAsFound(t *testing.T) {
	t.Helper()
	assert.ElementsMatch(t, []string{managementAddress, otherAddress}, r.k.addrs["eth0"])
	assert.Equal(t, []string{"10.0.0.1/24"}, r.k.addrs["dum0"])
	assert.Contains(t, r.k.ifaces, "dum0")
	assert.NotContains(t, r.k.ifaces, "dum1", "the commit made it")
	assert.NotContains(t, r.k.log, unaddressEth0)
	assert.NotContains(t, r.k.log, "unaddress dum0 10.0.0.1/24")
	assert.Contains(t, r.k.log, "unaddress eth0 198.51.100.1/24", "the commit added it")
}

// VALIDATES: at the deadline of a confirmed commit, and on an abort, the devices and addresses
// that were there before the commit stay, with no moment of absence. What it made goes.
// PREVENTS: the operator losing the router at the moment `commit confirmed` has to save it.
//
// MUTATION: without sparesAddress in decomposeIfaceOperations the log has the removal of
// 192.0.2.10/24. Without setSpared in applyFor dum0 is gone. Without release eth0 lacks
// 203.0.113.5/24. Without setOrigin all three are so.
func TestConfigThatComesBackLeavesWhatTheCommitTookOver(t *testing.T) {
	t.Run("deadline", func(t *testing.T) {
		r := newHeldRouter(t)
		require.NoError(t, r.window.Confirmed("alice", 50*time.Millisecond, false, r.commit(heldCard)))
		r.wait(t)
		r.assertAsFound(t)
	})
	t.Run("abort", func(t *testing.T) {
		r := newHeldRouter(t)
		require.NoError(t, r.window.Confirmed("alice", time.Hour, false, r.commit(heldCard)))
		require.Contains(t, r.k.ifaces, "dum1")
		require.NoError(t, r.window.Abort("alice"))
		r.wait(t)
		r.assertAsFound(t)
	})
}

// VALIDATES: two commits of one window release what both took over, and what the first one made
// does not count as found by the second.
// PREVENTS: a second `commit confirmed` with force that forgets the address the first adopted,
// and one that leaves the dummy interface of the first behind.
//
// MUTATION: set since to next.adopts for each commit in after, and 203.0.113.5/24 does not come
// back and dum1 stays. Without with, dum2 of the second commit is gone.
func TestSecondCommitOfAWindowAddsToWhatIsReleased(t *testing.T) {
	r := newHeldRouter(t)
	second := strings.Replace(heldCard, `"dum1":{`, `"dum2":{},"dum1":{`, 1)
	r.k.ifaces["dum2"] = fakeIface{name: "dum2", linkType: TypeDummy, index: 9, state: LinkStateUp}

	require.NoError(t, r.window.Confirmed("alice", time.Hour, false, r.commit(heldCard)))
	require.NoError(t, r.window.Confirmed("alice", time.Hour, true, r.commit(second)))
	require.NoError(t, r.window.Abort("alice"))
	r.wait(t)

	r.assertAsFound(t)
	assert.Contains(t, r.k.ifaces, "dum2")
}

// VALIDATES: a commit of the window that changes no interface, and so reaches this component as a
// section apply, keeps the record of the window.
// PREVENTS: `commit confirmed` for a card and then one for a policy, after which the deadline
// removes the management address.
//
// MUTATION: drop the test of originUnknown from after, and 192.0.2.10/24 is removed. The use of
// originUnknown in OnConfigApply (register.go) is not run here.
func TestSectionApplyInAWindowKeepsItsRecord(t *testing.T) {
	r := newHeldRouter(t)
	require.NoError(t, r.window.Confirmed("alice", time.Hour, false, r.commit(heldCard)))
	require.NoError(t, r.window.Confirmed("alice", time.Hour, true, confirm.Commit{
		Snapshot: func() ([]byte, error) { return []byte(r.active), nil },
		Apply:    r.applySection,
	}))
	require.NoError(t, r.window.Abort("alice"))
	r.wait(t)
	r.assertAsFound(t)
}

// VALIDATES: a VRF device that somebody made by hand, and that an instance of the commit took
// over, is his again when the earlier config comes back: no mark, no default route of Ze, and
// each interface that was in it, one that no config names included.
// PREVENTS: the management card in the default instance after the deadline, with its VRF device
// deleted.
//
// MUTATION: drop sparesInstance from plan, and mgmt is deleted. Drop it from leaves, and eth0
// leaves mgmt. Drop isForeignInstance from enter, and eth9 is not back. Drop keepsInstance from
// decomposeIfaceOperations, and 192.0.2.10/24 is removed.
func TestAdoptedInstanceIsGivenBack(t *testing.T) {
	const strangerAddress = "198.18.0.9/24"
	r := newWindowRouter(t,
		map[string][]string{"eth0": {managementAddress}, "eth9": {strangerAddress}},
		fakeIface{name: "eth0", linkType: zeTypeEthernet, index: 2, masterIndex: 101, state: LinkStateUp},
		fakeIface{name: "eth9", linkType: zeTypeEthernet, index: 9, masterIndex: 101, state: LinkStateUp})
	r.k.addVRF("mgmt", 1001, "", LinkStateUp)
	require.Equal(t, 101, r.k.ifaces["mgmt"].index)
	candidate := strings.Replace(heldCard, `"dummy":{"dum0"`, `"dummy":{"dum7"`, 1)
	r.networks = map[string]string{candidate: ruleInstance("mgmt", "1001", "eth0")}

	require.NoError(t, r.window.Confirmed("alice", time.Hour, false, r.commit(candidate)))
	require.Equal(t, instanceAlias, r.k.ifaces["mgmt"].alias)
	require.NoError(t, r.window.Abort("alice"))
	r.wait(t)

	require.Contains(t, r.k.ifaces, "mgmt", "%v", r.k.log)
	assert.Empty(t, r.k.ifaces["mgmt"].alias)
	assert.Equal(t, LinkStateUp, r.k.ifaces["mgmt"].state)
	assert.Empty(t, r.k.defaults)
	assert.Equal(t, 101, r.k.ifaces["eth0"].masterIndex)
	assert.Equal(t, 101, r.k.ifaces["eth9"].masterIndex)
	assert.Equal(t, LinkStateUp, r.k.ifaces["eth9"].state)
	assert.Equal(t, []string{managementAddress}, r.k.addrs["eth0"])
	assert.Equal(t, []string{strangerAddress}, r.k.addrs["eth9"])
	assert.NotContains(t, r.k.log, "leave eth0")
	assert.NotContains(t, r.k.log, unaddressEth0)
}

// VALIDATES: an address goes back only to a device that is in the instance where it was held.
// PREVENTS: an address of red in the default instance, after a rejoin that failed.
//
// MUTATION: drop inPlace from missing.
func TestAnAddressStaysOutOfAnotherInstance(t *testing.T) {
	held := heldInterfaces{
		"red":  {kind: linkTypeVRF, owner: networkinstance.InstanceListKey},
		"eth0": {master: "red", addrs: []string{managementAddress}, learned: map[string]bool{}},
	}
	a := &adoption{held: held}
	assert.Equal(t, []string{managementAddress}, a.missing(heldInterfaces{"red": held["red"], "eth0": {master: "red"}}, "eth0"))
	assert.Empty(t, a.missing(heldInterfaces{"red": held["red"], "eth0": {}}, "eth0"))
}

// VALIDATES: the reload that restores the config after a rejected commit whose plugin process
// was replaced leaves what that commit took over. The window it was in still has its record.
// PREVENTS: the same loss of the management address on the way that has no journal.
//
// MUTATION: drop the case ReloadRejected from released, and 192.0.2.10/24 is removed. Drop it
// from after, and the abort at the end removes it.
func TestRestoreOfARejectedCommitLeavesWhatItTookOver(t *testing.T) {
	r := newHeldRouter(t)
	require.NoError(t, r.reload(heldCard, tx.ReloadApplies))
	require.NoError(t, r.reload(noInterfaces, tx.ReloadRejected))
	r.assertAsFound(t)

	require.NoError(t, r.window.Confirmed("alice", time.Hour, false, r.commit(heldCard)))
	require.NoError(t, r.reload(strings.Replace(heldCard, `"dum1":{`, `"dum3":{},"dum1":{`, 1), tx.ReloadApplies))
	require.NoError(t, r.reload(heldCard, tx.ReloadRejected))
	require.NotContains(t, r.k.ifaces, "dum3")
	require.NoError(t, r.window.Abort("alice"))
	r.wait(t)
	r.assertAsFound(t)
}

// VALIDATES: a config that could not come back, because another plugin refused it, comes back
// at the next attempt and still releases what the window took over.
// PREVENTS: a retry of the deadline that cuts the operator off.
//
// MUTATION: drop the Store of record from takeBack in applyFor, and the abort removes
// 192.0.2.10/24. commitRun.configure calls takeBack as OnConfigApply and the operation of
// register.go do, and those two are not run here.
func TestARefusedRevertStillReleasesAtTheNextAttempt(t *testing.T) {
	r := newHeldRouter(t)
	require.NoError(t, r.window.Confirmed("alice", time.Hour, false, r.commit(heldCard)))

	r.refuse = true
	require.ErrorIs(t, r.reload(noInterfaces, tx.ReloadReverts), errOtherPluginRefuses)
	require.Contains(t, r.k.ifaces, "dum1", "the config of the commit runs again")
	require.NoError(t, r.window.Abort("alice"))
	r.wait(t)

	assert.ElementsMatch(t, []string{managementAddress, otherAddress}, r.k.addrs["eth0"])
	assert.Contains(t, r.k.ifaces, "dum0")
	assert.NotContains(t, r.k.ifaces, "dum1")
	assert.NotContains(t, r.k.log, unaddressEth0)
}

// VALIDATES: a config that the operator chose removes what it does not name, also just after
// the adoption, in the window or after it was accepted.
// PREVENTS: a `delete` of the address that leaves it on the device.
//
// MUTATION: answer r.last for ReloadApplies in released, and each case fails. Compare no trial
// in released, and "a later window" fails.
func TestAConfigTheOperatorChoseRemovesWhatWasTakenOver(t *testing.T) {
	assertRemoved := func(t *testing.T, r *windowRouter) {
		t.Helper()
		assert.Contains(t, r.k.log, unaddressEth0)
		assert.NotContains(t, r.k.addrs["eth0"], managementAddress)
		assert.NotContains(t, r.k.ifaces, "dum0")
	}
	t.Run("right after the commit", func(t *testing.T) {
		r := newHeldRouter(t)
		require.NoError(t, r.reload(heldCard, tx.ReloadApplies))
		require.NoError(t, r.reload(noInterfaces, tx.ReloadApplies))
		assertRemoved(t, r)
	})
	t.Run("in the window", func(t *testing.T) {
		r := newHeldRouter(t)
		require.NoError(t, r.window.Confirmed("alice", time.Hour, false, r.commit(heldCard)))
		require.NoError(t, r.window.Confirmed("alice", time.Hour, true, r.commit(noInterfaces)))
		assertRemoved(t, r)
	})
	t.Run("after the window", func(t *testing.T) {
		r := newHeldRouter(t)
		require.NoError(t, r.window.Confirmed("alice", time.Hour, false, r.commit(heldCard)))
		require.NoError(t, r.window.Accept("alice"))
		require.NoError(t, r.reload(noInterfaces, tx.ReloadApplies))
		assertRemoved(t, r)
	})
	t.Run("a later window", func(t *testing.T) {
		r := newHeldRouter(t)
		require.NoError(t, r.window.Confirmed("alice", time.Hour, false, r.commit(heldCard)))
		require.NoError(t, r.window.Accept("alice"))
		// The commit of this window changes no interface, so the record is of the one before.
		require.NoError(t, r.window.Confirmed("alice", time.Hour, false, confirm.Commit{
			Snapshot: func() ([]byte, error) { return []byte(noInterfaces), nil },
			Apply:    func() error { return nil },
		}))
		require.NoError(t, r.window.Abort("alice"))
		r.wait(t)
		assertRemoved(t, r)
	})
}

// VALIDATES: a port that was in a bridge or a bond stays in it when the config comes back.
// PREVENTS: the network card taken out of the bridge the operator reaches the router through.
//
// MUTATION: without setSpared in applyFor the log has the release of eth1.
func TestConfigThatComesBackLeavesThePorts(t *testing.T) {
	for _, tc := range []struct{ kind, holder, released string }{
		{TypeBridge, "br0", "unport eth1"},
		{TypeBond, "bond0", "release eth1"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			r := newWindowRouter(t, map[string][]string{tc.holder: {managementAddress}},
				fakeIface{name: "eth1", linkType: zeTypeEthernet, index: 2, masterIndex: 5, state: LinkStateUp},
				fakeIface{name: tc.holder, linkType: tc.kind, index: 5, state: LinkStateUp})
			candidate := `{"interface":{"backend":"test","ethernet":{"eth1":{}},"` + tc.kind + `":{"` + tc.holder +
				`":{"member":["eth1"],"unit":{"default":{"ipv4":{"address":"192.0.2.10/24"}}}}}}}`

			require.NoError(t, r.window.Confirmed("alice", time.Hour, false, r.commit(candidate)))
			require.NoError(t, r.window.Abort("alice"))
			r.wait(t)

			assert.Equal(t, 5, r.k.ifaces["eth1"].masterIndex, "%v", r.k.log)
			assert.Equal(t, []string{managementAddress}, r.k.addrs[tc.holder])
			assert.NotContains(t, r.k.log, tc.released)
			assert.NotContains(t, r.k.log, "unaddress "+tc.holder+" "+managementAddress)
		})
	}
}

// macBeforeWindow is the MAC address of eth1 before the commit of revertedLinkSettings.
const macBeforeWindow = "02:00:00:00:00:11"

// revertedLinkSettings answers eth1 after a confirmed commit that sets its MAC address, its MTU
// and its admin state, and an abort. It had macBeforeWindow and the MTU 1500, and was down.
func revertedLinkSettings(t *testing.T) fakeIface {
	t.Helper()
	const macCommit = "02:00:00:00:00:99"
	r := newWindowRouter(t, nil, fakeIface{
		name: "eth1", linkType: zeTypeEthernet, index: 2, mac: macBeforeWindow, permMAC: "02:00:00:00:00:01", mtu: 1500, state: LinkStateDown,
	})
	candidate := `{"interface":{"backend":"test","ethernet":{"eth1":{"mtu":"1400","mac":{"address":"` + macCommit + `"}}}}}`

	require.NoError(t, r.window.Confirmed("alice", time.Hour, false, r.commit(candidate)))
	require.Equal(t, macCommit, r.k.ifaces["eth1"].mac)
	require.Equal(t, 1400, r.k.ifaces["eth1"].mtu)
	require.Equal(t, LinkStateUp, r.k.ifaces["eth1"].state)
	require.NoError(t, r.window.Abort("alice"))
	r.wait(t)
	return r.k.ifaces["eth1"]
}

// VALIDATES: a device gets the MAC address and the admin state it had before the commit when
// the config comes back, also with no state store.
// PREVENTS: a network card that keeps the settings of a commit that nobody accepted.
//
// MUTATION: without release in applyFor eth1 keeps the MAC address and is up.
func TestConfigThatComesBackGivesTheLinkSettingsBack(t *testing.T) {
	link := revertedLinkSettings(t)
	assert.Equal(t, macBeforeWindow, link.mac)
	assert.Equal(t, LinkStateDown, link.state)
}

// VALIDATES: a device gets the MTU it had before the commit when the config comes back. Ze keeps
// that MTU in the state store, so the test has one.
// PREVENTS: a network card that keeps the MTU of a commit that nobody accepted.
//
// MUTATION: without restoreRemovedMTUs in applyConfigPass eth1 keeps 1400.
func TestConfigThatComesBackGivesTheMTUBack(t *testing.T) {
	setupMACTestStore(t, "boot-1")
	link := revertedLinkSettings(t)
	assert.Equal(t, 1500, link.mtu)
	assert.Equal(t, macBeforeWindow, link.mac)
	assert.Equal(t, LinkStateDown, link.state)
}

// VALIDATES: an address that somebody added between two commits of a window is released, and
// one that the first commit added is not.
// PREVENTS: the address of the first commit staying for good, because the second one found it.
//
// MUTATION: drop the test of a.added from with, and 198.51.100.1/24 is held. Drop the append,
// and 203.0.113.9/24 is not.
func TestAdoptionOfTwoCommitsKeepsWhatWasFound(t *testing.T) {
	first := &adoption{
		held:  heldInterfaces{"eth0": {addrs: []string{managementAddress}, learned: map[string]bool{}}},
		added: map[string][]string{"eth0": {managementAddress, "198.51.100.1/24"}},
		named: map[string]bool{"eth0": true, "dum1": true}, applied: map[string]bool{},
	}
	second := &adoption{held: heldInterfaces{
		"eth0": {addrs: []string{managementAddress, "198.51.100.1/24", "203.0.113.9/24"}, learned: map[string]bool{}},
		"dum1": {kind: TypeDummy},
		"dum2": {kind: TypeDummy},
	}}

	both := first.with(second)

	assert.Equal(t, []string{managementAddress, "203.0.113.9/24"}, both.held["eth0"].addrs)
	assert.False(t, both.sparesDevice("dum1"), "the first commit made it")
	assert.True(t, both.sparesDevice("dum2"))
	assert.Equal(t, []string{managementAddress}, first.held["eth0"].addrs, "the record of the first commit is unchanged")
}

// VALIDATES: the operation carries the reason and the window from the plan to the apply.
// PREVENTS: a number that is lost, so that a revert releases nothing.
//
// MUTATION: drop Params.Value from setOrigin, or the parse from originOf.
func TestOriginTravelsInTheConfigureOperation(t *testing.T) {
	for _, want := range []tx.ReloadOrigin{{}, {Cause: tx.ReloadReverts, Trial: 7}, {Cause: tx.ReloadRejected}} {
		op := ifaceConfigureOperation(nil)
		setOrigin(&op, want)
		got, err := originOf(&op)
		require.NoError(t, err)
		assert.Equal(t, want, got)
	}
	op := ifaceConfigureOperation(nil)
	op.Params.Value = "seven"
	_, err := originOf(&op)
	require.Error(t, err)
}
