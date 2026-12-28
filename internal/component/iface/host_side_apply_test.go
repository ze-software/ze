// Design: docs/architecture/iface/management.md -- the Linux side of a data-plane interface
// Related: host_side_apply.go -- hostSidePass, the steps these tests order
// Related: host_side_settings.go -- the two kernel settings of a Linux side
// Related: host_side_fake_test.go -- hostSideVPP

package iface

import (
	"errors"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sysctlevents "github.com/ze-software/ze/internal/component/sysctl/events"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/report"
	sysctlreg "github.com/ze-software/ze/internal/core/sysctl"
)

const (
	portAddress = "192.0.2.1/24"
	vlanAddress = "198.51.100.1/24"
	lateAddress = "203.0.113.1/24"
)

var errHostSideTest = errors.New("fake vpp: refused")

// portWith answers an Ethernet port with address, and with VLAN 100 when vlan is an address.
func portWith(name, address, vlan string) ifaceEntry {
	e := ifaceEntry{Name: name}
	if address != "" {
		e.Units = append(e.Units, unitEntry{Label: "default", Addresses: []string{address}})
	}
	if vlan != "" {
		e.Units = append(e.Units, unitEntry{Label: "v100", VLANID: 100, Addresses: []string{vlan}})
	}
	return e
}

func vppPorts(ports ...ifaceEntry) *ifaceConfig {
	return &ifaceConfig{Backend: vppBackendName, Ethernet: ports}
}

func bondOf(members ...string) []bondEntry {
	return []bondEntry{{Name: "bond0", Spec: defaultBondSpec("bond0"), Members: members}}
}

func (v *hostSideVPP) pairs() []string { return slices.Sorted(maps.Keys(v.lcpPairs)) }

// everyKindOnVPP has one interface of each kind that gets a Linux side.
func everyKindOnVPP() *ifaceConfig {
	cfg := tunnelTestConfig("192.0.2.9")
	cfg.Backend = vppBackendName
	cfg.Ethernet = []ifaceEntry{portWith("eth0", portAddress, vlanAddress)}
	cfg.Dummy = []ifaceEntry{fakeVPPDummy("dum0", 1500, "10.9.0.1/24")}
	cfg.Wireguard = []wireguardEntry{{
		Name: "wg0", Units: []unitEntry{{Label: "default", Addresses: []string{"10.8.0.1/24"}}},
		Spec: WireguardSpec{Name: "wg0"},
	}}
	return cfg
}

// TestApplyPairsPortsBeforeAddresses applies one interface of each kind.
//
// VALIDATES: AC-5 -- each has its pair before VPP gets its address, so Linux holds the address.
// PREVENTS: an address in VPP that Linux does not have, where BGP cannot open its listener.
// MUTATION: drop the call of hostSidePass.give from applyConfigPass.
func TestApplyPairsPortsBeforeAddresses(t *testing.T) {
	vpp := newHostSideVPP(t, "eth0")

	require.Empty(t, applyConfig(everyKindOnVPP(), nil, vpp))

	for name, address := range map[string]string{
		"eth0": portAddress, "eth0.100": vlanAddress, "dum0": "10.9.0.1/24", "tgre0": "10.0.0.1/30", "wg0": "10.8.0.1/24",
	} {
		assert.Less(t, vpp.at(t, "pair "+name), vpp.at(t, "add "+address+" to "+name))
		assert.Equal(t, []string{address}, vpp.linux[name], "the addresses of %s in Linux", name)
		assert.Equal(t, name, vpp.lcpPairs[name])
	}
}

// TestSecondApplyAsksForNoPair applies one config twice.
//
// VALIDATES: AC-5 -- the second commit makes no pair and writes no kernel setting.
// PREVENTS: a commit that takes the Linux device away and makes it again under a BGP session.
// MUTATION: drop the test of earlier.written from hostSideSettings.write.
func TestSecondApplyAsksForNoPair(t *testing.T) {
	vpp := newHostSideVPP(t, "eth0")
	cfg := everyKindOnVPP()
	require.Empty(t, applyConfig(cfg, nil, vpp))
	vpp.steps = nil

	require.Empty(t, applyConfig(everyKindOnVPP(), cfg, vpp))

	for _, step := range vpp.steps {
		for _, change := range []string{"pair ", "unpair ", "set "} {
			assert.False(t, strings.HasPrefix(step, change), "the second commit asked for %q", step)
		}
	}
}

// TestLinuxNameComesFromTheConfig binds an entry to a device of another name.
//
// VALIDATES: the Linux device has the name of the entry, and that of a VLAN follows it.
// PREVENTS: `ip link` showing a name that the configuration does not have.
// MUTATION: use the device for HostName in hostSideTrees.
func TestLinuxNameComesFromTheConfig(t *testing.T) {
	vpp := newHostSideVPP(t, "GigabitEthernet0")
	port := portWith("wan0", portAddress, vlanAddress)
	port.OSName = "GigabitEthernet0"

	require.Empty(t, applyConfig(vppPorts(port), nil, vpp))

	assert.Equal(t, map[string]string{"GigabitEthernet0": "wan0", "GigabitEthernet0.100": "wan0.100"}, vpp.lcpPairs)
}

