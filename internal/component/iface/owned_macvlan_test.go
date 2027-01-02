// Design: docs/features/interfaces.md -- plugin-owned devices (macvlan)
// Related: owned_macvlan.go -- the steps under test
// Related: config_apply.go -- reconcileOwnedDevices, the pass they belong to

package iface

import (
	"errors"
	"fmt"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	waitOwner   = "redund"
	waitMAC     = "00:00:5e:00:01:0a"
	waitAddress = "192.0.2.1/24"
)

// oneMACBackend refuses a second macvlan with the same MAC address on one parent, as Linux
// does when it brings the device up.
type oneMACBackend struct{ *fakeBackend }

func (b oneMACBackend) CreateMacvlanDevice(spec MacvlanSpec) error {
	parent := b.ifaces[spec.Parent].index
	for name := range b.ifaces {
		other := b.ifaces[name]
		if other.linkType != zeTypeMacvlan {
			continue
		}
		if other.parentIndex != parent {
			continue
		}
		if macEqual(other.mac, spec.MAC) {
			return fmt.Errorf("set up macvlan %s: %w", spec.Name, syscall.EADDRINUSE)
		}
	}
	return b.fakeBackend.CreateMacvlanDevice(spec)
}

// registerWaiting registers the macvlan name on the card enp3s0, with one address.
func registerWaiting(t *testing.T, name string) {
	t.Helper()
	resetAddressOwners(t)
	resetDeviceOwners(t)
	require.NoError(t, RegisterOwnedMacvlan(waitOwner, MacvlanSpec{Name: name, Parent: "enp3s0", MAC: waitMAC}))
	require.NoError(t, RegisterOwnedAddresses(name, waitOwner, []string{waitAddress}))
}

// TestOwnedPassDeletesBeforeItMakes proves that a macvlan reaches the card that replaced
// another one while the macvlan from before is on that card too.
//
// VALIDATES: spec-vrrp-follows-a-commit AC-5.
// PREVENTS: a pass that fails at the second macvlan with one MAC address, and so never comes
// to the deletion of the first one.
// MUTATION: move the first deleteOrphanDevices of reconcileOwnedDevices behind the loop that
// makes the macvlans, and the pass answers "address already in use".
func TestOwnedPassDeletesBeforeItMakes(t *testing.T) {
	registerWaiting(t, "zv4-9-10")
	b := oneMACBackend{&fakeBackend{ifaces: map[string]fakeIface{
		"enp3s0": {name: "enp3s0", linkType: linkTypeDevice, index: 9, mtu: 1500},
		"zv4-2-10": {name: "zv4-2-10", linkType: zeTypeMacvlan, mac: waitMAC,
			alias: ownedDeviceAliasPrefix + waitOwner, parentIndex: 9, mtu: 1500},
	}}}

	errs, deferred := reconcileOnReady(&ifaceConfig{}, b)
	require.Empty(t, errs)
	require.False(t, deferred)
	assert.NotContains(t, b.ifaces, "zv4-2-10", "nobody registers the old macvlan")
	assert.Equal(t, waitMAC, b.ifaces["zv4-9-10"].mac)
	assert.Equal(t, []string{waitAddress}, b.addrs["zv4-9-10"])
}

// TestOwnedMacvlanWaitsForItsParent proves that a pass gives the other interfaces what they
// need while the parent of a macvlan is missing, and that the macvlan and its address come
// with the parent.
//
// VALIDATES: spec-vrrp-follows-a-commit AC-9.
// PREVENTS: a commit that is refused because a network card is missing that it does not name.
// MUTATION: drop the test of parentThere, and the first pass makes the macvlan. Drop the
// delete from desiredAddrs, and the first pass fails.
func TestOwnedMacvlanWaitsForItsParent(t *testing.T) {
	const name = "zv4-2-10"
	registerWaiting(t, name)
	require.NoError(t, RegisterOwnedAddresses("uplink", "other", []string{"198.51.100.2/24"}))
	fb := &fakeBackend{ifaces: map[string]fakeIface{
		"uplink": {name: "uplink", linkType: linkTypeDevice, index: 3, mtu: 1500},
	}}

	errs, _ := reconcileOnReady(&ifaceConfig{}, fb)
	require.Empty(t, errs)
	assert.Equal(t, []string{"198.51.100.2/24"}, fb.addrs["uplink"])
	// The fake makes a macvlan on any parent, so this one was not asked for.
	assert.NotContains(t, fb.macvlans, name)
	assert.Empty(t, fb.addrs[name])

	fb.ifaces["enp3s0"] = fakeIface{name: "enp3s0", linkType: linkTypeDevice, index: 9, mtu: 1500}
	errs, _ = reconcileOnReady(&ifaceConfig{}, fb)
	require.Empty(t, errs)
	assert.Contains(t, fb.macvlans, name)
	assert.Equal(t, []string{waitAddress}, fb.addrs[name])
}

