// Design: docs/architecture/api/commands.md -- per-command declarations judged by the dispatcher
// Related: show_host.go -- the retired spellings `show host` declares

package cmd

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	_ "github.com/ze-software/ze/internal/component/cmd/show/yang"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	_ "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
	_ "github.com/ze-software/ze/internal/plugins/host-cmd/yang"
)

// showHostRefusal answers the operator error CanonicalLine gives for line,
// failing the test when the line is accepted.
func showHostRefusal(t *testing.T, line string) *opererr.Error {
	t.Helper()
	got, err := command.CanonicalLine(line)
	require.Error(t, err, "%q was accepted as %q; want a refusal", line, got)
	refusal, ok := errors.AsType[*opererr.Error](err)
	require.True(t, ok, "refusal of %q is not an operator error: %v", line, err)
	return refusal
}

// VALIDATES: AC-9 and AC-11, the retired words `all` and `nic`, which name
// no view of `show host`, are refused by the dispatcher with the why and the
// pipe-form fix `show host` declares, whatever their case, on every route
// that reads the line (CanonicalLine).
// PREVENTS: a retired spelling reaching the handler, answered as the
// overview, or refused with a fix that does not run.
func TestShowHostDispatcherRefusesRetiredSpellings(t *testing.T) {
	for _, tc := range []struct{ line, typed, why, fix string }{
		{"show host all", "all", hostRetiredAllWhy, "show host | recursive"},
		{"show host ALL", "ALL", hostRetiredAllWhy, "show host | recursive"},
		{"show host nic", "nic", hostRetiredNICWhy, "show host | nics"},
		{"show host nic | json", "nic", hostRetiredNICWhy, "show host | nics"},
	} {
		refusal := showHostRefusal(t, tc.line)
		require.Equal(t, `"show host `+tc.typed+`" is a retired spelling`, refusal.Problem(), "problem of %q", tc.line)
		require.Equal(t, tc.why, refusal.Why(), "why of %q", tc.line)
		require.Equal(t, tc.fix, refusal.Fix(), "fix of %q", tc.line)
	}
}

// VALIDATES: AC-10, a word after `show host` that is no view, child or
// retired spelling of it is refused by the dispatcher: the problem echoes the
// words typed, and the fix is the bare command, which runs when pasted and
// carries no refused word. A retired word with another word after it matches
// no declared spelling, since a spelling matches the whole tail, and is
// refused the same way.
// PREVENTS: an unknown section word passed through to the handler and
// answered as the overview, or a fix that echoes the refused word.
func TestShowHostDispatcherRefusesUnknownWords(t *testing.T) {
	for _, tc := range []struct{ line, typed string }{
		{"show host not-a-section", "not-a-section"},
		{"show host all extra", "all extra"},
		{"show host nic eth0", "nic eth0"},
	} {
		refusal := showHostRefusal(t, tc.line)
		require.Equal(t, `"show host `+tc.typed+`" holds words show host does not take`, refusal.Problem(),
			"problem of %q", tc.line)
		require.Equal(t, "show host", refusal.Fix(), "fix of %q", tc.line)
		for word := range strings.FieldsSeq(tc.typed) {
			require.NotContains(t, refusal.Fix(), word, "fix of %q must not carry the refused word", tc.line)
		}
	}
}

// VALIDATES: a word that reaches the handler beside an undeclared client flag
// (the RPC wrapper route has no flag refusal) is refused as the operator's
// mistake, with the pipe fix, and never as an unknown command, which the RPC
// wrapper and the web-only dispatcher would answer as an absent plugin or a
// missing daemon.
// PREVENTS: a retired spelling answered as the overview, or reworded as
// "command not available (plugin may not be running)".
func TestShowHostHandlerRefusesWordBesideFlag(t *testing.T) {
	resp, err := handleShowHost(nil, commandtest.Args("all", "--bogus-flag"))
	require.Error(t, err)
	require.False(t, errors.Is(err, pluginserver.ErrUnknownCommand), "refusal must not read as an unknown command: %v", err)
	refusal, ok := errors.AsType[*opererr.Error](err)
	require.True(t, ok, "refusal is not an operator error: %v", err)
	require.Equal(t, "show host | recursive", refusal.Fix())
	require.NotNil(t, resp)
	require.Equal(t, plugin.StatusError, resp.Status)
}

// VALIDATES: a 1 MiB word typed after `show host` is refused with the word
// echoed bounded, so the whole refusal stays at or under 4096 bytes.
// PREVENTS: a huge argv turning into a 1 MiB error string in logs and
// responses.
func TestShowHostDispatcherBoundsEchoedWord(t *testing.T) {
	const refusalBytesMax = 4096
	longWord := strings.Repeat("x", 1<<20)
	refusal := showHostRefusal(t, "show host "+longWord)
	require.LessOrEqual(t, len(refusal.Error()), refusalBytesMax, "refusal must echo the word bounded")
	require.Contains(t, refusal.Problem(), "xxxx", "refusal must echo the start of the word typed")
}
