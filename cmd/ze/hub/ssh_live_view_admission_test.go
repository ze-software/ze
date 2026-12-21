//go:build ze_ssh && ze_web && ze_bgp

// Design: docs/architecture/api/commands.md -- a live view opened from a typed line is admitted as a stream is.

package hub

import (
	"context"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/config/infra"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	zessh "github.com/ze-software/ze/internal/component/ssh"
)

// liveViewSession builds the interactive session model the daemon builds for
// user (buildSessionModelFactory), over apiServer and authorizer. Its
// executor counts the `show bgp` lines the dashboard polls with, and its ping
// view runs a counting factory in place of real probes.
func liveViewSession(t *testing.T, apiServer *pluginserver.Server, authorizer plugin.Authorizer, user string, polls, pings *atomic.Int32) cli.Model {
	t.Helper()
	srv, err := zessh.NewServer(zessh.Config{HostKeyPath: filepath.Join(t.TempDir(), "host-key")})
	require.NoError(t, err)
	srv.SetExecutorFactory(func(context.Context, string, string, plugin.Authorizer) zessh.CommandExecutor {
		return func(line string) (*plugin.RenderedResponse, error) {
			if line == "show bgp" {
				polls.Add(1)
			}
			return &plugin.RenderedResponse{Output: `{"peers":[]}`}, nil
		}
	})
	factory := buildSessionModelFactory(srv, infra.HookParams{
		APIServer: func() *pluginserver.Server { return apiServer },
	}, nil, nil)
	created, err := factory(t.Context(), user, "192.0.2.25:1234", authorizer, zessh.SessionRequest{})
	require.NoError(t, err)
	model, ok := created.(cli.Model)
	require.True(t, ok, "session model type = %T, want cli.Model", created)
	model.SetViewFactory(cli.ViewKeyPing, cli.PingFactory(func(context.Context, string, time.Duration, time.Duration, int, int) (<-chan map[string]any, context.CancelFunc, error) {
		pings.Add(1)
		return make(chan map[string]any), func() {}, nil
	}))
	t.Cleanup(func() { assert.NoError(t, model.Close()) })
	return model
}

// TestInteractiveLiveViewRefusedByProfile asks whether a typed line that
// opens a registered live view in an interactive SSH session or the `ze cli`
// TUI, the bare `monitor bgp` dashboard and the `monitor ping` view, is
// refused with the authorization error when the user's profile denies the
// command, before the view starts.
//
// VALIDATES: AC-46, its Security goal row, for the live views: the session
// model the daemon builds admits the view line through admitSSHStream
// (sshLiveViewAdmission), accounted and authorized as the exec stream is.
// PREVENTS: a profile that denies `monitor bgp` but allows `show bgp`
// opening the dashboard, whose polls run `show bgp`, and a profile that
// denies `monitor ping` starting probes from the daemon.
//
// Method: the real session model factory over the live AAA bundle authorizer
// the daemon hands its SSH server. Alice's profile denies the command; bob's
// allows every run command and is the control: the same line in his session
// opens the view, so the refusal is alice's profile entry and not a
// fail-closed authorizer. The dashboard's polls are counted at the session
// executor, the ping view's probes at its factory.
//
// MUTATION: delete the SetLiveViewAdmission calls in buildSessionModelFactory
// (session_factory.go); alice's line opens the view, the dashboard polls
// `show bgp` and the ping factory runs, and the zero counts fail.
func TestInteractiveLiveViewRefusedByProfile(t *testing.T) {
	cases := []struct {
		name, line, denied string
		opened             func(polls, pings *atomic.Int32) int32
	}{
		{"dashboard", "monitor bgp", "monitor bgp", func(polls, _ *atomic.Int32) int32 { return polls.Load() }},
		{"ping", "monitor ping 192.0.2.1", "monitor ping", func(_, pings *atomic.Int32) int32 { return pings.Load() }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server, accounting := startedMonitorServer(t)
			installMonitorProfiles(t, tc.denied)
			authorizer := liveAAABundleAuthorizer{}

			var alicePolls, alicePings atomic.Int32
			alice := liveViewSession(t, server, authorizer, "alice", &alicePolls, &alicePings)
			alice = typeSessionLine(t, &alice, tc.line)
			assert.Zero(t, tc.opened(&alicePolls, &alicePings), "a user whose profile denies %q opened its view", tc.line)
			require.Error(t, alice.Error(), "the refused line shows no refusal")
			assert.Equal(t, plugin.UnauthorizedMessage, alice.Error().Error(), "the operator does not read the authorization refusal")
			assert.Equal(t, []string{"alice|192.0.2.25:1234|" + tc.line}, accounting.starts,
				"the refused view line was not accounted as typed")
			assert.Len(t, accounting.stops, 1, "the refused line's accounting interval was left open")

			var bobPolls, bobPings atomic.Int32
			bob := liveViewSession(t, server, authorizer, "bob", &bobPolls, &bobPings)
			bob = typeSessionLine(t, &bob, tc.line)
			assert.NoError(t, bob.Error(), "a user whose profile allows %q was refused: the refusal is not the profile's", tc.line)
			assert.Equal(t, int32(1), tc.opened(&bobPolls, &bobPings), "the allowed line did not open its view")
			assert.Len(t, accounting.starts, 2, "the allowed view line was not accounted")
			assert.Len(t, accounting.stops, 1, "the allowed view's accounting interval closed while the view runs")
		})
	}
}