// TestApplyRenamesPortHostSide renames a port entry that stays bound to the same VPP device via
// os-name, then rolls back a second rename that fails.
//
// VALIDATES: renaming an os-name-bound port replaces its Linux device with the new configured name
// (and its VLAN's), copies existing addresses onto the new Linux device, and rollback restores the
// earlier Linux device name.
// PREVENTS: keeping the old TAP name after renaming a port in config (leaving Linux without the new
// device name and treating Ze's own earlier pair as foreign).
// MUTATION: key stays in hostSidePass.release only by Interface without comparing HostName.
func TestApplyRenamesPortHostSide(t *testing.T) {
	vpp := newHostSideVPP(t, "GigabitEthernet0")
	first := portWith("wan0", portAddress, vlanAddress)
	first.OSName = "GigabitEthernet0"
	running := vppPorts(first)
	require.Empty(t, applyConfig(running, nil, vpp))
	require.Equal(t, map[string]string{"GigabitEthernet0": "wan0", "GigabitEthernet0.100": "wan0.100"}, vpp.lcpPairs)

	renamed := portWith("wan1", portAddress, vlanAddress)
	renamed.OSName = "GigabitEthernet0"
	next := vppPorts(renamed)
	require.Empty(t, applyConfig(next, running, vpp))
	assert.Equal(t, map[string]string{"GigabitEthernet0": "wan1", "GigabitEthernet0.100": "wan1.100"}, vpp.lcpPairs)
	assert.Equal(t, []string{portAddress}, vpp.linux["GigabitEthernet0"])

	// A failed rename puts the previous Linux device name back.
	bad := portWith("wan2", lateAddress, "")
	bad.OSName = "GigabitEthernet0"
	vpp.addAddressErr = map[string]error{addressErrKey("GigabitEthernet0", lateAddress): errHostSideTest}
	require.NotEmpty(t, applyConfig(vppPorts(bad), next, vpp))
	assert.Equal(t, map[string]string{"GigabitEthernet0": "wan1", "GigabitEthernet0.100": "wan1.100"}, vpp.lcpPairs)
}

// TestApplySkipsPairForMembersAndMirrors starts beside a VPP whose ports all have a pair, one of
// them a bond member now and one a mirror destination.
//
// VALIDATES: AC-6 -- neither has a pair, the bond has one, and the commit succeeds.
// PREVENTS: a commit that VPP refuses, because it takes no member that has a pair.
// MUTATION: answer an empty map from hostSideBarred.
func TestApplySkipsPairForMembersAndMirrors(t *testing.T) {
	vpp := newHostSideVPP(t, "eth0", "eth1", "eth2")
	for _, name := range []string{"eth0", "eth1", "eth2"} {
		vpp.lcpPairs[name] = name
	}
	mirrored := portWith("eth0", portAddress, "")
	mirrored.Units[0].MirrorIngress = "eth2"
	cfg := vppPorts(mirrored, portWith("eth1", "", ""), portWith("eth2", "", ""))
	cfg.Bond = bondOf("eth1")

	require.Empty(t, applyConfig(cfg, nil, vpp))

	assert.Equal(t, []string{"bond0", "eth0"}, vpp.pairs())
}

// TestApplyMovesPairWithBondMembership moves a port into a bond and out again.
//
// VALIDATES: AC-7 -- the pair goes before the port is added, and comes back in the commit that
// takes the port out, with the address of that commit.
// PREVENTS: a port that VPP does not add to its bond, or that Linux does not have afterwards.
// MUTATION: call hostSidePass.release after enslaveBondMembers.
func TestApplyMovesPairWithBondMembership(t *testing.T) {
	vpp := newHostSideVPP(t, "eth0", "eth1")
	alone := vppPorts(portWith("eth0", "", ""), portWith("eth1", "", ""))
	alone.Bond = bondOf("eth1")
	member := vppPorts(portWith("eth0", "", ""), portWith("eth1", "", ""))
	member.Bond = bondOf("eth0", "eth1")
	back := vppPorts(portWith("eth0", portAddress, ""), portWith("eth1", "", ""))
	back.Bond = bondOf("eth1")
	require.Empty(t, applyConfig(alone, nil, vpp))
	require.Contains(t, vpp.pairs(), "eth0")

	require.Empty(t, applyConfig(member, alone, vpp))
	assert.Less(t, vpp.at(t, "unpair eth0"), vpp.at(t, "bond eth0"))
	assert.NotContains(t, vpp.pairs(), "eth0")

	require.Empty(t, applyConfig(back, member, vpp))
	assert.Contains(t, vpp.pairs(), "eth0")
	assert.Equal(t, []string{portAddress}, vpp.linux["eth0"])
}

// TestApplyRemovesPairOfDroppedPort takes a port with a VLAN out of the config, and disables it.
//
// VALIDATES: AC-8 -- the pair of the VLAN goes, then that of the port, and VPP keeps the port.
// PREVENTS: Linux deleting the VLAN with the device of its parent, which makes VPP delete it too.
// MUTATION: remove the parents before the VLANs in hostSidePass.release.
func TestApplyRemovesPairOfDroppedPort(t *testing.T) {
	disabled := portWith("eth0", portAddress, vlanAddress)
	disabled.Disable = true
	for name, next := range map[string]*ifaceConfig{"dropped": vppPorts(), "disabled": vppPorts(disabled)} {
		t.Run(name, func(t *testing.T) {
			vpp := newHostSideVPP(t, "eth0")
			running := vppPorts(portWith("eth0", portAddress, vlanAddress))
			require.Empty(t, applyConfig(running, nil, vpp))

			require.Empty(t, applyConfig(next, running, vpp))

			assert.Empty(t, vpp.pairs())
			assert.Less(t, vpp.at(t, "unpair eth0.100"), vpp.at(t, "unpair eth0"))
			assert.Contains(t, vpp.ifaces, "eth0")
		})
	}
}

