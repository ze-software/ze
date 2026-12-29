// Design: docs/architecture/cli/command-namespacing.md -- VPP data-plane acceptance, listener admission, and show view

package networkinstance

import (
	"errors"
	"net/netip"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/iface/ifacekind"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

func init() {
	// Register a test-only non-LCP interface kind so lcpEligibleInterfaces
	// distinguishes LCP-shadowed kinds (HostSide: true) from non-LCP kinds.
	_ = ifacekind.Register("test-nolcp", ifacekind.Names{PeerLeaf: "peer"})
	_ = ifacekind.Register("test-lcp", ifacekind.Names{HostSide: true})
}

// VALIDATES: spec-vrf Phase A (AC-1): network-instance data plane feature
// accepts both kernel and vpp planes.
// PREVENTS: config rejection pruning network instances whenever interface
// backend is set to vpp.
func TestVPPDataPlaneFeatureAdmitsVPP(t *testing.T) {
	dp := networkInstanceDataPlane()
	assert.Contains(t, dp.Planes, "kernel")
	assert.Contains(t, dp.Planes, "vpp")
}

// VALIDATES: spec-vrf Phase A (AC-5): named-instance listeners on VPP are
// admitted only when vpp.lcp.enabled is true, vpp.lcp.netns is empty,
// fib.kernel is present, and the instance contains at least one enabled,
// unbarred interface with an LCP host shadow.
// PREVENTS: silently accepting an unreachable VRF listener on VPP or
// blocking reachable VPP+LCP listeners.
func TestVPPListenerAdmissionConditions(t *testing.T) {
	reg, err := ni.NewRegistry([]ni.Instance{
		{Name: "mgmt", TableID: 1000, Interfaces: []string{"wan0"}},
		{Name: "bridgeonly", TableID: 1001, Interfaces: []string{"br0"}},
		{Name: "disabledonly", TableID: 1002, Interfaces: []string{"dis0"}},
		{Name: "bondmem", TableID: 1003, Interfaces: []string{"mbr0"}},
		{Name: "mirrordest", TableID: 1004, Interfaces: []string{"cap0"}},
		{Name: "vlanlcp", TableID: 1005, Interfaces: []string{"wan1.100"}},
		{Name: "empty", TableID: 1006},
	})
	require.NoError(t, err)

	baseRoot := func() map[string]any {
		return map[string]any{
			"vpp": map[string]any{
				"lcp": map[string]any{
					"enabled": "true",
					"netns":   "",
				},
			},
			"fib": map[string]any{
				"kernel": map[string]any{},
			},
			"interface": map[string]any{
				"test-lcp": map[string]any{
					"wan0": map[string]any{
						"unit": map[string]any{
							"0": map[string]any{
								"ipv4": map[string]any{"address": []any{"192.0.2.1/24"}},
							},
						},
					},
					"wan1": map[string]any{
						"unit": map[string]any{
							"u100": map[string]any{
								"vlan-id": "100",
							},
						},
					},
					"dis0": map[string]any{
						"disable": map[string]any{},
					},
					"mbr0": map[string]any{},
					"cap0": map[string]any{},
					"src0": map[string]any{
						"mirror": map[string]any{"ingress": "cap0"},
					},
				},
				"bond": map[string]any{
					"bond0": map[string]any{
						"member": []any{"mbr0"},
					},
				},
				"test-nolcp": map[string]any{
					"br0": map[string]any{},
				},
			},
		}
	}

	kinds := []string{"test-lcp", "test-nolcp", "bond"}
	entryFor := func(instance, ip string) config.ListenerEntry {
		return config.ListenerEntry{
			Path:     "environment ssh server oob",
			Instance: instance,
			Address:  ip,
			Enabled:  true,
			Service:  config.ListenerService{Name: "ssh", OpensInInstances: true},
		}
	}

	t.Run("admits when all four conditions hold", func(t *testing.T) {
		j := listenerJudge{instances: reg, root: baseRoot(), kinds: kinds, vpp: true, addresses: map[string]*ni.InstanceAddresses{}}
		e := entryFor("mgmt", "0.0.0.0")
		assert.NoError(t, j.refuse(&e))
	})

	t.Run("admits when vpp lcp enabled defaults to true (omitted vpp container)", func(t *testing.T) {
		root := baseRoot()
		delete(root, "vpp")
		j := listenerJudge{instances: reg, root: root, kinds: kinds, vpp: true, addresses: map[string]*ni.InstanceAddresses{}}
		e := entryFor("mgmt", "192.0.2.1")
		assert.NoError(t, j.refuse(&e))
	})

	t.Run("admits enabled VLAN unit on LCP-shadowed parent", func(t *testing.T) {
		j := listenerJudge{instances: reg, root: baseRoot(), kinds: kinds, vpp: true, addresses: map[string]*ni.InstanceAddresses{}}
		e := entryFor("vlanlcp", "::")
		assert.NoError(t, j.refuse(&e))
	})

	mustMap := func(t *testing.T, m map[string]any, key string) map[string]any {
		t.Helper()
		sub, ok := m[key].(map[string]any)
		require.True(t, ok, "expected map at %q", key)
		return sub
	}

	t.Run("refuses when vpp.lcp.enabled is false", func(t *testing.T) {
		root := baseRoot()
		mustMap(t, mustMap(t, root, "vpp"), "lcp")["enabled"] = "false"
		j := listenerJudge{instances: reg, root: root, kinds: kinds, vpp: true, addresses: map[string]*ni.InstanceAddresses{}}
		e := entryFor("mgmt", "0.0.0.0")
		err := j.refuse(&e)
		require.Error(t, err)
		refusal, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok)
		assert.Contains(t, refusal.Why(), "vpp lcp enabled true")
		assert.Contains(t, refusal.Fix(), "set vpp lcp enabled true")
	})

	t.Run("refuses when vpp.lcp.netns is non-empty", func(t *testing.T) {
		root := baseRoot()
		mustMap(t, mustMap(t, root, "vpp"), "lcp")["netns"] = "dataplane"
		j := listenerJudge{instances: reg, root: root, kinds: kinds, vpp: true, addresses: map[string]*ni.InstanceAddresses{}}
		e := entryFor("mgmt", "0.0.0.0")
		err := j.refuse(&e)
		require.Error(t, err)
		refusal, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok)
		assert.Contains(t, refusal.Why(), "vpp lcp netns")
		assert.Contains(t, refusal.Fix(), "delete vpp lcp netns")
	})

	t.Run("refuses when fib kernel is missing", func(t *testing.T) {
		root := baseRoot()
		delete(root, "fib")
		j := listenerJudge{instances: reg, root: root, kinds: kinds, vpp: true, addresses: map[string]*ni.InstanceAddresses{}}
		e := entryFor("mgmt", "0.0.0.0")
		err := j.refuse(&e)
		require.Error(t, err)
		refusal, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok)
		assert.Contains(t, refusal.Why(), "fib kernel")
		assert.Contains(t, refusal.Fix(), "set fib kernel")
	})

	for _, name := range []string{"bridgeonly", "disabledonly", "bondmem", "mirrordest", "empty"} {
		t.Run("refuses instance without eligible LCP interface: "+name, func(t *testing.T) {
			j := listenerJudge{instances: reg, root: baseRoot(), kinds: kinds, vpp: true, addresses: map[string]*ni.InstanceAddresses{}}
			e := entryFor(name, "0.0.0.0")
			err := j.refuse(&e)
			require.Error(t, err)
			refusal, ok := errors.AsType[*opererr.Error](err)
			require.True(t, ok)
			assert.Contains(t, refusal.Why(), "LCP host shadow")
			assert.Contains(t, refusal.Fix(), "delete environment ssh server oob network-instance")
		})
	}

	t.Run("still refuses loopback and cross-instance address when VPP LCP admits", func(t *testing.T) {
		j := listenerJudge{instances: reg, root: baseRoot(), kinds: kinds, vpp: true, addresses: map[string]*ni.InstanceAddresses{}}
		loop := entryFor("mgmt", "127.0.0.1")
		err := j.refuse(&loop)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "loopback")

		// Check cross-instance address mismatch via default wan0 (not in empty? no, put eth_def in default).
		root := baseRoot()
		mustMap(t, mustMap(t, root, "interface"), "test-lcp")["def0"] = map[string]any{
			"unit": map[string]any{
				"0": map[string]any{
					"ipv4": map[string]any{"address": []any{"198.51.100.1/24"}},
				},
			},
		}
		j2 := listenerJudge{instances: reg, root: root, kinds: kinds, vpp: true, addresses: map[string]*ni.InstanceAddresses{}}
		wrong := entryFor("mgmt", "198.51.100.1")
		err = j2.refuse(&wrong)
		require.Error(t, err)
		assert.Contains(t, err.Error(), `belongs to network instance default`)
		_ = netip.IPv4Unspecified()
	})

	t.Run("admits cross-connect ports under host LCP and refuses when bridged or LCP disabled", func(t *testing.T) {
		mixedReg, err := ni.NewRegistry([]ni.Instance{
			{Name: "mgmt", TableID: 1000, Interfaces: []string{"wan0", "xc-a"}},
			{Name: "xconly", TableID: 1007, Interfaces: []string{"xc-b"}},
		})
		require.NoError(t, err)
		makeXCRoot := func() map[string]any {
			root := baseRoot()
			mustMap(t, root, "interface")["cross-connect"] = map[string]any{
				"xc0": map[string]any{
					"port": map[string]any{
						"xc-a": map[string]any{
							"unit": map[string]any{
								"0": map[string]any{"ipv4": map[string]any{"address": []any{"203.0.113.1/30"}}},
							},
						},
						"xc-b": map[string]any{
							"unit": map[string]any{
								"0": map[string]any{"ipv4": map[string]any{"address": []any{"203.0.113.2/30"}}},
							},
						},
						"xc-def": map[string]any{
							"unit": map[string]any{
								"0": map[string]any{"ipv4": map[string]any{"address": []any{"203.0.113.5/30"}}},
							},
						},
					},
				},
			}
			return root
		}
		allKinds := append(slices.Clone(kinds), "cross-connect")
		j := listenerJudge{instances: mixedReg, root: makeXCRoot(), kinds: allKinds, vpp: true, addresses: map[string]*ni.InstanceAddresses{}}

		// Named instance holding only unbridged cross-connect port xc-b is admitted under host LCP.
		xcOnly := entryFor("xconly", "0.0.0.0")
		assert.NoError(t, j.refuse(&xcOnly))

		// Named instance explicit bind to xc-a's IP and default explicit bind to xc-def's IP are admitted.
		onXCAddr := entryFor("mgmt", "203.0.113.1")
		assert.NoError(t, j.refuse(&onXCAddr))

		onDefaultXC := entryFor(ni.DefaultName, "203.0.113.5")
		assert.NoError(t, j.refuse(&onDefaultXC))

		// Bridging a cross-connect port bars its LCP host shadow in both named and default instances.
		bridgedRoot := makeXCRoot()
		mustMap(t, bridgedRoot, "interface")["bridge"] = map[string]any{
			"br0": map[string]any{
				"member": []any{"xc-a", "xc-b", "xc-def"},
			},
		}
		jBridged := listenerJudge{instances: mixedReg, root: bridgedRoot, kinds: allKinds, vpp: true, addresses: map[string]*ni.InstanceAddresses{}}
		require.Error(t, jBridged.refuse(&xcOnly))
		err = jBridged.refuse(&onXCAddr)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "no LCP host shadow")
		err = jBridged.refuse(&onDefaultXC)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "cross-connect port xc-def")

		// Default-instance explicit bind to a cross-connect IP is still refused when vpp.lcp.enabled is false or netns is set.
		disabledRoot := makeXCRoot()
		mustMap(t, mustMap(t, disabledRoot, "vpp"), "lcp")["enabled"] = "false"
		jDisabled := listenerJudge{instances: mixedReg, root: disabledRoot, kinds: allKinds, vpp: true, addresses: map[string]*ni.InstanceAddresses{}}
		err = jDisabled.refuse(&onDefaultXC)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "set vpp lcp enabled true")

		netnsRoot := makeXCRoot()
		mustMap(t, mustMap(t, netnsRoot, "vpp"), "lcp")["netns"] = "dataplane"
		jNetns := listenerJudge{instances: mixedReg, root: netnsRoot, kinds: allKinds, vpp: true, addresses: map[string]*ni.InstanceAddresses{}}
		err = jNetns.refuse(&onDefaultXC)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "delete vpp lcp netns")
	})
}

