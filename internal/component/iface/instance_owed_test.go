package iface

import (
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	networkCard = `{"network":{"instance":{"red":{"table":"1001","interface":["eth3"]}}}}`
	networkVLAN = `{"network":{"instance":{"red":{"table":"1001","interface":["eth3.100"]}}}}`

	cardRoot = `{"interface":{"backend":"test","ethernet":{"eth3":{"unit":{"default":{"ipv6":{"address":"2001:db8::1/64"}}}}}}}`
	// cardWithVLANRoot has a VLAN unit, so the apply sets the card up before it makes the VLAN.
	cardWithVLANRoot = `{"interface":{"backend":"test","ethernet":{"eth3":{"unit":{"100":{"vlan-id":"100","ipv4":{"address":"10.0.0.1/24"}}}}}}}`
)

// owedRouter is a router whose config is applied, with the memberKeeper that watches it.
type owedRouter struct {
	*joiningKernel
	keeper   *memberKeeper
	running  atomic.Pointer[ifaceConfig]
	lock     sync.Mutex
	clock    time.Time
	followed int
}

// ListInterfaces reports the addresses as read, as the kernel backend does.
func (r *owedRouter) ListInterfaces() ([]InterfaceInfo, error) {
	infos, err := r.joiningKernel.ListInterfaces()
	for i := range infos {
		infos[i].AddressesRead = true
	}
	return infos, err
}

func (r *owedRouter) GetInterface(name string) (*InterfaceInfo, error) {
	info, err := r.joiningKernel.GetInterface(name)
	if err != nil {
		return nil, err
	}
	info.AddressesRead = true
	return info, nil
}

// newOwedRouter applies the config to a kernel with these links.
func newOwedRouter(t *testing.T, interfaces, network string, links ...fakeIface) *owedRouter {
	t.Helper()
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	t.Cleanup(func() { setResolverConfig(&ifaceConfig{}) })
	r := &owedRouter{joiningKernel: newJoiningKernel(t, links...), clock: time.Unix(1000, 0)}
	cfg := parsedConfig(t, interfaces, network)
	cfg.Backend = "kernel"
	r.running.Store(cfg)
	r.keeper = &memberKeeper{
		operations: &r.lock, running: &r.running, wake: make(chan struct{}, 1),
		kernel: func() (Backend, error) { return r, nil },
		follow: func(*ifaceConfig) { r.followed++ },
		now:    func() time.Time { return r.clock },
	}
	errs, deferred := applyConfigPass(cfg, nil, r)
	require.Empty(t, errs)
	require.False(t, deferred)
	r.log = nil
	return r
}

// plug makes the card eth3 appear, up in the default instance.
func (r *owedRouter) plug(index int) {
	r.ifaces["eth3"] = fakeIface{name: "eth3", linkType: zeTypeEthernet, index: index, state: LinkStateUp}
}

// second is what the interface list of one second does: it answers whether it woke the
// worker, and lets the worker run.
func (r *owedRouter) second(t *testing.T) bool {
	t.Helper()
	infos, err := r.ListInterfaces()
	require.NoError(t, err)
	r.keeper.tick(infos)
	return r.work()
}

// work runs the worker when it is awake.
func (r *owedRouter) work() bool {
	select {
	case <-r.keeper.wake:
		r.keeper.place()
		return true
	default:
		return false
	}
}