// TestApplyUndoKeepsEarlierPairs drops one port and adds another in a commit that fails at the
// last address.
//
// VALIDATES: AC-9 -- exactly the pair from before the commit is there, with its address in Linux.
// PREVENTS: a refused commit that leaves a Linux device behind, or a router that lost one.
// MUTATION: drop p.remade from hostSidePass.remove: the pair comes back with no address.
func TestApplyUndoKeepsEarlierPairs(t *testing.T) {
	vpp := newHostSideVPP(t, "eth0", "eth1")
	running := vppPorts(portWith("eth0", portAddress, ""))
	require.Empty(t, applyConfig(running, nil, vpp))
	vpp.addAddressErr = map[string]error{addressErrKey("eth1", lateAddress): errHostSideTest}
	vpp.steps = nil

	require.NotEmpty(t, applyConfig(vppPorts(portWith("eth1", lateAddress, "")), running, vpp))

	vpp.at(t, "unpair eth0")
	vpp.at(t, "pair eth1")
	assert.Equal(t, []string{"eth0"}, vpp.pairs())
	assert.Equal(t, []string{portAddress}, vpp.linux["eth0"])
}

// TestPortPairRefusalKeepsForwarding leaves a port with no pair.
//
// VALIDATES: AC-23 -- the commit succeeds, VPP has the port up with its address and its VLAN, and
// the next commit makes the pairs once the cause is gone.
// PREVENTS: a router that forwards today and does not start after the upgrade.
// MUTATION: answer an error from hostSidePass.ensure for HostSideNone.
func TestPortPairRefusalKeepsForwarding(t *testing.T) {
	vpp := newHostSideVPP(t, "eth0")
	vpp.refused["eth0"] = true
	cfg := vppPorts(portWith("eth0", portAddress, vlanAddress))

	require.Empty(t, applyConfig(cfg, nil, vpp))

	assert.Empty(t, vpp.pairs())
	assert.Equal(t, []string{portAddress}, vpp.addrs["eth0"])
	assert.Equal(t, []string{vlanAddress}, vpp.addrs["eth0.100"])
	assert.Equal(t, LinkStateUp, vpp.adminSet["eth0"])
	assert.True(t, vpp.reasons["eth0"], "the settled apply forgot why the port has no pair")
	assert.Equal(t, []string{"eth0.100"}, vpp.vlansWithout, "the backend cannot name the VLAN to ze doctor")

	delete(vpp.refused, "eth0")
	require.Empty(t, applyConfig(vppPorts(portWith("eth0", portAddress, vlanAddress)), cfg, vpp))
	assert.Equal(t, []string{"eth0", "eth0.100"}, vpp.pairs())
	assert.Equal(t, []string{portAddress}, vpp.linux["eth0"])
	assert.Empty(t, vpp.reasons)
}

// TestRefusedPairOfADummyFailsTheApply leaves a dummy with no pair.
//
// VALIDATES: a pair that VPP refuses for a dummy fails the commit, as before.
// PREVENTS: a loopback that BGP cannot bind, in a commit that reported success.
// MUTATION: drop the error of hostSides.own in the dummy step.
func TestRefusedPairOfADummyFailsTheApply(t *testing.T) {
	vpp := newHostSideVPP(t)
	vpp.refused["dum0"] = true

	errs := applyConfig(earlierVPPConfig(), nil, vpp)

	require.NotEmpty(t, errs)
	assert.NotContains(t, vpp.ifaces, "dum0", "the undo left the dummy")
}

// TestReconnectMakesTheMissingPair connects again to a VPP that still has everything.
//
// VALIDATES: AC-23 -- a connection makes the pair whose cause is gone, with the address in Linux.
// PREVENTS: a port that waits for a commit nobody makes.
// MUTATION: drop the call of giveHostSidesOnConnect.
func TestReconnectMakesTheMissingPair(t *testing.T) {
	vpp := newHostSideVPP(t, "eth0")
	vpp.refused["eth0"] = true
	restartedVPP(t, func(int, *fakeBackend) Backend { return vpp })
	cfg := vppPorts(portWith("eth0", portAddress, ""))
	require.Empty(t, applyConfig(cfg, nil, GetBackend()))
	delete(vpp.refused, "eth0")
	var activeCfg atomic.Pointer[ifaceConfig]
	activeCfg.Store(cfg)

	reconcileOnVPPConnected(&activeCfg)

	assert.Equal(t, []string{portAddress}, vpp.linux["eth0"])
}

// TestReconnectReportsADummyWithoutPair connects to a VPP that refuses the pair of a dummy.
//
// VALIDATES: the finding names the answer of VPP, and goes with the connection that makes the pair.
// PREVENTS: a loopback that BGP cannot bind, and only a log line that says so.
// MUTATION: drop the RaiseWarningFix of hostSidesSubject, or clearHostSidesFailure after it.
func TestReconnectReportsADummyWithoutPair(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	vpp := newHostSideVPP(t)
	restartedVPP(t, func(int, *fakeBackend) Backend { return vpp })
	cfg := earlierVPPConfig()
	require.Empty(t, applyConfig(cfg, nil, GetBackend()))
	delete(vpp.lcpPairs, "dum0")
	vpp.refused["dum0"] = true
	var activeCfg atomic.Pointer[ifaceConfig]
	activeCfg.Store(cfg)

	reconcileOnVPPConnected(&activeCfg)

	found := report.Warnings()
	require.Len(t, found, 1)
	assert.Equal(t, codeDoctorIfaceVPPRestore, found[0].Code)
	assert.Contains(t, found[0].Message, "no pair for dum0")

	delete(vpp.refused, "dum0")
	reconcileOnVPPConnected(&activeCfg)
	assert.Empty(t, report.Warnings())
}

