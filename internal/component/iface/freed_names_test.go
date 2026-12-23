// Design: docs/architecture/config/apply-ordering.md -- a config that comes back takes its device names back
// Related: freed_names.go -- the code under test
// Related: adoption_test.go -- windowRouter, which verifies, plans and applies each reload

package iface

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	tx "github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	freedCards = `"ethernet":{"eth1":{},"eth2":{}}`
	freedUnit  = `"unit":{"default":{"ipv4":{"address":"10.30.0.2/24"}}}`
	// freedBond has a bond with the name and the address of the port pb.
	freedBond = `{"interface":{"backend":"test","dummy":{` + ruleDum0 + `},` + freedCards +
		`,"bond":{"pb":{"member":["eth1"],` + freedUnit + `}}}}`
	freedDummy = `{"interface":{"backend":"test","dummy":{` + ruleDum0 + `,"pb":{` + freedUnit + `}},` + freedCards + `}}`
	freedVLAN  = `{"interface":{"backend":"test","dummy":{` + ruleDum0 + `},"ethernet":{"eth1":{"unit":{"5":{"vlan-id":"5"}}},"eth2":{}}}}`

	// freedBetween has none of these names. The first commit of a window goes there.
	freedBetween = `{"interface":{"backend":"test","dummy":{` + ruleDum0 + `},` + freedCards + `}}`
)

func freedWith(kind string) string {
	return `{"interface":{"backend":"test","dummy":{` + ruleDum0 + `},` + freedCards + `,` + kind + `}}`
}

// openedWindow answers a router that ran earlier when a window opened, and whose second commit
// in it made made. The first one only took away what earlier had.
func openedWindow(t *testing.T, earlier, made string, networks map[string]string) *windowRouter {
	t.Helper()
	r := newWindowRouter(t, nil,
		fakeIface{name: "eth1", linkType: zeTypeEthernet, index: 3, state: LinkStateUp},
		fakeIface{name: "eth2", linkType: zeTypeEthernet, index: 4, state: LinkStateUp})
	r.networks = networks
	require.NoError(t, r.reload(earlier, tx.ReloadApplies))
	require.NoError(t, r.window.Confirmed("alice", time.Hour, false, r.commit(freedBetween)))
	require.NoError(t, r.window.Confirmed("alice", time.Hour, true, r.commit(made)), "%v", r.k.log)
	return r
}

// VALIDATES: the end of a confirmed-commit window brings the earlier config back when a commit of
// the window made an interface with one of its device names, whatever the kind of either is.
// PREVENTS: a revert that is refused by what the window itself did, so that the operator does not
// get the router back.
//
// MUTATION: drop the loop over the record from judgeNames, and the revert of each cross-connect is
// refused at the verify. Drop freeNames from applyConfigPass, and every case but "a bridge, for the
// other end of a veth" fails, because its device is there already. Drop freed.wants.maker from
// remadeDevices, and that one fails: ve0 is made before ve1 is gone.
func TestARevertTakesTheNamesOfTheWindowBack(t *testing.T) {
	vlanPort := freedWith(`"cross-connect":{"x":{"port":{"pa":{},"eth1.5":{}}}}`)
	bridge := freedWith(`"bridge":{"x0":{` + freedUnit + `}}`)
	for name, tc := range map[string]struct {
		earlier, made string
		pair          [2]string
	}{
		"a dummy":                               {ruleCross, freedDummy, [2]string{"pa", "pb"}},
		"a bridge":                              {ruleCross, freedWith(`"bridge":{"pb":{"member":["eth1"],` + freedUnit + `}}`), [2]string{"pa", "pb"}},
		"a bond":                                {ruleCross, freedBond, [2]string{"pa", "pb"}},
		"a tunnel":                              {ruleCross, freedWith(`"tunnel":{"pb":{` + ruleGRE + `,` + freedUnit + `}}`), [2]string{"pa", "pb"}},
		"a veth":                                {ruleCross, freedWith(`"veth":{"pb":{"peer":"ve1"}}`), [2]string{"pa", "pb"}},
		"the other end of a veth":               {ruleCross, freedWith(`"veth":{"ve0":{"peer":"pb"}}`), [2]string{"pa", "pb"}},
		"a VLAN":                                {vlanPort, freedVLAN, [2]string{"eth1.5", "pa"}},
		"a bridge, for the other end of a veth": {ruleVeth, freedWith(`"bridge":{"ve1":{}}`), [2]string{"ve0", "ve1"}},
		"a bond, for a bridge":                  {bridge, freedWith(`"bond":{"x0":{"member":["eth1"]}}`), [2]string{}},
	} {
		t.Run(name, func(t *testing.T) {
			r := openedWindow(t, tc.earlier, tc.made, nil)
			require.NoError(t, r.window.Abort("alice"))
			r.wait(t)
			if tc.pair[0] == "" {
				assert.Equal(t, TypeBridge, r.k.ifaces["x0"].linkType)
				assert.Equal(t, []string{"10.30.0.2/24"}, r.k.addrs["x0"])
			} else {
				requirePair(t, r.k, tc.pair[0], tc.pair[1], "", "")
			}
			if tc.earlier == ruleCross {
				assert.Equal(t, []string{"10.30.0.2/24"}, r.k.addrs["pb"])
			}
			assert.Zero(t, r.k.ifaces["eth1"].masterIndex, "eth1 is a port of nothing: %v", r.k.log)
		})
	}
}

