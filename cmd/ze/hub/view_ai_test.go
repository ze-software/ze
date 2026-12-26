//go:build ze_ssh || ze_web

// Design: docs/architecture/ai-assistant.md -- hub AI tool bridge read-only allowlist and action confirmation tests

package hub

import (
	"context"
	"errors"
	"net"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/ai"
	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/audit"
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
		"request ai prompt nested prompt",
		"REQUEST   AI  prompt nested",
		"request commit",
		"request data config commit",
		// MUTATION: remove the SplitInstance call of classifyAIExecuteCommand;
		// these three ask for a confirmation in place of the refusal.
		"request network instance red commit",
		"request network instance red ai prompt nested",
		"request Network INSTANCE red data config commit",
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

type stubHubAIRunner struct {
	calls atomic.Int32
	fn    func(ctx context.Context, req ai.Request, emit func(ai.Event)) error
}

func (r *stubHubAIRunner) Run(ctx context.Context, req ai.Request, emit func(ai.Event)) error {
	r.calls.Add(1)
	if r.fn != nil {
		return r.fn(ctx, req, emit)
	}
	return nil
}

type recordingAccountingHook struct {
	commands []string
	stopped  []string
}

func (h *recordingAccountingHook) CommandStart(_, _, cmd string) string {
	h.commands = append(h.commands, cmd)
	return "task-1"
}

func (h *recordingAccountingHook) CommandStop(_, _, _, cmd string) {
	h.stopped = append(h.stopped, cmd)
}

// TestAuthzProfileDeniesRequestAI verifies that RBAC edit denial blocks both
// request ai and request ai chat BEFORE opening any reverse SSH channel, names
// the denying profile returned by AuthorizeWithProfilesDetail (or states no
// applicable profile resolved), and records ActionAITurn with OutcomeDenied.
//
// VALIDATES: AC-4 -- RBAC kill switch naming denying profile with zero channels opened.
// PREVENTS: unauthorized operators opening reverse SSH AI channels.
func TestAuthzProfileDeniesRequestAI(t *testing.T) {
	t.Cleanup(ai.ResetRunnerForTest)
	ai.ResetRunnerForTest()
	stub := &stubHubAIRunner{}
	ai.RegisterRunner(stub)

	store := authz.NewStore()
	store.InstallBuiltinProfiles()
	store.AddProfile(authz.Profile{
		Name: "no-ai",
		Run:  authz.Section{Default: authz.Allow},
		Edit: authz.Section{
			Default: authz.Allow,
			Entries: []authz.Entry{{Number: 10, Action: authz.Deny, Match: "request ai"}},
		},
	})
	baseAuthz := authz.StoreAuthorizer{Store: store}

	cases := []struct {
		name        string
		profiles    []string
		wantSubstr  string
		wantMissing bool
	}{
		{name: "built-in read-only", profiles: []string{"read-only"}, wantSubstr: `"read-only"`},
		{name: "custom no-ai profile", profiles: []string{"no-ai"}, wantSubstr: `"no-ai"`},
		{name: "no applicable profile", profiles: []string{"does-not-exist"}, wantMissing: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var dialCalls atomic.Int32
			log, err := audit.NewMemory(audit.DefaultMaxEntries)
			require.NoError(t, err)
			aiSess := &aiSessionContext{
				Enabled:    true,
				Provider:   ai.ProviderOpenAICompat,
				Model:      "test-model",
				Username:   "alice",
				RemoteAddr: "192.0.2.10:2222",
				Authorizer: baseAuthz.BindProfiles(tc.profiles),
				Recorder:   log,
				DialAI: func(context.Context, string, string) (net.Conn, error) {
					dialCalls.Add(1)
					return nil, errors.New("unexpected AI dial on denied request")
				},
			}

			oneShotErr := aiFactoryForSession(nil, aiSess)(t.Context(), "show bgp", cli.AICandidateOps{}, nil)
			require.Error(t, oneShotErr)
			chatErr := aiChatFactoryForSession(nil, aiSess)(t.Context(), nil, "hello", cli.AICandidateOps{}, nil)
			require.Error(t, chatErr)

			for _, gotErr := range []error{oneShotErr, chatErr} {
				if tc.wantMissing {
					assert.Contains(t, gotErr.Error(), "no applicable authorization profile")
				} else {
					assert.Contains(t, gotErr.Error(), tc.wantSubstr)
				}
			}
			assert.Zero(t, dialCalls.Load(), "denied request ai must open zero reverse SSH channels")
			assert.Zero(t, stub.calls.Load(), "denied request ai must not invoke the runner")

			entries := log.Query(audit.Filter{})
			require.Len(t, entries, 2)
			for _, entry := range entries {
				assert.Equal(t, audit.ActionAITurn, entry.Action)
				assert.Equal(t, audit.OutcomeDenied, entry.Outcome)
				assert.Equal(t, audit.SSH, entry.Surface)
				assert.Equal(t, "alice", entry.Actor)
				assert.Contains(t, entry.Detail, "via=ai")
			}
		})
	}
}

