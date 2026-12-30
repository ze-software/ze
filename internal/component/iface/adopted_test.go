// Design: docs/architecture/config/apply-ordering.md -- objects the kernel had before a commit names them
// Related: adopted.go -- the code under test
// Related: instance_undo_test.go -- commitRun, which applies and undoes the operations of a commit

package iface

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	tx "github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	noInterfaces = `{"interface":{"backend":"test"}}`

	// heldCard is a commit that names eth0 with the address the host gave it and one more, and
	// a dummy interface that is there beside one that is not.
	heldCard = `{"interface":{"backend":"test",
		"ethernet":{"eth0":{"unit":{"default":{"ipv4":{"address":["192.0.2.10/24","198.51.100.1/24"]}}}}},
		"dummy":{"dum0":{"unit":{"default":{"ipv4":{"address":"10.0.0.1/24"}}}},
			"dum1":{"unit":{"default":{"ipv4":{"address":"10.0.0.2/24"}}}}}}}`

	// managementAddress is the address through which the operator reaches the router.
	managementAddress = "192.0.2.10/24"
	unaddressEth0     = "unaddress eth0 " + managementAddress
)

// SetMACAddress leaves the device with the address, which the fakeBackend only records.
func (k *ruleKernel) SetMACAddress(name, mac string) error {
	if err := k.fakeBackend.SetMACAddress(name, mac); err != nil {
		return err
	}
	link := k.ifaces[name]
	link.mac = mac
	k.ifaces[name] = link
	return nil
}

// verifiedCommit applies active, lets byHand change the kernel, and answers the commit of
// candidate after its verify and its plan. The log of the kernel starts empty.
func verifiedCommit(t *testing.T, k *ruleKernel, active, candidate string, byHand func()) (*commitRun, []tx.ConfigOperation) {
	t.Helper()
	useAsRunning(t, k, nil)
	t.Cleanup(func() { setResolverConfig(&ifaceConfig{}) }) // Before useAsRunning restores runningConfig.
	change := &instanceChange{active: active, candidate: candidate, from: networkNone, to: networkNone}
	r := &commitRun{k: k, journals: map[string]*sdk.Journal{}}
	r.running, r.candidate = parsedConfig(t, active, networkNone), parsedConfig(t, candidate, networkNone)
	require.Empty(t, applyAndPublish(r.running, nil, k))
	if byHand != nil {
		byHand()
	}
	require.NoError(t, r.candidate.readHeld(r.running))
	request := change.request()
	request.Diff.Changed = `{"interface":{}}` // The whole section, so the plan binds the network cards.
	ops, err := decomposeIfaceOperations(context.Background(), request)
	require.NoError(t, err)
	k.log = nil
	return r, ops
}

// refuse applies every operation and undoes them all, as when another plugin fails last.
func (r *commitRun) refuse(t *testing.T, ops []tx.ConfigOperation) {
	t.Helper()
	done := r.applyAll(ops)
	require.Len(t, done, len(ops), "each operation is applied: %v", r.k.log)
	require.Empty(t, r.undo(done))
}

// startHeld answers a kernel with eth0 and dum0, which Ze did not make, and the commit of
// heldCard, verified and ready to run on it.
func startHeld(t *testing.T) (*commitRun, []tx.ConfigOperation) {
	t.Helper()
	k := newRuleKernel(t,
		fakeIface{name: "eth0", linkType: zeTypeEthernet, index: 2, state: LinkStateUp},
		fakeIface{name: "dum0", linkType: TypeDummy, index: 3, state: LinkStateUp})
	k.addrs["eth0"] = []string{managementAddress, "203.0.113.5/24"}
	k.addrs["dum0"] = []string{"10.0.0.1/24"}
	return verifiedCommit(t, k, noInterfaces, heldCard, nil)
}

