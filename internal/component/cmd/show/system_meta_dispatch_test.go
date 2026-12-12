// Design: docs/architecture/api/commands.md -- per-command declarations judged by the dispatcher
// Related: register_limit_kinds.go -- the value kinds and default selectors these lines exercise

package show

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	_ "github.com/ze-software/ze/internal/component/cmd/show/yang"
	"github.com/ze-software/ze/internal/component/command"
	_ "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/core/opererr"
)

// systemMetaRefusal answers the operator error CanonicalLine gives for line,
// failing the test when the line is accepted.
func systemMetaRefusal(t *testing.T, line string) *opererr.Error {
	t.Helper()
	got, err := command.CanonicalLine(line)
	require.Error(t, err, "%q was accepted as %q; want a refusal", line, got)
	refusal, ok := errors.AsType[*opererr.Error](err)
	require.True(t, ok, "refusal of %q is not an operator error: %v", line, err)
	return refusal
}

// VALIDATES: AC-9, one word after each system and meta show command is the
// value of its census default key, judged by the key's kind and answered in
// canonical form; a modifier group's words are left to the model. Replaces
// the handler refusals of a positional word on show warnings, show errors,
// show audit, show event recent, show system trace, show system bad-packets,
// show system goroutines and show system reload.
// PREVENTS: a declaration of this package not reaching the dispatcher (a test
// that would pass unlinked), or the shorthand answering another line than its
// pipe form.
func TestSystemMetaDispatcherRewritesShorthand(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{"show warnings bgp", "show warnings | limit source bgp"},
		{"show errors l2tp", "show errors | limit source l2tp"},
		{"show audit alice", "show audit | limit actor alice"},
		{"show system trace trace-1", "show system trace | limit id trace-1"},
		{"show system goroutines bgp-rib", "show system goroutines | limit plugin bgp-rib"},
		{"show system drift fib", "show system drift | limit subsystem fib"},
		{"show system bad-packets BGP", "show system bad-packets | limit protocol bgp"},
		{"show system bad-packets bogus", "show system bad-packets | limit protocol bogus"},
		{"show system reload op-1", "show system reload | limit operation op-1"},
		{"show system reload bogus", "show system reload | limit operation bogus"},
		{"show metrics ze_up", "show metrics | limit name ze_up"},
		{"show metrics label a b label c d", "show metrics label a b label c d"},
	} {
		got, err := command.CanonicalLine(tc.input)
		require.NoError(t, err, "CanonicalLine(%q)", tc.input)
		require.Equal(t, tc.want, got, "CanonicalLine(%q)", tc.input)
	}
}

// VALIDATES: AC-11 and AC-13, a value its key's kind refuses is refused by
// the dispatcher with a problem, the kind's why and a pasteable fix, on the
// pipe: an unknown goroutine mode (before, the handler refused it), an audit
// time RFC 3339 does not parse (before, the handler refused it), an event
// namespace the registry does not hold (before, answered with no rows), and a
// trace ID not of the flightrec form.
// PREVENTS: a malformed value answered with no rows, or judged a second time
// by the handler.
func TestSystemMetaDispatcherRefusesValueOutsideKind(t *testing.T) {
	for _, tc := range []struct{ line, problem, fix string }{
		{"show system goroutines | limit mode foo", "unknown goroutine mode", "show system goroutines | limit mode blocked"},
		{"show system goroutines | limit mode verbose", "unknown goroutine mode", "show system goroutines | limit mode blocked"},
		{"show audit | limit since yesterday", "invalid audit time", "show audit | limit since 2026-09-15T08:00:00Z"},
		{"show audit | limit until 2026-09-15", "invalid audit time", "show audit | limit until 2026-09-15T08:00:00Z"},
		{"show event recent | limit namespace nosuch", "unknown event namespace", "show event recent | limit namespace config"},
		{"show system trace | limit id 3", "invalid trace snapshot ID", "show system trace | limit id trace-1"},
	} {
		refusal := systemMetaRefusal(t, tc.line)
		require.Contains(t, refusal.Error(), tc.problem, "problem of %q", tc.line)
		require.NotEmpty(t, refusal.Why(), "why of %q", tc.line)
		require.Contains(t, refusal.Fix(), tc.fix, "fix of %q", tc.line)
	}
}

// VALIDATES: AC-9 and AC-10, `show system file-descriptors` declares no leaf
// and no default selector, so the dispatcher runs a view word as its pipe and
// refuses any other word (the retired `detail` included) before the handler
// runs, with a why naming the views and a fix in pipe form that does not carry
// the refused word. Replaces the handler's own refusal of a positional word.
// PREVENTS: `show system file-descriptors detail` reaching the handler, which
// reads pipes only and would answer the totals as if no word had been typed.
func TestFileDescriptorsWordJudgedByTheDispatcher(t *testing.T) {
	got, err := command.CanonicalLine(cmdShowSystemFileDescriptors + " recursive")
	require.NoError(t, err)
	require.Equal(t, cmdShowSystemFileDescriptors+" | recursive", got)

	for _, line := range []string{
		cmdShowSystemFileDescriptors + " detail",
		cmdShowSystemFileDescriptors + " recursive extra",
	} {
		refusal := systemMetaRefusal(t, line)
		require.Contains(t, refusal.Problem(), "does not take", line)
		require.Contains(t, refusal.Why(), pipeOpRecursive, "%q: the why names the views", line)
		require.True(t, strings.HasPrefix(refusal.Fix(), cmdShowSystemFileDescriptors+" | "),
			"%q: fix %q is not the pipe form", line, refusal.Fix())
		require.NotContains(t, refusal.Fix(), "detail", line)
		require.NotContains(t, refusal.Fix(), "extra", line)
	}
}