type fakeVPPShowTableBackend struct {
	tables   []iface.InstanceTable
	bindings []iface.InterfaceTableBinding
	listErr  error
}

func (f *fakeVPPShowTableBackend) SetMainTableID(uint32)                    {}
func (f *fakeVPPShowTableBackend) MainTableID() uint32                      { return 0 }
func (f *fakeVPPShowTableBackend) EnsureInstanceTable(uint32, string) error { return nil }
func (f *fakeVPPShowTableBackend) DeleteInstanceTable(uint32) error         { return nil }
func (f *fakeVPPShowTableBackend) SetInterfaceTable(string, uint32) error   { return nil }
func (f *fakeVPPShowTableBackend) TableCreatorIn(uint32, func(string) uint32) iface.DeviceCreator {
	return nil
}
func (f *fakeVPPShowTableBackend) ListInstanceTables() ([]iface.InstanceTable, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.tables, nil
}
func (f *fakeVPPShowTableBackend) ListInterfaceTableBindings() ([]iface.InterfaceTableBinding, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.bindings, nil
}

// VALIDATES: spec-vrf Phase A (AC-2, AC-3): `show network instance` on VPP
// reports active when both IPv4 and IPv6 FIB tables exist, failed when either
// is missing, lists bound interfaces sorted per table, and fails cleanly when
// VPP does not answer.
// PREVENTS: silent empty/failed status or panics when showing VPP VRFs.
func TestShowNetworkInstanceVPPView(t *testing.T) {
	reg, err := ni.NewRegistry([]ni.Instance{
		{Name: "red", TableID: 1001, Interfaces: []string{"dum1", "dum0"}},
		{Name: "blue", TableID: 1002, Interfaces: []string{"wan0"}},
	})
	require.NoError(t, err)
	root := map[string]any{
		"interface": map[string]any{
			"test-lcp": map[string]any{
				"def0": map[string]any{},
				"dum0": map[string]any{},
				"dum1": map[string]any{},
				"wan0": map[string]any{},
			},
		},
	}
	kinds := []string{"test-lcp"}

	tb := &fakeVPPShowTableBackend{
		tables: []iface.InstanceTable{
			{TableID: 0, IsIP6: false, Name: "ipv4-VRF:0"},
			{TableID: 0, IsIP6: true, Name: "ipv6-VRF:0"},
			{TableID: 1001, IsIP6: false, Name: "red"},
			{TableID: 1001, IsIP6: true, Name: "red"},
			// blue (1002) deliberately missing IPv6 table -> failed
			{TableID: 1002, IsIP6: false, Name: "blue"},
		},
		bindings: []iface.InterfaceTableBinding{
			{Name: "dum1", Table4: 1001, Table6: 1001},
			{Name: "dum0", Table4: 1001, Table6: 1001},
			{Name: "wan0", Table4: 1002, Table6: 1002},
			{Name: "def0", Table4: 0, Table6: 0},
		},
	}

	rows, err := rowsOnVPP(reg, root, kinds, nil, tb, "")
	require.NoError(t, err)
	require.Len(t, rows, 3)

	assert.Equal(t, showNetworkInstanceRow{
		Name: "default", TableID: 254, State: stateActive, Interfaces: []string{"def0"},
	}, rows[0])
	assert.Equal(t, showNetworkInstanceRow{
		Name: "blue", TableID: 1002, State: stateFailed, Interfaces: []string{"wan0"},
	}, rows[1])
	assert.Equal(t, showNetworkInstanceRow{
		Name: "red", TableID: 1001, State: stateActive, Interfaces: []string{"dum0", "dum1"},
	}, rows[2])

	filtered, err := rowsOnVPP(reg, root, kinds, []sdk.PipeOperation{limit("table", "1001")}, tb, "")
	require.NoError(t, err)
	require.Len(t, filtered, 1)
	assert.Equal(t, "red", filtered[0].Name)

	tbErr := &fakeVPPShowTableBackend{listErr: errors.New("vpp offline")}
	_, err = rowsOnVPP(reg, root, kinds, nil, tbErr, "")
	require.Error(t, err)
	_, ok := errors.AsType[*opererr.Error](err)
	assert.True(t, ok, "expected structured opererr on VPP read failure")
}