// VALIDATES: the plan of a commit makes only what the kernel does not have. The address and
// the device that are there have no operation, and the ones beside them have one.
// PREVENTS: the first `interface` section of a router refused because eth0 has the address
// through which the operator reaches it.
//
// MUTATION: without the test of takesOver in decomposeIfaceOperations add-interface dum0 is in
// the plan. Without the one of hasAddress add-address 192.0.2.10/24 is.
func TestPlanMakesNothingTheKernelHas(t *testing.T) {
	_, ops := startHeld(t)

	var made []string
	for i := range ops {
		//exhaustive:ignore
		switch ops[i].Type {
		case operationAddInterface:
			made = append(made, ifaceOperationName(&ops[i]))
		case operationAddAddress:
			made = append(made, ifaceOperationInterface(&ops[i])+" "+ifaceOperationCIDR(&ops[i]))
		}
	}
	assert.ElementsMatch(t, []string{"dum1", "dum1 10.0.0.2/24", "eth0 198.51.100.1/24"}, made)
	assert.Equal(t, operationConfigureIfaces, ops[len(ops)-1].Type)
}

// VALIDATES: which held objects a config takes over. A device of another kind, one that a
// component of Ze owns, a veth with another peer and an address that a lease gives are not
// taken over, so their operation stays and the kernel refuses it.
// PREVENTS: a bridge that passes for a dummy interface, the device of a VRRP group that the
// interface section deletes later, and a configured address that goes away when its lease ends.
//
// MUTATION: drop the comparison of the kind, of the owner or of the peer from takesOver, or the
// learned addresses from hasAddress.
func TestHeldTakesOverOnlyTheSameObject(t *testing.T) {
	held := heldInterfaces{
		"dum0": {
			kind: TypeDummy, addrs: []string{"10.0.0.1/24", "10.0.0.9/24"}, learned: map[string]bool{"10.0.0.9/24": true},
		},
		"dum2":  {kind: TypeDummy, owner: "vrrp"},
		"veth0": {kind: TypeVeth, peer: "veth1"},
		"veth2": {kind: TypeVeth},
	}

	assert.True(t, held.takesOver("dum0", TypeDummy, ""))
	assert.False(t, held.takesOver("dum0", TypeBridge, ""))
	assert.False(t, held.takesOver("dum1", TypeDummy, ""))
	assert.False(t, held.takesOver("dum2", TypeDummy, ""))
	assert.True(t, held.takesOver("veth0", TypeVeth, "veth1"))
	assert.False(t, held.takesOver("veth0", TypeVeth, "veth9"))
	assert.False(t, held.takesOver("veth2", TypeVeth, "veth3"))
	assert.True(t, held.hasAddress("dum0", "10.0.0.1/24"))
	assert.False(t, held.hasAddress("dum0", "10.0.0.9/24"))
	assert.False(t, held.hasAddress("dum1", "10.0.0.1/24"))
	assert.False(t, heldInterfaces(nil).has("dum0"))
}

// VALIDATES: the peer of a held veth is the device its peer index names, and a veth whose
// other end is in another network namespace has none.
// PREVENTS: a veth of a container taken over as if both ends were here.
//
// MUTATION: name the peer from MasterIndex in heldIn, or drop the peer.
func TestHeldVethHasItsPeer(t *testing.T) {
	held := heldIn([]InterfaceInfo{
		{Name: "veth0", Type: TypeVeth, Index: 7, PeerIndex: 8},
		{Name: "veth1", Type: TypeVeth, Index: 8, PeerIndex: 7},
		{Name: "veth2", Type: TypeVeth, Index: 9},
	})

	assert.Equal(t, "veth1", held["veth0"].peer)
	assert.Equal(t, "veth0", held["veth1"].peer)
	assert.Empty(t, held["veth2"].peer)
}

// VALIDATES: a lease with no end is no address for good, although the kernel calls it
// permanent, and the static address beside it is one.
// PREVENTS: a configured address that has no operation, and that the end of the lease removes.
//
// MUTATION: drop leasedAddressSet from heldIn.
func TestAnEndlessLeaseIsNotTakenOver(t *testing.T) {
	const owner = "adopted-test-dhcp"
	require.NoError(t, RegisterLeasedAddresses("eth0", owner, []string{managementAddress}))
	t.Cleanup(func() { UnregisterLeasedAddresses(owner) })
	k := newRuleKernel(t, fakeIface{name: "eth0", linkType: zeTypeEthernet, index: 2, state: LinkStateUp})
	k.addrs["eth0"] = []string{managementAddress, "192.0.2.11/24"}
	infos, err := k.ListInterfaces()
	require.NoError(t, err)

	held := heldIn(infos)

	assert.False(t, held.hasAddress("eth0", managementAddress))
	assert.True(t, held.hasAddress("eth0", "192.0.2.11/24"))
}

