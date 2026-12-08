// Design: docs/architecture/api/commands.md — CLI pipe operators
// Related: pipe_where_sort.go — field-aware where, exclude, and sort operators

package command

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestWhereParsingAndValidation checks valid 3-token, compact 1-token, and
// quoted where syntax, and rejects $it, closures, bad arity, and bad regexes.
// VALIDATES: | where accepts all 8 comparison operators in spaced and compact forms.
// PREVENTS: $it or closure expressions, malformed regexes, or oversized patterns reaching execution.
func TestWhereParsingAndValidation(t *testing.T) {
	t.Parallel()

	valid := []string{
		"show test | where state == established",
		"show test | where state = established",
		"show test | where state != idle",
		"show test | where name ~ ^edge-[0-9]+$",
		"show test | where prefixes > 100",
		"show test | where prefixes < 50",
		"show test | where prefixes >= 10",
		"show test | where prefixes <= 20",
		"show test | where state==established",
		"show test | where remote-as>=65000",
		"show test | where attributes.local-pref >= 200",
		`show test | where description == "link down"`,
		`show test | where description ~ "peer [0-9]+"`,
	}
	for _, line := range valid {
		_, ops := ParsePipe(line)
		if msg := ValidatePipes(ops); msg != "" {
			t.Errorf("ValidatePipes(%q) = %q, want valid", line, msg)
		}
	}

	invalid := []struct {
		name string
		line string
		want string
	}{
		{name: "missing args", line: "show test | where", want: "requires"},
		{name: "two args", line: "show test | where state ==", want: "<field> <op> <value>"},
		{name: "extra trailing words", line: "show test | where state == up extra", want: "extra words"},
		{name: "dollar it", line: "show test | where $it.state == up", want: "$it or closure"},
		{name: "closure braces", line: "show test | where {|r| $r.state == up}", want: "$it or closure"},
		{name: "unknown operator", line: "show test | where state eq up", want: "does not recognize operator"},
		{name: "compact bare bang", line: "show test | where state!up", want: "<field> <op> <value>"},
		{name: "bad dot path", line: "show test | where a..b == 1", want: "empty segments"},
		{name: "invalid regex", line: "show test | where name ~ [unclosed", want: "invalid regular expression"},
		{name: "regex injection close paren", line: "show test | where name ~ foo)(bar", want: "invalid regular expression"},
		{name: "regex over 256 bytes", line: "show test | where name ~ " + strings.Repeat("a", 257), want: "256 bytes"},
	}
	for _, tc := range invalid {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, ops := ParsePipe(tc.line)
			msg := ValidatePipes(ops)
			if msg == "" {
				t.Fatalf("ValidatePipes(%q) succeeded, want error containing %q", tc.line, tc.want)
			}
			if !strings.Contains(msg, tc.want) {
				t.Errorf("ValidatePipes(%q) = %q, want substring %q", tc.line, msg, tc.want)
			}
		})
	}
}

// TestWhereOperatorsNumericDurationNestedAndMissing verifies all 8 where
// comparison operators over strings, exact 64-bit integers, floats, durations,
// nested dot paths, route attributes fallback, and missing/null fields.
// VALIDATES: AC-3 exact 64-bit precision, duration comparisons, RE2 ~, and null handling.
// PREVENTS: float64 precision loss on 64-bit integers or false matches on missing/null fields.
func TestWhereOperatorsNumericDurationNestedAndMissing(t *testing.T) {
	t.Parallel()

	payload := `{"rows":[
		{"name":"edge1","state":"established","as":65001,"big":9007199254740993,"u64":18446744073741824,"loss":1.5,"temp":-10,"uptime":"3d4h","attributes":{"local-pref":200,"med":10}},
		{"name":"edge2","state":"active","as":65002,"big":9007199254740992,"u64":18446744073741823,"loss":0.25,"temp":5,"uptime":"2h10m","attributes":{"local-pref":100,"med":50}},
		{"name":"CORE-3","state":"established","as":65003,"big":100,"u64":42,"loss":2.0,"temp":0,"uptime":"30s","attributes":{"local-pref":150,"med":20}},
		{"name":"edge4","state":null,"as":65004,"uptime":"5m"}
	]}`

	cases := []struct {
		name      string
		pipe      string
		wantNames []string
	}{
		{name: "eq single equals", pipe: "where state = established", wantNames: []string{"edge1", "CORE-3"}},
		{name: "eq double equals", pipe: "where state == active", wantNames: []string{"edge2"}},
		{name: "ne excludes null", pipe: "where state != established", wantNames: []string{"edge2"}},
		{name: "regex case insensitive", pipe: "where name ~ ^core-[0-9]+$", wantNames: []string{"CORE-3"}},
		{name: "regex alternation", pipe: `where name ~ "edge1|core-3"`, wantNames: []string{"edge1", "CORE-3"}},
		{name: "int64 above 2^53 precision", pipe: "where big > 9007199254740992", wantNames: []string{"edge1"}},
		{name: "int64 exact eq above 2^53", pipe: "where big == 9007199254740993", wantNames: []string{"edge1"}},
		{name: "uint64 precision boundary", pipe: "where u64 > 18446744073741823", wantNames: []string{"edge1"}},
		{name: "float comparison", pipe: "where loss >= 1.5", wantNames: []string{"edge1", "CORE-3"}},
		{name: "negative number", pipe: "where temp < 0", wantNames: []string{"edge1"}},
		{name: "duration days gt hours", pipe: "where uptime > 3h", wantNames: []string{"edge1"}},
		{name: "duration minutes le", pipe: "where uptime <= 5m", wantNames: []string{"CORE-3", "edge4"}},
		{name: "nested dot path", pipe: "where attributes.med < 30", wantNames: []string{"edge1", "CORE-3"}},
		{name: "attributes fallback", pipe: "where local-pref >= 150", wantNames: []string{"edge1", "CORE-3"}},
		{name: "compact syntax", pipe: "where as>=65003", wantNames: []string{"CORE-3", "edge4"}},
		{name: "missing field never matches", pipe: "where nonexistent != anything", wantNames: nil},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ops, err := parsePipeOps(tc.pipe)
			if err != nil {
				t.Fatalf("parsePipeOps(%q): %v", tc.pipe, err)
			}
			out, errMsg := ApplyPipes(payload, ops, nil, nil)
			if errMsg != "" {
				t.Fatalf("ApplyPipes(%q) error = %q", tc.pipe, errMsg)
			}
			gotNames := extractRowNames(t, out)
			if len(gotNames) != len(tc.wantNames) {
				t.Fatalf("ApplyPipes(%q) names = %v, want %v (raw=%s)", tc.pipe, gotNames, tc.wantNames, out)
			}
			for i := range gotNames {
				if gotNames[i] != tc.wantNames[i] {
					t.Errorf("ApplyPipes(%q) names[%d] = %q, want %q", tc.pipe, i, gotNames[i], tc.wantNames[i])
				}
			}
		})
	}
}

