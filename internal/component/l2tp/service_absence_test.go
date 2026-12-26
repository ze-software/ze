// Design: docs/guide/l2tp.md -- the answer of an L2TP command while no service is published
// Related: service_absence.go -- ServiceUnavailableResponse
// Related: show_health.go -- handleShowL2TPHealth, the handler under test

package l2tp

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

// VALIDATES: show l2tp health with no published service answers the L2TP
// operator error, starting or started, rather than a bare string.
// PREVENTS: "l2tp subsystem not running" with no reason and no fix, spelt
// apart from every other L2TP command.
func TestShowL2TPHealthUnavailableIsAnOperatorError(t *testing.T) {
	for _, test := range []struct {
		name     string
		starting bool
		fix      string
	}{
		{name: "starting", starting: true, fix: "fix: show l2tp"},
		{name: "started", starting: false, fix: "fix: set l2tp enabled true"},
	} {
		t.Run(test.name, func(t *testing.T) {
			server, err := pluginserver.NewServer(nil, nil)
			require.NoError(t, err)
			release, err := server.HoldPostStartup()
			require.NoError(t, err)
			t.Cleanup(release)
			if !test.starting {
				release()
			}
			PublishService(nil)

			resp, err := handleShowL2TPHealth(&plugindispatch.CommandContext{Server: server}, commandtest.Args())
			require.NoError(t, err)
			require.Equal(t, plugin.StatusError, resp.Status)
			lines := strings.Split(resp.Error, "\n")
			require.Len(t, lines, 3, "an operator error is problem, why and fix: %q", resp.Error)
			require.Equal(t, "l2tp: subsystem not running", lines[0])
			require.Equal(t, test.fix, lines[2])
		})
	}
}