// TestApplyRemovesPairWhenSettingFails refuses the kernel settings of each interface.
//
// VALIDATES: AC-18 -- the commit succeeds, the pairs of a port, its VLAN and a tunnel are gone,
// VPP has their addresses, and the dummy keeps its pair.
// PREVENTS: a Linux device that takes a default route from a router advertisement.
// MUTATION: drop the call of FailHostSide from giveHostSide.
func TestApplyRemovesPairWhenSettingFails(t *testing.T) {
	vpp := newHostSideVPP(t, "eth0")
	for _, name := range []string{"eth0", "tgre0", "dum0"} {
		vpp.settingErr[name] = errHostSideTest
	}

	require.Empty(t, applyConfig(everyKindOnVPP(), nil, vpp))

	assert.Equal(t, []string{"dum0", "wg0"}, vpp.pairs())
	assert.Equal(t, []string{portAddress}, vpp.addrs["eth0"])
	assert.Equal(t, []string{"10.0.0.1/30"}, vpp.addrs["tgre0"])
	assert.True(t, vpp.reasons["dum0"])
}

// TestKernelWithoutIPv6KeepsPairs runs on a kernel with no net.ipv6.conf.
//
// VALIDATES: AC-18 -- the two settings protect against router advertisements, which such a kernel
// ignores. Each interface keeps its pair, and nothing is written.
// PREVENTS: an IPv4 router that loses every Linux side to a setting that has no use.
// MUTATION: drop the test of kernelIPv6Off from hostSideSettings.write.
func TestKernelWithoutIPv6KeepsPairs(t *testing.T) {
	vpp := newHostSideVPP(t, "eth0")
	kernelIPv6Off = func() bool { return true }
	vpp.settingErr["eth0"] = errHostSideTest

	require.Empty(t, applyConfig(vppPorts(portWith("eth0", portAddress, vlanAddress)), nil, vpp))

	assert.Equal(t, []string{"eth0", "eth0.100"}, vpp.pairs())
	assert.Empty(t, vpp.settings)
}

// TestUndoGivesBackAPairThatLostItsSettings starts beside a VPP whose port and VLAN have their
// pairs, cannot write the settings, and then fails.
//
// VALIDATES: AC-9 and AC-18 -- the undo of the commit makes the pairs from before it again.
// PREVENTS: a refused commit that takes a pair away.
// MUTATION: leave hostSideChange.lost empty.
func TestUndoGivesBackAPairThatLostItsSettings(t *testing.T) {
	vpp := newHostSideVPP(t, "eth0")
	require.NoError(t, vpp.CreateVLAN(VLANSpec{Parent: "eth0", VLANID: 100}))
	vpp.lcpPairs["eth0"], vpp.lcpPairs["eth0.100"] = "eth0", "eth0.100"
	vpp.parents["eth0.100"] = "eth0"
	vpp.settingErr["eth0"] = errHostSideTest
	vpp.addAddressErr = map[string]error{addressErrKey("eth0", portAddress): errHostSideTest}

	require.NotEmpty(t, applyConfig(vppPorts(portWith("eth0", portAddress, vlanAddress)), nil, vpp))

	assert.Equal(t, []string{"eth0", "eth0.100"}, vpp.pairs())
}

// TestApplyStopsRouterAdvertisementsOnPair looks at the two kernel settings of a dummy, for each
// one who can write them.
//
// VALIDATES: AC-18 -- both are 0 before the interface goes up. The sysctl component writes in Ze's
// own namespace, and the backend in another one and where no sysctl component runs.
// PREVENTS: a default route on the TAP from a router advertisement.
// MUTATION: drop one leaf from hostSideLeaves, or the call of own after the admin state.
func TestApplyStopsRouterAdvertisementsOnPair(t *testing.T) {
	for _, tt := range []struct {
		name      string
		place     HostSidePlace
		sysctl    bool
		byBackend bool
	}{
		{"own namespace", HostSideOwnNamespace, true, false},
		{"own namespace with no sysctl component", HostSideOwnNamespace, false, true},
		{"named namespace", HostSideNamedNamespace, true, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			vpp := newHostSideVPP(t)
			vpp.place = tt.place
			defaults := map[string]string{}
			if tt.sysctl {
				useDefaultNow(t, func(key, value, source string) error {
					vpp.step("default %s", key)
					defaults[key+" "+source] = value
					return nil
				})
			}

			require.Empty(t, applyConfig(earlierVPPConfig(), nil, vpp))

			if tt.byBackend {
				assert.Equal(t, map[string]string{"dum0 accept_ra": "0", "dum0 autoconf": "0"}, vpp.settings)
				assert.Empty(t, defaults)
				assert.Less(t, vpp.at(t, "set dum0 autoconf"), vpp.at(t, "up dum0"))
				return
			}
			assert.Equal(t, map[string]string{
				"net.ipv6.conf.dum0.accept_ra interface-host-side:dum0": "0",
				"net.ipv6.conf.dum0.autoconf interface-host-side:dum0":  "0",
			}, defaults)
			assert.Empty(t, vpp.settings)
			assert.Less(t, vpp.at(t, "default net.ipv6.conf.dum0.autoconf"), vpp.at(t, "up dum0"))
		})
	}
}

func useDefaultNow(t *testing.T, set sysctlreg.DefaultNow) {
	t.Helper()
	remove, err := sysctlreg.RegisterDefaultNow(set)
	require.NoError(t, err)
	t.Cleanup(remove)
}

