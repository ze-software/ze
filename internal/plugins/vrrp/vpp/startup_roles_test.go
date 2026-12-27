// Design: docs/research/vpp-deployment-reference.md -- VPP VRRP startup feature and interface role tests
// Related: register_startup.go -- vrrpPluginRequired and doctor-vpp-vrrp-plugin
// Related: interface_roles.go -- interfaceRoleUsages

package vrrpvpp

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/diagnostic"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	vrrpPluginBlock = "  plugin vrrp_plugin.so {\n    enable\n  }\n"

	vppVRRPConfig = `
interface {
	backend vpp;
	ethernet eth0 {
		unit 0 {
			ipv4 {
				address [ 192.0.2.2/24 ];
				vrrp {
					group uplink {
						vrid 10;
						checksum rfc5798-compatible;
						virtual-address [ 192.0.2.1 ];
					}
				}
			}
		}
	}
}
`
	kernelVRRPConfig = `
interface {
	backend kernel;
	ethernet eth0 {
		unit 0 {
			ipv4 {
				address [ 192.0.2.2/24 ];
				vrrp {
					group uplink {
						vrid 10;
						virtual-address [ 192.0.2.1 ];
					}
				}
			}
		}
	}
}
`
)

func parseVRRPRoleTree(t *testing.T, input string) *config.Tree {
	t.Helper()
	schema, err := config.YANGSchema()
	if err != nil {
		t.Fatalf("load YANG schema: %v", err)
	}
	tree, err := config.NewParser(schema).Parse(input)
	if err != nil {
		t.Fatalf("parse config: %v", err)
	}
	return tree
}

