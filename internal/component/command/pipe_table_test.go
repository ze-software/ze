package command

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// VALIDATES: key-value record renders as two-column table.
// PREVENTS: unformatted JSON dumped for single objects.
func TestApplyTableRecord(t *testing.T) {
	input := `{"state":"established","address":"1.2.3.4"}`
	result := ApplyTable(input)

	// Keys sorted alphabetically: address, state.
	lines := strings.Split(strings.TrimRight(result, "\n"), "\n")
	if len(lines) != 4 { // top border + 2 rows + bottom border
		t.Fatalf("expected 4 lines, got %d:\n%s", len(lines), result)
	}
	if !strings.Contains(lines[0], "┌") || !strings.Contains(lines[0], "┐") {
		t.Errorf("missing top border: %q", lines[0])
	}
	if !strings.Contains(lines[1], "address") || !strings.Contains(lines[1], "1.2.3.4") {
		t.Errorf("missing address row: %q", lines[1])
	}
	if !strings.Contains(lines[2], "state") || !strings.Contains(lines[2], "established") {
		t.Errorf("missing state row: %q", lines[2])
	}
	if !strings.Contains(lines[3], "└") || !strings.Contains(lines[3], "┘") {
		t.Errorf("missing bottom border: %q", lines[3])
	}
}

// VALIDATES: array of objects renders as columnar table with header.
// PREVENTS: array data rendered without column headers.
func TestApplyTableArray(t *testing.T) {
	input := `[{"name":"a","value":1},{"name":"b","value":2}]`
	result := ApplyTable(input)

	lines := strings.Split(strings.TrimRight(result, "\n"), "\n")
	// top border + header + separator + 2 data rows + bottom border = 6
	if len(lines) != 6 {
		t.Fatalf("expected 6 lines, got %d:\n%s", len(lines), result)
	}

	// Header row has column names.
	if !strings.Contains(lines[1], "name") || !strings.Contains(lines[1], "value") {
		t.Errorf("missing header columns: %q", lines[1])
	}

	// Separator between header and data.
	if !strings.Contains(lines[2], "├") || !strings.Contains(lines[2], "┤") {
		t.Errorf("missing header separator: %q", lines[2])
	}

	// Data rows.
	if !strings.Contains(lines[3], "a") {
		t.Errorf("missing first data row: %q", lines[3])
	}
	if !strings.Contains(lines[4], "b") {
		t.Errorf("missing second data row: %q", lines[4])
	}
}

// VALIDATES: nested object renders as sub-table within cell.
// PREVENTS: nested data shown as flat string.
func TestApplyTableNested(t *testing.T) {
	input := `{"peer":"1.2.3.4","caps":{"asn4":true}}`
	result := ApplyTable(input)

	// Should contain nested table markers.
	count := strings.Count(result, "┌")
	if count < 2 {
		t.Errorf("expected at least 2 nested ┌ markers (outer + inner), got %d:\n%s", count, result)
	}

	if !strings.Contains(result, "asn4") {
		t.Error("nested key 'asn4' not found in output")
	}
	if !strings.Contains(result, "true") {
		t.Error("nested value 'true' not found in output")
	}
	if !strings.Contains(result, "peer") || !strings.Contains(result, "1.2.3.4") {
		t.Error("top-level 'peer' key/value not found")
	}
}

// VALIDATES: non-JSON input passes through unchanged.
// PREVENTS: crash on non-JSON input to table formatter.
func TestApplyTableNonJSON(t *testing.T) {
	input := "this is not json"
	result := ApplyTable(input)
	if result != input {
		t.Errorf("non-JSON should pass through, got %q", result)
	}
}

// VALIDATES: empty array shows empty marker.
// PREVENTS: blank output for empty results.
func TestApplyTableEmptyArray(t *testing.T) {
	result := ApplyTable("[]")
	if !strings.Contains(result, "empty") {
		t.Errorf("empty array should show empty marker, got %q", result)
	}
}

// VALIDATES: empty object shows empty marker.
// PREVENTS: blank output for empty results.
func TestApplyTableEmptyObject(t *testing.T) {
	result := ApplyTable("{}")
	if !strings.Contains(result, "empty") {
		t.Errorf("empty object should show empty marker, got %q", result)
	}
}

// VALIDATES: integer numbers display without decimals.
// PREVENTS: JSON float64 showing as "65001.000000" in table cells.
func TestApplyTableNumbers(t *testing.T) {
	input := `{"remote-as":65001,"med":100}`
	result := ApplyTable(input)
	if strings.Contains(result, ".") {
		t.Errorf("integers should not have decimals:\n%s", result)
	}
	if !strings.Contains(result, "65001") {
		t.Error("expected 65001 in output")
	}
}

