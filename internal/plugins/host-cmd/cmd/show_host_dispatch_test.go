// Design: docs/architecture/api/commands.md -- per-command declarations judged by the dispatcher
// Related: show_host.go -- the views and pipe filters `show host` declares

package cmd

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	_ "github.com/ze-software/ze/internal/component/cmd/show/yang"
	"github.com/ze-software/ze/internal/component/command"
	_ "github.com/ze-software/ze/internal/component/config/yang"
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

// VALIDATES: AC-9 and AC-11, the former words `all` and `nic`, which name
// no view of `show host`, are refused by the dispatcher as words the command
// does not take, whatever their case, on every route that reads the line
// (CanonicalLine), and the fix carries no refused word.
// PREVENTS: a former spelling reaching the handler, answered as the
// overview, or answered with the spelling that replaced it.
func TestShowHostDispatcherRefusesFormerWords(t *testing.T) {
	for _, tc := range []struct{ line, typed string }{
		{"show host all", "all"},
		{"show host ALL", "ALL"},
		{"show host nic", "nic"},
		{"show host nic | json", "nic"},
	} {
		refusal := showHostRefusal(t, tc.line)
		require.Equal(t, `"show host `+tc.typed+`" holds the word `+tc.typed+`, which show host does not take`, refusal.Problem(), "problem of %q", tc.line)
		require.NotContains(t, strings.ToLower(refusal.Fix()), strings.ToLower(tc.typed), "fix of %q", tc.line)
	}
}

// VALIDATES: AC-10, a word after `show host` that is no view or child of it
// is refused by the dispatcher: the problem echoes the words typed, the why
// names the views of `show host`, since the command declares no default
// selector, and the fix is the command with its first view (`show host |
// cpu`), which runs when pasted and carries no refused word. A former word
// with another word after it is refused the same way.
// PREVENTS: an unknown section word passed through to the handler and
// answered as the overview, or a fix that echoes the refused word.
func TestShowHostDispatcherRefusesUnknownWords(t *testing.T) {
	for _, tc := range []struct{ line, typed, named string }{
		{"show host not-a-section", "not-a-section", "the word not-a-section"},
		{"show host all extra", "all extra", "the words all extra"},
		{"show host nic eth0", "nic eth0", "the words nic eth0"},
	} {
		refusal := showHostRefusal(t, tc.line)
		require.Equal(t, `"show host `+tc.typed+`" holds `+tc.named+`, which show host does not take`, refusal.Problem(),
			"problem of %q", tc.line)
		require.Contains(t, refusal.Why(), "its views, typed after a pipe, are cpu, ", "why of %q", tc.line)
		require.Equal(t, "show host | cpu", refusal.Fix(), "fix of %q", tc.line)
		for word := range strings.FieldsSeq(tc.typed) {
			require.NotContains(t, refusal.Fix(), word, "fix of %q must not carry the refused word", tc.line)
		}
	}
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
