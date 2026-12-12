// Design: docs/architecture/api/commands.md -- a view replaces the command's answer, and what follows it
// Related: server_handlers.go -- showRSCommand refuses both | status and | summary as an internal fault

package rs

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestShowRSTwoViewsAreAnInternalFault asks what `show bgp rs` answers when
// handed both `| status` and `| summary`, which the dispatcher never hands.
//
// VALIDATES: spec-cli-command-rationalization-families, "Operations after a
// view": the plugin answers the internal fault naming both views
// (command.TwoViewsFault), in either order.
// PREVENTS: the plugin answering the status view and dropping the summary,
// a silently wrong answer to a fault between the dispatcher and it.
func TestShowRSTwoViewsAreAnInternalFault(t *testing.T) {
	rs := newTestRouteServer(t)
	want := command.TwoViewsFault(cmdShowBGPRS, pipeOpStatus, pipeOpSummary).Error()
	for _, pipes := range [][]sdk.PipeOperation{
		{{Name: pipeOpStatus}, {Name: pipeOpSummary}},
		{{Name: pipeOpSummary}, {Name: pipeOpStatus}},
	} {
		status, _, err := rs.handleCommandWithPipes(cmdShowBGPRS, pipes)
		require.Error(t, err, "%+v", pipes)
		require.Equal(t, statusError, status, "%+v", pipes)
		require.Equal(t, want, err.Error(), "%+v", pipes)
	}
}
