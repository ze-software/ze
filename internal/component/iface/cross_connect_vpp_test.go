// Design: docs/features/interfaces.md -- VPP cross-connect Option A verify and placement tests

package iface

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	coreCos "github.com/ze-software/ze/internal/core/cos"
	"github.com/ze-software/ze/internal/core/iface/ifacekind"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// VALIDATES: spec-vrf-vpp-advanced Phase 2: cross-connect VLAN units are accepted
// on backend vpp unless they configure QoS maps or class-of-service profiles,
// while bridges referencing cross-connect ports remain refused and kernel
// cross-connects remain intact.
// PREVENTS: spurious refusal of plain VPP cross-connect VLAN units, or VLAN QoS
// maps / CoS profiles on per-VLAN pipes (unsupported without 802.1Q tags)
// slipping past verify.
func TestCrossConnectVPPVerifyRefusals(t *testing.T) {
	t.Run("cross-connect exposes LCP host shadow capability", func(t *testing.T) {
		assert.True(t, ifacekind.Of(zeTypeCrossConnect).HostSide)
	})

	t.Run("allows vlan-id unit on cross-connect port under vpp", func(t *testing.T) {
		const raw = `{"interface":{"backend":"vpp","cross-connect":{"xc0":{"port":{"xc-a":{"unit":{"100":{"vlan-id":"100","ipv4":{"address":["192.0.2.1/30"]}}}},"xc-b":{"unit":{"100":{"vlan-id":"100","ipv4":{"address":["192.0.2.2/30"]}}}}}}}}}`
		cfg, err := parseAndVerifyIfaceSections([]sdk.ConfigSection{{Root: configRootInterface, Data: raw}})
		require.NoError(t, err)
		require.Len(t, cfg.CrossConnect, 1)
	})

	t.Run("refuses ingress-qos-map on cross-connect vlan-id unit under vpp", func(t *testing.T) {
		const raw = `{"interface":{"backend":"vpp","cross-connect":{"xc0":{"port":{"xc-a":{"unit":{"100":{"vlan-id":"100","ingress-qos-map":{"0":{"priority":"0"}},"ipv4":{"address":["192.0.2.1/30"]}}}},"xc-b":{}}}}}}`
		_, err := parseAndVerifyIfaceSections([]sdk.ConfigSection{{Root: configRootInterface, Data: raw}})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "VLAN QoS maps on a cross-connect port are not supported on VPP")
		assert.Contains(t, err.Error(), "delete interface cross-connect xc0 port xc-a unit 100 ingress-qos-map")
	})

	t.Run("refuses egress-qos-map on cross-connect vlan-id unit under vpp", func(t *testing.T) {
		const raw = `{"interface":{"backend":"vpp","cross-connect":{"xc0":{"port":{"xc-a":{"unit":{"100":{"vlan-id":"100","egress-qos-map":{"0":{"pcp":"0"}},"ipv4":{"address":["192.0.2.1/30"]}}}},"xc-b":{}}}}}}`
		_, err := parseAndVerifyIfaceSections([]sdk.ConfigSection{{Root: configRootInterface, Data: raw}})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "VLAN QoS maps on a cross-connect port are not supported on VPP")
		assert.Contains(t, err.Error(), "delete interface cross-connect xc0 port xc-a unit 100 egress-qos-map")
	})

	t.Run("refuses unit class-of-service on cross-connect vlan-id unit under vpp", func(t *testing.T) {
		setupTestCoSResolver(t, map[string]coreCos.Profile{"be": {IngressMap: map[uint32]uint32{0: 0}}})
		const raw = `{"interface":{"backend":"vpp","cross-connect":{"xc0":{"port":{"xc-a":{"unit":{"100":{"vlan-id":"100","class-of-service":"be"}}},"xc-b":{}}}}}}`
		_, err := parseAndVerifyIfaceSections([]sdk.ConfigSection{
			{Root: configRootClassOfService, Data: `{"class-of-service":{"be":{"IngressMap":{"0":0}}}}`},
			{Root: configRootInterface, Data: raw},
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "VLAN QoS maps on a cross-connect port are not supported on VPP")
		assert.Contains(t, err.Error(), "delete interface cross-connect xc0 port xc-a unit 100 class-of-service")
	})

	t.Run("refuses port class-of-service on cross-connect vlan-id unit under vpp", func(t *testing.T) {
		setupTestCoSResolver(t, map[string]coreCos.Profile{"be": {IngressMap: map[uint32]uint32{0: 0}}})
		const raw = `{"interface":{"backend":"vpp","cross-connect":{"xc0":{"port":{"xc-a":{"class-of-service":"be","unit":{"100":{"vlan-id":"100"}}},"xc-b":{}}}}}}`
		_, err := parseAndVerifyIfaceSections([]sdk.ConfigSection{
			{Root: configRootClassOfService, Data: `{"class-of-service":{"be":{"IngressMap":{"0":0}}}}`},
			{Root: configRootInterface, Data: raw},
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "VLAN QoS maps on a cross-connect port are not supported on VPP")
		assert.Contains(t, err.Error(), "delete interface cross-connect xc0 port xc-a class-of-service")
	})

	t.Run("allows vlan-id unit on cross-connect port under kernel", func(t *testing.T) {
		const raw = `{"interface":{"backend":"kernel","cross-connect":{"xc0":{"port":{"xc-a":{"unit":{"100":{"vlan-id":"100","ipv4":{"address":["192.0.2.1/30"]}}}},"xc-b":{}}}}}}`
		_, err := parseAndVerifyIfaceSections([]sdk.ConfigSection{{Root: configRootInterface, Data: raw}})
		require.NoError(t, err)
	})

	t.Run("allows distinct cross-connect port in bridge under vpp", func(t *testing.T) {
		const raw = `{"interface":{"backend":"vpp","cross-connect":{"xc0":{"port":{"xc-a":{},"xc-b":{}}}},"bridge":{"br0":{"member":["xc-a"]}}}}`
		_, err := parseAndVerifyIfaceSections([]sdk.ConfigSection{{Root: configRootInterface, Data: raw}})
		require.NoError(t, err)
	})

	t.Run("refuses both ends of same cross-connect in one bridge under vpp", func(t *testing.T) {
		const raw = `{"interface":{"backend":"vpp","cross-connect":{"xc0":{"port":{"xc-a":{},"xc-b":{}}}},"bridge":{"br0":{"member":["xc-a","xc-b"]}}}}`
		_, err := parseAndVerifyIfaceSections([]sdk.ConfigSection{{Root: configRootInterface, Data: raw}})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "L2 forwarding loop")
		assert.Contains(t, err.Error(), "delete interface bridge br0 member xc-b")
	})

	t.Run("allows untagged two-port cross-connect under vpp", func(t *testing.T) {
		const raw = `{"interface":{"backend":"vpp","cross-connect":{"xc0":{"port":{"xc-a":{"unit":{"0":{"ipv4":{"address":["192.0.2.1/30"]}}}},"xc-b":{"unit":{"0":{"ipv4":{"address":["192.0.2.2/30"]}}}}}}}}}`
		cfg, err := parseAndVerifyIfaceSections([]sdk.ConfigSection{{Root: configRootInterface, Data: raw}})
		require.NoError(t, err)
		require.Len(t, cfg.CrossConnect, 1)
	})
}