// VALIDATES: a commit that another plugin refuses leaves each address and device that was there
// before, the address of eth0 that the commit does not name included, and removes what Ze made.
// It is so whether configure-interfaces ran or not. The management address is never removed.
// PREVENTS: a refused commit that cuts the address through which the operator reaches the
// router, and one that leaves its own addresses behind.
//
// MUTATION: without undone in configUndo.run dum0 is gone. Without giveBackHeld eth0 keeps
// 198.51.100.1/24 and lacks 203.0.113.5/24. Without readHeld at the verify both are so.
func TestRefusedCommitLeavesWhatWasThereBefore(t *testing.T) {
	for name, left := range map[string]int{"after configure-interfaces": 0, "before configure-interfaces": 1} {
		t.Run(name, func(t *testing.T) {
			r, ops := startHeld(t)
			ops = ops[:len(ops)-left]

			done := r.applyAll(ops)
			require.Len(t, done, len(ops), "each operation is applied: %v", r.k.log)
			require.Contains(t, r.k.addrs["eth0"], "198.51.100.1/24")
			require.Contains(t, r.k.ifaces, "dum1")
			require.Empty(t, r.undo(done))

			assert.ElementsMatch(t, []string{managementAddress, "203.0.113.5/24"}, r.k.addrs["eth0"])
			assert.Equal(t, []string{"10.0.0.1/24"}, r.k.addrs["dum0"])
			assert.Contains(t, r.k.ifaces, "dum0")
			assert.NotContains(t, r.k.ifaces, "dum1")
			assert.Equal(t, LinkStateUp, r.k.ifaces["eth0"].state)
			assert.NotContains(t, r.k.log, unaddressEth0)
		})
	}
}

// VALIDATES: once a commit that took a device over is accepted, Ze manages the device: the
// commit that removes it from the config deletes it, and removes its addresses.
// PREVENTS: the care for the undo reaching a later commit, which would leave the device.
//
// MUTATION: set undone in readHeld in place of configUndo.run, and dum0 stays.
func TestLaterCommitRemovesATakenOverDevice(t *testing.T) {
	r, ops := startHeld(t)
	require.Len(t, r.applyAll(ops), len(ops), "each operation is applied: %v", r.k.log)

	require.Empty(t, applyAndPublish(r.running, r.candidate, r.k))

	assert.NotContains(t, r.k.ifaces, "dum0")
	assert.NotContains(t, r.k.ifaces, "dum1")
	assert.Contains(t, r.k.ifaces, "eth0")
}

// VALIDATES: after an undo that failed, the next commit deletes a device that its config drops.
// PREVENTS: a `delete` that does nothing for the rest of the process.
//
// MUTATION: drop the setSpared from readHeld, and dum0 stays.
func TestAFailedUndoEndsAtTheNextVerify(t *testing.T) {
	r, ops := startHeld(t)
	require.Len(t, r.applyAll(ops), len(ops), "each operation is applied: %v", r.k.log)
	r.candidate.setSpared(r.candidate.held, true) // What configUndo.run leaves when it fails.

	next := parsedConfig(t, noInterfaces, networkNone)
	require.NoError(t, next.readHeld(r.candidate))
	require.Empty(t, applyAndPublish(next, r.candidate, r.k))

	assert.NotContains(t, r.k.ifaces, "dum0")
}

