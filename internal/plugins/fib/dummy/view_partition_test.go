// Design: docs/architecture/api/commands.md -- a view replaces the command's answer, and what follows it
// Related: register.go -- pipeDecls marks | counters as a view, handleFIBDummyCommand reads it

package fibdummy

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
)

// TestFIBDummyCountersViewEndsTheCommandData asks whether the dispatcher
// reads `| counters` of `show fib dummy` as a view that replaces the
// command's answer, as Stage 1 declares it.
//
// Method: the dispatcher reads lines typing `| counters` after a catalog
// view, and a catalog view after `| counters`; its refusal and fix, or the
// operations it hands the plugin, are checked.
//
// VALIDATES: spec-cli-command-rationalization-families, "Operations after a
// view": `| counters` typed after another view is refused with the later
// view alone as the fix, and a catalog view typed after it stays with the
// engine, which runs its generic over the counters.
// PREVENTS: `| counters` read as an operation on the route rows, so
// `show fib dummy | status | counters` is fixed as a line that answers the
// generic status of the counters rather than the view typed last.
func TestFIBDummyCountersViewEndsTheCommandData(t *testing.T) {
	registerFIBDummyDeclarationsForTest(t)

	for _, tc := range []struct{ input, wantFix string }{
		{cmdShowRoutes + " | status | counters", cmdShowRoutes + " | counters"},
		{cmdShowRoutes + " | count | counters", cmdShowRoutes + " | counters"},
	} {
		line, err := command.ReadDispatchLine(tc.input)
		require.NoError(t, err, tc.input)
		refusal := line.ResidualRefusal()
		require.Error(t, refusal, "%s must be refused before fib-dummy is asked", tc.input)
		require.True(t, strings.HasSuffix(refusal.Error(), "\nfix: "+tc.wantFix),
			"%s: the fix must be %q, got %q", tc.input, tc.wantFix, refusal.Error())
	}

	line, err := command.ReadDispatchLine(cmdShowRoutes + " | counters | summary")
	require.NoError(t, err)
	require.NoError(t, line.ResidualRefusal())
	declared := line.DeclaredOperations()
	require.Len(t, declared, 1, "the plugin is handed the counters view alone: %+v", declared)
	require.Equal(t, pipeOpCounters, declared[0].Name)
}
