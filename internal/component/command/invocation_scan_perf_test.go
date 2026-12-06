// Design: docs/architecture/api/commands.md -- single-scan invocation and dispatch-line performance.
// Related: invocation_scan.go -- plain-token slicing and quote decoding.
// Related: dispatch_line.go -- ReadDispatchLine without repeated scans.
// Related: column_order.go -- pre-split commandRegistry path segments.

package command

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// VALIDATES: ScanInvocation and ScanExecution preserve exact token decoding,
// quote handling, escape decoding, pipe boundary offsets, and error reporting
// after switching plain tokens to zero-copy string slicing.
// PREVENTS: plain-token slicing from altering quote boundaries, empty quoted
// words, backslash rules before vs after pipes, or unfinished-quote offsets.
func TestScanInvocationEquivalence(t *testing.T) {
	cases := []struct {
		name           string
		input          string
		wantInvTokens  []string
		wantInvPipeAt  int
		wantInvOpen    bool
		wantInvErr     error
		wantExecTokens []string
		wantExecPipeAt int
		wantExecErr    bool
	}{
		{
			name:           "empty string",
			input:          "",
			wantInvPipeAt:  -1,
			wantExecPipeAt: -1,
		},
		{
			name:           "whitespace only",
			input:          "   \t\n  ",
			wantInvPipeAt:  -1,
			wantExecPipeAt: -1,
		},
		{
			name:           "plain tokens with spaces and tabs",
			input:          "  show\tbgp   peer\tlist  ",
			wantInvTokens:  []string{"show", "bgp", "peer", "list"},
			wantInvPipeAt:  -1,
			wantExecTokens: []string{"show", "bgp", "peer", "list"},
			wantExecPipeAt: -1,
		},
		{
			name:           "empty quoted token",
			input:          `show "" peer`,
			wantInvTokens:  []string{"show", "", "peer"},
			wantInvPipeAt:  -1,
			wantExecTokens: []string{"show", "", "peer"},
			wantExecPipeAt: -1,
		},
		{
			name:           "adjacent quoted and plain runs join into one token",
			input:          `show ab"c d"ef tail`,
			wantInvTokens:  []string{"show", "abc def", "tail"},
			wantInvPipeAt:  -1,
			wantExecTokens: []string{"show", "abc def", "tail"},
			wantExecPipeAt: -1,
		},
		{
			name:           "all valid quoted escapes",
			input:          `show "a\"b\\c\nd\re\tf"`,
			wantInvTokens:  []string{"show", "a\"b\\c\nd\re\tf"},
			wantInvPipeAt:  -1,
			wantExecTokens: []string{"show", "a\"b\\c\nd\re\tf"},
			wantExecPipeAt: -1,
		},
		{
			name:           "quoted pipe stays part of word",
			input:          `show x "a|b"`,
			wantInvTokens:  []string{"show", "x", "a|b"},
			wantInvPipeAt:  -1,
			wantExecTokens: []string{"show", "x", "a|b"},
			wantExecPipeAt: -1,
		},
		{
			name:           "detached pipe splits command from chain",
			input:          `show x | count`,
			wantInvTokens:  []string{"show", "x", "|", "count"},
			wantInvPipeAt:  7,
			wantExecTokens: []string{"show", "x"},
			wantExecPipeAt: 7,
		},
		{
			name:           "attached pipe stops execution token before bar",
			input:          `show x|count`,
			wantInvTokens:  []string{"show", "x|count"},
			wantInvPipeAt:  6,
			wantExecTokens: []string{"show", "x"},
			wantExecPipeAt: 6,
		},
		{
			name:           "leading pipe leaves command tokens nil",
			input:          `| count`,
			wantInvTokens:  []string{"|", "count"},
			wantInvPipeAt:  0,
			wantExecTokens: nil,
			wantExecPipeAt: 0,
		},
		{
			name:           "backslash after pipe stays literal outside quotes",
			input:          `show x | match a\b`,
			wantInvTokens:  []string{"show", "x", "|", "match", `a\b`},
			wantInvPipeAt:  7,
			wantExecTokens: []string{"show", "x"},
			wantExecPipeAt: 7,
		},
		{
			name:           "backslash outside quotes before pipe is refused",
			input:          `show a\b | count`,
			wantInvPipeAt:  -1,
			wantInvErr:     ErrBackslashInInvocation,
			wantExecPipeAt: -1,
			wantExecErr:    true,
		},
		{
			name:           "undefined quoted escape is refused",
			input:          `show "a\q"`,
			wantInvPipeAt:  -1,
			wantInvErr:     ErrBackslashInInvocation,
			wantExecPipeAt: -1,
			wantExecErr:    true,
		},
		{
			name:           "error after pipe preserves recorded pipeAt",
			input:          `show x | "a\q"`,
			wantInvPipeAt:  7,
			wantInvErr:     ErrBackslashInInvocation,
			wantExecPipeAt: 7,
			wantExecErr:    true,
		},
		{
			name:           "unfinished quote keeps partial token in ScanInvocation and fails ScanExecution",
			input:          `show "partial`,
			wantInvTokens:  []string{"show", "partial"},
			wantInvPipeAt:  -1,
			wantInvOpen:    true,
			wantExecPipeAt: -1,
			wantExecErr:    true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tokens, pipeAt, quoteOpen, err := ScanInvocation(tc.input)
			if tc.wantInvErr != nil {
				require.ErrorIs(t, err, tc.wantInvErr)
				assert.Nil(t, tokens)
				assert.Equal(t, tc.wantInvPipeAt, pipeAt)
			} else {
				require.NoError(t, err)
				assert.Equal(t, tc.wantInvTokens, tokens)
				assert.Equal(t, tc.wantInvPipeAt, pipeAt)
				assert.Equal(t, tc.wantInvOpen, quoteOpen)
			}

			execTokens, execPipeAt, execErr := ScanExecution(tc.input)
			if tc.wantExecErr {
				require.Error(t, execErr)
				assert.Nil(t, execTokens)
				assert.Equal(t, tc.wantExecPipeAt, execPipeAt)
			} else {
				require.NoError(t, execErr)
				assert.Equal(t, tc.wantExecTokens, execTokens)
				assert.Equal(t, tc.wantExecPipeAt, execPipeAt)
			}
		})
	}
}

