// Design: docs/architecture/firewall/table-ownership-and-shutdown-flush.md -- WireGuard source-access table unit tests
// Design: docs/architecture/config/yang-config-design.md -- Service source access lists
// Related: table.go -- lowering WireGuard lists into ze_wireguard_source_access
// Related: register.go -- plugin registration, config-time builder, and verify/apply lifecycle

package wireguard

import (
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/model"
	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

func testPolicySection() map[string]any {
	return map[string]any{
		"address-group": map[string]any{
			"noc":         map[string]any{"cidr": []string{"198.51.100.0/24", "2001:db8:100::/48"}},
			"lan":         map[string]any{"cidr": []string{"127.0.0.0/8", "2001:db8::/32"}},
			"outside":     map[string]any{"cidr": "128.0.0.0/1", "invert": "yes"},
			"not-192-0-2": map[string]any{"cidr": "192.0.2.0/24", "invert": "yes"},
			"not-v6-sub":  map[string]any{"cidr": "2001:db8:2::/64", "invert": "yes"},
			"empty":       map[string]any{},
			"nobody":      map[string]any{"cidr": "none"},
			"whole":       map[string]any{"cidr": "0.0.0.0/0", "invert": "yes"},
		},
	}
}

func testGroups() policygroup.Lookup {
	return policygroup.FromSection(testPolicySection())
}

func testTreeWithWireguard(ifaces, groups map[string]map[string]any) *config.Tree {
	tree := config.NewTree()
	if len(groups) > 0 {
		pol := tree.GetOrCreateContainer(policy.RootName)
		for name, g := range groups {
			entry := config.NewTree()
			for k, v := range g {
				switch val := v.(type) {
				case string:
					entry.Set(k, val)
				case []string:
					entry.SetLeafListMembers(k, val)
				}
			}
			pol.AddListEntry("address-group", name, entry)
		}
	}
	if len(ifaces) > 0 {
		ifaceTree := tree.GetOrCreateContainer(ifaceRoot)
		for name, cfg := range ifaces {
			entry := config.NewTree()
			entry.Set("name", name)
			for k, v := range cfg {
				switch val := v.(type) {
				case string:
					entry.Set(k, val)
				case []string:
					entry.SetLeafListMembers(k, val)
				}
			}
			ifaceTree.AddListEntry(wireguardList, name, entry)
		}
	}
	return tree
}

func makeSections(t *testing.T, wgEntries, pol map[string]any) []sdk.ConfigSection {
	t.Helper()
	var sections []sdk.ConfigSection
	if wgEntries != nil {
		raw, err := json.Marshal(map[string]any{
			ifaceRoot: map[string]any{
				wireguardList: wgEntries,
			},
		})
		if err != nil {
			t.Fatalf("marshal wireguard section: %v", err)
		}
		sections = append(sections, sdk.ConfigSection{Root: configRoot, Data: string(raw)})
	}
	if pol != nil {
		raw, err := json.Marshal(map[string]any{policy.RootName: pol})
		if err != nil {
			t.Fatalf("marshal policy section: %v", err)
		}
		sections = append(sections, sdk.ConfigSection{Root: policy.RootName, Data: string(raw)})
	}
	return sections
}

func assertHasNoConnState(t *testing.T, table *firewall.Table) {
	t.Helper()
	for i := range table.Chains {
		for j := range table.Chains[i].Terms {
			for _, m := range table.Chains[i].Terms[j].Matches {
				if _, isConnState := m.(firewall.MatchConnState); isConnState {
					t.Errorf("term %q unexpectedly carries a connection-state match", table.Chains[i].Terms[j].Name)
				}
			}
		}
	}
}

func termHasCounterAndDrop(term *firewall.Term) bool {
	hasCounter := false
	hasDrop := false
	for _, a := range term.Actions {
		switch a.(type) {
		case firewall.Counter:
			hasCounter = true
		case firewall.Drop:
			hasDrop = true
		}
	}
	return hasCounter && hasDrop
}

func termHasAccept(term *firewall.Term) bool {
	for _, a := range term.Actions {
		if _, ok := a.(firewall.Accept); ok {
			return true
		}
	}
	return false
}

// VALIDATES: AC-26 -- a WireGuard interface with allow-from and deny-from
// lowers into one reserved inet table with an input chain (policy accept),
// disjoint per-family sets, counted drop terms, accept terms, final port drop,
// UDP destination port match, and no connection-state match.
// PREVENTS: missing counters, wrong term order, conn-state exemptions, or
// unrelated traffic being matched.
func TestWireguardTableTermsAndSets(t *testing.T) {
	tree := testTreeWithWireguard(
		map[string]map[string]any{
			"wg0": {
				leafListenPort: "51820",
				leafAllowFrom:  []string{"@noc", "192.0.2.0/24"},
				leafDenyFrom:   []string{"192.0.2.66"},
			},
			"wg1": {
				// No list: must emit no term and require no listen-port.
			},
		},
		map[string]map[string]any{
			"noc": {"cidr": []string{"198.51.100.0/24", "2001:db8:100::/48"}},
		},
	)

	tables, err := buildTablesFromTree(tree)
	if err != nil {
		t.Fatalf("buildTablesFromTree: %v", err)
	}
	if len(tables) != 1 {
		t.Fatalf("len(tables) = %d, want 1", len(tables))
	}

	tbl := &tables[0]
	if tbl.Name != tableName || tbl.Family != firewall.FamilyInet {
		t.Fatalf("table = (%q, %v), want (%q, inet)", tbl.Name, tbl.Family, tableName)
	}
	if len(tbl.Chains) != 1 {
		t.Fatalf("len(chains) = %d, want 1", len(tbl.Chains))
	}
	ch := &tbl.Chains[0]
	if ch.Name != inputChainName || !ch.IsBase || ch.Type != firewall.ChainFilter || ch.Hook != firewall.HookInput || ch.Policy != firewall.PolicyAccept {
		t.Fatalf("unexpected input chain: %+v", ch)
	}
	assertHasNoConnState(t, tbl)

	wantTerms := []string{"wg_wg0_deny_v4", "wg_wg0_allow_v4", "wg_wg0_allow_v6", "wg_wg0_default_drop"}
	gotTerms := make([]string, len(ch.Terms))
	for i := range ch.Terms {
		gotTerms[i] = ch.Terms[i].Name
	}
	if !slices.Equal(gotTerms, wantTerms) {
		t.Fatalf("terms = %v, want %v", gotTerms, wantTerms)
	}

	if !termHasCounterAndDrop(&ch.Terms[0]) {
		t.Errorf("deny term %q must carry Counter and Drop", ch.Terms[0].Name)
	}
	if !termHasAccept(&ch.Terms[1]) || !termHasAccept(&ch.Terms[2]) {
		t.Errorf("allow terms must carry Accept")
	}
	if !termHasCounterAndDrop(&ch.Terms[3]) {
		t.Errorf("default drop term %q must carry Counter and Drop", ch.Terms[3].Name)
	}

	wantSets := []string{"wg_wg0_deny_v4", "wg_wg0_allow_v4", "wg_wg0_allow_v6"}
	gotSets := make([]string, len(tbl.Sets))
	for i := range tbl.Sets {
		gotSets[i] = tbl.Sets[i].Name
		if tbl.Sets[i].Flags != firewall.SetFlagInterval {
			t.Errorf("set %q flags = %v, want interval", tbl.Sets[i].Name, tbl.Sets[i].Flags)
		}
	}
	if !slices.Equal(gotSets, wantSets) {
		t.Fatalf("sets = %v, want %v", gotSets, wantSets)
	}
}

// VALIDATES: AC-26 -- when no WireGuard interface carries a source list, zero
// tables are built and optional listen-port is preserved.
// PREVENTS: empty tables left in the kernel or breaking WireGuard interfaces
// that do not configure source lists.
func TestWireguardNoListNoTable(t *testing.T) {
	tree := testTreeWithWireguard(
		map[string]map[string]any{
			"wg0": {},
			"wg1": {leafListenPort: "51821"},
		},
		nil,
	)

	tables, err := buildTablesFromTree(tree)
	if err != nil {
		t.Fatalf("buildTablesFromTree without lists: %v", err)
	}
	if len(tables) != 0 {
		t.Fatalf("got %d tables without lists, want 0", len(tables))
	}

	sections := makeSections(t, map[string]any{"wg0": map[string]any{}}, nil)
	if err := verifyWireguardConfig(sections); err != nil {
		t.Fatalf("verifyWireguardConfig without lists: %v", err)
	}
}

// VALIDATES: AC-26 -- refusing an absent or zero listen-port on a WireGuard
// interface carrying allow-from or deny-from at every gate (tree validator,
// config table builder, in-process verifier, and live verify staging), with an
// opererr naming the interface and asking for a fixed port.
// PREVENTS: filtering rules matching port 0 or bypassing one of the four gates.
func TestWireguardSourceListRequiresPortAtEveryGate(t *testing.T) {
	cases := []struct {
		name string
		cfg  map[string]any
	}{
		{
			name: "allow-from without listen-port",
			cfg:  map[string]any{leafAllowFrom: []string{"192.0.2.1"}},
		},
		{
			name: "deny-from without listen-port",
			cfg:  map[string]any{leafDenyFrom: []string{"192.0.2.66"}},
		},
		{
			name: "allow-from with zero listen-port",
			cfg:  map[string]any{leafListenPort: "0", leafAllowFrom: []string{"192.0.2.1"}},
		},
		{
			name: "deny-from with zero listen-port",
			cfg:  map[string]any{leafListenPort: "0", leafDenyFrom: []string{"192.0.2.66"}},
		},
	}

	assertPortRefusal := func(t *testing.T, gate string, err error) {
		t.Helper()
		if err == nil {
			t.Fatalf("%s: expected refusal, got nil", gate)
		}
		var opErr *opererr.Error
		if !errors.As(err, &opErr) {
			t.Fatalf("%s: error %T is not *opererr.Error: %v", gate, err, err)
		}
		msg := err.Error()
		if !strings.Contains(msg, "wg0") {
			t.Errorf("%s: refusal does not name interface wg0: %s", gate, msg)
		}
		if !strings.Contains(msg, "listen-port") {
			t.Errorf("%s: refusal does not name listen-port: %s", gate, msg)
		}
		if opErr.Fix() == "" {
			t.Errorf("%s: refusal missing Fix", gate)
		}
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tree := testTreeWithWireguard(map[string]map[string]any{"wg0": tc.cfg}, nil)
			assertPortRefusal(t, "validateWireguardTree", validateWireguardTree(tree))

			_, builderErr := buildTablesFromTree(tree)
			assertPortRefusal(t, "buildTablesFromTree", builderErr)

			sections := makeSections(t, map[string]any{"wg0": tc.cfg}, nil)
			assertPortRefusal(t, "verifyWireguardConfig", verifyWireguardConfig(sections))

			var mu sync.Mutex
			var pending pendingTables
			assertPortRefusal(t, "stageVerifiedTables", stageVerifiedTables(sections, &pending, &mu))
		})
	}
}

