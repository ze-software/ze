// Design: docs/architecture/core-design.md -- data-plane compatibility decisions
// Related: dataplane_entries.go -- the list entries that a declared path crosses, driven here through every config door
// Related: dataplane_start_exclude.go -- leavesOutBootHolder, which refuses a start inside a network instance

package config

import (
	"errors"
	"net"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/test/yangtest"
)

const instanceVerdictTestYANG = `module ze-test-dataplane-entries-conf {
    yang-version 1.1;
    namespace "urn:ze:test:dataplane-entries";
    prefix dpe;

    import ze-extensions { prefix ze; }
    import ze-network-instance-conf { prefix network-instance; }

    grouping ipsec-block {
        container vpn {
            container ipsec {
                leaf enabled { type boolean; }
            }
        }
    }

    uses ipsec-block;

    container firewall {
        leaf backend {
            type string;
            default "kernel";
        }
        container flowtable {
            ze:backend "kernel";
            leaf name { type string; }
        }
    }

    augment "/network-instance:network/network-instance:instance" {
        uses ipsec-block;
        container firewall {
            leaf label { type string; }
            container flowtable {
                ze:backend "kernel";
                leaf name { type string; }
            }
        }
        container shaper {
            leaf backend {
                type string;
                default "kernel";
            }
            leaf rate { type uint32; }
        }
        container shaper-rules {
            leaf rate { type uint32; }
        }
        container pinned {
            ze:backend "kernel";
            leaf rate { type uint32; }
        }
    }
}`

// setupInstanceVerdictTest registers a primary selector and one declaration of
// each kind that crosses the instance list: a feature, a selector with one leaf
// for every instance, a selector with a leaf in each instance, and a feature
// that follows the latter.
func setupInstanceVerdictTest(t *testing.T) {
	t.Helper()
	t.Cleanup(ResetDeclaredSchemasForTest())
	t.Cleanup(yangtest.UseModule(t, "ze-test-dataplane-entries-conf.yang", instanceVerdictTestYANG))
	isolateRegistry(t)
	savedCLI := CommandLinePlugins()
	t.Cleanup(func() { RecordCommandLinePlugins(savedCLI) })
	RecordCommandLinePlugins(nil)

	registerTestSelectors(t, []string{"kernel", "vpp"}, nil, nil)
	backends := func() []string { return []string{"kernel", "vpp"} }
	registerInstanceTestPlugin(t, &registry.Registration{
		Name:        "ike",
		ConfigRoots: []string{"vpn/ipsec", "network/instance/*/vpn/ipsec"},
		DataPlaneFeatures: []registry.DataPlaneFeature{{
			ConfigPath: "vpn ipsec",
			Why:        "IPsec programs kernel XFRM only",
			Planes:     []string{"kernel"},
			InUseKind:  registry.DataPlaneInUseConfigRoot,
		}},
	})
	registerInstanceTestPlugin(t, &registry.Registration{
		Name:        "firewall",
		ConfigRoots: []string{"firewall", "network/instance/*/firewall"},
		DataPlaneSelector: &registry.DataPlaneSelector{
			LeafPath:           "/firewall/backend",
			Roots:              []string{"firewall", "network/instance/*/firewall"},
			RegisteredBackends: backends,
		},
	})
	registerInstanceTestPlugin(t, &registry.Registration{
		Name:        "shaper",
		ConfigRoots: []string{"network/instance/*/shaper"},
		DataPlaneSelector: &registry.DataPlaneSelector{
			LeafPath:           "/network/instance/*/shaper/backend",
			Roots:              []string{"network/instance/*/shaper"},
			RegisteredBackends: backends,
		},
	})
	registerInstanceTestPlugin(t, &registry.Registration{
		Name:        "shaper-rules",
		ConfigRoots: []string{"network/instance/*/shaper-rules"},
		DataPlaneFeatures: []registry.DataPlaneFeature{{
			ConfigPath:      "shaper-rules",
			Why:             "shaper-rules programs the shaper",
			FollowsSelector: "shaper",
			InUseKind:       registry.DataPlaneInUseConfigRoot,
		}},
	})
}

func registerInstanceTestPlugin(t *testing.T, reg *registry.Registration) {
	t.Helper()
	reg.Description = "test plugin " + reg.Name
	reg.RunEngine = func(net.Conn) int { return 0 }
	reg.CLIHandler = func([]string) int { return 0 }
	require.NoError(t, registry.Register(*reg))
}

// verdictLine is the part of one finding that names a place in the config.
type verdictLine struct {
	problem string
	fix     string
}

