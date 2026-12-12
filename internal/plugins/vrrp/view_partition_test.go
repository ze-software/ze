// Design: docs/architecture/api/commands.md -- a view replaces the command's answer, and what follows it
// Related: cmd_show.go -- pipeDecls marks | statistics as a view, parseVRRPShowPipe reads one view and refuses two

package vrrp

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestVRRPViewsReachTheHandlerOneAtATime asks whether the dispatcher hands
// `show vrrp` one view per line, now that `| statistics` is declared as an
// operation that replaces the answer.
//
// Method: the dispatcher reads lines typing a view after a view, and a
// `| limit` after a view; its refusal and the operations it hands the
// command are checked.
//
// VALIDATES: spec-cli-command-rationalization-families, "Operations after a
// view": `| statistics` after another view is refused with the later view as
// the fix, a `| limit` after a view is refused with the reordered line, and a
// catalog view after `| statistics` stays with the engine, which runs its
// generic over the counters.
// PREVENTS: two views reaching parseVRRPShowPipe, which refuses them as an
// internal fault (TestVRRPTwoViewsHandedAreAnInternalFault), so
// `show vrrp | status | statistics` would answer no view at all.
func TestVRRPViewsReachTheHandlerOneAtATime(t *testing.T) {
	registerVRRPPipesForTest(t)

	for _, tc := range []struct{ input, wantFix string }{
		{"show vrrp | status | statistics", "show vrrp | statistics"},
		{"show vrrp | summary | statistics", "show vrrp | statistics"},
		{"show vrrp | statistics | limit name eth0", "show vrrp | limit name eth0 | statistics"},
	} {
		line, err := command.ReadDispatchLine(tc.input)
		require.NoError(t, err, tc.input)
		refusal := line.ResidualRefusal()
		require.Error(t, refusal, "%s must be refused before the plugin is asked", tc.input)
		require.True(t, strings.HasSuffix(refusal.Error(), "\nfix: "+tc.wantFix),
			"%s: the fix must be %q, got %q", tc.input, tc.wantFix, refusal.Error())
	}

	line, err := command.ReadDispatchLine("show vrrp | statistics | summary")
	require.NoError(t, err)
	require.NoError(t, line.ResidualRefusal())
	declared := line.DeclaredOperations()
	require.Len(t, declared, 1, "the command is handed the counters view alone: %+v", declared)
	require.Equal(t, pipeOpStatistics, declared[0].Name)
}

// TestVRRPTwoViewsHandedAreAnInternalFault asks what `show vrrp` answers when
// it is handed two different views, which the dispatcher never hands.
//
// Method: parseVRRPShowPipe reads each pair of the three views directly, and
// the same view typed twice.
//
// VALIDATES: spec-cli-command-rationalization-families, "Operations after a
// view": two different views are refused with the internal fault naming both
// (command.TwoViewsFault), and the same view twice is one view.
// PREVENTS: the plugin keeping the last view it reads and dropping the
// other, a silently wrong answer to a fault between the dispatcher and it.
func TestVRRPTwoViewsHandedAreAnInternalFault(t *testing.T) {
	for _, tc := range []struct{ first, second string }{
		{pipeOpStatus, pipeOpStatistics},
		{pipeOpSummary, pipeOpStatistics},
		{pipeOpStatistics, pipeOpStatus},
		{pipeOpStatus, pipeOpSummary},
	} {
		_, err := parseVRRPShowPipe([]sdk.PipeOperation{{Name: tc.first}, {Name: tc.second}})
		require.Error(t, err, "| %s then | %s", tc.first, tc.second)
		want := command.TwoViewsFault(cmdShowVRRP, tc.first, tc.second).Error()
		require.Equal(t, want, err.Error(), "| %s then | %s", tc.first, tc.second)
	}

	query, err := parseVRRPShowPipe([]sdk.PipeOperation{{Name: pipeOpStatistics}, {Name: pipeOpStatistics}})
	require.NoError(t, err)
	require.Equal(t, vrrpViewStatistics, query.view)
}
