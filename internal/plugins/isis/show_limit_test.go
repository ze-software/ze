// Design: docs/architecture/cli/output-and-pipes.md -- IS-IS default selectors and scoped views
// Related: isis_stage4_test.go -- populated engine and SDK declaration helpers

package isis

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// VALIDATES: an unknown interface lists the first 16 names and the omitted count.
// PREVENTS: an unbounded refusal or a valid name past the display limit being lost.
func TestISISIdentityInterfaceListBound(t *testing.T) {
	names := []string{
		"eth00", "eth01", "eth02", "eth03", "eth04", "eth05", "eth06", "eth07", "eth08",
		"eth09", "eth10", "eth11", "eth12", "eth13", "eth14", "eth15", "eth16", "eth17",
	}
	rows := make([]any, len(names))
	for i, name := range names {
		rows[i] = interfaceRow{Name: name}
	}
	_, err := selectInterface(rows, "missing")
	require.ErrorContains(t, err, strings.Join(names[:16], ", ")+", and 2 more")
	require.NotContains(t, err.Error(), "eth16")
	require.NotContains(t, err.Error(), "eth17")
	require.ErrorContains(t, err, "show isis interface | limit name eth00")
	selected, err := selectInterface(rows, "eth17")
	require.NoError(t, err)
	require.Equal(t, rows[17:], selected)
}

// VALIDATES: each IS-IS identity key is the typed default of its own command.
// PREVENTS: a malformed identifier reaching a handler as an empty selection.
func TestISISIdentitySelectors(t *testing.T) {
	registerISISPipesForTest(t)
	for _, tc := range []struct {
		cmd, key, kind, value, canonical, malformed string
	}{
		{cmdShowNeighbor, "system-id", "isis-system-id", "0000.0000.00AB", "0000.0000.00ab", "0000.0000.00gg"},
		{cmdShowInterface, "name", "name", "Eth0", "Eth0", "two words"},
		{cmdShowDatabase, "lsp-id", "isis-lsp-id", "0000.0000.00AB.0A-FF", "0000.0000.00ab.0a-ff", "0000.0000.00ab.00"},
	} {
		t.Run(tc.cmd, func(t *testing.T) {
			line, err := command.CanonicalLine(tc.cmd + " " + tc.value)
			require.NoError(t, err)
			require.Equal(t, tc.cmd+" | limit "+tc.key+" "+tc.canonical, line)
			for _, op := range command.PipeFiltersForCommand(tc.cmd) {
				if op.Name == pipeOpLimit {
					require.Equal(t, tc.kind, op.KeyKinds[tc.key])
				}
			}
			_, verdict, refusal := command.JudgeKeyValue(tc.cmd, tc.cmd, pipeOpLimit, tc.key, tc.malformed)
			require.Equal(t, command.KeyValueRefused, verdict)
			require.NotNil(t, refusal)
		})
	}
}

// VALIDATES: the selected rows alone feed both standard views, including misses.
// PREVENTS: reporting totals for all adjacencies, circuits or LSPs beside one row.
func TestISISIdentityViews(t *testing.T) {
	registerISISPipesForTest(t)
	eng := newStage4PopulatedEngine(t)
	for _, tc := range []struct {
		cmd, key, rows, match, miss string
	}{
		{cmdShowNeighbor, "system-id", "neighbors", "0000.0000.0002", "0000.0000.0003"},
		{cmdShowInterface, "name", "interfaces", "lo", "LO"},
		{cmdShowDatabase, "lsp-id", "lsps", "0000.0000.0002.00-00", "0000.0000.0002.00-01"},
	} {
		t.Run(tc.cmd, func(t *testing.T) {
			for _, value := range []string{tc.match, tc.miss} {
				limit := sdk.PipeOperation{Name: pipeOpLimit, Args: []string{tc.key, value}}
				if tc.cmd == cmdShowInterface && value == tc.miss {
					_, _, err := eng.executeCommand(tc.cmd, []sdk.PipeOperation{limit})
					require.ErrorContains(t, err, "eth0, lo")
					require.ErrorContains(t, err, "show isis interface | limit name eth0")
					continue
				}
				obj := decodeJSONObject(t, execISISRaw(t, eng, tc.cmd, []sdk.PipeOperation{limit}))
				rows, ok := obj[tc.rows].([]any)
				require.True(t, ok, "%s must be an array, got %T", tc.rows, obj[tc.rows])
				if value == tc.match {
					require.NotEmpty(t, rows)
					for i, raw := range rows {
						row, isObject := raw.(map[string]any)
						require.True(t, isObject, "%s[%d] must be an object, got %T", tc.rows, i, raw)
						require.Equal(t, value, row[tc.key])
					}
				} else {
					require.Empty(t, rows)
				}
				for _, view := range []string{pipeOpStatus, pipeOpSummary} {
					ops := []sdk.PipeOperation{limit, {Name: view}}
					answer := decodeJSONObject(t, execISISRaw(t, eng, tc.cmd, ops))
					require.Equal(t, float64(len(rows)), answer[tc.rows+"-total"])
					if view == pipeOpStatus {
						require.Len(t, answer[tc.rows], len(rows))
					}
				}
			}
		})
	}
}

// VALIDATES: LSP identity includes the fragment number even when expanding TLVs.
// PREVENTS: a detail request expanding the whole database after narrowing.
func TestISISIdentityDetail(t *testing.T) {
	registerISISPipesForTest(t)
	eng := newStage4PopulatedEngine(t)
	const peer = "0000.0000.0002.00-00"
	for _, detail := range []sdk.PipeOperation{{Name: pipeOpRecursive}, {Name: pipeOpDepth, Args: []string{"2"}}} {
		ops := []sdk.PipeOperation{{Name: pipeOpLimit, Args: []string{"lsp-id", peer}}, detail}
		obj := decodeJSONObject(t, execISISRaw(t, eng, cmdShowDatabase, ops))
		rows, ok := obj["lsps"].([]any)
		require.True(t, ok, "lsps must be an array, got %T", obj["lsps"])
		require.Len(t, rows, 1)
		row, ok := rows[0].(map[string]any)
		require.True(t, ok, "lsps[0] must be an object, got %T", rows[0])
		require.Equal(t, peer, row["lsp-id"])
		require.NotEmpty(t, row["tlvs"])
	}
}
