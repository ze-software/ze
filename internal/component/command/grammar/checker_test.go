// VALIDATES: the reverse-engineered CLI grammar rules R1-R10 (ai/rules/cli.md)
// as pure functions over command paths and command.Node structure.
// PREVENTS: grammar drift -- a new command that is noun-first, uses a --flag,
// carries an untyped value slot, mis-orders value-before-keyword, uses a config
// mutation verb, types an identifier numerically, hyphenates a namespace member
// as a fake compound (R9), or places a mandatory selector in a display command
// path instead of `| limit <key> <value>` (R10) must be caught here.

package grammar

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
)

// ruleOf returns true if any finding cites the given rule.
func hasRule(findings []Finding, rule string) bool {
	for _, f := range findings {
		if f.Rule == rule {
			return true
		}
	}
	return false
}

func TestCheckNameVerbFirst(t *testing.T) { // R1
	if f := CheckName("show bgp"); len(f) != 0 {
		t.Errorf("valid verb-first command flagged: %v", f)
	}
	if f := CheckName("metrics pool"); !hasRule(f, "R1") {
		t.Errorf("noun-first 'metrics pool' not flagged R1: %v", f)
	}
	if f := CheckName("config archive"); !hasRule(f, "R1") {
		t.Errorf("noun-first 'config archive' not flagged R1: %v", f)
	}
}

func TestCheckNameTokenForm(t *testing.T) { // R2
	if f := CheckName("show foo-bar baz"); len(f) != 0 {
		t.Errorf("valid kebab tokens flagged: %v", f)
	}
	if f := CheckName("show Foo"); !hasRule(f, "R2") {
		t.Errorf("uppercase token not flagged R2: %v", f)
	}
	if f := CheckName("show foo-"); !hasRule(f, "R2") {
		t.Errorf("trailing-hyphen token not flagged R2: %v", f)
	}
	if f := CheckName("show  foo"); !hasRule(f, "R2") {
		t.Errorf("repeated whitespace not flagged R2: %v", f)
	}
}

func TestCheckNameNoFlag(t *testing.T) { // R3
	if f := CheckName("show route limit 50"); len(f) != 0 {
		t.Errorf("keyword-filter form flagged: %v", f)
	}
	if f := CheckName("show route --limit 50"); !hasRule(f, "R3") {
		t.Errorf("--flag token not flagged R3: %v", f)
	}
}

func TestCheckNameMutationVerb(t *testing.T) { // R7 (path-level mutation tokens)
	if f := CheckName("clear interface counters"); len(f) != 0 {
		t.Errorf("clear command flagged: %v", f)
	}
	// create is a runtime-lifecycle verb, not a mutation token.
	if f := CheckName("create interface dummy"); hasRule(f, "R7") {
		t.Errorf("'create' verb wrongly flagged R7: %v", f)
	}
	if f := CheckName("request interface addr add"); !hasRule(f, "R7") {
		t.Errorf("'add' mutation token not flagged R7: %v", f)
	}
	if f := CheckName("request interface addr remove"); !hasRule(f, "R7") {
		t.Errorf("'remove' mutation token not flagged R7: %v", f)
	}
	// `del` is only the completion prefix of the `delete` verb, never a command.
	if f := CheckName("delete interface"); hasRule(f, "R7") {
		t.Errorf("delete wrongly flagged R7: %v", f)
	}
}

func TestCheckNodeKeywordBeforeValue(t *testing.T) { // R5
	good := &command.Node{
		Name:       "detail",
		WireMethod: "ze-show:x",
		ArgDefs:    []command.ArgDef{commandtest.Must(command.NewStringArg("name", nil, nil, command.ArgOptions{}))},
	}
	if f := CheckNode("show interface name detail", good); hasRule(f, "R5") {
		t.Errorf("typed selector value flagged R5: %v", f)
	}
	bad := &command.Node{
		Name:       "x",
		WireMethod: "ze-show:x",
		// No constructor builds an unnamed definition, so the zero value is
		// the only unnamed one left, and the checker must still flag it.
		ArgDefs: []command.ArgDef{{}},
	}
	if f := CheckNode("show x", bad); !hasRule(f, "R5") {
		t.Errorf("unnamed (zero) definition not flagged R5: %v", f)
	}
}

