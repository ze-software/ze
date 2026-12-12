// Design: docs/architecture/api/commands.md -- the words after a command judged by the dispatcher
// Related: show.go -- handleShowDdos reads no word typed after the command

package observe

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	_ "github.com/ze-software/ze/internal/component/cmd/show/yang"
	"github.com/ze-software/ze/internal/component/command"
	_ "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/core/opererr"
	_ "github.com/ze-software/ze/internal/plugins/ddos/observe/cmd/yang"
)

// VALIDATES: AC-9 and AC-10 for `show ddos`, judged against the command's
// real YANG node, which declares no leaf: a lone view word (`status`, or the
// `incidents` alias) runs as its pipe stage, and any other word is refused by
// the dispatcher with a problem echoing the line, a why, and a fix that is a
// view of the command in pipe form carrying no refused word.
// PREVENTS: a stray word after `show ddos` reaching handleShowDdos, which no
// longer reads or refuses one, or a retired positional view answered as the
// overview.
func TestShowDdosWordsJudgedByDispatcher(t *testing.T) {
	for line, want := range map[string]string{
		"show ddos status":    "show ddos | status",
		"show ddos summary":   "show ddos | summary",
		"show ddos incidents": "show ddos | incidents",
	} {
		got, err := command.CanonicalLine(line)
		require.NoError(t, err, "%q must run as its pipe form", line)
		require.Equal(t, want, got, "pipe form of %q", line)
	}

	for _, tc := range []struct{ line, refused string }{
		{"show ddos bogus", "bogus"},
		{"show ddos status extra", "extra"},
		{"show ddos incidents eth0", "eth0"},
	} {
		_, err := command.CanonicalLine(tc.line)
		require.Error(t, err, "%q must be refused", tc.line)
		refusal, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok, "refusal of %q is not an operator error: %v", tc.line, err)
		require.NotEmpty(t, refusal.Problem(), "problem of %q", tc.line)
		require.NotEmpty(t, refusal.Why(), "why of %q", tc.line)
		require.Contains(t, refusal.Fix(), cmdShowDdos+" | ", "fix of %q must be the pipe form", tc.line)
		require.NotContains(t, refusal.Fix(), tc.refused, "fix of %q must not carry the refused word", tc.line)
	}

	_, err := command.CanonicalLine("show ddos bogus")
	refusal, ok := errors.AsType[*opererr.Error](err)
	require.True(t, ok, "refusal of show ddos bogus is not an operator error: %v", err)
	require.Equal(t, `"show ddos bogus" holds the word bogus, which show ddos does not take`, refusal.Problem())
	require.Equal(t, cmdShowDdos+" | "+aliasIncidents, refusal.Fix(), "the fix is the first view of show ddos")
}
