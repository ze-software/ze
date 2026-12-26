// Design: docs/architecture/cli/command-namespacing.md -- features of the default instance that name an interface of another one

package networkinstance

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// probeUse returns a use of the given kind whose one value is value.
func probeUse(kind InterfaceUseKind, value string) InterfaceUse {
	return InterfaceUse{
		Feature:     "a probe",
		SchemaPaths: []string{"probe/target"},
		Kind:        kind,
		Values: func(map[string]any) []InterfaceUseValue {
			return []InterfaceUseValue{{Value: value, Path: "probe target"}}
		},
	}
}

// configAt returns the block of config at path, which MUST exist.
func configAt(t *testing.T, config map[string]any, path ...string) map[string]any {
	t.Helper()
	for _, name := range path {
		block, isBlock := config[name].(map[string]any)
		if !isBlock {
			t.Fatalf("the test config has no block %q of the path %q", name, path)
		}
		config = block
	}
	return config
}

// memberConfig is a config in which red holds eth0 and eth1.100. Address
// 192.0.2.1 is on eth0 alone, 192.0.2.2 on eth0 and eth2, 192.0.2.3 on eth0 and
// the loopback, 2001:db8::1 on eth1.100, and 192.0.2.9 on the parent eth1.
func memberConfig(t *testing.T) (*Registry, map[string]any) {
	t.Helper()
	unit := func(vlan, family string, addresses ...any) map[string]any {
		fields := map[string]any{family: map[string]any{"address": addresses}}
		if vlan != "" {
			fields["vlan-id"] = vlan
		}
		return fields
	}
	entry := func(units map[string]any) map[string]any { return map[string]any{"unit": units} }
	root := map[string]any{"interface": map[string]any{
		"ethernet": map[string]any{
			"eth0": entry(map[string]any{"0": unit("", "ipv4", "192.0.2.1/24", "192.0.2.2/24", "192.0.2.3/24")}),
			"eth1": entry(map[string]any{
				"0":   unit("", "ipv4", "192.0.2.9/24"),
				"100": unit("100", "ipv6", "2001:db8::1/64"),
			}),
			"eth2": entry(map[string]any{"0": unit("", "ipv4", "192.0.2.2/24")}),
		},
		"loopback": entry(map[string]any{"0": unit("", "ipv4", "192.0.2.3/32")}),
	}}
	registry, err := NewRegistry([]Instance{{Name: "red", TableID: 1001, Interfaces: []string{"eth0", "eth1.100"}}})
	require.NoError(t, err)
	return registry, root
}