// VALIDATES: AC-26 -- deny-only none emits zero tables; allow-from none (or
// @nobody / @whole) emits only the final port drop; allow-from none with
// explicit deny emits the deny drop and final drop with no allow set.
// PREVENTS: turning explicit nobody into an open default or emitting empty sets.
func TestWireguardSourceListNone(t *testing.T) {
	t.Run("deny-only none emits no table", func(t *testing.T) {
		for _, tok := range []string{"none", "@nobody"} {
			rules, err := parseWireguardMap(map[string]any{
				"wg0": map[string]any{
					leafListenPort: "51820",
					leafDenyFrom:   []string{tok},
				},
			}, testGroups())
			if err != nil {
				t.Fatalf("deny %s: %v", tok, err)
			}
			if tables := buildTables(rules); len(tables) != 0 {
				t.Fatalf("deny %s emitted %d tables, want 0", tok, len(tables))
			}
		}
	})

	t.Run("allow-from nobody emits only final port drop", func(t *testing.T) {
		for _, tok := range []string{"none", "@nobody", "@whole"} {
			rules, err := parseWireguardMap(map[string]any{
				"wg0": map[string]any{
					leafListenPort: "51820",
					leafAllowFrom:  []string{tok},
				},
			}, testGroups())
			if err != nil {
				t.Fatalf("allow %s: %v", tok, err)
			}
			tables := buildTables(rules)
			if len(tables) != 1 {
				t.Fatalf("allow %s emitted %d tables, want 1", tok, len(tables))
			}
			if len(tables[0].Sets) != 0 {
				t.Fatalf("allow %s emitted sets %v, want none", tok, tables[0].Sets)
			}
			terms := tables[0].Chains[0].Terms
			if len(terms) != 1 || terms[0].Name != "wg_wg0_default_drop" || !termHasCounterAndDrop(&terms[0]) {
				t.Fatalf("allow %s terms = %+v, want only counted wg_wg0_default_drop", tok, terms)
			}
		}
	})

	t.Run("allow none with explicit deny emits deny drop and default drop", func(t *testing.T) {
		rules, err := parseWireguardMap(map[string]any{
			"wg0": map[string]any{
				leafListenPort: "51820",
				leafAllowFrom:  []string{"none"},
				leafDenyFrom:   []string{"192.0.2.66"},
			},
		}, testGroups())
		if err != nil {
			t.Fatalf("parse: %v", err)
		}
		tables := buildTables(rules)
		if len(tables) != 1 {
			t.Fatalf("len(tables) = %d, want 1", len(tables))
		}
		terms := tables[0].Chains[0].Terms
		if len(terms) != 2 || terms[0].Name != "wg_wg0_deny_v4" || terms[1].Name != "wg_wg0_default_drop" {
			t.Fatalf("terms = %+v, want [wg_wg0_deny_v4, wg_wg0_default_drop]", terms)
		}
	})
}

