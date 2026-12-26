// Design: docs/architecture/config/apply-ordering.md -- a device that an undo makes again is whole
// Related: remade_device.go -- the code under test
// Related: freed_names_test.go -- the configs, and goneAfterListing
// Related: adoption_test.go -- windowRouter, which verifies, plans and applies each reload

package iface

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	tx "github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	wholeUnits  = `"member":["eth1"],"unit":{"default":{"ipv4":{"address":"10.30.0.2/24"}},"7":{"vlan-id":"7"}}`
	wholeBridge = `{"interface":{"backend":"test","dummy":{` + ruleDum0 + `},` + freedCards + `,"bridge":{"pb":{` + wholeUnits + `}}}}`
	wholeBond   = `{"interface":{"backend":"test","dummy":{` + ruleDum0 + `},` + freedCards + `,"bond":{"pb":{` + wholeUnits + `}}}}`
	wholeMAC    = "02:00:00:00:00:77"
)

// mirrorKernel deletes the mirror of an interface with it, as the kernel does.
type mirrorKernel struct{ *ruleKernel }

func (k *mirrorKernel) DeleteInterface(name string) error {
	if err := k.ruleKernel.DeleteInterface(name); err != nil {
		return err
	}
	delete(k.mirrors, name)
	return nil
}

// VALIDATES: when a commit that changes a bridge to a bond fails inside its apply, the bridge is
// back with its port, its VLAN, MTU, MAC address, STP, mirror and addresses.
// PREVENTS: a refused commit that leaves the interface up with the defaults of a new one.
//
// MUTATION: drop giveMTU, setMAC or BridgeSetSTP from giveBack, and that value is the default. Drop
// the loop over parents from remake, and pb.7 is gone. Drop givePorts, and eth1 is free. Drop
// whole.mirrors from freeNames, and there is no mirror.
func TestAFailedChangeOfKindGivesTheWholeDeviceBack(t *testing.T) {
	r := newCardRouter(t)
	require.NoError(t, r.reload(wholeBridge, tx.ReloadApplies))
	k := &mirrorKernel{r.k}
	for i := range r.running.Bridge[0].Units {
		if r.running.Bridge[0].Units[i].VLANID == 0 {
			r.running.Bridge[0].Units[i].MirrorIngress = "eth2"
		}
	}
	require.NoError(t, k.SetupMirror("pb", "eth2", true, false))
	bridge, vlan := k.ifaces["pb"], k.ifaces["pb.7"]
	bridge.mtu, bridge.mac, bridge.stp, vlan.mtu = 9000, wholeMAC, BridgeSTPOn, 8000
	k.ifaces["pb"], k.ifaces["pb.7"] = bridge, vlan
	k.addrs["pb.7"] = []string{"10.7.0.1/24"}
	before := k.state()

	k.log = nil
	k.fail = func(_ int, write string) bool { return strings.HasPrefix(write, "enslave") }
	errs, _ := applyConfigPass(parsedConfig(t, wholeBond, networkNone), r.running, k)
	require.NotEmpty(t, errs)
	require.Contains(t, k.log, "delete pb")

	assert.Equal(t, before, k.state(), "%v", k.log)
	assert.Equal(t, TypeBridge, k.ifaces["pb"].linkType)
	assert.Equal(t, 9000, k.ifaces["pb"].mtu)
	assert.Equal(t, 8000, k.ifaces["pb.7"].mtu)
	assert.Equal(t, wholeMAC, k.macSet["pb"])
	assert.Equal(t, BridgeSTPOn, k.ifaces["pb"].stp)
	assert.Equal(t, MirrorState{Interface: "pb", Ingress: "eth2"}, k.mirrors["pb"])
}

// VALIDATES: the undo of remove-interface gives the bridge back with its port, its VLAN, MTU, MAC
// address, STP and addresses, also when the configure operation never ran.
// PREVENTS: a commit that another component refuses early, and that leaves the interface with the
// defaults of a new one.
//
// MUTATION: drop whole.remake from removeWhole, and pb has the MTU of a new bridge and no pb.7.
func TestTheUndoOfARemovedInterfaceGivesTheWholeDeviceBack(t *testing.T) {
	r := newCardRouter(t)
	require.NoError(t, r.reload(wholeBridge, tx.ReloadApplies))
	bridge, vlan := r.k.ifaces["pb"], r.k.ifaces["pb.7"]
	bridge.mtu, bridge.mac, bridge.stp, vlan.mtu = 9000, wholeMAC, BridgeSTPOn, 8000
	r.k.ifaces["pb"], r.k.ifaces["pb.7"] = bridge, vlan
	r.k.addrs["pb.7"] = []string{"10.7.0.1/24"}
	before := r.k.state()

	none := parsedConfig(t, `{"interface":{"backend":"test","dummy":{`+ruleDum0+`},`+freedCards+`}}`, networkNone)
	op := ifaceInterfaceOperation(operationRemoveInterface, "pb", TypeBridge)
	journal, err := applyResourceOperation(&op, none, r.running, r.k)
	require.NoError(t, err)
	require.NotContains(t, r.k.ifaces, "pb")
	require.Empty(t, journal.Rollback())

	assert.Equal(t, before, r.k.state(), "%v", r.k.log)
	assert.Equal(t, 9000, r.k.ifaces["pb"].mtu)
	assert.Equal(t, 8000, r.k.ifaces["pb.7"].mtu)
	assert.Equal(t, wholeMAC, r.k.macSet["pb"])
	assert.Equal(t, BridgeSTPOn, r.k.ifaces["pb"].stp)
}