// VALIDATES: a registered use of an interface of a named instance is refused,
// by name, by pattern and by an address only such interfaces hold, with the
// interface, its instance, the path of the use and a fix.
// PREVENTS: a feature of the default instance that names an interface it can
// never reach, and does nothing.
func TestValidateInterfaceUses(t *testing.T) {
	registry, root := memberConfig(t)
	kinds := []string{"ethernet"}

	for _, tc := range []struct {
		name    string
		use     InterfaceUse
		problem string
		fix     string
	}{
		{
			"name", probeUse(InterfaceUseName, "eth0"),
			`probe target: interface "eth0" belongs to network instance red`,
			"delete network instance red interface eth0",
		},
		{
			"VLAN unit", probeUse(InterfaceUseName, "eth1.100"),
			`probe target: interface "eth1.100" belongs to network instance red`,
			"delete network instance red interface eth1.100",
		},
		{
			"pattern", probeUse(InterfaceUsePattern, "eth1*"),
			`probe target: "eth1*" matches interface "eth1.100", which belongs to network instance red`,
			"delete network instance red interface eth1.100",
		},
		{
			"pattern with no star", probeUse(InterfaceUsePattern, "eth0"),
			`probe target: interface "eth0" belongs to network instance red`,
			"delete network instance red interface eth0",
		},
		{
			"every interface", probeUse(InterfaceUsePattern, "*"),
			`probe target: "*" matches interface "eth0", which belongs to network instance red`,
			"delete network instance red interface eth0",
		},
		{
			"IPv4 address", probeUse(InterfaceUseLocalAddress, "192.0.2.1"),
			`probe target: address 192.0.2.1 is only on interface "eth0", which belongs to network instance red`,
			"delete network instance red interface eth0",
		},
		{
			"IPv6 address", probeUse(InterfaceUseLocalAddress, "2001:db8:0::1"),
			`probe target: address 2001:db8:0::1 is only on interface "eth1.100", which belongs to network instance red`,
			"delete network instance red interface eth1.100",
		},
		{
			"address with a zone", probeUse(InterfaceUseLocalAddress, "fe80::1%eth0"),
			`probe target: address fe80::1%eth0 is only on interface "eth0", which belongs to network instance red`,
			"delete network instance red interface eth0",
		},
	} {
		t.Run("refused/"+tc.name, func(t *testing.T) {
			t.Cleanup(ReplaceInterfaceUsesForTest(tc.use))
			requireRefusal(t, ValidateInterfaceUses(registry, root, kinds),
				tc.problem, "a probe works in the default network instance only", tc.fix)
			assert.NoError(t, ValidateInterfaceUses(nil, root, kinds), "a config with no named instance has no member")
		})
	}

	for name, disable := range map[string]func(eth2, unit map[string]any){
		"interface": func(eth2, _ map[string]any) { eth2["disable"] = "true" },
		"unit":      func(_, unit map[string]any) { unit["disable"] = "true" },
	} {
		t.Run("refused/address on a disabled "+name+" of the default instance", func(t *testing.T) {
			_, root := memberConfig(t)
			eth2 := configAt(t, root, "interface", "ethernet", "eth2")
			disable(eth2, configAt(t, eth2, "unit", "0"))
			t.Cleanup(ReplaceInterfaceUsesForTest(probeUse(InterfaceUseLocalAddress, "192.0.2.2")))
			requireRefusal(t, ValidateInterfaceUses(registry, root, kinds),
				`probe target: address 192.0.2.2 is only on interface "eth0", which belongs to network instance red`,
				"a probe works in the default network instance only", "delete network instance red interface eth0")
		})
	}

	for name, use := range map[string]InterfaceUse{
		"zone of the default instance":          probeUse(InterfaceUseLocalAddress, "2001:db8::1%eth2"),
		"interface of the default instance":     probeUse(InterfaceUseName, "eth2"),
		"parent of a member":                    probeUse(InterfaceUseName, "eth1"),
		"star in a plain name":                  probeUse(InterfaceUseName, "eth*"),
		"pattern that matches no member":        probeUse(InterfaceUsePattern, "eth2*"),
		"address of the default instance":       probeUse(InterfaceUseLocalAddress, "192.0.2.9"),
		"address both instances hold":           probeUse(InterfaceUseLocalAddress, "192.0.2.2"),
		"address the loopback holds too":        probeUse(InterfaceUseLocalAddress, "192.0.2.3"),
		"address no interface holds":            probeUse(InterfaceUseLocalAddress, "198.51.100.1"),
		"wildcard address":                      probeUse(InterfaceUseLocalAddress, "0.0.0.0"),
		"text that is no address":               probeUse(InterfaceUseLocalAddress, "auto"),
		"interface name where an address goes":  probeUse(InterfaceUseLocalAddress, "eth0"),
		"address where an interface name goes":  probeUse(InterfaceUseName, "192.0.2.1"),
		"interface the config does not declare": probeUse(InterfaceUseName, "eth9"),
	} {
		t.Run("accepted/"+name, func(t *testing.T) {
			t.Cleanup(ReplaceInterfaceUsesForTest(use))
			assert.NoError(t, ValidateInterfaceUses(registry, root, kinds))
		})
	}
}