// VALIDATES: the restore after a commit that was rejected once it had applied takes the names back
// as the end of a window does.
// PREVENTS: a rejected commit that stays, because its own interface has the name of a port.
//
// MUTATION: drop record.last from judgeNames.
func TestTheRestoreOfARejectedCommitTakesTheNamesBack(t *testing.T) {
	r := newWindowRouter(t, nil)
	require.NoError(t, r.reload(ruleCross, tx.ReloadApplies))
	require.NoError(t, r.reload(rulePortGone, tx.ReloadApplies))
	adoptions.Load().since = nil // Only what the last commit did counts here.
	require.NoError(t, r.reload(ruleCross, tx.ReloadRejected))
	requirePair(t, r.k, "pa", "pb", "", "")
}

// VALIDATES: a commit of the operator that wants the name is refused as before, also in the window,
// and before the first change of the kernel.
// PREVENTS: a commit that deletes an interface with no word, and one that fails half way.
//
// MUTATION: answer nil from settleNames, and the commit fails at the configure operation.
func TestACommitOfTheOperatorIsStillRefusedTheName(t *testing.T) {
	r := openedWindow(t, ruleCross, freedBond, nil)
	writes := len(r.k.log)
	assertBondOperErr(t, r.reload(ruleCross, tx.ReloadApplies),
		"interface cross-connect x port pb: a device pb is there already", "delete interface bond pb")
	assert.Len(t, r.k.log, writes, "nothing is written")
	assert.Equal(t, TypeBond, r.k.ifaces["pb"].linkType)
}

// VALIDATES: a revert leaves a device that somebody else made in the window, also one that a commit
// of the window took over, and names it.
// PREVENTS: the end of a window that deletes a device of the operator.
//
// MUTATION: drop the test of was from freedNames, and "taken over" is accepted.
func TestARevertLeavesADeviceTheWindowDidNotMake(t *testing.T) {
	for name, takenOver := range map[string]bool{"in no config": false, "taken over": true} {
		t.Run(name, func(t *testing.T) {
			r := newWindowRouter(t, nil)
			require.NoError(t, r.reload(ruleCross, tx.ReloadApplies))
			require.NoError(t, r.window.Confirmed("alice", time.Hour, false, r.commit(ruleNoCard)))
			require.NoError(t, r.k.CreateDummy("pb"))
			if takenOver {
				require.NoError(t, r.window.Confirmed("alice", time.Hour, true, r.commit(rulePortGone)))
			}
			require.ErrorContains(t, r.reload(ruleCross, tx.ReloadReverts),
				"interface cross-connect x port pb: a device pb is there already")
			assert.Equal(t, TypeDummy, r.k.ifaces["pb"].linkType)
		})
	}
}

