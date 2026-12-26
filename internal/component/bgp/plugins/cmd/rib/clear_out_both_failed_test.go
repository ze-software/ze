// Design: docs/architecture/api/commands.md -- clear bgp rib out is run by bgp-rib and by the reactor
// Related: rib.go -- combineClearOutResults, clearOutBothFailed
package rib

import (
	"errors"
	"net"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestClearRibOutBothFailuresKeepTheirReasons words the two failures of a
// clear bgp rib out, bgp-rib's as each form it arrives in: a Go error with a
// cause, and an error response with no Go error beside it, whose text is an
// operator error or bgp-rib's own words.
//
// VALIDATES: the refusal holds the problem, the reason and the cause of each
// failure, and one fix, bgp-rib's where it has one.
// PREVENTS: "Cannot run clear bgp rib out on plugin bgp-rib" without the event
// failure that caused it, and a refusal of bgp-rib that no text reports because
// the reactor failed too.
func TestClearRibOutBothFailuresKeepTheirReasons(t *testing.T) {
	const (
		cannotRun = "Cannot run clear bgp rib out on plugin bgp-rib"
		undrained = "Queued events were not applied, so the command was not sent"
		cause     = "bgp-rib refused the event: no such source"
	)
	drained := opererr.Wrap(errors.New(cause), cannotRun, undrained, "ze show errors")
	restart := opererr.Wrap(errors.New(cause), cannotRun, undrained, "ze request plugin restart bgp-rib")
	resendErr := errors.New("reactor resend failed")
	for _, tc := range []struct {
		name   string
		answer *plugin.Response
		err    error
		holds  []string
		fix    string
	}{
		{"failed drain", nil, drained, []string{cannotRun, undrained, cause}, "ze show errors"},
		{"operator error text", &plugin.Response{Status: plugin.StatusError, Error: restart.Error()}, nil,
			[]string{cannotRun, undrained, cause}, "ze request plugin restart bgp-rib"},
		{"own words", &plugin.Response{Status: plugin.StatusError, Error: cause}, nil, []string{cause}, "ze show errors"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := combineClearOutResults(tc.answer, tc.err, 0, 0, 0, resendErr)
			require.ErrorIs(t, err, resendErr)
			require.NotNil(t, resp)
			assert.Equal(t, plugin.StatusError, resp.Status)
			for _, want := range append(tc.holds, resendErr.Error()) {
				assert.Contains(t, resp.Error, want)
			}
			assert.NotContains(t, resp.Error, "did not resend its routes", "bgp-rib can have resent them")
			assert.Equal(t, 1, strings.Count(resp.Error, "fix: "), "one fix in:\n%s", resp.Error)
			assert.True(t, strings.HasSuffix(resp.Error, "\nfix: "+tc.fix), "the fix is the last line of:\n%s", resp.Error)
		})
	}
}

// TestClearRibOutWarnsOfAStoppedRIB words a clear bgp rib out the reactor
// completed for its own peers while bgp-rib did nothing.
//
// VALIDATES: a bgp-rib that stopped is named with its restart, in a warning
// beside the reactor's counts and in the refusal when the reactor failed too,
// whether or not ze has released its commands; a daemon that runs no bgp-rib
// gets the reactor's answer alone.
// PREVENTS: an answer that reads as complete while the routes of every peer
// bgp-rib serves were not resent.
func TestClearRibOutWarnsOfAStoppedRIB(t *testing.T) {
	resendErr := errors.New("reactor resend failed")
	for _, tc := range []struct {
		name  string
		cause error
		warns bool
	}{
		{"stopped", plugindispatch.ErrPluginProcessNotRunning, true},
		{"stopped and its commands released", plugindispatch.ErrConfiguredPluginNotRunning, true},
		{"none configured", plugindispatch.ErrUnknownCommand, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			down := opererr.Wrap(tc.cause, `plugin "bgp-rib" is not running`,
				"only the running plugin answers it", "ze request plugin restart bgp-rib")
			answered, err := combineClearOutResults(nil, down, 3, 0, 1, nil)
			require.NoError(t, err)
			assert.Equal(t, plugin.StatusDone, answered.Status)
			failed, err := combineClearOutResults(nil, down, 0, 0, 0, resendErr)
			require.ErrorIs(t, err, resendErr)
			assert.Equal(t, plugin.StatusError, failed.Status)

			if !tc.warns {
				assert.Empty(t, answered.Warnings)
				assert.Equal(t, resendErr.Error(), failed.Error)
				return
			}
			require.Len(t, answered.Warnings, 1)
			assert.Contains(t, answered.Warnings[0], "bgp-rib did not resend its routes")
			assert.Contains(t, answered.Warnings[0], "Run ze request plugin restart bgp-rib, then run the clear again")
			assert.Contains(t, failed.Error, `plugin "bgp-rib" is not running`)
			assert.Contains(t, failed.Error, resendErr.Error())
			assert.True(t, strings.HasSuffix(failed.Error, "\nfix: ze request plugin restart bgp-rib"),
				"the fix is the last line of:\n%s", failed.Error)
		})
	}
}