// VALIDATES: a modifier group is not an action, so it does not put a value
// before a keyword.
// PREVENTS: R6 firing on `show policy chain peer <selector> [import|export]`,
// where the bracketed words are a trailing argument of THIS command and not a
// subcommand. R6 asks whether an action keyword must move in front of the
// identifier, and a group states no action to move.
func TestCheckNodeIgnoresModifierGroupsForR6(t *testing.T) { // R6
	group := &command.Node{
		Name:       "peer",
		WireMethod: "ze-bgp:show-policy-chain",
		ArgDefs:    []command.ArgDef{commandtest.Must(command.NewStringArg("selector", nil, nil, command.ArgOptions{Mandatory: true}))},
		Children: map[string]*command.Node{
			"direction": {Name: "direction", Modifier: command.ModifierChoice},
		},
	}
	if f := CheckNode("show policy chain peer", group); hasRule(f, "R6") {
		t.Errorf("a modifier group wrongly flagged R6: %v", f)
	}

	action := &command.Node{
		Name:       "peer",
		WireMethod: "ze-bgp:show-policy-chain",
		ArgDefs:    []command.ArgDef{commandtest.Must(command.NewStringArg("selector", nil, nil, command.ArgOptions{Mandatory: true}))},
		Children: map[string]*command.Node{
			"direction": {Name: "direction", Modifier: command.ModifierChoice},
			"detail":    {Name: "detail", WireMethod: "ze-show:policy-chain-detail"},
		},
	}
	if f := CheckNode("show policy chain peer", action); !hasRule(f, "R6") {
		t.Errorf("a real subcommand beside a group was not flagged R6: %v", f)
	}
}

func TestCheckNodeValueBeforeKeyword(t *testing.T) { // R6
	bad := &command.Node{
		Name:       "cache",
		WireMethod: "",
		ArgDefs:    []command.ArgDef{commandtest.Must(command.NewStringArg("id", nil, nil, command.ArgOptions{Mandatory: true}))},
		Children:   map[string]*command.Node{"retain": {Name: "retain", WireMethod: "ze-bgp:cache-retain"}},
	}
	if f := CheckNode("cache", bad); !hasRule(f, "R6") {
		t.Errorf("value-before-keyword (cache <id> retain) not flagged R6: %v", f)
	}
	// An OPTIONAL value coexisting with subcommands is NOT a violation.
	okFork := &command.Node{
		Name:       "route",
		WireMethod: "ze-iface:show-route",
		ArgDefs:    []command.ArgDef{commandtest.Must(command.NewStringArg("prefix", nil, nil, command.ArgOptions{Mandatory: false}))},
		Children:   map[string]*command.Node{"lookup": {Name: "lookup", WireMethod: "ze-iface:show-route-lookup"}},
	}
	if f := CheckNode("show route", okFork); hasRule(f, "R6") {
		t.Errorf("optional value + subcommand fork wrongly flagged R6: %v", f)
	}
	// A typed SELECTOR node carrying both the value and sub-actions is the correct
	// `... name <n> unit ...` shape and must NOT be flagged.
	okSelector := &command.Node{
		Name:       "name",
		WireMethod: "ze-iface:interface-create-dummy",
		ArgDefs:    []command.ArgDef{commandtest.Must(command.NewStringArg("value", nil, nil, command.ArgOptions{Mandatory: true}))},
		Children:   map[string]*command.Node{"unit": {Name: "unit", WireMethod: "ze-iface:interface-unit-add"}},
	}
	if f := CheckNode("create interface dummy name", okSelector); hasRule(f, "R6") {
		t.Errorf("typed selector node with value + sub-action wrongly flagged R6: %v", f)
	}
}

func TestCheckNodeStringIdentifier(t *testing.T) { // R8
	good := &command.Node{Name: "id", WireMethod: "ze-x:y", ArgDefs: []command.ArgDef{commandtest.Must(command.NewStringArg("session-id", nil, nil, command.ArgOptions{}))}}
	if f := CheckNode("show l2tp session id", good); hasRule(f, "R8") {
		t.Errorf("string session-id flagged R8: %v", f)
	}
	bad := &command.Node{Name: "id", WireMethod: "ze-x:y", ArgDefs: []command.ArgDef{commandtest.Must(command.NewUintArg("session-id", 64, nil, command.ArgOptions{}))}}
	if f := CheckNode("show l2tp session id", bad); !hasRule(f, "R8") {
		t.Errorf("numeric session-id not flagged R8: %v", f)
	}
}