// VALIDATES: spec-vrf-vpp-advanced Phase 3 (AC-3): VPP bridge domains accept
// distinct cross-connect pipes (including different VLANs on one trunk) while
// refusing same-cross-connect L2 forwarding loops and bridge stp true.
// PREVENTS: both ends of one untagged or per-VLAN pipe joining the same bridge
// domain on VPP.
func TestVerifyCrossConnectVPPAllowsVLANAndBridgeRefusesLoop(t *testing.T) {
	t.Run("allows three distinct cross-connects in one VPP bridge", func(t *testing.T) {
		const raw = `{"interface":{"backend":"vpp","cross-connect":{"xc-r":{"port":{"xr-a":{},"xr-b":{}}},"xc-b":{"port":{"xb-a":{},"xb-b":{}}},"xc-g":{"port":{"xg-a":{},"xg-b":{}}}},"bridge":{"br0":{"member":["xr-b","xb-b","xg-b"]}}}}`
		_, err := parseAndVerifyIfaceSections([]sdk.ConfigSection{{Root: configRootInterface, Data: raw}})
		require.NoError(t, err)
	})

	t.Run("allows different VLANs of same cross-connect in one bridge", func(t *testing.T) {
		const raw = `{"interface":{"backend":"vpp","cross-connect":{"xc0":{"port":{"xc-a":{"unit":{"10":{"vlan-id":"10"}}},"xc-b":{"unit":{"20":{"vlan-id":"20"}}}}}},"bridge":{"br0":{"member":["xc-a.10","xc-b.20"]}}}}`
		_, err := parseAndVerifyIfaceSections([]sdk.ConfigSection{{Root: configRootInterface, Data: raw}})
		require.NoError(t, err)
	})

	t.Run("refuses both ends of same per-VLAN pipe in one bridge", func(t *testing.T) {
		const raw = `{"interface":{"backend":"vpp","cross-connect":{"xc0":{"port":{"xc-a":{"unit":{"10":{"vlan-id":"10"}}},"xc-b":{"unit":{"10":{"vlan-id":"10"}}}}}},"bridge":{"br0":{"member":["xc-a.10","xc-b.10"]}}}}`
		_, err := parseAndVerifyIfaceSections([]sdk.ConfigSection{{Root: configRootInterface, Data: raw}})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "L2 forwarding loop")
		assert.Contains(t, err.Error(), "delete interface bridge br0 member xc-b.10")
	})

	t.Run("refuses bridge stp true with cross-connect members under vpp", func(t *testing.T) {
		const raw = `{"interface":{"backend":"vpp","cross-connect":{"xc-r":{"port":{"xr-a":{},"xr-b":{}}}},"bridge":{"br0":{"stp":"true","member":["xr-b"]}}}}`
		_, err := parseAndVerifyIfaceSections([]sdk.ConfigSection{{Root: configRootInterface, Data: raw}})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "bridge STP is not supported on VPP")
		assert.Contains(t, err.Error(), "delete interface bridge br0 stp")
	})
}