// TestSSHLiveViewAdmissionAdmitsAndEnforcesEditRBACForAI verifies that typed
// `request ai prompt <text>` and `request ai chat` lines are admitted through
// admitSSHAILiveView (edit RBAC + RFC 8907 accounting) instead of being
// rejected by admitSSHStream as unknown streaming commands.
//
// VALIDATES: live SSH `request ai prompt` and `request ai chat` admission under edit RBAC.
// PREVENTS: admitSSHStream rejecting non-streaming AI live views or checking `run` instead of `edit`.
func TestSSHLiveViewAdmissionAdmitsAndEnforcesEditRBACForAI(t *testing.T) {
	store := authz.NewStore()
	store.InstallBuiltinProfiles()
	baseAuthz := authz.StoreAuthorizer{Store: store}
	readOnlyAuthz := baseAuthz.BindProfiles([]string{"read-only"})
	adminAuthz := baseAuthz.BindProfiles([]string{"admin"})

	lines := []struct {
		name     string
		line     string
		viewKey  string
		waitCall bool
	}{
		{name: "one-shot", line: "request ai prompt explain bgp", viewKey: cli.ViewKeyAI, waitCall: true},
		{name: "chat", line: "request ai chat", viewKey: cli.ViewKeyAIChat, waitCall: false},
	}

	for _, ln := range lines {
		for _, tc := range []struct {
			name        string
			user        string
			authorizer  plugin.Authorizer
			wantErrSub  string
			wantAllowed bool
		}{
			{name: "read-only denied", user: "alice", authorizer: readOnlyAuthz, wantErrSub: "read-only"},
			{name: "nil authorizer fails closed", user: "nobody", authorizer: nil, wantErrSub: "no applicable authorization profile"},
			{name: "admin allowed", user: "admin", authorizer: adminAuthz, wantAllowed: true},
		} {
			t.Run(ln.name+"/"+tc.name, func(t *testing.T) {
				server, accounting := startedMonitorServer(t)
				var polls, pings atomic.Int32
				model := liveViewSession(t, server, tc.authorizer, tc.user, &polls, &pings)
				called := make(chan struct{}, 1)
				if ln.viewKey == cli.ViewKeyAI {
					model.SetViewFactory(cli.ViewKeyAI, cli.AIFactory(func(context.Context, string, cli.AICandidateOps, func(cli.AIEvent)) error {
						select {
						case called <- struct{}{}:
						default:
						}
						return nil
					}))
				} else {
					model.SetViewFactory(cli.ViewKeyAIChat, cli.AIChatFactory(func(context.Context, []cli.AIMessage, string, cli.AICandidateOps, func(cli.AIEvent)) error {
						select {
						case called <- struct{}{}:
						default:
						}
						return nil
					}))
				}

				model = typeSessionLine(t, &model, ln.line)
				assert.Equal(t, []string{tc.user + "|192.0.2.25:1234|" + ln.line}, accounting.starts)
				if !tc.wantAllowed {
					require.Error(t, model.Error())
					assert.Contains(t, model.Error().Error(), tc.wantErrSub)
					assert.Len(t, accounting.stops, 1, "denied AI view line must close its accounting interval")
					select {
					case <-called:
						t.Fatal("denied AI view line must not invoke the AI factory")
					default:
					}
					return
				}
				assert.NoError(t, model.Error())
				if ln.waitCall {
					select {
					case <-called:
					case <-time.After(2 * time.Second):
						t.Fatal("allowed request ai line did not invoke AIFactory")
					}
					return
				}
				assert.Empty(t, accounting.stops, "open request ai chat overlay must keep its accounting interval open")
			})
		}
	}
}

