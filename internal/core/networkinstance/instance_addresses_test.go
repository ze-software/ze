// Design: docs/architecture/cli/command-namespacing.md -- the addresses that a config gives the interfaces of one instance
// Related: instance_addresses.go -- AddressesOf, which this file judges
// Related: address_source.go -- RegisterAddressSource, which this file judges

package networkinstance

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// holdersOf answers the interface and the path of each holder of address.
func holdersOf(a *InstanceAddresses, address string) [][2]string {
	var got [][2]string
	for _, holder := range a.Holders(netip.MustParseAddr(address)) {
		got = append(got, [2]string{holder.Interface, holder.Path})
	}
	return got
}

// VALIDATES: spec-bgp-local-address-lifecycle AC-3: the addresses of one
// instance are those of its own units, the loopback and a VLAN unit included. A
// disabled interface or unit has none in any instance. An address with a zone is
// only on the interface of that name or that device.
// PREVENTS: a commit that is accepted because an interface BGP cannot use still
// has the address.
//
// MUTATION: in Fate drop the return of HolderMoved, and the default instance has
// the addresses of red. Drop the return of HolderUnitDisabled or
// HolderInterfaceDisabled, and the disabled rows answer a holder. In
// configuredUnits leave out the vlan-id, and eth1.100 is in the default instance.
// In Holders drop the comparison with the zone, and "another zone" has a holder.
func TestInstanceAddresses(t *testing.T) {
	registry, root := memberConfig(t)
	kinds := []string{"ethernet"}

	unassigned := AddressesOf(DefaultName, registry, root, kinds)
	red := AddressesOf("red", registry, root, kinds)
	for _, tc := range []struct {
		name, address    string
		wantDef, wantRed [][2]string
	}{
		{"of a member", "192.0.2.1", nil, [][2]string{{"eth0", ""}}},
		{"of both", "192.0.2.2", [][2]string{{"eth2", ""}}, [][2]string{{"eth0", ""}}},
		{"of the loopback", "192.0.2.3", [][2]string{{"lo", ""}}, [][2]string{{"eth0", ""}}},
		{"of a VLAN unit", "2001:db8::1", nil, [][2]string{{"eth1.100", ""}}},
		{"of the parent of a VLAN", "192.0.2.9", [][2]string{{"eth1", ""}}, nil},
		{"mapped", "::ffff:192.0.2.9", [][2]string{{"eth1", ""}}, nil},
		{"of no interface", "192.0.2.77", nil, nil},
	} {
		assert.Equal(t, tc.wantDef, holdersOf(unassigned, tc.address), "%s, default", tc.name)
		assert.Equal(t, tc.wantRed, holdersOf(red, tc.address), "%s, red", tc.name)
	}
	assert.Equal(t, [][2]string{{"eth1.100", ""}}, holdersOf(red, "2001:db8::1%eth1.100"), "the zone of its interface")
	assert.Empty(t, holdersOf(red, "2001:db8::1%eth0"), "another zone")
	configAt(t, root, "interface", "ethernet", "eth1")["os-name"] = "enp1s0"
	assert.Equal(t, [][2]string{{"eth1.100", ""}},
		holdersOf(AddressesOf("red", registry, root, kinds), "2001:db8::1%enp1s0.100"), "the zone of its device")

	configAt(t, root, "interface", "ethernet", "eth0")["disable"] = ""
	configAt(t, root, "interface", "ethernet", "eth1", "unit", "0")["disable"] = ""
	assert.Empty(t, holdersOf(AddressesOf("red", registry, root, kinds), "192.0.2.1"), "a disabled interface")
	assert.Empty(t, holdersOf(AddressesOf(DefaultName, registry, root, kinds), "192.0.2.9"), "a disabled unit")
	assert.Empty(t, holdersOf(AddressesOf(DefaultName, nil, nil, kinds), "192.0.2.9"), "no config")
}

