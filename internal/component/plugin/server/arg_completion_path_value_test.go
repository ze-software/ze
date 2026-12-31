// Design: docs/architecture/cli/command-completion.md -- path-value and ContextArgCompleter completion

package server

import (
	"errors"
	"net"
	"regexp"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/opererr"
)

type pathValueTestAuthz struct {
	typedCalls  [][]string
	explicit    [][]string
	localCalls  [][]string
	denyTokens  map[string]bool
	denyLocalOn string
}

func (a *pathValueTestAuthz) Authorize(_, _, _ string, _ bool) bool {
	return true
}

func (a *pathValueTestAuthz) AuthorizeCommandArgs(_, _, cmd string, args []string, _ string, _ bool) bool {
	tokens := append([]string{cmd}, args...)
	a.typedCalls = append(a.typedCalls, tokens)
	for _, tok := range tokens {
		if a.denyTokens[tok] {
			return false
		}
	}
	return true
}

func (a *pathValueTestAuthz) AuthorizeExplicit(_, _, _ string, tokens []string, _ bool) bool {
	a.explicit = append(a.explicit, slices.Clone(tokens))
	for _, tok := range tokens {
		if a.denyTokens[tok] {
			return false
		}
	}
	return true
}

func (a *pathValueTestAuthz) AuthorizeLocalScope(_, cmd string, args []string, _ bool) bool {
	tokens := append([]string{cmd}, args...)
	a.localCalls = append(a.localCalls, tokens)
	if a.denyLocalOn == "" {
		return true
	}
	return !slices.Contains(tokens, a.denyLocalOn)
}

type noLocalScopeAuthz struct{}

func (noLocalScopeAuthz) Authorize(_, _, _ string, _ bool) bool { return true }

var errRelayTimeout = opererr.New("device timeout", "the device did not answer within two seconds", "request fleet command device edge-01 help")

func testRelayPathDefs(withPattern bool) []command.ArgDef {
	var patterns []*regexp.Regexp
	if withPattern {
		patterns = []*regexp.Regexp{regexp.MustCompile(`^[a-z0-9-]+( [a-z0-9-]+)*$`)}
	}
	deviceName := commandtest.Must(command.NewStringArg("name", nil, patterns, command.ArgOptions{Mandatory: true}))
	deviceName = deviceName.WithAnchor("device")
	inner := commandtest.Must(command.NewStringArg("command", nil, nil, command.ArgOptions{Mandatory: true, Rest: true}))
	return []command.ArgDef{deviceName, inner}
}

func testMultiPathDefs() []command.ArgDef {
	region := commandtest.Must(command.NewStringArg("region", nil, []*regexp.Regexp{regexp.MustCompile(`^[a-z]+$`)}, command.ArgOptions{Mandatory: true}))
	region = region.WithAnchor("region")
	deviceName := commandtest.Must(command.NewStringArg("name", nil, nil, command.ArgOptions{Mandatory: true}))
	deviceName = deviceName.WithAnchor("device")
	inner := commandtest.Must(command.NewStringArg("command", nil, nil, command.ArgOptions{Mandatory: true, Rest: true}))
	return []command.ArgDef{region, deviceName, inner}
}

func pvNoopHandler(*dispatch.CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
	return &plugin.Response{Status: plugin.StatusDone}, nil
}

func completionList(t *testing.T, resp *plugin.Response) []dispatch.Completion {
	t.Helper()
	require.NotNil(t, resp)
	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok)
	list, ok := data[fieldCompletions].([]dispatch.Completion)
	require.True(t, ok)
	return list
}