// VALIDATES: a VLAN that does not follow its parent, and that is down, is so again after a
// refused commit that named it.
// PREVENTS: a VLAN of the operator that goes up with its parent after that.
//
// MUTATION: drop setVLANLoose from heldLink.giveBack.
func TestRefusedCommitGivesTheLooseBindingBack(t *testing.T) {
	k := newRuleKernel(t,
		fakeIface{name: "eth2", linkType: zeTypeEthernet, index: 3, state: LinkStateUp},
		fakeIface{name: "eth2.100", linkType: linkTypeVLAN, index: 4, parentIndex: 3, state: LinkStateDown, loose: true})
	k.ensureMaps()
	k.vlans["eth2.100"] = VLANSpec{Parent: "eth2", VLANID: 100}
	r, ops := verifiedCommit(t, k, noInterfaces,
		`{"interface":{"backend":"test","ethernet":{"eth2":{"unit":{"100":{"vlan-id":"100"}}}}}}`, nil)
	done := r.applyAll(ops)
	require.Len(t, done, len(ops), "each operation is applied: %v", k.log)
	require.False(t, k.ifaces["eth2.100"].loose)

	require.Empty(t, r.undo(done))

	assert.True(t, k.ifaces["eth2.100"].loose)
	assert.Equal(t, LinkStateDown, k.ifaces["eth2.100"].state)
}

// VALIDATES: the verify refuses a commit when the kernel cannot be read, and says why.
// PREVENTS: a commit that changes the kernel, and an undo that then deletes what it cannot
// tell from its own.
//
// MUTATION: return nil for the error of ListInterfaces in readHeld.
func TestCommitIsRefusedWhenWhatIsHeldCannotBeRead(t *testing.T) {
	errList := errors.New("netlink: permission denied")
	useAsRunning(t, &fakeBackend{listErr: errList}, nil)
	running, candidate := parsedConfig(t, noInterfaces, networkNone), parsedConfig(t, heldCard, networkNone)

	err := candidate.readHeld(running)

	require.ErrorIs(t, err, errList)
	assertBondOperErr(t, err, "could not read the interfaces")
}

// VALIDATES: an address that somebody added by hand to a device of the running config stays
// when the commit that names it is refused. One that the commit does not name comes back.
// PREVENTS: the reconcile of the undo, which removes each address that the running config does
// not name, cutting the address of the operator.
//
// MUTATION: drop the test of sparesAddress from reconcileOnReadyWithJournal, and the log has
// the removal of 192.0.2.10/24.
func TestRefusedCommitLeavesAnAddressAddedByHand(t *testing.T) {
	const (
		active    = `{"interface":{"backend":"test","ethernet":{"eth0":{"unit":{"default":{"ipv4":{"address":"203.0.113.1/24"}}}}}}}`
		candidate = `{"interface":{"backend":"test","ethernet":{"eth0":{"unit":{"default":{"ipv4":{"address":["203.0.113.1/24","192.0.2.10/24"]}}}}}}}`
	)
	k := newRuleKernel(t, fakeIface{name: "eth0", linkType: zeTypeEthernet, index: 2, state: LinkStateUp})
	r, ops := verifiedCommit(t, k, active, candidate, func() {
		k.addrs["eth0"] = append(k.addrs["eth0"], managementAddress, "198.51.100.9/24")
	})

	r.refuse(t, ops)

	assert.ElementsMatch(t, []string{"203.0.113.1/24", managementAddress, "198.51.100.9/24"}, k.addrs["eth0"])
	assert.NotContains(t, k.log, unaddressEth0)
	assert.NotContains(t, k.log, "unaddress eth0 203.0.113.1/24")
}