// TestExcludeNegatesMatch verifies | exclude keeps exactly the rows | match
// drops on JSON arrays, envelopes, rendered lines, and repeated chains.
// VALIDATES: AC-3 exact negation of | match across JSON rows and line output.
// PREVENTS: field-name leakage or mismatched case sensitivity between match and exclude.
func TestExcludeNegatesMatch(t *testing.T) {
	t.Parallel()

	payload := `{"peers":[
		{"name":"edge1","state":"established"},
		{"name":"edge2","state":"Idle"},
		{"name":"edge3","state":"active"}
	]}`

	matchOps, _ := parsePipeOps("match idle")
	excludeOps, _ := parsePipeOps("exclude idle")

	matched, msg := ApplyPipes(payload, matchOps, nil, nil)
	if msg != "" {
		t.Fatalf("match error: %s", msg)
	}
	excluded, msg := ApplyPipes(payload, excludeOps, nil, nil)
	if msg != "" {
		t.Fatalf("exclude error: %s", msg)
	}
	if got := extractRowNames(t, matched); len(got) != 1 || got[0] != "edge2" {
		t.Fatalf("match kept %v, want [edge2]", got)
	}
	if got := extractRowNames(t, excluded); len(got) != 2 || got[0] != "edge1" || got[1] != "edge3" {
		t.Fatalf("exclude kept %v, want [edge1 edge3]", got)
	}

	// Field name "state" must NOT trigger exclusion (only values are searched).
	fieldOps, _ := parsePipeOps("exclude state")
	kept, msg := ApplyPipes(payload, fieldOps, nil, nil)
	if msg != "" {
		t.Fatalf("exclude state error: %s", msg)
	}
	if got := extractRowNames(t, kept); len(got) != 3 {
		t.Fatalf("exclude state dropped rows based on field name: got %v", got)
	}

	// Chained excludes compose.
	chainOps, _ := parsePipeOps("exclude idle | exclude active")
	chained, msg := ApplyPipes(payload, chainOps, nil, nil)
	if msg != "" {
		t.Fatalf("chained exclude error: %s", msg)
	}
	if got := extractRowNames(t, chained); len(got) != 1 || got[0] != "edge1" {
		t.Fatalf("chained exclude kept %v, want [edge1]", got)
	}

	// After | text, exclude acts on rendered lines.
	lineOps, _ := parsePipeOps("text | exclude idle")
	lines, msg := ApplyPipes(payload, lineOps, nil, nil)
	if msg != "" {
		t.Fatalf("line exclude error: %s", msg)
	}
	if strings.Contains(strings.ToLower(lines), "idle") {
		t.Errorf("line exclude left idle line:\n%s", lines)
	}
	if !strings.Contains(lines, "edge1") || !strings.Contains(lines, "edge3") {
		t.Errorf("line exclude dropped non-matching lines:\n%s", lines)
	}
}