// VALIDATES: spec-vrf Phase C (AC-9): applyCrossConnects through TableCreatorIn
// binds newly created cross-connect port ends directly into their target VPP
// tables before addresses are installed, and detaches/deletes cleanly when
// moving to default or removing the cross-connect and instance.
// PREVENTS: pipe ends receiving addresses in table 0 before VRF placement.
func TestCrossConnectVPPTablePlacementAndTeardown(t *testing.T) {
	tb := newVPPTableFakeBackend()
	tb.tables4[100] = "main-100"
	tb.tables6[100] = "main-100"

	twoVRFs, err := networkinstance.NewRegistry([]networkinstance.Instance{
		{Name: "red", TableID: 1001, Interfaces: []string{"xc-a"}},
		{Name: "blue", TableID: 1002, Interfaces: []string{"xc-b"}},
	})
	require.NoError(t, err)

	cfg1 := &ifaceConfig{
		Backend:        vppBackendName,
		Instances:      twoVRFs,
		VPPMainTableID: 100,
		CrossConnect: []crossConnect{{
			Name: "xc0",
			Ports: [2]ifaceEntry{
				{Name: "xc-a", Units: []unitEntry{{Label: "0", Addresses: []string{"192.0.2.1/30"}}}},
				{Name: "xc-b", Units: []unitEntry{{Label: "0", Addresses: []string{"192.0.2.2/30"}}}},
			},
		}},
	}

	require.Empty(t, applyConfig(cfg1, nil, tb))
	assert.Equal(t, uint32(1001), tb.ifTable4["xc-a"])
	assert.Equal(t, uint32(1001), tb.ifTable6["xc-a"])
	assert.Equal(t, uint32(1002), tb.ifTable4["xc-b"])
	assert.Equal(t, uint32(1002), tb.ifTable6["xc-b"])
	// Verify ensure-table happens before set-table for both ports.
	ensureRed := indexOfString(tb.ops, "ensure-table:red")
	ensureBlue := indexOfString(tb.ops, "ensure-table:blue")
	setA := indexOfString(tb.ops, "set-table:xc-a")
	setB := indexOfString(tb.ops, "set-table:xc-b")
	require.True(t, ensureRed >= 0 && ensureBlue >= 0 && setA > ensureRed && setB > ensureBlue, "ops=%v", tb.ops)

	// Remove blue (xc-b falls back to main table 100 while red keeps xc-a).
	redOnly, err := networkinstance.NewRegistry([]networkinstance.Instance{
		{Name: "red", TableID: 1001, Interfaces: []string{"xc-a"}},
	})
	require.NoError(t, err)
	cfg2 := &ifaceConfig{
		Backend:        vppBackendName,
		Instances:      redOnly,
		VPPMainTableID: 100,
		CrossConnect:   cfg1.CrossConnect,
	}
	require.Empty(t, applyConfig(cfg2, cfg1, tb))
	assert.Equal(t, uint32(1001), tb.ifTable4["xc-a"])
	assert.Equal(t, uint32(100), tb.ifTable4["xc-b"])
	assert.Equal(t, uint32(100), tb.ifTable6["xc-b"])
	_, hasBlue4 := tb.tables4[1002]
	assert.False(t, hasBlue4)

	// Remove red and xc0 together cleanly.
	cfg3 := &ifaceConfig{
		Backend:        vppBackendName,
		VPPMainTableID: 100,
	}
	require.Empty(t, applyConfig(cfg3, cfg2, tb))
	_, hasRed4 := tb.tables4[1001]
	assert.False(t, hasRed4)
	_, hasA := tb.ifaces["xc-a"]
	_, hasB := tb.ifaces["xc-b"]
	assert.False(t, hasA)
	assert.False(t, hasB)
}