// VALIDATES: array of objects with different keys fills missing cells.
// PREVENTS: panic or misaligned columns with heterogeneous objects.
func TestApplyTableMissingKeys(t *testing.T) {
	input := `[{"a":"1","b":"2"},{"a":"3","c":"4"}]`
	result := ApplyTable(input)

	// Should have columns: a, b, c.
	if !strings.Contains(result, "a") || !strings.Contains(result, "b") || !strings.Contains(result, "c") {
		t.Errorf("missing columns in header:\n%s", result)
	}

	lines := strings.Split(strings.TrimRight(result, "\n"), "\n")
	// top + header + separator + 2 rows + bottom = 6
	if len(lines) != 6 {
		t.Fatalf("expected 6 lines, got %d:\n%s", len(lines), result)
	}
}

// VALIDATES: column alignment is consistent across rows.
// PREVENTS: ragged columns with varying content widths.
func TestApplyTableAlignment(t *testing.T) {
	input := `[{"x":"short","y":"a"},{"x":"much longer value","y":"b"}]`
	result := ApplyTable(input)

	lines := strings.Split(strings.TrimRight(result, "\n"), "\n")
	// All lines should have the same rune width (aligned columns).
	if len(lines) < 4 {
		t.Fatalf("too few lines: %d", len(lines))
	}
	width := len([]rune(lines[0]))
	for i, line := range lines {
		w := len([]rune(line))
		if w != width {
			t.Errorf("line %d width %d != header width %d:\n%s", i, w, width, result)
		}
	}
}

// VALIDATES: scalar JSON values pass through as-is.
// PREVENTS: wrapping simple values in unnecessary table chrome.
func TestApplyTableScalar(t *testing.T) {
	result := ApplyTable(`"hello"`)
	if strings.Contains(result, "┌") {
		t.Errorf("scalar string should not be wrapped in table:\n%s", result)
	}
}

// VALIDATES: array of primitives renders as single-column list.
// PREVENTS: crash when array contains non-objects.
func TestApplyTablePrimitiveArray(t *testing.T) {
	input := `["10.0.0.0/24","10.0.1.0/24"]`
	result := ApplyTable(input)
	if !strings.Contains(result, "10.0.0.0/24") || !strings.Contains(result, "10.0.1.0/24") {
		t.Errorf("primitive array values missing:\n%s", result)
	}
}

// VALIDATES: table pipe integrates correctly in the pipe chain.
// PREVENTS: table output breaking downstream operators.
func TestApplyPipesTable(t *testing.T) {
	input := `[{"state":"established"},{"state":"idle"}]`
	ops := []pipeOp{
		{kind: pipeTable},
		{kind: pipeMatch, arg: "established"},
		{kind: pipeCount},
	}

	result, err := ApplyPipes(input, ops, nil, nil)
	if err != "" {
		t.Fatalf("unexpected error: %s", err)
	}
	// Table renders "established" in one data row → match finds it → count = {"count":1}.
	if strings.TrimSpace(result) != `{"count":1}` {
		t.Errorf("table | match | count = %q, want %q", strings.TrimSpace(result), `{"count":1}`)
	}
}

// VALIDATES: realistic BGP peer list renders correctly as table.
// PREVENTS: regressions in real-world output formatting.
func TestApplyTableBGPPeerList(t *testing.T) {
	input := `[
		{"address":"192.168.1.2","remote-as":65002,"state":"established","routes-received":45},
		{"address":"10.0.0.1","remote-as":65003,"state":"idle","routes-received":0},
		{"address":"172.16.0.5","remote-as":65004,"state":"established","routes-received":128}
	]`
	result := ApplyTable(input)
	t.Logf("BGP peer list table:\n%s", result)

	// Verify structure.
	if !strings.Contains(result, "address") {
		t.Error("missing 'address' column header")
	}
	if !strings.Contains(result, "├") {
		t.Error("missing header separator")
	}
	if !strings.Contains(result, "192.168.1.2") {
		t.Error("missing peer address")
	}
	if !strings.Contains(result, "65002") {
		t.Error("missing peer AS number")
	}

	// All lines should have same width (aligned).
	lines := strings.Split(strings.TrimRight(result, "\n"), "\n")
	width := len([]rune(lines[0]))
	for i, line := range lines[1:] {
		if len([]rune(line)) != width {
			t.Errorf("line %d width mismatch: %d != %d", i+1, len([]rune(line)), width)
		}
	}
}

// VALIDATES: nested capabilities render as sub-table.
// PREVENTS: nested BGP data flattened or lost.
func TestApplyTableBGPCapabilities(t *testing.T) {
	input := `{
		"peer":"192.168.1.2",
		"state":"established",
		"negotiated":{"asn4":true,"extended-message":true}
	}`
	result := ApplyTable(input)
	t.Logf("BGP capabilities table:\n%s", result)

	// Should have nested table for "negotiated".
	if strings.Count(result, "┌") < 2 {
		t.Error("expected nested table (at least 2 top-left corners)")
	}
	if !strings.Contains(result, "asn4") {
		t.Error("nested key 'asn4' missing")
	}
}