// TestReadOnlyProfileBlocksAICandidateEdits verifies that a custom profile
// allowing request ai in edit and show in run while denying config set/delete
// lets read tools run while denying candidate_set and candidate_delete without
// mutating candidate state, and records ActionAIToolCall with OutcomeDenied.
//
// VALIDATES: AC-5 -- read-only AI profile cannot mutate candidate configuration.
// PREVENTS: AI tools escalating past the operator's authz profile.
func TestReadOnlyProfileBlocksAICandidateEdits(t *testing.T) {
	store := authz.NewStore()
	store.AddProfile(authz.Profile{
		Name: "ai-readonly",
		Run:  authz.Section{Default: authz.Allow},
		Edit: authz.Section{
			Default: authz.Deny,
			Entries: []authz.Entry{{Number: 10, Action: authz.Allow, Match: "request ai"}},
		},
	})
	log, err := audit.NewMemory(audit.DefaultMaxEntries)
	require.NoError(t, err)

	aiSess := &aiSessionContext{
		Enabled:    true,
		Provider:   ai.ProviderAnthropic,
		Model:      "claude-sonnet-4-6",
		Username:   "bob",
		RemoteAddr: "192.0.2.20:2222",
		Authorizer: (authz.StoreAuthorizer{Store: store}).BindProfiles([]string{"ai-readonly"}),
		Recorder:   log,
	}

	var mutated atomic.Int32
	bridge := &hubAIToolBridge{
		aiSess: aiSess,
		executor: func(string) (*plugin.RenderedResponse, error) {
			return &plugin.RenderedResponse{Output: "bgp ok"}, nil
		},
		candidate: cli.AICandidateOps{
			Set: func(context.Context, string) (string, error) {
				mutated.Add(1)
				return "mutated", nil
			},
			Delete: func(context.Context, string) (string, error) {
				mutated.Add(1)
				return "deleted", nil
			},
		},
	}

	out, err := bridge.Execute(t.Context(), "show bgp")
	require.NoError(t, err)
	assert.Equal(t, "bgp ok", out)

	_, setErr := bridge.CandidateSet(t.Context(), "bgp router-id 1.2.3.4")
	require.Error(t, setErr)
	assert.Contains(t, setErr.Error(), `"ai-readonly"`)

	_, delErr := bridge.CandidateDelete(t.Context(), "bgp peer edge1")
	require.Error(t, delErr)
	assert.Contains(t, delErr.Error(), `"ai-readonly"`)
	assert.Zero(t, mutated.Load(), "candidate callbacks must not run when authz denies")

	entries := log.Query(audit.Filter{})
	require.Len(t, entries, 3)
	assert.Equal(t, audit.OutcomeSuccess, entries[0].Outcome)
	assert.Equal(t, audit.OutcomeDenied, entries[1].Outcome)
	assert.Equal(t, audit.OutcomeDenied, entries[2].Outcome)

	// Fail closed when session context or authorizer is nil.
	for _, tc := range []struct {
		name   string
		aiSess *aiSessionContext
	}{
		{name: "nil session", aiSess: nil},
		{name: "nil authorizer", aiSess: &aiSessionContext{Enabled: true, Username: "bob"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var nilMutated atomic.Int32
			nilBridge := &hubAIToolBridge{
				aiSess: tc.aiSess,
				candidate: cli.AICandidateOps{
					Set: func(context.Context, string) (string, error) {
						nilMutated.Add(1)
						return "mutated", nil
					},
					Delete: func(context.Context, string) (string, error) {
						nilMutated.Add(1)
						return "deleted", nil
					},
				},
			}
			_, errSet := nilBridge.CandidateSet(t.Context(), "bgp router-id 1.2.3.4")
			require.Error(t, errSet)
			assert.Contains(t, errSet.Error(), "no applicable authorization profile")
			_, errDel := nilBridge.CandidateDelete(t.Context(), "bgp peer edge1")
			require.Error(t, errDel)
			assert.Contains(t, errDel.Error(), "no applicable authorization profile")
			assert.Zero(t, nilMutated.Load(), "candidate callbacks must not run when session or authorizer is nil")
		})
	}
}