// TestClearRibOutWarnsOnceTheCommandsAreReleased runs clear bgp rib out on a
// daemon where no plugin registers the command and the reactor resent routes.
//
// VALIDATES: the answer is the reactor's counts, with the warning and the
// restart where the configuration runs bgp-rib, and alone where it does not.
// PREVENTS: a bgp-rib that stopped answered as a daemon that runs none.
func TestClearRibOutWarnsOnceTheCommandsAreReleased(t *testing.T) {
	// The shipped ze compiles bgp-rib in, and the refusal names the plugin the
	// registry says serves the command, so this binary registers it too.
	snapshot := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snapshot) })
	if !registry.Has("bgp-rib") {
		require.NoError(t, registry.Register(registry.Registration{
			Name:        "bgp-rib",
			Description: "stand-in for the compiled-in plugin that serves clear bgp rib out",
			Commands:    []rpc.CommandDecl{{Name: cmdRibClearOut}},
			RunEngine:   func(net.Conn) int { return 0 },
			CLIHandler:  func([]string) int { return 0 },
		}))
	}
	for name, configs := range map[string][]plugin.PluginConfig{
		"configured":     {{Name: "bgp-rib", Internal: true}},
		"not configured": nil,
	} {
		t.Run(name, func(t *testing.T) {
			srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, &mockClearOutResender{resent: 3, peers: 1})
			require.NoError(t, err)
			srv.SetProcessManagerForTest(process.NewProcessManager(configs))

			resp, err := srv.Dispatcher().Dispatch(
				&plugindispatch.CommandContext{Server: srv, Sender: plugin.OperatorSender()},
				cmdRibClearOut+" *",
			)
			require.NoError(t, err)
			require.NotNil(t, resp)
			assert.Equal(t, plugin.StatusDone, resp.Status)
			if configs == nil {
				assert.Empty(t, resp.Warnings)
				return
			}
			require.Len(t, resp.Warnings, 1)
			assert.Contains(t, resp.Warnings[0], "Run ze request plugin restart bgp-rib, then run the clear again")
		})
	}
}

// TestClearRibOutBothFailuresPrintOneFix runs clear bgp rib out when ze has no
// connection to bgp-rib and the reactor's own resend fails too.
//
// VALIDATES: the refusal names both failures, wraps both, and prints one fix,
// bgp-rib's restart, whether or not the reactor's failure carries a fix.
// PREVENTS: two refusals joined into a text with two fix lines, the first of
// them in the middle of it.
func TestClearRibOutBothFailuresPrintOneFix(t *testing.T) {
	for name, resendErr := range map[string]error{
		"plain":          errors.New("reactor resend failed"),
		"operator error": opererr.New("reactor resend failed", "the peer closed", "ze show bgp peer"),
	} {
		t.Run(name, func(t *testing.T) {
			srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, &mockClearOutResender{err: resendErr})
			require.NoError(t, err)
			config := plugin.PluginConfig{Name: "bgp-rib", Internal: true}
			srv.SetProcessManagerForTest(process.NewProcessManager([]plugin.PluginConfig{config}))
			proc := process.NewProcess(config)
			proc.SetRunning(true)
			for _, res := range srv.Dispatcher().Registry().Register(proc, []plugindispatch.CommandDef{{Name: cmdRibClearOut}}) {
				require.True(t, res.OK, "register %s: %s", res.Name, res.Error)
			}

			resp, err := srv.Dispatcher().Dispatch(
				&plugindispatch.CommandContext{Server: srv, Sender: plugin.OperatorSender()},
				cmdRibClearOut+" *",
			)
			require.ErrorIs(t, err, resendErr)
			require.ErrorIs(t, err, plugindispatch.ErrPluginConnectionClosed)
			require.NotNil(t, resp)
			assert.Equal(t, plugin.StatusError, resp.Status)
			assert.Contains(t, resp.Error, `the connection to plugin "bgp-rib"`)
			assert.Contains(t, resp.Error, "reactor resend failed")
			assert.Equal(t, 1, strings.Count(resp.Error, "fix: "), "one fix in:\n%s", resp.Error)
			assert.True(t, strings.HasSuffix(resp.Error, "\nfix: ze request plugin restart bgp-rib"), "the fix is the last line of:\n%s", resp.Error)
		})
	}
}