// VALIDATES: text mode renders space-aligned columns without box-drawing.
// PREVENTS: box-drawing characters appearing in text output.
func TestApplyTextRecord(t *testing.T) {
	input := `{"count":3}`
	result := applyTableStyled(input, tableStyle{plain: true})

	if strings.Contains(result, "┌") || strings.Contains(result, "│") || strings.Contains(result, "─") {
		t.Errorf("text mode should have no box-drawing characters:\n%s", result)
	}
	if !strings.Contains(result, "count") || !strings.Contains(result, "3") {
		t.Errorf("expected count and 3 in output:\n%s", result)
	}
	// Should be "count  3\n" — key and value separated by spaces.
	if strings.TrimSpace(result) != "count  3" {
		t.Errorf("got %q, want %q", strings.TrimSpace(result), "count  3")
	}
}

// VALIDATES: text mode renders array of objects as space-aligned columns.
// PREVENTS: missing headers or misaligned columns in text mode.
func TestApplyTextArray(t *testing.T) {
	input := `[{"name":"a","value":1},{"name":"b","value":2}]`
	result := applyTableStyled(input, tableStyle{plain: true})

	if strings.Contains(result, "┌") || strings.Contains(result, "│") {
		t.Errorf("text mode should have no box-drawing:\n%s", result)
	}

	lines := strings.Split(strings.TrimRight(result, "\n"), "\n")
	// header + 2 data rows = 3 lines (no borders)
	if len(lines) != 3 {
		t.Fatalf("expected 3 lines, got %d:\n%s", len(lines), result)
	}
	// Header line.
	if !strings.Contains(lines[0], "name") || !strings.Contains(lines[0], "value") {
		t.Errorf("missing headers: %q", lines[0])
	}
	// Data rows.
	if !strings.Contains(lines[1], "a") {
		t.Errorf("missing first data row: %q", lines[1])
	}
	if !strings.Contains(lines[2], "b") {
		t.Errorf("missing second data row: %q", lines[2])
	}
}

// VALIDATES: text mode non-JSON input passes through unchanged.
// PREVENTS: crash on non-JSON input to text formatter.
func TestApplyTextNonJSON(t *testing.T) {
	input := "this is not json"
	result := applyTableStyled(input, tableStyle{plain: true})
	if result != input {
		t.Errorf("non-JSON should pass through, got %q", result)
	}
}

// VALIDATES: count | table renders count as a nice key-value table.
// PREVENTS: count output not being displayable by table pipe.
func TestApplyPipesCountThenTable(t *testing.T) {
	input := `[{"name":"a"},{"name":"b"},{"name":"c"}]`
	ops := []pipeOp{
		{kind: pipeCount},
		{kind: pipeTable},
	}

	result, err := ApplyPipes(input, ops, nil, nil)
	if err != "" {
		t.Fatalf("unexpected error: %s", err)
	}
	// count → {"count":3} → table renders as key-value record.
	if !strings.Contains(result, "count") || !strings.Contains(result, "3") {
		t.Errorf("expected count table with 3:\n%s", result)
	}
	if !strings.Contains(result, "┌") {
		t.Errorf("expected box-drawing table:\n%s", result)
	}
}

// VALIDATES: count | text renders count as plain text.
// PREVENTS: count output not rendering in text mode.
func TestApplyPipesCountThenText(t *testing.T) {
	input := `[{"name":"a"},{"name":"b"},{"name":"c"}]`
	ops := []pipeOp{
		{kind: pipeCount},
		{kind: pipeText},
	}

	result, err := ApplyPipes(input, ops, nil, nil)
	if err != "" {
		t.Fatalf("unexpected error: %s", err)
	}
	if strings.Contains(result, "┌") || strings.Contains(result, "│") {
		t.Errorf("text mode should have no box-drawing:\n%s", result)
	}
	if strings.TrimSpace(result) != "count  3" {
		t.Errorf("got %q, want %q", strings.TrimSpace(result), "count  3")
	}
}

// renderThroughPipes runs input through the pipe pipeline the CLI uses. The
// declared column order is then resolved the way an operator's command resolves
// it. The command string is what resolves it, and that string is captured when
// the formatter is built.
func renderThroughPipes(t *testing.T, input, payload string) string {
	t.Helper()
	_, format, errMsg := processPipesChecked(input)
	if errMsg != "" {
		t.Fatalf("ProcessPipesChecked(%q): %s", input, errMsg)
	}
	return format(payload)
}

// headerFields returns the column names of the first rendered row.
func headerFields(t *testing.T, rendered string) []string {
	t.Helper()
	for line := range strings.SplitSeq(rendered, "\n") {
		line = strings.Map(func(r rune) rune {
			if strings.ContainsRune("│┌┐└┘├┤┬┴┼─", r) {
				return ' '
			}
			return r
		}, line)
		if strings.TrimSpace(line) == "" {
			continue
		}
		return strings.Fields(line)
	}
	t.Fatalf("no header row in %q", rendered)
	return nil
}

