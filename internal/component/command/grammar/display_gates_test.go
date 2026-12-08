// Design: docs/architecture/cli/root-namespace-grammar.md -- pure unit tests for Gates 1-3 (M1/M2, P1/P2, N1/N2)
// Related: display_gates.go -- pure static gate rules under test

package grammar

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
)

func hasDisplayFinding(findings []DisplayGateFinding, cmd, rule, item string) bool {
	for _, f := range findings {
		if f.Command == cmd && f.Rule == rule && f.Item == item {
			return true
		}
	}
	return false
}

// VALIDATES: spec-cli-catalog-and-pipe-gates AC-5 -- Gate 1 flags piped display
// commands with no declared answer-shape (M1) and piped tab/map display
// commands with no declared column-orders (M2), while exempting doc/blob shapes,
// non-piped commands, and non-display verbs.
// PREVENTS: new show/monitor commands landing without shape or column metadata.
func TestCheckDisplayMetadata(t *testing.T) {
	entries := []DisplayMetadataEntry{
		{
			Command:          "show missing-shape",
			PipeLayerReached: true,
			ShapeDeclared:    false,
		},
		{
			Command:          "monitor missing-shape",
			PipeLayerReached: true,
			ShapeDeclared:    false,
		},
		{
			Command:          "show tab-no-cols",
			PipeLayerReached: true,
			ShapeDeclared:    true,
			Shape:            command.ShapeTab,
			ColumnOrders:     0,
		},
		{
			Command:          "show map-no-cols",
			PipeLayerReached: true,
			ShapeDeclared:    true,
			Shape:            command.ShapeMap,
			ColumnOrders:     0,
		},
		{
			Command:          "show tab-complete",
			PipeLayerReached: true,
			ShapeDeclared:    true,
			Shape:            command.ShapeTab,
			ColumnOrders:     2,
		},
		{
			Command:          "show map-complete",
			PipeLayerReached: true,
			ShapeDeclared:    true,
			Shape:            command.ShapeMap,
			ColumnOrders:     1,
		},
		{
			Command:          "show doc-exempt",
			PipeLayerReached: true,
			ShapeDeclared:    true,
			Shape:            command.ShapeDoc,
			ColumnOrders:     0,
		},
		{
			Command:          "show blob-exempt",
			PipeLayerReached: true,
			ShapeDeclared:    true,
			Shape:            command.ShapeBlob,
			ColumnOrders:     0,
		},
		{
			Command:          "show unpiped-exempt",
			PipeLayerReached: false,
			ShapeDeclared:    false,
		},
		{
			Command:          "request action-exempt",
			PipeLayerReached: true,
			ShapeDeclared:    false,
		},
	}

	findings := CheckDisplayMetadata(entries)
	if len(findings) != 4 {
		t.Fatalf("CheckDisplayMetadata returned %d findings, want 4: %+v", len(findings), findings)
	}
	for _, want := range []struct {
		cmd, rule, item, msgSub string
	}{
		{"show missing-shape", RuleMissingAnswerShape, itemAnswerShape, "RegisterShape"},
		{"monitor missing-shape", RuleMissingAnswerShape, itemAnswerShape, "RegisterShape"},
		{"show tab-no-cols", RuleMissingColumnOrders, itemColumnOrders, "RegisterColumns"},
		{"show map-no-cols", RuleMissingColumnOrders, itemColumnOrders, "RegisterColumns"},
	} {
		if !hasDisplayFinding(findings, want.cmd, want.rule, want.item) {
			t.Errorf("missing expected finding (%s, %s, %s) in %+v", want.cmd, want.rule, want.item, findings)
			continue
		}
		for _, f := range findings {
			if f.Command == want.cmd && f.Rule == want.rule && f.Item == want.item {
				if !strings.Contains(f.Message, want.msgSub) {
					t.Errorf("finding message %q does not name fix %q", f.Message, want.msgSub)
				}
			}
		}
	}
}

