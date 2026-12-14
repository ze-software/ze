// Design: docs/architecture/api/commands.md -- per-command declarations judged by the dispatcher
// Related: subscriber.go -- registerSubscriberSelector

package cmd

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/opererr"
)

// subscriberRefusal answers the operator error CanonicalLine gives for line,
// failing the test when the line is accepted.
func subscriberRefusal(t *testing.T, line string) *opererr.Error {
	t.Helper()
	got, err := command.CanonicalLine(line)
	require.Error(t, err, "%q was accepted as %q; want a refusal", line, got)
	refusal, ok := errors.AsType[*opererr.Error](err)
	require.True(t, ok, "refusal of %q is not an operator error: %v", line, err)
	return refusal
}

// VALIDATES: AC-9, one word after `show subscriber` is the value of its
// default key `id`, a subscriber ID of the `name` kind, and the line runs in
// pipe form; a typed `| extensive` stays after the rewritten stage.
// PREVENTS: the shorthand refused, or the declaration not reaching the
// dispatcher (a test that would pass with this package unlinked).
func TestSubscriberDispatcherRewritesShorthand(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{"show subscriber test-1", "show subscriber | limit id test-1"},
		{
			"show subscriber l2tp-00000000000000000000000000001917 | extensive",
			"show subscriber | limit id l2tp-00000000000000000000000000001917 | extensive",
		},
	} {
		got, err := command.CanonicalLine(tc.input)
		require.NoError(t, err, "CanonicalLine(%q)", tc.input)
		require.Equal(t, tc.want, got, "CanonicalLine(%q)", tc.input)
	}
}

// VALIDATES: AC-9 and AC-10, the former `show subscriber id <id> detail` gets
// the ordinary refusal of words the command does not take, with the
// `| limit id` form as its fix; two words are refused the same way. No former
// spelling keeps a refusal of its own (the 2026-12-13 row of
// docs/architecture/api/commands.md).
// PREVENTS: the former path answering the session list, or reaching the
// handler as words.
func TestSubscriberDispatcherRefusesFormerDetailPath(t *testing.T) {
	refusal := subscriberRefusal(t, "show subscriber id sub-a detail")
	require.Contains(t, refusal.Why(), "show subscriber declares no argument or view that takes them")
	require.Equal(t, "show subscriber | limit id name1", refusal.Fix(), "the fix pastes the name kind's example (KindExample)")

	two := subscriberRefusal(t, "show subscriber sub-a sub-b")
	require.Contains(t, two.Why(), "never two or more")
	require.Equal(t, "show subscriber | limit id name1", two.Fix(), "the fix pastes the name kind's example (KindExample)")
}