const largePlainCommandExtraTokens = 1500

func makeLargePlainCommand() string {
	var tb textbuf.Buffer
	tb.Reset(largePlainCommandExtraTokens * 8)
	tb.Str("send bgp update 192.0.2.1 hex")
	for i := range largePlainCommandExtraTokens {
		tb.Str(" 0").Int(int64(i % 100))
	}
	return tb.String()
}

// VALIDATES: scanInvocation slices plain tokens directly from input in a single
// pre-sized token slice allocation for a 1,505-token command line.
// PREVENTS: per-token textbuf.Buffer.String heap allocations during invocation
// scanning.
func TestScanInvocationLargeInputLowAllocs(t *testing.T) {
	const extraTokens = largePlainCommandExtraTokens
	input := makeLargePlainCommand()

	tokens, pipeAt, err := ScanExecution(input)
	require.NoError(t, err)
	assert.Equal(t, -1, pipeAt)
	require.Len(t, tokens, extraTokens+5)
	assert.Equal(t, "send", tokens[0])
	assert.Equal(t, "hex", tokens[4])

	allocs := testing.AllocsPerRun(100, func() {
		got, p, scanErr := ScanExecution(input)
		if scanErr != nil {
			t.Fatal(scanErr)
		}
		if p != -1 {
			t.Fatal("unexpected pipe")
		}
		if len(got) != extraTokens+5 {
			t.Fatal("unexpected token count")
		}
	})
	assert.LessOrEqual(t, allocs, 2.0, "ScanExecution on plain 1,505-token input should allocate only the token slice")
}

