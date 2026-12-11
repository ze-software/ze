package command

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// columnsPayload is one command answer with two record shapes in it: a list of
// peer rows, and the record that carries them. Every test below reads it, so a
// change that only works for one shape shows up here.
const columnsPayload = `{"peers":[{"address":"192.0.2.1","description":"transit","remote-as":65001,"state":"established","uptime":"1h0m0s"}]}`

// VALIDATES: `| select` takes every token after its name as its argument,
// which is the precedent `| match <pattern>` set.
// PREVENTS: a parse that keeps the first field name and drops the rest.
func TestParsePipeDisplayJoinsFields(t *testing.T) {
	command, ops := ParsePipe("show bgp | select address state uptime")
	if command != "show bgp" {
		t.Fatalf("command = %q, want %q", command, "show bgp")
	}
	if len(ops) != 1 || ops[0].kind != pipeSelect {
		t.Fatalf("ops = %+v, want one select op", ops)
	}

	want := ColumnOrder{"address", "state", "uptime"}
	if got := parseSelect(ops[0].arg); !slices.Equal(got, want) {
		t.Errorf("fields = %v, want %v", got, want)
	}
}

// VALIDATES: every row of the `| fill` table reads as its own way, and
// `reverse` reads as the flag it is rather than as a way.
// PREVENTS: a bare `| fill` being taken for `| fill alpha`, which would leave
// no way to ask for the command's own declared order.
func TestParsePipeFillWayAndReverse(t *testing.T) {
	cases := []struct {
		arg     string
		way     fillWay
		reverse bool
	}{
		{"", fillDefault, false},
		{"reverse", fillDefault, true},
		{"alpha", fillAlpha, false},
		{"alpha reverse", fillAlpha, true},
	}
	for _, c := range cases {
		way, reverse, ok := parseFill(c.arg)
		if !ok {
			t.Errorf("parseFill(%q) was refused", c.arg)
			continue
		}
		if way != c.way || reverse != c.reverse {
			t.Errorf("parseFill(%q) = (%v, %v), want (%v, %v)", c.arg, way, reverse, c.way, c.reverse)
		}
	}

	_, ops := ParsePipe("show test peers | fill alpha reverse")
	if len(ops) != 1 || ops[0].kind != pipeFill {
		t.Fatalf("ops = %+v, want one fill op", ops)
	}
	if ops[0].arg != "alpha reverse" {
		t.Errorf("arg = %q, want the whole tail", ops[0].arg)
	}
}

// VALIDATES: the `overall` way alone was removed, and the operator that carried
// it stayed (owner decision, 2026-08-19). `| fill`, `| fill alpha` and
// `reverse` on either are accepted; `overall` is refused by name.
// PREVENTS: two opposite mistakes. Removing `| fill` with `overall` takes a
// working operator with it, and a refusal that does not NAME the word reads to
// an operator as a typo rather than as a way that no longer exists.
//
// `overall` ordered columns by the width they render at, which measures every
// cell of the whole answer before the first row can be written. That is the one
// property here that a streamed answer cannot carry.
func TestFillOverallWayWasRemoved(t *testing.T) {
	for _, accepted := range []string{
		"show test peers | fill",
		"show test peers | fill alpha",
		"show test peers | fill reverse",
		"show test peers | fill alpha reverse",
	} {
		_, ops := ParsePipe(accepted)
		if len(ops) != 1 || ops[0].kind != pipeFill {
			t.Fatalf("%q parsed as %+v, want one fill op", accepted, ops)
		}
		if msg := ValidatePipes(ops); msg != "" {
			t.Errorf("%q was refused: %s", accepted, msg)
		}
	}

	for _, refused := range []string{
		"show test peers | fill overall",
		"show test peers | fill overall reverse",
	} {
		_, ops := ParsePipe(refused)
		if len(ops) != 1 || ops[0].kind != pipeFill {
			t.Fatalf("%q parsed as %+v, want one fill op: the operator itself stays", refused, ops)
		}
		msg := ValidatePipes(ops)
		if msg == "" {
			t.Fatalf("%q was accepted, want the overall way refused", refused)
		}
		if !strings.Contains(msg, "overall") {
			t.Errorf("%q gave %q, want the refusal to name overall", refused, msg)
		}
		if !strings.Contains(msg, fillWayAlpha) {
			t.Errorf("%q gave %q, want the refusal to name the way that is left", refused, msg)
		}
	}

	// The completer stops offering the word, so nobody is taught it either.
	for _, suggestion := range pipeSubArgs["fill"] {
		if suggestion.Text == "overall" {
			t.Errorf("the completer still offers overall: %+v", pipeSubArgs["fill"])
		}
	}
}

