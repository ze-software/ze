// Design: docs/architecture/config/apply-ordering.md -- what an interface did not get back, and a lease that goes back
// Related: given_back.go -- the code under test

package iface

import (
	"errors"
	"maps"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/networkinstance"
)

// leaseKernel keeps the lifetimes that an address gets.
type leaseKernel struct {
	*fakeBackend
	valid, preferred map[string]int
}

func (k *leaseKernel) ReplaceAddressWithLifetime(device, cidr string, valid, preferred int) error {
	k.valid[device+" "+cidr], k.preferred[device+" "+cidr] = valid, preferred
	return nil
}

func newLeaseKernel() *leaseKernel {
	return &leaseKernel{
		fakeBackend: &fakeBackend{ifaces: map[string]fakeIface{}, addrs: map[string][]string{}},
		valid:       map[string]int{}, preferred: map[string]int{},
	}
}

// VALIDATES: only an IPv4 address that ends, and that Ze did not lease, counts as a lease of the
// DHCP client of the system. Its end is a time, not a number of seconds.
// PREVENTS: Ze writing an address back that its own DHCP client asks for again.
//
// MUTATION: drop one of the three tests from systemLeases.
func TestSystemLeasesAreThoseOfTheSystem(t *testing.T) {
	info := &InterfaceInfo{Name: "eth0", Addresses: []AddrInfo{
		{Address: "192.0.2.10", PrefixLength: 24, Origin: "dynamic", ValidLifetime: 600, PreferredLifetime: 300},
		{Address: "192.0.2.11", PrefixLength: 24, Origin: "dynamic"},
		{Address: "192.0.2.12", PrefixLength: 24, Origin: "dynamic", ValidLifetime: 600},
		{Address: "192.0.2.13", PrefixLength: 24, Origin: "static", ValidLifetime: 600},
	}}
	got := systemLeases(info, map[string]bool{"192.0.2.12/24": true}, time.Unix(1000, 0))
	assert.Equal(t, map[string]heldLease{"192.0.2.10/24": {Valid: 1600, Preferred: 1300}}, got)
}

// VALIDATES: a lease goes back to a device that the commits moved to another instance, with the
// time that is left. It does not go back to a device that stayed, nor when it is over, nor while
// the device is still in the other instance.
// PREVENTS: a router that loses the address of its management card for good after a commit that
// put the card in an instance, and an address that the DHCP client gave up on purpose.
//
// MUTATION: drop lostLeases from returnAddresses. Drop the test of moved from it. Drop the test
// of the end from heldLease.giveBack. Use AddAddress for a lease.
func TestALeaseComesBackAfterAMove(t *testing.T) {
	now := time.Now().Unix()
	held := heldInterfaces{
		"red": {kind: linkTypeVRF},
		"eth0": {
			addrs: []string{managementAddress}, learned: map[string]bool{managementAddress: true},
			leases: map[string]heldLease{managementAddress: {Valid: now + 600, Preferred: now + 300}},
		},
	}
	record := func(moved bool) *adoption {
		return &adoption{held: held, added: map[string][]string{"eth0": nil}, moved: map[string]bool{"eth0": moved}}
	}
	back := heldInterfaces{"red": held["red"], "eth0": {}}

	k := newLeaseKernel()
	require.Empty(t, record(true).returnAddresses(back, k))
	assert.InDelta(t, 600, k.valid["eth0 "+managementAddress], 30)
	assert.InDelta(t, 300, k.preferred["eth0 "+managementAddress], 30)
	assert.Empty(t, k.addrs["eth0"], "it is no address without an end")

	k = newLeaseKernel()
	require.Empty(t, record(false).returnAddresses(back, k))
	require.Empty(t, record(true).returnAddresses(heldInterfaces{"red": held["red"], "eth0": {master: "red"}}, k))
	held["eth0"].leases[managementAddress] = heldLease{Valid: now - 1, Preferred: now - 1}
	require.Empty(t, record(true).returnAddresses(back, k))
	assert.Empty(t, k.valid)
}

