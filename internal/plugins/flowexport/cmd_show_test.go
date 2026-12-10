package flowexport

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

// VALIDATES: the `show flow export` RPC is registered with a handler, so the
// command is reachable rather than 404ing at dispatch time.
func TestShowFlowExportRPCRegistered(t *testing.T) {
	for _, r := range pluginserver.AllBuiltinRPCs() {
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
	for _, r := range pluginserver.AllBuiltinRPCs() {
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
// AddressFields, and keyed | limit pipes, and refuse retired positional args
// with actionable pipe guidance.
// PREVENTS: Gate 1/2/3 regressions or silent acceptance of retired positional
// name/dst arguments.
func TestShowFlowMetadataAndRetiredArgs(t *testing.T) {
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

	resp, err := handleShowFlowExport(nil, commandtest.Args("name", "c1"))
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusError, resp.Status)
	assert.Contains(t, resp.Error, fixShowFlowExportLimit)

	resp, err = handleShowFlowRecent(nil, commandtest.Args("dst", "203.0.113.0/24"))
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusError, resp.Status)
	assert.Contains(t, resp.Error, fixShowFlowRecentLimit)

	badDst := commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{limitKeyDst, "not-an-ip"}},
	})
	resp, err = handleShowFlowRecent(nil, badDst)
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusError, resp.Status)
	assert.Contains(t, resp.Error, "invalid dst prefix")
}
