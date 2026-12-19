package command

import (
	"slices"
	"strings"
	"testing"
)

func testCommandTree() *Node {
	return &Node{
		Children: map[string]*Node{
			"peer": {
				Name:      "peer",
				ShortHelp: "Peer operations",
				Children: map[string]*Node{
					"list": {Name: "list", ShortHelp: "List all peers"},
					"show": {Name: "show", ShortHelp: "Show peer details", Children: map[string]*Node{
						"capabilities": {Name: "capabilities", ShortHelp: "Show peer capabilities"},
						"statistics":   {Name: "statistics", ShortHelp: "Show peer statistics"},
					}},
				},
			},
			"daemon": {
				Name:      "daemon",
				ShortHelp: "Daemon operations",
				Children: map[string]*Node{
					"status": {Name: "status", ShortHelp: "Show daemon status"},
				},
			},
			"rib": {
				Name:      "rib",
				ShortHelp: "RIB operations",
				Children: map[string]*Node{
					"show": {Name: "show", ShortHelp: "Show RIB entries"},
				},
			},
		},
	}
}

// VALIDATES: Tab with empty input shows top-level commands.
// PREVENTS: missing completions for operational commands.
func TestCommandModeCompletions(t *testing.T) {
	cc := NewTreeCompleter(testCommandTree())

	comps := cc.Complete("")
	if len(comps) != 3 {
		t.Fatalf("expected 3 top-level completions, got %d: %v", len(comps), comps)
	}

	// Should be sorted: daemon, peer, rib
	want := []string{"daemon", "peer", "rib"}
	for i, w := range want {
		if comps[i].Text != w {
			t.Errorf("completion[%d] = %q, want %q", i, comps[i].Text, w)
		}
		if comps[i].Type != "command" {
			t.Errorf("completion[%d].Type = %q, want %q", i, comps[i].Type, "command")
		}
	}
}

// VALIDATES: "peer " + Tab shows peer subcommands.
// PREVENTS: missing subcommand completions after space.
func TestCommandModeSubcommandCompletions(t *testing.T) {
	cc := NewTreeCompleter(testCommandTree())

	comps := cc.Complete("peer ")
	if len(comps) != 2 {
		t.Fatalf("expected 2 peer subcommands, got %d: %v", len(comps), comps)
	}

	// Sorted: list, show
	want := []string{"list", "show"}
	for i, w := range want {
		if comps[i].Text != w {
			t.Errorf("completion[%d] = %q, want %q", i, comps[i].Text, w)
		}
	}
}

// VALIDATES: partial word matches correct command.
// PREVENTS: partial prefix not finding valid completions.
func TestCommandModePartialMatch(t *testing.T) {
	cc := NewTreeCompleter(testCommandTree())

	comps := cc.Complete("pe")
	if len(comps) != 1 {
		t.Fatalf("expected 1 completion for 'pe', got %d", len(comps))
	}
	if comps[0].Text != "peer" {
		t.Errorf("expected 'peer', got %q", comps[0].Text)
	}
}

// VALIDATES: nonexistent command returns no completions.
// PREVENTS: spurious completions for invalid input.
func TestCommandModeNoMatch(t *testing.T) {
	cc := NewTreeCompleter(testCommandTree())

	comps := cc.Complete("xyz")
	if len(comps) != 0 {
		t.Errorf("expected 0 completions for 'xyz', got %d", len(comps))
	}
}

