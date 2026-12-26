// Design: docs/architecture/diagnostics/packet-capture.md -- structured capture filters

package cmd

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	_ "github.com/ze-software/ze/internal/plugins/diag/yang" // Register the capture command's argument definitions.
)

// VALIDATES: named and bare protocol selectors reach their respective capture handlers.
// PREVENTS: a peer value that spells a protocol from selecting that protocol's capture.
func TestDiagCapturePeerCannotSelectProtocol(t *testing.T) {
	model, err := configyang.DefaultLoader()
	require.NoError(t, err)
	defs := configyang.PathToArgDefs(model)["show capture"]
	require.NotEmpty(t, defs)

	for _, tc := range []struct {
		name     string
		args     []string
		peer     string
		selected string
		excluded string
	}{
		{"named protocol", []string{"protocol", capL2TP}, capBGP, capL2TP, capBGP},
		{"bare protocol", []string{capBGP}, capL2TP, capBGP, capL2TP},
		{"peer alone", nil, capBGP, "", capBGP},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args, err := command.ValidateArgs(tc.args, defs, nil)
			require.NoError(t, err)
			args = args.WithPipeOperations([]command.PipeOperation{
				{Name: pipeOpLimit, Args: []string{limitKeyPeer, tc.peer}},
			})
			resp, err := handleShowCapture(nil, args)
			require.NoError(t, err)
			require.Equal(t, plugin.StatusDone, resp.Status)
			data, ok := resp.Data.(plugin.Map)
			require.True(t, ok, "capture returned %T", resp.Data)
			// An explicit protocol reports even an unavailable subsystem.
			// With no reactor, an unfiltered request omits BGP.
			if tc.selected != "" {
				require.Contains(t, data, tc.selected)
			}
			require.NotContains(t, data, tc.excluded)
		})
	}
}

// TestDiagCaptureSaysThatBGPIsNotRunning asks for a BGP capture on a process
// with no daemon and on a daemon with no bgp block, whose plugin server holds
// its bare Coordinator.
//
// VALIDATES: `show capture bgp` and `show capture raw dump bgp` answer, under
// bgp, that BGP is not running, why, and the command that repairs it.
// PREVENTS: an empty answer on a daemon with no bgp block, which reads as a
// capture that holds no messages.
func TestDiagCaptureSaysThatBGPIsNotRunning(t *testing.T) {
	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, plugin.NewCoordinator(nil))
	require.NoError(t, err)

	for name, ctx := range map[string]*plugindispatch.CommandContext{
		"no daemon":    nil,
		"no bgp block": {Server: server},
	} {
		t.Run(name, func(t *testing.T) {
			want := plugin.BGPNotRunning(noBGPToCapture).Error()

			shown, err := handleShowCapture(ctx, commandtest.Args(capBGP))
			require.NoError(t, err)
			data, ok := shown.Data.(plugin.Map)
			require.True(t, ok, "capture returned %T", shown.Data)
			require.Equal(t, want, data["bgp"])

			dumped, err := captureRawDump(ctx, capBGP, fmtJSON, 0)
			require.NoError(t, err)
			data, ok = dumped.Data.(plugin.Map)
			require.True(t, ok, "raw dump returned %T", dumped.Data)
			require.Equal(t, want, data["bgp"])
		})
	}
}