// TestDroppedPortGivesItsSettingsBack drops a port whose settings the sysctl component holds.
//
// VALIDATES: the defaults of a device that is gone are withdrawn, by their own source.
// PREVENTS: a device that somebody makes later with that name getting the settings of Ze.
// MUTATION: drop the call of hostSettings.keep from hostSidePass.settle.
func TestDroppedPortGivesItsSettingsBack(t *testing.T) {
	vpp, bus := newHostSideVPP(t, "eth0"), useSysctlBus(t)
	useDefaultNow(t, func(_, _, _ string) error { return nil })
	running := vppPorts(portWith("eth0", portAddress, ""))
	require.Empty(t, applyConfig(running, nil, vpp))
	withdrawn := testEmission{sysctlevents.Namespace, sysctlevents.EventClearSourceDefaults, `{"source":"interface-host-side:eth0"}`}
	require.NotContains(t, bus.emissions, withdrawn)

	require.Empty(t, applyConfig(vppPorts(), running, vpp))

	assert.Contains(t, bus.emissions, withdrawn)
}

// TestPairOfSomebodyElseIsUsedAsItIs applies a port that has a pair Ze did not make, and drops it.
//
// VALIDATES: AC-8 -- the pair stays, no setting of it is written, and a VLAN gets its name from it.
// PREVENTS: Ze changing or deleting the device that an operator made for PPPoE.
// MUTATION: drop the test of Foreign from hostSideSettings.write.
func TestPairOfSomebodyElseIsUsedAsItIs(t *testing.T) {
	vpp := newHostSideVPP(t, "eth0")
	vpp.foreign["eth0"] = "access"
	running := vppPorts(portWith("eth0", portAddress, vlanAddress))

	require.Empty(t, applyConfig(running, nil, vpp))
	assert.Equal(t, map[string]string{"eth0.100": "access.100"}, vpp.lcpPairs)
	assert.NotContains(t, vpp.settings, "eth0 accept_ra")

	require.Empty(t, applyConfig(vppPorts(), running, vpp))
	assert.Empty(t, vpp.lcpPairs)
	assert.Equal(t, "access", vpp.foreign["eth0"])
}

// TestAddressThatLinuxDoesNotGetIsNotOwed ends the pass of a commit that is still open.
//
// VALIDATES: BGP waits for the address of a port that has its Linux side in Ze's namespace, and
// for no address of one that has none, that carries another interface, or that is elsewhere.
// PREVENTS: a listener that waits for ever for an address nobody brings.
// MUTATION: drop the call of withdraw from hostSidePass.ensure.
func TestAddressThatLinuxDoesNotGetIsNotOwed(t *testing.T) {
	for _, tt := range []struct {
		name    string
		prepare func(*hostSideVPP)
		owed    bool
	}{
		{"own namespace", func(*hostSideVPP) {}, true},
		{"no pair", func(v *hostSideVPP) { v.refused["eth0"] = true }, false},
		{"named namespace", func(v *hostSideVPP) { v.place = HostSideNamedNamespace }, false},
		{"out of reach", func(v *hostSideVPP) { v.place = HostSideOutOfReach }, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			useOwedAddresses(t) // Ze runs: a start goes on owing them (TestStartWithholdsWhatACommitWithdraws).
			vpp := newHostSideVPP(t, "eth0")
			tt.prepare(vpp)
			cfg := vppPorts(portWith("eth0", portAddress, vlanAddress))
			addressesOwed.begin(cfg)
			t.Cleanup(addressesOwed.end)
			applyMu.Lock()
			errs, _ := applyConfigPass(cfg, nil, vpp)
			applyMu.Unlock()
			require.Empty(t, errs)

			for _, address := range []string{portAddress, vlanAddress} {
				assert.Equal(t, tt.owed, addressesOwed.owes(netip.MustParsePrefix(address).Addr()), address)
			}
		})
	}
}

// TestVLANNameInUseFailsTheCommit adds a VLAN to a port that has its pair, with a name that
// another Linux device has.
//
// VALIDATES: AC-24 -- the commit is refused before the VLAN is made, and the port keeps its pair.
// PREVENTS: VPP taking the device of somebody else as the Linux side of the VLAN.
// MUTATION: drop the call of RefuseVLANHostName from hostSideCreator.CreateVLAN.
func TestVLANNameInUseFailsTheCommit(t *testing.T) {
	vpp := newHostSideVPP(t, "eth0")
	running := vppPorts(portWith("eth0", portAddress, ""))
	require.Empty(t, applyConfig(running, nil, vpp))
	vpp.taken["eth0.100"] = true

	require.NotEmpty(t, applyConfig(vppPorts(portWith("eth0", portAddress, vlanAddress)), running, vpp))

	assert.False(t, vpp.created["eth0.100"], "the VLAN was made")
	assert.Equal(t, []string{"eth0"}, vpp.pairs())
}

// TestPairThatVPPMadeWithAVLAN adds two VLANs to a port that has its pair, one of them the
// destination of a mirror.
//
// VALIDATES: AC-6 and AC-18 -- a pair that VPP makes with the VLAN gets its two settings, and the
// mirror destination loses it before VPP gets the mirror.
// PREVENTS: a VLAN device that listens to router advertisements because Ze did not make it.
// MUTATION: drop the test of p.barred from hostSideCreator.CreateVLAN, or that of side.Made from
// hostSideSettings.write after a first apply with the VLAN.
func TestPairThatVPPMadeWithAVLAN(t *testing.T) {
	vpp := newHostSideVPP(t, "eth0")
	vpp.autoSubint = true
	running := vppPorts(portWith("eth0", portAddress, ""))
	require.Empty(t, applyConfig(running, nil, vpp))
	port := portWith("eth0", portAddress, vlanAddress)
	port.Units[0].MirrorIngress = "eth0.200"
	port.Units = append(port.Units, unitEntry{Label: "v200", VLANID: 200})

	require.Empty(t, applyConfig(vppPorts(port), running, vpp))

	assert.Equal(t, []string{"eth0", "eth0.100"}, vpp.pairs())
	assert.Equal(t, "0", vpp.settings["eth0.100 accept_ra"])
	assert.Less(t, vpp.at(t, "unpair eth0.200"), vpp.at(t, "mirror eth0 to eth0.200"))
}