// VALIDATES: an XFRM interface whose name a commit takes is made again by the undo. An undo that
// cannot make a device again answers an error.
// PREVENTS: an undo that says nothing while the interface is gone.
//
// MUTATION: drop Recreate from the xfrm kind, and pb is not back. Answer nil at the end of
// recreateManagedInterface, and the last assertion fails.
func TestTheUndoMakesAnXFRMInterfaceAgain(t *testing.T) {
	r := newCardRouter(t)
	require.NoError(t, r.reload(freedWith(`"xfrm":{"pb":{"if-id":"42",`+freedUnit+`}}`), tx.ReloadApplies))
	journal := sdk.NewJournal()
	require.NoError(t, freeNames(parsedConfig(t, freedDummy, networkNone), r.running, r.k, journal))
	require.NotContains(t, r.k.ifaces, "pb")
	require.Empty(t, journal.Rollback())
	assert.Equal(t, zeTypeXFRM, r.k.ifaces["pb"].linkType)
	assert.Equal(t, []string{"10.30.0.2/24"}, r.k.addrs["pb"])

	require.ErrorContains(t, recreateManagedInterface(r.running, nil, "nobody", r.k, r.k), "interface nobody is not made again")
}

// loudKernel deletes an interface and answers an error all the same.
type loudKernel struct{ *ruleKernel }

func (k *loudKernel) DeleteInterface(name string) error {
	if err := k.ruleKernel.DeleteInterface(name); err != nil {
		return err
	}
	return errInstanceWrite
}

// VALIDATES: a delete that answered an error and took the device away counts as a delete of Ze, so
// the undo makes the device again.
// PREVENTS: an interface that a refused commit loses, because the undo took it for one that
// somebody else deleted.
//
// MUTATION: answer removed as takenAway does from deleteDevice.
func TestADeleteThatAnswersAnErrorIsUndone(t *testing.T) {
	r := newCardRouter(t)
	require.NoError(t, r.reload(freedDummy, tx.ReloadApplies))
	journal := sdk.NewJournal()
	require.NoError(t, freeNames(parsedConfig(t, freedWith(takenVeth), networkNone), r.running, &loudKernel{r.k}, journal))
	require.NotContains(t, r.k.ifaces, "pb")
	require.Empty(t, journal.Rollback())
	assert.Equal(t, TypeDummy, r.k.ifaces["pb"].linkType)
	assert.Equal(t, []string{"10.30.0.2/24"}, r.k.addrs["pb"])
}