// VALIDATES: an argument neither operator can read is refused by name (AC-7).
// PREVENTS: silence. A word nobody reads is a request nobody answered, and an
// answer that ignores it looks the same as an answer that honored it.
func TestValidatePipesRejectsBadColumnArguments(t *testing.T) {
	cases := []struct {
		input string
		names []string
	}{
		{"show test peers | select", []string{"select", "field"}},
		{"show test peers | fill sideways", []string{"fill", "sideways", "alpha"}},
		{"show test peers | fill alpha sideways", []string{"fill", "sideways"}},
		{"show test peers | fill reverse reverse", []string{"fill", "reverse"}},
	}
	for _, c := range cases {
		_, ops := ParsePipe(c.input)
		msg := ValidatePipes(ops)
		if msg == "" {
			t.Errorf("%q was accepted, want a pipe error", c.input)
			continue
		}
		for _, name := range c.names {
			if !strings.Contains(msg, name) {
				t.Errorf("%q gave %q, want the message to name %q", c.input, msg, name)
			}
		}
	}

	// The good arguments stay good.
	for _, input := range []string{
		"show test peers | select state address",
		"show test peers | fill",
		"show test peers | fill reverse",
		"show test peers | fill alpha",
		"show test peers | fill alpha reverse",
		"show test peers | select state | fill alpha",
	} {
		_, ops := ParsePipe(input)
		if msg := ValidatePipes(ops); msg != "" {
			t.Errorf("%q was refused: %s", input, msg)
		}
	}
}

// VALIDATES: both operators apply to a command that registers pipe filters
// (AC-9, A-3).
// PREVENTS: an operation the command does not declare being dropped by the
// partition instead of staying in the residual chain, so it would reach neither
// the handler nor the renderer, and nothing would report it.
func TestColumnOpsSurviveFoldFiltersOnFilteredCommand(t *testing.T) {
	ResetColumnsForTest()
	ResetPipeFiltersForTest()
	t.Cleanup(ResetColumnsForTest)
	t.Cleanup(ResetPipeFiltersForTest)
	RegisterPipeFilters([]string{"show test rib"}, PipeFilter{Name: "source", Description: "Select source", Argument: ArgText})

	command, ops := ParsePipe("show test rib | select state address | fill alpha")
	part := partitionPipeChain(command, ops)
	command, ops = part.command, part.residual
	if command != "show test rib" {
		t.Errorf("command = %q, want it unchanged: neither operator is a server-side filter", command)
	}
	kinds := make([]pipeKind, len(ops))
	for i, op := range ops {
		kinds[i] = op.kind
	}
	for _, want := range []pipeKind{pipeSelect, pipeFill} {
		if !slices.Contains(kinds, want) {
			t.Fatalf("the partition dropped kind %v: ops = %+v", want, ops)
		}
	}

	got := recordFieldOrder(t, renderThroughPipes(t, "show test rib | select state address | text", columnsPayload))
	want := []string{"state", "address"}
	if !slices.Equal(got, want) {
		t.Errorf("header = %v, want %v: the request did not reach the renderer", got, want)
	}
}

// VALIDATES: `| select` alone answers with the named fields, in the order they
// were named, and with nothing else (AC-2).
// PREVENTS: the operator degrading into ordering, which leaves the nineteen
// column table the operator was cutting down.
func TestDisplayAloneSelectsAndSequences(t *testing.T) {
	ResetColumnsForTest()
	t.Cleanup(ResetColumnsForTest)

	for _, input := range []string{"show test peers | select state address | text", "show test peers | select state address | table"} {
		got := recordFieldOrder(t, renderThroughPipes(t, input, columnsPayload))
		want := []string{"state", "address"}
		if !slices.Equal(got, want) {
			t.Errorf("%q header = %v, want %v", input, got, want)
		}
	}

	rendered := renderThroughPipes(t, "show test peers | select state address | text", columnsPayload)
	for _, dropped := range []string{"description", "remote-as", "uptime", "transit"} {
		if strings.Contains(rendered, dropped) {
			t.Errorf("a field the operator did not select survived: %q in %q", dropped, rendered)
		}
	}
}

