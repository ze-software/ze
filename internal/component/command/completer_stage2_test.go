package command

import (
	"slices"
	"testing"
)

func emptyStage2CompletionRegistries(t *testing.T) {
	t.Helper()
	t.Cleanup(EmptyPipeFiltersForTest())
	t.Cleanup(EmptyAliasesForTest())
	t.Cleanup(columnRegistry.emptyForTest())
	t.Cleanup(shapeRegistry.emptyForTest())
	t.Cleanup(addressFieldRegistry.emptyForTest())
}

// VALIDATES: spec-cli-pipe-column-modifiers AC-7 — Tab suggestions after `|`
// are ordered into four functional groups (view -> filter -> shape -> format),
// sorted alphabetically within each group, and carry the group name on
// Suggestion.Group.
// PREVENTS: flat or catalog-order pipe menus hiding command views and filters
// below formatting operators, or dropping Group metadata.
func TestGroupedPipeCompletionOrderAndGroups(t *testing.T) {
	emptyStage2CompletionRegistries(t)

	const cmdPath = "show stage2 bgp"
	RegisterShape([]string{cmdPath}, ShapeTab)
	RegisterAddressFields([]string{cmdPath}, "address")
	RegisterPipeFilters([]string{cmdPath},
		PipeFilter{Name: "capabilities", Description: "Show peer capabilities", Argument: ArgNone},
		PipeFilter{Name: "statistics", Description: "Show peer statistics", Argument: ArgNone},
		PipeFilter{Name: "summary", Description: "Compact BGP summary", Argument: ArgNone},
		PipeFilter{Name: "count", Description: "Count matching peers", Argument: ArgNone},
		PipeFilter{Name: "limit", Description: "Narrow peers by selector", Argument: ArgText, Keys: []string{"peer"}},
	)
	RegisterAliases([]string{cmdPath},
		Alias{Name: "peers", Description: "Show peer table", Expansion: "select peers"},
	)

	cc := NewTreeCompleter(nil)
	got := cc.Complete(cmdPath + " | ")
	if len(got) == 0 {
		t.Fatal("Complete returned no pipe suggestions")
	}

	// Partition received suggestions by group and verify strict non-decreasing
	// group order: view -> filter -> shape -> format.
	wantGroupOrder := []string{
		PipeGroupView.String(),
		PipeGroupFilter.String(),
		PipeGroupShape.String(),
		PipeGroupFormat.String(),
	}
	groupRank := map[string]int{
		PipeGroupView.String():   0,
		PipeGroupFilter.String(): 1,
		PipeGroupShape.String():  2,
		PipeGroupFormat.String(): 3,
	}

	byGroup := make(map[string][]string, len(wantGroupOrder))
	descs := make(map[string]string, len(got))
	prevRank := -1
	for _, s := range got {
		if s.Type != SuggestionPipe {
			t.Errorf("suggestion %q has Type %q, want %q", s.Text, s.Type, SuggestionPipe)
		}
		rank, ok := groupRank[s.Group]
		if !ok {
			t.Fatalf("suggestion %q has unexpected Group %q", s.Text, s.Group)
		}
		if rank < prevRank {
			t.Errorf("suggestion %q (group %q) appeared after higher-ranked group in %v", s.Text, s.Group, suggestionTexts(got))
		}
		prevRank = rank
		byGroup[s.Group] = append(byGroup[s.Group], s.Text)
		descs[s.Text] = s.Description
	}

	wantByGroup := map[string][]string{
		PipeGroupView.String(): {
			"capabilities", "depth", "get", "peers", "recursive", "statistics", "status", "summary",
		},
		PipeGroupFilter.String(): {
			"count", "exclude", "first", "last", "limit", "match", "where",
		},
		PipeGroupShape.String(): {
			"fill", "hide", "log", "no-more", "origin", "resolve", "save", "select", "sort", "transpose", "vertical", "wide",
		},
		PipeGroupFormat.String(): {
			"json", "ndjson", "raw", "table", "text", "yaml",
		},
	}

	for _, grp := range wantGroupOrder {
		if !slices.IsSorted(byGroup[grp]) {
			t.Errorf("group %q is not sorted alphabetically: %v", grp, byGroup[grp])
		}
		if !slices.Equal(byGroup[grp], wantByGroup[grp]) {
			t.Errorf("group %q = %v, want %v", grp, byGroup[grp], wantByGroup[grp])
		}
	}

	if descs["summary"] != "Compact BGP summary" {
		t.Errorf("summary override description = %q, want command override description", descs["summary"])
	}
	if descs["count"] != "Count matching peers" {
		t.Errorf("count override description = %q, want command override description", descs["count"])
	}

	// Prefix filtering preserves 4-group order and Group metadata.
	prefixed := cc.Complete(cmdPath + " | s")
	wantPrefixed := []string{"statistics", "status", "summary", "save", "select", "sort"}
	if texts := suggestionTexts(prefixed); !slices.Equal(texts, wantPrefixed) {
		t.Errorf("prefixed | s = %v, want %v", texts, wantPrefixed)
	}
	for i, s := range prefixed {
		wantGroup := PipeGroupView.String()
		if i >= 3 {
			wantGroup = PipeGroupShape.String()
		}
		if s.Group != wantGroup {
			t.Errorf("prefixed[%d] (%q) Group = %q, want %q", i, s.Text, s.Group, wantGroup)
		}
	}
}