// VALIDATES: spec-vrf-management-listeners AC-12: an address says which interface
// of another instance has it, a feature address included. A disabled interface of
// a named instance counts, and one of the default instance does not. The own
// instance is never an answer.
// PREVENTS: a refused listen address with no word on where the address is, and a
// listener that is refused on the day somebody enables an interface.
//
// MUTATION: in add drop the call of addElsewhere, and every row is empty. In
// addElsewhere drop the comparison with a.instance, and "disabled in its own
// instance" answers eth0. Drop the test of the disabled units, and "disabled in
// the default instance" answers eth1. Return for every disabled unit, and
// "disabled member" is empty.
func TestAddressesElsewhere(t *testing.T) {
	t.Cleanup(ReplaceAddressSourcesForTest(AddressSource{Feature: "a probe", Values: func(map[string]any) []GivenAddress {
		return []GivenAddress{{Address: netip.MustParseAddr("198.51.100.3"), Interface: "eth2", Unit: "0", Path: "probe eth2"}}
	}}))
	kinds := []string{"ethernet"}
	elsewhere := func(instance, address string, disable ...string) []InstanceInterface {
		registry, root := memberConfig(t)
		for _, name := range disable {
			configAt(t, root, "interface", "ethernet", name)["disable"] = ""
		}
		return AddressesOf(instance, registry, root, kinds).Elsewhere(netip.MustParseAddr(address))
	}
	inRed := func(name string) []InstanceInterface { return []InstanceInterface{{Interface: name, Instance: "red"}} }
	inDefault := func(name string) []InstanceInterface {
		return []InstanceInterface{{Interface: name, Instance: DefaultName}}
	}

	assert.Equal(t, inRed("eth0"), elsewhere(DefaultName, "192.0.2.1"), "of a member")
	assert.Equal(t, inRed("eth1.100"), elsewhere(DefaultName, "2001:db8::1"), "of a VLAN unit")
	assert.Equal(t, inDefault("eth1"), elsewhere("red", "192.0.2.9"), "of the default instance")
	assert.Equal(t, inDefault("lo"), elsewhere("red", "192.0.2.3"), "of the loopback")
	assert.Equal(t, inDefault("eth2"), elsewhere("red", "198.51.100.3"), "of a feature")
	assert.Empty(t, elsewhere("red", "192.0.2.1"), "its own address")
	assert.Empty(t, elsewhere(DefaultName, "192.0.2.77"), "of no interface")
	assert.Equal(t, inRed("eth0"), elsewhere(DefaultName, "192.0.2.1", "eth0"), "disabled member")
	assert.Empty(t, elsewhere("red", "192.0.2.1", "eth0"), "disabled in its own instance")
	assert.Empty(t, elsewhere("red", "192.0.2.9", "eth1"), "disabled in the default instance")
}

// VALIDATES: spec-bgp-local-address-lifecycle AC-3: the answer says what a later
// config did with the unit that had an address, which is what a refusal tells.
// PREVENTS: a refusal that names no reason, or the wrong one.
//
// MUTATION: answer HolderKept for one of the cases in Fate, and its row differs.
func TestHolderFate(t *testing.T) {
	registry, before := memberConfig(t)
	kinds := []string{"ethernet"}
	holders := AddressesOf(DefaultName, registry, before, kinds).Holders(netip.MustParseAddr("192.0.2.9"))
	require.Len(t, holders, 1)

	for _, tc := range []struct {
		name    string
		change  func(ethernet map[string]any)
		members []string
		want    HolderFate
		movedTo string
	}{
		{name: "nothing", change: func(map[string]any) {}, want: HolderKept},
		{name: "interface deleted", change: func(e map[string]any) { delete(e, "eth1") }, want: HolderInterfaceDeleted},
		{name: "interface disabled", change: func(e map[string]any) { configAt(t, e, "eth1")["disable"] = "" }, want: HolderInterfaceDisabled},
		{name: "unit deleted", change: func(e map[string]any) { delete(configAt(t, e, "eth1", "unit"), "0") }, want: HolderUnitDeleted},
		{name: "unit disabled", change: func(e map[string]any) { configAt(t, e, "eth1", "unit", "0")["disable"] = "" }, want: HolderUnitDisabled},
		{name: "moved", change: func(map[string]any) {}, members: []string{"eth1"}, want: HolderMoved, movedTo: "blue"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, after := memberConfig(t)
			tc.change(configAt(t, after, "interface", "ethernet"))
			instances, err := NewRegistry([]Instance{{Name: "blue", TableID: 1002, Interfaces: tc.members}})
			require.NoError(t, err)
			fate, movedTo := AddressesOf(DefaultName, instances, after, kinds).Fate(holders[0])
			assert.Equal(t, tc.want, fate)
			assert.Equal(t, tc.movedTo, movedTo)
		})
	}
}

