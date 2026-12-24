package iface

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// VALIDATES: a VLAN that placeInterfaces deletes is back after the undo in its instance, with
// its state and its addresses, whether the config before names it or, at a start, none does.
// PREVENTS: a VLAN that an operator set down and that carries packets after a failed commit,
// and one that is lost when the first apply after a start fails.
//
// MUTATION: drop the SetAdminDown of a device that was down from rebuildAsItWas, and the VLAN
// that was down is up. Drop openParents from remake, and with its parent down it is not back.
func TestDroppedVLANIsBackAsItWas(t *testing.T) {
	change := ruleChanges()["the last instance and its members go"]
	for _, tc := range []struct {
		name string
		down []string
	}{
		{"both up", nil},
		{"the VLAN down", []string{"eth0.200"}},
		{"both down", []string{"eth0"}},
	} {
		for _, start := range []bool{false, true} {
			name := tc.name
			if start {
				name += " at a start"
			}
			t.Run(name, func(t *testing.T) {
				r := startRule(t, &change)
				for _, device := range tc.down {
					require.NoError(t, r.k.SetAdminDown(device))
				}
				before := sortedState(r.k.state())
				previous := r.running
				if start {
					previous = nil
				}
				journal := sdk.NewJournal()
				_, err := placeInterfaces(r.candidate, previous, r.k, journal)
				require.NoError(t, err)
				require.NotContains(t, r.k.ifaces, "eth0.200")
				assert.Empty(t, journal.Rollback())
				assert.Equal(t, before, sortedState(r.k.state()), "%v", r.k.log)
			})
		}
	}
}

// VALIDATES: the first apply after a start sets up a VLAN of an instance that is down over a
// parent that is up. A later apply leaves it as it is.
// PREVENTS: a VLAN that stays down for good because Ze ended between two steps of a move.
//
// MUTATION: drop the test of isVLAN from portMoves.raise, and the start leaves it down. Drop
// the one of previous, and the later apply sets it up.
func TestStartRaisesAMemberVLAN(t *testing.T) {
	red := ruleInstance("red", "1001", "dum0", "dum5", "eth0", "eth0.200", "tun0", "tun1")
	for _, start := range []bool{true, false} {
		r := startRule(t, &instanceChange{active: ruleFull, candidate: ruleFull, from: red, to: red})
		require.NoError(t, r.k.SetAdminDown("eth0.200"))
		previous, want := r.running, LinkStateDown
		if start {
			previous, want = nil, LinkStateUp
		}
		errs, _ := applyConfigPass(r.candidate, previous, r.k)
		require.Empty(t, errs)
		assert.Equal(t, want, r.k.ifaces["eth0.200"].state, "start %v", start)
	}
}

// VALIDATES: the first apply after a start sets up a VLAN of the default instance that is down. A
// later apply leaves it as it is.
// PREVENTS: a VLAN that an earlier Ze made in VPP, down, and that drops every packet for good.
//
// MUTATION: drop the loop over the units after ensureDeviceAdminUp in applyConfigPass, or its test
// of previous.
func TestStartRaisesAVLANThatWasThere(t *testing.T) {
	for _, start := range []bool{true, false} {
		b := &fakeBackend{ifaces: map[string]fakeIface{
			"eth0":     {name: "eth0", linkType: "device", index: 2, state: LinkStateUp},
			"eth0.100": {name: "eth0.100", linkType: "vlan", index: 3, parentIndex: 2, state: LinkStateDown},
		}}
		b.ensureMaps()
		cfg := vppPorts(portWith("eth0", portAddress, vlanAddress))
		previous, want := cfg, LinkStateDown
		if start {
			previous, want = nil, LinkStateUp
		}
		errs, _ := applyConfigPass(cfg, previous, b)
		require.Empty(t, errs)
		assert.Equal(t, want, b.ifaces["eth0.100"].state, "start %v", start)
	}
}

// VALIDATES: a device that moves loses each address that the config does not give it before
// its master changes, and the undo adds them again. The kernel looks after its link-local
// address, and the session of a PPPoE client after its own. A lease stays in its instance
// when only the table changes.
// PREVENTS: an address of the default instance in a named one after a start, and a DHCP
// client whose address goes away under it.
//
// MUTATION: drop the test of the link-local address from heldAddresses, and fe80::1/64 is
// removed. Drop leased from staleAddresses, and "another table" removes the lease. Drop the
// test of sessions, and the session loses its address.
func TestMovingDeviceLeavesItsAddresses(t *testing.T) {
	const lease, byHand = "192.0.2.10/24", "10.9.9.9/24"
	none, red := instancesConfig(t), instancesConfig(t, instance("red", 1001, "eth0"))
	session := instancesConfig(t, instance("red", 1001, "ppp-wan"))
	session.PPPoEClient = []pppoeClientEntry{{Name: "ppp-wan"}}
	for _, tc := range []struct {
		name          string
		device        string
		previous, cfg *ifaceConfig
		want          []string
	}{
		{"to an instance", "eth0", none, red, []string{lease, byHand}},
		{"another table", "eth0", red, instancesConfig(t, instance("red", 1002, "eth0")), []string{byHand}},
		{"a PPPoE session", "ppp-wan", none, session, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.NoError(t, RegisterLeasedAddresses(tc.device, "test-move", []string{lease}))
			t.Cleanup(func() { UnregisterLeasedAddresses("test-move") })
			k := newRuleKernel(t, append(instanceLinks(), fakeIface{name: "ppp-wan", linkType: "ppp", index: 9, state: LinkStateUp})...)
			k.place(tc.previous, nil, nil)
			k.addrs[tc.device] = []string{"fe80::1/64", lease, byHand}
			k.log = nil

			journal := sdk.NewJournal()
			_, err := placeInterfaces(tc.cfg, tc.previous, k, journal)
			require.NoError(t, err)
			var removed []string
			for _, write := range k.log {
				if address, found := strings.CutPrefix(write, "unaddress "+tc.device+" "); found {
					removed = append(removed, address)
				}
			}
			assert.Equal(t, tc.want, removed)
			assert.Empty(t, journal.Rollback())
			assert.Subset(t, k.addrs[tc.device], []string{lease, byHand})
		})
	}
}

// VALIDATES: a commit lists the interfaces once for all that it removes, when none has a master.
// PREVENTS: a router with no instance that reads every interface for each one it deletes.
//
// MUTATION: drop the test of MasterIndex from readRemoved, the test of hasInstances from
// removeWhole, or the test of removals from beforeRemovals, and there are more reads.
func TestRemoveInterfaceReadsOneInterface(t *testing.T) {
	none := instancesConfig(t)
	k := newRuleKernel(t,
		fakeIface{name: "dum0", linkType: "dummy", index: 4, state: LinkStateUp},
		fakeIface{name: "br0", linkType: "bridge", index: 5, state: LinkStateUp})
	for name, kind := range map[string]string{"dum0": TypeDummy, "br0": TypeBridge} {
		op := ifaceInterfaceOperation(operationRemoveInterface, name, kind)
		_, err := applyResourceOperation(&op, none, none, k)
		require.NoError(t, err)
		assert.NotContains(t, k.ifaces, name)
	}
	assert.Equal(t, 1, k.reads)
}