// VALIDATES: a device that is gone, or that is in another instance, is named with what it did not
// get back. One that is in place, one that had nothing, and the addresses of a PPPoE session are not.
// PREVENTS: an interface that lost its addresses with no line in the log.
//
// MUTATION: drop displaced from giveBack, or one of its tests.
func TestADeviceThatIsNotInItsPlaceIsNamed(t *testing.T) {
	had := heldInterface{addrs: []string{managementAddress}, learned: map[string]bool{}}
	routed := had
	routed.routes = []HeldRoute{{Text: operatorRoute}}
	a := &adoption{
		held:  heldInterfaces{"red": {kind: linkTypeVRF}, "eth0": routed, "eth1": had, "eth2": had, "eth3": {}, "ppp0": had},
		added: map[string][]string{"eth0": nil, "eth1": nil, "eth2": nil, "eth3": nil, "ppp0": nil},
	}
	running := &ifaceConfig{PPPoEClient: []pppoeClientEntry{{Name: "ppp0"}}}
	errs := a.displaced(running, heldInterfaces{"red": a.held["red"], "eth1": {master: "red"}, "eth2": {}})
	require.Len(t, errs, 2)
	gone, known := errors.AsType[*notGivenBack](errs[0])
	require.True(t, known)
	assert.Equal(t, "eth0", gone.device)
	assert.Equal(t, managementAddress+", "+operatorRoute, gone.value)
	require.ErrorIs(t, gone, errDeviceGone)
	moved, known := errors.AsType[*notGivenBack](errs[1])
	require.True(t, known)
	assert.Equal(t, "ip link set dev eth1 nomaster", moved.fix)
	require.ErrorIs(t, moved, errDeviceElsewhere)
}

// VALIDATES: a device that is not back in its instance is not set up and stays loose. One that is
// back is, also when giveBack itself put it in the bridge or the instance of somebody else.
// PREVENTS: a VLAN that runs in the default instance after an undo that could not put it back.
//
// MUTATION: drop the test of home from heldLink.giveBack, or entered from home.
func TestOnlyADeviceInItsPlaceIsSetUp(t *testing.T) {
	held := heldInterfaces{
		"red": {kind: linkTypeVRF, owner: networkinstance.InstanceListKey}, "blue": {kind: linkTypeVRF}, "br0": {kind: TypeBridge},
	}
	for name, tc := range map[string]struct {
		master, now string
		up          bool
	}{
		"out of an instance of Ze":           {master: "red"},
		"still in an instance of Ze":         {master: "red", now: "red", up: true},
		"in an instance and not the default": {now: "red"},
		"back in one of somebody else":       {master: "blue", up: true},
		"back in a bridge from an instance":  {master: "br0", now: "red", up: true},
	} {
		t.Run(name, func(t *testing.T) {
			k := newInstanceKernel(t,
				fakeIface{name: "red", linkType: linkTypeVRF, index: 7, state: LinkStateUp},
				fakeIface{name: "blue", linkType: linkTypeVRF, index: 8, state: LinkStateUp},
				fakeIface{name: "br0", linkType: TypeBridge, index: 9, state: LinkStateUp},
				fakeIface{name: "eth0", linkType: linkTypeDevice, index: 2, state: LinkStateUp},
				fakeIface{name: "cust7", linkType: linkTypeVLAN, index: 3, parentIndex: 2, state: LinkStateDown, loose: true})
			k.tables["red"], k.tables["blue"] = 1001, 1002
			vlan := k.ifaces["cust7"]
			vlan.masterIndex = k.ifaces[tc.now].index
			k.ifaces["cust7"] = vlan

			before, now := maps.Clone(held), maps.Clone(held)
			before["cust7"] = heldInterface{kind: linkTypeVLAN, master: tc.master, admin: AdminStateUp}
			now["cust7"] = heldInterface{kind: linkTypeVLAN, master: tc.now, admin: AdminStateDown, loose: true}
			link := heldLink{b: k, held: before, now: now}
			require.NoError(t, link.giveBack("cust7"))
			assert.Equal(t, tc.up, k.ifaces["cust7"].state == LinkStateUp, "%v", k.log)
			assert.Equal(t, !tc.up, k.ifaces["cust7"].loose, "%v", k.log)
		})
	}
}