// VALIDATES: `| fill alpha` after a `| select` brings the remaining fields
// back, by name, behind the selected ones (AC-1).
// PREVENTS: the two operators being read as one. Each answers its own question,
// and neither changes what the other means.
func TestDisplayThenFillAlpha(t *testing.T) {
	ResetColumnsForTest()
	t.Cleanup(ResetColumnsForTest)

	got := recordFieldOrder(t, renderThroughPipes(t, "show test peers | select state address | fill alpha | text", columnsPayload))
	want := []string{"state", "address", "description", "remote-as", "uptime"}
	if !slices.Equal(got, want) {
		t.Errorf("header = %v, want the selected fields then the rest by name %v", got, want)
	}

	got = recordFieldOrder(t, renderThroughPipes(t, "show test peers | select state address | fill alpha reverse | text", columnsPayload))
	want = []string{"state", "address", "uptime", "remote-as", "description"}
	if !slices.Equal(got, want) {
		t.Errorf("header = %v, want the rest in reverse name order %v", got, want)
	}
}

// VALIDATES: `| fill` with no `| display` orders every field, because nothing
// was displayed and every field is therefore a remaining field.
// PREVENTS: fill needing a display to do anything, which would make the two
// operators one operator in two words.
func TestFillAloneOrdersEveryField(t *testing.T) {
	ResetColumnsForTest()
	t.Cleanup(ResetColumnsForTest)
	RegisterColumns([]string{"show test peers"}, ColumnOrder{"state", "address"})

	got := recordFieldOrder(t, renderThroughPipes(t, "show test peers | fill alpha | text", columnsPayload))
	want := []string{"address", "description", "remote-as", "state", "uptime"}
	if !slices.Equal(got, want) {
		t.Errorf("header = %v, want every field by name %v", got, want)
	}
}

// VALIDATES: the operator's request replaces the command's own declaration,
// whole (AC-4).
// PREVENTS: the request being ranked against the declared orders by how many
// keys each one names, where a two-field request loses to a five-field
// declaration every time.
func TestDisplayOverridesRegisteredOrder(t *testing.T) {
	ResetColumnsForTest()
	t.Cleanup(ResetColumnsForTest)
	RegisterColumns([]string{"show test peers"},
		ColumnOrder{"address", "description", "remote-as", "state", "uptime"},
	)

	got := recordFieldOrder(t, renderThroughPipes(t, "show test peers | select uptime state | fill alpha | text", columnsPayload))
	want := []string{"uptime", "state", "address", "description", "remote-as"}
	if !slices.Equal(got, want) {
		t.Errorf("header = %v, want the operator's order then the rest %v", got, want)
	}

	// The declared order still governs when the operator asks for nothing.
	declared := recordFieldOrder(t, renderThroughPipes(t, "show test peers | text", columnsPayload))
	wantDeclared := []string{"address", "description", "remote-as", "state", "uptime"}
	if !slices.Equal(declared, wantDeclared) {
		t.Errorf("header = %v, want the declared order %v", declared, wantDeclared)
	}
}

// VALIDATES: a name the payload does not carry produces no column, with a
// `| fill` and without one (AC-3).
// PREVENTS: an empty placeholder column, and an answer with nothing in it
// because one name was wrong.
func TestDisplayUnknownFieldIsInert(t *testing.T) {
	ResetColumnsForTest()
	t.Cleanup(ResetColumnsForTest)

	rendered := renderThroughPipes(t, "show test peers | select state routes-sent | fill alpha | text", columnsPayload)
	got := recordFieldOrder(t, rendered)
	want := []string{"state", "address", "description", "remote-as", "uptime"}
	if !slices.Equal(got, want) {
		t.Errorf("header = %v, want %v", got, want)
	}
	if strings.Contains(rendered, "routes-sent") {
		t.Errorf("a name absent from the payload created a column: %q", rendered)
	}

	got = recordFieldOrder(t, renderThroughPipes(t, "show test peers | select state routes-sent | text", columnsPayload))
	want = []string{"state"}
	if !slices.Equal(got, want) {
		t.Errorf("header = %v, want only the name that matched %v", got, want)
	}
}

// TestDisplayTypoIsRefused drives the producer with a field name no row carries.
//
// VALIDATES: IR-5 -- a select request matching no selectable top-level field
// is refused by name.
// PREVENTS: a typo returning the complete record and exposing every field the
// operator intended to remove.
func TestDisplayTypoIsRefused(t *testing.T) {
	_, format, errMsg := processPipesChecked("show test peers | select routes-snet | json")
	if errMsg != "" {
		t.Fatalf("build select formatter: %s", errMsg)
	}
	got := format(columnsPayload)
	if !IsPipeError(got) {
		t.Fatalf("unknown select field answered data: %s", got)
	}
	if !strings.Contains(got, "routes-snet") {
		t.Errorf("refusal does not name the requested field: %s", got)
	}
	if strings.Contains(got, "192.0.2.1") || strings.Contains(got, "transit") {
		t.Errorf("refusal leaked the unselected row: %s", got)
	}

	records := func(yield func(rpc.Record) bool) {
		yield(rpc.Record{Item: json.RawMessage(`{"address":"192.0.2.1","state":"up"}`)})
	}
	streamed := collectRecords(applyRecordsForTest(t, "show test peers | select routes-snet", records))
	if len(streamed) != 1 || len(streamed[0].Item) > 0 || !strings.Contains(string(streamed[0].Fault), "routes-snet") {
		t.Errorf("record path did not fail closed by field name: %+v", streamed)
	}
}