func TestCheckSiblings(t *testing.T) { // R9
	// `traffic` is a real namespace, so `traffic-stat` / `traffic-feature` are members
	// masquerading as compounds and must be flagged; the bare `traffic` and unrelated
	// `bgp` must not.
	names := []string{"traffic", "traffic-stat", "traffic-feature", "bgp"}
	f := CheckSiblings("show", names)
	if !hasRule(f, "R9") {
		t.Fatalf("traffic-stat/traffic-feature collision not flagged R9: %v", f)
	}
	flagged := map[string]bool{}
	for _, x := range f {
		flagged[x.Command] = true
	}
	if !flagged["show traffic-stat"] || !flagged["show traffic-feature"] {
		t.Errorf("expected show traffic-stat and show traffic-feature flagged, got %v", f)
	}
	if flagged["show traffic"] || flagged["show bgp"] {
		t.Errorf("bare namespace / unrelated sibling wrongly flagged: %v", f)
	}

	// A genuine compound with no colliding sibling is never flagged (low false positive).
	if f := CheckSiblings("resolve peeringdb", []string{"as-set", "max-prefix"}); len(f) != 0 {
		t.Errorf("genuine compounds flagged R9: %v", f)
	}

	// Conservative by design: without a bare `session`/`tunnel` sibling AT THIS LEVEL,
	// the flat show forms are left to human review, not mechanically flagged.
	if f := CheckSiblings("show l2tp", []string{"session-history", "session-traffic", "tunnel-history"}); len(f) != 0 {
		t.Errorf("no sibling namespace present, must not flag: %v", f)
	}

	// Empty parent path (root level) still produces a bare command path.
	if f := CheckSiblings("", []string{"traffic", "traffic-stat"}); len(f) != 1 || f[0].Command != "traffic-stat" {
		t.Errorf("root-level path wrong: %v", f)
	}
}

func TestRootNamespaceGrammar(t *testing.T) { // R9 across surfaces, root namespace
	// The cross-surface namespace set: YANG object containers + YANG verbs.
	ns := map[string]bool{
		"traffic": true, "isis": true, "ospf": true, // config/command containers
		"update": true, "show": true, "set": true, "clear": true, // verbs
	}

	// Pre-split root set: the feeder MUST flag all four hyphenated roots. A gate
	// that cannot catch the bug it was written for is not a gate (R-2). This is
	// the red-then-green that matters most in this spec.
	pre := []string{"pipe", "traffic-control", "isis-decode", "ospf-decode", "update-serve", "start", "version", "--show-traffic"}
	got := CheckRootNamespace(pre, ns)
	flagged := map[string]bool{}
	for _, f := range got {
		flagged[f.Command] = true
		if f.Rule != "R9" {
			t.Errorf("finding %q has rule %q, want R9", f.Command, f.Rule)
		}
	}
	for _, want := range []string{"traffic-control", "isis-decode", "ospf-decode", "update-serve"} {
		if !flagged[want] {
			t.Errorf("pre-split root %q not flagged by the root-namespace feeder", want)
		}
	}
	// A non-hyphenated root and a flag-shaped root (leading '-') must not fire.
	for _, ok := range []string{"pipe", "start", "version", "--show-traffic"} {
		if flagged[ok] {
			t.Errorf("root %q wrongly flagged", ok)
		}
	}
	if len(got) != 4 {
		t.Errorf("pre-split set: expected exactly 4 findings, got %d (%v)", len(got), got)
	}

	// Post-split root set: zero findings.
	post := []string{"pipe", "traffic", "isis", "ospf", "start", "version", "--show-traffic"}
	if got := CheckRootNamespace(post, ns); len(got) != 0 {
		t.Errorf("post-split set: expected 0 findings, got %v", got)
	}

	// A fresh hyphenated-namespace root introduced later is caught (the gate
	// prevents tomorrow's drift, not just today's four).
	if got := CheckRootNamespace([]string{"bgp-summary"}, map[string]bool{"bgp": true}); len(got) != 1 || got[0].Command != "bgp-summary" {
		t.Errorf("fresh namespace-collision root not caught: %v", got)
	}

	// A genuine compound with no colliding namespace (`as-set` with no `as`
	// namespace) is never flagged -- low false positive, matching CheckSiblings.
	if got := CheckRootNamespace([]string{"as-set"}, ns); len(got) != 0 {
		t.Errorf("genuine compound wrongly flagged: %v", got)
	}
}