// VALIDATES: a network instance and an interface that had one name in the two configs change
// places when the earlier config comes back. A port of the bond that goes is in the instance.
// PREVENTS: a revert that the interface component refuses for the VRF device it made itself, or
// that the placement refuses for the bond of the window.
//
// MUTATION: drop freeNames from applyPlaceInterfaces, and "the instance comes back for a bond" is
// refused.
// Drop the test of linkTypeVRF from releaseRemovedBondMembers, and eth1 is out of red. Drop the
// test of freed from refuseOwnedDevices, and "the instance goes" is refused.
func TestARevertExchangesAnInstanceAndAnInterface(t *testing.T) {
	bond := freedWith(`"bond":{"red":{"member":["eth1"]}}`)
	for kind, made := range map[string]string{"a bond": bond, "a bridge": freedWith(`"bridge":{"red":{"member":["eth1"]}}`)} {
		t.Run("the instance comes back for "+kind, func(t *testing.T) {
			earlier := freedWith(`"bridge":{"br7":{}}`)
			r := openedWindow(t, earlier, made, map[string]string{earlier: ruleInstance("red", "1001", "dum0", "eth1")})
			require.NoError(t, r.window.Abort("alice"))
			r.wait(t)
			assert.Equal(t, uint32(1001), r.k.tables["red"], "%v", r.k.log)
			for _, member := range []string{"dum0", "eth1"} {
				assert.Equal(t, "red", r.k.nameOf(r.k.ifaces[member].masterIndex), "%s: %v", member, r.k.log)
			}
		})
	}
	t.Run("the instance goes", func(t *testing.T) {
		made := freedWith(`"bridge":{"br7":{}}`)
		r := openedWindow(t, bond, made, map[string]string{made: ruleInstance("red", "1001", "dum0")})
		require.Equal(t, uint32(1001), r.k.tables["red"])
		require.NoError(t, r.window.Abort("alice"))
		r.wait(t)
		assert.Equal(t, TypeBond, r.k.ifaces["red"].linkType)
		assert.NotContains(t, r.k.tables, "red")
		assert.Equal(t, "red", r.k.nameOf(r.k.ifaces["eth1"].masterIndex))
		assert.Zero(t, r.k.ifaces["dum0"].masterIndex)
	})
}

// VALIDATES: when another plugin refuses the revert, the interface of the window is back with its
// port and its address, and the revert can run again.
// PREVENTS: a revert that fails and leaves neither config.
//
// MUTATION: drop freeNames from applyConfigPass, and pb is not back.
func TestARevertThatFailsLeavesTheInterfaceOfTheWindow(t *testing.T) {
	r := openedWindow(t, ruleCross, freedBond, nil)
	r.refuse = true
	require.ErrorIs(t, r.reload(ruleCross, tx.ReloadReverts), errOtherPluginRefuses)
	assert.Equal(t, TypeBond, r.k.ifaces["pb"].linkType)
	assert.Equal(t, "pb", r.k.nameOf(r.k.ifaces["eth1"].masterIndex))
	assert.Equal(t, []string{"10.30.0.2/24"}, r.k.addrs["pb"])
	assert.NotContains(t, r.k.ifaces, "pa")

	require.NoError(t, r.reload(ruleCross, tx.ReloadReverts))
	requirePair(t, r.k, "pa", "pb", "", "")
}

// VALIDATES: the undo of one deletion makes the interface again with its VLAN, its port and its
// state, before any other operation runs.
// PREVENTS: a revert that fails between its operations, and leaves the bond without its port.
//
// MUTATION: drop givePorts from giveBack, and eth1 is free. Drop the loop over parents from remake, and
// pb.7 is gone.
func TestTheUndoOfAFreedNameMakesTheWholeInterface(t *testing.T) {
	const bond = `{"interface":{"backend":"test",` + freedCards + `,"bond":{"pb":{"member":["eth1"],"unit":{"7":{"vlan-id":"7"}}}}}}`
	r := newWindowRouter(t, nil, fakeIface{name: "eth1", linkType: zeTypeEthernet, index: 3, state: LinkStateUp})
	require.NoError(t, r.reload(bond, tx.ReloadApplies))
	require.Contains(t, r.k.ifaces, "pb.7")
	r.running.setSpared(heldInterfaces{}, true)

	journal := sdk.NewJournal()
	require.NoError(t, freeNames(parsedConfig(t, ruleCross, networkNone), r.running, r.k, journal))
	require.NotContains(t, r.k.ifaces, "pb")
	require.Empty(t, journal.Rollback())

	assert.Equal(t, LinkStateUp, r.k.ifaces["pb"].state)
	assert.Equal(t, "pb", r.k.nameOf(r.k.ifaces["eth1"].masterIndex))
	assert.Contains(t, r.k.ifaces, "pb.7")
}

