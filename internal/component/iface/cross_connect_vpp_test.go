// Design: docs/features/interfaces.md -- VPP cross-connect Option A verify and placement tests

package iface

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/iface/ifacekind"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// VALIDATES: spec-vrf Phase C (AC-9): Option A verify refusals on backend vpp
// reject VLAN units on cross-connect ports and bridges referencing
// cross-connect ports, while accepting untagged VPP cross-connects and
// kernel cross-connects with VLAN units.
// PREVENTS: tagged sub-interfaces on VPP pipe (unsupported in VPP v26.06) or
// VPP bridges over cross-connect ports slipping past verify.
func TestCrossConnectVPPVerifyRefusals(t *testing.T) {
	t.Run("cross-connect has no LCP host shadow", func(t *testing.T) {
		assert.False(t, ifacekind.Of(zeTypeCrossConnect).HostSide)
	})

	t.Run("refuses vlan-id unit on cross-connect port under vpp", func(t *testing.T) {
		const raw = `{"interface":{"backend":"vpp","cross-connect":{"xc0":{"port":{"xc-a":{"unit":{"100":{"vlan-id":"100","ipv4":{"address":["192.0.2.1/30"]}}}},"xc-b":{}}}}}}`
		_, err := parseAndVerifyIfaceSections([]sdk.ConfigSection{{Root: configRootInterface, Data: raw}})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "VLAN sub-interfaces on a cross-connect port are not supported on VPP")
		assert.Contains(t, err.Error(), "delete interface cross-connect xc0 port xc-a unit 100 vlan-id")
	})

	t.Run("allows vlan-id unit on cross-connect port under kernel", func(t *testing.T) {
		const raw = `{"interface":{"backend":"kernel","cross-connect":{"xc0":{"port":{"xc-a":{"unit":{"100":{"vlan-id":"100","ipv4":{"address":["192.0.2.1/30"]}}}},"xc-b":{}}}}}}`
		_, err := parseAndVerifyIfaceSections([]sdk.ConfigSection{{Root: configRootInterface, Data: raw}})
		require.NoError(t, err)
	})

	t.Run("refuses bridge naming a cross-connect port under vpp", func(t *testing.T) {
		const raw = `{"interface":{"backend":"vpp","cross-connect":{"xc0":{"port":{"xc-a":{},"xc-b":{}}}},"bridge":{"br0":{"member":["xc-a"]}}}}`
		_, err := parseAndVerifyIfaceSections([]sdk.ConfigSection{{Root: configRootInterface, Data: raw}})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "is a cross-connect port, which cannot join a bridge on VPP")
		assert.Contains(t, err.Error(), "delete interface bridge br0 member xc-a")
	})

	t.Run("allows untagged two-port cross-connect under vpp", func(t *testing.T) {
		const raw = `{"interface":{"backend":"vpp","cross-connect":{"xc0":{"port":{"xc-a":{"unit":{"0":{"ipv4":{"address":["192.0.2.1/30"]}}}},"xc-b":{"unit":{"0":{"ipv4":{"address":["192.0.2.2/30"]}}}}}}}}}`
		cfg, err := parseAndVerifyIfaceSections([]sdk.ConfigSection{{Root: configRootInterface, Data: raw}})
		require.NoError(t, err)
		require.Len(t, cfg.CrossConnect, 1)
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
