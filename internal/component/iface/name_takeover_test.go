// Design: docs/architecture/config/apply-ordering.md -- a name that a commit gives to another kind of device
// Related: name_takeover.go -- the code under test
// Related: freed_names_test.go -- openedWindow and the configs
// Related: adoption_test.go -- windowRouter, which verifies, plans and applies each reload

package iface

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	tx "github.com/ze-software/ze/internal/component/config/transaction"
)

const (
	takenVeth  = `"veth":{"pb":{"peer":"ve1",` + freedUnit + `}}`
	takenPPPoE = `{"interface":{"backend":"test","dummy":{` + ruleDum0 + `},` + freedCards +
		`,"pppoe-client":{"wan0":{"source-interface":"eth1","authentication":{"username":"user","password":"pass"}}}}}`
	takenWan0 = `{"interface":{"backend":"test","dummy":{` + ruleDum0 + `,"wan0":{` + freedUnit + `}},` + freedCards + `}}`

	takenOwner   = "test-takeover"
	takenMacvlan = "zv4-pb"
	// takenOwned has a dummy with the name of the macvlan that another component makes.
	takenOwned = `{"interface":{"backend":"test","dummy":{` + ruleDum0 + `,"` + takenMacvlan + `":{` + freedUnit + `}},` + freedCards + `}}`
	takenOther = `{"interface":{"backend":"test","dummy":{` + ruleDum0 + `,"dum9":{}},` + freedCards + `}}`
)

// newCardRouter answers a router with two network cards, of the link type that Linux reports.
func newCardRouter(t *testing.T) *windowRouter {
	t.Helper()
	return newWindowRouter(t, nil,
		fakeIface{name: "eth1", linkType: linkTypeDevice, index: 3, state: LinkStateUp},
		fakeIface{name: "eth2", linkType: linkTypeDevice, index: 4, state: LinkStateUp})
}

// VALIDATES: a commit of the operator that changes the kind of a name in place makes the new
// device, with the ports, the VLANs, the addresses and the instance of the new config. The undo
// of that commit gives the old one back.
// PREVENTS: a commit that is accepted while the old device stays, so that the config says one
// thing and the kernel has another.
//
// MUTATION: answer nil from takenNames when previous is not undone, and the old device stays, or
// its name refuses the new one. Drop whole.remake from freeNames, and each undo fails. Drop the loop
// over madeDevices from reconcileOnReadyWithJournal, and "a dummy to the far end of a veth" has
// neither end.
func TestACommitChangesTheKindOfAName(t *testing.T) {
	bridge := freedWith(`"bridge":{"pb":{"member":["eth1"],"unit":{"default":{"ipv4":{"address":"10.30.0.2/24"}},"7":{"vlan-id":"7"}}}}`)
	bond := freedWith(`"bond":{"pb":{"member":["eth1"],"unit":{"default":{"ipv4":{"address":"10.30.0.2/24"}},"7":{"vlan-id":"7"}}}}`)
	veth, farEnd := freedWith(takenVeth), freedWith(`"veth":{"ve0":{"peer":"pb"}}`)
	for name, tc := range map[string]struct {
		from, to string
		in       string // the instance of pb, before and after
		want     map[string]string
		gone     string
		port     string
	}{
		"a dummy to a veth":                {from: freedDummy, to: veth, want: map[string]string{"pb": TypeVeth, "ve1": TypeVeth}},
		"a veth to a dummy":                {from: veth, to: freedDummy, want: map[string]string{"pb": TypeDummy}, gone: "ve1"},
		"a dummy to a tunnel":              {from: freedDummy, to: freedWith(`"tunnel":{"pb":{` + ruleGRE + `,` + freedUnit + `}}`), want: map[string]string{"pb": "gre"}},
		"a dummy to a bond with a port":    {from: freedDummy, to: freedBond, want: map[string]string{"pb": TypeBond}, port: "eth1"},
		"a bridge to a bond, with a VLAN":  {from: bridge, to: bond, want: map[string]string{"pb": TypeBond, "pb.7": linkTypeVLAN}, port: "eth1"},
		"a bond to a bridge, with a VLAN":  {from: bond, to: bridge, want: map[string]string{"pb": TypeBridge, "pb.7": linkTypeVLAN}, port: "eth1"},
		"a dummy to the far end of a veth": {from: freedDummy, to: farEnd, want: map[string]string{"pb": TypeVeth, "ve0": TypeVeth}},
		"the far end of a veth to a dummy": {from: farEnd, to: freedDummy, want: map[string]string{"pb": TypeDummy}, gone: "ve0"},
		"a veth to one with another peer":  {from: veth, to: freedWith(`"veth":{"pb":{"peer":"ve2",` + freedUnit + `}}`), want: map[string]string{"pb": TypeVeth, "ve2": TypeVeth}, gone: "ve1"},
		"a member of an instance":          {from: freedDummy, to: veth, in: "red", want: map[string]string{"pb": TypeVeth, "ve1": TypeVeth}},
	} {
		t.Run(name, func(t *testing.T) {
			r := newCardRouter(t)
			if tc.in != "" {
				network := ruleInstance(tc.in, "1001", "dum0", "pb")
				r.networks = map[string]string{tc.from: network, tc.to: network}
			}
			require.NoError(t, r.reload(tc.from, tx.ReloadApplies))
			before := r.k.state()

			r.refuse = true
			require.ErrorIs(t, r.reload(tc.to, tx.ReloadApplies), errOtherPluginRefuses)
			assert.Equal(t, before, r.k.state(), "the undo: %v", r.k.log)

			require.NoError(t, r.reload(tc.to, tx.ReloadApplies))
			for device, kind := range tc.want {
				assert.Equal(t, kind, r.k.ifaces[device].linkType, "%s: %v", device, r.k.log)
			}
			if tc.gone != "" {
				assert.NotContains(t, r.k.ifaces, tc.gone)
			}
			if tc.want["ve0"] == "" {
				assert.Equal(t, []string{"10.30.0.2/24"}, r.k.addrs["pb"], "%v", r.k.log)
			}
			if tc.port == "" {
				assert.Equal(t, tc.in, r.k.nameOf(r.k.ifaces["pb"].masterIndex))
				assert.Zero(t, r.k.ifaces["eth1"].masterIndex)
			} else {
				assert.Equal(t, "pb", r.k.nameOf(r.k.ifaces[tc.port].masterIndex))
			}
		})
	}
}