// VALIDATES: selection keeps the parent key column of a map-of-maps, so the
// rows stay identifiable (AC-10, R-1).
// PREVENTS: `| select state` on peers indexed by address answering with a
// column of states and nothing saying which peer each one is.
func TestDisplayKeepsParentKeyColumn(t *testing.T) {
	ResetColumnsForTest()
	t.Cleanup(ResetColumnsForTest)

	payload := `{"peers":{"192.0.2.1":{"group":"transit","state":"established","uptime":"1h0m0s"},"192.0.2.2":{"group":"peering","state":"idle","uptime":"0s"}}}`
	rendered := renderThroughPipes(t, "show test peers | select state | text", payload)

	if !strings.Contains(rendered, "192.0.2.1") || !strings.Contains(rendered, "192.0.2.2") {
		t.Errorf("selection dropped the key that identifies each row: %q", rendered)
	}
	if strings.Contains(rendered, "transit") || strings.Contains(rendered, "uptime") {
		t.Errorf("a field the operator did not select survived: %q", rendered)
	}
	if got := headerFields(t, rendered); !slices.Equal(got, []string{"state"}) {
		t.Errorf("header = %v, want [state]", got)
	}
}

// VALIDATES: selection reaches a programmatic format, and sequence does not
// (AC-5).
// PREVENTS: the two halves of `| select` being treated as one. Which fields to
// answer with is a question the operator asked out loud, so a program gets the
// answer. The sequence of JSON keys carries no meaning for a program.
func TestDisplaySelectionReachesJSON(t *testing.T) {
	ResetColumnsForTest()
	t.Cleanup(ResetColumnsForTest)

	for _, input := range []string{"show test peers | select state address | json", "show test peers | select state address | yaml"} {
		rendered := renderThroughPipes(t, input, columnsPayload)
		for _, kept := range []string{"state", "address"} {
			if !strings.Contains(rendered, kept) {
				t.Errorf("%q dropped a field the operator selected: %q", input, rendered)
			}
		}
		for _, dropped := range []string{"description", "remote-as", "uptime"} {
			if strings.Contains(rendered, dropped) {
				t.Errorf("%q kept a field the operator did not select: %q", input, rendered)
			}
		}
	}

	// JSON keys stay alphabetical: the sequence half never leaves the renderer.
	rendered := renderThroughPipes(t, "show test peers | select state address | json", columnsPayload)
	var rows []map[string]json.RawMessage
	if err := json.Unmarshal([]byte(rendered), &rows); err != nil {
		t.Fatalf("unmarshal %q: %v", rendered, err)
	}
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(rows))
	}
	if strings.Index(rendered, `"address"`) > strings.Index(rendered, `"state"`) {
		t.Errorf("JSON keys took the operator's sequence: %q", rendered)
	}

	// A `| fill` asks for every field back, so nothing is selected away.
	filled := renderThroughPipes(t, "show test peers | select state address | fill alpha | json", columnsPayload)
	for _, kept := range []string{"description", "remote-as", "uptime"} {
		if !strings.Contains(filled, kept) {
			t.Errorf("| fill did not bring %q back to the JSON: %q", kept, filled)
		}
	}
}

// VALIDATES: a chain with neither operator renders exactly as it did before
// they existed, in every format (AC-6).
// PREVENTS: the request leaking into the built-in path, which would show up
// here as a difference from the style the renderer was called with before.
func TestColumnOpsAbsentLeavesOutputUnchanged(t *testing.T) {
	ResetColumnsForTest()
	t.Cleanup(ResetColumnsForTest)
	RegisterColumns([]string{"show test peers"}, ColumnOrder{"state", "address"})

	columns := ColumnsForCommand("show test peers")
	cases := []struct {
		input string
		want  string
	}{
		{"show test peers | text", applyTableStyled(columnsPayload, tableStyle{plain: true, orders: columns})},
		{"show test peers | table", applyTableStyled(columnsPayload, tableStyle{orders: columns})},
		{"show test peers | json", applyJSON(columnsPayload, jsonPretty)},
		{"show test peers | yaml", applyYAML(columnsPayload)},
		{"show test peers | raw", columnsPayload},
	}
	for _, c := range cases {
		if got := renderThroughPipes(t, c.input, columnsPayload); got != c.want {
			t.Errorf("%q rendered %q, want %q", c.input, got, c.want)
		}
	}
}