// TestPairAfterTheAddress applies a dummy and a port whose addresses VPP has already: an operation
// of the same commit added the first, and an earlier Ze the second.
//
// VALIDATES: AC-11 -- Linux holds the address when the apply ends.
// PREVENTS: a listener that never opens, because VPP copies no address that was there before.
// MUTATION: drop the call of FinishHostSides from hostSidePass.give.
func TestPairAfterTheAddress(t *testing.T) {
	vpp := newHostSideVPP(t, "eth0")
	cfg := vppPorts(portWith("eth0", portAddress, ""))
	cfg.Dummy = []ifaceEntry{fakeVPPDummy("dum0", 1500, lateAddress)}
	require.NoError(t, vpp.fakeBackend.CreateDummy("dum0"))
	vpp.addrs["dum0"], vpp.addrs["eth0"] = []string{lateAddress}, []string{portAddress}

	require.Empty(t, applyConfig(cfg, nil, vpp))

	assert.Equal(t, []string{lateAddress}, vpp.linux["dum0"])
	assert.Equal(t, []string{portAddress}, vpp.linux["eth0"])
}

// TestUndoPairsARemadeInterface fails a commit after it deleted an interface of the running
// config: a tunnel that it changes, and a dummy that it drops beside one VPP does not delete.
//
// VALIDATES: AC-9 -- the interface that the undo makes again has its pair.
// PREVENTS: a tunnel or a dummy that forwards after a refused commit and that BGP cannot bind.
// MUTATION: drop the call of remakeHostSide from the undo of the tunnel step, or from
// recreateManagedInterface.
func TestUndoPairsARemadeInterface(t *testing.T) {
	t.Run("a changed tunnel", func(t *testing.T) {
		vpp := newHostSideVPP(t)
		running, next := tunnelTestConfig("192.0.2.9"), tunnelTestConfig("192.0.2.10")
		running.Backend, next.Backend = vppBackendName, vppBackendName
		require.Empty(t, applyConfig(running, nil, vpp))
		vpp.addAddressErr = map[string]error{addressErrKey("tgre0", "10.0.0.1/30"): errHostSideTest}

		require.NotEmpty(t, applyConfig(next, running, vpp))

		assert.Equal(t, "192.0.2.9", vpp.tunnels["tgre0"].RemoteAddress)
		assert.Equal(t, []string{"tgre0"}, vpp.pairs())
	})
	t.Run("a dropped dummy", func(t *testing.T) {
		vpp := newHostSideVPP(t)
		running := earlierVPPConfig()
		running.Dummy = append(running.Dummy, fakeVPPDummy("dum1", 1500, newAddress))
		require.Empty(t, applyConfig(running, nil, vpp))
		vpp.deleteErr["dum1"] = errHostSideTest

		require.NotEmpty(t, applyConfig(&ifaceConfig{Backend: vppBackendName}, running, vpp))

		assert.True(t, vpp.deleted["dum0"], "the commit did not reach the delete")
		assert.Equal(t, []string{"dum0", "dum1"}, vpp.pairs())
		assert.Equal(t, []string{earlierAddress}, vpp.linux["dum0"])
	})
}

// TestBondMadeAgainKeepsItsPair changes the hash policy of a bond, which VPP cannot do in place.
//
// VALIDATES: the bond that the reload made again has its pair, with its settings.
// PREVENTS: a bond with no Linux device after a commit of one leaf.
// MUTATION: drop remakeOwnedHostSide from runBondVPPRecreateReload.
func TestBondMadeAgainKeepsItsPair(t *testing.T) {
	vpp := newHostSideVPP(t, "eth0")
	running := vppPorts(portWith("eth0", "", ""))
	running.Bond = bondOf("eth0")
	require.Empty(t, applyConfig(running, nil, vpp))
	next := vppPorts(portWith("eth0", "", ""))
	next.Bond = bondOf("eth0")
	next.Bond[0].Spec.HashPolicy, next.Bond[0].Spec.HashPolicySet = BondHashPolicyLayer34, true
	clear(vpp.settings)

	require.Empty(t, applyConfig(next, running, vpp))

	assert.True(t, vpp.deleted["bond0"], "the reload did not make the bond again")
	assert.Equal(t, []string{"bond0"}, vpp.pairs())
	assert.Equal(t, "0", vpp.settings["bond0 accept_ra"])
}

type vppWithMirroredInstances struct {
	*hostSideVPP
	mainTable  uint32
	vrfTables  map[uint32]string
	bindings   map[string]uint32
	tapCreates func(hostName string)
}

func (v *vppWithMirroredInstances) SetMainTableID(id uint32) { v.mainTable = id }
func (v *vppWithMirroredInstances) MainTableID() uint32      { return v.mainTable }
func (v *vppWithMirroredInstances) ListInstanceTables() ([]InstanceTable, error) {
	var out []InstanceTable
	for id, name := range v.vrfTables {
		out = append(out, InstanceTable{TableID: id, Name: name}, InstanceTable{TableID: id, IsIP6: true, Name: name})
	}
	return out, nil
}
func (v *vppWithMirroredInstances) EnsureInstanceTable(id uint32, name string) error {
	if v.vrfTables == nil {
		v.vrfTables = make(map[uint32]string)
	}
	v.vrfTables[id] = name
	return nil
}
func (v *vppWithMirroredInstances) DeleteInstanceTable(id uint32) error {
	delete(v.vrfTables, id)
	return nil
}
func (v *vppWithMirroredInstances) ListInterfaceTableBindings() ([]InterfaceTableBinding, error) {
	var out []InterfaceTableBinding
	infos, err := v.hostSideVPP.ListInterfaces()
	if err != nil {
		return nil, err
	}
	for i := range infos {
		name := infos[i].Name
		t := v.bindings[name]
		out = append(out, InterfaceTableBinding{Name: name, OsName: name, Table4: t, Table6: t})
	}
	return out, nil
}
func (v *vppWithMirroredInstances) SetInterfaceTable(name string, id uint32) error {
	if v.bindings == nil {
		v.bindings = make(map[string]uint32)
	}
	v.bindings[name] = id
	return nil
}
func (v *vppWithMirroredInstances) TableCreatorIn(_ uint32, _ func(string) uint32) DeviceCreator {
	return v
}