// VALIDATES: a change of kind that no commit can make is refused at the verify, with the command
// to type and before the first change of the kernel.
// PREVENTS: a commit that is accepted and changes nothing, and one that deletes a device which Ze
// did not make.
//
// MUTATION: drop refuseKindChange from refuseHeldNames, and none of them has this refusal.
func TestAChangeOfKindIsRefused(t *testing.T) {
	bridgeEth1 := `{"interface":{"backend":"test","dummy":{` + ruleDum0 + `},"ethernet":{"eth2":{}},"bridge":{"eth1":{}}}}`
	cardPB := `{"interface":{"backend":"test","dummy":{` + ruleDum0 + `},"ethernet":{"eth1":{},"eth2":{},"pb":{}}}}`
	for name, tc := range map[string]struct {
		from, to string
		byHand   bool
		problem  string
		fix      string
	}{
		"a network card to a bridge":     {from: freedBetween, to: bridgeEth1, problem: "interface eth1: this commit changes it from ethernet to bridge", fix: "delete interface bridge eth1"},
		"a dummy to a network card":      {from: freedDummy, to: cardPB, problem: "interface pb: this commit changes it from dummy to ethernet", fix: "delete interface ethernet pb"},
		"a PPPoE client to a dummy":      {from: takenPPPoE, to: takenWan0, problem: "interface wan0: this commit changes it from pppoe-client to dummy", fix: "delete interface pppoe-client wan0"},
		"a device that somebody changed": {from: freedDummy, to: freedWith(takenVeth), byHand: true, problem: "interface pb: this commit changes it from dummy to veth", fix: "ip link delete pb"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newCardRouter(t)
			require.NoError(t, r.reload(tc.from, tx.ReloadApplies))
			if tc.byHand {
				require.NoError(t, r.k.DeleteInterface("pb"))
				require.NoError(t, r.k.CreateBridge("pb"))
			}
			before, writes := r.k.state(), len(r.k.log)
			assertBondOperErr(t, r.reload(tc.to, tx.ReloadApplies), tc.problem, tc.fix)
			assert.Len(t, r.k.log, writes, "nothing is written")
			assert.Equal(t, before, r.k.state())
		})
	}
}

