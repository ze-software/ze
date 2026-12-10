// Design: docs/architecture/diagnostics/packet-capture.md -- structured capture filters

package cmd

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin"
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
