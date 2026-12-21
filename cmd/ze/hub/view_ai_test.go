//go:build ze_ssh || ze_web

// Design: docs/architecture/ai-assistant.md -- hub AI tool bridge read-only allowlist and action confirmation tests

package hub

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
)

// TestHubAIToolBridgeExecuteReadOnlyAllowlist verifies that ze_execute runs
// finite read-only verbs (show, resolve) directly without prompting and
// unconditionally refuses commit, request commit, request data config commit,
// recursive request ai, config mutations (set, delete), continuous monitor,
// local-only pipe operators (| save), continuous stream pipe (| log),
// empty/excess pipe stages, unknown verbs, and unclosed quotes before calling
// ConfirmAction or the session executor.
//
// VALIDATES: AC-4 -- read-only ze_execute allowlist and unconditional refusal boundary.
// PREVENTS: mutating, commit, recursive AI, or local file-write commands
// reaching ConfirmAction or the executor.
func TestHubAIToolBridgeExecuteReadOnlyAllowlist(t *testing.T) {
	var called []string
	var confirmCalls []string
	exec := func(cmdline string) (*plugin.RenderedResponse, error) {
		called = append(called, cmdline)
		return &plugin.RenderedResponse{Output: "ok"}, nil
	}
	bridge := &hubAIToolBridge{
		executor: exec,
		candidate: cli.AICandidateOps{
			ConfirmAction: func(_ context.Context, cmdline string) (bool, error) {
				confirmCalls = append(confirmCalls, cmdline)
				return true, nil
			},
		},
	}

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
	assert.Empty(t, confirmCalls, "read-only commands must not prompt ConfirmAction")

	called = nil
	confirmCalls = nil
	refused := []string{
		"monitor ping 1.1.1.1",
		"request ai nested prompt",
		"REQUEST   AI  nested",
		"request commit",
		"request data config commit",
		"commit",
		"top commit",
		"set system host edge1",
		"delete system host",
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

	// Dynamically check every mutation, commit, and monitor verb in command.Verbs.
	for verb, role := range command.Verbs {
		if role == command.RoleMutation || verb == command.VerbCommit || verb == command.VerbMonitor {
			refused = append(refused, verb+" arg")
		}
	}

	for _, cmdline := range refused {
		_, err := bridge.Execute(t.Context(), cmdline)
		require.Error(t, err, "command %q must be refused", cmdline)
	}
	assert.Empty(t, confirmCalls, "permanently refused commands must never prompt ConfirmAction")
	assert.Empty(t, called, "permanently refused commands must never reach executor")
}

// TestHubAIToolBridgeExecuteActionConfirmation verifies that eligible
// RoleAction verbs require interactive operator confirmation per command,
// fail closed when ConfirmAction is nil, skip execution when denied, and
// execute once when approved.
//
// VALIDATES: AC-4 -- interactive [y/N] confirmation gate for operational action commands.
// PREVENTS: operational action commands executing silently without approval or
// bypassing nil/denied confirmation callbacks.
func TestHubAIToolBridgeExecuteActionConfirmation(t *testing.T) {
	var actions []string
	for verb, role := range command.Verbs {
		if role != command.RoleAction || verb == command.VerbCommit {
			continue
		}
		actions = append(actions, verb+" test-target")
	}
	actions = append(actions, "clear bgp", "request peer edge1 flush", "request reload")

	t.Run("nil ConfirmAction fails closed", func(t *testing.T) {
		var execCalls int
		bridge := &hubAIToolBridge{
			executor: func(string) (*plugin.RenderedResponse, error) {
				execCalls++
				return &plugin.RenderedResponse{Output: "ok"}, nil
			},
		}
		for _, cmdline := range actions {
			_, err := bridge.Execute(t.Context(), cmdline)
			require.Error(t, err, "action %q must fail closed with nil ConfirmAction", cmdline)
		}
		assert.Zero(t, execCalls)
	})

	t.Run("denied action never executes", func(t *testing.T) {
		var execCalls int
		var confirmCalls []string
		bridge := &hubAIToolBridge{
			executor: func(string) (*plugin.RenderedResponse, error) {
				execCalls++
				return &plugin.RenderedResponse{Output: "ok"}, nil
			},
			candidate: cli.AICandidateOps{
				ConfirmAction: func(_ context.Context, cmdline string) (bool, error) {
					confirmCalls = append(confirmCalls, cmdline)
					return false, nil
				},
			},
		}
		for _, cmdline := range actions {
			_, err := bridge.Execute(t.Context(), cmdline)
			require.Error(t, err, "denied action %q must return error", cmdline)
			assert.Contains(t, err.Error(), "operator denied")
		}
		assert.Equal(t, actions, confirmCalls)
		assert.Zero(t, execCalls)
	})

	t.Run("approved action executes once", func(t *testing.T) {
		var execCalls []string
		var confirmCalls []string
		bridge := &hubAIToolBridge{
			executor: func(cmdline string) (*plugin.RenderedResponse, error) {
				execCalls = append(execCalls, cmdline)
				return &plugin.RenderedResponse{Output: "executed"}, nil
			},
			candidate: cli.AICandidateOps{
				ConfirmAction: func(_ context.Context, cmdline string) (bool, error) {
					confirmCalls = append(confirmCalls, cmdline)
					return true, nil
				},
			},
		}
		for _, cmdline := range actions {
			out, err := bridge.Execute(t.Context(), cmdline)
			require.NoError(t, err, "approved action %q failed", cmdline)
			assert.Equal(t, "executed", out)
		}
		assert.Equal(t, actions, confirmCalls)
		assert.Equal(t, actions, execCalls)
	})
}