func TestDataPlaneVerdictListNestedWiring(t *testing.T) {
	// VALIDATES: AC-4 of spec-vrf-4a: a feature, a secondary selector and a
	// ze:backend annotation inside a named network instance are refused by the
	// load, by the verification that commit, reload and `ze config validate`
	// share, and by ze doctor. The refusal names the instance, and each feature
	// is counted once, also when it stands at the root and in two instances.
	// PREVENTS: a kernel-only feature inside `network instance red` committing
	// on a VPP data plane, and one feature reported once for each place.
	//
	// MUTATION: without the expandDeclaredEntries call in
	// evaluateDataPlaneEntries every case that expects a finding for an
	// instance is red, apart from the two annotations under the primary
	// selector.
	// MUTATION: without the listSchema branch in walkSubtreeWithSelectors the
	// annotation under a secondary selector and the annotation beside a claimed
	// block lose their findings.
	// MUTATION: selectorProducers answering every producer of the plugin turns
	// "producer follows the selector of its own instance" red.
	const (
		onVPP    = "interface { backend vpp; }\n"
		onKernel = "interface { backend kernel; }\n"
		ipsec    = "vpn { ipsec { enabled true; } } "
	)
	cases := []struct {
		name string
		cfg  string
		want []verdictLine
	}{
		{
			name: "feature at the root, with no network block",
			cfg:  onVPP + ipsec,
			want: []verdictLine{{`vpn ipsec cannot run with interface backend "vpp"`, "set interface backend kernel"}},
		},
		{
			name: "feature at the root, beside an instance without it",
			cfg:  onVPP + ipsec + "network { instance red { table 1001; } }",
			want: []verdictLine{{`vpn ipsec cannot run with interface backend "vpp"`, "set interface backend kernel"}},
		},
		{
			name: "feature in two instances is one finding",
			cfg:  onVPP + "network { instance red { table 1001; " + ipsec + "} instance blue { table 1002; " + ipsec + "} }",
			want: []verdictLine{{
				`network/instance[blue]/vpn/ipsec (also at network/instance[red]/vpn/ipsec) cannot run with interface backend "vpp"`,
				"set interface backend kernel",
			}},
		},
		{
			name: "feature at the root and in an instance is one finding",
			cfg:  onVPP + ipsec + "network { instance red { table 1001; " + ipsec + "} }",
			want: []verdictLine{{
				`vpn ipsec (also at network/instance[red]/vpn/ipsec) cannot run with interface backend "vpp"`,
				"set interface backend kernel",
			}},
		},
		{
			name: "feature in an inactive instance is not in use",
			cfg:  onVPP + "network { inactive: instance red { table 1001; " + ipsec + "} }",
		},
		{
			name: "feature in an instance on its own data plane",
			cfg:  onKernel + "network { instance red { table 1001; " + ipsec + "} }",
		},
		{
			// The flowtable accepts "kernel", the value of the firewall selector
			// that claims it, so the walk adds no second finding.
			name: "secondary selector governs a block of an instance",
			cfg:  onVPP + "network { instance red { table 1001; firewall { flowtable { name ft0; } } } }",
			want: []verdictLine{{
				`network/instance[red]/firewall uses firewall backend "kernel", and interface backend is "vpp"`,
				"set firewall backend vpp",
			}},
		},
		{
			name: "annotation under a secondary selector, in two instances",
			cfg: onVPP + "firewall { backend vpp; } network { " +
				"instance red { table 1001; firewall { flowtable { name ft0; } } } " +
				"instance blue { table 1002; firewall { flowtable { name ft0; } } } }",
			want: []verdictLine{
				{
					`/network/instance[blue]/firewall/flowtable: feature not supported by backend "vpp" (supported: kernel)`,
					"set firewall backend kernel",
				},
				{
					`/network/instance[red]/firewall/flowtable: feature not supported by backend "vpp" (supported: kernel)`,
					"set firewall backend kernel",
				},
			},
		},
		{
			name: "annotation under the primary selector",
			cfg:  onVPP + "network { instance red { table 1001; pinned { rate 1; } } }",
			want: []verdictLine{{
				`/network/instance/red/pinned: feature not supported by backend "vpp" (supported: kernel)`,
				"set interface backend kernel",
			}},
		},
		{
			name: "annotation under the primary selector, beside a claimed block",
			cfg: onVPP + "firewall { backend vpp; } " +
				"network { instance red { table 1001; firewall { label edge; } pinned { rate 1; } } }",
			want: []verdictLine{{
				`/network/instance/red/pinned: feature not supported by backend "vpp" (supported: kernel)`,
				"set interface backend kernel",
			}},
		},
		{
			name: "each instance chooses its own backend",
			cfg: onVPP + "network { instance red { table 1001; shaper { backend vpp; rate 10; } } " +
				"instance blue { table 1002; shaper { rate 10; } } }",
			want: []verdictLine{{
				`network/instance[blue]/shaper uses network/instance[blue]/shaper/backend "kernel", and interface backend is "vpp"`,
				"set network instance blue shaper backend vpp",
			}},
		},
		{
			name: "backend written in an instance",
			cfg:  onKernel + "network { instance red { table 1001; shaper { backend vpp; } } }",
			want: []verdictLine{{
				`network/instance[red]/shaper/backend is "vpp", and interface backend is "kernel"`,
				"set network instance red shaper backend kernel (or set interface backend vpp)",
			}},
		},
		{
			name: "unknown backend written in an instance",
			cfg:  onKernel + "network { instance red { table 1001; shaper { backend bogus; } } }",
			want: []verdictLine{{
				`network/instance[red]/shaper/backend "bogus" names no backend this build registers`,
				"set network instance red shaper backend kernel",
			}},
		},
		{
			name: "producer follows the selector of its own instance",
			cfg: onVPP + "network { instance red { table 1001; shaper { backend vpp; } shaper-rules { rate 5; } } " +
				"instance blue { table 1002; shaper-rules { rate 5; } } }",
			want: []verdictLine{{
				`network/instance[blue]/shaper-rules uses network/instance[blue]/shaper/backend "kernel", and interface backend is "vpp"`,
				"set network instance blue shaper backend vpp",
			}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setupInstanceVerdictTest(t)
			schema, err := YANGSchema()
			require.NoError(t, err)
			tree := mustParsePluginVerifyConfig(t, tc.cfg)

			findings := evaluateDataPlaneVerdict(tree, schema, nil)
			var got []verdictLine
			for _, finding := range findings {
				got = append(got, verdictLine{finding.problem, finding.fix})
			}
			require.Equal(t, tc.want, got)

			_, loadErr := LoadConfig(tc.cfg, "test.conf", nil)
			verifyErr := errors.Join(VerifyPluginConfig(tree)...)
			require.Len(t, checkDataPlaneCompatibility(diagnostic.DoctorCheckContext{Tree: tree}), len(tc.want))
			if len(tc.want) == 0 {
				require.NoError(t, loadErr)
				require.NoError(t, verifyErr)
				return
			}
			refusal := findingsToError(findings).Error()
			require.EqualError(t, loadErr, refusal)
			require.EqualError(t, verifyErr, refusal)
		})
	}
}

