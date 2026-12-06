// Design: docs/architecture/api/commands.md — longer-command-path guard bounds and allocation tests
// Related: command.go, command_registry.go, subsystem.go

package server

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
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
// bounding longerCommandPath by maxCommandTokens still detects deeper plugin,
// deprecated-alias, and subsystem commands below a shorter builtin parent.
//
// VALIDATES: longerCommandPath returns true for deeper plugin commands
// (`show bgp rpki status`), deprecated plugin aliases, and subsystem commands
// both before and after Freeze, while returning false for non-command tails.
// PREVENTS: max-token bounding hiding deeper plugin or subsystem commands so a
// short builtin parent (`show bgp`) swallows them.
func TestLongerCommandPathDetectsDeeperPluginAndSubsystemCommands(t *testing.T) {
	d := NewDispatcher()
	require.NoError(t, d.Register(testCmdShowBGP, noopHandler, "BGP overview"))

	proc := process.NewProcess(plugin.PluginConfig{Name: "rpki-plugin"})
	results := d.Registry().Register(proc, []CommandDef{
		{Name: testCmdShowBGPRPKIStatus},
	})
	require.Len(t, results, 1)
	require.True(t, results[0].OK, results[0].Error)
	require.NoError(t, d.Registry().registerDeprecated(proc, "show bgp rpki legacy status", testCmdShowBGPRPKIStatus))

	d.Subsystems().Register(SubsystemConfig{
		Name:     "trace-sub",
		Commands: []string{"show bgp trace detail"},
	})

	checkAll := func(phase string) {
		t.Helper()
		assert.True(t, d.longerCommandPath(strings.Fields(testCmdShowBGPRPKIStatus), 2),
			"%s: deeper plugin command must be detected", phase)
		assert.True(t, d.longerCommandPath(strings.Fields("show bgp rpki legacy status"), 2),
			"%s: deeper deprecated plugin alias must be detected", phase)
		assert.True(t, d.longerCommandPath(strings.Fields("show bgp trace detail"), 2),
			"%s: deeper subsystem command must be detected", phase)
		assert.False(t, d.longerCommandPath(strings.Fields("show bgp ipv4 unicast"), 2),
			"%s: non-command argument tokens must not match", phase)
	}

	checkAll("before-freeze")
	d.Registry().Freeze()
	d.Subsystems().Freeze()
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
	d := NewDispatcher()
	require.NoError(t, d.Register(testCmdShowBGP, noopHandler, "BGP overview"))
	require.NoError(t, d.Register("send bgp update text", noopHandler, "Send BGP update"))

	proc := process.NewProcess(plugin.PluginConfig{Name: "rpki-plugin"})
	results := d.Registry().Register(proc, []CommandDef{
		{Name: testCmdShowBGPRPKIStatus},
	})
	require.Len(t, results, 1)
	require.True(t, results[0].OK, results[0].Error)
	d.Registry().Freeze()
	d.Subsystems().Freeze()

	tokens := buildBatchedWithdrawTokens(750)
	require.Greater(t, len(tokens), 1500)

	var matched bool
	allocsFast := testing.AllocsPerRun(50, func() {
		matched = d.longerCommandPath(tokens, 5)
	})
	assert.False(t, matched)
	assert.Equal(t, float64(0), allocsFast,
		"consumed >= maxCommandTokens must exit immediately with zero allocations")

	// Also register deeper builtin and plugin commands so consumed < limit and
	// the loop executes a bounded prefix walk instead of exiting early.
	require.NoError(t, d.Register("show bgp peer detail extended stats", noopHandler, "Extended peer stats"))
	results = d.Registry().Register(proc, []CommandDef{
		{Name: "show bgp rpki roa detail"},
	})
	require.Len(t, results, 1)
	require.True(t, results[0].OK, results[0].Error)

	allocsBounded := testing.AllocsPerRun(50, func() {
		matched = d.longerCommandPath(tokens, 4)
	})
	assert.False(t, matched)
	assert.LessOrEqual(t, allocsBounded, float64(2),
		"bounded prefix walk on a 1,500+ token command must stay <= 2 allocations")
}