// VALIDATES: a `| match` after a selection matches the text that is left (R-2).
// PREVENTS: the interaction being a surprise rather than a decision. The value
// genuinely is not in the answer any more, so the match genuinely fails.
func TestDisplayThenMatchOnDroppedColumn(t *testing.T) {
	ResetColumnsForTest()
	t.Cleanup(ResetColumnsForTest)

	kept := renderThroughPipes(t, "show test peers | select state description | text | match transit", columnsPayload)
	if !strings.Contains(kept, "transit") {
		t.Fatalf("match found nothing while its column was selected: %q", kept)
	}

	dropped := renderThroughPipes(t, "show test peers | select state | text | match transit", columnsPayload)
	if strings.Contains(dropped, "transit") {
		t.Errorf("match found a value from a column the operator did not select: %q", dropped)
	}
}

// VALIDATES: a nested record follows the rule the table around it follows. It
// is selected when it carries a field the operator selected, and it is left
// whole when it carries none.
// PREVENTS: two failures at once. A nested record whose fields the operator
// never named would otherwise render as a box with no rows, and `| text` and
// `| json` would otherwise disagree about which fields a sub-table carries.
func TestDisplaySelectsANestedRecordTheSameWay(t *testing.T) {
	ResetColumnsForTest()
	t.Cleanup(ResetColumnsForTest)

	payload := `{"summary":{"local-as":65000,"peers":[{"address":"192.0.2.1","state":"established","uptime":"1h0m0s"}],"router-id":"192.0.2.254"}}`

	// The peer rows carry "state", so the operator's choice reaches them.
	rendered := renderThroughPipes(t, "show test summary | select peers state | text", payload)
	if !strings.Contains(rendered, "established") {
		t.Errorf("the selected nested field was dropped: %q", rendered)
	}
	for _, dropped := range []string{"192.0.2.1", "1h0m0s", "65000", "192.0.2.254"} {
		if strings.Contains(rendered, dropped) {
			t.Errorf("%q survived a selection that did not name it: %q", dropped, rendered)
		}
	}

	asJSON := renderThroughPipes(t, "show test summary | select peers state | json", payload)
	if !strings.Contains(asJSON, "established") {
		t.Errorf("| json dropped the selected nested field: %q", asJSON)
	}
	for _, dropped := range []string{"192.0.2.1", "1h0m0s", "65000", "192.0.2.254"} {
		if strings.Contains(asJSON, dropped) {
			t.Errorf("| json kept %q while | text dropped it: %q", dropped, asJSON)
		}
	}

	// A peer row carries no field called "peers", so it keeps every field.
	whole := renderThroughPipes(t, "show test summary | select peers | text", payload)
	for _, kept := range []string{"192.0.2.1", "established", "1h0m0s"} {
		if !strings.Contains(whole, kept) {
			t.Errorf("a record that names no selected field lost %q: %q", kept, whole)
		}
	}
	if strings.Contains(whole, "65000") {
		t.Errorf("the outer record kept a field the operator did not select: %q", whole)
	}
}

// VALIDATES: a nested record that `| select` named no field of renders in the
// command's declared order, as it does when the operator asks for nothing.
// The operator's request chose the outer record; it said nothing about the
// rows inside it, so their built-in order still holds. `show bgp | peers` is
// `select peers`, and its peer rows lead with the peer they are about.
// PREVENTS: the rows falling back to alphabetical order, which put
// accepted-prefixes ahead of the address once the peer rows gained it.
func TestDisplayKeepsTheDeclaredOrderOfAnUnnamedNestedRecord(t *testing.T) {
	ResetColumnsForTest()
	t.Cleanup(ResetColumnsForTest)
	// Neither order is alphabetical, so a renderer that ignored the
	// declaration would answer a different header.
	RegisterColumns([]string{"show test summary"},
		ColumnOrder{"address", "state", "accepted-prefixes"},
		ColumnOrder{"router-id", "peers"},
	)

	payload := `{"peers":[{"accepted-prefixes":3,"address":"192.0.2.1","state":"established"}],"router-id":"192.0.2.254"}`
	header := recordFieldOrder(t, renderThroughPipes(t, "show test summary | select peers | text", payload))
	if len(header) != 0 && header[0] == "peers" {
		header = header[1:]
	}
	want := []string{"address", "state", "accepted-prefixes"}
	if !slices.Equal(header, want) {
		t.Errorf("header = %v, want the rows' declared order %v", header, want)
	}
}