func TestDataPlaneStartRefusesInstanceBlock(t *testing.T) {
	// VALIDATES: AC-4 of spec-vrf-4a at start: a feature, a secondary selector
	// or an annotation inside a network instance refuses the start with the
	// commit's own message, because the instance list holds the boot.
	// PREVENTS: ze starting with a block of `red` left out of the running
	// configuration.
	//
	// MUTATION: `return false` as the body of entryTouchesRoot turns every
	// refusal case red: the start then removes the block of `red`.
	// MUTATION: expandDeclaredRoots returning the declared roots beside the
	// concrete ones turns the root-only case red: the root
	// "network/instance/*/vpn/ipsec" lies under the hold of the instance list.
	hold := func(t *testing.T) {
		t.Helper()
		registerInstanceTestPlugin(t, &registry.Registration{
			Name:          "network-instance",
			ConfigRoots:   []string{"network/instance"},
			BootHoldRoots: []string{"network/instance"},
		})
	}
	const ipsec = "vpn { ipsec { enabled true; } } "
	refused := []struct{ name, cfg string }{
		{"feature", "network { instance red { table 1001; " + ipsec + "} }"},
		{"feature at the root too", ipsec + "network { instance red { table 1001; " + ipsec + "} }"},
		{"secondary selector", "network { instance red { table 1001; firewall { label edge; } } }"},
		{"secondary selector of the instance", "network { instance red { table 1001; shaper { rate 10; } } }"},
		{"annotation", "network { instance red { table 1001; pinned { rate 1; } } }"},
		{
			"annotation under a secondary selector",
			"firewall { backend vpp; } network { instance red { table 1001; firewall { flowtable { name ft0; } } } }",
		},
	}
	for _, tc := range refused {
		t.Run(tc.name, func(t *testing.T) {
			setupInstanceVerdictTest(t)
			hold(t)
			cfg := "interface { backend vpp; }\n" + tc.cfg

			_, loadErr := LoadConfig(cfg, "test.conf", nil)
			require.ErrorContains(t, loadErr, "red")
			result, startErr := LoadConfigForStart(cfg, "test.conf", nil)
			require.EqualError(t, startErr, loadErr.Error())
			require.Nil(t, result)
		})
	}

	t.Run("feature at the root alone is left off, and the instance stays", func(t *testing.T) {
		setupInstanceVerdictTest(t)
		hold(t)
		cfg := "interface { backend vpp; }\n" + ipsec + "network { instance red { table 1001; } }"

		result, err := LoadConfigForStart(cfg, "test.conf", nil)
		require.NoError(t, err)
		require.Len(t, result.ExcludedDataPlane, 1)
		require.False(t, presentPathSet(result.Tree)["vpn/ipsec"])
		require.Equal(t, []string{"network/instance[red]"}, declaredPathEntries(result.Tree, "network/instance/*"))
	})

	t.Run("without the hold the start would leave the block out", func(t *testing.T) {
		// This contrast shows that the hold refuses the cases above, and that the
		// removal reaches the block of the one entry.
		setupInstanceVerdictTest(t)
		cfg := "interface { backend vpp; }\nnetwork { instance red { table 1001; " + ipsec + "} instance blue { table 1002; } }"

		result, err := LoadConfigForStart(cfg, "test.conf", nil)
		require.NoError(t, err)
		require.Len(t, result.ExcludedDataPlane, 1)
		require.Empty(t, declaredPathEntries(result.Tree, "network/instance/*/vpn/ipsec"))
		require.Equal(t, []string{"network/instance[blue]", "network/instance[red]"},
			declaredPathEntries(result.Tree, "network/instance/*"))
	})
}