func TestExemptCategory(t *testing.T) {
	cases := map[string]string{
		"ze-meta:bgp-help":              "bridge",
		"ze-plugin:command-list":        "wire-protocol",
		"ze-plugin:system-command-list": "wire-protocol",
		"ze-meta:bgp-plugin-encoding":   "wire-protocol",
		"ze-cli:editor-mode-command":    "editor",
	}
	for wm, wantCat := range cases {
		cat, ok := ExemptCategory(wm)
		if !ok || cat != wantCat {
			t.Errorf("ExemptCategory(%q) = (%q,%v), want (%q,true)", wm, cat, ok, wantCat)
		}
	}
	// A normal operator command is not exempt.
	if _, ok := ExemptCategory("ze-iface:show-interface"); ok {
		t.Errorf("ze-iface:show-interface should not be exempt")
	}
	// The nine BGP send methods left E1 on 2026-09-05 and are CHECKED now. Each
	// answers at `send bgp <selector> <form>`, under a verb command.Verbs holds,
	// so each passes the verb-first rule on its own and an exemption would be an
	// allowlist entry with no reason left (ai/rules/no-layering.md).
	for _, retired := range []string{
		"ze-bgp:announce-unicast", "ze-bgp:announce-blackhole", "ze-bgp:announce-flowspec",
		"ze-bgp:withdraw-tag", "ze-bgp:withdraw-id", "ze-bgp:withdraw-all",
		"ze-bgp:peer-raw", "ze-bgp:peer-update", "ze-bgp:cache-forward",
	} {
		if _, ok := ExemptCategory(retired); ok {
			t.Errorf("%s answers under send bgp and must carry no exemption", retired)
		}
	}
	// The exemption also follows the SPLIT, not the name. `withdraw` and
	// `announce` each became three commands, so neither retired single wire
	// method may carry an exemption no command claims.
	for _, retired := range []string{"ze-bgp:withdraw", "ze-bgp:announce"} {
		if _, ok := ExemptCategory(retired); ok {
			t.Errorf("%s is retired and must carry no exemption", retired)
		}
	}
}