// VALIDATES: a config that comes back takes its name from the PPPoE client that a commit of the
// window made, once the session of the client has ended.
// PREVENTS: a revert that is refused by a client of the window.
//
// MUTATION: drop runsPPPoEClient from namesOfOthers, and the plan makes wan0 before the session
// ends. Drop taken from stopMovedPPPoEClients, and the session keeps the name.
func TestARevertTakesTheNameOfAPPPoEClient(t *testing.T) {
	r := openedWindow(t, takenWan0, takenPPPoE, nil)
	useSession(r, "wan0", instancePlace{})
	require.NoError(t, r.window.Abort("alice"))
	r.wait(t)
	assert.Empty(t, r.sessions)
	assert.Equal(t, TypeDummy, r.k.ifaces["wan0"].linkType, "%v", r.k.log)
	assert.Equal(t, []string{"10.30.0.2/24"}, r.k.addrs["wan0"])
}

// useSession gives r a session of the client name, which has its device in the kernel.
func useSession(r *windowRouter, name string, place instancePlace) *PPPoEClient {
	client := NewPPPoEClient(pppoeConfigIn(place, &r.running.PPPoEClient[0]), nil, loggerPtr.Load())
	r.sessions = map[string]*PPPoEClient{name: client}
	r.k.ifaces[name] = fakeIface{name: name, linkType: "ppp", index: 90, state: LinkStateUp}
	return client
}

// openedOwnedWindow answers a router that ran takenOwned when a window opened. Another component
// made a macvlan of that name in the window.
func openedOwnedWindow(t *testing.T) (r *windowRouter, spec MacvlanSpec) {
	t.Helper()
	r = newCardRouter(t)
	require.NoError(t, r.reload(takenOwned, tx.ReloadApplies))
	require.NoError(t, r.window.Confirmed("alice", time.Hour, false, r.commit(freedBetween)))
	spec = MacvlanSpec{Name: takenMacvlan, Parent: "eth1", MAC: "00:00:5e:00:01:07"}
	require.NoError(t, RegisterOwnedMacvlan(takenOwner, spec))
	t.Cleanup(func() { UnregisterOwnedMacvlan(takenOwner, takenMacvlan) })
	require.NoError(t, r.window.Confirmed("alice", time.Hour, true, r.commit(takenOther)), "%v", r.k.log)
	require.Equal(t, zeTypeMacvlan, r.k.ifaces[takenMacvlan].linkType)
	return r, spec
}

// VALIDATES: a revert deletes the macvlan that another component of Ze made in the window when the
// earlier config has its name. No pass makes it again until that component registers it again.
// PREVENTS: a revert that is refused for a device of VRRP, and one that fails in the device pass
// because VRRP still has its registration.
//
// MUTATION: drop isOwnedMacvlan from namesOfOthers, or ask there for a name that was free before the
// window, and the revert is refused. Drop yieldOwnedMacvlan from takeOwnedMacvlan, and it fails for
// the name. Drop the delete of the mark from RegisterOwnedMacvlan, and the last assertion fails.
func TestARevertTakesTheNameOfAnOwnedMacvlan(t *testing.T) {
	r, spec := openedOwnedWindow(t)
	require.NoError(t, r.window.Abort("alice"))
	r.wait(t)
	assert.Equal(t, TypeDummy, r.k.ifaces[takenMacvlan].linkType, "%v", r.k.log)
	assert.Equal(t, []string{"10.30.0.2/24"}, r.k.addrs[takenMacvlan])

	// The component has not applied its own config yet, and another pass runs.
	require.NoError(t, r.applySection())
	assert.Equal(t, TypeDummy, r.k.ifaces[takenMacvlan].linkType)

	specs, _ := ownedMacvlans()
	assert.NotContains(t, specs, takenMacvlan)
	require.NoError(t, RegisterOwnedMacvlan(takenOwner, spec))
	specs, _ = ownedMacvlans()
	assert.Contains(t, specs, takenMacvlan, "its owner asked for it again")
}