// VALIDATES: an address that is back without its label, its scope or noprefixroute is named with
// the command that gives them back. One that never went away is not.
// PREVENTS: an address that is not what it was, with no line in the log.
//
// MUTATION: drop bareAddresses from giveBack, or settings from heldIn.
func TestAnAddressWithoutItsSettingsIsNamed(t *testing.T) {
	held := heldIn([]InterfaceInfo{{Name: "eth0", Addresses: []AddrInfo{
		{Address: "192.0.2.10", PrefixLength: 24, Settings: "noprefixroute"}, {Address: "203.0.113.5", PrefixLength: 24},
	}}})
	a := &adoption{held: held, added: map[string][]string{"eth0": nil}}
	require.Empty(t, a.bareAddresses(held))
	errs := a.bareAddresses(heldInterfaces{"eth0": {addrs: []string{managementAddress, otherAddress}}})
	require.Len(t, errs, 1)
	bare, known := errors.AsType[*notGivenBack](errs[0])
	require.True(t, known)
	assert.Equal(t, "ip address del 192.0.2.10/24 dev eth0 && ip address add 192.0.2.10/24 dev eth0 noprefixroute", bare.fix)
}

// VALIDATES: a commit that puts a device in an instance counts as a move of it, and one that
// leaves it does not.
// PREVENTS: the lease of a moved card that nobody gives back.
//
// MUTATION: drop the loop over layout.places from adoptionOf.
func TestAdoptionKnowsWhichDevicesMoved(t *testing.T) {
	k := newInstanceKernel(t, fakeIface{name: "eth0", linkType: zeTypeEthernet, index: 2, state: LinkStateUp})
	infos, err := k.ListInterfaces()
	require.NoError(t, err)
	moves := parsedConfig(t, managedCard, ruleInstance("red", "1001", "eth0"))
	assert.True(t, adoptionOf(moves, heldIn(infos), infos).moved["eth0"])
	stays := parsedConfig(t, managedCard, networkNone)
	assert.False(t, adoptionOf(stays, heldIn(infos), infos).moved["eth0"])
}

// VALIDATES: a route that the kernel refuses is answered with its interface, the route and the
// command that adds it, for each family.
// PREVENTS: a warning that leaves the operator to guess which route is gone.
//
// MUTATION: drop the test of IPv6 from HeldRoute.command.
func TestARouteThatIsNotBackNamesTheCommand(t *testing.T) {
	k := newInstanceKernel(t, fakeIface{name: "eth0", linkType: zeTypeEthernet, index: 2, state: LinkStateDown})
	k.routes = map[string][]string{}
	for _, tc := range []struct {
		route HeldRoute
		want  string
	}{
		{HeldRoute{Text: operatorRoute}, "ip route add " + operatorRoute},
		{HeldRoute{Text: "default via 2001:db8::1", IPv6: true}, "ip -6 route add default via 2001:db8::1"},
	} {
		tc.route.Message = []byte("eth0|" + tc.route.Text)
		held := heldInterfaces{"eth0": {routes: []HeldRoute{tc.route}}}
		errs := held.returnRoutes(heldInterfaces{"eth0": {}}, k)
		require.Len(t, errs, 1)
		lost, known := errors.AsType[*notGivenBack](errs[0])
		require.True(t, known)
		assert.Equal(t, "eth0", lost.device)
		assert.Equal(t, tc.route.Text, lost.value)
		assert.Equal(t, tc.want, lost.fix)
	}
}

// VALIDATES: a device that was in a master which Ze does not use, such as a team, is named with the
// command that puts it back. One in a VRF device of Ze is not: the placement does it.
// PREVENTS: a refused commit that leaves a device outside its team with no word.
//
// MUTATION: answer no error at the end of enter.
func TestADeviceOfAnotherMasterIsNamed(t *testing.T) {
	k := newRuleKernel(t, fakeIface{name: "team0", linkType: "team", index: 5}, fakeIface{name: "eth1", linkType: linkTypeDevice, index: 3})
	give := func(kind string) error {
		link := heldLink{
			b: k, held: heldInterfaces{"team0": {kind: kind}, "eth1": {master: "team0"}},
			now: heldInterfaces{"team0": {kind: kind}, "eth1": {}},
		}
		return link.giveBack("eth1")
	}
	lost, named := errors.AsType[*notGivenBack](give(""))
	require.True(t, named)
	assert.Equal(t, "interface eth1 did not get its master team0 back: "+errOtherMaster.Error(), lost.Error())
	assert.Equal(t, "ip link set dev eth1 master team0", lost.fix)
}