func (v *vppWithMirroredInstances) CreateVeth(name, peerName string) error {
	v.ensureMaps()
	v.nextIndex += 2
	idx0 := v.nextIndex - 1
	idx1 := v.nextIndex
	v.ifaces[name] = fakeIface{name: name, linkType: TypeVeth, index: idx0, peerIndex: idx1}
	v.ifaces[peerName] = fakeIface{name: peerName, linkType: TypeVeth, index: idx1, peerIndex: idx0}
	return nil
}

func (v *vppWithMirroredInstances) EnsureHostSide(req HostSideRequest) (HostSideResult, error) {
	res, err := v.hostSideVPP.EnsureHostSide(req)
	if err == nil && res.Place == HostSideOwnNamespace && v.tapCreates != nil {
		v.tapCreates(res.HostName)
	}
	return res, err
}

// TestVPPHostSideVRFMirrorAndEnslavement proves AC-5/AC-6/AC-7:
//   - When all 4 conditions hold (vpp.lcp.enabled, vpp.lcp.netns == "", fib kernel,
//     >=1 LCP-shadowed iface in a named instance), the mirrored Linux VRF is created
//     via placeInterfaces and each LCP TAP is enslaved immediately after giveHostSide,
//     strictly before FinishHostSides and Phase 3 AddAddress.
//   - When any of the 4 conditions is false on initial apply, zero Linux VRF / rule /
//     l3mdev sysctl / unreachable calls run.
//   - When a condition stops holding or the interface retires on reload, the TAP leaves
//     and the mirrored Linux VRF is torn down cleanly.
func TestVPPHostSideVRFMirrorAndEnslavement(t *testing.T) {
	regWithEth0, err := networkinstance.NewRegistry([]networkinstance.Instance{
		{Name: "vrf-red", TableID: 1000, Interfaces: []string{"eth0"}},
	})
	require.NoError(t, err)

	baseCfg := func(lcpMirrored, fibKernel bool, reg *networkinstance.Registry) *ifaceConfig {
		cfg := vppPorts(portWith("eth0", portAddress, ""))
		cfg.VPPLCPHostMirrored = lcpMirrored
		cfg.FibKernelEnabled = fibKernel
		cfg.Instances = reg
		return cfg
	}

	t.Run("mirrors VRF and enslaves TAP before FinishHostSides and AddAddress", func(t *testing.T) {
		vpp := &vppWithMirroredInstances{hostSideVPP: newHostSideVPP(t, "eth0")}
		kernel := newInstanceKernel(t)
		vpp.tapCreates = func(hostName string) {
			if _, ok := kernel.ifaces[hostName]; !ok {
				kernel.ifaces[hostName] = fakeIface{
					name:     hostName,
					linkType: zeTypeEthernet,
					index:    len(kernel.ifaces) + 10,
					state:    LinkStateUp,
				}
			}
		}
		origOpen := openMirrorBackend
		openMirrorBackend = func() (Backend, error) { return kernel, nil }
		t.Cleanup(func() { openMirrorBackend = origOpen })

		cfg := baseCfg(true, true, regWithEth0)
		require.Empty(t, applyConfig(cfg, nil, vpp))

		// Linux VRF vrf-red created and TAP eth0 enslaved to it.
		assert.Equal(t, uint32(1000), kernel.tables["vrf-red"])
		assert.Equal(t, kernel.ifaces["vrf-red"].index, kernel.ifaces["eth0"].masterIndex)
		// Join occurred strictly after pair eth0 and strictly before add address.
		joinIdx := slices.Index(kernel.log, "join eth0 vrf-red")
		require.NotEqual(t, -1, joinIdx, "expected join eth0 vrf-red in log: %v", kernel.log)
		assert.Less(t, vpp.at(t, "pair eth0"), vpp.at(t, "add "+portAddress+" to eth0"))
		assert.True(t, kernel.defaults[defaultKey(1000, false)], "unreachable default route expected")

		// Reload turning fib.kernel off tears down the mirrored VRF and rules cleanly.
		next := baseCfg(true, false, regWithEth0)
		require.Empty(t, applyConfig(next, cfg, vpp))
		assert.Empty(t, kernel.tables, "mirrored VRF should be torn down when fib kernel stops")
		assert.Equal(t, 0, kernel.ifaces["eth0"].masterIndex)
		assert.False(t, kernel.defaults[defaultKey(1000, false)])
	})

	t.Run("zero netlink VRF ops when any gate condition is false", func(t *testing.T) {
		regEmpty, regErr := networkinstance.NewRegistry([]networkinstance.Instance{
			{Name: "vrf-red", TableID: 1000, Interfaces: []string{"eth9"}},
		})
		require.NoError(t, regErr)

		cases := map[string]*ifaceConfig{
			"lcp disabled or non-empty netns": baseCfg(false, true, regWithEth0),
			"fib kernel absent":               baseCfg(true, false, regWithEth0),
			"zero LCP-shadowed ifaces":        baseCfg(true, true, regEmpty),
		}
		for name, cfg := range cases {
			t.Run(name, func(t *testing.T) {
				vpp := &vppWithMirroredInstances{hostSideVPP: newHostSideVPP(t, "eth0")}
				var openCalls atomic.Int32
				origOpen := openMirrorBackend
				openMirrorBackend = func() (Backend, error) {
					openCalls.Add(1)
					return nil, errors.New("unexpected openMirrorBackend call")
				}
				t.Cleanup(func() { openMirrorBackend = origOpen })

				require.Empty(t, applyConfig(cfg, nil, vpp))
				assert.Zero(t, openCalls.Load())
			})
		}
	})
}

