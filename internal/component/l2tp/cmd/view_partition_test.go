// Design: docs/architecture/api/commands.md -- a view replaces the command's answer, and what follows it
// Related: l2tp.go -- registerL2TPDisplayMetadata marks | statistics as a view, handleSummary reads it

package cmd

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
)

// TestL2TPStatisticsViewEndsTheCommandData asks whether the dispatcher reads
// `| statistics` of `show l2tp` as a view that replaces the command's answer.
//
// Method: the dispatcher reads lines typing `| statistics` after a catalog
// view, and a catalog view after `| statistics`; its refusal and fix, or the
// operations it hands the command, are checked.
//
// VALIDATES: spec-cli-command-rationalization-families, "Operations after a
// view": `| statistics` typed after another view is refused with the later
// view alone as the fix, and a catalog view typed after it stays with the
// engine, which runs its generic over the counters.
// PREVENTS: `| statistics` read as an operation on the command's data, so
// `show l2tp | status | statistics` is fixed as `show l2tp | statistics |
// status`, a line that answers the generic status of the counters rather than
// the view the operator typed last.
func TestL2TPStatisticsViewEndsTheCommandData(t *testing.T) {
	for _, tc := range []struct{ input, wantFix string }{
		{"show l2tp | status | statistics", "show l2tp | statistics"},
		{"show l2tp | count | statistics", "show l2tp | statistics"},
	} {
		line, err := command.ReadDispatchLine(tc.input)
		require.NoError(t, err, tc.input)
		refusal := line.ResidualRefusal()
		require.Error(t, refusal, "%s must be refused before the handler is asked", tc.input)
		require.True(t, strings.HasSuffix(refusal.Error(), "\nfix: "+tc.wantFix),
			"%s: the fix must be %q, got %q", tc.input, tc.wantFix, refusal.Error())
	}

	line, err := command.ReadDispatchLine("show l2tp | statistics | summary")
	require.NoError(t, err)
	require.NoError(t, line.ResidualRefusal())
	declared := line.DeclaredOperations()
	require.Len(t, declared, 1, "the command is handed the counters view alone: %+v", declared)
	require.Equal(t, pipeOpStatistics, declared[0].Name)
}