// VALIDATES: a device that somebody deletes after freeNames listed it counts as gone. The undo does
// not make it again.
// PREVENTS: a revert that fails because the device it wants to delete is not there.
//
// MUTATION: call b.DeleteInterface in freeNames, and it fails. Drop the test of removed, and the
// undo makes pb.
func TestAFreedNameThatIsGoneAlreadyIsFree(t *testing.T) {
	r := newWindowRouter(t, nil)
	require.NoError(t, r.reload(rulePortGone, tx.ReloadApplies))
	r.running.setSpared(heldInterfaces{}, true)
	journal := sdk.NewJournal()
	raced := &goneAfterListing{ruleKernel: r.k, device: "pb"}
	require.NoError(t, freeNames(parsedConfig(t, ruleCross, networkNone), r.running, raced, journal))
	require.Empty(t, journal.Rollback())
	assert.NotContains(t, r.k.ifaces, "pb")
}

// goneAfterListing is a kernel where somebody deletes device right after the first listing.
type goneAfterListing struct {
	*ruleKernel
	device string
}

func (k *goneAfterListing) ListInterfaces() ([]InterfaceInfo, error) {
	infos, err := k.ruleKernel.ListInterfaces()
	delete(k.ifaces, k.device)
	return infos, err
}

// VALIDATES: a name is taken back only from a device that the commits made and that the config
// that goes describes.
// PREVENTS: a revert that deletes a device of the operator or of another program.
//
// MUTATION: drop the test of now or of was from freedNames, and the case of that name answers pb.
func TestFreedNamesAreThoseTheCommitsMade(t *testing.T) {
	pair := heldInterfaces{"pa": {kind: TypeVeth, peer: "pb"}, "pb": {kind: TypeVeth, peer: "pa"}}
	dummy := heldInterfaces{"pb": {kind: TypeDummy}}
	for name, tc := range map[string]struct {
		goes     string
		was, now heldInterfaces
		freed    bool
	}{
		"the pair was there":              {goes: rulePortGone, was: pair, now: dummy, freed: true},
		"the name was free":               {goes: rulePortGone, was: heldInterfaces{}, now: dummy, freed: true},
		"nobody read the kernel":          {goes: rulePortGone, was: pair, freed: true},
		"was: the dummy of somebody":      {goes: rulePortGone, was: dummy, now: dummy},
		"was: a bridge of somebody":       {goes: rulePortGone, was: heldInterfaces{"pb": {kind: TypeBridge}}, now: dummy},
		"now: a bridge of somebody":       {goes: rulePortGone, was: pair, now: heldInterfaces{"pb": {kind: TypeBridge}}},
		"the pair is a cross-connect too": {goes: ruleCrossC, was: pair, now: pair},
		"nothing has the name":            {goes: ruleNoCard, was: pair, now: heldInterfaces{}},
	} {
		t.Run(name, func(t *testing.T) {
			back, goes := parsedConfig(t, ruleCross, networkNone), parsedConfig(t, tc.goes, networkNone)
			freed := back.freedNames(goes, tc.was, tc.now, nil, nil)
			if !tc.freed {
				assert.Empty(t, freed)
				return
			}
			assert.Equal(t, map[string]freedName{"pb": {
				has:   madeDevice{maker: "pb", kind: TypeDummy},
				wants: madeDevice{maker: "pa", kind: TypeVeth, peer: "pa"},
			}}, freed)
		})
	}
	owned := heldInterfaces{"red": {kind: linkTypeVRF, owner: networkinstance.InstanceListKey}}
	assert.True(t, owned.isMade("red", madeDevice{kind: linkTypeVRF}))
	assert.False(t, owned.isMade("red", madeDevice{kind: TypeDummy}))
}