// recordFieldOrder returns the key column of each row in a vertical key-value
// text or table rendering.
func recordFieldOrder(t *testing.T, rendered string) []string {
	t.Helper()
	var keys []string
	for line := range strings.SplitSeq(rendered, "\n") {
		line = strings.Map(func(r rune) rune {
			if strings.ContainsRune("│┌┐└┘├┤┬┴┼─", r) {
				return ' '
			}
			return r
		}, line)
		fields := strings.Fields(line)
		if len(fields) > 0 {
			keys = append(keys, fields[0])
		}
	}
	if len(keys) == 0 {
		t.Fatalf("no key-value rows in %q", rendered)
	}
	return keys
}

// VALIDATES: declared columns render in the declared order, not alphabetically (AC-1).
// PREVENTS: a registration that is resolved and then ignored by the renderer.
//
// The declared order is deliberately NOT the alphabetical one: an order that
// happens to be alphabetical would pass with the feature deleted.
func TestRenderListDeclaredOrder(t *testing.T) {
	ResetColumnsForTest()
	t.Cleanup(ResetColumnsForTest)
	RegisterColumns([]string{"show test peers"}, ColumnOrder{"state", "address", "uptime", "remote-as"})

	payload := `{"peers":[{"address":"192.0.2.1","remote-as":65001,"state":"established","uptime":"1h0m0s"},{"address":"192.0.2.2","remote-as":65002,"state":"idle","uptime":"0s"}]}`
	want := []string{"state", "address", "uptime", "remote-as"}

	for _, input := range []string{"show test peers | text", "show test peers | table"} {
		got := headerFields(t, renderThroughPipes(t, input, payload))
		if !slices.Equal(got, want) {
			t.Errorf("%q header = %v, want %v", input, got, want)
		}
	}
}

// VALIDATES: a key no order names still renders, after the declared ones,
// alphabetically (AC-2).
// PREVENTS: ordering turning into column selection, where a hidden field reads
// as an absent field.
func TestRenderListUndeclaredKeysFollowAlphabetically(t *testing.T) {
	ResetColumnsForTest()
	t.Cleanup(ResetColumnsForTest)
	RegisterColumns([]string{"show test peers"}, ColumnOrder{"state", "address"})

	payload := `{"peers":[{"address":"192.0.2.1","description":"transit","state":"established","uptime":"1h0m0s"},{"address":"192.0.2.2","description":"peering","state":"idle","uptime":"0s"}]}`
	want := []string{"state", "address", "description", "uptime"}

	got := headerFields(t, renderThroughPipes(t, "show test peers | text", payload))
	if !slices.Equal(got, want) {
		t.Errorf("header = %v, want %v", got, want)
	}
}

// VALIDATES: a command that declares nothing renders exactly as before (AC-3).
// PREVENTS: the change reaching a command that never opted in.
func TestRenderListNoDeclarationUnchanged(t *testing.T) {
	ResetColumnsForTest()
	t.Cleanup(ResetColumnsForTest)
	RegisterColumns([]string{"show test peers"}, ColumnOrder{"state", "address"})

	payload := `{"peers":[{"address":"192.0.2.1","description":"transit","state":"established","uptime":"1h0m0s"},{"address":"192.0.2.2","description":"peering","state":"idle","uptime":"0s"}]}`

	if got, want := renderThroughPipes(t, "show other peers | table", payload), ApplyTable(payload); got != want {
		t.Errorf("undeclared command rendered %q, want the alphabetical rendering %q", got, want)
	}
	got := headerFields(t, renderThroughPipes(t, "show other peers | text", payload))
	want := []string{"address", "description", "state", "uptime"}
	if !slices.Equal(got, want) {
		t.Errorf("header = %v, want the alphabetical %v", got, want)
	}
}

// VALIDATES: the key-value record form honors the declared order too.
// PREVENTS: `show bgp`'s outer record staying alphabetical while its
// peer rows are ordered.
func TestRenderRecordDeclaredOrder(t *testing.T) {
	ResetColumnsForTest()
	t.Cleanup(ResetColumnsForTest)
	RegisterColumns([]string{"show test status"}, ColumnOrder{"router-id", "uptime", "local-as"})

	payload := `{"status":{"local-as":65000,"router-id":"192.0.2.254","uptime":"2h0m0s"}}`
	rendered := renderThroughPipes(t, "show test status | text", payload)

	var keys []string
	for line := range strings.SplitSeq(strings.TrimSpace(rendered), "\n") {
		fields := strings.Fields(line)
		if len(fields) > 0 {
			keys = append(keys, fields[0])
		}
	}
	want := []string{"router-id", "uptime", "local-as"}
	if !slices.Equal(keys, want) {
		t.Errorf("record keys = %v, want %v", keys, want)
	}
}

