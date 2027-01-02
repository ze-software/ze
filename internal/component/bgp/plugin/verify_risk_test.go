package plugin

import (
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// riskTrees parses a configuration and answers the BGP tree of each network instance, as
// the verify of the BGP plugin receives it. The key of the default one is empty.
func riskTrees(t *testing.T, text string) map[string]map[string]any {
	t.Helper()
	parsed, err := config.ParseTreeWithYANG(text, nil)
	if err != nil {
		t.Fatalf("parse %s: %v", text, err)
	}
	sections, err := config.BuildPluginConfigSections(parsed.ToPluginMap(), []string{configRootBGP, instanceRootBGP})
	if err != nil {
		t.Fatal(err)
	}
	trees := make(map[string]map[string]any)
	for i := range sections {
		var tree map[string]any
		if sections[i].NetworkInstance == "" {
			tree, err = parseBGPSection(sections[i].Data)
		} else {
			tree, err = parseInstanceBGPSection(sections[i])
		}
		if err != nil {
			t.Fatal(err)
		}
		trees[sections[i].NetworkInstance] = tree
	}
	return trees
}

// riskEdit replaces a part of a configuration, which MUST hold it once.
func riskEdit(t *testing.T, text, old, edited string) string {
	t.Helper()
	if count := strings.Count(text, old); count != 1 {
		t.Fatalf("the configuration holds %q %d times, want once", old, count)
	}
	return strings.Replace(text, old, edited, 1)
}

// TestPluginRiskWarnings validates BGP session-path risk warnings when
// RouteProtocol is "bgp".
//
// VALIDATES: AC-7 -- peer removal/disable, policy/group changes, and global
// BGP removal emit "risk" warnings with zero secret leakage; unrelated
// peer edits, non-BGP routes, and local commits emit zero warnings.
// PREVENTS: dropping a remote session's BGP-learned return path silently or
// leaking peer credentials into warning text.
func TestPluginRiskWarnings(t *testing.T) {
	const transitPeer = `
		peer transit-a {
			connection { local { ip auto; } remote { ip 192.0.2.1; } md5 { password bgp-secret-value; } }
			session { asn { remote 65002; } }
			filter { import { final accept; } }
		}`
	const groupFilter = "filter { import { final accept; } export { final accept; } }"
	const unrelatedPeer = "peer unrelated {\n\t\tdescription old;"
	const running = `
bgp {
	router-id 10.0.0.1;
	session { asn { local 65001; } }
	group upstreams {
		` + groupFilter + transitPeer + `
	}
	` + unrelatedPeer + `
		connection { local { ip auto; } remote { ip 192.0.2.99; } }
		session { asn { remote 65099; } }
	}
	peer spare {
		connection { local { ip auto; } remote { ip 192.0.2.98; } }
		session { asn { remote 65098; } }
	}
}`

	origin := func(proto, nextHop, prefix string) *rpc.VerifyOrigin {
		return &rpc.VerifyOrigin{
			Surface:    "ssh",
			RemoteAddr: "198.51.100.10",
			SessionRoute: &rpc.SessionRoute{
				RouteProtocol: proto,
				NextHop:       nextHop,
				RoutePrefix:   prefix,
			},
		}
	}
	runningTree := riskTrees(t, running)[""]
	if secret := mapAt(t, runningTree, "group", "upstreams", "peer", "transit-a", "connection", "md5")["password"]; secret != "bgp-secret-value" {
		t.Fatalf("the check receives the password %v, so this test cannot prove that it stays out of a warning", secret)
	}
	judge := func(t *testing.T, candidate string, origin *rpc.VerifyOrigin) []rpc.VerifyWarning {
		t.Helper()
		return checkBGPInstanceRiskWarnings("", runningTree, riskTrees(t, candidate)[""], origin)
	}

	t.Run("unrelated peer edit emits zero warnings", func(t *testing.T) {
		cand := riskEdit(t, running, unrelatedPeer, "peer unrelated { description new; shutdown { message maintenance; }")
		if got := judge(t, cand, origin("bgp", "192.0.2.1", "198.51.100.0/24")); len(got) != 0 {
			t.Fatalf("expected 0 warnings, got %#v", got)
		}
	})

	t.Run("non-bgp route emits zero warnings", func(t *testing.T) {
		if got := judge(t, "", origin("static", "192.0.2.1", "198.51.100.0/24")); len(got) != 0 {
			t.Fatalf("expected 0 warnings for static route, got %#v", got)
		}
	})

	t.Run("unrelated peer md5 password change emits zero warnings", func(t *testing.T) {
		cand := riskEdit(t, running, "remote { ip 192.0.2.99; }", "remote { ip 192.0.2.99; } md5 { password other-secret; }")
		if got := judge(t, cand, origin("bgp", "192.0.2.1", "198.51.100.0/24")); len(got) != 0 {
			t.Fatalf("expected 0 warnings for unrelated peer md5 change, got %#v", got)
		}
	})

	cases := []struct {
		name     string
		mutate   func(*testing.T) string
		wantCode string
	}{
		{
			name:     "remove matching peer",
			mutate:   func(t *testing.T) string { return riskEdit(t, running, transitPeer, "") },
			wantCode: riskCodeBGPPeerRemoved,
		},
		{
			name: "disable matching peer",
			mutate: func(t *testing.T) string {
				return riskEdit(t, running, "peer transit-a {", "peer transit-a { shutdown { message maintenance; }")
			},
			wantCode: riskCodeBGPPeerDisabled,
		},
		{
			name: "modify policy on matching peer",
			mutate: func(t *testing.T) string {
				return riskEdit(t, running, "import { final accept; } }", "import { final deny; } }")
			},
			wantCode: riskCodeBGPPolicyChanged,
		},
		{
			name: "modify group used by matching peer",
			mutate: func(t *testing.T) string {
				return riskEdit(t, running, groupFilter, "filter { import { final deny; } export { final accept; } }")
			},
			wantCode: riskCodeBGPGroupChanged,
		},
		{
			name:     "remove the password of the matching peer",
			mutate:   func(t *testing.T) string { return riskEdit(t, running, "md5 { password bgp-secret-value; }", "") },
			wantCode: riskCodeBGPPolicyChanged,
		},
		{
			name:     "change the password of the matching peer",
			mutate:   func(t *testing.T) string { return riskEdit(t, running, "bgp-secret-value", "rotated-secret-value") },
			wantCode: riskCodeBGPPolicyChanged,
		},
		{
			name:     "remove entire bgp root",
			mutate:   func(*testing.T) string { return "" },
			wantCode: riskCodeBGPRootRemoved,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			warnings := judge(t, tc.mutate(t), origin("bgp", "192.0.2.1", "198.51.100.0/24"))
			if len(warnings) == 0 {
				t.Fatalf("expected risk warning %q, got none", tc.wantCode)
			}
			found := false
			for _, w := range warnings {
				if w.Severity != rpc.VerifyWarningSeverityRisk {
					t.Fatalf("expected risk severity, got %#v", w)
				}
				if w.Code == tc.wantCode {
					found = true
				}
				combined := w.Subject + " " + w.Message + " " + w.Fix
				if strings.Contains(combined, "bgp-secret-value") || strings.Contains(combined, "rotated-secret-value") {
					t.Fatalf("warning leaked secret: %#v", w)
				}
			}
			if !found {
				t.Fatalf("expected code %q in %#v", tc.wantCode, warnings)
			}
		})
	}
}