// VALIDATES: spec-bgp-local-address-lifecycle AC-3: an address that a feature
// registered counts for the instance of the interface it is on, with the path of
// the feature value. One on a disabled unit, or on a unit the config does not
// have, does not count.
// PREVENTS: a reader that has to name a feature to know the addresses of the
// router.
//
// MUTATION: remove the loop over AddressSources from AddressesOf, and no address
// of the feature has a holder. In add leave out the call of Fate, and the row of
// the disabled unit has one.
func TestFeatureAddressesOfInstance(t *testing.T) {
	given := func(address, name, unit string) GivenAddress {
		return GivenAddress{Address: netip.MustParseAddr(address), Interface: name, Unit: unit, Path: "probe " + name}
	}
	t.Cleanup(ReplaceAddressSourcesForTest(AddressSource{Feature: "a probe", Values: func(map[string]any) []GivenAddress {
		return []GivenAddress{
			given("198.51.100.1", "eth0", "0"),
			given("198.51.100.2", "eth1", "100"),
			given("198.51.100.3", "eth2", "0"),
			given("192.0.2.2", "eth2", "0"),
			given("198.51.100.4", "eth1", "0"),
			given("198.51.100.5", "eth9", "0"),
		}
	}}))
	registry, root := memberConfig(t)
	configAt(t, root, "interface", "ethernet", "eth1", "unit", "0")["disable"] = ""

	unassigned := AddressesOf(DefaultName, registry, root, []string{"ethernet"})
	red := AddressesOf("red", registry, root, []string{"ethernet"})
	assert.Equal(t, [][2]string{{"eth0", "probe eth0"}}, holdersOf(red, "198.51.100.1"))
	assert.Empty(t, holdersOf(unassigned, "198.51.100.1"), "the interface is in red")
	assert.Equal(t, [][2]string{{"eth1.100", "probe eth1"}}, holdersOf(red, "198.51.100.2"), "a VLAN unit")
	assert.Equal(t, [][2]string{{"eth2", "probe eth2"}}, holdersOf(unassigned, "198.51.100.3"))
	assert.Equal(t, [][2]string{{"eth2", ""}, {"eth2", "probe eth2"}}, holdersOf(unassigned, "192.0.2.2"), "the unit has it too")
	assert.Empty(t, holdersOf(unassigned, "198.51.100.4"), "a disabled unit")
	assert.Empty(t, holdersOf(unassigned, "198.51.100.5"), "an interface the config does not have")
}

// VALIDATES: a source with no feature or no Values is refused, and so is a
// second one of the same feature. The sources are answered in the order of their
// features.
// PREVENTS: two sources of one feature, and an answer that changes with the order
// of the packages.
//
// MUTATION: drop one of the checks in RegisterAddressSource, and its row is
// accepted. Drop the sort, and the order differs.
func TestRegisterAddressSource(t *testing.T) {
	t.Cleanup(ReplaceAddressSourcesForTest())
	values := func(map[string]any) []GivenAddress { return nil }
	require.NoError(t, RegisterAddressSource(AddressSource{Feature: "b", Values: values}))
	require.NoError(t, RegisterAddressSource(AddressSource{Feature: "a", Values: values}))
	for name, source := range map[string]AddressSource{
		"no feature": {Values: values}, "no values": {Feature: "c"}, "twice": {Feature: "a", Values: values},
	} {
		require.ErrorIs(t, RegisterAddressSource(source), ErrInvalidAddressSource, name)
	}
	sources := AddressSources()
	require.Len(t, sources, 2)
	assert.Equal(t, []string{"a", "b"}, []string{sources[0].Feature, sources[1].Feature})
}