// deviceConfig is a config whose interfaces run on devices of other names. red
// holds wan, wan.100 and card. The groups reach wan by its device (uplinks) and
// only the default instance (lans).
func deviceConfig(t *testing.T) (*Registry, map[string]any) {
	t.Helper()
	selected := func(selector string, value any) map[string]any {
		return map[string]any{selector: value, "unit": map[string]any{"100": map[string]any{"vlan-id": "100"}}}
	}
	group := func(names ...any) map[string]any { return map[string]any{"interface": names} }
	root := map[string]any{
		"interface": map[string]any{"ethernet": map[string]any{
			"wan":   selected("os-name", "eth0"),
			"twin":  selected("os-name", "eth0"),
			"lan":   selected("os-name", "eth2"),
			"card":  selected("mac", map[string]any{"match": "02:00:00:00:00:01"}),
			"spare": selected("mac", map[string]any{"match": "02:00:00:00:00:02"}),
		}},
		"policy": map[string]any{"interface-group": map[string]any{
			"uplinks": group("eth9", "eth0"),
			"lans":    group("eth2", "lan"),
		}},
	}
	registry, err := NewRegistry([]Instance{{Name: "red", TableID: 1001, Interfaces: []string{"wan", "wan.100", "card"}}})
	require.NoError(t, err)
	return registry, root
}

// VALIDATES: AC-17, names against devices: a use that names the device of a
// member is refused, by name, by pattern, by group and by zone, and so is a
// default interface that shares the device of a member. The fix removes the
// member by its configured name.
// PREVENTS: a firewall rule on eth0 that never matches, because member wan runs
// on eth0.
//
// MUTATION: in matchedByText remove the comparison of the device, and "pattern"
// and "group" pass. In namedBy remove `device = configured.Name`, and "device of
// both" passes. In namedBy remove the check of an empty device, and the
// accepted case "mac match of the default instance" is refused for card. In
// matchedBy remove the loop over group.Names, and "group" passes.
func TestValidateInterfaceUsesByDevice(t *testing.T) {
	registry, root := deviceConfig(t)
	kinds := []string{"ethernet"}
	const why = "a probe works in the default network instance only"

	for _, tc := range []struct {
		name         string
		use          InterfaceUse
		problem, fix string
	}{
		{
			"device", probeUse(InterfaceUseName, "eth0"),
			`"eth0" matches device eth0 of interface "wan", which belongs to network instance red`, "wan",
		},
		{
			"device of a VLAN unit", probeUse(InterfaceUseName, "eth0.100"),
			`"eth0.100" matches device eth0.100 of interface "wan.100", which belongs to network instance red`, "wan.100",
		},
		{
			"device of both", probeUse(InterfaceUseName, "twin"),
			`"twin" matches device eth0 of interface "wan", which belongs to network instance red`, "wan",
		},
		{
			"mac match by its name", probeUse(InterfaceUseName, "card"),
			`interface "card" belongs to network instance red`, "card",
		},
		{
			"pattern", probeUse(InterfaceUsePattern, "eth0*"),
			`"eth0*" matches device eth0 of interface "wan", which belongs to network instance red`, "wan",
		},
		{
			"pattern of a VLAN unit", probeUse(InterfaceUsePattern, "eth0.*"),
			`"eth0.*" matches device eth0.100 of interface "wan.100", which belongs to network instance red`, "wan.100",
		},
		{
			"group", probeUse(InterfaceUsePattern, "@uplinks"),
			`"@uplinks" matches device eth0 of interface "wan", which belongs to network instance red`, "wan",
		},
		{
			"zone", probeUse(InterfaceUseLocalAddress, "fe80::1%eth0"),
			`address fe80::1%eth0 is only on interface "wan", which belongs to network instance red`, "wan",
		},
	} {
		t.Run("refused/"+tc.name, func(t *testing.T) {
			t.Cleanup(ReplaceInterfaceUsesForTest(tc.use))
			requireRefusal(t, ValidateInterfaceUses(registry, root, kinds),
				"probe target: "+tc.problem, why, "delete network instance red interface "+tc.fix)
		})
	}

	for name, use := range map[string]InterfaceUse{
		"device of the default instance":    probeUse(InterfaceUseName, "eth2"),
		"interface of the default instance": probeUse(InterfaceUseName, "lan"),
		"mac match of the default instance": probeUse(InterfaceUseName, "spare"),
		"pattern of the default instance":   probeUse(InterfaceUsePattern, "eth2*"),
		"group of the default instance":     probeUse(InterfaceUsePattern, "@lans"),
		"group the config does not declare": probeUse(InterfaceUsePattern, "@missing"),
		"group where a name goes":           probeUse(InterfaceUseName, "@uplinks"),
	} {
		t.Run("accepted/"+name, func(t *testing.T) {
			t.Cleanup(ReplaceInterfaceUsesForTest(use))
			assert.NoError(t, ValidateInterfaceUses(registry, root, kinds))
		})
	}
}

