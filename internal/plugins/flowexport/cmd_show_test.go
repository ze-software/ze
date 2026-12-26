package flowexport

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: the `show flow export` RPC is registered with a handler, so the
// command is reachable rather than 404ing at dispatch time.
func TestShowFlowExportRPCRegistered(t *testing.T) {
	for _, r := range plugindispatch.AllBuiltinRPCs() {
		if r.WireMethod == "ze-flowexport:show-flow-export" {
			assert.NotNil(t, r.Handler, "ze-flowexport:show-flow-export must have a handler")
			return
		}
	}
	require.Fail(t, "ze-flowexport:show-flow-export RPC is not registered")
}

// VALIDATES: with no exporter configured the handler reports not-configured
// rather than panicking on a nil exporter.
func TestShowFlowExportNotConfigured(t *testing.T) {
	resp, err := handleShowFlowExport(nil, commandtest.Args())
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusDone, resp.Status)
}

// VALIDATES: the `show flow recent` RPC is registered with a handler, so the
// recent-flow query is reachable at dispatch time (Wiring Test row).
func TestShowFlowRecentRPCRegistered(t *testing.T) {
	for _, r := range plugindispatch.AllBuiltinRPCs() {
		if r.WireMethod == "ze-flowexport:show-flow-recent" {
			assert.NotNil(t, r.Handler, "ze-flowexport:show-flow-recent must have a handler")
			return
		}
	}
	require.Fail(t, "ze-flowexport:show-flow-recent RPC is not registered")
}

// VALIDATES: with no exporter configured the handler reports not-configured
// rather than panicking on a nil exporter.
func TestShowFlowRecentNotConfigured(t *testing.T) {
	resp, err := handleShowFlowRecent(nil, commandtest.Args())
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusDone, resp.Status)
}

// VALIDATES: the handler rejects malformed argument grammar rather than
// silently returning all flows.
func TestShowFlowRecentUsage(t *testing.T) {
	// A live exporter is required to reach the arg parsing (nil exporter
	// short-circuits to not-configured), so drive parseDstPrefix directly.
	if _, ok := parseDstPrefix("203.0.113.42"); !ok {
		t.Error("bare address 203.0.113.42 should parse as a host prefix")
	}
	if _, ok := parseDstPrefix("203.0.113.0/24"); !ok {
		t.Error("CIDR 203.0.113.0/24 should parse")
	}
	if _, ok := parseDstPrefix("not-an-ip"); ok {
		t.Error("garbage should not parse")
	}
}

// VALIDATES: show flow export and show flow recent declare ShapeTab, Columns,
// AddressFields, keyed | limit pipes typed by their kinds, and a default
// selector each, so the dispatcher judges the words typed after them
// (TestShowFlowDispatcherJudgesWords).
// PREVENTS: Gate 1/2/3 regressions, or a positional word with no default
// selector to judge it.
func TestShowFlowMetadataAndDefaultSelectors(t *testing.T) {
	shape, ok := command.ShapeForCommand(cmdShowFlowExport)
	require.True(t, ok)
	assert.Equal(t, command.ShapeTab, shape)
	assert.Equal(t, []string{fieldAddress}, command.AddressFieldsForCommand(cmdShowFlowExport))
	exportFilters := command.PipeFiltersForCommand(cmdShowFlowExport)
	require.Len(t, exportFilters, 1)
	assert.Equal(t, pipeOpLimit, exportFilters[0].Name)
	assert.Equal(t, []string{limitKeyName}, exportFilters[0].Keys)

	shape, ok = command.ShapeForCommand(cmdShowFlowRecent)
	require.True(t, ok)
	assert.Equal(t, command.ShapeTab, shape)
	assert.Equal(t, []string{fieldSrcAddr, fieldDstAddr}, command.AddressFieldsForCommand(cmdShowFlowRecent))
	recentFilters := command.PipeFiltersForCommand(cmdShowFlowRecent)
	require.Len(t, recentFilters, 1)
	assert.Equal(t, pipeOpLimit, recentFilters[0].Name)
	assert.Equal(t, []string{limitKeyDst}, recentFilters[0].Keys)
	assert.Equal(t, map[string]string{limitKeyName: command.ValueKindName}, exportFilters[0].KeyKinds)
	assert.Equal(t, map[string]string{limitKeyDst: command.ValueKindPrefixOrAddress}, recentFilters[0].KeyKinds)

	exportSelector, ok := command.DefaultSelectorForCommand(cmdShowFlowExport)
	require.True(t, ok, "show flow export declares no default selector")
	key, keyed := exportSelector.Key()
	assert.True(t, keyed)
	assert.Equal(t, limitKeyName, key)
	recentSelector, ok := command.DefaultSelectorForCommand(cmdShowFlowRecent)
	require.True(t, ok, "show flow recent declares no default selector")
	key, keyed = recentSelector.Key()
	assert.True(t, keyed)
	assert.Equal(t, limitKeyDst, key)
}

