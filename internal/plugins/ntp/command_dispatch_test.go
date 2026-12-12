// Design: docs/architecture/api/commands.md -- the words after a command judged by the dispatcher
// Related: register_commands.go -- the proxies and the worker read no word typed after the command

package ntp

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: AC-9 and AC-10 for `show system ntp` and `show system ntp peers`,
// judged against their real YANG nodes (ze-ntp-cmd.yang), which declare no
// leaf: a word typed after either is refused with a problem echoing the line,
// a why, and the bare command as the fix, on the line reader's route
// (command.CanonicalLine) and on the route that asks the NTP process
// (forwardNTPCommand, then Dispatcher.routeToProcessWithEvents, which judges
// through command.ValidateModelArgs) alike; `peers` stays the child command.
// PREVENTS: a stray word reaching executeNTPCommand, which no longer reads or
// refuses one. The worker-level refusal the "arguments" case of
// TestNTPRuntimeRefusalsCarryOperatorRecovery pinned moved here, to the routes
// that gate it.
func TestNTPCommandWordsJudgedByDispatcher(t *testing.T) {
	for _, path := range []string{commandNTPStatus, commandNTPPeers} {
		line, err := command.CanonicalLine(path)
		require.NoError(t, err, "%q must be accepted", path)
		require.Equal(t, path, line, "%q is a command of its own", path)

		validated, err := command.ValidateModelArgs(path, nil, nil)
		require.NoError(t, err, "%q must be accepted on the model route", path)
		require.Empty(t, validated.Tokens(), "%q sends the worker no word", path)

		for _, tc := range []struct {
			typed []string
			named string
		}{
			{[]string{"unexpected"}, "the word unexpected"},
			{[]string{"all", "now"}, "the words all now"},
		} {
			input := path
			for _, word := range tc.typed {
				input += " " + word
			}
			_, err := command.CanonicalLine(input)
			refusal, isRefusal := errors.AsType[*opererr.Error](err)
			require.True(t, isRefusal, "%q: want an operator refusal, got %v", input, err)
			require.Equal(t, `"`+input+`" holds `+tc.named+`, which `+path+` does not take`, refusal.Problem(), "problem of %q", input)
			require.NotEmpty(t, refusal.Why(), "why of %q", input)
			require.Equal(t, path, refusal.Fix(), "fix of %q", input)

			_, err = command.ValidateModelArgs(path, tc.typed, nil)
			refusal, isRefusal = errors.AsType[*opererr.Error](err)
			require.True(t, isRefusal, "%q on the model route: want an operator refusal, got %v", input, err)
			require.Equal(t, `"`+input+`" holds `+tc.named+`, which `+path+` does not take`, refusal.Problem(), "problem of %q on the model route", input)
			require.Equal(t, path, refusal.Fix(), "fix of %q on the model route", input)
		}
	}
}