// TestBGPRiskJudgesEachLevelOfThePeer changes one part of a configuration at a time and
// compares every warning, by code and subject.
//
// VALIDATES: AC-32: a change to the peer that gave the route, top-level or grouped, to its
// group, to the bgp level or to the dynamic group it came from gives one warning at that
// level. A change that cannot touch the route gives none.
// PREVENTS: a check that reads keys the schema does not have, or misses grouped peers.
func TestBGPRiskJudgesEachLevelOfThePeer(t *testing.T) {
	const (
		transit = "192.0.2.1"
		paris   = "192.0.2.9"
		visitor = "192.0.2.200"

		transitStart   = "peer transit {"
		customersStart = "group customers {"
		visitorsStart  = "group visitors {"

		parisBlock = `peer paris {
			connection { local { ip auto; } remote { ip 192.0.2.9; } }
			session { asn { remote 65009; } }
			filter { import { final accept; } export { final accept; } }
		}`
		lyonBlock = `peer lyon {
			connection { local { ip auto; } remote { ip 192.0.2.10; } }
			session { asn { remote 65010; } }
		}`
		customersBlock = customersStart + `
		description resellers;
		filter { export { final accept; } }
		` + parisBlock + `
		` + lyonBlock + `
	}`
		visitorsBlock = visitorsStart + `
		connection { local { ip auto; } remote { ip dynamic; connect false; range 192.0.2.128/25; } }
		session { family { ipv4/unicast { prefix { maximum 1000; } } } }
	}`
		levelFilter = "filter { import { final accept; } }"

		running = `
bgp {
	router-id 10.0.0.1;
	session { asn { local 65001; } }
	` + levelFilter + `
	update {
		attribute { origin igp; next-hop 10.0.0.1; }
		nlri { ipv4/unicast add 203.0.113.0/24; }
	}
	` + customersBlock + `
	` + visitorsBlock + `
	` + transitStart + `
		description uplink;
		connection { local { ip auto; } remote { ip 192.0.2.1; } }
		session {
			asn { remote 65002; }
			family { ipv4/unicast { prefix { maximum 2000; } } ipv6/unicast { prefix { maximum 2000; } } }
		}
	}
	peer other {
		connection { local { ip auto; } remote { ip 192.0.2.2; } }
		session { asn { remote 65003; } }
	}
	peer spare {
		connection { local { ip auto; } remote { ip 192.0.2.3; } }
		session { asn { remote 65004; } }
	}
}`
	)

	for _, test := range []struct {
		name        string
		gateway     string
		old, edited string
		want        []string
	}{
		{"peer is shut down", transit, transitStart, transitStart + " shutdown { message maintenance; }", []string{riskCodeBGPPeerDisabled + " peer transit"}},
		{"peer gets another AS number", transit, "remote 65002;", "remote 65012;", []string{riskCodeBGPPolicyChanged + " peer transit"}},
		{"peer loses an address family", transit, "ipv4/unicast { prefix { maximum 2000; } }", "", []string{riskCodeBGPPolicyChanged + " peer transit"}},
		{"grouped peer is removed", paris, parisBlock, "", []string{riskCodeBGPPeerRemoved + " peer paris"}},
		{"filter of a grouped peer changes", paris, "import { final accept; } export", "import { final deny; } export", []string{riskCodeBGPPolicyChanged + " peer paris"}},
		{"group of the peer is shut down", paris, customersStart, customersStart + " shutdown { message maintenance; }", []string{riskCodeBGPGroupChanged + " group customers"}},
		{"group of the peer is removed", paris, customersBlock, "", []string{riskCodeBGPPeerRemoved + " peer paris"}},
		{"group of the peer gets another name", paris, customersStart, "group clients {", []string{riskCodeBGPPolicyChanged + " peer paris"}},
		{"dynamic group of the peer changes", visitor, "prefix { maximum 1000; }", "prefix { maximum 10; }", []string{riskCodeBGPGroupChanged + " group visitors"}},
		{"dynamic group of the peer is removed", visitor, visitorsBlock, "", []string{riskCodeBGPGroupChanged + " group visitors"}},
		{"import filter of the bgp level changes", transit, levelFilter, "filter { import { final deny; } }", []string{riskCodeBGPPolicyChanged + " bgp"}},
		{"local AS number of the bgp level changes", paris, "local 65001;", "local 65011;", []string{riskCodeBGPPolicyChanged + " bgp"}},
		{"router ID changes", transit, "router-id 10.0.0.1;", "router-id 10.0.0.2;", []string{riskCodeBGPPolicyChanged + " bgp"}},
		{"announced route changes", transit, "203.0.113.0/24", "203.0.113.0/25", []string{riskCodeBGPPolicyChanged + " bgp"}},

		{"peer gets another description", transit, "description uplink;", "description backup;", nil},
		{"group gets another description", paris, "description resellers;", "description customers;", nil},
		{"another peer is shut down", transit, "peer other {", "peer other { shutdown { message maintenance; }", nil},
		{"another peer gets another AS number", transit, "remote 65003;", "remote 65013;", nil},
		{"another peer of the group is removed", paris, lyonBlock, "", nil},
		{"another group changes", transit, "prefix { maximum 1000; }", "prefix { maximum 10; }", nil},
		{"a peer is added", transit, "peer other {", "peer extra { connection { local { ip auto; } remote { ip 192.0.2.4; } } session { asn { remote 65005; } } }\n\tpeer other {", nil},
		{"AS numbers are written in another way", transit, "router-id 10.0.0.1;", "router-id 10.0.0.1; as-notation asdot;", nil},
		{"a new route is announced", transit, customersStart, "update { attribute { origin igp; next-hop 10.0.0.1; } nlri { ipv4/unicast add 198.18.0.0/24; } }\n\t" + customersStart, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			origin := &rpc.VerifyOrigin{Surface: "ssh", RemoteAddr: "198.51.100.10", SessionRoute: &rpc.SessionRoute{
				RouteProtocol: "bgp", NextHop: test.gateway, RoutePrefix: "198.51.100.0/24",
			}}
			candidate := riskTrees(t, riskEdit(t, running, test.old, test.edited))[""]
			warnings := checkBGPInstanceRiskWarnings("", riskTrees(t, running)[""], candidate, origin)
			var got []string
			for _, warning := range warnings {
				got = append(got, warning.Code+" "+warning.Subject)
				if !strings.HasSuffix(warning.Message, " carrying the session route 198.51.100.0/24") {
					t.Errorf("message = %q, want it to name the route that the peer carries", warning.Message)
				}
			}
			if !slices.Equal(got, test.want) {
				t.Fatalf("warnings = %q, want %q", got, test.want)
			}
		})
	}
}

func mapAt(t *testing.T, root map[string]any, keys ...string) map[string]any {
	t.Helper()
	cur := root
	for _, key := range keys {
		next, ok := cur[key].(map[string]any)
		if !ok {
			t.Fatalf("key %q is %T, want map[string]any", key, cur[key])
		}
		cur = next
	}
	return cur
}