// VALIDATES: Data Flow step 8 -- backend set element limit is checked before
// apply and refuses excess with an opererr suggesting list simplification.
// PREVENTS: runaway disjoint prefix expansion failing late at kernel apply.
func TestWireguardSetElementLimitRefused(t *testing.T) {
	orig := maxSetElements
	maxSetElements = 2
	t.Cleanup(func() { maxSetElements = orig })

	// 192.0.2.0/24 minus 192.0.2.66/32 expands to 8 disjoint IPv4 allow prefixes.
	_, err := parseWireguardMap(map[string]any{
		"wg0": map[string]any{
			leafListenPort: "51820",
			leafAllowFrom:  []string{"192.0.2.0/24"},
			leafDenyFrom:   []string{"192.0.2.66"},
		},
	}, testGroups())
	if err == nil {
		t.Fatal("expected set element limit refusal, got nil")
	}
	var opErr *opererr.Error
	if !errors.As(err, &opErr) {
		t.Fatalf("expected *opererr.Error, got %T: %v", err, err)
	}
	if !strings.Contains(opErr.Fix(), "simplify") {
		t.Errorf("fix %q does not advise simplifying lists", opErr.Fix())
	}
}

// VALIDATES: R-17 -- one table of cases judged by sourceaccess.Policy.Allows
// and by firewall.EvaluatePacket over the lowered WireGuard table agrees on
// every probe and boundary IP, while unrelated ports and protocols pass.
// PREVENTS: WireGuard firewall lowering diverging from the shared socket check.
func TestWireguardTableAgreesWithTheCheck(t *testing.T) {
	const wgPort uint16 = 51820
	bareTable := firewall.StripZeTablePrefix(tableName)

	probes := []string{
		"0.0.0.0",
		"10.0.0.1",
		"127.0.0.1",
		"127.0.0.2",
		"127.1.1.255",
		"127.1.2.0",
		"127.1.2.5",
		"127.1.2.255",
		"127.1.3.0",
		"128.0.0.0",
		"192.0.0.1",
		"192.0.1.1",
		"192.0.2.0",
		"192.0.2.1",
		"192.0.2.10",
		"192.0.2.66",
		"192.0.2.255",
		"198.51.100.7",
		"203.0.113.5",
		"255.255.255.255",
		"::",
		"2001:db8::1",
		"2001:db8::2",
		"2001:db8:2::1",
		"2001:db8:2:1::1",
		"2001:db8:100::7",
		"2001:db9::1",
		"ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff",
	}

	cases := []struct {
		name  string
		allow []string
		deny  []string
	}{
		{name: "both absent"},
		{name: "allow host", allow: []string{"192.0.2.10"}},
		{name: "deny host", deny: []string{"192.0.2.66"}},
		{name: "allow none", allow: []string{"none"}},
		{name: "deny none", deny: []string{"none"}},
		{name: "allow nobody group", allow: []string{"@nobody"}},
		{name: "allow empty complement", allow: []string{"@whole"}},
		{name: "allow /8 deny /16 allow /24 order A", allow: []string{"@lan", "127.1.2.0/24", "2001:db8::1"}, deny: []string{"127.1.0.0/16", "127.0.0.2", "2001:db8::/64"}},
		{name: "allow /8 deny /16 allow /24 order B", allow: []string{"2001:db8::1", "127.1.2.0/24", "@lan"}, deny: []string{"2001:db8::/64", "127.0.0.2", "127.1.0.0/16"}},
		{name: "host allow inside /8 deny", allow: []string{"127.0.0.2"}, deny: []string{"127.0.0.0/8"}},
		{name: "equal length ties", allow: []string{"127.0.0.2", "2001:db8::1"}, deny: []string{"127.0.0.2", "2001:db8::1"}},
		{name: "inverted allow beaten by explicit deny", allow: []string{"@not-192-0-2"}, deny: []string{"192.0.0.0/16"}},
		{name: "inverted deny beaten by explicit allow", allow: []string{"192.0.0.0/16"}, deny: []string{"@not-192-0-2"}},
		{name: "inverted allow vs inverted deny tie at /0", allow: []string{"@not-192-0-2"}, deny: []string{"@outside"}},
		{name: "default allow vs inverted deny tie at /0", allow: []string{"0.0.0.0/0"}, deny: []string{"@not-192-0-2"}},
		{name: "ipv6 inverted allow beaten by explicit deny", allow: []string{"@not-v6-sub"}, deny: []string{"2001:db8:2::/48"}},
		{name: "ipv6 inverted deny beaten by explicit allow", allow: []string{"2001:db8:2::/48"}, deny: []string{"@not-v6-sub"}},
		{name: "mixed group and literal", allow: []string{"@noc", "192.0.2.0/24"}, deny: []string{"192.0.2.66"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			groups := testGroups()
			pol, err := sourceaccess.Build("interface wireguard wg0", tc.allow, tc.deny, groups)
			if err != nil {
				t.Fatalf("sourceaccess.Build: %v", err)
			}

			entry := map[string]any{leafListenPort: "51820"}
			if tc.allow != nil {
				entry[leafAllowFrom] = tc.allow
			}
			if tc.deny != nil {
				entry[leafDenyFrom] = tc.deny
			}
			rules, err := parseWireguardMap(map[string]any{"wg0": entry}, groups)
			if err != nil {
				t.Fatalf("parseWireguardMap: %v", err)
			}
			tables := buildTables(rules)
			if len(tables) > 0 {
				if err := firewall.ValidateTables(tables); err != nil {
					t.Fatalf("ValidateTables: %v", err)
				}
			}

			for _, ipText := range probes {
				ip := netip.MustParseAddr(ipText)
				wantAllow := pol.Allows(ip)

				var gotAllow bool
				if len(tables) == 0 {
					gotAllow = true
				} else {
					res, opErr := firewall.EvaluatePacket(tables, firewall.TraceQuery{
						Table:           bareTable,
						Chain:           inputChainName,
						Protocol:        protocolUDP,
						SourceIP:        ip,
						DestinationPort: wgPort,
					})
					if opErr != nil {
						t.Fatalf("EvaluatePacket(%s): %v", ip, opErr)
					}
					if res.Incomplete {
						t.Fatalf("EvaluatePacket(%s) incomplete: %+v", ip, res)
					}
					gotAllow = res.Verdict == "accept"
				}
				if gotAllow != wantAllow {
					t.Errorf("source %s: table verdict allow=%t, Policy.Allows=%t", ip, gotAllow, wantAllow)
				}
			}

			// Other UDP ports and TCP on the same port must remain unaffected.
			if len(tables) > 0 {
				otherPort, opErr := firewall.EvaluatePacket(tables, firewall.TraceQuery{
					Table:           bareTable,
					Chain:           inputChainName,
					Protocol:        protocolUDP,
					SourceIP:        netip.MustParseAddr("203.0.113.5"),
					DestinationPort: wgPort + 1,
				})
				if opErr != nil || otherPort.Verdict != "accept" {
					t.Errorf("other UDP port verdict = %+v, err = %v, want accept", otherPort, opErr)
				}
				tcpSamePort, opErr := firewall.EvaluatePacket(tables, firewall.TraceQuery{
					Table:           bareTable,
					Chain:           inputChainName,
					Protocol:        "tcp",
					SourceIP:        netip.MustParseAddr("203.0.113.5"),
					DestinationPort: wgPort,
				})
				if opErr != nil || tcpSamePort.Verdict != "accept" {
					t.Errorf("TCP same port verdict = %+v, err = %v, want accept", tcpSamePort, opErr)
				}
			}
		})
	}
}