// VALIDATES: a use a caller passes is judged like a registered one, after them.
// PREVENTS: a listen address that no check reads, because the registry cannot
// hold it.
//
// MUTATION: in ValidateInterfaceUses remove `further...` from the range, and the
// first assertion gets no refusal.
func TestValidateInterfaceUsesFurther(t *testing.T) {
	registry, root := memberConfig(t)
	kinds := []string{"ethernet"}
	further := probeUse(InterfaceUseLocalAddress, "192.0.2.1")
	further.Feature = "a further probe"
	const problem = `probe target: address 192.0.2.1 is only on interface "eth0", which belongs to network instance red`

	restore := ReplaceInterfaceUsesForTest()
	requireRefusal(t, ValidateInterfaceUses(registry, root, kinds, further),
		problem, "a further probe works in the default network instance only", "delete network instance red interface eth0")
	restore()

	t.Cleanup(ReplaceInterfaceUsesForTest(probeUse(InterfaceUseLocalAddress, "192.0.2.1")))
	requireRefusal(t, ValidateInterfaceUses(registry, root, kinds, further),
		problem, "a probe works in the default network instance only", "delete network instance red interface eth0")
}

// VALIDATES: the device of each configured interface: its own name, the os-name
// of an ethernet entry, and the `mac match` that wins over an os-name. A VLAN
// unit follows its parent.
// PREVENTS: a device compared under a name the kernel does not have.
//
// MUTATION: in selectedDevice remove the `mac match` return, and "both" is eth8.
// In InterfaceDevices remove the loop over the units, and wan.100 stays wan.100.
func TestInterfaceDevices(t *testing.T) {
	_, root := deviceConfig(t)
	section := configAt(t, root, "interface")
	configAt(t, section, "ethernet")["both"] = map[string]any{
		"os-name": "eth8", "mac": map[string]any{"match": "02:00:00:00:00:03"},
	}
	section["dummy"] = map[string]any{"d0": map[string]any{"os-name": "ignored"}}

	devices := InterfaceDevices(root, []string{"ethernet", "dummy"})
	for name, want := range map[string]InterfaceDevice{
		"wan":      {Name: "eth0"},
		"wan.100":  {Name: "eth0.100"},
		"card":     {HardwareMAC: "02:00:00:00:00:01"},
		"card.100": {HardwareMAC: "02:00:00:00:00:01", VLANID: "100"},
		"both":     {HardwareMAC: "02:00:00:00:00:03"},
		"d0":       {Name: "d0"},
	} {
		assert.Equal(t, want, devices[name], name)
	}
	assert.Len(t, devices, 12)
}