// VALIDATES: a card that comes after the commit is set down, joins its instance, and only
// then is up and has its address. The event and the list of each second both start that. It
// happens once for each device, and again for a card that comes back.
// PREVENTS: a member that waits for the next commit, or runs in the default instance first,
// and a worker that fights an operator who takes a member out by hand.
//
// MUTATION: drop lowerStray from placeArrivals, and "down eth3" is not there. Drop the
// comparison of the index in arrivals, and the member taken out by hand is put back. Drop
// the notify in created, or in tick, and that half of the test finds no worker awake.
func TestMemberWithoutDeviceIsOwed(t *testing.T) {
	r := newOwedRouter(t, cardRoot, networkCard)
	assert.False(t, r.second(t), "no device, so nothing to do")

	r.plug(30)
	r.keeper.created("eth3")
	require.True(t, r.work(), "the event wakes the worker")
	checkSequence(t, r.log, "down eth3", "join eth3 red", "up eth3", "address eth3 in red")
	assert.NotContains(t, r.log, "address eth3 in default")
	assert.Equal(t, 1, r.followed)

	r.log = nil
	assert.False(t, r.second(t), "the device is in its place")
	require.NoError(t, r.LeaveInstance("eth3"))
	assert.False(t, r.second(t), "an operator took it out")
	assert.Equal(t, LinkStateDown, r.ifaces["eth3"].state)

	delete(r.ifaces, "eth3")
	delete(r.addrs, "eth3")
	assert.False(t, r.second(t))
	r.log = nil
	r.plug(31)
	require.True(t, r.second(t), "the list finds the card that came back")
	checkSequence(t, r.log, "down eth3", "join eth3 red", "up eth3", "address eth3 in red")
	assert.Equal(t, 2, r.followed)
}

// VALIDATES: a VLAN over a card that comes later is made in its instance. One that somebody
// deletes by hand is not made again over the same card.
// PREVENTS: a member that stays away because only its parent appeared.
//
// MUTATION: skip a member with no device in arrivals, and no VLAN is made. Drop the
// comparison of the parent there, and the deleted VLAN comes back.
func TestOwedVLANComesWithItsCard(t *testing.T) {
	r := newOwedRouter(t, cardWithVLANRoot, networkVLAN)
	r.plug(30)
	r.keeper.created("eth3")
	require.True(t, r.work())
	require.Contains(t, r.ifaces, "eth3.100")
	assert.Equal(t, "red", r.instanceOf("eth3.100"))
	assert.Equal(t, "default", r.instanceOf("eth3"))
	assert.Contains(t, r.log, "address eth3.100 in red")

	assert.False(t, r.second(t))
	delete(r.ifaces, "eth3.100")
	assert.False(t, r.second(t))
}

// VALIDATES: from the first change of a reload to its completion, neither the worker nor the
// repair of addresses writes anything, also between two operations when the lock is free.
// PREVENTS: a member that joins by the old config in the middle of a commit or its undo.
//
// MUTATION: drop the test of reloads in hold, and the worker wakes while the reload is open.
func TestWorkerWaitsForReloadCompletion(t *testing.T) {
	for _, accepted := range []bool{true, false} {
		r := newOwedRouter(t, cardRoot, networkCard)
		r.keeper.reloads.open("tx-1")
		r.plug(30)
		assert.False(t, r.second(t))
		r.keeper.created("eth3")
		r.work()
		assert.Empty(t, r.log)

		r.keeper.reloads.complete("tx-1", accepted)
		require.True(t, r.second(t), "accepted %v", accepted)
		assert.Contains(t, r.log, "join eth3 red")

		delete(r.addrs, "eth3")
		r.log = nil
		r.keeper.reloads.open("tx-2")
		r.second(t)
		assert.Empty(t, r.log, "the repair waits too")
		r.keeper.reloads.complete("tx-2", accepted)
		r.second(t)
		assert.Equal(t, []string{"address eth3 in red"}, r.log)

		delete(r.addrs, "eth3")
		r.log = nil
		r.lock.Lock()
		r.second(t)
		r.lock.Unlock()
		assert.Empty(t, r.log, "an operation runs")
	}
}

// VALIDATES: each reload stays open until its own completion, an accepted one ends the older
// ones, and any completion ends a section reload.
// PREVENTS: a completion of an old reload that lets the worker into a newer one, and a lost
// completion that stops the worker for good.
//
// MUTATION: delete only the entry itself on an accepted completion, and "a" stays open.
func TestOpenReloads(t *testing.T) {
	var r openReloads
	r.open("a")
	r.open("a")
	r.open("b")
	r.complete("a", false)
	assert.True(t, r.any())
	r.complete("unknown", true)
	assert.True(t, r.any())
	r.open("c")
	r.complete("c", true)
	assert.False(t, r.any())

	r.open(sectionReload)
	assert.True(t, r.any())
	r.complete("d", false)
	assert.False(t, r.any())
}