// VALIDATES: spec-cli-pipe-column-modifiers AC-7 — `| select ` and `| hide `
// offer declared column names from ColumnOrder, deduplicated across multiple
// orders and omitting fields already typed on the current stage.
// PREVENTS: duplicate field suggestions or missing column completion after
// `| select` and `| hide`.
func TestCompleteSelectAndHideFields(t *testing.T) {
	emptyStage2CompletionRegistries(t)

	const cmdPath = "show stage2 peers"
	RegisterColumns([]string{cmdPath},
		ColumnOrder{"address", "state", "uptime"},
		ColumnOrder{"router-id", "uptime", "peers"},
	)

	cc := NewTreeCompleter(nil)
	wantAll := []string{"address", "state", "uptime", "router-id", "peers"}

	for _, op := range []string{pipeNameSelect, pipeNameHide} {
		t.Run(op, func(t *testing.T) {
			if got := suggestionTexts(cc.Complete(cmdPath + " | " + op + " ")); !slices.Equal(got, wantAll) {
				t.Errorf("%s initial = %v, want %v", op, got, wantAll)
			}
			if got := suggestionTexts(cc.Complete(cmdPath + " | " + op + " st")); !slices.Equal(got, []string{"state"}) {
				t.Errorf("%s prefix st = %v, want [state]", op, got)
			}
			if got := suggestionTexts(cc.Complete(cmdPath + " | " + op + " address state ")); !slices.Equal(got, []string{"uptime", "router-id", "peers"}) {
				t.Errorf("%s after address state = %v, want [uptime router-id peers]", op, got)
			}
			if got := suggestionTexts(cc.Complete(cmdPath + " | " + op + " ADDRESS a")); len(got) != 0 {
				t.Errorf("%s re-offered already-typed field: %v", op, got)
			}
		})
	}
}

// VALIDATES: spec-cli-pipe-column-modifiers AC-7 — `| get ` offers declared
// column/field names for the first argument and offers nothing after a path
// token is already complete.
// PREVENTS: missing field discovery after `| get ` or spurious second-argument
// suggestions.
func TestCompleteGetFields(t *testing.T) {
	emptyStage2CompletionRegistries(t)

	const cmdPath = "show stage2 overview"
	RegisterColumns([]string{cmdPath}, ColumnOrder{"router-id", "peers", "vrp-count"})

	cc := NewTreeCompleter(nil)
	if got := suggestionTexts(cc.Complete(cmdPath + " | get ")); !slices.Equal(got, []string{"router-id", "peers", "vrp-count"}) {
		t.Errorf("get fields = %v, want [router-id peers vrp-count]", got)
	}
	if got := suggestionTexts(cc.Complete(cmdPath + " | get pe")); !slices.Equal(got, []string{"peers"}) {
		t.Errorf("get prefix pe = %v, want [peers]", got)
	}
	if got := cc.Complete(cmdPath + " | get peers "); len(got) != 0 {
		t.Errorf("get after first token offered %v, want empty", suggestionTexts(got))
	}
}

// VALIDATES: spec-cli-pipe-column-modifiers AC-7 — `| where ` offers declared
// field names for token 1, the eight comparison operators for token 2, and
// nothing in the value position (token 3+).
// PREVENTS: missing field or comparison operator completion in `| where`.
func TestCompleteWhereFieldsAndOperators(t *testing.T) {
	emptyStage2CompletionRegistries(t)

	const cmdPath = "show stage2 routes"
	RegisterColumns([]string{cmdPath}, ColumnOrder{"prefix", "state", "local-pref"})

	cc := NewTreeCompleter(nil)
	if got := suggestionTexts(cc.Complete(cmdPath + " | where ")); !slices.Equal(got, []string{"prefix", "state", "local-pref"}) {
		t.Errorf("where fields = %v, want [prefix state local-pref]", got)
	}
	if got := suggestionTexts(cc.Complete(cmdPath + " | where pr")); !slices.Equal(got, []string{"prefix"}) {
		t.Errorf("where field prefix = %v, want [prefix]", got)
	}

	wantOps := []string{"=", "==", "!=", "~", ">", "<", ">=", "<="}
	if got := suggestionTexts(cc.Complete(cmdPath + " | where state ")); !slices.Equal(got, wantOps) {
		t.Errorf("where operators = %v, want %v", got, wantOps)
	}
	if got := suggestionTexts(cc.Complete(cmdPath + " | where state >")); !slices.Equal(got, []string{">", ">="}) {
		t.Errorf("where operator prefix '>' = %v, want [> >=]", got)
	}
	if got := suggestionTexts(cc.Complete(cmdPath + " | where state =")); !slices.Equal(got, []string{"=", "=="}) {
		t.Errorf("where operator prefix '=' = %v, want [= ==]", got)
	}
	if got := cc.Complete(cmdPath + " | where state == "); len(got) != 0 {
		t.Errorf("where value position offered %v, want empty", suggestionTexts(got))
	}
}