// VALIDATES: structured column transforms can follow json/raw while renderers
// that no longer hold JSON refuse them by operator and chosen format.
// PREVENTS: post-format select being accepted as an inert success.
func TestColumnOpsAfterTheFormatOperatorFollowCompatibilityMatrix(t *testing.T) {
	ResetColumnsForTest()
	t.Cleanup(ResetColumnsForTest)

	for _, format := range []string{"json compact", "raw"} {
		before := renderThroughPipes(t, "show test peers | select state address | "+format, columnsPayload)
		after := renderThroughPipes(t, "show test peers | "+format+" | select state address", columnsPayload)
		if before != after {
			t.Errorf("| %s answered differently by where select was written:\nbefore = %q\nafter  = %q", format, before, after)
		}
	}

	for _, format := range []string{"ndjson", "yaml", "table", "text"} {
		_, _, errMsg := processPipesChecked("show test peers | " + format + " | select state address")
		if !strings.Contains(errMsg, "select") || !strings.Contains(errMsg, format) {
			t.Errorf("| %s | select refusal = %q, want select and %s named", format, errMsg, format)
		}
	}
}

// VALIDATES: a bare `| fill` orders the remaining fields by the order the
// COMMAND declared, while the names `| select` gave still order the fields it
// named. Two sequences, two disjoint key sets, one call.
// PREVENTS: the easy bug in that call. The selected names replace the declared
// order for the fields they name. It is one line's difference for them to
// suppress it for the fields they do not. That would silently turn a bare
// `| fill` into `| fill alpha`.
func TestFillDefaultUsesTheDeclaredOrderForTheRemainder(t *testing.T) {
	ResetColumnsForTest()
	t.Cleanup(ResetColumnsForTest)
	// Declared, alphabetical and reverse-declared are three different answers
	// for the remainder, so each assertion below can only pass one way.
	RegisterColumns([]string{"show test peers"},
		ColumnOrder{"state", "address", "description", "uptime", "remote-as"},
	)

	got := recordFieldOrder(t, renderThroughPipes(t, "show test peers | select state address | fill | text", columnsPayload))
	want := []string{"state", "address", "description", "uptime", "remote-as"}
	if !slices.Equal(got, want) {
		t.Errorf("header = %v, want the remainder in the declared order %v", got, want)
	}

	got = recordFieldOrder(t, renderThroughPipes(t, "show test peers | select state address | fill alpha | text", columnsPayload))
	want = []string{"state", "address", "description", "remote-as", "uptime"}
	if !slices.Equal(got, want) {
		t.Errorf("header = %v, want alpha to force name order over the declaration %v", got, want)
	}

	got = recordFieldOrder(t, renderThroughPipes(t, "show test peers | select state address | fill reverse | text", columnsPayload))
	want = []string{"state", "address", "remote-as", "uptime", "description"}
	if !slices.Equal(got, want) {
		t.Errorf("header = %v, want the declared remainder reversed %v", got, want)
	}

	// A command that declared nothing leaves the remainder by name.
	ResetColumnsForTest()
	got = recordFieldOrder(t, renderThroughPipes(t, "show test peers | select state address | fill | text", columnsPayload))
	want = []string{"state", "address", "description", "remote-as", "uptime"}
	if !slices.Equal(got, want) {
		t.Errorf("header = %v, want name order where no order is declared %v", got, want)
	}
}

// VALIDATES: a bare `| fill` with no `| display` answers exactly as no operator
// at all does, because every field is then a remaining field and the command's
// own declaration is what orders them.
// PREVENTS: the default way being read from somewhere other than the registry,
// which would make `| fill` change an answer it was asked to leave alone.
func TestFillDefaultAloneMatchesTheBuiltInOrder(t *testing.T) {
	ResetColumnsForTest()
	t.Cleanup(ResetColumnsForTest)
	RegisterColumns([]string{"show test peers"},
		ColumnOrder{"state", "address", "description", "uptime", "remote-as"},
	)

	plain := renderThroughPipes(t, "show test peers | text", columnsPayload)
	filled := renderThroughPipes(t, "show test peers | fill | text", columnsPayload)
	if plain != filled {
		t.Errorf("| fill changed the built-in answer:\nplain  = %q\nfilled = %q", plain, filled)
	}

	got := recordFieldOrder(t, renderThroughPipes(t, "show test peers | fill reverse | text", columnsPayload))
	want := []string{"remote-as", "uptime", "description", "address", "state"}
	if !slices.Equal(got, want) {
		t.Errorf("header = %v, want the declared order reversed %v", got, want)
	}
}