// VALIDATES: a declared name the payload does not carry produces no column (AC-6, R-4).
// PREVENTS: an empty placeholder column when a plugin that owns some keys is absent.
func TestDeclaredColumnUnknownKeyIsInert(t *testing.T) {
	ResetColumnsForTest()
	t.Cleanup(ResetColumnsForTest)
	RegisterColumns([]string{"show test peers"}, ColumnOrder{"state", "routes-sent", "address"})

	payload := `{"peers":[{"address":"192.0.2.1","description":"transit","state":"established"},{"address":"192.0.2.2","description":"peering","state":"idle"}]}`
	rendered := renderThroughPipes(t, "show test peers | text", payload)

	got := headerFields(t, rendered)
	want := []string{"state", "address", "description"}
	if !slices.Equal(got, want) {
		t.Errorf("header = %v, want %v", got, want)
	}
	if strings.Contains(rendered, "routes-sent") {
		t.Errorf("a declared name absent from the payload created a column: %q", rendered)
	}
}

// VALIDATES: the map-of-maps rendering orders its child columns.
// PREVENTS: `show bgp peer list`, whose answer is peers indexed by address,
// staying alphabetical while every other shape is ordered.
func TestRenderMapOfMapsDeclaredOrder(t *testing.T) {
	ResetColumnsForTest()
	t.Cleanup(ResetColumnsForTest)
	RegisterColumns([]string{"show test peers"}, ColumnOrder{"name", "group", "remote-as", "state", "uptime"})

	payload := `{"peers":{"192.0.2.1":{"group":"transit","name":"peer1","remote-as":65001,"state":"established","uptime":"1h0m0s"},"192.0.2.2":{"group":"peering","name":"peer2","remote-as":65002,"state":"idle","uptime":"0s"}}}`
	got := headerFields(t, renderThroughPipes(t, "show test peers | text", payload))
	want := []string{"name", "group", "remote-as", "state", "uptime"}
	if !slices.Equal(got, want) {
		t.Errorf("header = %v, want %v", got, want)
	}
}

// VALIDATES: a command that declares one order per record shape gets each shape
// ordered by the declaration that names it.
// PREVENTS: `show bgp`'s two shapes fighting over "uptime", which one
// flat list cannot resolve because the key sits sixth in the outer record and
// seventh in a peer row.
func TestRenderPicksOrderMatchingTheRecordShape(t *testing.T) {
	ResetColumnsForTest()
	t.Cleanup(ResetColumnsForTest)
	RegisterColumns([]string{"show test summary"},
		ColumnOrder{"address", "state", "uptime"},
		ColumnOrder{"router-id", "local-as", "uptime", "peers"},
	)

	payload := `{"summary":{"local-as":65000,"peers":[{"address":"192.0.2.1","state":"established","uptime":"1h0m0s"}],"router-id":"192.0.2.254","uptime":"2h0m0s"}}`
	rendered := renderThroughPipes(t, "show test summary | text", payload)

	outerBlock, peerBlock, found := strings.Cut(rendered, "\n\npeers:\n")
	if !found {
		t.Fatalf("missing peers section heading below scalar block:\n%q", rendered)
	}
	outer := recordFieldOrder(t, outerBlock)
	wantOuter := []string{"router-id", "local-as", "uptime"}
	if !slices.Equal(outer, wantOuter) {
		t.Errorf("outer record keys = %v, want %v", outer, wantOuter)
	}
	peerKeys := recordFieldOrder(t, peerBlock)
	wantPeer := []string{"address", "state", "uptime"}
	if !slices.Equal(peerKeys, wantPeer) {
		t.Errorf("peer record keys = %v, want %v", peerKeys, wantPeer)
	}
}

// VALIDATES: AC-5, A-3. `| peers` renders the peer rows as a table.
// PREVENTS: the rows arriving as one cell. `display peers` answers a single-key
// map whose value is an array, which renderValue unwraps into rows. A change to
// that unwrapping would render the whole array in one box.
func TestPeersAliasRendersRows(t *testing.T) {
	resetAliasTables(t)

	RegisterAliases([]string{"show bgp"}, Alias{Name: "peers", Expansion: "display peers"})
	RegisterColumns([]string{"show bgp"},
		ColumnOrder{"address", "state", "uptime"},
		ColumnOrder{"router-id", "local-as", "peers"},
	)

	const payload = `{"router-id":"192.0.2.254","local-as":65000,"peers-configured":2,` +
		`"peers":[{"address":"192.0.2.1","state":"established","uptime":"1h0m0s"},` +
		`{"address":"192.0.2.2","state":"idle","uptime":"0s"}]}`

	rendered := renderThroughPipes(t, "show bgp | peers | text", payload)

	header := headerFields(t, rendered)
	if len(header) > 0 && header[0] == "peers" {
		header = header[1:]
	}
	want := []string{"address", "state", "uptime"}
	if !slices.Equal(header, want) {
		t.Errorf("the peer rows did not render as a table: header = %v, want %v", header, want)
	}
	for _, row := range []string{"192.0.2.1", "192.0.2.2"} {
		if !strings.Contains(rendered, row) {
			t.Errorf("peer row %s is missing: %q", row, rendered)
		}
	}
	for _, dropped := range []string{"192.0.2.254", "65000", "peers-configured"} {
		if strings.Contains(rendered, dropped) {
			t.Errorf("%q survived an alias that asked for the rows alone: %q", dropped, rendered)
		}
	}
}

