// Design: docs/architecture/api/commands.md -- argument validation performance and equivalence.
// Related: argbind.go -- ValidateArgs and reattributeUnplaced.

package command

import (
	"maps"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// reattributeUnplacedRef is the original quadratic scan kept as a test oracle
// to prove the candidate-indexed implementation produces the same unplaced list
// and placed map on every edge case.
func reattributeUnplacedRef(args []string, defs []ArgDef, matched map[string]bool, placed map[int]*ArgDef, unplaced []int) []int {
	declared := make(map[string]int, len(defs))
	for i := range defs {
		declared[defs[i].name] = i
	}
	firstOpen := len(defs)
	for i := range defs {
		if !matched[defs[i].name] && awaitsPositional(&defs[i]) {
			firstOpen = i
			break
		}
	}
	out := slices.Clone(unplaced)
	for n, at := range out {
		swap := -1
		for p := range at {
			def, ok := placed[p]
			if !ok {
				continue
			}
			if declared[def.name] <= firstOpen {
				continue
			}
			if ValidateArgString(args[at], def) != nil {
				continue
			}
			swap = p
			break
		}
		if swap < 0 {
			continue
		}
		placed[at] = placed[swap]
		delete(placed, swap)
		out[n] = swap
	}
	slices.Sort(out)
	return out
}

// VALIDATES: reattributeUnplaced matches the reference earliest-swap semantics
// across empty, all-matched, non-positional, single-swap, multi-swap,
// chained-swap, and rejected-candidate cases.
// PREVENTS: optimizing away quadratic map scans from changing which token is
// blamed or how placed indices are updated.
func TestReattributeUnplacedEquivalence(t *testing.T) {
	encDef := mustArgDef(NewEnumArg("encoding", []string{"hex", "b64"}, ArgOptions{Mandatory: true}))
	portDef := mustArgDef(NewUintArg("port", 16, nil, ArgOptions{}))
	dataDef := mustArgDef(NewStringArg("data", nil, nil, ArgOptions{Mandatory: true}))
	noteDef := mustArgDef(NewStringArg("note", nil, nil, ArgOptions{}))
	flagDef := mustArgDef(NewFlagArg("verbose", ArgOptions{}))
	kwOnlyDef := mustArgDef(NewStringArg("peer", nil, nil, ArgOptions{KeywordOnly: true}))

	cases := []struct {
		name     string
		args     []string
		defs     []ArgDef
		matched  map[string]bool
		placed   map[int]*ArgDef
		unplaced []int
	}{
		{
			name:     "empty unplaced",
			args:     []string{"hex", "DEAD"},
			defs:     []ArgDef{encDef, dataDef},
			matched:  map[string]bool{"data": true},
			placed:   map[int]*ArgDef{0: &dataDef},
			unplaced: nil,
		},
		{
			name:     "empty placed",
			args:     []string{"bad1", "bad2"},
			defs:     []ArgDef{encDef, dataDef},
			matched:  map[string]bool{},
			placed:   map[int]*ArgDef{},
			unplaced: []int{0, 1},
		},
		{
			name:     "all defs matched",
			args:     []string{"hex", "DEAD", "extra1", "extra2"},
			defs:     []ArgDef{encDef, dataDef},
			matched:  map[string]bool{"encoding": true, "data": true},
			placed:   map[int]*ArgDef{0: &encDef, 1: &dataDef},
			unplaced: []int{2, 3},
		},
		{
			name:     "only non-positional defs open",
			args:     []string{"DEAD", "extra"},
			defs:     []ArgDef{flagDef, kwOnlyDef, dataDef},
			matched:  map[string]bool{"data": true},
			placed:   map[int]*ArgDef{0: &dataDef},
			unplaced: []int{1},
		},
		{
			name:     "placed only before firstOpen",
			args:     []string{"hex", "bad"},
			defs:     []ArgDef{encDef, portDef},
			matched:  map[string]bool{"encoding": true},
			placed:   map[int]*ArgDef{0: &encDef},
			unplaced: []int{1},
		},
		{
			name:     "single swap mistyped earlier token",
			args:     []string{"gzip", "DEADBEEF"},
			defs:     []ArgDef{encDef, dataDef},
			matched:  map[string]bool{"data": true},
			placed:   map[int]*ArgDef{0: &dataDef},
			unplaced: []int{1},
		},
		{
			name:     "unplaced before all placed candidates",
			args:     []string{"bad", "DEADBEEF"},
			defs:     []ArgDef{encDef, dataDef},
			matched:  map[string]bool{"data": true},
			placed:   map[int]*ArgDef{1: &dataDef},
			unplaced: []int{0},
		},
		{
			name:     "chained swaps preserve earliest-p and sorted candidates",
			args:     []string{"443", "first", "notnum", "9090"},
			defs:     []ArgDef{encDef, portDef, dataDef},
			matched:  map[string]bool{"port": true, "data": true},
			placed:   map[int]*ArgDef{0: &portDef, 1: &dataDef},
			unplaced: []int{2, 3},
		},
		{
			name:     "interleaved candidates stay sorted after swap",
			args:     []string{"a", "b", "c", "d", "e"},
			defs:     []ArgDef{encDef, dataDef, noteDef},
			matched:  map[string]bool{"data": true, "note": true},
			placed:   map[int]*ArgDef{0: &dataDef, 2: &noteDef},
			unplaced: []int{1, 3, 4},
		},
		{
			name:     "earliest candidate rejects unplaced so later candidate swaps",
			args:     []string{"80", "alpha", "beta"},
			defs:     []ArgDef{encDef, portDef, dataDef},
			matched:  map[string]bool{"port": true, "data": true},
			placed:   map[int]*ArgDef{0: &portDef, 1: &dataDef},
			unplaced: []int{2},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			placedGot := maps.Clone(tc.placed)
			placedWant := maps.Clone(tc.placed)
			origUnplaced := slices.Clone(tc.unplaced)

			got := reattributeUnplaced(tc.args, tc.defs, tc.matched, placedGot, tc.unplaced)
			want := reattributeUnplacedRef(tc.args, tc.defs, tc.matched, placedWant, tc.unplaced)

			assert.Equal(t, want, got, "unplaced indices")
			assert.Equal(t, placedWant, placedGot, "placed map")
			assert.Equal(t, origUnplaced, tc.unplaced, "caller unplaced slice must not be mutated")
		})
	}
}