// TestDisplaySelectsPerRecord checks R-10 of
// spec-streaming-answer-protocol: `| select` selects one record at a
// time, on both paths, so the operator credited with the streaming win produces
// it.
//
// Two halves. On the record path a generator counts what it produced and the
// consumer counts what it read, and the two must stay level: an implementation
// that decoded the answer would run the generator to its end before answering
// the first record. On the string path the streamed sequence must agree byte
// for byte with what a whole decode answers, because the two are renderings of
// one payload.
//
// VALIDATES: R-10, selection happens on one record and needs no other.
// PREVENTS: `| select` decoding the whole payload, which answers the same
// fields at the cost this protocol exists to remove.
func TestDisplaySelectsPerRecord(t *testing.T) {
	const rows = 5

	produced, consumed := 0, 0
	records := func(yield func(rpc.Record) bool) {
		for i := range rows {
			var b textbuf.Buffer
			b.Str(`{"address":"192.0.2.`).Int(int64(i)).Str(`","state":"established","uptime":"1h0m0s"}`)
			produced++
			if !yield(rpc.Record{Item: json.RawMessage(b.String())}) {
				return
			}
		}
	}

	for record := range applyRecordsForTest(t, "show test peers | select state", records) {
		consumed++
		if produced != consumed {
			t.Errorf("the chain had produced %d records when it answered record %d: selection read more than the record in hand", produced, consumed)
		}
		if want := `{"state":"established"}`; string(record.Item) != want {
			t.Errorf("record %d = %q, want %q", consumed, record.Item, want)
		}
	}
	if consumed != rows {
		t.Errorf("the chain answered %d records, want %d", consumed, rows)
	}

	// The string path, over the two shapes an answer of records takes.
	request := columnRequest{selected: ColumnOrder{"state"}}
	keep := keepFields(request.selected)
	for _, payload := range []string{
		`[{"address":"192.0.2.1","state":"established"},{"address":"192.0.2.2","state":"idle"}]`,
		`{"peers":[{"address":"192.0.2.1","state":"established"},{"address":"192.0.2.2","state":"idle"}]}`,
		`{"peers":[]}`,
		// A value and a key holding `<`, `&` and `>`, which json.Marshal
		// escapes and the pipe's encoder keeps as typed (marshalPipeJSON). The
		// streamed sequence writes the key itself, so it has its own chance to
		// escape differently.
		`{"peers<&>":[{"state":"a&b<c","address":"192.0.2.1"}]}`,
	} {
		streamed, matched, empty, ok, refusal := selectSequence(payload, keep)
		if refusal != "" {
			t.Fatalf("select sequence %q: %s", payload, refusal)
		}
		if !ok {
			t.Errorf("%q was not read as a sequence, so the whole payload was decoded to select it", payload)
			continue
		}
		if !matched && !empty {
			t.Errorf("%q matched no field", payload)
			continue
		}
		got, msg := applySelect(payload, request)
		if msg != "" {
			t.Errorf("| select refused %q: %s", payload, msg)
			continue
		}
		if got != streamed {
			t.Errorf("| select answered %q, and the sequence it streamed is %q", got, streamed)
		}
		if want := selectWholePayload(t, payload, keep); streamed != want {
			t.Errorf("the streamed selection is %q, and a whole decode answers %q", streamed, want)
		}
		// `| json` prints `<`, `>` and `&` as typed: each one the payload holds
		// is in the selection, and no JSON escape of it is. The escapes are
		// spelled as a backslash and the code so no tool reads them as the
		// characters themselves.
		for _, typed := range []struct{ char, code string }{{"<", "u003c"}, {">", "u003e"}, {"&", "u0026"}} {
			if strings.Contains(streamed, `\`+typed.code) {
				t.Errorf("the streamed selection %q escapes %s as \\%s; `| json` prints it as typed", streamed, typed.char, typed.code)
			}
			if !strings.Contains(payload, typed.char) {
				continue
			}
			if !strings.Contains(streamed, typed.char) {
				t.Errorf("the streamed selection %q lost the %s its payload %q holds", streamed, typed.char, payload)
			}
		}
	}
}

// selectWholePayload is the control for the record-at-a-time selection: it
// decodes the payload whole and encodes the selection with the pipe's encoder
// (marshalPipeJSON), which is what applySelect does with a payload it cannot
// stream, and answers what that produces.
func selectWholePayload(t *testing.T, payload string, keep map[string]struct{}) string {
	t.Helper()
	decoder := json.NewDecoder(strings.NewReader(payload))
	decoder.UseNumber()
	var data any
	if err := decoder.Decode(&data); err != nil {
		t.Fatalf("decode %q: %v", payload, err)
	}
	selected, _, refusal := selectFields(data, keep)
	if refusal != "" {
		t.Fatalf("select decoded payload %q: %s", payload, refusal)
	}
	out, err := marshalPipeJSON(selected)
	if err != nil {
		t.Fatalf("marshal the selection of %q: %v", payload, err)
	}
	return string(out)
}

// TestDisplayNarrowsRatherThanReplaces covers the measured defect:
// `select state | select address` answered {address}, a field the FIRST
// select had already dropped. A second select widened the answer.
func TestDisplayNarrowsRatherThanReplaces(t *testing.T) {
	tests := []struct {
		name  string
		chain []pipeOp
		want  ColumnOrder
	}{
		{
			name:  "one request stands",
			chain: []pipeOp{{kind: pipeSelect, arg: "address state"}},
			want:  ColumnOrder{"address", "state"},
		},
		{
			name: "the second narrows the first",
			chain: []pipeOp{
				{kind: pipeSelect, arg: "address state uptime"},
				{kind: pipeSelect, arg: "state address"},
			},
			// The order is the one the LAST request asked for.
			want: ColumnOrder{"state", "address"},
		},
		{
			name: "a field the first dropped does not come back",
			chain: []pipeOp{
				{kind: pipeSelect, arg: "state"},
				{kind: pipeSelect, arg: "state address"},
			},
			want: ColumnOrder{"state"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := columnsInChain(tt.chain).selected
			if len(got) != len(tt.want) {
				t.Fatalf("selected = %v, want %v", got, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Fatalf("selected = %v, want %v", got, tt.want)
				}
			}
		})
	}
}

// TestDisplayWithNothingInCommonIsRefused is the case narrowing creates: two
// requests naming disjoint fields would answer rows with no fields at all, so
// the chain is refused before it runs and the operator hears why.
func TestDisplayWithNothingInCommonIsRefused(t *testing.T) {
	msg := ValidatePipes([]pipeOp{
		{kind: pipeSelect, arg: "state"},
		{kind: pipeSelect, arg: "address"},
	})
	if msg == "" {
		t.Fatal("select state | select address was accepted; it selects no field")
	}
	if !strings.HasPrefix(msg, "select ") {
		t.Errorf("refusal %q does not name the operator", msg)
	}
}

// VALIDATES: `| select` and `| fill` sequence columns over multi-row columnar
// tables in both text and table modes, complementing the single-row vertical
// tests above.
// PREVENTS: a regression in renderList's multi-row columnar branch going
// unseen because columnsPayload holds a single peer.
func TestDisplayAndFillOverMultiRowColumnarTable(t *testing.T) {
	ResetColumnsForTest()
	t.Cleanup(ResetColumnsForTest)
	RegisterColumns([]string{"show test peers"},
		ColumnOrder{"state", "address", "description", "uptime", "remote-as"},
	)

	const twoPeers = `{"peers":[` +
		`{"address":"192.0.2.1","description":"transit","remote-as":65001,"state":"established","uptime":"1h0m0s"},` +
		`{"address":"192.0.2.2","description":"peering","remote-as":65002,"state":"idle","uptime":"0s"}` +
		`]}`

	for _, tc := range []struct {
		chain string
		want  []string
	}{
		{"show test peers | select state address | text", []string{"state", "address"}},
		{"show test peers | select state address | table", []string{"state", "address"}},
		{"show test peers | select state address | fill | text", []string{"state", "address", "description", "uptime", "remote-as"}},
		{"show test peers | select state address | fill alpha | text", []string{"state", "address", "description", "remote-as", "uptime"}},
		{"show test peers | select state address | fill reverse | text", []string{"state", "address", "remote-as", "uptime", "description"}},
		{"show test peers | fill alpha | text", []string{"address", "description", "remote-as", "state", "uptime"}},
	} {
		got := headerFields(t, renderThroughPipes(t, tc.chain, twoPeers))
		if !slices.Equal(got, tc.want) {
			t.Errorf("%q header = %v, want %v", tc.chain, got, tc.want)
		}
	}
}
