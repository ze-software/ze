package cmd

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

func dnsCacheMap(t *testing.T, resp *plugin.Response) plugin.Map {
	t.Helper()
	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok, "expected plugin.Map response data")
	return data
}

func assertDNSCacheKeys(t *testing.T, data plugin.Map, want ...string) {
	t.Helper()
	got := make([]string, 0, len(data))
	for key := range data {
		got = append(got, key)
	}
	assert.ElementsMatch(t, want, got)
}

func TestDNSLookup_Wiring(t *testing.T) {
	resp, err := handleDNSLookup(nil, commandtest.Args("localhost"))
	if err != nil {
		t.Fatal(err)
	}
	data, ok := resp.Data.(plugin.Map)
	if !ok {
		t.Fatal("expected map response")
	}
	if _, exists := data["name"]; !exists {
		t.Error("missing name field")
	}
	if _, exists := data["type"]; !exists {
		t.Error("missing type field")
	}
}

func TestDNSCacheStats_WithResolver(t *testing.T) {
	withTestResolver(t, func() {
		args := commandtest.Args().WithPipeOperations([]command.PipeOperation{
			{Name: pipeOpStatistics},
		})
		resp, err := handleDNSCacheList(nil, args)
		require.NoError(t, err)
		assert.Equal(t, plugin.StatusDone, resp.Status)
		data := dnsCacheMap(t, resp)
		assertDNSCacheKeys(t, data,
			"capacity",
			"entries",
			"evictions",
			"expired",
			"hit-rate",
			"hits",
			"miss-rate",
			"misses",
		)
	})
}

func TestDNSCacheStats_RejectsActionLikeArgs(t *testing.T) {
	withTestResolver(t, func() {
		resp, err := handleDNSCacheList(nil, commandtest.Args("stats"))
		require.NoError(t, err)
		assert.Equal(t, plugin.StatusError, resp.Status)
		assert.Contains(t, resp.Error, "unexpected arguments")
		assert.Contains(t, resp.Error, fixShowDNSCacheStats)
		assert.Nil(t, resp.Data)
	})
	for _, r := range pluginserver.AllBuiltinRPCs() {
		assert.NotEqual(t, "ze-resolve:show-dns-cache-stats", r.WireMethod,
			"retired ze-resolve:show-dns-cache-stats must not be registered")
	}
}

func TestDNSCacheEntries_NoResolver(t *testing.T) {
	old := resolvers
	resolvers = nil
	defer func() { resolvers = old }()

	resp, err := handleDNSCacheList(nil, commandtest.Args())
	require.NoError(t, err)
	data := dnsCacheMap(t, resp)
	assert.Equal(t, plugin.Map{"status": "DNS cache not available"}, data)
}

func TestDNSCacheList_WithResolver(t *testing.T) {
	withTestResolver(t, func() {
		resp, err := handleDNSCacheList(nil, commandtest.Args())
		require.NoError(t, err)
		assert.Equal(t, plugin.StatusDone, resp.Status)
		data := dnsCacheMap(t, resp)
		assertDNSCacheKeys(t, data, "count", "entries")
		assert.Equal(t, 0, data["count"])
		entries, ok := data["entries"].([]map[string]any)
		require.True(t, ok, "entries should be a list of DNS cache entry maps")
		assert.Empty(t, entries)
	})
}

func TestDNSCacheList_RejectsActionLikeArgs(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{name: "stats keyword", args: []string{"stats"}},
		{name: "record keyword with hostname", args: []string{"record", "example.com"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			withTestResolver(t, func() {
				resp, err := handleDNSCacheList(nil, commandtest.Args(tt.args...))
				require.NoError(t, err)
				assert.Equal(t, plugin.StatusError, resp.Status)
				assert.Contains(t, resp.Error, "unexpected arguments")
				assert.Nil(t, resp.Data)
			})
		})
	}
}

func TestDNSCacheRecords_FilterByName(t *testing.T) {
	withTestResolver(t, func() {
		args := commandtest.Args().WithPipeOperations([]command.PipeOperation{
			{Name: pipeOpLimit, Args: []string{keyName, "example.com"}},
		})
		resp, err := handleDNSCacheRecord(nil, args)
		require.NoError(t, err)
		assert.Equal(t, plugin.StatusDone, resp.Status)
		data := dnsCacheMap(t, resp)
		assertDNSCacheKeys(t, data, "count", "entries", "filter")
		assert.Equal(t, "example.com", data["filter"])
	})
}

func TestDNSCacheRecords_MissingName(t *testing.T) {
	resp, err := handleDNSCacheRecord(nil, commandtest.Args())
	require.NoError(t, err)
	require.Equal(t, plugin.StatusError, resp.Status)
	assert.Contains(t, resp.Error, "| limit name <name>")
}

// VALIDATES: `show dns cache record` registers `| limit name <name>`, requires
// `| limit name` on bare invocation with the pipe fix, narrows via `| limit name`,
// and refuses unknown keys and retired positional arguments.
// PREVENTS: Class K display-selector regressions on DNS cache record inspection.
func TestClassKDisplayCommandsLimitByKey(t *testing.T) {
	filters := command.PipeFiltersForCommand(cmdShowDNSCacheRecord)
	require.Len(t, filters, 1)
	assert.Equal(t, pipeOpLimit, filters[0].Name)
	assert.Equal(t, command.ArgText, filters[0].Argument)
	assert.Equal(t, []string{keyName}, filters[0].Keys)

	line, err := command.ReadDispatchLine("show dns cache record | limit name example.com")
	require.NoError(t, err)
	require.Len(t, line.DeclaredOperations(), 1)
	assert.True(t, slices.Equal(line.DeclaredOperations()[0].Args, []string{keyName, "example.com"}))

	badLine, err := command.ReadDispatchLine("show dns cache record | limit bogus example.com")
	require.NoError(t, err)
	require.Error(t, badLine.ResidualRefusal())

	// Retired positional form is refused.
	posResp, err := handleDNSCacheRecord(nil, commandtest.Args("example.com"))
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusError, posResp.Status)
	assert.Contains(t, posResp.Error, "| limit name <name>")
}