// VALIDATES: a card that cannot join stays down with no address, is reported once a minute,
// and is tried again after a wait that doubles. A new device is tried at once.
// PREVENTS: a member that runs in the default instance after a failure, and a log line for
// each second.
//
// MUTATION: drop postpone, and the next second tries again.
func TestFailedPlacementWaits(t *testing.T) {
	r := newOwedRouter(t, cardRoot, networkCard)
	r.fail = func(_ int, write string) bool { return strings.HasPrefix(write, "join eth3") }
	r.plug(30)
	require.True(t, r.second(t))
	assert.Equal(t, LinkStateDown, r.ifaces["eth3"].state)
	assert.Empty(t, r.addrs["eth3"])
	assert.Zero(t, r.followed)
	raised := report.Errors(0)
	require.Len(t, raised, 1)
	assert.Equal(t, codeDoctorInstanceMember, raised[0].Code)
	assert.Equal(t, "eth3", raised[0].Subject)

	assert.False(t, r.second(t))
	r.clock = r.clock.Add(arrivalRetryMin)
	require.True(t, r.second(t))
	r.clock = r.clock.Add(arrivalRetryMin)
	assert.False(t, r.second(t), "the wait doubled")
	assert.Len(t, report.Errors(0), 1)

	r.fail = nil
	r.plug(31)
	require.True(t, r.second(t))
	assert.Equal(t, LinkStateUp, r.ifaces["eth3"].state)
	assert.Equal(t, "red", r.instanceOf("eth3"))
}

// VALIDATES: a member outside its instance gets no address, neither from the repair nor from
// the reconcile that a plugin starts.
// PREVENTS: an address of a named instance that answers in the default one.
//
// MUTATION: drop the test of stray in restoreStaticIPv6, and the repair adds the address.
// Drop it in reconcileOnReadyWithJournal, and the reconcile does.
func TestStrayMemberGetsNoAddress(t *testing.T) {
	r := newOwedRouter(t, cardRoot, networkCard, fakeIface{name: "eth3", linkType: zeTypeEthernet, index: 30, state: LinkStateUp})
	require.False(t, r.second(t))
	require.NoError(t, r.LeaveInstance("eth3"))
	delete(r.addrs, "eth3")
	r.log = nil

	assert.False(t, r.second(t))
	assert.Equal(t, []string{"down eth3"}, r.log, "it runs in no other instance")
	require.NoError(t, r.SetAdminUp("eth3"))
	r.log = nil

	cfg := r.running.Load()
	errs, deferred := reconcileOnReadyWithJournal(cfg, r, sdk.NewJournal(), cfg)
	require.Empty(t, errs)
	require.False(t, deferred)
	assert.Empty(t, r.log)

	require.NoError(t, r.JoinInstance("eth3", "red"))
	r.log = nil
	require.False(t, r.second(t))
	assert.Equal(t, []string{"address eth3 in red"}, r.log, "at home the repair works")
}

// VALIDATES: the repair writes nothing when the device changed its master after the list.
// PREVENTS: an address added to an interface that just left its instance.
//
// MUTATION: drop the comparison of MasterIndex in restoreIPv6Prefixes, and it writes once.
func TestStaticIPv6RestoreChecksTheMaster(t *testing.T) {
	cfg := &ifaceConfig{Backend: "kernel", Dummy: []ifaceEntry{{
		Name: "dum0", Units: []unitEntry{{IPv6: &ipv6Settings{Addresses: []string{"2001:db8::1/64"}}}},
	}}}
	sample := InterfaceInfo{Name: "dum0", Type: TypeDummy, Index: 4, AdminState: AdminStateUp, AddressesRead: true}
	b := &staticIPv6TestBackend{live: sample}
	b.live.MasterIndex = 9
	restoreStaticIPv6(cfg, b, []InterfaceInfo{sample})
	assert.Zero(t, b.adds)
	b.live.MasterIndex = 0
	restoreStaticIPv6(cfg, b, []InterfaceInfo{sample})
	assert.Equal(t, 1, b.adds)
}