// VALIDATES: a port that was in a bridge or a bond before a refused commit named both is never
// taken out of it. One that the commit moved from another bridge is in that one again.
// PREVENTS: a refused commit that takes the network card out of the bridge the operator reaches
// the router through.
//
// MUTATION: drop the test of sparesPort from releaseRemovedBridgeMembers or from
// releaseRemovedBondMembers, and the log has the release. Drop enter from heldLink.giveBack,
// and eth1 is in no bridge.
func TestRefusedCommitLeavesThePortsOfAHeldDevice(t *testing.T) {
	for _, tc := range []struct {
		name, kind, holder string
		master             int
		released           string // the write that MUST NOT come, or "" when the commit moves the port
	}{
		{"bridge", TypeBridge, "br0", 5, "unport eth1"},
		{"bond", TypeBond, "bond0", 5, "release eth1"},
		{"another bridge", TypeBridge, "br0", 6, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			k := newRuleKernel(t,
				fakeIface{name: "eth1", linkType: zeTypeEthernet, index: 2, masterIndex: tc.master, state: LinkStateUp},
				fakeIface{name: tc.holder, linkType: tc.kind, index: 5, state: LinkStateUp},
				fakeIface{name: "br1", linkType: TypeBridge, index: 6, state: LinkStateUp})
			k.addrs[tc.holder] = []string{managementAddress}
			candidate := `{"interface":{"backend":"test","ethernet":{"eth1":{}},"` + tc.kind + `":{"` + tc.holder +
				`":{"member":["eth1"],"unit":{"default":{"ipv4":{"address":"192.0.2.10/24"}}}}}}}`
			r, ops := verifiedCommit(t, k, noInterfaces, candidate, nil)

			r.refuse(t, ops)

			assert.Equal(t, tc.master, k.ifaces["eth1"].masterIndex, "%v", k.log)
			assert.Equal(t, []string{managementAddress}, k.addrs[tc.holder])
			assert.Contains(t, k.ifaces, "br1")
			assert.NotContains(t, k.log, "unaddress "+tc.holder+" "+managementAddress)
			if tc.released != "" {
				assert.NotContains(t, k.log, tc.released)
			}
		})
	}
}

// VALIDATES: an undo that fails still gives back the addresses that the commit removed, and
// reports the failure.
// PREVENTS: a second device that cannot be made again costing the operator the address of eth0.
//
// MUTATION: drop giveBackHeld from the failure return of configUndo.run, and eth0 lacks
// 203.0.113.5/24.
func TestAFailedUndoGivesBackWhatWasHeld(t *testing.T) {
	const (
		active    = `{"interface":{"backend":"test","dummy":{"dum9":{}}}}`
		candidate = `{"interface":{"backend":"test","ethernet":{"eth0":{"unit":{"default":{"ipv4":{"address":"192.0.2.10/24"}}}}}}}`
	)
	k := newRuleKernel(t, fakeIface{name: "eth0", linkType: zeTypeEthernet, index: 2, state: LinkStateUp})
	k.addrs["eth0"] = []string{managementAddress, "203.0.113.5/24"}
	r, ops := verifiedCommit(t, k, active, candidate, nil)
	done := r.applyAll(ops)
	require.Len(t, done, len(ops), "each operation is applied: %v", k.log)
	require.NotContains(t, k.addrs["eth0"], "203.0.113.5/24")
	k.fail = func(_ int, write string) bool { return strings.HasPrefix(write, "make dum9") }

	require.NotEmpty(t, r.undo(done))

	assert.ElementsMatch(t, []string{managementAddress, "203.0.113.5/24"}, k.addrs["eth0"])
	assert.NotContains(t, k.log, unaddressEth0)
}

// VALIDATES: a refused commit gives a device that was there its MAC address, its admin state,
// its spanning tree state and its VLAN priority maps again.
// PREVENTS: a network card that was down and is up after a commit that was refused, and one
// that keeps the MAC address of that commit.
//
// MUTATION: drop setMAC, the two setAdmin calls, BridgeSetSTP or UpdateVLANQoSMap from
// heldLink.giveBack, and the assertion on that setting fails.
func TestRefusedCommitGivesTheLinkSettingsBack(t *testing.T) {
	const (
		macBefore = "02:00:00:00:00:11"
		macCommit = "02:00:00:00:00:99"
		candidate = `{"interface":{"backend":"test","ethernet":{"eth1":{"mac":{"address":"` + macCommit + `"}},` +
			`"eth2":{"unit":{"100":{"vlan-id":"100"}}}},"bridge":{"br0":{}}}}`
	)
	k := newRuleKernel(t,
		fakeIface{name: "eth1", linkType: zeTypeEthernet, index: 2, mac: macBefore, permMAC: "02:00:00:00:00:01", state: LinkStateDown},
		fakeIface{name: "eth2", linkType: zeTypeEthernet, index: 3, state: LinkStateUp},
		fakeIface{name: "eth2.100", linkType: linkTypeVLAN, index: 4, parentIndex: 3, state: LinkStateUp},
		fakeIface{name: "br0", linkType: TypeBridge, index: 5, stp: BridgeSTPOn, state: LinkStateUp})
	k.ensureMaps()
	k.vlans["eth2.100"] = VLANSpec{Parent: "eth2", VLANID: 100, IngressQoSMap: map[uint32]uint32{1: 2}}
	r, ops := verifiedCommit(t, k, noInterfaces, candidate, nil)

	done := r.applyAll(ops)
	require.Len(t, done, len(ops), "each operation is applied: %v", k.log)
	require.Equal(t, macCommit, k.ifaces["eth1"].mac)
	require.Equal(t, LinkStateUp, k.ifaces["eth1"].state)
	require.Equal(t, BridgeSTPOff, k.ifaces["br0"].stp)
	require.Empty(t, k.vlans["eth2.100"].IngressQoSMap)
	require.Empty(t, r.undo(done))

	assert.Equal(t, macBefore, k.ifaces["eth1"].mac)
	assert.Equal(t, LinkStateDown, k.ifaces["eth1"].state)
	assert.Equal(t, BridgeSTPOn, k.ifaces["br0"].stp)
	assert.Equal(t, map[uint32]uint32{1: 2}, k.vlans["eth2.100"].IngressQoSMap)
	assert.Contains(t, k.ifaces, "eth2.100")
}

