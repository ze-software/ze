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