// VALIDATES: ghost text works for operational commands.
// PREVENTS: inline completion preview showing wrong suffix.
func TestCommandModeGhostText(t *testing.T) {
	cc := NewTreeCompleter(testCommandTree())

	tests := []struct {
		input string
		want  string
	}{
		{"pe", "er"},                     // "pe" → "peer"
		{"peer l", "ist"},                // "peer l" → "peer list"
		{"peer ", ""},                    // trailing space → no ghost
		{"", ""},                         // empty → no ghost
		{"daemon s", "tatus"},            // "daemon s" → "daemon status"
		{"peer list | j", "son"},         // pipe operator ghost
		{"peer list | json c", "ompact"}, // pipe sub-arg ghost
	}

	for _, tt := range tests {
		got := cc.GhostText(tt.input)
		if got != tt.want {
			t.Errorf("GhostText(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

// VALIDATES: nil root produces empty completions.
// PREVENTS: nil pointer dereference with uninitialized completer.
func TestCommandModeNilRoot(t *testing.T) {
	cc := NewTreeCompleter(nil)
	comps := cc.Complete("")
	if len(comps) != 0 {
		t.Errorf("expected 0 completions with nil root, got %d", len(comps))
	}
	ghost := cc.GhostText("pe")
	if ghost != "" {
		t.Errorf("expected empty ghost with nil root, got %q", ghost)
	}
}

// expectedGroupedPipeOperations sorts ops into the four functional Tab
// completion groups (view -> filter -> shape -> format) and alphabetically
// within each group.
func expectedGroupedPipeOperations(ops []PipeOperationEntry) []PipeOperationEntry {
	sorted := append([]PipeOperationEntry(nil), ops...)
	slices.SortFunc(sorted, func(a, b PipeOperationEntry) int {
		ga := pipeCompletionGroupForEntry(a)
		gb := pipeCompletionGroupForEntry(b)
		if ga < gb {
			return -1
		}
		if ga > gb {
			return 1
		}
		return strings.Compare(a.Name, b.Name)
	})
	return sorted
}

// VALIDATES: pipe completions appear after | character in the 4-group order.
// PREVENTS: pipe operators not offered during completion or ordered outside the
// view -> filter -> shape -> format grouping.
func TestCommandModePipeCompletion(t *testing.T) {
	cc := NewTreeCompleter(testCommandTree())

	comps := cc.Complete("peer list | ")
	grouped := expectedGroupedPipeOperations(PipeOperationsForCommand("peer list"))
	want := make([]string, 0, len(grouped))
	for _, operation := range grouped {
		want = append(want, operation.Name)
	}
	// The completer reads PipeOperationsForCommand itself, so the comparison
	// alone would pass if both answered nothing. Pin the list independently:
	// `peer list` declares no shape and no address field, so the row and the
	// output operators apply and the address operators do not, as
	// PipeOperations(Declared{}) answers in pipe_operations_test.go.
	if len(want) == 0 {
		t.Fatal("PipeOperationsForCommand(\"peer list\") answered no operation")
	}
	for _, name := range []string{"match", "table"} {
		if !slices.Contains(want, name) {
			t.Errorf("the pipe operations of peer list %v lack %q", want, name)
		}
	}
	for _, name := range []string{"resolve", "origin"} {
		if slices.Contains(want, name) {
			t.Errorf("the pipe operations of peer list %v hold %q, which needs a declared address field", want, name)
		}
	}
	if got := suggestionTexts(comps); !slices.Equal(got, want) {
		t.Fatalf("pipe completions = %v, want the command's pipe operations in 4-group order %v", got, want)
	}
	groupRank := map[string]int{"view": 1, "filter": 2, "shape": 3, "format": 4}
	prevRank := 0
	for _, c := range comps {
		if c.Type != "pipe" {
			t.Errorf("pipe completion %q should have type 'pipe', got %q", c.Text, c.Type)
		}
		rank := groupRank[c.Group]
		if rank == 0 {
			t.Errorf("pipe completion %q has unknown group %q", c.Text, c.Group)
		}
		if rank < prevRank {
			t.Errorf("pipe completion %q group %q appeared after higher group rank %d", c.Text, c.Group, prevRank)
		}
		prevRank = rank
	}
}

// VALIDATES: the pipe stage being typed is cut by the chain grammar, so a bar
// inside a quoted value does not start a new stage.
// PREVENTS: `| match "x|t` completing `table` and `text` as though the operator
// had typed `| t`, which a cut at the last bar in the text answered.
//
// Method: the same line with the bar outside the quotes is the control: there
// `t` IS a new stage, and the operations starting with it are offered.
func TestCompletionStageKeepsQuotedBar(t *testing.T) {
	cc := NewTreeCompleter(testCommandTree())

	control := suggestionTexts(cc.Complete(`peer list | match "x" | t`))
	if !slices.Contains(control, "table") {
		t.Fatalf("control: a bar outside quotes starts a stage, completions = %v, want table among them", control)
	}

	for _, comp := range cc.Complete(`peer list | match "x|t`) {
		if comp.Type == SuggestionPipe {
			t.Errorf("a quoted bar started a stage: offered pipe operation %q", comp.Text)
		}
	}
	if ghost := cc.GhostText(`peer list | match "x|t`); ghost == "able" || ghost == "ext" {
		t.Errorf("ghost text %q completes an operation from inside a quoted value", ghost)
	}
}

// VALIDATES: registered pipe filters are added to completions.
// PREVENTS: filters being hardcoded into global pipe completion.
func TestCommandModePipeCompletion_WithFilters(t *testing.T) {
	ResetPipeFiltersForTest()
	t.Cleanup(ResetPipeFiltersForTest)
	RegisterPipeFilters([]string{"rib show"}, PipeFilter{Name: "source", Description: "Select source"})

	cc := NewTreeCompleter(testCommandTree())
	comps := cc.Complete("rib show | sou")
	if len(comps) != 1 {
		t.Fatalf("expected 1 command pipe completion, got %d: %v", len(comps), comps)
	}
	if comps[0].Text != "source" {
		t.Fatalf("completion = %q, want source", comps[0].Text)
	}
}

// VALIDATES: pipe filters are scoped to their registered command.
// PREVENTS: one command's filters leaking into every completion.
func TestCommandModePipeCompletion_NoFilters(t *testing.T) {
	ResetPipeFiltersForTest()
	t.Cleanup(ResetPipeFiltersForTest)
	RegisterPipeFilters([]string{"rib show"}, PipeFilter{Name: "source", Description: "Select source"})

	cc := NewTreeCompleter(testCommandTree())
	comps := cc.Complete("peer list | sou")
	if len(comps) != 0 {
		t.Fatalf("expected no source completion for peer list, got %v", comps)
	}
}

// VALIDATES: partial pipe operator input filters correctly.
// PREVENTS: wrong pipe operators shown for partial input.
func TestCommandModePipePartialCompletion(t *testing.T) {
	cc := NewTreeCompleter(testCommandTree())

	comps := cc.Complete("peer list | ma")
	if len(comps) != 1 {
		t.Fatalf("expected 1 pipe completion for 'ma', got %d", len(comps))
	}
	if comps[0].Text != "match" {
		t.Errorf("expected 'match', got %q", comps[0].Text)
	}
}

// VALIDATES: json pipe operator offers compact/pretty sub-arguments.
// PREVENTS: "json <tab>" duplicating to "json json" instead of showing sub-args.
func TestCommandModePipeJsonSubArgs(t *testing.T) {
	cc := NewTreeCompleter(testCommandTree())

	// "json " (with space) should offer sub-arguments, not repeat "json".
	comps := cc.Complete("peer list | json ")
	if len(comps) != 2 {
		t.Fatalf("expected 2 json sub-arg completions, got %d: %v", len(comps), comps)
	}
	want := map[string]bool{"compact": true, "pretty": true}
	for _, c := range comps {
		if !want[c.Text] {
			t.Errorf("unexpected json sub-arg %q", c.Text)
		}
		if c.Type != "pipe" {
			t.Errorf("sub-arg %q should have type 'pipe', got %q", c.Text, c.Type)
		}
	}

	// "json c" should filter to "compact" only.
	comps = cc.Complete("peer list | json c")
	if len(comps) != 1 || comps[0].Text != "compact" {
		t.Errorf("expected [compact], got %v", comps)
	}

	// "count " (no sub-args) should return nothing.
	comps = cc.Complete("peer list | count ")
	if len(comps) != 0 {
		t.Errorf("expected 0 completions after 'count ', got %d", len(comps))
	}
}

// VALIDATES: AC-2,AC-3 — ValueHints returned by matchChildren alongside static children.
// PREVENTS: value completions missing from nodes that have both children and value hints.
func TestValueHintsIncludedInMatchChildren(t *testing.T) {
	tree := &Node{
		Children: map[string]*Node{
			"rib": {
				Name:      "rib",
				ShortHelp: "RIB operations",
				Children: map[string]*Node{
					"show": {Name: "show", ShortHelp: "Show RIB entries"},
				},
				ValueHints: func() []Suggestion {
					return []Suggestion{
						{Text: "ipv4/unicast", Description: "IPv4 unicast family", Type: "value"},
						{Text: "ipv6/unicast", Description: "IPv6 unicast family", Type: "value"},
					}
				},
			},
		},
	}

	cc := NewTreeCompleter(tree)
	comps := cc.Complete("rib ")

	// Should include static child "show" plus 2 value hints = 3 total.
	if len(comps) != 3 {
		t.Fatalf("expected 3 completions (1 child + 2 value hints), got %d: %v", len(comps), comps)
	}

	// Check types: "show" is command, families are value.
	typeMap := make(map[string]string)
	for _, c := range comps {
		typeMap[c.Text] = c.Type
	}
	if typeMap["show"] != "command" {
		t.Errorf("show should have type 'command', got %q", typeMap["show"])
	}
	if typeMap["ipv4/unicast"] != "value" {
		t.Errorf("ipv4/unicast should have type 'value', got %q", typeMap["ipv4/unicast"])
	}
	if typeMap["ipv6/unicast"] != "value" {
		t.Errorf("ipv6/unicast should have type 'value', got %q", typeMap["ipv6/unicast"])
	}
}

// VALIDATES: AC-2,AC-3 — ValueHint prefix filtering works.
// PREVENTS: value hints ignoring the partial word typed by the user.
func TestValueHintsPrefixFiltered(t *testing.T) {
	tree := &Node{
		Children: map[string]*Node{
			"rib": {
				Name: "rib",
				ValueHints: func() []Suggestion {
					return []Suggestion{
						{Text: "ipv4/unicast", Description: "IPv4 unicast", Type: "value"},
						{Text: "ipv6/unicast", Description: "IPv6 unicast", Type: "value"},
					}
				},
			},
		},
	}

	cc := NewTreeCompleter(tree)

	// "rib ipv4" should filter to ipv4/unicast only.
	comps := cc.Complete("rib ipv4")
	if len(comps) != 1 {
		t.Fatalf("expected 1 completion for prefix 'ipv4', got %d: %v", len(comps), comps)
	}
	if comps[0].Text != "ipv4/unicast" {
		t.Errorf("expected 'ipv4/unicast', got %q", comps[0].Text)
	}
}

// VALIDATES: AC-10 — Node without ValueHints behaves exactly as before.
// PREVENTS: regression in existing completion behavior.
func TestNodeWithoutValueHintsUnchanged(t *testing.T) {
	cc := NewTreeCompleter(testCommandTree())

	// Existing behavior: "peer " shows list, show.
	comps := cc.Complete("peer ")
	if len(comps) != 2 {
		t.Fatalf("expected 2 completions, got %d", len(comps))
	}
	want := []string{"list", "show"}
	for i, w := range want {
		if comps[i].Text != w {
			t.Errorf("completion[%d] = %q, want %q", i, comps[i].Text, w)
		}
	}
}

// VALIDATES: DynamicChildren and ValueHints combine correctly on the same node.
// PREVENTS: one callback shadowing the other when both are set.
func TestDynamicChildrenAndValueHintsCombined(t *testing.T) {
	tree := &Node{
		Children: map[string]*Node{
			"peer": {
				Name: "peer",
				Children: map[string]*Node{
					"list": {Name: "list", ShortHelp: "List peers"},
				},
				DynamicChildren: func() []Suggestion {
					return []Suggestion{
						{Text: "10.0.0.1", Description: "peer ip", Type: "selector"},
					}
				},
				ValueHints: func() []Suggestion {
					return []Suggestion{
						{Text: "ipv4/unicast", Description: "family", Type: "value"},
					}
				},
			},
		},
	}

	cc := NewTreeCompleter(tree)
	comps := cc.Complete("peer ")

	// Should include: list (child) + 10.0.0.1 (dynamic) + ipv4/unicast (value) = 3.
	if len(comps) != 3 {
		t.Fatalf("expected 3 completions (child + dynamic + value), got %d: %v", len(comps), comps)
	}

	types := make(map[string]string)
	for _, c := range comps {
		types[c.Text] = c.Type
	}
	if types["list"] != "command" {
		t.Errorf("list Type = %q, want 'command'", types["list"])
	}
	if types["10.0.0.1"] != "selector" {
		t.Errorf("10.0.0.1 Type = %q, want 'selector'", types["10.0.0.1"])
	}
	if types["ipv4/unicast"] != "value" {
		t.Errorf("ipv4/unicast Type = %q, want 'value'", types["ipv4/unicast"])
	}
}

// VALIDATES: AC-6 — node with Backend ["kernel"] excluded when active is "vpp".
// PREVENTS: backend-specific commands shown for wrong backend.
func TestCommandCompleterBackendFilter(t *testing.T) {
	tree := &Node{
		Children: map[string]*Node{
			"vpp": {
				Name:      "vpp",
				ShortHelp: "VPP operations",
				Backend:   []string{"vpp"},
			},
			"general": {
				Name:      "general",
				ShortHelp: "General operations",
			},
			"kernel-only": {
				Name:      "kernel-only",
				ShortHelp: "Kernel operations",
				Backend:   []string{"kernel"},
			},
		},
	}

	cc := NewTreeCompleter(tree)
	cc.SetActiveBackends(map[string]string{"interface": "kernel"})

	comps := cc.Complete("")
	names := make([]string, len(comps))
	for i, c := range comps {
		names[i] = c.Text
	}

	if len(comps) != 2 {
		t.Fatalf("expected 2 completions (general + kernel-only), got %d: %v", len(comps), names)
	}
	// Sorted: general, kernel-only
	want := []string{"general", "kernel-only"}
	for i, w := range want {
		if comps[i].Text != w {
			t.Errorf("completion[%d] = %q, want %q", i, comps[i].Text, w)
		}
	}
}

// VALIDATES: AC-7 — node with nil Backend always shown.
// PREVENTS: unrestricted nodes filtered out.
func TestCommandCompleterBackendUnrestricted(t *testing.T) {
	tree := &Node{
		Children: map[string]*Node{
			"peer": {
				Name:      "peer",
				ShortHelp: "Peer operations",
			},
		},
	}

	cc := NewTreeCompleter(tree)
	cc.SetActiveBackends(map[string]string{"interface": "vpp"})

	comps := cc.Complete("")
	if len(comps) != 1 || comps[0].Text != "peer" {
		t.Errorf("expected [peer], got %v", comps)
	}
}

// VALIDATES: GhostText works with ValueHints suggestions.
// PREVENTS: inline preview ignoring value hint completions.
func TestGhostTextWithValueHints(t *testing.T) {
	tree := &Node{
		Children: map[string]*Node{
			"rib": {
				Name: "rib",
				ValueHints: func() []Suggestion {
					return []Suggestion{
						{Text: "ipv4/unicast", Type: "value"},
						{Text: "ipv6/unicast", Type: "value"},
					}
				},
			},
		},
	}

	cc := NewTreeCompleter(tree)

	// "rib ipv4" should ghost-complete to "/unicast".
	ghost := cc.GhostText("rib ipv4")
	if ghost != "/unicast" {
		t.Errorf("GhostText('rib ipv4') = %q, want '/unicast'", ghost)
	}

	// "rib ipv" should ghost-complete common prefix "/".
	// Both ipv4/unicast and ipv6/unicast share prefix "ipv" -> next differs at index 3.
	ghost = cc.GhostText("rib ipv")
	if ghost != "" {
		// Common prefix of "ipv4/unicast" and "ipv6/unicast" after "ipv" is empty
		// because the next chars differ ('4' vs '6').
		t.Errorf("GhostText('rib ipv') = %q, want '' (ambiguous)", ghost)
	}
}

// TestCompleterArgDefsEnumSuggestions verifies that enum values from ArgDefs
// appear as value suggestions in the completer output.
//
// VALIDATES: AC-5 -- enum values from ArgDefs appear as suggestions.
func TestCompleterArgDefsEnumSuggestions(t *testing.T) {
	root := &Node{
		Children: map[string]*Node{
			"show": {
				Name: "show",
				Children: map[string]*Node{
					"goroutines": {
						Name:       "goroutines",
						WireMethod: "ze-cmd:show-system-goroutines",
						ArgDefs: []ArgDef{
							mustArgDef(NewEnumArg("mode", []string{"blocked", "full", "summary"}, ArgOptions{})),
						},
					},
				},
			},
		},
	}

	cc := NewTreeCompleter(root)
	completions := cc.Complete("show goroutines ")

	texts := make(map[string]bool)
	for _, s := range completions {
		texts[s.Text] = true
	}
	for _, want := range []string{"blocked", "full", "summary"} {
		if !texts[want] {
			t.Errorf("missing enum suggestion %q", want)
		}
	}
}

// TestCompleterArgDefsKeywordSuggestions verifies that keyword arg names from
// ArgDefs appear as suggestions.
//
// VALIDATES: AC-6 -- leaf names appear as keyword suggestions.
func TestCompleterArgDefsKeywordSuggestions(t *testing.T) {
	root := &Node{
		Children: map[string]*Node{
			"show": {
				Name: "show",
				Children: map[string]*Node{
					"audit": {
						Name:       "audit",
						WireMethod: "ze-cmd:show-audit",
						ArgDefs: []ArgDef{
							mustArgDef(NewStringArg("action", nil, nil, ArgOptions{})),
							mustArgDef(NewUintArg("count", 32, nil, ArgOptions{})),
						},
					},
				},
			},
		},
	}

	cc := NewTreeCompleter(root)
	completions := cc.Complete("show audit ")

	texts := make(map[string]bool)
	for _, s := range completions {
		texts[s.Text] = true
	}
	for _, want := range []string{"action", "count"} {
		if !texts[want] {
			t.Errorf("missing keyword suggestion %q", want)
		}
	}
}

// TestCompleterArgDefsPrefixFilter verifies that ArgDef suggestions are prefix-filtered.
func TestCompleterArgDefsPrefixFilter(t *testing.T) {
	root := &Node{
		Children: map[string]*Node{
			"show": {
				Name: "show",
				Children: map[string]*Node{
					"goroutines": {
						Name:       "goroutines",
						WireMethod: "ze-cmd:show-system-goroutines",
						ArgDefs: []ArgDef{
							mustArgDef(NewEnumArg("mode", []string{"blocked", "full", "summary"}, ArgOptions{})),
						},
					},
				},
			},
		},
	}

	cc := NewTreeCompleter(root)
	completions := cc.Complete("show goroutines b")

	if len(completions) != 1 {
		t.Fatalf("expected 1 completion for prefix 'b', got %d", len(completions))
	}
	if completions[0].Text != "blocked" {
		t.Errorf("expected 'blocked', got %q", completions[0].Text)
	}
}

// TestCompleterArgDefsDedup verifies that overlapping ValueHints and ArgDefs
// do not produce duplicate suggestions.
//
// VALIDATES: Review fix -- deduplication of ValueHints and ArgDefs.
func TestCompleterArgDefsDedup(t *testing.T) {
	root := &Node{
		Children: map[string]*Node{
			"test": {
				Name:       "test",
				WireMethod: "ze-test:cmd",
				ValueHints: func() []Suggestion {
					return []Suggestion{
						{Text: "max", Type: "value"},
					}
				},
				ArgDefs: []ArgDef{
					mustArgDef(NewUnionArg("limit", []ArgDef{mustArgDef(NewEnumArg("limit", []string{"max"}, ArgOptions{}))}, ArgOptions{})),
				},
			},
		},
	}

	cc := NewTreeCompleter(root)
	completions := cc.Complete("test ")

	count := 0
	for _, s := range completions {
		if s.Text == "max" {
			count++
		}
	}
	if count != 1 {
		t.Errorf("expected 'max' once, got %d times", count)
	}
}

// columnCompleterTree is the smallest tree that resolves `show test peers` to a
// command, which is what carries the declared column order into completion.
func columnCompleterTree() *Node {
	return &Node{
		Children: map[string]*Node{
			"show": {Name: "show", Children: map[string]*Node{
				"test": {Name: "test", Children: map[string]*Node{
					"peers": {Name: "peers"},
				}},
			}},
		},
	}
}

// suggestionTexts returns the text of each suggestion, in order.
func suggestionTexts(items []Suggestion) []string {
	texts := make([]string, len(items))
	for i, item := range items {
		texts[i] = item.Text
	}
	return texts
}

// VALIDATES: the field names after `| select` come from the column registry
// (AC-8, first field).
// PREVENTS: an operator having to read the docs to learn what a command's
// answer carries. The registry is the only in-process list of those names.
func TestCompleteDisplayFieldsFromRegistry(t *testing.T) {
	ResetColumnsForTest()
	t.Cleanup(ResetColumnsForTest)
	RegisterColumns([]string{"show test peers"}, ColumnOrder{"address", "state", "uptime"})

	cc := NewTreeCompleter(columnCompleterTree())
	got := suggestionTexts(cc.Complete("show test peers | select "))
	want := []string{"address", "state", "uptime"}
	if !slices.Equal(got, want) {
		t.Errorf("completions = %v, want the declared names %v", got, want)
	}

	if got := suggestionTexts(cc.Complete("show test peers | select st")); !slices.Equal(got, []string{"state"}) {
		t.Errorf("completions = %v, want [state]", got)
	}

	// A command that declared no order offers no field names.
	ResetColumnsForTest()
	if got := cc.Complete("show test peers | select "); len(got) != 0 {
		t.Errorf("a command that declared no order offered %v", suggestionTexts(got))
	}
}

// VALIDATES: a second field name completes as well as the first, because the
// match is on the LAST token typed (AC-8, A-2).
// PREVENTS: completePipe matching the whole tail after the operator name, which
// answers nothing once more than one field is typed.
func TestCompleteDisplayFieldsAfterFirst(t *testing.T) {
	ResetColumnsForTest()
	t.Cleanup(ResetColumnsForTest)
	RegisterColumns([]string{"show test peers"}, ColumnOrder{"address", "state", "uptime"})

	cc := NewTreeCompleter(columnCompleterTree())

	got := suggestionTexts(cc.Complete("show test peers | select address "))
	if want := []string{"state", "uptime"}; !slices.Equal(got, want) {
		t.Errorf("completions = %v, want the remaining names %v", got, want)
	}
	if got := suggestionTexts(cc.Complete("show test peers | select address st")); !slices.Equal(got, []string{"state"}) {
		t.Errorf("completions = %v, want [state]", got)
	}
	if got := suggestionTexts(cc.Complete("show test peers | select address state up")); !slices.Equal(got, []string{"uptime"}) {
		t.Errorf("completions = %v, want [uptime]", got)
	}
}

// VALIDATES: a field already typed is not offered again (AC-8).
// PREVENTS: `| select address address`, which selects one column twice and
// hides the names the operator has not used yet.
func TestCompleteDisplaySkipsTypedFields(t *testing.T) {
	ResetColumnsForTest()
	t.Cleanup(ResetColumnsForTest)
	RegisterColumns([]string{"show test peers"}, ColumnOrder{"address", "state", "uptime"})

	cc := NewTreeCompleter(columnCompleterTree())
	if got := suggestionTexts(cc.Complete("show test peers | select address state ")); !slices.Equal(got, []string{"uptime"}) {
		t.Errorf("completions = %v, want [uptime]", got)
	}
	if got := suggestionTexts(cc.Complete("show test peers | select address a")); len(got) != 0 {
		t.Errorf("a name already typed was offered again: %v", got)
	}
}

// VALIDATES: `| fill` offers its keywords and never a field name (AC-8).
// PREVENTS: the two argument sets being mixed, which is the failure the split
// into two operators exists to remove: a token cannot be a field name in one
// position and a keyword in another.
func TestCompleteFillOffersKeywordsOnly(t *testing.T) {
	ResetColumnsForTest()
	t.Cleanup(ResetColumnsForTest)
	RegisterColumns([]string{"show test peers"}, ColumnOrder{"address", "state", "uptime"})

	cc := NewTreeCompleter(columnCompleterTree())
	got := suggestionTexts(cc.Complete("show test peers | fill "))
	want := []string{"alpha", "reverse"}
	if !slices.Equal(got, want) {
		t.Errorf("completions = %v, want %v", got, want)
	}

	if got := suggestionTexts(cc.Complete("show test peers | fill al")); !slices.Equal(got, []string{"alpha"}) {
		t.Errorf("completions = %v, want [alpha]", got)
	}
	if got := suggestionTexts(cc.Complete("show test peers | fill alpha re")); !slices.Equal(got, []string{"reverse"}) {
		t.Errorf("completions = %v, want [reverse]: the match is on the last token", got)
	}
	if got := suggestionTexts(cc.Complete("show test peers | fill add")); len(got) != 0 {
		t.Errorf("| fill offered a field name: %v", got)
	}
}

// VALIDATES: an alias completes in the pipe position, beside the operators and
// the command's own filters.
// PREVENTS: a name an operator can type but never discover. An alias exists to
// save the operator the fields it stands for, which they must be offered first.
func TestCommandModePipeCompletion_WithAliases(t *testing.T) {
	resetAliasTables(t)

	RegisterAliases([]string{"peer list"}, Alias{Name: "peers", Description: "The peer rows", Expansion: "select state"})

	cc := NewTreeCompleter(testCommandTree())

	comps := cc.Complete("peer list | pe")
	if len(comps) != 1 {
		t.Fatalf("completions = %v, want the one alias", comps)
	}
	if comps[0].Text != "peers" || comps[0].Type != "pipe" {
		t.Errorf("completion = %+v, want the peers alias typed pipe", comps[0])
	}
	if comps[0].Description != "The peer rows" {
		t.Errorf("description = %q, want the one the registration carries", comps[0].Description)
	}

	// The alias is scoped to its command path, like a filter.
	if other := cc.Complete("rib show | pe"); len(other) != 0 {
		t.Errorf("the alias leaked to another command: %v", other)
	}

	// An alias takes no argument, so nothing follows its name.
	if args := cc.Complete("peer list | peers "); len(args) != 0 {
		t.Errorf("an alias offered an argument: %v", args)
	}
}

// TestCompletionMatchesPipeOperations proves AC-20: `|` then Tab offers exactly
// the command's pipe-operations list, names and descriptions, an override's
// own description included, and none of the generics the command's declared
// shape refuses.
//
// Method: one command declares a document shape, an override of count, an own
// operation and an alias; its completion is compared with the list entry by
// entry.
func TestCompletionMatchesPipeOperations(t *testing.T) {
	const path = "show completion rib"
	resetAliasTables(t)
	ResetPipeFiltersForTest()
	t.Cleanup(ResetPipeFiltersForTest)
	t.Cleanup(ResetShapesForTest)
	RegisterShape([]string{path}, ShapeDoc)
	RegisterPipeFilters([]string{path},
		PipeFilter{Name: "count", Description: "Count matching routes", Argument: ArgNone},
		PipeFilter{Name: "histogram", Description: "Routes per prefix length", Argument: ArgText})
	RegisterAliases([]string{path}, Alias{Name: "brief", Description: "The short view", Expansion: "select state"})

	offered := NewTreeCompleter(nil).Complete(path + " | ")
	list := expectedGroupedPipeOperations(PipeOperationsForCommand(path))
	if len(offered) != len(list) {
		t.Fatalf("completion offers %v, want the %d pipe operations %+v", suggestionTexts(offered), len(list), list)
	}
	for i, operation := range list {
		wantGroup := pipeCompletionGroupForEntry(operation).String()
		if offered[i].Text != operation.Name || offered[i].Description != operation.Description || offered[i].Group != wantGroup {
			t.Errorf("completion %d = %+v, want %s (%s, group %s)", i, offered[i], operation.Name, operation.Description, wantGroup)
		}
	}
	got := suggestionTexts(offered)
	for _, refused := range []string{"match", "first", "select"} {
		if slices.Contains(got, refused) {
			t.Errorf("completion offers %s, which a document refuses", refused)
		}
	}
	for _, s := range offered {
		if s.Text == "count" && s.Description != "Count matching routes" {
			t.Errorf("count offered as %q, want the override's own description", s.Description)
		}
	}
}

// VALIDATES: a `ze:modifier "choice"` child offers the WORDS the operator
// types, never the container's own name.
// PREVENTS: `show policy chain peer <selector> direction`, which
// handleShowPolicyChain (internal/component/bgp/plugins/cmd/policy/handler.go)
// rejects with "invalid direction". A choice container names the choice for a
// machine reader; the words its leaf declares are the tokens.
func TestChoiceGroupCompletesItsWordsNotItsName(t *testing.T) {
	root := &Node{
		Name: "root",
		Children: map[string]*Node{
			"chain": {
				Name:       "chain",
				WireMethod: "ze-bgp:show-policy-chain",
				Children: map[string]*Node{
					"direction": {
						Name:     "direction",
						Modifier: ModifierChoice,
						ArgDefs:  []ArgDef{mustArgDef(NewEnumArg("direction", []string{"import", "export"}, ArgOptions{}))},
					},
					"detail": {Name: "detail", WireMethod: "ze-show:policy-chain-detail"},
				},
			},
		},
	}
	got := make(map[string]string, 4)
	for _, s := range NewTreeCompleter(root).Complete("chain ") {
		got[s.Text] = s.Type
	}
	if _, ok := got["direction"]; ok {
		t.Errorf("completion offered the container name: %v", got)
	}
	for _, word := range []string{"import", "export"} {
		if got[word] != SuggestionValue {
			t.Errorf("completion does not offer %q as a value: %v", word, got)
		}
	}
	if got["detail"] != SuggestionCommand {
		t.Errorf("completion dropped the real subcommand: %v", got)
	}
}

// VALIDATES: a completion candidate carries the node's declared SUMMARY and
// never its long help, on both the static-child path and the choice-group path.
// PREVENTS: the whole authored text reaching a one-line candidate, which is
// what shipped while one description carried both halves.
func TestCompleterSuggestsSummaryNotWholeDescription(t *testing.T) {
	const (
		summary     = "Show the BGP RIB."
		explanation = "The RIB answers per family.\nAdd a prefix to narrow it."
	)
	tree := &Node{
		Children: map[string]*Node{
			"rib": {Name: "rib", ShortHelp: summary, Description: explanation},
			"family": {
				Name:        "family",
				ShortHelp:   "Pick the address family.",
				Description: "The families are the ones this session negotiated.",
				Modifier:    ModifierChoice,
				ArgDefs:     []ArgDef{mustArgDef(NewEnumArg("family", []string{"ipv4"}, ArgOptions{}))},
			},
		},
	}

	got := NewTreeCompleter(tree).Complete("")
	if len(got) == 0 {
		t.Fatal("the completer offered nothing")
	}
	for _, s := range got {
		if s.Description == "" {
			t.Errorf("candidate %q carries no summary", s.Text)
		}
		if strings.Contains(s.Description, "\n") {
			t.Errorf("candidate %q carries a newline in its summary: %q", s.Text, s.Description)
		}
		if strings.Contains(s.Description, "answers per family") ||
			strings.Contains(s.Description, "this session negotiated") {
			t.Errorf("candidate %q carries the long help: %q", s.Text, s.Description)
		}
	}

	for _, want := range []struct{ text, desc string }{
		{"rib", summary},
		{"ipv4", "Pick the address family."},
	} {
		found := false
		for _, s := range got {
			if s.Text == want.text {
				found = true
				if s.Description != want.desc {
					t.Errorf("candidate %q has summary %q, want %q", want.text, s.Description, want.desc)
				}
			}
		}
		if !found {
			t.Errorf("the completer never offered %q", want.text)
		}
	}
}

// VALIDATES: a `ze:modifier "one-of"` child offers its MEMBERS' keywords, never
// the container's own name, and leaves every other child of the command where
// it was.
// PREVENTS: R-4. `announce flowspec destination 1.1.1.1/32 action`, which
// splitFlowspecArgs (internal/component/bgp/plugins/cmd/announce/announce.go)
// reads as a match component and no codec accepts. The wrapper names the
// alternation for a machine reader; its members are the tokens.
func TestCompletionOffersTheActionsNotTheWrapper(t *testing.T) {
	root := &Node{
		Name: "root",
		Children: map[string]*Node{
			"flowspec": {
				Name:       "flowspec",
				WireMethod: "ze-bgp:announce-flowspec",
				Children: map[string]*Node{
					"action": {
						Name:     "action",
						Modifier: ModifierOneOf,
						Children: map[string]*Node{
							"community":  {Name: "community", Modifier: ModifierOnce},
							"rate-limit": {Name: "rate-limit", Modifier: ModifierOnce},
							"discard":    {Name: "discard", Modifier: ModifierOnce},
						},
					},
					"tag":         {Name: "tag", Modifier: ModifierOnce},
					"destination": {Name: "destination", Modifier: ModifierRepeat},
				},
			},
		},
	}
	completer := NewTreeCompleter(root)

	got := make(map[string]string, 8)
	for _, s := range completer.Complete("flowspec ") {
		got[s.Text] = s.Type
	}
	if _, ok := got["action"]; ok {
		t.Errorf("completion offered the wrapper name: %v", got)
	}
	for _, member := range []string{"community", "rate-limit", "discard"} {
		if got[member] != SuggestionCommand {
			t.Errorf("completion does not offer the action %q: %v", member, got)
		}
	}
	for _, sibling := range []string{"tag", "destination"} {
		if got[sibling] != SuggestionCommand {
			t.Errorf("completion dropped the sibling group %q: %v", sibling, got)
		}
	}

	// A prefix selects among the members, and still never names the wrapper.
	prefixed := make(map[string]struct{}, 2)
	for _, s := range completer.Complete("flowspec disc") {
		prefixed[s.Text] = struct{}{}
	}
	if _, ok := prefixed["discard"]; !ok {
		t.Errorf("a member prefix offers nothing: %v", prefixed)
	}
	if len(prefixed) != 1 {
		t.Errorf("a member prefix offered more than the one member: %v", prefixed)
	}
}

// TestCompleterSkipsKeywordRepeatingPathWord checks that a leaf named like the
// command's last path word is not offered as a keyword after that word.
//
// VALIDATES: `show vpn ipsec peer name <Tab>` offers no second `name`, because
// the dispatcher already binds the word after the path word to that leaf.
// PREVENTS: Tab building `peer name name`, which runs with the keyword as the
// peer name and answers "peer not found: name".
func TestCompleterSkipsKeywordRepeatingPathWord(t *testing.T) {
	root := &Node{
		Children: map[string]*Node{
			"peer": {
				Name: "peer",
				Children: map[string]*Node{
					"name": {
						Name:       "name",
						WireMethod: "ze-test:show-peer",
						ArgDefs: []ArgDef{
							mustArgDef(NewStringArg("name", nil, nil, ArgOptions{Mandatory: true})),
							mustArgDef(NewStringArg("detail", nil, nil, ArgOptions{})),
						},
					},
				},
			},
		},
	}

	completions := NewTreeCompleter(root).Complete("peer name ")

	texts := make(map[string]bool, len(completions))
	for _, s := range completions {
		texts[s.Text] = true
	}
	if texts["name"] {
		t.Errorf("Complete(%q) offered the keyword %q a second time: %+v", "peer name ", "name", completions)
	}
	if !texts["detail"] {
		t.Errorf("Complete(%q) lost the unrelated keyword %q: %+v", "peer name ", "detail", completions)
	}
}

// TestCompletionOffersLimitKeysAfterLimit proves `completePipeForCommand`
// offers `limit` and `extensive`, and `completePipeArg` completes each
// command's registered `PipeFilter.Keys` after `| limit ` (respecting typed
// prefixes) without hardcoding command names and without re-offering keys in
// the value position after `<key> `.
//
// VALIDATES: spec-fixit-selector-narrows-through-a-pipe AC-7, A-5.
// PREVENTS: missing Tab key discovery after `| limit `, cross-command key
// leakage, or repeating key names in the `<val>` position.
func TestCompletionOffersLimitKeysAfterLimit(t *testing.T) {
	ResetPipeFiltersForTest()
	t.Cleanup(ResetPipeFiltersForTest)

	const (
		peerPath  = "show bgp peer"
		ifacePath = "show interface"
	)
	RegisterPipeFilters([]string{peerPath},
		PipeFilter{Name: "limit", Description: "Narrow peers by name, remote IP address, remote AS or address family", Argument: ArgText, Keys: []string{"name", "ip", "asn", "family"}},
		PipeFilter{Name: "extensive", Description: "Include full peer detail", Argument: ArgNone},
	)
	RegisterPipeFilters([]string{ifacePath},
		PipeFilter{Name: "limit", Description: "Narrow interfaces by key", Argument: ArgText, Keys: []string{"name", "type"}},
		PipeFilter{Name: "extensive", Description: "Include full interface detail", Argument: ArgNone},
	)

	cc := NewTreeCompleter(nil)

	pipeOps := suggestionTexts(cc.Complete(peerPath + " | "))
	for _, want := range []string{"limit", "extensive"} {
		if !slices.Contains(pipeOps, want) {
			t.Errorf("Complete(%q) = %v, want %q offered", peerPath+" | ", pipeOps, want)
		}
	}

	peerKeys := cc.Complete(peerPath + " | limit ")
	if got := suggestionTexts(peerKeys); !slices.Equal(got, []string{"name", "ip", "asn", "family"}) {
		t.Errorf("Complete(%q) = %v, want [name ip asn family]", peerPath+" | limit ", got)
	}
	for _, key := range peerKeys {
		if key.Type != SuggestionValue {
			t.Errorf("key %q suggestion type = %q, want %q", key.Text, key.Type, SuggestionValue)
		}
	}

	ifaceKeys := suggestionTexts(cc.Complete(ifacePath + " | limit "))
	if !slices.Equal(ifaceKeys, []string{"name", "type"}) {
		t.Errorf("Complete(%q) = %v, want [name type]", ifacePath+" | limit ", ifaceKeys)
	}

	if got := suggestionTexts(cc.Complete(ifacePath + " | limit n")); !slices.Equal(got, []string{"name"}) {
		t.Errorf("Complete(%q) = %v, want [name]", ifacePath+" | limit n", got)
	}
	if got := suggestionTexts(cc.Complete(ifacePath + " | limit t")); !slices.Equal(got, []string{"type"}) {
		t.Errorf("Complete(%q) = %v, want [type]", ifacePath+" | limit t", got)
	}
	if got := cc.Complete(ifacePath + " | limit z"); len(got) != 0 {
		t.Errorf("Complete(%q) = %v, want empty", ifacePath+" | limit z", got)
	}
	if ghost := cc.GhostText(ifacePath + " | limit n"); ghost != "ame" {
		t.Errorf("GhostText(%q) = %q, want %q", ifacePath+" | limit n", ghost, "ame")
	}

	// Once a key is complete, the cursor is in the <val> position and keys MUST
	// NOT be offered again.
	for _, valuePos := range []string{
		peerPath + " | limit name ",
		peerPath + " | limit ip ",
		peerPath + " | limit family ",
		ifacePath + " | limit name ",
		ifacePath + " | limit name t",
		peerPath + " | extensive ",
	} {
		if got := cc.Complete(valuePos); len(got) != 0 {
			t.Errorf("Complete(%q) = %v, want empty in value/argless position", valuePos, got)
		}
	}
}
