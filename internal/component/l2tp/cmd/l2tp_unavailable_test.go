// Design: docs/guide/l2tp.md -- the answer of an L2TP command while no service is published
// Related: l2tp.go -- the handlers that answer it
// Related: session_teardown_match.go -- the match teardown that answers it

package cmd

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	l2tppkg "github.com/ze-software/ze/internal/component/l2tp"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

type l2tpUnavailableCase struct {
	name    string
	handler pluginserver.Handler
	args    []string
	limitID string
	pipeOp  string
}

// l2tpUnavailableCases covers every shape of handler that looks the service
// up: a plain read, a read after argument parsing, a bulk teardown, a
// teardown by ID, a teardown by match and the outgoing call.
var l2tpUnavailableCases = []l2tpUnavailableCase{
	{name: "summary", handler: handleSummary},
	{name: "tunnels", handler: handleTunnels},
	{name: "tunnel", handler: handleTunnel, limitID: "100"},
	{name: "sessions", handler: handleSessions},
	{name: "statistics", handler: handleSummary, pipeOp: pipeOpStatistics},
	{name: "listeners", handler: handleListeners},
	{name: "config", handler: handleConfig},
	{name: "tunnel-teardown-all", handler: handleTunnelTeardownAll},
	{name: "session-teardown-all", handler: handleSessionTeardownAll},
	{name: "session-teardown", handler: handleSessionTeardown, args: []string{"7", "reason", "maintenance"}},
	{name: "session-teardown-user", handler: handleSessionTeardownUser, args: []string{"alice@example.net"}},
	{name: "outgoing-call", handler: handleOutgoingCall},
}

// unavailableServer answers a plugin server whose post-startup fan-out is
// held (starting true) or held then released (starting false), as the hub
// arms and the engine releases it.
func unavailableServer(t *testing.T, starting bool) *pluginserver.Server {
	t.Helper()
	server, err := pluginserver.NewServer(nil, nil)
	require.NoError(t, err)
	release, err := server.HoldPostStartup()
	require.NoError(t, err)
	t.Cleanup(release)
	if !starting {
		release()
	}
	return server
}

// runUnavailable runs one case with no published service and answers the
// three lines of its operator error: problem, why and fix.
func runUnavailable(t *testing.T, server *pluginserver.Server, test l2tpUnavailableCase) []string {
	t.Helper()
	l2tppkg.PublishService(nil)
	ctx := &pluginserver.CommandContext{
		Server:         server,
		RequestContext: t.Context(),
		Selectors:      map[string]string{"remote": "lns1", "called": "5551234"},
	}
	validated := commandtest.Args(test.args...)
	if test.limitID != "" {
		validated = limitIDArgs(test.limitID, test.args...)
	} else if test.pipeOp != "" {
		validated = validated.WithPipeOperations([]command.PipeOperation{{Name: test.pipeOp}})
	}
	resp, err := test.handler(ctx, validated)
	require.NoError(t, err)
	require.Equal(t, plugin.StatusError, resp.Status)
	lines := strings.Split(resp.Error, "\n")
	require.Len(t, lines, 3, "an operator error is problem, why and fix: %q", resp.Error)
	require.Equal(t, "l2tp: subsystem not running", lines[0])
	return lines
}

// VALIDATES: an L2TP command reached while ze still starts its subsystems
// says so and names the command to run again, on every handler shape.
// PREVENTS: an operator told L2TP is not running, with no reason and no fix,
// in the window between the plugins' start and the subsystems' start.
// MUTATION: answering SubsystemPhaseStarted from SubsystemPhaseOf turns this red.
func TestL2TPCommandWhileStartingNamesTheStatusCommand(t *testing.T) {
	server := unavailableServer(t, true)
	for _, test := range l2tpUnavailableCases {
		t.Run(test.name, func(t *testing.T) {
			lines := runUnavailable(t, server, test)
			require.Contains(t, lines[1], "still starting")
			require.Equal(t, "fix: show l2tp", lines[2])
		})
	}
}

// VALIDATES: an L2TP command reached after ze started without L2TP says why
// and names the config that enables it, with the restart it needs.
// PREVENTS: the "starting" answer for a daemon that will never run L2TP.
func TestL2TPCommandAfterStartNamesTheEnableFix(t *testing.T) {
	server := unavailableServer(t, false)
	for _, test := range l2tpUnavailableCases {
		t.Run(test.name, func(t *testing.T) {
			lines := runUnavailable(t, server, test)
			require.Contains(t, lines[1], "no l2tp block")
			require.Contains(t, lines[1], "restart ze")
			require.Equal(t, "fix: set l2tp enabled true", lines[2])
		})
	}
}
