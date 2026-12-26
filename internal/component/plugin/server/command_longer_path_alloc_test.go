// Design: docs/architecture/api/commands.md — longer-command-path guard bounds and allocation tests
// Related: command.go, command_registry.go, subsystem.go

package server

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	testCmdShowBGP           = "show bgp"
	testCmdShowBGPRPKIStatus = "show bgp rpki status"
	testSubsystemName        = "sub-a"
)

// buildBatchedWithdrawTokens builds a realistic multi-prefix withdrawal token
// slice starting with `send bgp 127.0.0.3 update text nlri del` followed by
// prefixCount `prefix <cidr>` pairs.
func buildBatchedWithdrawTokens(prefixCount int) []string {
	tokens := make([]string, 0, 7+prefixCount*2)
	tokens = append(tokens, "send", "bgp", "127.0.0.3", "update", "text", "nlri", "del")
	var tb textbuf.Buffer
	for i := range prefixCount {
		tb.Reset().Str("10.").Int(int64(i / 256)).Byte('.').Int(int64(i % 256)).Str(".0/24")
		tokens = append(tokens, "prefix", tb.String())
	}
	return tokens
}

// TestLongerCommandPathDetectsDeeperPluginAndSubsystemCommands verifies that
// bounding longerCommandPath by maxCommandTokens still detects deeper plugin
// and subsystem commands below a shorter builtin parent.
//
// VALIDATES: longerCommandPath returns true for deeper plugin commands
// (`show bgp rpki status`) and subsystem commands both before and after
// Freeze, while returning false for non-command tails and for a deeper path
// no plugin registered.
// PREVENTS: max-token bounding hiding deeper plugin or subsystem commands so a
// short builtin parent (`show bgp`) swallows them.
func TestLongerCommandPathDetectsDeeperPluginAndSubsystemCommands(t *testing.T) {
	d := dispatch.NewDispatcher()
	sm := NewSubsystemManager()
	d.SetSubsystems(sm)
	require.NoError(t, d.Register(testCmdShowBGP, noopHandler, "BGP overview"))

	proc := process.NewProcess(plugin.PluginConfig{Name: "rpki-plugin"})
	results := d.Registry().Register(proc, []dispatch.CommandDef{
		{Name: testCmdShowBGPRPKIStatus},
	})
	require.Len(t, results, 1)
	require.True(t, results[0].OK, results[0].Error)

	sm.Register(SubsystemConfig{
		Name:     "trace-sub",
		Commands: []string{"show bgp trace detail"},
	})

	checkAll := func(phase string) {
		t.Helper()
		assert.True(t, d.LongerCommandPath(strings.Fields(testCmdShowBGPRPKIStatus), 2),
			"%s: deeper plugin command must be detected", phase)
		assert.False(t, d.LongerCommandPath(strings.Fields("show bgp rpki legacy status"), 2),
			"%s: a deeper path no plugin registered must not match", phase)
		assert.True(t, d.LongerCommandPath(strings.Fields("show bgp trace detail"), 2),
			"%s: deeper subsystem command must be detected", phase)
		assert.False(t, d.LongerCommandPath(strings.Fields("show bgp ipv4 unicast"), 2),
			"%s: non-command argument tokens must not match", phase)
	}

	checkAll("before-freeze")
	d.Registry().Freeze()
	sm.Freeze()
	checkAll("after-freeze")
}

// TestLongerCommandPathBatchedUpdateNearZeroAllocs verifies that a 1,500+ token
// batched withdrawal performs near-zero allocations in longerCommandPath.
//
// VALIDATES: longerCommandPath returns false with 0 allocations when consumed
// already reaches maxCommandTokens, and <= 2 allocations when deeper commands
// exist in the registry.
// PREVENTS: quadratic O(N^2) prefix construction and repeated string(lowerPath)
// heap copies on large batched commands (~18-22 MB per 500-prefix command).
func TestLongerCommandPathBatchedUpdateNearZeroAllocs(t *testing.T) {
	d := dispatch.NewDispatcher()
	sm := NewSubsystemManager()
	d.SetSubsystems(sm)
	require.NoError(t, d.Register(testCmdShowBGP, noopHandler, "BGP overview"))
	require.NoError(t, d.Register("send bgp update text", noopHandler, "Send BGP update"))

	proc := process.NewProcess(plugin.PluginConfig{Name: "rpki-plugin"})
	results := d.Registry().Register(proc, []dispatch.CommandDef{
		{Name: testCmdShowBGPRPKIStatus},
	})
	require.Len(t, results, 1)
	require.True(t, results[0].OK, results[0].Error)
	d.Registry().Freeze()
	sm.Freeze()

	tokens := buildBatchedWithdrawTokens(750)
	require.Greater(t, len(tokens), 1500)

	var matched bool
	allocsFast := testing.AllocsPerRun(50, func() {
		matched = d.LongerCommandPath(tokens, 5)
	})
	assert.False(t, matched)
	assert.Equal(t, float64(0), allocsFast,
		"consumed >= maxCommandTokens must exit immediately with zero allocations")

	// Also register deeper builtin and plugin commands so consumed < limit and
	// the loop executes a bounded prefix walk instead of exiting early.
	require.NoError(t, d.Register("show bgp peer detail extended stats", noopHandler, "Extended peer stats"))
	results = d.Registry().Register(proc, []dispatch.CommandDef{
		{Name: "show bgp rpki roa detail"},
	})
	require.Len(t, results, 1)
	require.True(t, results[0].OK, results[0].Error)

	allocsBounded := testing.AllocsPerRun(50, func() {
		matched = d.LongerCommandPath(tokens, 4)
	})
	assert.False(t, matched)
	assert.LessOrEqual(t, allocsBounded, float64(2),
		"bounded prefix walk on a 1,500+ token command must stay <= 2 allocations")
}

