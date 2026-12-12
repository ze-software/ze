// Design: docs/architecture/api/commands.md -- a view replaces the command's answer, and what follows it
// Related: show_interface.go -- the registration marks | errors and | counters as views

package cmd

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/iface"
)

// TestShowInterfaceViewsReachTheHandlerOneAtATime asks whether the dispatcher
// hands `show interface` one view per line, now that `| errors` and
// `| counters` are declared as operations that replace the answer.
//
// Method: the dispatcher reads lines typing a view after a view, and an
// operation on the interfaces after a view; its refusal and fix, or the
// operations it hands the command, are checked. The query is then handed two
// views directly, an order the dispatcher never hands.
//
// VALIDATES: spec-cli-command-rationalization-families, "Operations after a
// view": a view of the command's own name typed after another view is
// refused with the later view alone as the fix, a `| limit` or `| extensive`
// typed after a view is refused with the reordered line, and a catalog view
// typed after `| counters` stays with the engine, which runs its generic over
// the counters. Two views handed to the query are an internal fault.
// PREVENTS: `| status | counters` fixed as `| counters | status`, a line the
// dispatcher hands whole and the query then refuses as two views, and two
// views reaching the query answered as one of them.
func TestShowInterfaceViewsReachTheHandlerOneAtATime(t *testing.T) {
	for _, tc := range []struct{ input, wantFix string }{
		{"show interface | status | counters", "show interface | counters"},
		{"show interface | summary | errors", "show interface | errors"},
		{"show interface | counters | errors", "show interface | errors"},
		{"show interface | errors | limit name eth0", "show interface | limit name eth0 | errors"},
		{"show interface | counters | extensive", "show interface | extensive | counters"},
	} {
		line, err := command.ReadDispatchLine(tc.input)
		require.NoError(t, err, tc.input)
		refusal := line.ResidualRefusal()
		require.Error(t, refusal, "%s must be refused before the handler is asked", tc.input)
		require.True(t, strings.HasSuffix(refusal.Error(), "\nfix: "+tc.wantFix),
			"%s: the fix must be %q, got %q", tc.input, tc.wantFix, refusal.Error())
	}

	for _, tc := range []struct {
		input    string
		declared []string
	}{
		{"show interface | counters | summary", []string{pipeOpCounters}},
		{"show interface | extensive | errors", []string{pipeOpExtensive, pipeOpErrors}},
	} {
		line, err := command.ReadDispatchLine(tc.input)
		require.NoError(t, err, tc.input)
		require.NoError(t, line.ResidualRefusal(), tc.input)
		var names []string
		for _, op := range line.DeclaredOperations() {
			names = append(names, op.Name)
		}
		require.Equal(t, tc.declared, names, "%s: the operations handed the command", tc.input)
	}

	_, refusal := iface.NewShowInterfaceQuery([]command.PipeOperation{{Name: pipeOpCounters}, {Name: pipeOpErrors}})
	require.NotNil(t, refusal, "two views handed to the query must be refused")
	require.True(t, strings.HasPrefix(refusal.Problem(), "internal fault: "),
		"two views are a fault between the dispatcher and the query, got %q", refusal.Problem())
}