// VALIDATES: spec-cli-pipe-column-modifiers AC-7 — `| sort ` offers declared
// field names for token 1, `desc` and `asc` for token 2, and nothing after
// token 2.
// PREVENTS: missing field or sort-direction completion in `| sort`.
func TestCompleteSortFieldsAndDirections(t *testing.T) {
	emptyStage2CompletionRegistries(t)

	const cmdPath = "show stage2 sessions"
	RegisterColumns([]string{cmdPath}, ColumnOrder{"peer", "uptime", "prefixes-received"})

	cc := NewTreeCompleter(nil)
	if got := suggestionTexts(cc.Complete(cmdPath + " | sort ")); !slices.Equal(got, []string{"peer", "uptime", "prefixes-received"}) {
		t.Errorf("sort fields = %v, want [peer uptime prefixes-received]", got)
	}
	if got := suggestionTexts(cc.Complete(cmdPath + " | sort up")); !slices.Equal(got, []string{"uptime"}) {
		t.Errorf("sort field prefix = %v, want [uptime]", got)
	}
	if got := suggestionTexts(cc.Complete(cmdPath + " | sort uptime ")); !slices.Equal(got, []string{"desc", "asc"}) {
		t.Errorf("sort directions = %v, want [desc asc]", got)
	}
	if got := suggestionTexts(cc.Complete(cmdPath + " | sort uptime d")); !slices.Equal(got, []string{"desc"}) {
		t.Errorf("sort direction prefix d = %v, want [desc]", got)
	}
	if got := suggestionTexts(cc.Complete(cmdPath + " | sort uptime a")); !slices.Equal(got, []string{"asc"}) {
		t.Errorf("sort direction prefix a = %v, want [asc]", got)
	}
	if got := cc.Complete(cmdPath + " | sort uptime desc "); len(got) != 0 {
		t.Errorf("sort after direction offered %v, want empty", suggestionTexts(got))
	}
}

// VALIDATES: spec-cli-pipe-column-modifiers AC-7 — `| limit ` continues
// offering declared PipeFilter.Keys and stops in the value position; a command
// declaring no ColumnOrder offers no invented field names after `select`,
// `hide`, `get`, `where`, or `sort`.
// PREVENTS: inventing synthetic field names for undeclared commands or
// regressing `| limit ` key completion.
func TestCompleteLimitKeysAndUndeclaredColumnsOfferNothing(t *testing.T) {
	emptyStage2CompletionRegistries(t)

	const cmdPath = "show stage2 raw"
	RegisterPipeFilters([]string{cmdPath},
		PipeFilter{Name: "limit", Description: "Narrow by key", Argument: ArgText, Keys: []string{"name", "type"}},
	)

	cc := NewTreeCompleter(nil)

	if got := suggestionTexts(cc.Complete(cmdPath + " | limit ")); !slices.Equal(got, []string{"name", "type"}) {
		t.Errorf("limit keys = %v, want [name type]", got)
	}
	if got := cc.Complete(cmdPath + " | limit name "); len(got) != 0 {
		t.Errorf("limit value position offered %v, want empty", suggestionTexts(got))
	}

	for _, stage := range []string{"select ", "hide ", "get ", "where ", "sort "} {
		if got := cc.Complete(cmdPath + " | " + stage); len(got) != 0 {
			t.Errorf("undeclared command %q offered invented fields: %v", stage, suggestionTexts(got))
		}
	}

	// Operator and direction keywords still complete once the operator types a
	// field name by hand on a command with no declared ColumnOrder.
	if got := suggestionTexts(cc.Complete(cmdPath + " | where name ")); len(got) != 8 {
		t.Errorf("where operator count on undeclared command = %d (%v), want 8", len(got), got)
	}
	if got := suggestionTexts(cc.Complete(cmdPath + " | sort name ")); !slices.Equal(got, []string{"desc", "asc"}) {
		t.Errorf("sort directions on undeclared command = %v, want [desc asc]", got)
	}
}
