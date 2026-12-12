// Design: docs/architecture/api/commands.md -- the words after a command judged by the dispatcher
// Related: register.go -- forwardCleanupCommand reads no word typed after the command

package cos

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	_ "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: AC-10 for `request class-of-service cleanup`, judged against the
// command's real YANG node, which declares no leaf: a word typed after it is
// refused by the dispatcher with a problem echoing the line, a why, and the
// bare command as the fix, which runs when pasted and carries no refused word.
// PREVENTS: a stray word reaching forwardCleanupCommand, which no longer
// reads or refuses one, and being dropped there in silence.
func TestCoSCleanupWordsJudgedByDispatcher(t *testing.T) {
	require.Equal(t, cleanupCommand, mustCanonical(t, cleanupCommand))

	for _, tc := range []struct{ typed, named string }{
		{"extra", "the word extra"},
		{"all now", "the words all now"},
	} {
		line := cleanupCommand + " " + tc.typed
		_, err := command.CanonicalLine(line)
		refusal, isRefusal := errors.AsType[*opererr.Error](err)
		require.True(t, isRefusal, "%q: want an operator refusal, got %v", line, err)
		require.Equal(t, `"`+line+`" holds `+tc.named+`, which `+cleanupCommand+` does not take`, refusal.Problem(), "problem of %q", line)
		require.NotEmpty(t, refusal.Why(), "why of %q", line)
		require.Equal(t, cleanupCommand, refusal.Fix(), "fix of %q", line)
	}
}

// VALIDATES: the route that asks the class-of-service process to clean up
// (forwardCleanupCommand, then Dispatcher.routeToProcessWithEvents) judges the
// words it would send against the same YANG node through
// command.ValidateModelArgs, and refuses a word before any process is asked,
// so no owner is touched and no native map is written for a malformed line.
// PREVENTS: a word typed after the command reaching executeCoSCleanup, which
// no longer refuses one itself. The plugin-level refusal that
// TestCoSLegacySharedCleanupArgumentsRefuseBeforeNativeWrite pinned moved
// here, to the route that gates it.
func TestCoSCleanupWordsRefusedBeforeThePluginIsAsked(t *testing.T) {
	validated, err := command.ValidateModelArgs(cleanupCommand, nil, nil)
	require.NoError(t, err, "the bare command must be accepted")
	require.Empty(t, validated.Tokens(), "the bare command sends the plugin no word")

	for _, typed := range [][]string{{"unexpected"}, {"all", "now"}} {
		_, err := command.ValidateModelArgs(cleanupCommand, typed, nil)
		refusal, isRefusal := errors.AsType[*opererr.Error](err)
		require.True(t, isRefusal, "%q: want an operator refusal, got %v", typed, err)
		require.NotEmpty(t, refusal.Why(), "why of %q", typed)
		require.Equal(t, cleanupCommand, refusal.Fix(), "fix of %q", typed)
	}
}

// mustCanonical answers the line CanonicalLine reads for input, failing the
// test when it is refused.
func mustCanonical(t *testing.T, input string) string {
	t.Helper()
	line, err := command.CanonicalLine(input)
	require.NoError(t, err, "%q must be accepted", input)
	return line
}