// VALIDATES: a card that comes in the middle of an apply joins before the apply sets it up.
// PREVENTS: a moment up in the default instance that Ze causes.
//
// MUTATION: drop the call of cameSince in applyConfigPass, and "up eth3" comes first,
// because the VLAN over the card needs it up.
func TestCardThatComesDuringAnApply(t *testing.T) {
	r := &owedRouter{joiningKernel: newJoiningKernel(t)}
	r.fail = func(_ int, write string) bool {
		if strings.HasPrefix(write, "create red") {
			r.ifaces["eth3"] = fakeIface{name: "eth3", linkType: zeTypeEthernet, index: 30, state: LinkStateDown}
		}
		return false
	}
	errs, _ := applyConfigPass(parsedConfig(t, cardWithVLANRoot, networkCard), nil, r)
	require.Empty(t, errs)
	checkSequence(t, r.log, "join eth3 red", "up eth3")
	first := strings.Join(r.log, "\n")
	assert.Less(t, strings.Index(first, "join eth3 red"), strings.Index(first, "up eth3"))
}

// VALIDATES: with no named instance a new device wakes nobody, and the worker reads nothing.
// A PPPoE session is left to put its own device in the instance.
// PREVENTS: work on a router that uses no instance, and two writers for one session device.
//
// MUTATION: drop the test of hasInstances in place, and it lists the interfaces. Drop the
// test of isPPPoEClient in arrivals, and the session device is an arrival.
func TestKeeperLeavesOthersAlone(t *testing.T) {
	r := newOwedRouter(t, cardRoot, networkNone)
	r.plug(30)
	r.keeper.created("eth3")
	assert.False(t, r.work())
	reads := r.reads
	r.keeper.place()
	assert.Equal(t, reads, r.reads)
	assert.Empty(t, r.log)

	cfg := instancesConfig(t, instance("red", 1001, "ppp-wan"))
	cfg.PPPoEClient = []pppoeClientEntry{{Name: "ppp-wan"}}
	keeper := &memberKeeper{now: time.Now}
	assert.Empty(t, keeper.due(cfg, []InterfaceInfo{{Name: "ppp-wan", Index: 40, AdminState: AdminStateUp}}))
}

// VALIDATES: the event handler wakes the worker for each device that can be one of a member:
// by its name, by an os-name, by any MAC address, and as the parent of a VLAN.
// PREVENTS: a member that is found only by the list of the next second.
//
// MUTATION: drop the comparison of OSName in mayTake, and "wan0" is not taken. Drop the one of
// the dot, and "eth" is.
func TestMayTake(t *testing.T) {
	cfg := instancesConfig(t, instance("red", 1001, "uplink", "eth0.100"))
	cfg.Ethernet = append(cfg.Ethernet, ifaceEntry{Name: "uplink", OSName: "wan0"})
	for device, want := range map[string]bool{"uplink": true, "eth0": true, "eth0.100": true, "wan0": true, "eth": false, "dum0": false} {
		assert.Equal(t, want, cfg.mayTake(device), device)
	}
	cfg.Ethernet[1].MatchMAC = "02:00:00:00:00:01"
	assert.True(t, cfg.mayTake("anything"))
	var none *ifaceConfig
	assert.False(t, none.mayTake("eth0"))
}

