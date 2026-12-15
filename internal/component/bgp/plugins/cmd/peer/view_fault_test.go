// Design: docs/architecture/api/commands.md -- a view replaces the command's answer, and what follows it
// Related: summary.go -- selectPeerViewPipe refuses two different views as an internal fault

package peer

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
)

// TestShowBGPTwoViewsAreAnInternalFault asks what `show bgp peer` answers when
// handed two different views, which the dispatcher never hands.
//
// VALIDATES: spec-cli-command-rationalization-families, "Operations after a
// view": selectPeerViewPipe answers the internal fault naming both views
// (command.TwoViewsFault), and reads the same view twice as one view.
// PREVENTS: the handler answering the first view and dropping the second, a
// silently wrong answer to a fault between the dispatcher and the handler.
func TestShowBGPTwoViewsAreAnInternalFault(t *testing.T) {
	// The views each answer works out itself: `| status` and `| summary` on
	// bare `show bgp`, `| history` and `| session-facts` on `show bgp peer`
	// (handleBgpOverview, handleBgpPeers). `| capabilities` and `| statistics`
	// are aliases of a `| select`, so they are no views of a handler.
	for _, tc := range []struct{ command, first, second string }{
		{cmdBgp, pipeOpStatus, pipeOpSummary},
		{cmdBgp, pipeOpSummary, pipeOpStatus},
		{cmdBgpPeer, pipeOpHistory, pipeOpSessionFacts},
		{cmdBgpPeer, pipeOpSessionFacts, pipeOpHistory},
	} {
		views := map[string][]string{
			cmdBgp:     {pipeOpSummary, pipeOpStatus},
			cmdBgpPeer: {pipeOpHistory, pipeOpSessionFacts},
		}[tc.command]
		args := commandtest.Args().WithPipeOperations([]command.PipeOperation{{Name: tc.first}, {Name: tc.second}})
		view, fault := selectViewPipe(args, tc.command, views...)
		require.NotNil(t, fault, "%s | %s then | %s", tc.command, tc.first, tc.second)
		require.Empty(t, view, "%s | %s then | %s", tc.command, tc.first, tc.second)
		require.Equal(t, command.TwoViewsFault(tc.command, tc.first, tc.second).Error(), fault.Error())
	}

	view, fault := selectViewPipe(commandtest.Args().WithPipeOperations(
		[]command.PipeOperation{{Name: pipeOpHistory}, {Name: pipeOpHistory}}), cmdBgpPeer, pipeOpHistory, pipeOpSessionFacts)
	require.Nil(t, fault)
	require.Equal(t, pipeOpHistory, view)
}