// VALIDATES: AC-9, AC-11 and AC-13 for show flow export and show flow recent:
// one word after the command is the value of its default key, judged by the
// key's kind (dst accepts 203.0.113.0/24 and 203.0.113.42 and refuses foo, as
// parseDstPrefix did), and every other line is refused by the dispatcher with
// the `| limit` usage as its fix (command.CanonicalLine): two words by the
// leftover-word refusal, and one word the dst kind refuses (`dst` itself
// included) by that kind's why.
// PREVENTS: a positional word reaching the handler, two words taken as one
// collector name, or a malformed dst answered as every flow.
func TestShowFlowDispatcherJudgesWords(t *testing.T) {
	for _, path := range []string{cmdShowFlowExport, cmdShowFlowRecent} {
		require.NoError(t, command.RegisterCommandPath(path))
	}
	for _, tc := range []struct{ input, want string }{
		{"show flow export c1", "show flow export | limit name c1"},
		{"show flow export name", "show flow export | limit name name"},
		{"show flow recent 203.0.113.0/24", "show flow recent | limit dst 203.0.113.0/24"},
		{"show flow recent 203.0.113.42", "show flow recent | limit dst 203.0.113.42"},
		{"show flow recent | limit dst 203.0.113.42", "show flow recent | limit dst 203.0.113.42"},
	} {
		got, err := command.CanonicalLine(tc.input)
		require.NoError(t, err, tc.input)
		assert.Equal(t, tc.want, got, tc.input)
	}
	for _, tc := range []struct{ input, fix string }{
		{"show flow export name c1", "show flow export | limit name name1"},
		{"show flow export c1 c2", "show flow export | limit name name1"},
		{"show flow recent dst", "show flow recent | limit dst 192.0.2.0/24"},
		{"show flow recent dst 203.0.113.0/24", "show flow recent | limit dst 192.0.2.0/24"},
		{"show flow recent dst foo", "show flow recent | limit dst 192.0.2.0/24"},
		{"show flow recent foo", "show flow recent | limit dst 192.0.2.0/24"},
		{"show flow recent | limit dst foo", "show flow recent | limit dst 192.0.2.0/24"},
	} {
		_, err := command.CanonicalLine(tc.input)
		refusal, isOperator := errors.AsType[*opererr.Error](err)
		require.True(t, isOperator, "%q: want an operator refusal, got %v", tc.input, err)
		assert.Equal(t, tc.fix, refusal.Fix(), tc.input)
	}
}

// VALIDATES: the name-kind owner rule: show flow export refuses a collector
// name no collector carries, listing the names they carry, rather than
// answering an empty table; and a dst the kind accepted that the handler
// cannot convert is answered as a disagreement, never as every flow.
func TestShowFlowHandlerRefusals(t *testing.T) {
	refusal := unknownCollector("c9", []map[string]any{{limitKeyName: "c2"}, {limitKeyName: "c1"}})
	assert.Contains(t, refusal.Problem(), `"c9"`)
	assert.Equal(t, "the configured flow-export collectors are c1, c2", refusal.Why())
	assert.Equal(t, cmdShowFlowExport, refusal.Fix())
	assert.Equal(t, "no flow-export collector is configured", unknownCollector("c9", nil).Why())

	badDst := commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{limitKeyDst, "not-an-ip"}},
	})
	resp, err := handleShowFlowRecent(nil, badDst)
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusError, resp.Status)
	assert.Contains(t, resp.Error, "disagree")
}