// VALIDATES: reattributeUnplaced exits in O(len(defs)) with zero heap
// allocations when all positional definitions are already matched, even with
// 1,501 unplaced tokens.
// PREVENTS: quadratic map lookup blowup during teardown of large multi-token
// commands such as `send bgp update`.
func TestReattributeUnplacedZeroAllocsWhenAllMatched(t *testing.T) {
	const extraCount = 1501
	defs := []ArgDef{
		mustArgDef(NewStringArg("selector", nil, nil, ArgOptions{Mandatory: true})),
		mustArgDef(NewEnumArg("encoding", []string{"hex", "b64"}, ArgOptions{Mandatory: true})),
	}
	args := make([]string, extraCount+1)
	args[0] = "hex"
	unplaced := make([]int, extraCount)
	for i := range extraCount {
		args[i+1] = "tok"
		unplaced[i] = i + 1
	}
	matched := map[string]bool{"selector": true, "encoding": true}
	placed := map[int]*ArgDef{0: &defs[1]}

	got := reattributeUnplaced(args, defs, matched, placed, unplaced)
	require.Equal(t, unplaced, got)

	allocs := testing.AllocsPerRun(100, func() {
		_ = reattributeUnplaced(args, defs, matched, placed, unplaced)
	})
	assert.Zero(t, allocs, "reattributeUnplaced must allocate nothing when every positional def is matched")
}

// VALIDATES: ValidateArgs bounds map sizing and avoids rescanning defs across
// 1,501 excess handler tokens once all positional defs are bound, while keeping
// defensive copy semantics on Tokens and PositionalTokens.
// PREVENTS: 64 KB over-allocated placed maps and redundant per-token def scans
// on high-arity commands.
func TestValidateArgsLargeExcessTokens(t *testing.T) {
	const extraCount = 1500
	defs := []ArgDef{
		mustArgDef(NewStringArg("selector", nil, nil, ArgOptions{Mandatory: true})),
		mustArgDef(NewEnumArg("encoding", []string{"hex", "b64"}, ArgOptions{Mandatory: true})),
	}
	args := make([]string, extraCount+1)
	args[0] = "hex"
	for i := range extraCount {
		var tb textbuf.Buffer
		args[i+1] = tb.Reset().Str("p").Int(int64(i)).String()
	}
	preMatched := map[string]string{"selector": "192.0.2.1"}

	validated, err := ValidateArgs(args, defs, preMatched)
	require.NoError(t, err)
	sel, ok := validated.Keyed("selector")
	require.True(t, ok)
	assert.Equal(t, "192.0.2.1", sel)
	assert.Len(t, validated.Tokens(), extraCount+1)
	assert.Len(t, validated.PositionalTokens(), extraCount+1)

	// Confirm defensive copy contract still holds when sharing internal storage.
	argsCopy := validated.Tokens()
	argsCopy[0] = "mutated"
	assert.Equal(t, "hex", validated.Tokens()[0])
	assert.Equal(t, "hex", validated.PositionalTokens()[0])

	allocs := testing.AllocsPerRun(100, func() {
		v, vErr := ValidateArgs(args, defs, preMatched)
		if vErr != nil {
			t.Fatal(vErr)
		}
		if len(v.tokens) != extraCount+1 {
			t.Fatal("unexpected token count")
		}
	})
	assert.LessOrEqual(t, allocs, 10.0, "ValidateArgs must not allocate per token or allocate an oversized placed map")
}

func BenchmarkReattributeUnplacedAllMatched1500(b *testing.B) {
	const extraCount = 1501
	defs := []ArgDef{
		mustArgDef(NewStringArg("selector", nil, nil, ArgOptions{Mandatory: true})),
		mustArgDef(NewEnumArg("encoding", []string{"hex", "b64"}, ArgOptions{Mandatory: true})),
	}
	args := make([]string, extraCount+1)
	args[0] = "hex"
	unplaced := make([]int, extraCount)
	for i := range extraCount {
		args[i+1] = "tok"
		unplaced[i] = i + 1
	}
	matched := map[string]bool{"selector": true, "encoding": true}
	placed := map[int]*ArgDef{0: &defs[1]}

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		_ = reattributeUnplaced(args, defs, matched, placed, unplaced)
	}
}

func BenchmarkValidateArgsExcessTokens1500(b *testing.B) {
	const extraCount = 1500
	defs := []ArgDef{
		mustArgDef(NewStringArg("selector", nil, nil, ArgOptions{Mandatory: true})),
		mustArgDef(NewEnumArg("encoding", []string{"hex", "b64"}, ArgOptions{Mandatory: true})),
	}
	args := make([]string, extraCount+1)
	args[0] = "hex"
	for i := range extraCount {
		var tb textbuf.Buffer
		args[i+1] = tb.Reset().Str("p").Int(int64(i)).String()
	}
	preMatched := map[string]string{"selector": "192.0.2.1"}

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if _, err := ValidateArgs(args, defs, preMatched); err != nil {
			b.Fatal(err)
		}
	}
}