// TestOwnedMacvlanGetsTheMTUInPlace proves that the card can get a larger MTU while the
// macvlan of a healthy owner stays the same device.
//
// VALIDATES: review of spec-vrrp-follows-a-commit, code-3.
// PREVENTS: a VRRP group that is deaf after the MTU of its card was raised, because its sockets
// were on a macvlan that the pass deleted and made again under the same name.
// MUTATION: compare the MTU in ownedMacvlanMatchesSpec again, and the macvlan is deleted.
func TestOwnedMacvlanGetsTheMTUInPlace(t *testing.T) {
	const name = "zv4-2-10"
	registerWaiting(t, name)
	fb := &fakeBackend{ifaces: map[string]fakeIface{
		"enp3s0": {name: "enp3s0", linkType: linkTypeDevice, index: 2, mtu: 9000},
		name: {name: name, linkType: zeTypeMacvlan, mac: waitMAC,
			alias: ownedDeviceAliasPrefix + waitOwner, parentIndex: 2, index: 40, mtu: 1500},
	}}
	errs, _ := reconcileOnReady(&ifaceConfig{}, fb)
	require.Empty(t, errs)
	assert.Equal(t, 9000, fb.ifaces[name].mtu)
	assert.Equal(t, 40, fb.ifaces[name].index, "the same device")
	assert.False(t, fb.deleted[name])
}

// TestOwnedMacvlanMadeAgainGetsItsAddresses proves that the pass that makes a macvlan again
// puts its addresses on the new device.
//
// VALIDATES: review of spec-vrrp-follows-a-commit, code-3.
// PREVENTS: an Active router whose virtual address is gone until something else starts a pass.
// MUTATION: drop the delete from currentAddrs, and no address is added.
func TestOwnedMacvlanMadeAgainGetsItsAddresses(t *testing.T) {
	const name = "zv4-2-10"
	registerWaiting(t, name)
	fb := &fakeBackend{
		ifaces: map[string]fakeIface{
			"enp3s0": {name: "enp3s0", linkType: linkTypeDevice, index: 2, mtu: 1500},
			name: {name: name, linkType: zeTypeMacvlan, mac: "00:00:5e:00:01:ff",
				alias: ownedDeviceAliasPrefix + waitOwner, parentIndex: 2, mtu: 1500},
		},
		addrs: map[string][]string{name: {waitAddress}},
	}
	infos, err := fb.ListInterfaces()
	require.NoError(t, err)
	require.Equal(t, []string{waitAddress}, currentAddrLists(infos)[name], "the old device has the address")

	errs, _ := reconcileOnReady(&ifaceConfig{}, fb)
	require.Empty(t, errs)
	require.True(t, fb.deleted[name])
	created := orderIndex(fb.callOrder, "create-macvlan:"+name)
	added := orderIndex(fb.callOrder, "add-address:"+name+":"+waitAddress)
	assert.Greater(t, added, created, "%v", fb.callOrder)
}

// TestResolverKeepsTheDeviceOfAnUnchangedSelector proves that the down event of a network card
// reaches the interface that selects it after a commit that did not change the selector.
//
// VALIDATES: review of spec-vrrp-follows-a-commit, code-8.
// PREVENTS: no finding for a group whose card was pulled out after a refused commit.
// MUTATION: give setMapping an empty boundOS again, and the first case gets no event.
func TestResolverKeepsTheDeviceOfAnUnchangedSelector(t *testing.T) {
	const mac, other = "02:00:00:5e:30:01", "02:00:00:5e:30:02"
	for _, tc := range []struct {
		name string
		next string
		want int
	}{
		{"the same MAC address", mac, 1},
		{"another MAC address", other, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &resolver{cache: map[string]cachedBinding{}, subs: map[string]map[int]chan LinkEvent{}}
			r.setMapping(nil, map[string]string{"lan": mac}, nil)
			r.recordBinding("lan", "enp3s0")
			events, cancel := r.subscribe("lan")
			defer cancel()

			r.setMapping(nil, map[string]string{"lan": tc.next}, nil)
			r.onLinkEvent("enp3s0", LinkDown, 2)
			assert.Len(t, events, tc.want)
		})
	}
}