// VALIDATES: AC-29 -- the interface wireguard allow-from and deny-from leaves
// exist in the linked schema only when ze-firewall-wireguard-conf is linked.
// PREVENTS: WireGuard source-access leaves leaking into the interface module.
func TestWireguardLeavesComeWithThePlugin(t *testing.T) {
	allModules := configyang.RegisteredCompiledModules()
	withoutPlugin := make([]*model.Module, 0, len(allModules))
	hasPluginModule := false
	for _, m := range allModules {
		if m.Name == "ze-firewall-wireguard-conf" {
			hasPluginModule = true
			continue
		}
		withoutPlugin = append(withoutPlugin, m)
	}
	if !hasPluginModule {
		t.Fatal("ze-firewall-wireguard-conf module is not registered in compiled modules")
	}

	const sampleConfig = `
interface {
    wireguard wg0 {
        listen-port 51820;
        private-key "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=";
        allow-from [ 192.0.2.1 ];
        deny-from [ 192.0.2.66 ];
    }
}
`

	resolvedWithout, err := configyang.LinkWithBusParticipants(withoutPlugin, nil)
	if err != nil {
		t.Fatalf("LinkWithBusParticipants without plugin: %v", err)
	}
	if _, err := config.ParseTreeWithYANG(sampleConfig, resolvedWithout); err == nil {
		t.Fatal("expected parse refusal for allow-from/deny-from without firewall-wireguard module")
	}

	resolvedWith, err := configyang.LinkWithBusParticipants(allModules, nil)
	if err != nil {
		t.Fatalf("LinkWithBusParticipants with plugin: %v", err)
	}
	tree, err := config.ParseTreeWithYANG(sampleConfig, resolvedWith)
	if err != nil {
		t.Fatalf("ParseTreeWithYANG with firewall-wireguard module: %v", err)
	}
	wg := tree.GetContainer(ifaceRoot).GetList(wireguardList)["wg0"]
	if wg == nil {
		t.Fatal("parsed tree missing interface wireguard wg0")
	}
	wgMap := wg.ToPluginMap()
	if got := sourceaccess.Members(wgMap, leafAllowFrom); !slices.Equal(got, []string{"192.0.2.1/32"}) {
		t.Errorf("allow-from = %v, want [192.0.2.1/32]", got)
	}
	if got := sourceaccess.Members(wgMap, leafDenyFrom); !slices.Equal(got, []string{"192.0.2.66/32"}) {
		t.Errorf("deny-from = %v, want [192.0.2.66/32]", got)
	}
}