// VALIDATES: a use that sends packets out of the interface it names is refused when it
// names an instance, also one with no interface, and the message names the setting, the
// instance and the command that removes it. A use that sends none is accepted, and so is
// a name that is no instance.
// PREVENTS: a route of the default instance out of the kernel device of another one.
//
// MUTATION: in ValidateInterfaceUses remove the loop over SendsPackets, or move it behind
// the return for a config with no member, and "blue" is accepted. Remove the test of
// SendsPackets, and the use that sends none is refused.
func TestValidateInterfaceUsesOfAnInstanceDevice(t *testing.T) {
	registry, err := NewRegistry([]Instance{{Name: "blue", TableID: 1002}})
	require.NoError(t, err)
	t.Cleanup(ReplaceInterfaceUsesForTest())

	use := probeUse(InterfaceUseName, "blue")
	assert.NoError(t, ValidateInterfaceUses(registry, nil, nil, use), "a use that sends no packets")
	use.SendsPackets = true
	requireRefusal(t, ValidateInterfaceUses(registry, nil, nil, use),
		`probe target: "blue" is a network instance, not an interface`,
		"would send packets into network instance blue", "delete probe target")
	assert.NoError(t, ValidateInterfaceUses(nil, nil, nil, use), "a config with no named instance has no such device")

	other := probeUse(InterfaceUseName, "green")
	other.SendsPackets = true
	assert.NoError(t, ValidateInterfaceUses(registry, nil, nil, other), "a name that is no instance")
}

// VALIDATES: a registration holds a feature, a schema path, a known kind and a
// reader, and one schema path has one registration.
// PREVENTS: a use that is registered and judges nothing.
func TestRegisterInterfaceUse(t *testing.T) {
	t.Cleanup(ReplaceInterfaceUsesForTest())

	valid := probeUse(InterfaceUseName, "eth0")
	for name, spoil := range map[string]func(*InterfaceUse){
		"no feature":        func(use *InterfaceUse) { use.Feature = "" },
		"no schema path":    func(use *InterfaceUse) { use.SchemaPaths = nil },
		"empty schema path": func(use *InterfaceUse) { use.SchemaPaths = []string{""} },
		"no kind":           func(use *InterfaceUse) { use.Kind = InterfaceUseUnspecified },
		"unknown kind":      func(use *InterfaceUse) { use.Kind = InterfaceUseLocalAddress + 1 },
		"no reader":         func(use *InterfaceUse) { use.Values = nil },
	} {
		t.Run(name, func(t *testing.T) {
			use := valid
			spoil(&use)
			require.ErrorIs(t, RegisterInterfaceUse(use), ErrInvalidInterfaceUse)
			assert.Empty(t, InterfaceUses())
		})
	}

	require.NoError(t, RegisterInterfaceUse(valid))
	require.ErrorIs(t, RegisterInterfaceUse(valid), ErrInvalidInterfaceUse, "one schema path has one registration")
	earlier := valid
	earlier.Feature, earlier.SchemaPaths = "a first probe", []string{"probe/other"}
	require.NoError(t, RegisterInterfaceUse(earlier))
	uses := InterfaceUses()
	require.Len(t, uses, 2)
	assert.Equal(t, []string{"a first probe", "a probe"}, []string{uses[0].Feature, uses[1].Feature})
}

// VALIDATES: the default instance holds each configured interface no named
// instance lists, VLAN units and veth peers included.
// PREVENTS: an interface that `show network instance` gives to two instances,
// or to none.
func TestUnassignedInterfaces(t *testing.T) {
	registry, root := memberConfig(t)
	kinds := []string{"ethernet", "veth"}
	assert.Equal(t, []string{"eth1", "eth2"}, UnassignedInterfaces(registry, root, kinds))
	assert.Equal(t, []string{"eth0", "eth1", "eth1.100", "eth2"}, UnassignedInterfaces(nil, root, kinds))
	assert.Equal(t, []string{"v0", "v1"}, UnassignedInterfaces(nil, map[string]any{"interface": map[string]any{
		"veth": map[string]any{"v0": map[string]any{"peer": "v1"}},
	}}, kinds))
	none := UnassignedInterfaces(nil, nil, kinds)
	assert.NotNil(t, none, "an empty answer is a list")
	assert.Empty(t, none)
}