// TestMaxCommandTokensTracksAddAndRemove verifies that maxCommandTokens updates
// across builtins, plugin commands, and subsystems when entries are added,
// replaced, and removed.
//
// VALIDATES: maxCommandTokens rises on registration and falls back accurately
// on Unregister, unregisterAll, Replace, and SubsystemManager.Unregister, both
// before and after Freeze.
// PREVENTS: stale high-water maxTokens keeping longerCommandPath over-scanning
// after removals or under-scanning after post-freeze additions.
func TestMaxCommandTokensTracksAddAndRemove(t *testing.T) {
	d := dispatch.NewDispatcher()
	sm := NewSubsystemManager()
	d.SetSubsystems(sm)
	assert.Equal(t, 0, d.MaxCommandTokens())

	require.NoError(t, d.Register(testCmdShowBGP, noopHandler, "BGP overview"))
	assert.Equal(t, 2, d.MaxCommandTokens())

	proc := process.NewProcess(plugin.PluginConfig{Name: "demo-plugin"})
	results := d.Registry().Register(proc, []dispatch.CommandDef{
		{Name: testCmdShowBGPRPKIStatus},
		{Name: "show bgp rpki roa detail list"},
	})
	for _, res := range results {
		require.True(t, res.OK, res.Error)
	}
	assert.Equal(t, 6, d.Registry().MaxCommandTokens())
	assert.Equal(t, 6, d.MaxCommandTokens())

	d.Registry().Freeze()
	sm.Freeze()
	assert.Equal(t, 6, d.Registry().MaxCommandTokens())

	// Removing the 6-token command falls back to the 4-token one left.
	d.Registry().Unregister(proc, []string{"show bgp rpki roa detail list"})
	assert.Equal(t, 4, d.Registry().MaxCommandTokens())
	assert.Equal(t, 4, d.MaxCommandTokens())

	// Removing the last plugin command leaves the builtin's bound.
	d.Registry().Unregister(proc, []string{testCmdShowBGPRPKIStatus})
	assert.Equal(t, 0, d.Registry().MaxCommandTokens())
	assert.Equal(t, 2, d.MaxCommandTokens())

	// Post-freeze registration raises the bound again; unregisterAll clears it.
	results = d.Registry().Register(proc, []dispatch.CommandDef{
		{Name: "show bgp rpki roa summary"},
	})
	require.Len(t, results, 1)
	require.True(t, results[0].OK, results[0].Error)
	assert.Equal(t, 5, d.Registry().MaxCommandTokens())
	assert.Equal(t, 5, d.MaxCommandTokens())

	d.Registry().UnregisterAll(proc)
	assert.Equal(t, 0, d.Registry().MaxCommandTokens())
	assert.Equal(t, 2, d.MaxCommandTokens())

	// Subsystem add, replace, and remove update maxCommandTokens after Freeze.
	sm.Register(SubsystemConfig{
		Name:     testSubsystemName,
		Commands: []string{"show sub alpha beta gamma"},
	})
	assert.Equal(t, 5, sm.MaxCommandTokens())
	assert.Equal(t, 5, d.MaxCommandTokens())

	replacement := NewSubsystemHandler(SubsystemConfig{
		Name:     testSubsystemName,
		Commands: []string{"show sub alpha"},
	})
	sm.Replace(testSubsystemName, replacement)
	assert.Equal(t, 3, sm.MaxCommandTokens())
	assert.Equal(t, 3, d.MaxCommandTokens())

	sm.Unregister(testSubsystemName)
	assert.Equal(t, 0, sm.MaxCommandTokens())
	assert.Equal(t, 2, d.MaxCommandTokens())
}