// TestAIAuditAttributionRecordsOperatorAndSource verifies that AI turns and
// tool calls write ActionAITurn/ActionAIToolCall with Surface=SSH, operator
// identity, via=ai redacted Detail, and that ze_execute routes through the
// shared Dispatcher accounting hook.
//
// VALIDATES: AC-6 -- structured AI audit attribution and shared Dispatcher accounting.
// PREVENTS: unattributed AI tool calls or leaked secrets in audit details.
func TestAIAuditAttributionRecordsOperatorAndSource(t *testing.T) {
	t.Cleanup(ai.ResetRunnerForTest)
	ai.ResetRunnerForTest()
	dispatcher := plugindispatch.NewDispatcher()
	accounting := &recordingAccountingHook{}
	dispatcher.SetAccountingHook(accounting)
	require.NoError(t, dispatcher.Register("show bgp", func(*plugindispatch.CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
		return plugin.NewResponse(plugin.StatusDone, plugin.Map{"status": "ok"}), nil
	}, "show bgp status"))

	store := authz.NewStore()
	store.InstallBuiltinProfiles()
	log, err := audit.NewMemory(audit.DefaultMaxEntries)
	require.NoError(t, err)

	authorizer := (authz.StoreAuthorizer{Store: store}).BindProfiles([]string{"admin"})
	exec := func(cmdline string) (*plugin.RenderedResponse, error) {
		resp, dErr := dispatcher.Dispatch(&plugindispatch.CommandContext{
			RequestContext: t.Context(),
			Username:       "carol",
			RemoteAddr:     "192.0.2.30:2222",
			Surface:        audit.SSH,
			Authorizer:     authorizer,
		}, cmdline)
		return &plugin.RenderedResponse{Response: resp, Output: "ok"}, dErr
	}

	aiSess := &aiSessionContext{
		Enabled:    true,
		Provider:   ai.ProviderOpenAI,
		Model:      "gpt-test",
		Username:   "carol",
		RemoteAddr: "192.0.2.30:2222",
		Authorizer: authorizer,
		Recorder:   log,
		DialAI: func(context.Context, string, string) (net.Conn, error) {
			return nil, errors.New("unused stub dial")
		},
	}

	ai.RegisterRunner(&stubHubAIRunner{
		fn: func(ctx context.Context, req ai.Request, _ func(ai.Event)) error {
			_, execErr := req.Tools.Execute(ctx, "show bgp")
			require.NoError(t, execErr)
			_, setErr := req.Tools.CandidateSet(ctx, "system authentication user demo password super-secret-pw")
			require.NoError(t, setErr)
			return nil
		},
	})

	cand := cli.AICandidateOps{
		Set: func(_ context.Context, stmt string) (string, error) {
			return "staged: " + stmt, nil
		},
	}
	err = aiFactoryForSession(exec, aiSess)(t.Context(), "check bgp and set password demo-prompt-secret", cand, nil)
	require.NoError(t, err)

	assert.Equal(t, []string{"show bgp"}, accounting.commands, "ze_execute must flow through shared Dispatcher accounting hook")

	entries := log.Query(audit.Filter{})
	require.Len(t, entries, 3)
	for _, entry := range entries {
		assert.Equal(t, audit.SSH, entry.Surface)
		assert.Equal(t, "carol", entry.Actor)
		assert.Equal(t, "192.0.2.30:2222", entry.RemoteAddr)
		assert.Contains(t, entry.Detail, "via=ai")
		assert.NotContains(t, entry.Detail, "super-secret-pw", "secret value must be masked in audit detail")
	}
	assert.Equal(t, audit.ActionAIToolCall, entries[0].Action)
	assert.Equal(t, audit.ActionAIToolCall, entries[1].Action)
	assert.Equal(t, audit.ActionAITurn, entries[2].Action)
}