// VALIDATES: spec-vrf-vpp-advanced Phase 2: per-VLAN cross-connect units
// bind directly into their configured VRF tables via TableCreatorIn.CreateVLAN
// and fall back cleanly to the VPP main table when detached.
// PREVENTS: cross-connect VLAN pipe ends receiving addresses in table 0
// before VRF placement.
func TestCrossConnectVPPVLANTablePlacement(t *testing.T) {
	tb := newVPPTableFakeBackend()
	tb.tables4[100] = "main-100"
	tb.tables6[100] = "main-100"

	vrfs, err := networkinstance.NewRegistry([]networkinstance.Instance{
		{Name: "red-10", TableID: 1001, Interfaces: []string{"xc-a.10"}},
		{Name: "blue-10", TableID: 1002, Interfaces: []string{"xc-b.10"}},
		{Name: "red-20", TableID: 1003, Interfaces: []string{"xc-a.20"}},
		{Name: "blue-20", TableID: 1004, Interfaces: []string{"xc-b.20"}},
	})
	require.NoError(t, err)

	cfg1 := &ifaceConfig{
		Backend:        vppBackendName,
		Instances:      vrfs,
		VPPMainTableID: 100,
		CrossConnect: []crossConnect{{
			Name: "xc0",
			Ports: [2]ifaceEntry{
				{Name: "xc-a", Units: []unitEntry{
					{Label: "10", VLANID: 10, Addresses: []string{"10.10.0.1/30"}},
					{Label: "20", VLANID: 20, Addresses: []string{"10.20.0.1/30"}},
				}},
				{Name: "xc-b", Units: []unitEntry{
					{Label: "10", VLANID: 10, Addresses: []string{"10.10.0.2/30"}},
					{Label: "20", VLANID: 20, Addresses: []string{"10.20.0.2/30"}},
				}},
			},
		}},
	}

	require.Empty(t, applyConfig(cfg1, nil, tb))
	assert.Equal(t, uint32(100), tb.ifTable4["xc-a"])
	assert.Equal(t, uint32(100), tb.ifTable4["xc-b"])
	assert.Equal(t, uint32(1001), tb.ifTable4["xc-a.10"])
	assert.Equal(t, uint32(1001), tb.ifTable6["xc-a.10"])
	assert.Equal(t, uint32(1002), tb.ifTable4["xc-b.10"])
	assert.Equal(t, uint32(1002), tb.ifTable6["xc-b.10"])
	assert.Equal(t, uint32(1003), tb.ifTable4["xc-a.20"])
	assert.Equal(t, uint32(1003), tb.ifTable6["xc-a.20"])
	assert.Equal(t, uint32(1004), tb.ifTable4["xc-b.20"])
	assert.Equal(t, uint32(1004), tb.ifTable6["xc-b.20"])
	ensureRed10 := indexOfString(tb.ops, "ensure-table:red-10")
	setA10 := indexOfString(tb.ops, "set-table:xc-a.10")
	require.True(t, ensureRed10 >= 0 && setA10 > ensureRed10, "ops=%v", tb.ops)

	// Detach blue-20 and tear down VLAN 20 while keeping VLAN 10 bound.
	vrfs2, err := networkinstance.NewRegistry([]networkinstance.Instance{
		{Name: "red-10", TableID: 1001, Interfaces: []string{"xc-a.10"}},
		{Name: "blue-10", TableID: 1002, Interfaces: []string{"xc-b.10"}},
	})
	require.NoError(t, err)
	cfg2 := &ifaceConfig{
		Backend:        vppBackendName,
		Instances:      vrfs2,
		VPPMainTableID: 100,
		CrossConnect: []crossConnect{{
			Name: "xc0",
			Ports: [2]ifaceEntry{
				{Name: "xc-a", Units: []unitEntry{{Label: "10", VLANID: 10, Addresses: []string{"10.10.0.1/30"}}}},
				{Name: "xc-b", Units: []unitEntry{{Label: "10", VLANID: 10, Addresses: []string{"10.10.0.2/30"}}}},
			},
		}},
	}
	require.Empty(t, applyConfig(cfg2, cfg1, tb))
	assert.Equal(t, uint32(1001), tb.ifTable4["xc-a.10"])
	assert.Equal(t, uint32(1002), tb.ifTable4["xc-b.10"])
	_, hasA20 := tb.ifaces["xc-a.20"]
	_, hasB20 := tb.ifaces["xc-b.20"]
	assert.False(t, hasA20)
	assert.False(t, hasB20)
	_, hasRed20 := tb.tables4[1003]
	_, hasBlue20 := tb.tables4[1004]
	assert.False(t, hasRed20)
	assert.False(t, hasBlue20)
}