// VALIDATES: spec-cli-catalog-and-pipe-gates AC-6 -- Gate 2 flags view/modifier
// segments at token index >= 2 (P1) while permitting root subjects at index 1
// (such as `show errors` and `show status`), and flags filter/selector/paging
// argument leaves on non-computation display commands (P2) while exempting
// Class A computation commands carrying a mandatory non-flag subject leaf.
// PREVENTS: view words or filter/paging leaves creeping back into display paths.
func TestCheckDisplayPathPurity(t *testing.T) {
	strOpt := func(name string) command.ArgDef {
		return commandtest.Must(command.NewStringArg(name, nil, nil, command.ArgOptions{}))
	}
	strReq := func(name string) command.ArgDef {
		return commandtest.Must(command.NewStringArg(name, nil, nil, command.ArgOptions{Mandatory: true}))
	}
	uintOpt := func(name string) command.ArgDef {
		return commandtest.Must(command.NewUintArg(name, 32, nil, command.ArgOptions{}))
	}
	flagReq := func(name string) command.ArgDef {
		return commandtest.Must(command.NewFlagArg(name, command.ArgOptions{Mandatory: true}))
	}

	entries := []DisplayPathEntry{
		// Boundary: index 1 view words are root subjects, NOT modifiers.
		{Command: "show errors"},
		{Command: "show status"},
		// Boundary: index 2 view words are modifiers -> P1.
		{Command: "show interface detail"},
		{Command: "show interface brief"},
		{Command: "show bgp rpki summary"},
		{Command: "show bgp rs status"},
		{Command: "show vrrp statistics"},
		{Command: "show dns cache stats"},
		{Command: "show interface counters"},
		{Command: "show host all"},
		{Command: "show interface errors"},
		{Command: "show ospf ipv6 database extended"},
		{Command: "show ospf ipv6 database scope area"},
		// Non-computation display commands carrying filter/paging leaves -> P2.
		{
			Command: "show sample rows",
			Node: &command.Node{
				Name:    "rows",
				ArgDefs: []command.ArgDef{strOpt("name"), uintOpt("limit"), uintOpt("count")},
			},
		},
		{
			Command: "show bgp irr prefix",
			Node: &command.Node{
				Name:    "prefix",
				ArgDefs: []command.ArgDef{strReq("peer")},
			},
		},
		{
			Command: "show bfd session address",
			Node: &command.Node{
				Name:    "address",
				ArgDefs: []command.ArgDef{strReq("address")},
			},
		},
		// Mandatory ArgFlag (type empty) is NOT a computation subject -> P2 still fires.
		{
			Command: "show pki export",
			Node: &command.Node{
				Name:    "export",
				ArgDefs: []command.ArgDef{flagReq("confirm"), strOpt("name")},
			},
		},
		// Class A computation commands (mandatory non-flag leaf outside filter set) -> exempt.
		{
			Command: "show config artifact diff",
			Node: &command.Node{
				Name:    "diff",
				ArgDefs: []command.ArgDef{strReq("artifact"), strReq("name")},
			},
		},
		{
			Command: "show bgp irr check",
			Node: &command.Node{
				Name:    "check",
				ArgDefs: []command.ArgDef{strReq("peer"), strReq("prefix")},
			},
		},
		{
			Command: "monitor ping",
			Node: &command.Node{
				Name:    "ping",
				ArgDefs: []command.ArgDef{strReq("destination"), uintOpt("count")},
			},
		},
		// Hidden and modifier nodes are skipped.
		{
			Command: "show hidden detail",
			Node:    &command.Node{Name: "detail", Hidden: true, ArgDefs: []command.ArgDef{strOpt("name")}},
		},
		{
			Command: "show mod status",
			Node:    &command.Node{Name: "status", Modifier: command.ModifierChoice, ArgDefs: []command.ArgDef{strOpt("mode")}},
		},
		// Action verbs are outside Gate 2.
		{
			Command: "clear interface counters",
			Node:    &command.Node{Name: "counters", ArgDefs: []command.ArgDef{strReq("name")}},
		},
	}

	findings := CheckDisplayPathPurity(entries)

	want := []struct{ cmd, rule, item string }{
		{"show interface detail", RuleDisplayPathViewWord, "detail"},
		{"show interface brief", RuleDisplayPathViewWord, "brief"},
		{"show bgp rpki summary", RuleDisplayPathViewWord, "summary"},
		{"show bgp rs status", RuleDisplayPathViewWord, "status"},
		{"show vrrp statistics", RuleDisplayPathViewWord, "statistics"},
		{"show dns cache stats", RuleDisplayPathViewWord, "stats"},
		{"show interface counters", RuleDisplayPathViewWord, "counters"},
		{"show host all", RuleDisplayPathViewWord, "all"},
		{"show interface errors", RuleDisplayPathViewWord, "errors"},
		{"show ospf ipv6 database extended", RuleDisplayPathViewWord, "extended"},
		{"show ospf ipv6 database scope area", RuleDisplayPathViewWord, "scope"},
		{"show sample rows", RuleDisplayPathFilterArg, "name"},
		{"show sample rows", RuleDisplayPathFilterArg, "limit"},
		{"show sample rows", RuleDisplayPathFilterArg, "count"},
		{"show bgp irr prefix", RuleDisplayPathFilterArg, "peer"},
		{"show bfd session address", RuleDisplayPathFilterArg, "address"},
		{"show pki export", RuleDisplayPathFilterArg, "name"},
	}

	if len(findings) != len(want) {
		t.Fatalf("CheckDisplayPathPurity returned %d findings, want %d:\n%+v", len(findings), len(want), findings)
	}
	for _, w := range want {
		if !hasDisplayFinding(findings, w.cmd, w.rule, w.item) {
			t.Errorf("missing expected finding (%s, %s, %s) in %+v", w.cmd, w.rule, w.item, findings)
		}
	}
}

