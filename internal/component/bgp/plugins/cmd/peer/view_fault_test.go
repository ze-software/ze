// Design: docs/architecture/api/commands.md -- a view replaces the command's answer, and what follows it
// Related: summary.go -- selectPeerViewPipe refuses two different views as an internal fault

package peer

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
)

// TestShowBGPTwoViewsAreAnInternalFault asks what `show bgp` answers when
// handed two different views, which the dispatcher never hands.
//
// VALIDATES: spec-cli-command-rationalization-families, "Operations after a
// view": selectPeerViewPipe answers the internal fault naming both views
// (command.TwoViewsFault), and reads the same view twice as one view.
// PREVENTS: the handler answering the first view and dropping the second, a
// silently wrong answer to a fault between the dispatcher and the handler.
func TestShowBGPTwoViewsAreAnInternalFault(t *testing.T) {
	for _, tc := range []struct{ first, second string }{
		{pipeOpStatus, pipeOpSummary},
		{pipeOpCapabilities, pipeOpStatistics},
		{pipeOpSummary, pipeOpSessionFacts},
	} {
		args := commandtest.Args().WithPipeOperations([]command.PipeOperation{{Name: tc.first}, {Name: tc.second}})
		view, fault := selectPeerViewPipe(args)
		require.NotNil(t, fault, "| %s then | %s", tc.first, tc.second)
		require.Empty(t, view, "| %s then | %s", tc.first, tc.second)
		require.Equal(t, command.TwoViewsFault(cmdBgp, tc.first, tc.second).Error(), fault.Error())
	}

	view, fault := selectPeerViewPipe(commandtest.Args().WithPipeOperations(
		[]command.PipeOperation{{Name: pipeOpHistory}, {Name: pipeOpHistory}}))
	require.Nil(t, fault)
	require.Equal(t, pipeOpHistory, view)
}