// VALIDATES: spec-fixit-selector-narrows-through-a-pipe AC-1 -- rule R10
// rejects mandatory selector leaves and selector-named path containers on
// visible executable display commands (show, monitor), emitting at most one
// R10 finding per node, while passing action commands, ze:hidden fixtures,
// ze:modifier child groups, and Class A computation-input commands structurally.
// PREVENTS: a display command reintroducing a positional/typed selector in the
// path, R10 missing a multi-leaf display node whose extra leaf is only a
// confirmation flag (`confirm`), or R10 falsely flagging action commands or
// multi-input detached artifact commands.
func TestCheckerRefusesDisplaySelector(t *testing.T) { // R10
	mustStr := func(name string, opts command.ArgOptions) command.ArgDef {
		return commandtest.Must(command.NewStringArg(name, nil, nil, opts))
	}
	mustEnum := func(name string, vals []string, opts command.ArgOptions) command.ArgDef {
		return commandtest.Must(command.NewEnumArg(name, vals, opts))
	}
	mustFlag := func(name string, opts command.ArgOptions) command.ArgDef {
		return commandtest.Must(command.NewFlagArg(name, opts))
	}

	positive := []struct {
		name        string
		path        string
		node        *command.Node
		wantMention string
	}{
		{
			name: "Class S inherited selector on show bgp peer detail",
			path: "show bgp peer detail",
			node: &command.Node{
				Name:       "detail",
				WireMethod: "ze-bgp:peer-detail",
				ArgDefs: []command.ArgDef{
					mustStr("selector", command.ArgOptions{Mandatory: true, Anchor: "peer"}),
				},
			},
			wantMention: "| limit peer <selector>",
		},
		{
			name: "Class S selector alongside mandatory direction on show policy test peer",
			path: "show policy test peer",
			node: &command.Node{
				Name:       "peer",
				WireMethod: "ze-bgp:show-policy-test",
				ArgDefs: []command.ArgDef{
					mustStr("selector", command.ArgOptions{Mandatory: true}),
					mustEnum("direction", []string{"import", "export"}, command.ArgOptions{Mandatory: true}),
				},
			},
			wantMention: "| limit peer <selector>",
		},
		{
			name: "Class K condition 2 mandatory id on show config cat",
			path: "show config cat",
			node: &command.Node{
				Name:       "cat",
				WireMethod: "ze-config-cli:show-config-cat",
				ArgDefs: []command.ArgDef{
					mustStr("id", command.ArgOptions{Mandatory: true}),
				},
			},
			wantMention: "| limit id <value>",
		},
		{
			name: "Class K condition 2 mandatory name plus ArgFlag confirm on show pki certificate name bundle pem",
			path: "show pki certificate name bundle pem",
			node: &command.Node{
				Name:       "pem",
				WireMethod: "ze-pki:show-certificate-bundle-pem",
				ArgDefs: []command.ArgDef{
					mustStr("name", command.ArgOptions{Mandatory: true}),
					mustFlag("confirm", command.ArgOptions{Mandatory: true}),
				},
			},
			wantMention: "| limit name <value>",
		},
		{
			name: "Class K condition 2 mandatory name on show fleet alarm history device",
			path: "show fleet alarm history device",
			node: &command.Node{
				Name:       "device",
				WireMethod: "ze-managed:show-fleet-alarm-history",
				ArgDefs: []command.ArgDef{
					mustStr("name", command.ArgOptions{Mandatory: true}),
				},
			},
			wantMention: "| limit name <value>",
		},
		{
			name: "Class K condition 2 and 3 overlap emits one R10 finding",
			path: "show interface name",
			node: &command.Node{
				Name:       "name",
				WireMethod: "ze-iface:show-interface-name",
				ArgDefs: []command.ArgDef{
					mustStr("name", command.ArgOptions{Mandatory: true}),
				},
			},
			wantMention: "| limit name <value>",
		},
		{
			name: "Class K condition 3 selector container with optional leaf on show vrrp interface name",
			path: "show vrrp interface name",
			node: &command.Node{
				Name:       "name",
				WireMethod: "ze-vrrp:show-interface",
				ArgDefs: []command.ArgDef{
					mustStr("value", command.ArgOptions{Mandatory: false}),
				},
			},
			wantMention: "| limit name <value>",
		},
		{
			name: "monitor display verb with mandatory name",
			path: "monitor interface name",
			node: &command.Node{
				Name:       "name",
				WireMethod: "ze-iface:monitor-interface",
				ArgDefs: []command.ArgDef{
					mustStr("name", command.ArgOptions{Mandatory: true}),
				},
			},
			wantMention: "| limit name <value>",
		},
	}

	for _, tc := range positive {
		t.Run("refuses/"+tc.name, func(t *testing.T) {
			if !IsCheckedDisplayNode(tc.path, tc.node) {
				t.Fatalf("IsCheckedDisplayNode(%q) = false, want true", tc.path)
			}
			findings := CheckNode(tc.path, tc.node)
			var r10 []Finding
			for _, f := range findings {
				if f.Rule == RuleDisplaySelector {
					r10 = append(r10, f)
				}
			}
			if len(r10) != 1 {
				t.Fatalf("CheckNode(%q) produced %d R10 findings, want 1: %v", tc.path, len(r10), findings)
			}
			if !strings.Contains(r10[0].Message, tc.wantMention) {
				t.Errorf("R10 message %q does not name fix %q", r10[0].Message, tc.wantMention)
			}
		})
	}

	negative := []struct {
		name        string
		path        string
		node        *command.Node
		wantChecked bool
	}{
		{
			name: "action request peer teardown keeps mandatory selector",
			path: "request peer teardown",
			node: &command.Node{
				Name:       "teardown",
				WireMethod: "ze-bgp:peer-teardown",
				ArgDefs: []command.ArgDef{
					mustStr("selector", command.ArgOptions{Mandatory: true, Anchor: "peer"}),
				},
			},
		},
		{
			name: "action clear interface name counters keeps mandatory name",
			path: "clear interface name counters",
			node: &command.Node{
				Name:       "counters",
				WireMethod: "ze-iface:clear-counters",
				ArgDefs: []command.ArgDef{
					mustStr("name", command.ArgOptions{Mandatory: true, Anchor: "name"}),
				},
			},
		},
		{
			name: "action delete bgp peer keeps mandatory selector",
			path: "delete bgp peer",
			node: &command.Node{
				Name:       "peer",
				WireMethod: "ze-bgp:peer-delete",
				ArgDefs: []command.ArgDef{
					mustStr("selector", command.ArgOptions{Mandatory: true}),
				},
			},
		},
		{
			name: "action send bgp withdraw id keeps mandatory id",
			path: "send bgp withdraw id",
			node: &command.Node{
				Name:       "id",
				WireMethod: "ze-bgp:withdraw-id",
				ArgDefs: []command.ArgDef{
					mustStr("id", command.ArgOptions{Mandatory: true}),
				},
			},
		},
		{
			name: "ze:hidden fixture show record-plugin argument is skipped",
			path: "show record-plugin argument",
			node: &command.Node{
				Name:       "argument",
				WireMethod: "ze-test-record:argument",
				Hidden:     true,
				ArgDefs: []command.ArgDef{
					mustStr("id", command.ArgOptions{Mandatory: true}),
				},
			},
		},
		{
			name: "ze:modifier repeat group label is skipped",
			path: "show metrics label",
			node: &command.Node{
				Name:       "label",
				WireMethod: "ze-show:metrics-label",
				Modifier:   command.ModifierRepeat,
				ArgDefs: []command.ArgDef{
					mustStr("key", command.ArgOptions{Mandatory: true}),
					mustStr("value", command.ArgOptions{Mandatory: true}),
				},
			},
		},
		{
			name: "ze:modifier once group filter is skipped",
			path: "show policy test filter",
			node: &command.Node{
				Name:       "filter",
				WireMethod: "ze-bgp:show-policy-test",
				Modifier:   command.ModifierOnce,
				ArgDefs: []command.ArgDef{
					mustStr("name", command.ArgOptions{Mandatory: true}),
				},
			},
		},
		{
			name: "Class A show route lookup with mandatory ip",
			path: "show route lookup",
			node: &command.Node{
				Name:       "lookup",
				WireMethod: "ze-iface:show-route-lookup",
				ArgDefs: []command.ArgDef{
					mustStr("ip", command.ArgOptions{Mandatory: true}),
				},
			},
			wantChecked: true,
		},
		{
			name: "Class A show bfd session address with mandatory address",
			path: "show bfd session address",
			node: &command.Node{
				Name:       "address",
				WireMethod: "ze-bfd:show-session",
				ArgDefs: []command.ArgDef{
					mustStr("address", command.ArgOptions{Mandatory: true}),
				},
			},
			wantChecked: true,
		},
		{
			name: "Class A multi-input show config artifact diff with mandatory artifact and name",
			path: "show config artifact diff",
			node: &command.Node{
				Name:       "diff",
				WireMethod: "ze-config:artifact-diff",
				ArgDefs: []command.ArgDef{
					mustStr("artifact", command.ArgOptions{Mandatory: true}),
					mustStr("name", command.ArgOptions{Mandatory: true}),
				},
			},
			wantChecked: true,
		},
		{
			name: "converted bare display command show bgp peer",
			path: "show bgp peer",
			node: &command.Node{
				Name:       "peer",
				WireMethod: "ze-bgp:peer-list",
			},
			wantChecked: true,
		},
		{
			name: "optional key leaf on non-selector container show firewall domain-group",
			path: "show firewall domain-group",
			node: &command.Node{
				Name:       "domain-group",
				WireMethod: "ze-firewall:show-domain-group",
				ArgDefs: []command.ArgDef{
					mustStr("name", command.ArgOptions{Mandatory: false}),
				},
			},
			wantChecked: true,
		},
		{
			name: "non-executable grouping container is skipped",
			path: "show interface name",
			node: &command.Node{
				Name: "name",
				ArgDefs: []command.ArgDef{
					mustStr("name", command.ArgOptions{Mandatory: true}),
				},
			},
		},
	}

	for _, tc := range negative {
		t.Run("accepts/"+tc.name, func(t *testing.T) {
			if got := IsCheckedDisplayNode(tc.path, tc.node); got != tc.wantChecked {
				t.Errorf("IsCheckedDisplayNode(%q) = %v, want %v", tc.path, got, tc.wantChecked)
			}
			if findings := CheckNode(tc.path, tc.node); hasRule(findings, RuleDisplaySelector) {
				t.Errorf("CheckNode(%q) wrongly flagged R10: %v", tc.path, findings)
			}
		})
	}
}