// TestSSHLiveViewAdmissionNamesProfileThroughLiveAAABundle verifies that the
// production AAA bundle authorizer chain (liveAAABundleAuthorizer ->
// liveLocalAuthorizer -> StoreAuthorizer, and liveAAABundleProfileAuthorizer ->
// boundStoreAuthorizer) forwards the denying profile name through
// aaa.DetailAuthorizer when refusing `request ai prompt` and `request ai chat`.
//
// VALIDATES: live SSH refusal names `"read-only"` instead of falling back to no applicable profile.
// PREVENTS: wrapper structs dropping DetailAuthorizer between SSH login and admitSSHAILiveView.
func TestSSHLiveViewAdmissionNamesProfileThroughLiveAAABundle(t *testing.T) {
	resetAAABundleForTest(t)
	store := authz.NewStore()
	store.InstallBuiltinProfiles()
	store.AssignProfiles("viewer", []string{"read-only"})
	users := []authz.UserConfig{{Name: "viewer", Hash: bcryptHash(t, "viewer-secret")}}
	publishAcceptedLocalIdentity(newAcceptedLocalIdentity(users, store, nil, ""))
	aaaBundle.Store(&aaa.Bundle{Authorizer: liveLocalAuthorizer{}})

	cases := []struct {
		name       string
		authorizer plugin.Authorizer
	}{
		{
			name:       "local live bundle",
			authorizer: aaa.AuthorizerForResult(liveAAABundleAuthorizer{}, aaa.AuthResult{Source: aaa.SourceLocal, Profiles: []string{"read-only"}}),
		},
		{
			name:       "remote bound profile bundle",
			authorizer: aaa.AuthorizerForResult(liveAAABundleAuthorizer{}, aaa.AuthResult{Source: "radius", Profiles: []string{"read-only"}}),
		},
	}

	for _, tc := range cases {
		for _, line := range []string{"request ai prompt hello", "request ai chat"} {
			t.Run(tc.name+"/"+line, func(t *testing.T) {
				server, accounting := startedMonitorServer(t)
				var polls, pings atomic.Int32
				model := liveViewSession(t, server, tc.authorizer, "viewer", &polls, &pings)
				model = typeSessionLine(t, &model, line)
				require.Error(t, model.Error())
				assert.Contains(t, model.Error().Error(), `denied by authorization profile "read-only"`)
				assert.Equal(t, []string{"viewer|192.0.2.25:1234|" + line}, accounting.starts)
				assert.Len(t, accounting.stops, 1)
			})
		}
	}
}
