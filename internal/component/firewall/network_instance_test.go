// Design: docs/architecture/firewall/README.md -- network-instance firewall validation, topology, and ze_vrf_conntrack

package firewall

import (
	"errors"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	_ "github.com/ze-software/ze/internal/component/iface/yang"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

type readbackBackend struct {
	countingBackend
	last []Table
}

func (r *readbackBackend) Apply(desired []Table) error {
	if err := r.countingBackend.Apply(desired); err != nil {
		return err
	}
	// Simulate kernel readback: no Topology, no mark and no binding.
	stripped := CloneTables(desired)
	for i := range stripped {
		stripped[i].Topology = nil
		stripped[i].ConfiguredNames = false
		stripped[i].Binding = nil
	}
	r.last = stripped
	return nil
}

func (r *readbackBackend) ListTables() ([]Table, error) {
	return CloneTables(r.last), nil
}

func installReadbackBackend(t *testing.T, name string) *[]Table {
	t.Helper()
	resetBackends()
	resetTables()
	StoreLastApplied(nil)
	t.Cleanup(func() {
		resetBackends()
		resetTables()
		StoreLastApplied(nil)
	})
	var applied []Table
	b := &readbackBackend{}
	b.onApply = func(d []Table) { applied = CloneTables(d) }
	require.NoError(t, RegisterBackend(name, func() (Backend, error) { return b, nil }))
	require.NoError(t, LoadBackend(name))
	return &applied
}

func TestNetworkInstanceFirewallValidation(t *testing.T) {
	netJSON := `{
		"network": {
			"instance": {
				"blue": {"table": "1002", "interface": ["eth2"]},
				"red":  {"table": "1001", "interface": ["wan", "eth0.100"]}
			}
		}
	}`
	ifaceJSON := `{
		"interface": {
			"backend": "kernel",
			"ethernet": {
				"wan":  {"os-name": "eth1"},
				"eth0": {"unit": {"100": {"vlan-id": "100"}}},
				"eth2": {},
				"eth3": {}
			}
		}
	}`
	fwAcceptJSON := `{
		"firewall": {
			"backend": "kernel",
			"table": {
				"filter": {
					"family": "inet",
					"chain": {
						"ingress": {
							"type": "filter", "hook": "ingress", "priority": "-400", "policy": "accept",
							"term": {"in-red": {"when": {"input-network-instance": "red"}, "then": {"accept": {}}}}
						},
						"prerouting": {
							"type": "filter", "hook": "prerouting", "priority": "-150", "policy": "accept",
							"term": {"in-default": {"when": {"input-network-instance": "default"}, "then": {"accept": {}}}}
						},
						"input": {
							"type": "filter", "hook": "input", "priority": "0", "policy": "accept",
							"term": {"jump-in": {"then": {"jump": "sub-in"}}}
						},
						"forward": {
							"type": "filter", "hook": "forward", "priority": "0", "policy": "accept",
							"term": {"both": {"when": {"input-network-instance": "red", "output-network-instance": "blue"}, "then": {"accept": {}}}}
						},
						"output": {
							"type": "filter", "hook": "output", "priority": "0", "policy": "accept",
							"term": {"jump-out": {"then": {"jump": "sub-out"}}}
						},
						"postrouting": {
							"type": "filter", "hook": "postrouting", "priority": "100", "policy": "accept",
							"term": {"out-default": {"when": {"output-network-instance": "default"}, "then": {"accept": {}}}}
						},
						"egress": {
							"type": "filter", "hook": "egress", "priority": "400", "policy": "accept",
							"term": {"out-blue": {"when": {"output-network-instance": "blue"}, "then": {"accept": {}}}}
						},
						"sub-in": {
							"term": {"sub-in-red": {"when": {"input-network-instance": "red"}, "then": {"accept": {}}}}
						},
						"sub-out": {
							"term": {"sub-out-blue": {"when": {"output-network-instance": "blue"}, "then": {"accept": {}}}}
						},
						"orphan": {
							"term": {"unused": {"when": {"input-network-instance": "red", "output-network-instance": "blue"}, "then": {"accept": {}}}}
						}
					}
				}
			}
		}
	}`

	baseSections := []sdk.ConfigSection{
		{Root: configRootNetwork, Data: netJSON},
		{Root: configRootInterface, Data: ifaceJSON},
		{Root: ConfigRoot, Data: fwAcceptJSON},
	}

	t.Run("accepts valid base and regular chains and attaches sorted topology", func(t *testing.T) {
		cfg, err := parseAndVerifyFirewallSections(baseSections, nil)
		require.NoError(t, err)
		require.Len(t, cfg.Tables, 1)
		topo := cfg.Tables[0].Topology
		require.NotNil(t, topo)
		assert.Equal(t, []NetworkInstanceTopology{
			{Name: "blue", TableID: 1002, Members: []string{"eth2"}},
			{Name: "red", TableID: 1001, Members: []string{"eth0.100", "wan"}},
		}, topo.Instances)
		assert.Equal(t, []string{"eth0", "eth3"}, topo.DefaultInterfaces)
		assert.True(t, cfg.StaticTables[0].Equal(cfg.Tables[0]))

		// Verify RestoreConfigRoots includes network and interface.
		roots := RestoreConfigRoots()
		assert.Contains(t, roots, configRootNetwork)
		assert.Contains(t, roots, configRootInterface)

		// Verify ExplainPacket treats MatchInputNetworkInstance/MatchOutputNetworkInstance cleanly.
		traceRes, opErr := EvaluatePacket(cfg.Tables, TraceQuery{Table: "filter", Chain: "forward"})
		require.Nil(t, opErr)
		require.NotNil(t, traceRes)
		assert.True(t, traceRes.Incomplete)
	})

	t.Run("refuses unknown network instance with problem+why+fix", func(t *testing.T) {
		badFW := `{
			"firewall": {
				"backend": "kernel",
				"table": {
					"f": {
						"family": "inet",
						"chain": {
							"forward": {
								"type": "filter", "hook": "forward", "priority": "0", "policy": "accept",
								"term": {"t1": {"when": {"input-network-instance": "green"}, "then": {"accept": {}}}}
							}
						}
					}
				}
			}
		}`
		_, err := parseAndVerifyFirewallSections([]sdk.ConfigSection{
			{Root: configRootNetwork, Data: netJSON},
			{Root: configRootInterface, Data: ifaceJSON},
			{Root: ConfigRoot, Data: badFW},
		}, nil)
		require.Error(t, err)
		opErr, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok, "expected *opererr.Error, got %T: %v", err, err)
		assert.Contains(t, opErr.Problem(), `"green"`)
		assert.Contains(t, opErr.Why(), "blue")
		assert.Contains(t, opErr.Why(), "red")
		assert.Contains(t, opErr.Fix(), "set network instance green table")
	})

	t.Run("refuses deleting a network instance still referenced by firewall on reload", func(t *testing.T) {
		running, err := parseAndVerifyFirewallSections(baseSections, nil)
		require.NoError(t, err)

		noRed := `{"network": {"instance": {"blue": {"table": "1002", "interface": ["eth2"]}}}}`
		_, err = parseAndVerifyFirewallSections([]sdk.ConfigSection{
			{Root: configRootNetwork, Data: noRed},
		}, running)
		require.Error(t, err)
		assert.Contains(t, err.Error(), `"red"`)
	})

	t.Run("hook reachability on base and regular chains", func(t *testing.T) {
		cases := []struct {
			name   string
			chains string
			want   string
		}{
			{
				name:   "input-network-instance on output base chain",
				chains: `"out": {"type": "filter", "hook": "output", "priority": "0", "policy": "accept", "term": {"t": {"when": {"input-network-instance": "red"}, "then": {"accept": {}}}}}`,
				want:   "Hook output cannot match input-network-instance",
			},
			{
				name:   "input-network-instance on postrouting base chain",
				chains: `"post": {"type": "filter", "hook": "postrouting", "priority": "0", "policy": "accept", "term": {"t": {"when": {"input-network-instance": "red"}, "then": {"accept": {}}}}}`,
				want:   "Hook postrouting cannot match input-network-instance",
			},
			{
				name:   "input-network-instance on egress base chain",
				chains: `"eg": {"type": "filter", "hook": "egress", "priority": "0", "policy": "accept", "term": {"t": {"when": {"input-network-instance": "red"}, "then": {"accept": {}}}}}`,
				want:   "Hook egress cannot match input-network-instance",
			},
			{
				name: "input-network-instance in regular chain reachable from forward AND postrouting",
				chains: `
					"fwd": {"type": "filter", "hook": "forward", "priority": "0", "policy": "accept", "term": {"j1": {"then": {"jump": "sub"}}}},
					"post": {"type": "filter", "hook": "postrouting", "priority": "0", "policy": "accept", "term": {"j2": {"then": {"goto": "sub"}}}},
					"sub": {"term": {"t": {"when": {"input-network-instance": "red"}, "then": {"accept": {}}}}}`,
				want: `Base chain "post" at hook postrouting reaches chain "sub"`,
			},
			{
				name:   "output-network-instance on ingress base chain",
				chains: `"in": {"type": "filter", "hook": "ingress", "priority": "-400", "policy": "accept", "term": {"t": {"when": {"output-network-instance": "blue"}, "then": {"accept": {}}}}}`,
				want:   "Hook ingress cannot match output-network-instance",
			},
			{
				name:   "output-network-instance on prerouting base chain",
				chains: `"pre": {"type": "filter", "hook": "prerouting", "priority": "0", "policy": "accept", "term": {"t": {"when": {"output-network-instance": "blue"}, "then": {"accept": {}}}}}`,
				want:   "Hook prerouting cannot match output-network-instance",
			},
			{
				name:   "output-network-instance on input base chain",
				chains: `"in": {"type": "filter", "hook": "input", "priority": "0", "policy": "accept", "term": {"t": {"when": {"output-network-instance": "blue"}, "then": {"accept": {}}}}}`,
				want:   "Hook input cannot match output-network-instance",
			},
			{
				name: "output-network-instance in regular chain reachable from prerouting",
				chains: `
					"pre": {"type": "filter", "hook": "prerouting", "priority": "0", "policy": "accept", "term": {"j1": {"then": {"jump": "mid"}}}},
					"mid": {"term": {"j2": {"then": {"jump": "leaf"}}}},
					"leaf": {"term": {"t": {"when": {"output-network-instance": "blue"}, "then": {"accept": {}}}}}`,
				want: `Base chain "pre" at hook prerouting reaches chain "leaf"`,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				fw := `{"firewall":{"backend":"kernel","table":{"t":{"family":"inet","chain":{` + tc.chains + `}}}}}`
				_, err := parseAndVerifyFirewallSections([]sdk.ConfigSection{
					{Root: configRootNetwork, Data: netJSON},
					{Root: ConfigRoot, Data: fw},
				}, nil)
				require.Error(t, err)
				opErr, ok := errors.AsType[*opererr.Error](err)
				require.True(t, ok, "expected *opererr.Error, got %T: %v", err, err)
				assert.Contains(t, opErr.Why(), tc.want)
			})
		}
	})

	t.Run("ze_vrf_conntrack reservation, generation, teardown, and audit/drift ignore Topology", func(t *testing.T) {
		owner, held := tableReservedBy(vrfConntrackTableName)
		assert.True(t, held)
		assert.Equal(t, vrfConntrackOwner, owner)

		applied := installReadbackBackend(t, backendKernel)

		// Configure with NO firewall {} block and NO system conntrack {} block,
		// only network instance + interface backend kernel.
		var activeCfg atomic.Pointer[firewallConfig]
		err := configureAtStart([]sdk.ConfigSection{
			{Root: configRootNetwork, Data: netJSON},
			{Root: configRootInterface, Data: ifaceJSON},
		}, &activeCfg, nil, slogutil.DiscardLogger())
		require.NoError(t, err)

		// Idle guard did NOT skip apply: ze_vrf_conntrack is installed.
		require.Len(t, *applied, 1)
		ct := (*applied)[0]
		assert.Equal(t, vrfConntrackTableName, ct.Name)
		assert.Equal(t, FamilyInet, ct.Family)
		require.NotNil(t, ct.Topology)
		require.Len(t, ct.Sets, 2)
		assert.Equal(t, Set{
			Name:     "vrf_zone_1002",
			Type:     SetTypeIfname,
			Elements: []SetElement{{Value: "blue"}, {Value: "eth2"}},
		}, ct.Sets[0])
		assert.Equal(t, Set{
			Name:     "vrf_zone_1001",
			Type:     SetTypeIfname,
			Elements: []SetElement{{Value: "red"}, {Value: "eth0.100"}, {Value: "wan"}},
		}, ct.Sets[1])

		require.Len(t, ct.Chains, 3)
		assert.Equal(t, "prerouting", ct.Chains[0].Name)
		assert.Equal(t, ChainFilter, ct.Chains[0].Type)
		assert.Equal(t, HookPrerouting, ct.Chains[0].Hook)
		assert.Equal(t, int32(-300), ct.Chains[0].Priority)
		assert.Equal(t, PolicyAccept, ct.Chains[0].Policy)
		assert.Equal(t, []Match{MatchInSet{SetName: "vrf_zone_1002", MatchField: SetFieldInputIface}}, ct.Chains[0].Terms[0].Matches)
		assert.Equal(t, []Action{SetCtZone{Zone: 1002, Direction: CtZoneDirOriginal}}, ct.Chains[0].Terms[0].Actions)

		assert.Equal(t, "output", ct.Chains[1].Name)
		assert.Equal(t, ChainFilter, ct.Chains[1].Type)
		assert.Equal(t, HookOutput, ct.Chains[1].Hook)
		assert.Equal(t, int32(-300), ct.Chains[1].Priority)
		assert.Equal(t, PolicyAccept, ct.Chains[1].Policy)
		assert.Equal(t, []Match{MatchInSet{SetName: "vrf_zone_1001", MatchField: SetFieldOutputIface}}, ct.Chains[1].Terms[1].Matches)
		assert.Equal(t, []Action{SetCtZone{Zone: 1001, Direction: CtZoneDirOriginal}}, ct.Chains[1].Terms[1].Actions)

		assert.Equal(t, "postrouting", ct.Chains[2].Name)
		assert.Equal(t, ChainNAT, ct.Chains[2].Type)
		assert.Equal(t, HookPostrouting, ct.Chains[2].Hook)
		assert.Equal(t, int32(105), ct.Chains[2].Priority)
		assert.Equal(t, PolicyAccept, ct.Chains[2].Policy)
		assert.Empty(t, ct.Chains[2].Terms)

		// Audit and drift ignore Topology missing from readback.
		findings, auditErr := AuditTables()
		require.NoError(t, auditErr)
		assert.Zero(t, findings)
		driftOut := checkFirewallDrift()
		assert.Equal(t, "clean", driftOut.Status)
		assert.Zero(t, driftOut.Drifted)

		// Reload removing all named network instances tears down ze_vrf_conntrack.
		nextCfg, err := parseAndVerifyFirewallSections([]sdk.ConfigSection{
			{Root: configRootNetwork, Data: `{}`},
		}, activeCfg.Load())
		require.NoError(t, err)
		assert.Empty(t, nextCfg.VRFConntrackTables)
		require.NoError(t, registerConfigTables(nextCfg))
		assert.Empty(t, *applied)
	})

	t.Run("skips ze_vrf_conntrack and stays idle on VPP when unconfigured", func(t *testing.T) {
		applied := installReadbackBackend(t, backendVPP)
		var activeCfg atomic.Pointer[firewallConfig]
		err := configureAtStart([]sdk.ConfigSection{
			{Root: configRootNetwork, Data: netJSON},
			{Root: configRootInterface, Data: `{"interface":{"backend":"vpp"}}`},
		}, &activeCfg, nil, slogutil.DiscardLogger())
		require.NoError(t, err)
		assert.Empty(t, *applied)
		cfg := activeCfg.Load()
		require.NotNil(t, cfg)
		assert.Equal(t, backendVPP, cfg.Backend)
		assert.Empty(t, cfg.VRFConntrackTables)

		// Empty network section stays idle on kernel too.
		err = configureAtStart([]sdk.ConfigSection{
			{Root: configRootInterface, Data: ifaceJSON},
		}, &activeCfg, nil, slogutil.DiscardLogger())
		require.NoError(t, err)
		assert.Empty(t, *applied)
		assert.Equal(t, []string{"eth0", "eth0.100", "eth2", "eth3", "wan"}, activeCfg.Load().Topology.DefaultInterfaces)
	})
}