// VALIDATES: a revert that fails gives the component its macvlan back, and can run again.
// PREVENTS: a window that stays open with no device for VRRP.
//
// MUTATION: drop overOwned from freeNames, and the dummy keeps the name. Drop remakeOwnedMacvlan
// from takeOwnedMacvlan, and its registration has no device when nothing else makes it.
func TestARevertThatFailsGivesTheOwnedMacvlanBack(t *testing.T) {
	r, spec := openedOwnedWindow(t)
	r.refuse = true
	require.ErrorIs(t, r.reload(takenOwned, tx.ReloadReverts), errOtherPluginRefuses)
	assert.Equal(t, zeTypeMacvlan, r.k.ifaces[takenMacvlan].linkType, "%v", r.k.log)
	assert.Equal(t, spec.MAC, r.k.ifaces[takenMacvlan].mac)
	specs, _ := ownedMacvlans()
	assert.Contains(t, specs, takenMacvlan)

	require.NoError(t, r.reload(takenOwned, tx.ReloadReverts))
	assert.Equal(t, TypeDummy, r.k.ifaces[takenMacvlan].linkType)
}

// VALIDATES: a commit of the operator does not get the name of a macvlan of another component.
// PREVENTS: a commit that takes the device of VRRP away.
//
// MUTATION: merge namesOfOthers into takenNames for each commit, and drop the owner test of
// refuseOwnedDevices.
func TestACommitIsRefusedTheNameOfAnOwnedMacvlan(t *testing.T) {
	r, _ := openedOwnedWindow(t)
	writes := len(r.k.log)
	assertBondOperErr(t, r.reload(takenOwned, tx.ReloadApplies), takenOwner, "delete interface dummy "+takenMacvlan)
	assert.Len(t, r.k.log, writes)
	assert.Equal(t, zeTypeMacvlan, r.k.ifaces[takenMacvlan].linkType)
}

// VALIDATES: a VLAN of the config that somebody replaced by hand is not deleted by a commit that
// gives its name to another kind: the verify refuses it, with the command to type.
// PREVENTS: a commit that deletes a network card, or a VLAN over another card.
//
// MUTATION: answer true for a held network card from isMade, and "a network card" is accepted. Drop
// the test of the parent from it, and the other one is.
func TestAVLANIsKnownByItsKindAndItsParent(t *testing.T) {
	replaced := `{"interface":{"backend":"test","dummy":{` + ruleDum0 + `,"eth1.5":{}},` + freedCards + `}}`
	for name, by := range map[string]fakeIface{
		"a network card":          {linkType: linkTypeDevice},
		"a VLAN over another one": {linkType: linkTypeVLAN, parentIndex: 4},
	} {
		t.Run(name, func(t *testing.T) {
			r := newCardRouter(t)
			require.NoError(t, r.reload(freedVLAN, tx.ReloadApplies))
			require.NoError(t, r.k.DeleteInterface("eth1.5"))
			by.name, by.index, by.state = "eth1.5", 50, LinkStateUp
			r.k.ifaces["eth1.5"] = by
			writes := len(r.k.log)
			assertBondOperErr(t, r.reload(replaced, tx.ReloadApplies),
				"interface eth1.5: this commit changes it from vlan to dummy", "ip link delete eth1.5")
			assert.Len(t, r.k.log, writes, "nothing is written")
		})
	}
}

// VALIDATES: a commit of the operator that gives the name of an interface or of a PPPoE client to a
// network instance is refused at the verify. The revert of a window that made the interface takes
// the name back (TestARevertExchangesAnInstanceAndAnInterface).
// PREVENTS: an interface that a commit deletes with no word, and a commit that fails half way.
//
// MUTATION: skip linkTypeVRF in refuseKindChange whatever comesBack says.
func TestAnInterfaceDoesNotBecomeAnInstance(t *testing.T) {
	for name, tc := range map[string]struct{ from, instance, problem, fix string }{
		"a bridge": {freedWith(`"bridge":{"red":{"member":["eth1"]}}`), "red",
			"interface red: this commit changes it from bridge to network instance", "delete interface bridge red"},
		"a PPPoE client": {takenPPPoE, "wan0",
			"interface wan0: this commit changes it from pppoe-client to network instance", "delete interface pppoe-client wan0"},
		"the port of a cross-connect": {ruleCross, "pb",
			"interface pb: this commit changes it from cross-connect to network instance", "delete interface cross-connect x"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newCardRouter(t)
			r.networks = map[string]string{freedBetween: ruleInstance(tc.instance, "1001", "dum0")}
			require.NoError(t, r.reload(tc.from, tx.ReloadApplies))
			before, writes := r.k.state(), len(r.k.log)
			assertBondOperErr(t, r.reload(freedBetween, tx.ReloadApplies), tc.problem, tc.fix)
			assert.Len(t, r.k.log, writes, "nothing is written")
			assert.Equal(t, before, r.k.state())
		})
	}
}