func vrrpStartupConf(t *testing.T, input string) string {
	t.Helper()
	sections := []sdk.ConfigSection{{Root: "vpp", Data: `{"vpp":{"enabled":"true"}}`}}
	if input != "" {
		tree := parseVRRPRoleTree(t, input)
		data, err := json.Marshal(map[string]any{"interface": tree.GetContainer("interface").ToPluginMap()})
		if err != nil {
			t.Fatal(err)
		}
		sections = append(sections, sdk.ConfigSection{Root: "interface", Data: string(data)})
	}
	settings, err := vppcomp.ParseConfigSections(sections)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := vppcomp.GenerateStartupConf(&out, settings, vppcomp.CPUInventory{}); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// TestVPPVRRPStartupFeatureAndRoles verifies vrrp_plugin.so startup feature
// registration, startup.conf emission, doctor check metadata, and RoleFeature
// interface role usages for untagged and VLAN VRRP units.
//
// VALIDATES: spec-vrrp-7 AC-1 -- vrrp_plugin.so loads only when active VRRP
// groups exist under interface backend vpp, and interfaceRoleUsages reports
// deduplicated sorted RoleFeature entries for untagged and VLAN units.
// PREVENTS: missing vrrp_plugin.so in generated startup.conf, spurious plugin
// loading on kernel or VRRP-free configs, or missing VPP interface role claims.
func TestVPPVRRPStartupFeatureAndRoles(t *testing.T) {
	t.Run("startup feature and diagnostic metadata are registered", func(t *testing.T) {
		meta := diagnostic.Lookup(codeDoctorVPPVRRPPlugin)
		if meta == nil {
			t.Fatalf("%s has no registered diagnostic metadata", codeDoctorVPPVRRPPlugin)
		}
		if !meta.HostVerdict {
			t.Errorf("%s must declare HostVerdict: true", codeDoctorVPPVRRPPlugin)
		}

		features := vppcomp.RegisteredStartupFeatures()
		idx := slices.IndexFunc(features, func(f vppcomp.StartupFeatureAPI) bool {
			return f.Name == "vrrp" && f.Plugin == vrrpPluginSO
		})
		if idx < 0 {
			t.Fatalf("startup feature vrrp (%s) not registered: %+v", vrrpPluginSO, features)
		}
		if len(features[idx].Messages) != 11 {
			t.Fatalf("declared vrrp messages = %d, want 11: %v", len(features[idx].Messages), features[idx].Messages)
		}

		// Duplicate registration proves init() registered vrrp-vpp.
		err := vppcomp.RegisterInterfaceRoleProvider(interfaceRoleProviderName, func(*config.Tree) ([]vppcomp.InterfaceUsage, error) {
			return nil, nil
		})
		if err == nil {
			t.Fatal("expected duplicate-registration error for vrrp-vpp, got nil")
		}
	})

	t.Run("startup.conf enables vrrp_plugin.so only for active VPP VRRP groups", func(t *testing.T) {
		plain := vrrpStartupConf(t, "")
		for _, tc := range []struct {
			name, input string
			loaded      bool
		}{
			{name: "vpp with IPv4 VRRP", input: vppVRRPConfig, loaded: true},
			{
				name: "vpp with IPv6 VRRP on VLAN",
				input: `
interface {
	backend vpp;
	ethernet eth0 {
		unit 100 {
			vlan-id 100;
			ipv6 {
				vrrp {
					group v6 {
						vrid 20;
						virtual-address [ fe80::1 ];
					}
				}
			}
		}
	}
}
`,
				loaded: true,
			},
			{
				name: "vpp with no VRRP groups",
				input: `
interface {
	backend vpp;
	ethernet eth0 {
		unit 0 {
			ipv4 { address [ 192.0.2.2/24 ]; }
		}
	}
}
`,
				loaded: false,
			},
			{
				name: "vpp with disabled interface",
				input: `
interface {
	backend vpp;
	ethernet eth0 {
		disable;
		unit 0 {
			ipv4 {
				vrrp {
					group uplink {
						vrid 10;
						checksum rfc5798-compatible;
						virtual-address [ 192.0.2.1 ];
					}
				}
			}
		}
	}
}
`,
				loaded: false,
			},
			{name: "kernel with VRRP", input: kernelVRRPConfig, loaded: false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				conf := vrrpStartupConf(t, tc.input)
				if loaded := strings.Contains(conf, vrrpPluginBlock); loaded != tc.loaded {
					t.Fatalf("vrrp plugin loaded=%v, want %v:\n%s", loaded, tc.loaded, conf)
				}
				if rest := strings.Replace(conf, vrrpPluginBlock, "", 1); rest != plain {
					t.Fatalf("startup.conf differs from feature-free baseline by more than vrrp plugin:\n%s\nbaseline:\n%s", conf, plain)
				}
			})
		}
	})

	t.Run("inactive config nodes need no plugin and emit no roles", func(t *testing.T) {
		if needed, err := vrrpPluginRequired(nil); err != nil || needed {
			t.Fatalf("nil tree: needed=%v err=%v", needed, err)
		}
		if usages, err := interfaceRoleUsages(nil); err != nil || len(usages) != 0 {
			t.Fatalf("nil tree usages: (%+v, %v)", usages, err)
		}

		for _, tc := range []struct {
			name     string
			markFunc func(*config.Tree)
		}{
			{
				name: "inactive interface container",
				markFunc: func(tree *config.Tree) {
					tree.GetContainer("interface").SetInactive(true)
				},
			},
			{
				name: "inactive ethernet entry",
				markFunc: func(tree *config.Tree) {
					tree.GetContainer("interface").GetList("ethernet")["eth0"].SetInactive(true)
				},
			},
			{
				name: "inactive unit",
				markFunc: func(tree *config.Tree) {
					tree.GetContainer("interface").GetList("ethernet")["eth0"].GetList("unit")["0"].SetInactive(true)
				},
			},
			{
				name: "inactive ipv4 container",
				markFunc: func(tree *config.Tree) {
					tree.GetContainer("interface").GetList("ethernet")["eth0"].GetList("unit")["0"].GetContainer("ipv4").SetInactive(true)
				},
			},
			{
				name: "inactive vrrp container",
				markFunc: func(tree *config.Tree) {
					tree.GetContainer("interface").GetList("ethernet")["eth0"].GetList("unit")["0"].GetContainer("ipv4").GetContainer("vrrp").SetInactive(true)
				},
			},
			{
				name: "inactive group",
				markFunc: func(tree *config.Tree) {
					tree.GetContainer("interface").GetList("ethernet")["eth0"].GetList("unit")["0"].GetContainer("ipv4").GetContainer("vrrp").GetList("group")["uplink"].SetInactive(true)
				},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				tree := parseVRRPRoleTree(t, vppVRRPConfig)
				tc.markFunc(tree)
				if needed, err := vrrpPluginRequired(tree); err != nil || needed {
					t.Fatalf("vrrpPluginRequired = (%v, %v), want (false, nil)", needed, err)
				}
				if usages, err := interfaceRoleUsages(tree); err != nil || len(usages) != 0 {
					t.Fatalf("interfaceRoleUsages = (%+v, %v), want empty", usages, err)
				}
			})
		}
	})

	t.Run("interfaceRoleUsages emits deduplicated sorted RoleFeature for untagged and VLAN units", func(t *testing.T) {
		tree := parseVRRPRoleTree(t, `
interface {
	backend vpp;
	ethernet eth1 {
		unit 0 {
			ipv4 {
				vrrp {
					group v4 {
						vrid 10;
						checksum rfc5798-compatible;
						virtual-address [ 192.0.2.1 ];
					}
				}
			}
			ipv6 {
				vrrp {
					group v6 {
						vrid 10;
						virtual-address [ fe80::1 ];
					}
				}
			}
		}
		unit 100 {
			vlan-id 100;
			ipv4 {
				vrrp {
					group vlan100 {
						vrid 20;
						checksum rfc5798-compatible;
						virtual-address [ 198.51.100.1 ];
					}
				}
			}
		}
	}
	dummy dm0 {
		unit 0 {
			ipv6 {
				vrrp {
					group dm {
						vrid 30;
						virtual-address [ fe80::30 ];
					}
				}
			}
		}
	}
	ethernet eth2 {
		unit 0 {
			disable;
			ipv4 {
				vrrp {
					group disabled-unit {
						vrid 40;
						checksum rfc5798-compatible;
						virtual-address [ 203.0.113.1 ];
					}
				}
			}
		}
	}
}
`)
		got, err := interfaceRoleUsages(tree)
		if err != nil {
			t.Fatalf("interfaceRoleUsages: %v", err)
		}
		want := []vppcomp.InterfaceUsage{
			{Interface: "dm0", Role: vppcomp.RoleFeature, Source: "vrrp on dm0"},
			{Interface: "eth1", Role: vppcomp.RoleFeature, Source: "vrrp on eth1"},
			{Interface: "eth1.100", Role: vppcomp.RoleFeature, Source: "vrrp on eth1.100"},
		}
		if !slices.Equal(got, want) {
			t.Fatalf("usages mismatch:\n got: %+v\nwant: %+v", got, want)
		}
	})

	t.Run("interfaceRoleUsages ignores kernel backend", func(t *testing.T) {
		tree := parseVRRPRoleTree(t, kernelVRRPConfig)
		got, err := interfaceRoleUsages(tree)
		if err != nil {
			t.Fatalf("interfaceRoleUsages kernel: %v", err)
		}
		if len(got) != 0 {
			t.Fatalf("kernel usages = %+v, want empty", got)
		}
	})

	t.Run("vpp startup doctor check fires only when vrrp_plugin.so is required", func(t *testing.T) {
		const vppBlock = "vpp { enabled true; external true; api-socket /nonexistent/ze-vpp/api.sock; } "
		checks := diagnostic.DoctorChecksForPhase(diagnostic.DoctorPhasePostConfig)
		idx := slices.IndexFunc(checks, func(c diagnostic.DoctorCheck) bool { return c.Name == "vpp-startup-vrrp" })
		if idx < 0 {
			t.Fatal("no doctor check vpp-startup-vrrp registered")
		}
		findings := checks[idx].Check(diagnostic.DoctorCheckContext{Tree: parseVRRPRoleTree(t, vppBlock+vppVRRPConfig)})
		if len(findings) != 1 {
			t.Fatalf("findings = %+v, want 1", findings)
		}
		if findings[0].Code != codeDoctorVPPVRRPPlugin {
			t.Errorf("code = %q, want %q", findings[0].Code, codeDoctorVPPVRRPPlugin)
		}
		if findings[0].Severity != diagnostic.SeverityWarning {
			t.Errorf("severity = %q, want warning", findings[0].Severity)
		}
		findings = checks[idx].Check(diagnostic.DoctorCheckContext{Tree: parseVRRPRoleTree(t, vppBlock+kernelVRRPConfig)})
		if len(findings) != 0 {
			t.Fatalf("kernel config findings = %+v, want empty", findings)
		}
	})
}