// TestSortStableNumericDurationAndMissingLast verifies ascending/descending
// sort stability, exact 64-bit numeric and duration ordering, missing/null
// fields sorted last, and invalid direction refusal.
// VALIDATES: AC-3 deterministic stable sorting with missing fields always last.
// PREVENTS: unstable tie-breaking, float64 precision loss, or missing fields sorting first on desc.
func TestSortStableNumericDurationAndMissingLast(t *testing.T) {
	t.Parallel()

	payload := `{"rows":[
		{"name":"r1","count":100,"uptime":"2h","big":18446744073741823,"group":"b"},
		{"name":"r2","count":20,"uptime":"3d4h","big":18446744073741824,"group":"a"},
		{"name":"r3","count":20,"uptime":"30s","big":50,"group":"a"},
		{"name":"r4","uptime":"5m","group":"c"},
		{"name":"r5","count":null,"uptime":"1d","group":"b"}
	]}`

	cases := []struct {
		name      string
		pipe      string
		wantNames []string
	}{
		{name: "numeric asc stable missing last", pipe: "sort count", wantNames: []string{"r2", "r3", "r1", "r4", "r5"}},
		{name: "numeric explicit asc", pipe: "sort count asc", wantNames: []string{"r2", "r3", "r1", "r4", "r5"}},
		{name: "numeric desc missing still last", pipe: "sort count desc", wantNames: []string{"r1", "r2", "r3", "r4", "r5"}},
		{name: "uint64 precision desc", pipe: "sort big desc", wantNames: []string{"r2", "r1", "r3", "r4", "r5"}},
		{name: "duration asc", pipe: "sort uptime", wantNames: []string{"r3", "r4", "r1", "r5", "r2"}},
		{name: "duration desc", pipe: "sort uptime desc", wantNames: []string{"r2", "r5", "r1", "r4", "r3"}},
		{name: "string asc stable", pipe: "sort group", wantNames: []string{"r2", "r3", "r1", "r5", "r4"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ops, err := parsePipeOps(tc.pipe)
			if err != nil {
				t.Fatalf("parsePipeOps(%q): %v", tc.pipe, err)
			}
			if msg := ValidatePipes(ops); msg != "" {
				t.Fatalf("ValidatePipes(%q) = %q", tc.pipe, msg)
			}
			out, errMsg := ApplyPipes(payload, ops, nil, nil)
			if errMsg != "" {
				t.Fatalf("ApplyPipes(%q) error = %q", tc.pipe, errMsg)
			}
			got := extractRowNames(t, out)
			if len(got) != len(tc.wantNames) {
				t.Fatalf("got %v, want %v", got, tc.wantNames)
			}
			for i := range got {
				if got[i] != tc.wantNames[i] {
					t.Errorf("pos %d: got %q, want %q (all=%v)", i, got[i], tc.wantNames[i], got)
				}
			}
		})
	}

	// Validation refusals for sort.
	badSorts := []string{
		"show test | sort",
		"show test | sort count sideways",
		"show test | sort count asc extra",
		"show test | sort a..b",
		"show test | sort count | sort uptime",
	}
	for _, line := range badSorts {
		_, ops := ParsePipe(line)
		if msg := ValidatePipes(ops); msg == "" {
			t.Errorf("ValidatePipes(%q) succeeded, want refusal", line)
		}
	}
}

func extractRowNames(t *testing.T, raw string) []string {
	t.Helper()
	var data any
	if err := decodePipeJSON(strings.NewReader(strings.TrimSpace(raw)), &data); err != nil {
		t.Fatalf("decode JSON %q: %v", raw, err)
	}
	rows, _, ok := rowsIn(data)
	if !ok {
		t.Fatalf("no rows found in %q", raw)
	}
	var names []string
	for _, row := range rows {
		if m, isMap := row.(map[string]any); isMap {
			if name, ok := m["name"].(string); ok {
				names = append(names, name)
			}
		}
	}
	return names
}

// TestJSONNumberPreservedThroughWhereAndSort ensures 64-bit integer tokens
// survive round-trip JSON marshaling without scientific notation.
// VALIDATES: json.Number fidelity in applyWhere and applySort output.
// PREVENTS: 9007199254740993 turning into 9.007199254740992e+15.
func TestJSONNumberPreservedThroughWhereAndSort(t *testing.T) {
	t.Parallel()

	payload := `{"rows":[{"id":18446744073741824},{"id":9007199254740993}]}`
	ops, _ := parsePipeOps("where id >= 9007199254740993 | sort id desc")
	out, msg := ApplyPipes(payload, ops, nil, nil)
	if msg != "" {
		t.Fatalf("ApplyPipes error: %s", msg)
	}
	if !strings.Contains(out, "18446744073741824") || !strings.Contains(out, "9007199254740993") {
		t.Fatalf("64-bit integer precision lost in output: %s", out)
	}
	var parsed map[string][]map[string]json.Number
	dec := json.NewDecoder(strings.NewReader(out))
	dec.UseNumber()
	if err := dec.Decode(&parsed); err != nil {
		t.Fatalf("re-decode failed: %v", err)
	}
	if parsed["rows"][0]["id"].String() != "18446744073741824" {
		t.Errorf("first sorted id = %s, want 18446744073741824", parsed["rows"][0]["id"])
	}
}