// VALIDATES: AC-31 -- firewall-wireguard registers HoldsBoot, RunsInProcessOnly,
// nested ConfigRoots interface/wireguard, ConfigReads policy, Dependencies
// firewall, and a predicate DataPlaneFeature following firewall with
// DisablePaths covering both source-access leaves. It registers no CLI handler,
// so `ze plugin firewall-wireguard` is refused (cli.Run).
// PREVENTS: start-time data-plane exclusion disabling WireGuard lists silently
// or running the firewall table producer in a forked subprocess.
func TestWireguardPluginHoldsBoot(t *testing.T) {
	reg := registry.Lookup(pluginName)
	if reg == nil {
		t.Fatalf("plugin %q is not registered", pluginName)
	}
	if !reg.HoldsBoot {
		t.Errorf("%q HoldsBoot = false, want true", pluginName)
	}
	if !reg.RunsInProcessOnly {
		t.Errorf("%q RunsInProcessOnly = false, want true", pluginName)
	}
	if reg.CLIHandler != nil {
		t.Errorf("%q registers a CLI handler, so `ze plugin %s` would start a second firewall table registry", pluginName, pluginName)
	}
	if !slices.Equal(reg.ConfigRoots, []string{configRoot}) {
		t.Errorf("ConfigRoots = %v, want [%s]", reg.ConfigRoots, configRoot)
	}
	if !slices.Equal(reg.ConfigReads, []string{policy.RootName}) {
		t.Errorf("ConfigReads = %v, want [%s]", reg.ConfigReads, policy.RootName)
	}
	if !slices.Equal(reg.Dependencies, []string{dependencyFirewall}) {
		t.Errorf("Dependencies = %v, want [%s]", reg.Dependencies, dependencyFirewall)
	}
	if len(reg.DataPlaneFeatures) != 1 {
		t.Fatalf("len(DataPlaneFeatures) = %d, want 1", len(reg.DataPlaneFeatures))
	}

	feat := reg.DataPlaneFeatures[0]
	if feat.FollowsSelector != dependencyFirewall {
		t.Errorf("FollowsSelector = %q, want %q", feat.FollowsSelector, dependencyFirewall)
	}
	if feat.InUseKind != registry.DataPlaneInUsePredicate {
		t.Errorf("InUseKind = %v, want DataPlaneInUsePredicate", feat.InUseKind)
	}
	wantDisable := []string{
		"interface/wireguard[*]/allow-from",
		"interface/wireguard[*]/deny-from",
	}
	if !slices.Equal(feat.DisablePaths, wantDisable) {
		t.Errorf("DisablePaths = %v, want %v", feat.DisablePaths, wantDisable)
	}

	noListTree := map[string]any{
		ifaceRoot: map[string]any{
			wireguardList: map[string]any{
				"wg0": map[string]any{leafListenPort: "51820"},
			},
		},
	}
	if use := feat.InUse(noListTree); use.InUse {
		t.Errorf("InUse(no list) = %+v, want false", use)
	}

	allowTree := map[string]any{
		ifaceRoot: map[string]any{
			wireguardList: map[string]any{
				"wg0": map[string]any{
					leafListenPort: "51820",
					leafAllowFrom:  []string{"192.0.2.1"},
				},
			},
		},
	}
	use := feat.InUse(allowTree)
	if !use.InUse {
		t.Fatalf("InUse(allow-from) = false, want true")
	}
	if !strings.Contains(use.ConfigPath, "wg0") || !strings.Contains(use.SecondFix, "delete interface wireguard wg0 allow-from") {
		t.Errorf("unexpected DataPlaneFeatureUse: %+v", use)
	}
}