// VALIDATES: a VLAN that the keeper sees for the first time, down in its instance over a card
// that is up, is set up. One that somebody sets down later stays down.
// PREVENTS: a VLAN that stays down because the apply that placed it ended before its last step.
//
// MUTATION: drop down from the test in placeArrivals, and it stays down. Call an arrival
// only a member that has no parent, and the worker is not awake.
func TestKeeperRaisesAVLANLeftDown(t *testing.T) {
	r := newOwedRouter(t, cardWithVLANRoot, networkVLAN)
	r.plug(30)
	require.True(t, r.second(t))
	require.NoError(t, r.SetAdminDown("eth3.100"))
	r.keeper.seen = nil // As in a process that has just started.
	require.True(t, r.second(t))
	assert.Equal(t, LinkStateUp, r.ifaces["eth3.100"].state)

	require.NoError(t, r.SetAdminDown("eth3.100"))
	assert.False(t, r.second(t))
	assert.Equal(t, LinkStateDown, r.ifaces["eth3.100"].state)
}

// VALIDATES: after a reload that was undone, the keeper puts a member back that is outside its
// instance, although it knows the device. It sets up no member that is in its instance.
// PREVENTS: a member that an undo could not put back, and that stays out until the next commit.
//
// MUTATION: drop undone from the test of the index in arrivals, and the member stays out.
// Drop inInstance from it, and the member that was set down is up.
func TestKeeperPutsAMemberBackAfterAnUndo(t *testing.T) {
	r := newOwedRouter(t, cardRoot, networkCard)
	r.plug(30)
	require.True(t, r.second(t))
	require.NoError(t, r.LeaveInstance("eth3"))
	r.keeper.completed("tx-1", true)
	assert.False(t, r.second(t), "an operator took it out")

	r.keeper.completed("tx-2", false)
	require.True(t, r.second(t))
	assert.Equal(t, "red", r.instanceOf("eth3"))
	assert.Equal(t, LinkStateUp, r.ifaces["eth3"].state)

	require.NoError(t, r.SetAdminDown("eth3"))
	r.keeper.completed("tx-3", false)
	assert.False(t, r.second(t))
	assert.Equal(t, LinkStateDown, r.ifaces["eth3"].state)
	require.NoError(t, r.LeaveInstance("eth3"))
	assert.False(t, r.second(t), "nothing was outside at the end of that reload")
}

// VALIDATES: a member that somebody takes out of its instance is set down in the next second,
// in the default instance and in that of somebody else, and is not put back. The operator is
// told once, with the command that puts it back. Once it is back, it goes up again. A list
// from before the member moved changes nothing.
// PREVENTS: a member that carries packets of its instance by the routes of another one until
// the next commit, and one that stays down after the operator did what Ze told him.
//
// MUTATION: drop lowerTaken from tick, and eth3 stays up. Drop taken from arrivals, and it
// stays down in red. Drop the comparison of MasterIndex in lowerTaken, and the old list sets
// it down in red.
func TestMemberTakenOutIsSetDown(t *testing.T) {
	r := newOwedRouter(t, cardRoot, networkCard)
	r.plug(30)
	require.True(t, r.second(t))
	r.addVRF("hand", 77, "", LinkStateUp)
	for _, put := range []func() error{
		func() error { return nil },
		func() error { return r.JoinInstance("eth3", "hand") },
	} {
		require.NoError(t, r.LeaveInstance("eth3"))
		require.NoError(t, put())
		old, err := r.ListInterfaces()
		require.NoError(t, err)
		r.log = nil
		assert.False(t, r.second(t))
		assert.False(t, r.second(t))
		assert.Equal(t, []string{"down eth3"}, r.log)
		assert.NotEqual(t, "red", r.instanceOf("eth3"))

		var told []report.Issue
		for _, issue := range report.Errors(0) {
			if issue.Code == codeDoctorInstanceMember {
				told = append(told, issue)
			}
		}
		require.Len(t, told, 1)
		assert.Equal(t, "ip link set dev eth3 master red", told[0].Fix)

		require.NoError(t, r.LeaveInstance("eth3"))
		require.NoError(t, r.JoinInstance("eth3", "red"))
		require.True(t, r.second(t), "it is back, and still down")
		assert.Equal(t, LinkStateUp, r.ifaces["eth3"].state)
		r.log = nil
		r.keeper.tick(old)
		assert.False(t, r.work())
		assert.Empty(t, r.log)
	}
}