// TestValidateInterfaceUsesInInstanceLocalAddress proves that an InterfaceUse
// with Kind == InterfaceUseLocalAddress and an InInstance reader judges local
// addresses strictly against the named instance's own interfaces (accepting
// overlapping addresses on the instance's own interface and unconfigured
// addresses, and refusing addresses held only by another instance or default,
// as well as zoned addresses naming a foreign interface or a VRF device).
func TestValidateInterfaceUsesInInstanceLocalAddress(t *testing.T) {
	t.Cleanup(ReplaceInterfaceUsesForTest())

	reg, err := NewRegistry([]Instance{
		{Name: "red", TableID: 1001, Interfaces: []string{"eth1"}},
		{Name: "blue", TableID: 1002, Interfaces: []string{"eth2"}},
	})
	require.NoError(t, err)
	root := map[string]any{
		"interface": map[string]any{
			"ethernet": map[string]any{
				"eth0": map[string]any{"unit": map[string]any{"0": map[string]any{"ipv4": map[string]any{"address": []any{"192.0.2.1/24", "198.51.100.1/24"}}}}},
				"eth1": map[string]any{"unit": map[string]any{"0": map[string]any{"ipv4": map[string]any{"address": []any{"192.0.2.1/24"}}}}},
				"eth2": map[string]any{"unit": map[string]any{"0": map[string]any{"ipv4": map[string]any{"address": []any{"203.0.113.1/24"}}}}},
			},
		},
	}
	kinds := []string{"ethernet"}
	makeUse := func(inst, addr string) InterfaceUse {
		return InterfaceUse{
			Feature:     "BGP",
			SchemaPaths: []string{"network/instance/bgp/peer/connection/local/ip"},
			Kind:        InterfaceUseLocalAddress,
			Values:      func(map[string]any) []InterfaceUseValue { return nil },
			InInstance: func(map[string]any) []InstanceInterfaceValue {
				var v InstanceInterfaceValue
				v.Instance = inst
				v.Value = addr
				v.Path = "network instance " + inst + " bgp peer p1 connection local ip"
				return []InstanceInterfaceValue{v}
			},
		}
	}

	assert.NoError(t, ValidateInterfaceUses(reg, root, kinds, makeUse("red", "192.0.2.1")),
		"overlapping address held by red's own eth1 must be accepted")
	assert.NoError(t, ValidateInterfaceUses(reg, root, kinds, makeUse("red", "10.99.0.1")),
		"address not held by any configured interface must be accepted")
	assert.NoError(t, ValidateInterfaceUses(reg, root, kinds, makeUse("red", "fe80::1%eth1")),
		"zoned address on red's own eth1 must be accepted")

	errDefaultOnly := ValidateInterfaceUses(reg, root, kinds, makeUse("red", "198.51.100.1"))
	require.Error(t, errDefaultOnly)
	assert.Contains(t, errDefaultOnly.Error(), "198.51.100.1")
	assert.Contains(t, errDefaultOnly.Error(), "eth0")

	errBlueOnly := ValidateInterfaceUses(reg, root, kinds, makeUse("red", "203.0.113.1"))
	require.Error(t, errBlueOnly)
	assert.Contains(t, errBlueOnly.Error(), "203.0.113.1")
	assert.Contains(t, errBlueOnly.Error(), "blue")

	errForeignZone := ValidateInterfaceUses(reg, root, kinds, makeUse("red", "fe80::1%eth0"))
	require.Error(t, errForeignZone)
	assert.Contains(t, errForeignZone.Error(), "eth0")

	errVRFZone := ValidateInterfaceUses(reg, root, kinds, makeUse("red", "fe80::1%red"))
	require.Error(t, errVRFZone)
	assert.Contains(t, errVRFZone.Error(), "is a network instance")
}
