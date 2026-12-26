// Design: docs/architecture/cli/error-surface.md -- the refusal a BGP command gives on a daemon that runs no BGP

package server_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

// bgpLinesOnARouterWithoutBGP is one operator line per BGP command package and
// per guard site of the peer package. sendFormsAtTheirNewPath holds the send
// family, so it is not repeated here.
var bgpLinesOnARouterWithoutBGP = []string{
	"show bgp",
	"show bgp peer",
	"show policy chain",
	"show announcements",
	"create bgp peer 192.0.2.7 asn 65002 local-address auto",
	"delete bgp peer 192.0.2.1",
	"update bgp config",
	"clear bgp rib advertised *",
	"request bgp reset all",
	"request peer 192.0.2.1 teardown 2",
	"request peer 192.0.2.1 notify 6 2",
	"request peer 192.0.2.1 disable",
	"request peer 192.0.2.1 enable",
	"request peer 192.0.2.1 pause",
	"request peer 192.0.2.1 flush",
	"request peer 192.0.2.1 refresh ipv4/unicast",
	"request commit start maintenance",
}

// TestBGPCommandsSayThatBGPIsNotRunning dispatches each BGP command on the
// daemon an operator with no bgp block has: the plugin server holds its
// Coordinator, and no BGP reactor is attached to it.
//
// VALIDATES: every line is refused with the one shared problem line, as the
// error and as the response, and the fix ends the message.
// PREVENTS: a command answering for the Coordinator: "no peer matches
// selector", "no reactor loaded", a flush reported as done, or an empty list.
func TestBGPCommandsSayThatBGPIsNotRunning(t *testing.T) {
	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, plugin.NewCoordinator(nil))
	require.NoError(t, err)

	lines := append([]string{}, bgpLinesOnARouterWithoutBGP...)
	for _, form := range sendFormsAtTheirNewPath {
		lines = append(lines, form.line)
	}
	for _, line := range lines {
		t.Run(line, func(t *testing.T) {
			ctx := &plugindispatch.CommandContext{Server: server, Sender: plugin.OperatorSender()}
			resp, dispatchErr := server.Dispatcher().Dispatch(ctx, line)
			require.Error(t, dispatchErr)
			problem, _, _ := strings.Cut(dispatchErr.Error(), "\n")
			assert.Equal(t, plugin.BGPNotRunningProblem, problem)
			require.NotNil(t, resp)
			assert.Equal(t, plugin.StatusError, resp.Status)
			assert.True(t, strings.HasPrefix(resp.Error, plugin.BGPNotRunningProblem+"\n"), "got %q", resp.Error)
			assert.True(t, strings.HasSuffix(resp.Error, "\nfix: ze config edit"), "the fix must end the message: %q", resp.Error)
		})
	}
}
