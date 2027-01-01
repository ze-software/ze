// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- VPP plugins the firewall loads

package firewallvpp

import (
	"bytes"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/diagnostic"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	aclPluginBlock = "  plugin acl_plugin.so {\n    enable\n  }\n"
	natPluginBlock = "  plugin nat_plugin.so {\n    enable\n  }\n"

	policerPluginBlock = "  plugin policer_plugin.so {\n    enable\n  }\n"

	filterTable    = `table wan { family ip; chain input { type filter; hook input; priority 0; policy accept; } }`
	natChainTable  = `table nat { family ip; chain post { type nat; hook postrouting; priority 100; policy accept; term masq { then { masquerade { } } } } }`
	limitRuleTable = `table edge { family ip; chain input { type filter; hook input; priority 0; policy drop; term slow { then { limit-rate { rate 125kbytes/second; } accept; } } } }`
)

// VALIDATES: a rate limit on VPP loads the policer plugin beside the ACL one.
// PREVENTS: a `limit-rate` term refused at apply by a VPP v26.06 that Ze
// started, because that release serves policers from a plugin.
func TestLimitConfigEnablesPolicerPlugin(t *testing.T) {
	requireOnlyPlugins(t, firewallStartupConf(t, "firewall { backend vpp; "+limitRuleTable+" }"), aclPluginBlock, policerPluginBlock)
	requireOnlyPlugins(t, firewallStartupConf(t, "firewall { backend kernel; "+limitRuleTable+" }"))
}

// Switching off any node above the limit switches the limit off.
func TestInactiveLimitNeedsNoPolicerPlugin(t *testing.T) {
	for _, off := range []string{"table", "chain", "term", "then", "limit-rate"} {
		t.Run(off, func(t *testing.T) {
			tree := parseFirewallRoleTree(t, "firewall { backend vpp; "+limitRuleTable+" }")
			if needed, err := policerPluginRequired(tree); err != nil || !needed {
				t.Fatalf("an active limit: needed=%v err=%v", needed, err)
			}
			table := tree.GetContainer("firewall").GetList("table")["edge"]
			chain := table.GetList("chain")["input"]
			term := chain.GetList("term")["slow"]
			then := term.GetContainer("then")
			map[string]*config.Tree{"table": table, "chain": chain, "term": term, "then": then,
				"limit-rate": then.GetContainer("limit-rate")}[off].SetInactive(true)
			if needed, err := policerPluginRequired(tree); err != nil || needed {
				t.Fatalf("an inactive %s: needed=%v err=%v", off, needed, err)
			}
		})
	}
}

// VALIDATES: AC-30: each plugin of the VPP firewall is registered as one that VPP must
// not run without, so that Ze replaces a running VPP that lacks it.
// PREVENTS: a VPP that an earlier ze left running and that forwards without its rules.
func TestFirewallNeedsItsPlugins(t *testing.T) {
	want := map[string]string{"firewall-acl": "acl_plugin.so", "firewall-nat": "nat_plugin.so", "firewall-limit": "policer_plugin.so"}
	got := map[string]string{}
	for _, feature := range vppcomp.RegisteredStartupFeatures() {
		if feature.NeededBy == "the firewall" {
			got[feature.Name] = feature.Plugin
		}
	}
	if !maps.Equal(got, want) {
		t.Errorf("VPP does not run without %v for the firewall, want %v", got, want)
	}
}

