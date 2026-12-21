//go:build ze_ssh || ze_web

// Design: docs/architecture/ai-assistant.md -- hub AI tool bridge read-only allowlist tests

package hub

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
)

// TestHubAIToolBridgeExecuteReadOnlyAllowlist verifies that ze_execute permits
// only finite read-only verbs (show, resolve) derived from command.Verbs and
// refuses every non-read verb, monitor, local-only pipe operator (| save),
// continuous stream pipe (| log), empty/excess pipe stages, unknown verbs, and
// unclosed quotes before invoking the session executor.
//
// VALIDATES: AC-4 -- strict read-only ze_execute allowlist and pipe side-effect guard.
// PREVENTS: an AI agent executing mutating, operational action, or local file-write
// commands through ze_execute by bypassing a short denylist.
func TestHubAIToolBridgeExecuteReadOnlyAllowlist(t *testing.T) {
	var called []string
	exec := func(cmdline string) (*plugin.RenderedResponse, error) {
		called = append(called, cmdline)
		return &plugin.RenderedResponse{Output: "ok"}, nil
	}
	bridge := &hubAIToolBridge{executor: exec}

	allowed := []string{
		"show bgp",
		"show bgp peer | limit asn 65001 | json",
		"resolve 1.1.1.1",
		"SHOW version",
		"show version | match \"save\"",
	}
	for _, cmdline := range allowed {
		out, err := bridge.Execute(t.Context(), cmdline)
		require.NoError(t, err, "allowed command %q failed", cmdline)
		assert.Equal(t, "ok", out)
	}
	assert.Equal(t, allowed, called)

	called = nil
	refused := []string{
		"monitor ping 1.1.1.1",
		"request shutdown",
		"request peer edge1 teardown 2",
		"request ai nested prompt",
		"clear bgp",
		"commit",
		"top commit",
		"show version | save /tmp/x",
		"show bgp | first 1 | save /tmp/x",
		"show bgp | log",
		"show bgp |",
		"show bgp | | json",
		"show bgp" + strings.Repeat(" | first 1", maxAIPipeStages+1),
		"unknown-verb",
		"show \"unclosed",
		"run request reload",
		"top show bgp",
	}

	// Dynamically check every non-read verb (plus monitor) in command.Verbs so
	// future verbs added to the canonical vocabulary are refused automatically.
	for verb := range command.Verbs {
		if command.IsReadOnlyVerb(verb) && verb != command.VerbMonitor {
			continue
		}
		refused = append(refused, verb+" arg")
	}

	for _, cmdline := range refused {
		_, err := bridge.Execute(t.Context(), cmdline)
		require.Error(t, err, "command %q must be refused", cmdline)
	}
	assert.Empty(t, called, "refused commands must never reach executor")
}