// VALIDATES: a port of a bridge in a network instance is down from before the bridge goes until it
// is in its new place. After every change of the kernel, eth1 is not up without a master.
// PREVENTS: frames of the instance in the default one, and the other way.
//
// MUTATION: drop the loop over ports of previous from joiningPorts, and both cases have eth1 up
// with no master. Drop m.joining from raise, or from its first test, and the VLAN stays down. Drop
// the test of after from that loop, and eth1 is up with no master in the two cases where pb stays.
func TestAPortOfABridgeInAnInstanceIsDownOnItsWay(t *testing.T) {
	vlanPort := `{"interface":{"backend":"test","dummy":{` + ruleDum0 + `},"ethernet":{"eth1":{"unit":{"5":{"vlan-id":"5"}}},"eth2":{}}`
	for name, tc := range map[string]struct {
		from, to, port string
		in             []string // the members of red after the commit
		free           bool     // The new place of the port is no bridge or bond.
		blue           string   // the other instance, in both configs, with this bridge
	}{
		"to a bond of the same name":   {from: wholeBridge, to: wholeBond, port: "eth1", in: []string{"dum0", "pb"}},
		"the bridge goes":              {from: wholeBridge, to: freedBetween, port: "eth1", in: []string{"dum0"}, free: true},
		"the bridge goes under a VLAN": {from: vlanPort + `,"bridge":{"pb":{"member":["eth1.5"]}}}}`, to: vlanPort + `}}`, port: "eth1.5", in: []string{"dum0"}, free: true},
		"to a bridge in another instance": {
			from: freedWith(`"bridge":{"pb":{"member":["eth1"]},"pc":{}}`), to: freedWith(`"bridge":{"pb":{},"pc":{"member":["eth1"]}}`),
			port: "eth1", in: []string{"dum0", "pb"}, blue: "pc",
		},
		"to no bridge at all": {
			from: freedWith(`"bridge":{"pb":{"member":["eth1"]}}`), to: freedWith(`"bridge":{"pb":{}}`),
			port: "eth1", in: []string{"dum0", "pb"}, free: true,
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newCardRouter(t)
			r.networks = map[string]string{tc.from: ruleInstance("red", "1001", "dum0", "pb"), tc.to: ruleInstance("red", "1001", tc.in...)}
			if tc.blue != "" {
				for config, network := range r.networks {
					r.networks[config] = strings.TrimSuffix(network, "}}}") + `,"blue":{"table":"1005","interface":["` + tc.blue + `"]}}}}`
				}
			}
			require.NoError(t, r.reload(tc.from, tx.ReloadApplies))
			require.Equal(t, "pb", r.k.nameOf(r.k.ifaces[tc.port].masterIndex))
			r.k.log = nil
			watch := r.k.watch
			r.k.watch = func() {
				watch()
				link := r.k.ifaces[tc.port]
				if link.state != LinkStateUp || link.masterIndex != 0 {
					return
				}
				if tc.free && slices.Contains(r.k.log, "up "+tc.port) {
					return // It is in its new place.
				}
				t.Errorf("%s is up with no master after %v", tc.port, r.k.log)
			}
			require.NoError(t, r.reload(tc.to, tx.ReloadApplies))
			assert.Equal(t, LinkStateUp, r.k.ifaces[tc.port].state, "%v", r.k.log)
			switch {
			case tc.free:
				assert.Zero(t, r.k.ifaces[tc.port].masterIndex)
			case tc.blue != "":
				assert.Equal(t, tc.blue, r.k.nameOf(r.k.ifaces[tc.port].masterIndex))
			default:
				assert.Equal(t, "pb", r.k.nameOf(r.k.ifaces[tc.port].masterIndex))
			}
		})
	}
}

// VALIDATES: a commit that deletes a port and then its bridge, and that is refused right after,
// gives both back: the bridge while its port is still absent, and then the port, which joins it.
// PREVENTS: an undo that fails on the absent port, and a bridge that comes back with the MTU of a
// new one and with no VLAN.
//
// MUTATION: drop the test of there from restorePorts, and the undo of the bridge answers an error.
// Drop it from givePorts, and it does so with no instance too. Return from the undo of removeWhole
// at the first error, with the test dropped from restorePorts, and br0.7 is gone.
func TestTheUndoOfAPortAndItsBridgeGivesBothBack(t *testing.T) {
	const bridge = `"bridge":{"br0":{"member":["d0"],"unit":{"default":{"ipv4":{"address":"10.30.0.2/24"}},"7":{"vlan-id":"7","ipv4":{"address":"10.7.0.1/24"}}}}}`
	running := `{"interface":{"backend":"test","dummy":{` + ruleDum0 + `,"d0":{}},` + bridge + `}}`
	const candidate = `{"interface":{"backend":"test","dummy":{` + ruleDum0 + `}}}`
	inRed := ruleInstance("red", "1001", "dum0")
	for name, networks := range map[string]map[string]string{
		"no instance":               {running: networkNone, candidate: networkNone},
		"another device in one":     {running: inRed, candidate: inRed},
		"the bridge and VLAN in it": {running: ruleInstance("red", "1001", "dum0", "br0", "br0.7"), candidate: inRed},
	} {
		t.Run(name, func(t *testing.T) {
			r := newCardRouter(t)
			r.networks = networks
			require.NoError(t, r.reload(running, tx.ReloadApplies))
			holder, vlan := r.k.ifaces["br0"], r.k.ifaces["br0.7"]
			holder.mtu, vlan.mtu = 9000, 8000
			r.k.ifaces["br0"], r.k.ifaces["br0.7"] = holder, vlan
			before := r.k.state()
			require.Contains(t, before, "br0.7")
			require.Equal(t, "br0", r.k.nameOf(r.k.ifaces["d0"].masterIndex))

			next := parsedConfig(t, candidate, networks[candidate])
			var undo []*sdk.Journal
			for _, op := range []tx.ConfigOperation{
				ifaceInterfaceOperation(operationRemoveInterface, "d0", TypeDummy),
				ifaceInterfaceOperation(operationRemoveInterface, "br0", TypeBridge),
			} {
				journal, err := applyResourceOperation(&op, next, r.running, r.k)
				require.NoError(t, err)
				undo = append(undo, journal)
			}
			require.NotContains(t, r.k.ifaces, "d0")
			require.NotContains(t, r.k.ifaces, "br0")
			for _, journal := range slices.Backward(undo) {
				assert.Empty(t, journal.Rollback())
			}

			assert.Equal(t, before, r.k.state(), "%v", r.k.log)
			assert.Equal(t, 9000, r.k.ifaces["br0"].mtu)
			assert.Equal(t, 8000, r.k.ifaces["br0.7"].mtu)
		})
	}
}