// TestOwnedPassOnABackendWithoutMacvlans proves which refusals of a backend leave the macvlan
// out, and which ones fail the pass.
//
// VALIDATES: spec-vrrp-follows-a-commit AC-16, and AC-9 when the card goes during the pass.
// PREVENTS: a commit to VPP that is refused for a macvlan of the kernel, and a macvlan that
// the kernel refused with no word about it.
// MUTATION: drop either reason from makeOwnedMacvlan, and its case fails.
func TestOwnedPassOnABackendWithoutMacvlans(t *testing.T) {
	const name = "zv4-2-10"
	refused := errors.New("operation not permitted")
	for _, tc := range []struct {
		name      string
		createErr error
		parentErr error
		want      error
	}{
		{"the backend makes no macvlan", fmt.Errorf("ifacevpp: %w", ErrMacvlanUnsupported), nil, nil},
		{"the parent went during the pass", refused, fmt.Errorf("get enp3s0: %w", ErrInterfaceNotFound), nil},
		{"the kernel refuses it", refused, nil, refused},
		{"nobody knows whether the parent is there", refused, errors.New("no answer"), refused},
	} {
		t.Run(tc.name, func(t *testing.T) {
			registerWaiting(t, name)
			fb := &fakeBackend{
				ifaces: map[string]fakeIface{
					"enp3s0": {name: "enp3s0", linkType: linkTypeDevice, index: 2, mtu: 1500},
				},
				createMacvlanErr: map[string]error{name: tc.createErr},
				getLinkErr:       map[string]error{"enp3s0": tc.parentErr},
			}
			errs, _ := reconcileOnReady(&ifaceConfig{}, fb)
			if tc.want == nil {
				require.Empty(t, errs)
			} else {
				require.ErrorIs(t, errors.Join(errs...), tc.want)
			}
			assert.NotContains(t, fb.ifaces, name)
			assert.Empty(t, fb.addrs[name], "a device that is not there has no address")
		})
	}
}

// TestABackendIsLeftWithoutOwnedMacvlans proves that a commit that changes the backend deletes
// the macvlans of the plugins from the one it leaves, and nothing else.
//
// VALIDATES: spec-vrrp-follows-a-commit AC-16, and A-5, which was false.
// PREVENTS: a virtual device that holds the gateway address in Linux while VPP runs the group.
// MUTATION: call LoadBackend in place of takeBackend in backendFor.
func TestABackendIsLeftWithoutOwnedMacvlans(t *testing.T) {
	const name = "zv4-9-10"
	errBroken := errors.New("this backend does not start")
	for _, tc := range []struct {
		title      string
		loadErr    error
		alias      string
		registered bool
		gone       bool
		asksAgain  bool
	}{
		{"the macvlan of a plugin goes", nil, ownedDeviceAliasPrefix + waitOwner, true, true, false},
		{"one that its plugin just gave up goes too", nil, ownedDeviceAliasPrefix + waitOwner, false, true, false},
		{"a device without the mark stays", nil, "", false, false, false},
		{"a switch that fails asks for it again", errBroken, ownedDeviceAliasPrefix + waitOwner, true, true, true},
	} {
		t.Run(tc.title, func(t *testing.T) {
			fb := setupFakeBackendForTest(t)
			fb.ensureMaps()
			fb.ifaces["enp3s0"] = fakeIface{name: "enp3s0", linkType: "ethernet", index: 9}
			fb.ifaces[name] = fakeIface{name: name, linkType: zeTypeMacvlan, index: 10, parentIndex: 9, mac: waitMAC, alias: tc.alias}
			resetDeviceOwners(t)
			if tc.registered {
				registerWaiting(t, name)
			}
			asked := 0
			setDeviceOwnerReconcileTrigger(func() {
				reconcileMu.Lock() // A pass takes it, so the switch has to be over.
				defer reconcileMu.Unlock()
				asked++
			})
			next := t.Name()
			require.NoError(t, RegisterBackend(next, func() (Backend, error) { return &fakeBackend{}, tc.loadErr }))

			_, loaded, err := backendFor(&ifaceConfig{Backend: next}, &ifaceConfig{Backend: ActiveBackendName()})

			require.ErrorIs(t, err, tc.loadErr)
			assert.Equal(t, tc.loadErr == nil, loaded)
			_, there := fb.ifaces[name]
			assert.Equal(t, tc.gone, !there, "the macvlan is gone")
			assert.Contains(t, fb.ifaces, "enp3s0")
			assert.Equal(t, tc.asksAgain, asked > 0, "a pass was asked for")
		})
	}
}