// TestMaxCommandTokensTracksAddAndRemove verifies that maxCommandTokens updates
// across builtins, plugin commands, deprecated aliases, and subsystems when
// entries are added, replaced, and removed.
//
// VALIDATES: maxCommandTokens rises on registration and falls back accurately
// on Unregister, unregisterAll, Replace, and SubsystemManager.Unregister, both
// before and after Freeze.
// PREVENTS: stale high-water maxTokens keeping longerCommandPath over-scanning
// after removals or under-scanning after post-freeze additions.
func TestMaxCommandTokensTracksAddAndRemove(t *testing.T) {
	d := NewDispatcher()
	assert.Equal(t, 0, d.maxCommandTokens())

	require.NoError(t, d.Register(testCmdShowBGP, noopHandler, "BGP overview"))
	assert.Equal(t, 2, d.maxCommandTokens())

	proc := process.NewProcess(plugin.PluginConfig{Name: "demo-plugin"})
	results := d.Registry().Register(proc, []CommandDef{
		{Name: testCmdShowBGPRPKIStatus},
		{Name: "show bgp rpki roa detail list"},
	})
	for _, res := range results {
		require.True(t, res.OK, res.Error)
	}
	assert.Equal(t, 6, d.Registry().maxCommandTokens())
	assert.Equal(t, 6, d.maxCommandTokens())

	require.NoError(t, d.Registry().registerDeprecated(proc, "show bgp rpki old legacy roa table", testCmdShowBGPRPKIStatus))
	assert.Equal(t, 7, d.Registry().maxCommandTokens())
	assert.Equal(t, 7, d.maxCommandTokens())

	d.Registry().Freeze()
	d.Subsystems().Freeze()
	assert.Equal(t, 7, d.Registry().maxCommandTokens())

	// Removing the 6-token command keeps max at 7 because the 7-token alias still
	// resolves to the 4-token canonical command.
	d.Registry().Unregister(proc, []string{"show bgp rpki roa detail list"})
	assert.Equal(t, 7, d.Registry().maxCommandTokens())

	// Removing the canonical target makes the deprecated alias inactive.
	d.Registry().Unregister(proc, []string{testCmdShowBGPRPKIStatus})
	assert.Equal(t, 0, d.Registry().maxCommandTokens())
	assert.Equal(t, 2, d.maxCommandTokens())

	// Post-freeze registration raises the bound again; unregisterAll clears it.
	results = d.Registry().Register(proc, []CommandDef{
		{Name: "show bgp rpki roa summary"},
	})
	require.Len(t, results, 1)
	require.True(t, results[0].OK, results[0].Error)
	assert.Equal(t, 5, d.Registry().maxCommandTokens())
	assert.Equal(t, 5, d.maxCommandTokens())

	d.Registry().unregisterAll(proc)
	assert.Equal(t, 0, d.Registry().maxCommandTokens())
	assert.Equal(t, 2, d.maxCommandTokens())

	// Subsystem add, replace, and remove update maxCommandTokens after Freeze.
	d.Subsystems().Register(SubsystemConfig{
		Name:     testSubsystemName,
		Commands: []string{"show sub alpha beta gamma"},
	})
	assert.Equal(t, 5, d.Subsystems().maxCommandTokens())
	assert.Equal(t, 5, d.maxCommandTokens())

	replacement := NewSubsystemHandler(SubsystemConfig{
		Name:     testSubsystemName,
		Commands: []string{"show sub alpha"},
	})
	d.Subsystems().Replace(testSubsystemName, replacement)
	assert.Equal(t, 3, d.Subsystems().maxCommandTokens())
	assert.Equal(t, 3, d.maxCommandTokens())

	d.Subsystems().Unregister(testSubsystemName)
	assert.Equal(t, 0, d.Subsystems().maxCommandTokens())
	assert.Equal(t, 2, d.maxCommandTokens())
}