// VALIDATES: Rule 2b and config-time builder registration -- ze_wireguard_source_access
// is reserved under firewall-wireguard and the config table builder is registered.
// PREVENTS: another owner merging into the table or VPP verification missing it.
func TestWireguardConfigTableBuilderAndReservation(t *testing.T) {
	ctrl, reserved := firewall.TableControlOf(tableName)
	if !reserved {
		t.Fatalf("table %q is not reserved", tableName)
	}
	if ctrl.Plugin == "" || ctrl.Decides == "" || ctrl.Command == "" {
		t.Fatalf("incomplete TableControl: %+v", ctrl)
	}
	builder, ok := firewall.ConfigTableBuilderFor(pluginName)
	if !ok || builder == nil {
		t.Fatalf("config table builder %q not registered", pluginName)
	}
}

// VALIDATES: reload verify/apply/rollback stages withdrawals separately from
// unstaged transactions and fails closed when apply runs without verify.
// PREVENTS: removing the last WireGuard source list leaving stale rules behind.
func TestWireguardVerifyApplyRollback(t *testing.T) {
	var mu sync.Mutex
	var pending pendingTables

	// Apply without verify must fail closed.
	if _, err := applyStagedTables(&pending, &mu, nil, func([]firewall.Table) error { return nil }); !errors.Is(err, errApplyWithoutVerify) {
		t.Fatalf("apply without verify err = %v, want errApplyWithoutVerify", err)
	}

	// Verify with a list stages one table.
	addSections := makeSections(t, map[string]any{
		"wg0": map[string]any{
			leafListenPort: "51820",
			leafAllowFrom:  []string{"192.0.2.0/24"},
		},
	}, testPolicySection())
	if err := stageVerifiedTables(addSections, &pending, &mu); err != nil {
		t.Fatalf("stageVerifiedTables(add): %v", err)
	}
	var installed []firewall.Table
	j, err := applyStagedTables(&pending, &mu, nil, func(tables []firewall.Table) error {
		installed = tables
		return nil
	})
	if err != nil {
		t.Fatalf("applyStagedTables(add): %v", err)
	}
	if len(installed) != 1 || installed[0].Name != tableName {
		t.Fatalf("installed = %+v, want 1 table %q", installed, tableName)
	}

	// Removing the list stages nil tables and withdraws on apply.
	removeSections := makeSections(t, map[string]any{
		"wg0": map[string]any{leafListenPort: "51820"},
	}, testPolicySection())
	if err := stageVerifiedTables(removeSections, &pending, &mu); err != nil {
		t.Fatalf("stageVerifiedTables(remove): %v", err)
	}
	prev := installed
	j2, err := applyStagedTables(&pending, &mu, prev, func(tables []firewall.Table) error {
		installed = tables
		return nil
	})
	if err != nil {
		t.Fatalf("applyStagedTables(remove): %v", err)
	}
	if len(installed) != 0 {
		t.Fatalf("after removal installed = %d tables, want 0", len(installed))
	}

	// Rolling back the removal restores the previous table.
	if errs := j2.Rollback(); len(errs) != 0 {
		t.Fatalf("rollback errors: %v", errs)
	}
	if len(installed) != 1 || installed[0].Name != tableName {
		t.Fatalf("after rollback installed = %+v, want restored table %q", installed, tableName)
	}
	_ = j
}