// VALIDATES: spec-cli-catalog-and-pipe-gates AC-7 & Choice C-1(a) -- Gate 3
// flags ad-hoc ArgText command pipes with empty Keys and retired view/expansion
// synonyms (N1), permits `| limit <key>`, generic overrides, and ArgNone view
// pipes, and verifies pipe alias projected fields are lowercase kebab-case and
// present in declared column-orders (N2).
// PREVENTS: new ad-hoc single-key pipes, retired synonyms, or drifted aliases.
func TestCheckPipeNamingAndAliasFields(t *testing.T) {
	namingEntries := []PipeNamingEntry{
		{
			Command: "show bad-pipes",
			Operations: []command.PipeFilter{
				// Ad-hoc ArgText without Keys (Choice C-1(a)) -> N1.
				{Name: "peer", Argument: command.ArgText},
				{Name: "cursor", Argument: command.ArgText},
				{Name: "community-list", Argument: command.ArgText},
				{Name: "as-path-list", Argument: command.ArgText},
				// Retired synonyms (both ArgNone and ArgText) -> N1.
				{Name: "brief", Argument: command.ArgNone},
				{Name: "full", Argument: command.ArgNone},
				{Name: "all", Argument: command.ArgNone},
				{Name: "stats", Argument: command.ArgNone},
				{Name: "detail", Argument: command.ArgText},
				// Permitted: keyed limit, generic overrides, standard ArgNone views.
				{Name: "limit", Argument: command.ArgText, Keys: []string{"peer", "name"}},
				{Name: "match", Argument: command.ArgText},
				{Name: "count", Argument: command.ArgNone},
				{Name: "first", Argument: command.ArgCount},
				{Name: "last", Argument: command.ArgCount},
				{Name: "status", Argument: command.ArgNone},
				{Name: "summary", Argument: command.ArgNone},
				{Name: "statistics", Argument: command.ArgNone},
				{Name: "extensive", Argument: command.ArgNone},
				{Name: "capabilities", Argument: command.ArgNone},
				{Name: "totals", Argument: command.ArgNone},
				{Name: "get", Argument: command.ArgNone},
				{Name: "depth", Argument: command.ArgNone},
				{Name: "recursive", Argument: command.ArgNone},
			},
		},
	}

	n1Findings := CheckPipeNaming(namingEntries)
	wantN1 := []string{"all", "as-path-list", "brief", "community-list", "cursor", "detail", "full", "peer", "stats"}
	if len(n1Findings) != len(wantN1) {
		t.Fatalf("CheckPipeNaming returned %d findings, want %d: %+v", len(n1Findings), len(wantN1), n1Findings)
	}
	for _, item := range wantN1 {
		if !hasDisplayFinding(n1Findings, "show bad-pipes", RulePipeAdHocName, item) {
			t.Errorf("missing expected N1 finding for %q in %+v", item, n1Findings)
		}
	}

	aliasEntries := []PipeAliasEntry{
		{
			Command: "show bgp sample",
			Aliases: []command.Alias{
				{Name: "compact", Expansion: "display peer state attributes.as-path | table"},
				{Name: "filtered", Expansion: `match "up | active" | count`},
				{Name: "zoom", Expansion: "get attributes.as-path | select peer"},
				{Name: "bad-case", Expansion: "display peerName missing_snake"},
				{Name: "bad-col", Expansion: "select peer unknown-col | hide phantom-col | sort bad-sort"},
			},
			ColumnOrders: []command.ColumnOrder{
				{"peer", "state", "attributes"},
			},
		},
		{
			Command: "show no-columns-alias",
			Aliases: []command.Alias{
				// Without declared ColumnOrders, valid kebab passes, non-kebab still fails N2.
				{Name: "ok-kebab", Expansion: "display some-field"},
				{Name: "bad-camel", Expansion: "display someField"},
			},
		},
	}

	n2Findings := CheckPipeAliasFields(aliasEntries)
	wantN2 := []struct{ cmd, item string }{
		{"show bgp sample", "bad-case:peerName"},
		{"show bgp sample", "bad-case:missing_snake"},
		{"show bgp sample", "bad-col:unknown-col"},
		{"show bgp sample", "bad-col:phantom-col"},
		{"show bgp sample", "bad-col:bad-sort"},
		{"show no-columns-alias", "bad-camel:someField"},
	}
	if len(n2Findings) != len(wantN2) {
		t.Fatalf("CheckPipeAliasFields returned %d findings, want %d: %+v", len(n2Findings), len(wantN2), n2Findings)
	}
	for _, w := range wantN2 {
		if !hasDisplayFinding(n2Findings, w.cmd, RulePipeAliasField, w.item) {
			t.Errorf("missing expected N2 finding (%s, %s) in %+v", w.cmd, w.item, n2Findings)
		}
	}
}