// VALIDATES: an interface that was down, and that has a VLAN, comes back down with its VLAN.
// PREVENTS: a VLAN that is lost, because the kernel sets up none over a parent that is down.
//
// MUTATION: set the device down at the end of giveBack, as before lower, with no raiseFor, and both
// VLANs are gone. Drop raiseFor alone, and pb.7 is gone: a new bond is down. Drop lower from remake,
// and both parents are up.
func TestAParentThatWasDownComesBackWithItsVLAN(t *testing.T) {
	dummy := `{"interface":{"backend":"test","dummy":{` + ruleDum0 + `,"d0":{"unit":{"5":{"vlan-id":"5"}}}}}}`
	for name, tc := range map[string]struct{ config, parent, vlan string }{
		"a dummy": {dummy, "d0", "d0.5"},
		"a bond":  {wholeBond, "pb", "pb.7"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newCardRouter(t)
			require.NoError(t, r.reload(tc.config, tx.ReloadApplies))
			require.NoError(t, r.k.SetAdminDown(tc.vlan))
			require.NoError(t, r.k.SetAdminDown(tc.parent))
			before := r.k.state()
			require.Contains(t, before, tc.vlan)
			infos, err := r.k.ListInterfaces()
			require.NoError(t, err)
			whole := wholeDevicesOf(r.running, r.running.bindDevices(infos), infos, r.k)

			require.NoError(t, r.k.DeleteInterface(tc.parent))
			require.NotContains(t, r.k.ifaces, tc.vlan)
			made, err := whole.remake(tc.parent)
			require.NoError(t, err)
			assert.True(t, made)
			assert.Equal(t, before, r.k.state(), "%v", r.k.log)
		})
	}
}

// VALIDATES: AC-11 -- rolling back a removed VPP dummy interface via
// removeWhole invokes remakeHostSide unconditionally after makeAgain (even
// when applyIfaceOperation's CreateDummy undo already made GetLink succeed)
// and before giveBack restores addresses, followed by FinishHostSides.
// PREVENTS: a rolled-back VPP dummy coming back without its LCP TAP pair and
// Linux addresses because makeAgain saw the recreated dummy and skipped
// recreateManagedInterface.
//
// MUTATION: drop remakeHostSide or finishRemadeHostSides from
// wholeDevices.remake, or move remakeHostSide after giveBack, and this test
// fails.
func TestRemoveWholeRollbackRestoresDummyLCPPair(t *testing.T) {
	const (
		dummyName = "dum0"
		cidr      = "10.0.0.1/24"
	)
	vpp := newHostSideVPP(t)
	running := &ifaceConfig{
		Backend: vppBackendName,
		Dummy:   []ifaceEntry{fakeVPPDummy(dummyName, 1500, cidr)},
	}
	require.Empty(t, applyConfig(running, nil, vpp))
	require.Equal(t, []string{dummyName}, vpp.pairs())
	require.Equal(t, []string{cidr}, vpp.linux[dummyName])

	next := &ifaceConfig{Backend: vppBackendName}
	op := ifaceInterfaceOperation(operationRemoveInterface, dummyName, TypeDummy)
	journal, err := applyResourceOperation(&op, next, running, vpp)
	require.NoError(t, err)
	require.NotContains(t, vpp.ifaces, dummyName)
	require.Empty(t, vpp.pairs())
	require.Empty(t, vpp.linux[dummyName])

	vpp.steps = nil
	require.Empty(t, journal.Rollback())

	assert.Contains(t, vpp.ifaces, dummyName)
	assert.Equal(t, []string{dummyName}, vpp.pairs())
	assert.Equal(t, []string{cidr}, vpp.linux[dummyName])
	pairAt := vpp.at(t, "pair "+dummyName)
	addAt := vpp.at(t, "add "+cidr+" to "+dummyName)
	finishAt := vpp.at(t, "finish")
	assert.Less(t, pairAt, addAt, "LCP pair must be recreated before AddAddress runs: %v", vpp.steps)
	assert.Less(t, addAt, finishAt, "FinishHostSides must run after address restoration: %v", vpp.steps)
}
