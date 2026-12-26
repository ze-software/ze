// Design: docs/architecture/l2tp/bng-5-pppoe.md -- the answer of a PPPoE command while no service is published
// Related: pppoe.go -- serviceAbsence and the handlers that answer it

package cmd

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/l2tp/pppoe"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

type pppoeUnavailableCase struct {
	name    string
	handler plugindispatch.Handler
	args    []string
	limitID string
	pipeOp  string
}

var pppoeUnavailableCases = []pppoeUnavailableCase{
	{name: "summary", handler: handleSummary},
	{name: "session list", handler: handleSession},
	{name: "session", handler: handleSession, limitID: "5"},
	{name: "statistics", handler: handleSummary, pipeOp: pipeOpStatistics},
	{name: "interfaces", handler: handleInterfaces},
}

// pppoeUnavailableServer answers a plugin server whose post-startup fan-out
// is held (starting true) or held then released (starting false).
func pppoeUnavailableServer(t *testing.T, starting bool) *pluginserver.Server {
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

// runPPPoEUnavailable runs one case with no published service and answers
// the three lines of its operator error: problem, why and fix.
func runPPPoEUnavailable(t *testing.T, server *pluginserver.Server, test pppoeUnavailableCase) []string {
	t.Helper()
	pppoe.PublishService(nil)
	validated := commandtest.Args(test.args...)
	if test.limitID != "" {
		validated = validated.WithPipeOperations([]command.PipeOperation{
			{Name: pipeOpLimit, Args: []string{limitKeyID, test.limitID}},
		})
	} else if test.pipeOp != "" {
		validated = validated.WithPipeOperations([]command.PipeOperation{{Name: test.pipeOp}})
	}
	resp, err := test.handler(&plugindispatch.CommandContext{Server: server}, validated)
	require.NoError(t, err)
	require.Equal(t, plugin.StatusError, resp.Status)
	lines := strings.Split(resp.Error, "\n")
	require.Len(t, lines, 3, "an operator error is problem, why and fix: %q", resp.Error)
	require.Equal(t, "pppoe: subsystem not running", lines[0])
	return lines
}

// VALIDATES: a PPPoE command reached while ze still starts its subsystems
// says so and names the command to run again.
// PREVENTS: "pppoe: subsystem not running" with no reason and no fix in the
// window between the plugins' start and the subsystems' start.
// MUTATION: answering SubsystemPhaseStarted from SubsystemPhaseOf turns this red.
func TestPPPoECommandWhileStartingNamesTheStatusCommand(t *testing.T) {
	server := pppoeUnavailableServer(t, true)
	for _, test := range pppoeUnavailableCases {
		t.Run(test.name, func(t *testing.T) {
			lines := runPPPoEUnavailable(t, server, test)
			require.Contains(t, lines[1], "still starting")
			require.Equal(t, "fix: show pppoe", lines[2])
		})
	}
}

// VALIDATES: a PPPoE command reached after ze started with PPPoE idle says
// why and names the config that starts discovery, with no restart.
// PREVENTS: the "starting" answer for an idle PPPoE that a commit would start.
func TestPPPoECommandAfterStartNamesTheEnableFix(t *testing.T) {
	server := pppoeUnavailableServer(t, false)
	for _, test := range pppoeUnavailableCases {
		t.Run(test.name, func(t *testing.T) {
			lines := runPPPoEUnavailable(t, server, test)
			require.Contains(t, lines[1], "pppoe enabled is true")
			require.Contains(t, lines[1], "without a restart")
			require.Equal(t, "fix: set pppoe enabled true", lines[2])
		})
	}
}