// TestArgCompletePathValue verifies command-name path-value parsing, path-value
// validation, ContextArgCompleter Selector delivery, ArgumentCommandLine inner-word
// Tab authorization, local-scope path-value filtering, and error propagation.
func TestArgCompletePathValue(t *testing.T) {
	t.Run("selectors, space value, and invalid path value refused", func(t *testing.T) {
		d := dispatch.NewDispatcher()
		var gotSelector string
		var gotReq dispatch.ArgCompletionRequest
		require.NoError(t, d.RegisterWithOptions("request test device run", pvNoopHandler, "Run command", dispatch.RegisterOptions{
			ArgDefs:             testRelayPathDefs(true),
			ArgumentCommandLine: true,
			CompleteWithContext: func(ctx *dispatch.CommandContext, req dispatch.ArgCompletionRequest) ([]dispatch.Completion, error) {
				gotSelector = ctx.Selector("name")
				gotReq = req
				return []dispatch.Completion{{Value: "peer"}, {Value: "paths"}}, nil
			},
		}))

		ctx := &dispatch.CommandContext{Server: &Server{dispatcher: d}, RequestContext: t.Context(), Username: "alice"}

		// Valid quoted path value carrying a space reaches Selectors unchanged.
		resp, err := handleArgComplete(ctx, `request test device "edge 01" run`, []string{"show", "bgp"}, "pe")
		require.NoError(t, err)
		assert.Equal(t, "edge 01", gotSelector)
		assert.Empty(t, ctx.Selectors, "caller context must not be mutated")
		assert.Equal(t, "show bgp pe", gotReq.InnerLine)
		assert.Equal(t, []dispatch.Completion{{Value: "peer"}}, completionList(t, resp))

		// Invalid path value is refused before authorization or completion runs.
		authz := &pathValueTestAuthz{}
		called := false
		d2 := dispatch.NewDispatcher()
		require.NoError(t, d2.RegisterWithOptions("request test device run", pvNoopHandler, "Run command", dispatch.RegisterOptions{
			ArgDefs:             testRelayPathDefs(true),
			ArgumentCommandLine: true,
			CompleteWithContext: func(*dispatch.CommandContext, dispatch.ArgCompletionRequest) ([]dispatch.Completion, error) {
				called = true
				return nil, nil
			},
		}))
		d2.SetAuthorizer(authz)
		ctx2 := &dispatch.CommandContext{Server: &Server{dispatcher: d2}, RequestContext: t.Context(), Username: "alice"}
		_, err = handleArgComplete(ctx2, `request test device "INVALID!" run`, nil, "sh")
		require.Error(t, err)
		assert.False(t, called)
		assert.Empty(t, authz.typedCalls)
	})

	t.Run("Tab inner-word authorization parity and denial before completer", func(t *testing.T) {
		cases := []struct {
			name      string
			completed []string
			partial   string
			wantAuthz []string
			wantInner string
			wantCands []dispatch.Completion
		}{
			{
				name:      "quoted unfinished word",
				completed: nil,
				partial:   "show bgp pe",
				wantAuthz: []string{"request", "test", "device", "edge-01", "run", "show", "bgp"},
				wantInner: "show bgp pe",
				wantCands: []dispatch.Completion{{Value: "peer"}},
			},
			{
				name:      "unquoted unfinished word",
				completed: []string{"show", "bgp"},
				partial:   "pe",
				wantAuthz: []string{"request", "test", "device", "edge-01", "run", "show", "bgp"},
				wantInner: "show bgp pe",
				wantCands: []dispatch.Completion{{Value: "peer"}},
			},
			{
				name:      "quoted trailing space",
				completed: nil,
				partial:   "show bgp peer ",
				wantAuthz: []string{"request", "test", "device", "edge-01", "run", "show", "bgp", "peer"},
				wantInner: "show bgp peer ",
				wantCands: []dispatch.Completion{{Value: "neighbor"}, {Value: "summary"}},
			},
			{
				name:      "unquoted trailing space",
				completed: []string{"show", "bgp", "peer"},
				partial:   "",
				wantAuthz: []string{"request", "test", "device", "edge-01", "run", "show", "bgp", "peer"},
				wantInner: "show bgp peer ",
				wantCands: []dispatch.Completion{{Value: "neighbor"}, {Value: "summary"}},
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				d := dispatch.NewDispatcher()
				var gotInner string
				require.NoError(t, d.RegisterWithOptions("request test device run", pvNoopHandler, "Run command", dispatch.RegisterOptions{
					ArgDefs:             testRelayPathDefs(false),
					ArgumentCommandLine: true,
					CompleteWithContext: func(_ *dispatch.CommandContext, req dispatch.ArgCompletionRequest) ([]dispatch.Completion, error) {
						gotInner = req.InnerLine
						if tc.wantCands[0].Value == "peer" {
							return []dispatch.Completion{{Value: "peer"}, {Value: "other"}}, nil
						}
						return []dispatch.Completion{{Value: "neighbor"}, {Value: "summary"}}, nil
					},
				}))

				authz := &pathValueTestAuthz{}
				d.SetAuthorizer(authz)
				ctx := &dispatch.CommandContext{Server: &Server{dispatcher: d}, RequestContext: t.Context(), Username: "alice"}

				resp, err := handleArgComplete(ctx, "request test device edge-01 run", tc.completed, tc.partial)
				require.NoError(t, err)
				require.Len(t, authz.typedCalls, 1)
				assert.Equal(t, tc.wantAuthz, authz.typedCalls[0])
				assert.Equal(t, tc.wantInner, gotInner)
				assert.Equal(t, tc.wantCands, completionList(t, resp))
			})
		}

		// Completed denied word refuses Tab before completer runs; unfinished denied word cannot deny yet.
		d := dispatch.NewDispatcher()
		calls := 0
		require.NoError(t, d.RegisterWithOptions("request test device run", pvNoopHandler, "Run command", dispatch.RegisterOptions{
			ArgDefs:             testRelayPathDefs(false),
			ArgumentCommandLine: true,
			CompleteWithContext: func(*dispatch.CommandContext, dispatch.ArgCompletionRequest) ([]dispatch.Completion, error) {
				calls++
				return []dispatch.Completion{{Value: "secret"}}, nil
			},
		}))
		authz := &pathValueTestAuthz{denyTokens: map[string]bool{"bgp": true}}
		d.SetAuthorizer(authz)
		ctx := &dispatch.CommandContext{Server: &Server{dispatcher: d}, RequestContext: t.Context(), Username: "alice"}

		// "bgp" is unfinished here -> not denied yet, completer runs.
		_, err := handleArgComplete(ctx, "request test device edge-01 run", []string{"show"}, "bgp")
		require.NoError(t, err)
		assert.Equal(t, 1, calls)

		// "bgp" is complete here ("show bgp ") -> denied before completer runs.
		_, err = handleArgComplete(ctx, "request test device edge-01 run", nil, "show bgp ")
		require.ErrorIs(t, err, dispatch.ErrUnauthorized)
		assert.Equal(t, 1, calls)
	})

	t.Run("RequireExplicitAuthz and error propagation", func(t *testing.T) {
		d := dispatch.NewDispatcher()
		require.NoError(t, d.RegisterWithOptions("request test device run", pvNoopHandler, "Run command", dispatch.RegisterOptions{
			ArgDefs:              testRelayPathDefs(false),
			ArgumentCommandLine:  true,
			RequireExplicitAuthz: true,
			CompleteWithContext: func(*dispatch.CommandContext, dispatch.ArgCompletionRequest) ([]dispatch.Completion, error) {
				return nil, errRelayTimeout
			},
		}))
		authz := &pathValueTestAuthz{denyTokens: map[string]bool{"bad": true}}
		d.SetAuthorizer(authz)
		ctx := &dispatch.CommandContext{Server: &Server{dispatcher: d}, RequestContext: t.Context(), Username: "alice"}

		// Denied by explicit authorizer before completer runs.
		_, err := handleArgComplete(ctx, "request test device bad run", nil, "show")
		require.ErrorIs(t, err, dispatch.ErrUnauthorized)

		// Allowed caller receives the ContextArgCompleter opererr.
		resp, err := handleArgComplete(ctx, "request test device edge-01 run", nil, "show")
		require.ErrorIs(t, err, errRelayTimeout)
		assert.Equal(t, plugin.StatusError, resp.Status)

		// Plain error propagates cleanly too.
		plainErr := errors.New("plain completer error")
		dPlain := dispatch.NewDispatcher()
		require.NoError(t, dPlain.RegisterWithOptions("request test device run", pvNoopHandler, "Run command", dispatch.RegisterOptions{
			ArgDefs: testRelayPathDefs(false),
			CompleteWithContext: func(*dispatch.CommandContext, dispatch.ArgCompletionRequest) ([]dispatch.Completion, error) {
				return nil, plainErr
			},
		}))
		_, err = handleArgComplete(&dispatch.CommandContext{Server: &Server{dispatcher: dPlain}, RequestContext: t.Context(), Username: "alice"}, "request test device edge-01 run", nil, "")
		require.ErrorIs(t, err, plainErr)
	})

	t.Run("plugin command after path value returns empty", func(t *testing.T) {
		engineEnd, _ := net.Pipe()
		t.Cleanup(func() { _ = engineEnd.Close() })
		proc := process.NewProcess(plugin.PluginConfig{Name: "pv-plug"})
		proc.SetConn(muxPluginConn(t, engineEnd))
		markProcessRunning(t, proc)

		d := dispatch.NewDispatcher()
		require.NoError(t, d.RegisterWithOptions("request test device plug", pvNoopHandler, "Plug", dispatch.RegisterOptions{
			ArgDefs:     testRelayPathDefs(false),
			PluginProxy: true,
		}))
		res := d.Registry().Register(proc, []dispatch.CommandDef{{Name: "request test device plug", Completable: true}})
		require.True(t, res[0].OK)

		ctx := &dispatch.CommandContext{Server: &Server{dispatcher: d}, RequestContext: t.Context(), Username: "alice"}
		resp, err := handleArgComplete(ctx, "request test device edge-01 plug", nil, "")
		require.NoError(t, err)
		assert.Empty(t, completionList(t, resp))
	})

	t.Run("path-value completion local scope, first-in-order, no-authorizer, and unsupported-authorizer", func(t *testing.T) {
		d := dispatch.NewDispatcher()
		runCalls := 0
		opCalls := 0
		require.NoError(t, d.RegisterWithOptions("request test device run", pvNoopHandler, "Run", dispatch.RegisterOptions{
			ArgDefs:            testRelayPathDefs(false),
			CompletePathValues: []string{"name"},
			CompleteWithContext: func(_ *dispatch.CommandContext, req dispatch.ArgCompletionRequest) ([]dispatch.Completion, error) {
				opCalls++
				assert.Equal(t, "name", req.Leaf)
				return []dispatch.Completion{{Value: "edge-01"}, {Value: "edge-02"}, {Value: "core-01"}}, nil
			},
		}))
		// Register second command under the same prefix; path order puts operate before run.
		require.NoError(t, d.RegisterWithOptions("request test device operate", pvNoopHandler, "Operate", dispatch.RegisterOptions{
			ArgDefs:            testRelayPathDefs(false),
			CompletePathValues: []string{"name"},
			CompleteWithContext: func(*dispatch.CommandContext, dispatch.ArgCompletionRequest) ([]dispatch.Completion, error) {
				runCalls++
				return []dispatch.Completion{{Value: "edge-01"}, {Value: "edge-02"}, {Value: "core-01"}}, nil
			},
		}))

		// With LocalScopeAuthorizer, only matching prefix + allowed targets survive, with zero remote Authorize/AuthorizeCommandArgs calls.
		authz := &pathValueTestAuthz{denyLocalOn: "edge-02"}
		ctx := &dispatch.CommandContext{Server: &Server{dispatcher: d}, RequestContext: t.Context(), Username: "alice", Authorizer: authz}
		resp, err := handleArgComplete(ctx, "request test device", nil, "ed")
		require.NoError(t, err)
		assert.Equal(t, 1, runCalls, "first command in path order answers once")
		assert.Equal(t, 0, opCalls, "second sibling command must not be called")
		assert.Empty(t, authz.typedCalls, "path-value filtering must not invoke remote CommandArgsAuthorizer")
		assert.NotEmpty(t, authz.localCalls)
		assert.Equal(t, []dispatch.Completion{{Value: "edge-01"}}, completionList(t, resp))

		// Authorizer without LocalScopeAuthorizer fails closed (returns zero values).
		ctxNoLocal := &dispatch.CommandContext{Server: &Server{dispatcher: d}, RequestContext: t.Context(), Username: "alice", Authorizer: noLocalScopeAuthz{}}
		resp, err = handleArgComplete(ctxNoLocal, "request test device", nil, "ed")
		require.NoError(t, err)
		assert.Empty(t, completionList(t, resp))

		// Without any authorizer installed, all matching values stay.
		ctxOpen := &dispatch.CommandContext{Server: &Server{dispatcher: d}, RequestContext: t.Context(), Username: "alice"}
		resp, err = handleArgComplete(ctxOpen, "request test device", nil, "ed")
		require.NoError(t, err)
		assert.Equal(t, []dispatch.Completion{{Value: "edge-01"}, {Value: "edge-02"}}, completionList(t, resp))

		// Multi-value path validates earlier path value and passes it in Selectors.
		dMulti := dispatch.NewDispatcher()
		var gotRegion string
		require.NoError(t, dMulti.RegisterWithOptions("request multi region device run", pvNoopHandler, "Run", dispatch.RegisterOptions{
			ArgDefs:            testMultiPathDefs(),
			CompletePathValues: []string{"region", "name"},
			CompleteWithContext: func(c *dispatch.CommandContext, req dispatch.ArgCompletionRequest) ([]dispatch.Completion, error) {
				gotRegion = c.Selector("region")
				assert.Equal(t, "name", req.Leaf)
				return []dispatch.Completion{{Value: "edge-west-01"}}, nil
			},
		}))
		mCtx := &dispatch.CommandContext{Server: &Server{dispatcher: dMulti}, RequestContext: t.Context(), Username: "alice"}
		_, err = handleArgComplete(mCtx, "request multi region INVALID! device", nil, "")
		require.Error(t, err)

		resp, err = handleArgComplete(mCtx, "request multi region west device", nil, "edge")
		require.NoError(t, err)
		assert.Equal(t, "west", gotRegion)
		assert.Equal(t, []dispatch.Completion{{Value: "edge-west-01"}}, completionList(t, resp))
		var _ aaa.LocalScopeAuthorizer = (*pathValueTestAuthz)(nil)
	})
}