// VALIDATES: AC-6. `| summary` renders the aggregate fields, and the peer rows
// are absent.
// PREVENTS: the alias selecting the aggregates and leaving the rows beside
// them, which is what a selection that names no field does to a record.
func TestSummaryAliasDropsRows(t *testing.T) {
	resetAliasTables(t)

	RegisterAliases([]string{"show bgp"}, Alias{
		Name:      "summary",
		Expansion: "display router-id local-as uptime peers-configured peers-established",
	})

	const payload = `{"router-id":"192.0.2.254","local-as":65000,"uptime":"2h0m0s",` +
		`"peers-configured":2,"peers-established":1,` +
		`"peers":[{"address":"192.0.2.1","state":"established"}]}`

	rendered := renderThroughPipes(t, "show bgp | summary | text", payload)

	for _, kept := range []string{"192.0.2.254", "65000", "2h0m0s"} {
		if !strings.Contains(rendered, kept) {
			t.Errorf("the aggregate value %s is missing: %q", kept, rendered)
		}
	}
	if strings.Contains(rendered, "192.0.2.1") {
		t.Errorf("a peer row survived an alias that asked for the aggregates alone: %q", rendered)
	}
	// "peers" is a prefix of two aggregate keys. The row array is therefore
	// looked for by the key on its own line, never by the word anywhere.
	for line := range strings.SplitSeq(rendered, "\n") {
		fields := strings.Fields(line)
		if len(fields) > 0 && fields[0] == "peers" {
			t.Errorf("the peers array survived: %q", rendered)
		}
	}
}

// TestTableBuffersAndSaysSo checks the one limit R-6 of
// spec-streaming-answer-protocol accepts, and checks where it is paid.
//
// Two halves, because a limit nobody measured is a comment. The first half
// measures the mechanism: a column is as wide as its widest cell, so the LAST
// row decides the FIRST line and no line of a table can be written before the
// answer ends. The second half holds the record path to the other side of that
// bargain: `| table` changes no record and collects none, so the cost is the
// renderer's alone and an operator can see where it goes.
//
// VALIDATES: R-6, the buffering is deliberate, named, and paid in one place.
// PREVENTS: two collections of the same answer -- a record stage that gathers
// rows for a renderer that gathers them again -- and a consumer that streams a
// table's lines with widths decided by the rows that happened to arrive first.
func TestTableBuffersAndSaysSo(t *testing.T) {
	firstLine := func(rendered string) string {
		line, _, _ := strings.Cut(rendered, "\n")
		return line
	}
	narrow := ApplyTable(`[{"state":"up"},{"state":"up"}]`)
	wide := ApplyTable(`[{"state":"up"},{"state":"idle-for-a-very-long-time"}]`)
	if firstLine(narrow) == firstLine(wide) {
		t.Errorf("the first line did not change with the last row, so a table would not need every row:\n%q\n%q", narrow, wide)
	}

	for _, chain := range []string{"show test rows | table", "show test rows | text"} {
		produced, consumed := 0, 0
		records := func(yield func(rpc.Record) bool) {
			for i := range 5 {
				var b textbuf.Buffer
				b.Str(`{"row":`).Int(int64(i)).Str(`}`)
				produced++
				if !yield(rpc.Record{Item: json.RawMessage(b.String())}) {
					return
				}
			}
		}
		for record := range applyRecordsForTest(t, chain, records) {
			consumed++
			if produced != consumed {
				t.Errorf("%q had produced %d records when it answered record %d: the record stage is collecting them for the renderer", chain, produced, consumed)
			}
			want := textbuf.StrIntStr(`{"row":`, int64(consumed-1), `}`)
			if string(record.Item) != want {
				t.Errorf("%q answered record %d as %q, want %q unchanged", chain, consumed, record.Item, want)
			}
		}
		if consumed != produced {
			t.Errorf("%q answered %d of %d records", chain, consumed, produced)
		}
	}
}

// TestApplyTableNullIsEmptyNotGoNil checks that a command answering with a JSON
// null renders as the empty marker on a human-facing surface, and that no Go
// zero value reaches an operator. The method: render the three spellings of an
// answer that carries nothing and require one marker for all three.
//
// VALIDATES: a JSON null renders as "(empty)" through table and text.
// PREVENTS: renderValue falling through to fmt.Sprint and printing "<nil>" for
// every request-style command that succeeds with no payload (owner directive,
// 2026-08-21: returning nil is fine, printing it is not).
func TestApplyTableNullIsEmptyNotGoNil(t *testing.T) {
	for _, input := range []string{"null", "{}", "[]"} {
		t.Run(input, func(t *testing.T) {
			styled := applyTableStyled(input, tableStyle{})
			plain := applyTableStyled(input, tableStyle{plain: true})

			for name, got := range map[string]string{"table": styled, "text": plain} {
				if got != emptyMarker {
					t.Errorf("%s of %s: got %q, want %q", name, input, got, emptyMarker)
				}
				if strings.Contains(got, "<nil>") {
					t.Errorf("%s of %s leaked a Go zero value to an operator: %q", name, input, got)
				}
			}
		})
	}
}