// VALIDATES: spec-vrf-vpp-advanced Phase 5 (AC-4): VPP cross-connect ports and
// per-VLAN cross-connect units receive standalone HostSideTunnel LCP TAPs
// regardless of auto-subint, active bridge members are barred from LCP
// pairing, and disabling a port or removing a cross-connect VLAN unit cleans up
// its LCP TAP and VRF enslavement before Phase 2 DeleteVLAN.
// PREVENTS: bridged cross-connect ports getting LCP TAPs, cross-connect VLANs
// failing LCP pairing under auto-subint false, or leaked LCP pairs on reload.
func TestCrossConnectHostSideTreesAndBridgeExclusion(t *testing.T) {
	reg, err := networkinstance.NewRegistry([]networkinstance.Instance{
		{Name: "red", TableID: 1001, Interfaces: []string{"xc-a", "xc-a.10"}},
		{Name: "blue", TableID: 1002, Interfaces: []string{"xc-b", "xc-b.10"}},
	})
	require.NoError(t, err)

	baseCfg := func(withBridge, withVLAN, disablePortA bool) *ifaceConfig {
		portA := ifaceEntry{
			Name:    "xc-a",
			Disable: disablePortA,
			Units:   []unitEntry{{Label: "0", Addresses: []string{"10.254.0.1/30"}}},
		}
		if withVLAN {
			portA.Units = append(portA.Units, unitEntry{Label: "10", VLANID: 10, Addresses: []string{"10.254.10.1/30"}})
		}
		portB := ifaceEntry{
			Name:  "xc-b",
			Units: []unitEntry{{Label: "0", Addresses: []string{"10.254.0.2/30"}}},
		}
		if withVLAN {
			portB.Units = append(portB.Units, unitEntry{Label: "10", VLANID: 10, Addresses: []string{"10.254.10.2/30"}})
		}
		cfg := &ifaceConfig{
			Backend: vppBackendName,
			CrossConnect: []crossConnect{{
				Name:  "xc0",
				Ports: [2]ifaceEntry{portA, portB},
			}},
			Instances: reg,
		}
		if withBridge {
			cfg.Bridge = []bridgeEntry{{
				Name:    "br0",
				Members: []string{"xc-a"},
			}}
		}
		return cfg
	}

	trees := hostSideTrees(baseCfg(false, true, false), map[string]string{
		"xc-a": "xc-a",
		"xc-b": "xc-b",
	})
	gotKinds := make(map[string]HostSideKind, len(trees))
	for i := range trees {
		assert.Empty(t, trees[i].vlans, "cross-connect VLANs must emit standalone HostSideTunnel trees, not child HostSideVLANs")
		gotKinds[trees[i].side.Interface] = trees[i].side.Kind
	}
	assert.Equal(t, map[string]HostSideKind{
		"xc-a":    HostSideTunnel,
		"xc-a.10": HostSideTunnel,
		"xc-b":    HostSideTunnel,
		"xc-b.10": HostSideTunnel,
	}, gotKinds)

	// Bridged cross-connect base port is barred, while unbridged ports and
	// independent per-VLAN pipe ends stay unbarred.
	cfgBridged := baseCfg(true, true, false)
	barred := hostSideBarred(cfgBridged, map[string]string{"xc-a": "xc-a", "xc-b": "xc-b"})
	assert.True(t, barred["xc-a"])
	assert.False(t, barred["xc-b"])
	assert.False(t, barred["xc-a.10"])

	vpp := &vppWithMirroredInstances{hostSideVPP: newHostSideVPP(t)}
	require.Empty(t, applyConfig(baseCfg(false, true, false), nil, vpp))
	assert.Equal(t, "xc-a", vpp.lcpPairs["xc-a"])
	assert.Equal(t, "xc-a.10", vpp.lcpPairs["xc-a.10"])
	assert.Equal(t, "xc-b", vpp.lcpPairs["xc-b"])
	assert.Equal(t, "xc-b.10", vpp.lcpPairs["xc-b.10"])

	// Removing VLAN 10 removes its LCP pair cleanly on reload.
	cfgV10 := baseCfg(false, true, false)
	cfgNoV10 := baseCfg(false, false, false)
	vpp.steps = nil
	require.Empty(t, applyConfig(cfgNoV10, cfgV10, vpp))
	assert.NotContains(t, vpp.lcpPairs, "xc-a.10")
	assert.NotContains(t, vpp.lcpPairs, "xc-b.10")
	assert.Equal(t, "xc-a", vpp.lcpPairs["xc-a"])

	// Disabling xc-a removes xc-a's LCP pair.
	cfgDisabledA := baseCfg(false, false, true)
	require.Empty(t, applyConfig(cfgDisabledA, cfgNoV10, vpp))
	assert.NotContains(t, vpp.lcpPairs, "xc-a")
	assert.Equal(t, "xc-b", vpp.lcpPairs["xc-b"])
}