// VALIDATES: ReadDispatchLine scans a non-piped 1,505-token command once and
// skips pipe expansion, filter lookup, and table style lookups when no pipe is
// present.
// PREVENTS: 6x repeated ScanExecution scans and O(N) lowercasing across
// declaration registries on non-piped commands.
func TestReadDispatchLineLargeNonPipedLowAllocs(t *testing.T) {
	t.Cleanup(columnRegistry.emptyForTest())
	t.Cleanup(tableColumnValues.emptyForTest())
	t.Cleanup(tableColumnLabels.emptyForTest())
	t.Cleanup(addressFieldRegistry.emptyForTest())
	t.Cleanup(EmptyPipeFiltersForTest())
	t.Cleanup(EmptyAliasesForTest())

	RegisterColumns([]string{"show bgp peer list", "send bgp"}, ColumnOrder{"peer", "state"})
	RegisterTableColumnValues([]string{"show bgp peer list"}, map[string]string{"peer": "ip"})
	RegisterTableColumnLabels([]string{"show bgp peer list"}, map[string]string{"peer": "Peer"})
	RegisterAddressFields([]string{"show bgp peer list"}, "peer")
	RegisterPipeFilters([]string{"show bgp peer rib"}, PipeFilter{Name: "received", Description: "received routes"})

	const extraTokens = largePlainCommandExtraTokens
	input := makeLargePlainCommand()

	line, err := ReadDispatchLine(input)
	require.NoError(t, err)
	assert.Equal(t, input, line.Command())
	assert.False(t, line.HasAnswerStep())
	assert.Len(t, line.Words(), extraTokens+5)

	allocs := testing.AllocsPerRun(100, func() {
		read, readErr := ReadDispatchLine(input)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if len(read.words) != extraTokens+5 {
			t.Fatal("unexpected word count")
		}
	})
	assert.LessOrEqual(t, allocs, 2.0, "ReadDispatchLine on a non-piped command must scan once and avoid registry lookups")
}

// VALIDATES: piped lines resolved by ReadDispatchLine still honor declared
// filters, aliases, address fields, and table column styles via lookupWords
// without rescanning the command string.
// PREVENTS: short-circuiting or pre-splitting commandRegistry paths from
// breaking piped dispatch features.
func TestReadDispatchLinePipedReusesScannedWords(t *testing.T) {
	t.Cleanup(columnRegistry.emptyForTest())
	t.Cleanup(tableColumnValues.emptyForTest())
	t.Cleanup(tableColumnLabels.emptyForTest())
	t.Cleanup(addressFieldRegistry.emptyForTest())
	t.Cleanup(EmptyPipeFiltersForTest())
	t.Cleanup(EmptyAliasesForTest())

	const cmdPath = "show perf demo"
	RegisterColumns([]string{cmdPath}, ColumnOrder{"peer", "state"})
	RegisterTableColumnLabels([]string{cmdPath}, map[string]string{"peer": "Neighbor"})
	RegisterAddressFields([]string{cmdPath}, "peer")
	RegisterPipeFilters([]string{cmdPath}, PipeFilter{Name: "only", Description: "filter by state", Argument: ArgText})
	RegisterAliases([]string{cmdPath}, Alias{Name: "brief", Description: "compact view", Expansion: "display peer state | table"})

	line, err := ReadDispatchLine("SHOW PERF DEMO | only up | brief")
	require.NoError(t, err)
	assert.Equal(t, "SHOW PERF DEMO", line.Command())
	assert.Equal(t, []PipeOperation{{Name: "only", Args: []string{"up"}}}, line.DeclaredOperations())
	assert.True(t, line.HasAnswerStep())
	require.NoError(t, line.ResidualRefusal())

	rendered, isText, failure := line.ApplyAnswerStep(`{"rows":[{"state":"up","peer":"192.0.2.1"}]}`)
	assert.Empty(t, failure)
	assert.True(t, isText)
	assert.Contains(t, rendered, "Neighbor")
	assert.Contains(t, rendered, "192.0.2.1")

	resolveLine, err := ReadDispatchLine("show perf demo | resolve")
	require.NoError(t, err)
	require.Len(t, resolveLine.part.residual, 1)
	assert.Equal(t, []string{"peer"}, resolveLine.part.residual[0].addressFields)
}