// VALIDATES: a single-object list renders vertically as key-value rows in both
// table and text modes, keeping declared column order and labels.
// PREVENTS: wide single-row columnar tables when one item is selected.
func TestRenderSingleObjectListRendersVertically(t *testing.T) {
	ResetColumnsForTest()
	restoreLabels := tableColumnLabels.emptyForTest()
	t.Cleanup(func() {
		restoreLabels()
		ResetColumnsForTest()
	})
	RegisterColumns([]string{"show test stats"}, ColumnOrder{"address", "state", "updates-received"})
	RegisterTableColumnLabels([]string{"show test stats"}, map[string]string{
		"address": "Neighbor",
		"state":   "State",
	})

	payload := `{"peers":[{"address":"192.0.2.1","state":"established","updates-received":42}]}`

	textOut := renderThroughPipes(t, "show test stats | text", payload)
	wantText := "Neighbor          192.0.2.1\nState             established\nupdates-received  42\n"
	if textOut != wantText {
		t.Errorf("single-item text =\n%q\nwant:\n%q", textOut, wantText)
	}

	tableOut := renderThroughPipes(t, "show test stats | table", payload)
	// Vertical key-value box has no column-header separator row (├...┤).
	if strings.Contains(tableOut, "├") {
		t.Errorf("single-item table drew a columnar header separator:\n%s", tableOut)
	}
	lines := strings.Split(strings.TrimRight(tableOut, "\n"), "\n")
	// top border + 3 key-value rows + bottom border = 5 lines.
	if len(lines) != 5 {
		t.Fatalf("single-item table had %d lines, want 5:\n%s", len(lines), tableOut)
	}
	if !strings.Contains(lines[1], "Neighbor") || !strings.Contains(lines[1], "192.0.2.1") {
		t.Errorf("line 1 = %q, want Neighbor and 192.0.2.1", lines[1])
	}
	if !strings.Contains(lines[2], "State") || !strings.Contains(lines[2], "established") {
		t.Errorf("line 2 = %q, want State and established", lines[2])
	}
	if !strings.Contains(lines[3], "updates-received") || !strings.Contains(lines[3], "42") {
		t.Errorf("line 3 = %q, want updates-received and 42", lines[3])
	}
}

// VALIDATES: a record holding scalar fields beside a nested list renders its
// scalar block above and the list full-width below under a "<key>:" heading,
// in both text and table modes, with multi-item lists columnar and single-item
// lists vertical.
// PREVENTS: the longest scalar key indenting every line of the peer table or
// stretching the outer box in | table to the full width of the nested list.
func TestRenderRecordPlacesNestedListFullWidthBelowScalars(t *testing.T) {
	ResetColumnsForTest()
	t.Cleanup(ResetColumnsForTest)
	RegisterColumns([]string{"show test overview"},
		ColumnOrder{"address", "state"},
		ColumnOrder{"router-id", "peer-outgoing-buffer-bytes", "peers"},
	)

	twoPeers := `{"router-id":"192.0.2.254","peer-outgoing-buffer-bytes":8192,` +
		`"peers":[{"address":"192.0.2.1","state":"established"},{"address":"192.0.2.2","state":"idle"}]}`

	textOut := renderThroughPipes(t, "show test overview | text", twoPeers)
	wantText := "router-id                   192.0.2.254\n" +
		"peer-outgoing-buffer-bytes  8192\n" +
		"\n" +
		"peers:\n" +
		"address    state\n" +
		"192.0.2.1  established\n" +
		"192.0.2.2  idle\n"
	if textOut != wantText {
		t.Errorf("mixed record text =\n%q\nwant:\n%q", textOut, wantText)
	}

	tableOut := renderThroughPipes(t, "show test overview | table", twoPeers)
	// Two separate boxes: one narrow scalar box above, one peer table below.
	if got := strings.Count(tableOut, "┌"); got != 2 {
		t.Errorf("mixed record table had %d top-left borders, want 2:\n%s", got, tableOut)
	}
	if !strings.Contains(tableOut, "\n\npeers:\n┌") {
		t.Errorf("mixed record table did not place peers box under heading:\n%s", tableOut)
	}

	onePeer := `{"router-id":"192.0.2.254","peer-outgoing-buffer-bytes":8192,` +
		`"peers":[{"address":"192.0.2.1","state":"established"}]}`
	onePeerText := renderThroughPipes(t, "show test overview | text", onePeer)
	wantOnePeerText := "router-id                   192.0.2.254\n" +
		"peer-outgoing-buffer-bytes  8192\n" +
		"\n" +
		"peers:\n" +
		"address  192.0.2.1\n" +
		"state    established\n"
	if onePeerText != wantOnePeerText {
		t.Errorf("mixed record with 1 peer text =\n%q\nwant:\n%q", onePeerText, wantOnePeerText)
	}
}