// firewallStartupConf renders the startup.conf of a VPP that Ze starts for one
// firewall block, through the config delivery the VPP plugin receives. An empty
// input renders the config that has no firewall block at all.
func firewallStartupConf(t *testing.T, input string) string {
	t.Helper()
	sections := []sdk.ConfigSection{{Root: "vpp", Data: `{"vpp":{"enabled":"true"}}`}}
	if input != "" {
		tree := parseFirewallRoleTree(t, input)
		data, err := json.Marshal(map[string]any{"firewall": tree.GetContainer("firewall").ToPluginMap()})
		if err != nil {
			t.Fatal(err)
		}
		sections = append(sections, sdk.ConfigSection{Root: "firewall", Data: string(data)})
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

// requireOnlyPlugins checks that conf is the feature-free file plus exactly the
// given plugin blocks, so nothing else a feature wrote can hide.
func requireOnlyPlugins(t *testing.T, conf string, blocks ...string) {
	t.Helper()
	rest := conf
	for _, block := range blocks {
		if count := strings.Count(rest, block); count != 1 {
			t.Fatalf("%q appears %d times, want once:\n%s", block, count, conf)
		}
		rest = strings.Replace(rest, block, "", 1)
	}
	if plain := firewallStartupConf(t, ""); rest != plain {
		t.Fatalf("startup.conf differs from the feature-free one by more than %q:\n%s\nfeature-free:\n%s", blocks, conf, plain)
	}
}

// VALIDATES: AC-11, a firewall rule on VPP loads the ACL plugin and only it.
// PREVENTS: `firewall backend vpp` on a VPP that Ze started, failing at the
// first apply because `plugin default { disable }` left acl_plugin.so out.
func TestFirewallConfigEnablesACLPlugin(t *testing.T) {
	requireOnlyPlugins(t, firewallStartupConf(t, "firewall { backend vpp; "+filterTable+" }"), aclPluginBlock)
}

// A NAT chain needs the ACL plugin beside the NAT one, because every apply
// lists VPP's ACLs to find the ones Ze owns.
//
// VALIDATES: AC-11, a NAT rule on VPP loads the NAT plugin.
// PREVENTS: a NAT-only firewall that loads the NAT plugin and fails on the ACL
// dump that comes first.
func TestNATConfigEnablesNATPlugin(t *testing.T) {
	requireOnlyPlugins(t, firewallStartupConf(t, "firewall { backend vpp; "+natChainTable+" }"), aclPluginBlock, natPluginBlock)
}

// VALIDATES: AC-11's control, a config whose firewall VPP does not program
// writes the file it wrote before either plugin was declared.
// PREVENTS: loading a VPP plugin for a firewall that the kernel holds.
func TestFirewallWithoutVPPEnablesNoPlugin(t *testing.T) {
	for name, input := range map[string]string{
		"kernel backend":  "firewall { backend kernel; " + filterTable + " " + natChainTable + " }",
		"default backend": "firewall { " + natChainTable + " }",
	} {
		t.Run(name, func(t *testing.T) {
			requireOnlyPlugins(t, firewallStartupConf(t, input))
		})
	}
}

// The checks answer for the plugins this package declared, and a socket that
// does not answer is a warning: it does not show which plugins are loaded.
//
// VALIDATES: AC-12, each check runs only for a config that needs its plugin.
// PREVENTS: a declared plugin that `ze doctor` never asks about.
func TestFirewallPluginDoctorChecks(t *testing.T) {
	const vppBlock = "vpp { enabled true; api-socket /nonexistent/ze-vpp/api.sock; } "
	for _, tc := range []struct{ name, code, used, unused string }{
		{name: "vpp-startup-firewall-acl", code: codeDoctorVPPACLPlugin,
			used: "firewall { backend vpp; " + filterTable + " }", unused: "firewall { backend kernel; " + filterTable + " }"},
		{name: "vpp-startup-firewall-nat", code: codeDoctorVPPNATPlugin,
			used: "firewall { backend vpp; " + natChainTable + " }", unused: "firewall { backend vpp; " + filterTable + " }"},
		{name: "vpp-startup-firewall-limit", code: codeDoctorVPPPolicerPlugin,
			used: "firewall { backend vpp; " + limitRuleTable + " }", unused: "firewall { backend vpp; " + filterTable + " }"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if diagnostic.Lookup(tc.code) == nil {
				t.Fatalf("%s has no explanation for `ze show diagnostic`", tc.code)
			}
			checks := diagnostic.DoctorChecksForPhase(diagnostic.DoctorPhasePostConfig)
			index := slices.IndexFunc(checks, func(check diagnostic.DoctorCheck) bool { return check.Name == tc.name })
			if index < 0 {
				t.Fatalf("no doctor check %s", tc.name)
			}
			findings := checks[index].Check(diagnostic.DoctorCheckContext{Tree: parseFirewallRoleTree(t, vppBlock+tc.used)})
			if len(findings) != 1 {
				t.Fatalf("findings=%+v, want one", findings)
			}
			if findings[0].Code != tc.code {
				t.Fatalf("code=%s, want %s", findings[0].Code, tc.code)
			}
			if findings[0].Severity != diagnostic.SeverityWarning {
				t.Fatalf("an unreachable VPP is reported as %s", findings[0].Severity)
			}
			findings = checks[index].Check(diagnostic.DoctorCheckContext{Tree: parseFirewallRoleTree(t, vppBlock+tc.unused)})
			if len(findings) != 0 {
				t.Fatalf("a config that needs no such plugin is reported: %+v", findings)
			}
		})
	}
}

// An inactive node is configuration the operator switched off, so it asks for
// no plugin.
func TestInactiveFirewallNodesNeedNoPlugin(t *testing.T) {
	input := "firewall { backend vpp; " + natChainTable + " }"

	chainOff := parseFirewallRoleTree(t, input)
	chainOff.GetContainer("firewall").GetList("table")["nat"].GetList("chain")["post"].SetInactive(true)
	if needed, err := natPluginRequired(chainOff); err != nil || needed {
		t.Fatalf("an inactive NAT chain: needed=%v err=%v", needed, err)
	}

	firewallOff := parseFirewallRoleTree(t, input)
	firewallOff.GetContainer("firewall").SetInactive(true)
	if needed, err := aclPluginRequired(firewallOff); err != nil || needed {
		t.Fatalf("an inactive firewall block: needed=%v err=%v", needed, err)
	}
}

// VALIDATES: selecting `firewall backend vpp` causes VPPSettings.HoldsLinks to
// answer true through the registered firewall-acl startup feature, while kernel
// and absent firewall configurations leave HoldsLinks false.
// PREVENTS: a missing LinkHold declaration on firewall-acl that leaves VPP
// links unfiltered at boot or holds links when VPP runs no firewall.
func TestFirewallVPPConfigEnablesLinkHold(t *testing.T) {
	parse := func(input string) *vppcomp.VPPSettings {
		t.Helper()
		sections := []sdk.ConfigSection{{Root: "vpp", Data: `{"vpp":{"enabled":"true"}}`}}
		if input != "" {
			tree := parseFirewallRoleTree(t, input)
			data, err := json.Marshal(map[string]any{"firewall": tree.GetContainer("firewall").ToPluginMap()})
			if err != nil {
				t.Fatal(err)
			}
			sections = append(sections, sdk.ConfigSection{Root: "firewall", Data: string(data)})
		}
		settings, err := vppcomp.ParseConfigSections(sections)
		if err != nil {
			t.Fatal(err)
		}
		return settings
	}

	if !parse("firewall { backend vpp; " + filterTable + " }").HoldsLinks() {
		t.Fatal("HoldsLinks = false for firewall backend vpp")
	}
	if parse("firewall { backend kernel; " + filterTable + " }").HoldsLinks() {
		t.Fatal("HoldsLinks = true for firewall backend kernel")
	}
	if parse("").HoldsLinks() {
		t.Fatal("HoldsLinks = true with no firewall block")
	}
}
