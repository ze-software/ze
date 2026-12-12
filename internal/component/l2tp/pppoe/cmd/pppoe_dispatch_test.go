// Design: docs/architecture/api/commands.md -- per-command declarations judged by the dispatcher
// Related: pppoe.go -- registerPPPoEDisplayMetadata, checkSessionID

package cmd

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	_ "github.com/ze-software/ze/internal/component/cmd/show/yang"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	_ "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/l2tp/pppoe"
	_ "github.com/ze-software/ze/internal/component/l2tp/pppoe/cmd/yang"
	"github.com/ze-software/ze/internal/core/opererr"
)

// pppoeRefusal answers the operator error CanonicalLine gives for line,
// failing the test when the line is accepted.
func pppoeRefusal(t *testing.T, line string) *opererr.Error {
	t.Helper()
	got, err := command.CanonicalLine(line)
	require.Error(t, err, "%q was accepted as %q; want a refusal", line, got)
	refusal, ok := errors.AsType[*opererr.Error](err)
	require.True(t, ok, "refusal of %q is not an operator error: %v", line, err)
	return refusal
}

// VALIDATES: AC-9, one word after `show pppoe session` is the value of its
// default key `id`, judged and answered in canonical form, and `show pppoe
// statistics` runs the `| statistics` view of `show pppoe`.
// PREVENTS: the shorthand refused, or a declaration of this package not
// reaching the dispatcher (a test that would pass with the model unlinked).
func TestPPPoEDispatcherRewritesShorthand(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{"show pppoe session 7", "show pppoe session | limit id 7"},
		{"show pppoe session 007", "show pppoe session | limit id 7"},
		{"show pppoe session 65535", "show pppoe session | limit id 65535"},
		{"show pppoe session | limit id 0042", "show pppoe session | limit id 42"},
		{"show pppoe statistics", "show pppoe | statistics"},
	} {
		got, err := command.CanonicalLine(tc.input)
		require.NoError(t, err, "CanonicalLine(%q)", tc.input)
		require.Equal(t, tc.want, got, "CanonicalLine(%q)", tc.input)
	}
}

// VALIDATES: AC-11 and AC-13, the pppoe-session-id kind refuses what the
// handler's parseIDArg refused before the change (0, above 65535, not a
// number), on the pipe and on the shorthand alike, with the RFC 2516 reason
// and an exact pasteable fix that never carries the refused word: on the
// pipe, the kind's example ID; on the shorthand, the `<id>` usage text. Moved
// from the handler subtest "reserved zero and malformed IDs refuse with
// operator error".
// PREVENTS: 0 taken as a session, a refusal with no fix, or a fix that
// copies the refused value (a prefix check would pass `| limit id 0`).
func TestPPPoEDispatcherRefusesSessionIDOutsideKind(t *testing.T) {
	const (
		pipeFix      = "show pppoe session | limit id 1"
		shorthandFix = "show pppoe session | limit id 1"
	)
	for _, tc := range []struct{ line, fix string }{
		{"show pppoe session | limit id 0", pipeFix},
		{"show pppoe session | limit id 70000", pipeFix},
		{"show pppoe session | limit id abc", pipeFix},
		{"show pppoe session 0", shorthandFix},
		{"show pppoe session 65536", shorthandFix},
	} {
		refusal := pppoeRefusal(t, tc.line)
		require.Contains(t, refusal.Why(), "RFC 2516", "why of %q", tc.line)
		require.Equal(t, tc.fix, refusal.Fix(), "fix of %q", tc.line)
	}
}

// VALIDATES: AC-11, a `| limit id` value that reached handleSession without
// the pppoe-session-id check is an internal fault, never a second operator
// refusal (no-layering), and it answers no rows.
// PREVENTS: the handler judging the value the kind already judges, or
// answering an unjudged 0 as a session lookup.
func TestPPPoEUnjudgedSessionIDIsInternalFault(t *testing.T) {
	pppoe.PublishService(pppoe.NewSubsystem(pppoe.Parameters{}))
	t.Cleanup(func() { pppoe.PublishService(nil) })

	resp, err := handleSession(nil, commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{limitKeyID, "0"}},
	}))
	require.Error(t, err)
	require.Nil(t, resp, "an internal fault must carry no rows")
	require.Contains(t, err.Error(), valueKindSessionID)
}

// VALIDATES: AC-9, two words after `show pppoe session` are refused with the
// `| limit` fix, which covers the retired `show pppoe session id 42`. Moved
// from the handler subtest "retired positional path selector is refused".
// PREVENTS: either word filling the selector, or the line reaching the handler.
func TestPPPoEDispatcherRefusesTwoWords(t *testing.T) {
	refusal := pppoeRefusal(t, "show pppoe session id 42")
	require.Equal(t, "show pppoe session | limit id 1", refusal.Fix(), "the fix pastes the session-id kind's example (KindExample)")
}

// VALIDATES: AC-11, the retired `show pppoe sessions` is a retired spelling
// `show pppoe` declares, refused by the dispatcher with the singular subject
// alone as its fix, and a problem naming the typed path as retired. Moved
// from the handler test of handleSummary.
// PREVENTS: the retired plural path answering, or failing with no fix.
func TestPPPoERetiredSessionsPathIsRefused(t *testing.T) {
	refusal := pppoeRefusal(t, "show pppoe "+retiredWordSessions)
	require.Contains(t, refusal.Problem(), "show pppoe "+retiredWordSessions)
	require.Contains(t, refusal.Problem(), "is a retired spelling")
	require.Equal(t, cmdShowPPPoESession, refusal.Fix())
	require.Contains(t, refusal.Why(), "| limit id", "the why names how one session is reached")
}

// VALIDATES: AC-13, the kind accepts exactly the set parseIDArg accepted
// before the change: decimal 1..65535, leading zeros allowed.
// PREVENTS: the move of the judgment to the dispatcher widening or narrowing it.
func TestPPPoESessionIDKindMatchesFormerHandler(t *testing.T) {
	for _, accepted := range []string{"1", "65535", "007"} {
		_, verdict, _ := checkSessionID(accepted)
		require.Equal(t, command.ValueAccepted, verdict, "%q", accepted)
	}
	for _, refused := range []string{"", "0", "65536", "70000", "abc", "-1", "+1", " 1"} {
		_, verdict, _ := checkSessionID(refused)
		require.Equal(t, command.ValueMalformed, verdict, "%q", refused)
	}
}