// VALIDATES: the verify refuses a device that another component of Ze made, and the error names
// the component and the command that takes the device out of the config.
// PREVENTS: the interface section taking over the device of a VRRP group, and deleting it.
//
// MUTATION: drop the test of owner from refuseOwnedDevices.
func TestVerifyRefusesADeviceAnotherComponentOwns(t *testing.T) {
	useAsRunning(t, newRuleKernel(t,
		fakeIface{name: "dum0", linkType: TypeDummy, index: 3, alias: ownedDeviceAliasPrefix + "vrrp", state: LinkStateUp}), nil)
	running, candidate := parsedConfig(t, noInterfaces, networkNone), parsedConfig(t, heldCard, networkNone)

	err := candidate.readHeld(running)

	assertBondOperErr(t, err, "interface dum0", "the vrrp component of Ze", "delete interface dummy dum0")
}

// VALIDATES: the verify refuses a WireGuard device whose keys are not those of the config, or
// cannot be read, and says how to delete it. It accepts one that has the settings of the config.
// PREVENTS: a refused commit that leaves the tunnel of the operator with other keys, which
// nothing can give back.
//
// MUTATION: drop the comparison of wireguardHolds, or the return of the read error, from
// refuseOtherWireguard.
func TestVerifyRefusesAWireguardDeviceWithOtherSettings(t *testing.T) {
	const candidateRoot = `{"interface":{"backend":"test","wireguard":{"wg0":{"private-key":"` + testPrivKeyB64 + `"}}}}`
	errRead := errors.New("operation not permitted")
	for _, tc := range []struct {
		name    string
		change  func(*WireguardSpec)
		readErr error
		want    string // "" means accepted
	}{
		{name: "same settings"},
		{name: "another key", change: func(held *WireguardSpec) { held.PrivateKey = WireguardKey{9} }, want: "other keys, port or peers"},
		{name: "not read", readErr: errRead, want: "could not read its settings"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			k := newRuleKernel(t, fakeIface{name: "wg0", linkType: zeTypeWireguard, index: 4, state: LinkStateUp})
			useAsRunning(t, k, nil)
			running, candidate := parsedConfig(t, noInterfaces, networkNone), parsedConfig(t, candidateRoot, networkNone)
			held := candidate.Wireguard[0].Spec
			if tc.change != nil {
				tc.change(&held)
			}
			k.wgHeld = map[string]WireguardSpec{"wg0": held}
			k.getWireguardErr = map[string]error{"wg0": tc.readErr}

			err := candidate.readHeld(running)

			if tc.want == "" {
				require.NoError(t, err)
				return
			}
			assertBondOperErr(t, err, tc.want, "ip link delete wg0")
			if tc.readErr != nil {
				require.ErrorIs(t, err, tc.readErr)
			}
		})
	}
}