// VALIDATES: MatchInvocationPathFields matches MatchInvocationPath across
// literal, keyword-selector, anchored, implicit, and mismatch cases, and does
// zero heap allocations on mismatches and non-selector literal matches.
// PREVENTS: per-dispatch strings.Fields and map allocations in command path
// matching.
func TestMatchInvocationPathFieldsZeroAllocs(t *testing.T) {
	peerDef := mustArgDef(NewStringArg("peer", nil, nil, ArgOptions{Mandatory: true}))
	anchorDef := mustArgDef(NewStringArg("selector", nil, nil, ArgOptions{Mandatory: true, Anchor: "sel"}))
	implicitDef := mustArgDef(NewStringArg("target", nil, nil, ArgOptions{Mandatory: true}))

	cases := []struct {
		name   string
		tokens []string
		key    string
		defs   []ArgDef
	}{
		{
			name:   "literal match with defs",
			tokens: []string{"send", "bgp", "update", "hex", "DEAD"},
			key:    "send bgp update",
			defs:   []ArgDef{peerDef},
		},
		{
			name:   "mismatch on first word",
			tokens: []string{"show", "bgp", "peer"},
			key:    "send bgp update",
			defs:   []ArgDef{peerDef},
		},
		{
			name:   "inline keyword selector",
			tokens: []string{"show", "bgp", "peer", "edge1", "rib"},
			key:    "show bgp peer rib",
			defs:   []ArgDef{peerDef},
		},
		{
			name:   "anchored inline selector",
			tokens: []string{"show", "sel", "edge1", "rows"},
			key:    "show sel rows",
			defs:   []ArgDef{anchorDef},
		},
		{
			name:   "implicit inline selector",
			tokens: []string{"show", "route", "edge1", "detail"},
			key:    "show route detail",
			defs:   []ArgDef{implicitDef},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fields := strings.Fields(tc.key)
			wantArgs, wantSel, wantOK := MatchInvocationPath(tc.tokens, tc.key, tc.defs)
			gotArgs, gotSel, gotOK := MatchInvocationPathFields(tc.tokens, fields, tc.defs)
			assert.Equal(t, wantOK, gotOK)
			assert.Equal(t, wantArgs, gotArgs)
			assert.Equal(t, wantSel, gotSel)
		})
	}

	fields := []string{"send", "bgp", "update"}
	defs := []ArgDef{peerDef}
	mismatchTokens := []string{"show", "bgp", "peer"}
	matchTokens := []string{"send", "bgp", "update", "hex", "DEAD"}

	mismatchAllocs := testing.AllocsPerRun(100, func() {
		_, _, ok := MatchInvocationPathFields(mismatchTokens, fields, defs)
		if ok {
			t.Fatal("unexpected match")
		}
	})
	assert.Zero(t, mismatchAllocs, "mismatching first word must allocate nothing")

	matchAllocs := testing.AllocsPerRun(100, func() {
		rem, sel, ok := MatchInvocationPathFields(matchTokens, fields, defs)
		if !ok {
			t.Fatal("expected match")
		}
		if sel != nil {
			t.Fatal("unexpected selector")
		}
		if !slices.Equal(rem, matchTokens[3:]) {
			t.Fatal("unexpected remainder")
		}
	})
	assert.Zero(t, matchAllocs, "literal match with pre-split fields and no inline selector must allocate nothing")
}

func BenchmarkScanInvocation1500(b *testing.B) {
	input := makeLargePlainCommand()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if _, _, err := ScanExecution(input); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkReadDispatchLineNonPiped1500(b *testing.B) {
	input := makeLargePlainCommand()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if _, err := ReadDispatchLine(input); err != nil {
			b.Fatal(err)
		}
	}
}