func indexOfString(s []string, want string) int {
	for i := range s {
		if s[i] == want {
			return i
		}
	}
	return -1
}

// VALIDATES: spec-vrf AC-8: bridge apply skips BridgeSetSTP on VPP when
// stpHeld == BridgeSTPUnreported, verify refuses explicit bridge stp true on
// VPP, and Linux kernel backend keeps writing BridgeSetSTP(..., false) when
// stpHeld == BridgeSTPUnreported.
// PREVENTS: spurious bridge STP write failures on VPP or regressing kernel
// unprivilegedBackend behavior.
func TestBridgeSTPSkipVPPPreservesKernel(t *testing.T) {
	t.Run("vpp skips BridgeSetSTP when stpHeld is BridgeSTPUnreported", func(t *testing.T) {
		resetAddressOwners(t)
		fb := newVPPTableFakeBackend()
		var br bridgeEntry
		br.Name = "br0"
		cfg := &ifaceConfig{
			Backend: vppBackendName,
			Bridge:  []bridgeEntry{br},
		}
		require.Empty(t, applyConfig(cfg, nil, fb))
		_, wrote := fb.stpSet["br0"]
		assert.False(t, wrote, "VPP must skip BridgeSetSTP when stpHeld is BridgeSTPUnreported")
	})

	t.Run("vpp verify refuses explicit bridge stp true", func(t *testing.T) {
		const raw = `{"interface":{"backend":"vpp","bridge":{"br0":{"stp":"true"}}}}`
		_, err := parseAndVerifyIfaceSections([]sdk.ConfigSection{{Root: configRootInterface, Data: raw}})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "bridge STP is not supported on VPP")
		assert.Contains(t, err.Error(), "delete interface bridge br0 stp")
	})

	t.Run("kernel preserves BridgeSetSTP false on BridgeSTPUnreported", func(t *testing.T) {
		resetAddressOwners(t)
		fb := &fakeBackend{ifaces: map[string]fakeIface{}}
		var br bridgeEntry
		br.Name = "br0"
		cfg := &ifaceConfig{
			Backend: defaultBackendName,
			Bridge:  []bridgeEntry{br},
		}
		require.Empty(t, applyConfig(cfg, nil, fb))
		val, wrote := fb.stpSet["br0"]
		assert.True(t, wrote, "kernel backend must keep writing BridgeSetSTP on BridgeSTPUnreported")
		assert.False(t, val)
		assert.Equal(t, BridgeSTPOff, fb.ifaces["br0"].stp)
	})
}