// VALIDATES: edge cases of mixed-record and single-object-list rendering:
// nested maps/lists with aligned box widths, zero-scalar multi-list records,
// empty lists staying in the scalar block, outer vs nested heading scope,
// empty/pipe-only single-element arrays, and unchanged structured formats.
// PREVENTS: ragged boxes, leading blank lines, heading leaks onto outer keys,
// or regressions in json/yaml/ndjson/raw output.
func TestRenderLayoutEdgeCases(t *testing.T) {
	t.Run("single-object with nested map and nested lists aligns boxes", func(t *testing.T) {
		payload := `[{"name":"mrt","meta":{"kind":"internal"},"commands":[{"name":"dump","desc":"write"}],` +
			`"events":[{"type":"a","v":1},{"type":"b","v":2}]}]`
		textOut := applyTableStyled(payload, tableStyle{plain: true})
		if !strings.Contains(textOut, "\n\ncommands:\n") || !strings.Contains(textOut, "\n\nevents:\n") {
			t.Errorf("nested lists missing section headings:\n%q", textOut)
		}
		if !strings.Contains(textOut, "desc  write") {
			t.Errorf("nested 1-item list did not render vertically:\n%q", textOut)
		}
		if !strings.Contains(textOut, "type  v\na     1\nb     2\n") {
			t.Errorf("nested 2-item list did not render columnar:\n%q", textOut)
		}

		tableOut := applyTableStyled(payload, tableStyle{})
		// Check each box-drawn block has uniform rune width on all its lines.
		var blockWidth int
		for line := range strings.SplitSeq(tableOut, "\n") {
			if strings.HasPrefix(line, "┌") {
				blockWidth = len([]rune(line))
				continue
			}
			if strings.HasPrefix(line, "│") || strings.HasPrefix(line, "├") || strings.HasPrefix(line, "└") {
				if got := len([]rune(line)); got != blockWidth {
					t.Errorf("box line width %d != %d: %q\nfull:\n%s", got, blockWidth, line, tableOut)
				}
			}
		}
	})

	t.Run("zero scalars with two lists has no leading blank line", func(t *testing.T) {
		payload := `{"alpha":[{"k":"1"}],"beta":[{"k":"2"},{"k":"3"}]}`
		got := applyTableStyled(payload, tableStyle{plain: true})
		want := "alpha:\nk  1\n\nbeta:\nk\n2\n3\n"
		if got != want {
			t.Errorf("got:\n%q\nwant:\n%q", got, want)
		}
	})

	t.Run("empty list stays in scalar block", func(t *testing.T) {
		payload := `{"router-id":"192.0.2.1","peers":[]}`
		got := applyTableStyled(payload, tableStyle{plain: true})
		want := "peers      \nrouter-id  192.0.2.1\n"
		if got != want {
			t.Errorf("got:\n%q\nwant:\n%q", got, want)
		}
	})

	t.Run("shared key uses raw name on outer record and heading on 1-item list", func(t *testing.T) {
		ResetColumnsForTest()
		restoreLabels := tableColumnLabels.emptyForTest()
		t.Cleanup(func() {
			restoreLabels()
			ResetColumnsForTest()
		})
		RegisterTableColumnLabels([]string{"show test shared"}, map[string]string{"local-as": "Local AS"})
		payload := `{"local-as":65000,"peers":[{"local-as":65001}]}`
		got := renderThroughPipes(t, "show test shared | text", payload)
		want := "local-as  65000\n\npeers:\nLocal AS  65001\n"
		if got != want {
			t.Errorf("got:\n%q\nwant:\n%q", got, want)
		}
	})

	t.Run("empty or pipe-only single-object array returns empty marker", func(t *testing.T) {
		for _, payload := range []string{`[{}]`, `[{"pipe":{"match":"x"}}]`} {
			if got := applyTableStyled(payload, tableStyle{plain: true}); got != emptyMarker {
				t.Errorf("%s text = %q, want %q", payload, got, emptyMarker)
			}
			if got := applyTableStyled(payload, tableStyle{}); got != emptyMarker {
				t.Errorf("%s table = %q, want %q", payload, got, emptyMarker)
			}
		}
	})

	t.Run("structured formats stay unchanged for mixed and single-item payloads", func(t *testing.T) {
		payload := `{"router-id":"192.0.2.254","peers":[{"address":"192.0.2.1","state":"established"}]}`
		if got := renderThroughPipes(t, "show test overview | raw", payload); got != payload {
			t.Errorf("| raw changed: got %q, want %q", got, payload)
		}
		if got := renderThroughPipes(t, "show test overview | json", payload); got != applyJSON(payload, jsonPretty) {
			t.Errorf("| json changed: got %q", got)
		}
		if got := renderThroughPipes(t, "show test overview | yaml", payload); got != applyYAML(payload) {
			t.Errorf("| yaml changed: got %q", got)
		}
		if got := renderThroughPipes(t, "show test overview | ndjson", payload); got != applyNDJSON(payload) {
			t.Errorf("| ndjson changed: got %q", got)
		}
	})
}
