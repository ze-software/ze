// Design: docs/architecture/traffic/fw-7-traffic-vpp.md -- VPP plugin the traffic backend loads

package trafficvpp

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/diagnostic"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	policerPluginBlock = "  plugin policer_plugin.so {\n    enable\n  }\n"

	vppTraffic    = `traffic { control { backend vpp; interface eth0 { } } }`
	kernelTraffic = `traffic { control { backend kernel; interface eth0 { } } }`
)

// trafficStartupConf renders the startup.conf of a VPP that Ze starts for one
// traffic block, through the config delivery the VPP plugin receives. An empty
// input renders the config that has no traffic block at all.
func trafficStartupConf(t *testing.T, input string) string {
	t.Helper()
	sections := []sdk.ConfigSection{{Root: "vpp", Data: `{"vpp":{"enabled":"true"}}`}}
	if input != "" {
		tree := parseTrafficRoleTree(t, input)
		data, err := json.Marshal(map[string]any{"traffic": tree.GetContainer("traffic").ToPluginMap()})
		if err != nil {
			t.Fatal(err)
		}
		sections = append(sections, sdk.ConfigSection{Root: "traffic", Data: string(data)})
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

// VALIDATES: traffic control on VPP loads the policer plugin and only it, and
// traffic control elsewhere loads nothing.
// PREVENTS: `traffic control backend vpp` on a VPP v26.06 that Ze started,
// failing at the policer list every first apply makes.
func TestTrafficConfigEnablesPolicerPlugin(t *testing.T) {
	plain := trafficStartupConf(t, "")
	for _, tc := range []struct {
		name, input string
		loaded      bool
	}{
		{name: "vpp with an interface", input: vppTraffic, loaded: true},
		{name: "vpp with no interface", input: `traffic { control { backend vpp; } }`, loaded: true},
		{name: "kernel", input: kernelTraffic},
		{name: "default backend", input: `traffic { control { interface eth0 { } } }`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conf := trafficStartupConf(t, tc.input)
			if loaded := strings.Contains(conf, policerPluginBlock); loaded != tc.loaded {
				t.Fatalf("policer plugin loaded=%v, want %v:\n%s", loaded, tc.loaded, conf)
			}
			if rest := strings.Replace(conf, policerPluginBlock, "", 1); rest != plain {
				t.Fatalf("startup.conf differs from the feature-free one by more than the plugin:\n%s\nfeature-free:\n%s", conf, plain)
			}
		})
	}
}

// An inactive block is configuration the operator switched off.
func TestInactiveTrafficNeedsNoPolicerPlugin(t *testing.T) {
	for _, path := range []string{"traffic", "traffic/control"} {
		t.Run(path, func(t *testing.T) {
			tree := parseTrafficRoleTree(t, vppTraffic)
			tree.GetContainerPath(path).SetInactive(true)
			if needed, err := policerPluginRequired(tree); err != nil || needed {
				t.Fatalf("needed=%v err=%v", needed, err)
			}
		})
	}
}

// A socket that does not answer is a warning: it does not show which plugins
// are loaded.
//
// VALIDATES: `ze doctor` asks for the policer plugin only when the config needs it.
// PREVENTS: a declared plugin that `ze doctor` never asks about.
func TestTrafficPolicerPluginDoctorCheck(t *testing.T) {
	const vppBlock = "vpp { enabled true; external true; api-socket /nonexistent/ze-vpp/api.sock; } "
	if diagnostic.Lookup(codeDoctorVPPPolicerPlugin) == nil {
		t.Fatalf("%s has no explanation for `ze show diagnostic`", codeDoctorVPPPolicerPlugin)
	}
	checks := diagnostic.DoctorChecksForPhase(diagnostic.DoctorPhasePostConfig)
	index := slices.IndexFunc(checks, func(check diagnostic.DoctorCheck) bool { return check.Name == "vpp-startup-traffic-policer" })
	if index < 0 {
		t.Fatal("no doctor check vpp-startup-traffic-policer")
	}
	findings := checks[index].Check(diagnostic.DoctorCheckContext{Tree: parseTrafficRoleTree(t, vppBlock+vppTraffic)})
	if len(findings) != 1 {
		t.Fatalf("findings=%+v, want one", findings)
	}
	if findings[0].Code != codeDoctorVPPPolicerPlugin {
		t.Fatalf("code=%s", findings[0].Code)
	}
	if findings[0].Severity != diagnostic.SeverityWarning {
		t.Fatalf("an unreachable VPP is reported as %s", findings[0].Severity)
	}
	findings = checks[index].Check(diagnostic.DoctorCheckContext{Tree: parseTrafficRoleTree(t, vppBlock+kernelTraffic)})
	if len(findings) != 0 {
		t.Fatalf("a config that needs no policer plugin is reported: %+v", findings)
	}
}
