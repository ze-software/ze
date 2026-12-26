// Design: docs/architecture/api/commands.md -- per-command declarations judged by the dispatcher
// Related: l2tp.go -- registerL2TPDisplayMetadata, checkL2TPID, checkSubscriberLogin

package cmd

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	_ "github.com/ze-software/ze/internal/component/cmd/show/yang"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	_ "github.com/ze-software/ze/internal/component/config/yang"
	l2tppkg "github.com/ze-software/ze/internal/component/l2tp"
	_ "github.com/ze-software/ze/internal/component/l2tp/cmd/yang"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
)

// l2tpRefusal answers the operator error CanonicalLine gives for line,
// failing the test when the line is accepted.
func l2tpRefusal(t *testing.T, line string) *opererr.Error {
	t.Helper()
	got, err := command.CanonicalLine(line)
	require.Error(t, err, "%q was accepted as %q; want a refusal", line, got)
	refusal, ok := errors.AsType[*opererr.Error](err)
	require.True(t, ok, "refusal of %q is not an operator error: %v", line, err)
	return refusal
}

// VALIDATES: AC-9, one word after an L2TP display command is the value of its
// default key (`id`, or `login` on cqm and echo), judged and answered in
// canonical form; a registered child wins the word; `show l2tp statistics`
// runs the `| statistics` view. Moved from the handler tests that refused a
// positional ID or login ("positional ID is refused naming the pipe form",
// "positional login is refused naming the pipe form", the statistics case of
// "retired path selectors are refused").
// PREVENTS: the shorthand refused, a child shadowed, or a declaration of this
// package not reaching the dispatcher (a test that would pass unlinked).
func TestL2TPDispatcherRewritesShorthand(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{"show l2tp session 7", "show l2tp session | limit id 7"},
		{"show l2tp tunnel 007", "show l2tp tunnel | limit id 7"},
		{"show l2tp tunnel history 42", "show l2tp tunnel history | limit id 42"},
		{"show l2tp session history 7", "show l2tp session history | limit id 7"},
		{"show l2tp session traffic 7", "show l2tp session traffic | limit id 7"},
		{"show l2tp observer 7", "show l2tp observer | limit id 7"},
		{"show l2tp reliable 42", "show l2tp reliable | limit id 42"},
		{"show l2tp cqm alice", "show l2tp cqm | limit login alice"},
		{"show l2tp echo alice", "show l2tp echo | limit login alice"},
		{"show l2tp tunnel | limit id 0042", "show l2tp tunnel | limit id 42"},
		{"show l2tp statistics", "show l2tp | statistics"},
		{"show l2tp tunnel history", "show l2tp tunnel history"},
	} {
		got, err := command.CanonicalLine(tc.input)
		require.NoError(t, err, "CanonicalLine(%q)", tc.input)
		require.Equal(t, tc.want, got, "CanonicalLine(%q)", tc.input)
	}
}

// VALIDATES: AC-11 and AC-13, the l2tp-id kind refuses what parseIDArg and
// parseTeardownID refused before the change (0, above 65535, not a number),
// on the pipe and on the shorthand alike, with the RFC 2661 reason and an
// exact pasteable fix that never carries the refused word: the kind's example
// ID, on the pipe and on the shorthand alike (KindExample). Moved from the
// handler subtests "invalid ID is refused naming the pipe form" and the
// "invalid ID" case of TestReliableSelectsByLimitID.
// PREVENTS: 0 taken as a tunnel or session, the ID judged twice, or a fix
// that copies the refused value (a prefix check would pass `| limit id 0`).
func TestL2TPDispatcherRefusesIDOutsideKind(t *testing.T) {
	for _, tc := range []struct{ line, fix string }{
		{"show l2tp tunnel | limit id 0", "show l2tp tunnel | limit id 1"},
		{"show l2tp session | limit id abc", "show l2tp session | limit id 1"},
		{"show l2tp tunnel history | limit id 0", "show l2tp tunnel history | limit id 1"},
		{"show l2tp reliable | limit id 0", "show l2tp reliable | limit id 1"},
		{"show l2tp tunnel history 0", "show l2tp tunnel history | limit id 1"},
		{"show l2tp reliable 65536", "show l2tp reliable | limit id 1"},
	} {
		refusal := l2tpRefusal(t, tc.line)
		require.Contains(t, refusal.Why(), "RFC 2661", "why of %q", tc.line)
		require.Equal(t, tc.fix, refusal.Fix(), "fix of %q", tc.line)
	}
}

// VALIDATES: AC-11, a `| limit id` value that reached an L2TP handler without
// the l2tp-id check is an internal fault, never a second operator refusal
// (no-layering), and it answers no rows.
// The fake records every ID its tunnel, session, history and reliable lookups
// are asked for, so a handler that looked 0 up before faulting is caught
// (the "invalid ID" cases of TestReliableSelectsByLimitID and
// TestTunnelHistorySelectsByLimitID asserted no lookup before the change). The
// session, session history and session traffic reads look up through
// CaptureSession, whose fake answers ErrSessionNotFound, which
// captureSessionRead turns into an operator refusal with no error, so
// require.Error already catches a lookup there.
// PREVENTS: the handler judging the value the kind already judges, or
// looking an unjudged 0 up as a tunnel or session.
func TestL2TPUnjudgedLimitIDIsInternalFault(t *testing.T) {
	var asked []uint16
	record := func(id uint16) { asked = append(asked, id) }
	publishFake(t, &fakeService{
		lookupTunnel: func(id uint16) (l2tppkg.TunnelSnapshot, bool) {
			record(id)
			return l2tppkg.TunnelSnapshot{}, false
		},
		lookupSession: func(id uint16) (l2tppkg.SessionSnapshot, bool) {
			record(id)
			return l2tppkg.SessionSnapshot{}, false
		},
		tunnelFSMHistory: func(id uint16) []l2tppkg.FSMTransition {
			record(id)
			return nil
		},
		reliableStats: func(id uint16) *l2tppkg.ReliableStats {
			record(id)
			return nil
		},
	})
	for _, tc := range []struct {
		path    string
		handler plugindispatch.Handler
	}{
		{cmdShowL2TPTunnel, handleTunnel},
		{cmdShowL2TPSession, handleSession},
		{cmdShowL2TPTunnelHistory, handleTunnelHistory},
		{cmdShowL2TPReliable, handleReliable},
		{cmdShowL2TPSessionHistory, handleSessionHistory},
		{cmdShowL2TPSessionTraffic, handleSessionTraffic},
	} {
		asked = nil
		resp, err := tc.handler(nil, limitArgs(limitKeyID, "0"))
		require.Empty(t, asked, "%s: an unjudged 0 must not reach the service lookup", tc.path)
		require.Error(t, err, "%s", tc.path)
		require.Nil(t, resp, "%s: an internal fault must carry no rows", tc.path)
		require.Contains(t, err.Error(), "reached "+tc.path+" without the "+valueKindID+" check", "%s", tc.path)
	}
}

// VALIDATES: AC-9 and AC-11, two words are refused with the `| limit` fix
// (`show l2tp tunnel id 100`), and the former plural paths and
// `show l2tp observer all` are words those commands do not take, refused by
// the dispatcher with the ordinary refusal. Moved from
// TestL2TPRetiredPluralPathsAreRefused and the "retired path selectors are
// refused" handler subtests.
// PREVENTS: a former spelling answering, or reaching a handler as a word.
func TestL2TPDispatcherRefusesFormerSpellings(t *testing.T) {
	require.Contains(t, l2tpRefusal(t, "show l2tp tunnel id 100").Fix(), "| limit id")
	require.Contains(t, l2tpRefusal(t, "show l2tp tunnel history id 100").Fix(), "| limit id")
	// The fix is the ordinary refusal's: the command's view when it has one
	// (`show l2tp` has `| statistics`), else its default selector with the
	// value kind's example (`show l2tp observer | limit id 1`).
	for line, fix := range map[string]string{
		"show l2tp tunnels":            cmdShowL2TP + " | statistics",
		"show l2tp sessions":           cmdShowL2TP + " | statistics",
		"show l2tp observer " + argAll: cmdShowL2TPObserver + " | limit id 1",
	} {
		refusal := l2tpRefusal(t, line)
		require.Contains(t, refusal.Problem(), line, "problem of %q names the typed path", line)
		require.Contains(t, refusal.Problem(), "does not take", "problem of %q", line)
		require.Equal(t, fix, refusal.Fix(), "fix of %q", line)
	}
}

// VALIDATES: AC-9 and AC-11, `id 7` typed after a command whose only words
// are its keyword-only qualifiers (session, session history, session traffic,
// observer) is two leftover words, refused with the `| limit id` fix. Moved
// from the handler subtests that refused `id 7` before the change.
// PREVENTS: the keyword-only qualifier leaves read as open positional leaves,
// so `id` or `7` would reach the handler as a qualifier value.
func TestL2TPDispatcherRefusesIDKeywordOnSessionReads(t *testing.T) {
	for _, path := range []string{
		cmdShowL2TPSession,
		cmdShowL2TPSessionHistory,
		cmdShowL2TPSessionTraffic,
		cmdShowL2TPObserver,
	} {
		line := path + " id 7"
		refusal := l2tpRefusal(t, line)
		require.Equal(t, `"`+line+`" holds the words id 7, which `+path+` does not take`, refusal.Problem(), "problem of %q", line)
		require.Contains(t, refusal.Why(), "never two or more", "why of %q", line)
		require.Equal(t, path+" | limit id 1", refusal.Fix(), "fix of %q", line)
	}
}

// VALIDATES: AC-9, one word beside a typed `| limit id` is a second
// `| limit id` stage, and the handler refuses two IDs: the answer the handler's
// own refusal of a positional word beside the pipe gave before the change,
// for tunnel history and reliable.
// PREVENTS: the word dropped, or one of the two IDs silently chosen.
func TestL2TPPositionalIDBesidePipeIsTwoIDs(t *testing.T) {
	publishFake(t, &fakeService{})
	for _, tc := range []struct {
		path    string
		handler plugindispatch.Handler
	}{
		{cmdShowL2TPTunnelHistory, handleTunnelHistory},
		{cmdShowL2TPReliable, handleReliable},
	} {
		got, err := command.CanonicalLine(tc.path + " 42 | limit id 42")
		require.NoError(t, err, "%s", tc.path)
		require.Equal(t, tc.path+" | limit id 42 | limit id 42", got)

		twice := commandtest.Args().WithPipeOperations([]command.PipeOperation{
			{Name: pipeOpLimit, Args: []string{limitKeyID, "42"}},
			{Name: pipeOpLimit, Args: []string{limitKeyID, "42"}},
		})
		resp, err := tc.handler(nil, twice)
		require.NoError(t, err)
		require.Equal(t, plugin.StatusError, resp.Status, "%s", tc.path)
		require.Contains(t, resp.Error, "multiple L2TP IDs", "%s", tc.path)
	}
}

// VALIDATES: AC-9 and the name-kind owner rule, `show l2tp cqm summary` and
// `show l2tp cqm all` (words the handler refused before the change) are the
// login `summary` and the login `all`, which the owner refuses naming the
// logins CQM tracks.
// PREVENTS: a former word answering no rows, or answering the summary.
func TestL2TPCQMFormerWordsAreUnknownLogins(t *testing.T) {
	publishFake(t, &fakeService{
		loginSummaries: []l2tppkg.LoginSummary{{Login: "alice"}},
		loginSamples:   func(string) []l2tppkg.CQMBucket { return nil },
	})
	for _, word := range []string{"summary", argAll} {
		got, err := command.CanonicalLine(cmdShowL2TPCQM + " " + word)
		require.NoError(t, err, "%q", word)
		require.Equal(t, cmdShowL2TPCQM+" | limit login "+word, got)

		resp, err := handleCQM(nil, limitArgs(limitKeyLogin, word))
		require.NoError(t, err)
		require.Equal(t, plugin.StatusError, resp.Status, "%q", word)
		require.Contains(t, resp.Error, "no CQM data for login "+strconv.Quote(word))
		require.Contains(t, resp.Error, "CQM tracks these subscriber logins: alice")
	}
}

// VALIDATES: AC-13 as the main thread decided it, the subscriber-login kind
// does not narrow what handleCQM and handleEcho looked up before the change:
// any text a PPP peer can send, a space included, up to RADIUS's 253-byte
// User-Name; only an empty value, a control character and a longer value are
// refused, on the pipe with the kind's form and a pasteable fix.
// PREVENTS: the generic name kind refusing a tracked login holding a space.
func TestL2TPSubscriberLoginKindKeepsHandlerSet(t *testing.T) {
	for _, accepted := range []string{"alice", "alice@example.net", "first last", strings.Repeat("a", 253)} {
		canonical, verdict, _ := checkSubscriberLogin(accepted)
		require.Equal(t, command.ValueAccepted, verdict, "%q", accepted)
		require.Equal(t, accepted, canonical)
	}
	for _, refused := range []string{"", "a\x00b", "tab\there", strings.Repeat("a", 254)} {
		_, verdict, _ := checkSubscriberLogin(refused)
		require.Equal(t, command.ValueMalformed, verdict, "%q", refused)
	}

	got, err := command.CanonicalLine(cmdShowL2TPEcho + ` | limit login "first last"`)
	require.NoError(t, err)
	require.Contains(t, got, "first last", "a quoted login holding a space is accepted")

	refusal := l2tpRefusal(t, cmdShowL2TPCQM+" | limit login "+strings.Repeat("a", 254))
	require.Contains(t, refusal.Why(), "253 bytes")
	require.Contains(t, refusal.Fix(), cmdShowL2TPCQM+" | limit login ")
}

// VALIDATES: AC-13, the kind accepts exactly the set parseIDArg and
// parseTeardownID accepted before the change: decimal 1..65535, leading zeros
// allowed.
// PREVENTS: the move of the judgment to the dispatcher widening or narrowing it.
func TestL2TPIDKindMatchesFormerHandlers(t *testing.T) {
	for _, accepted := range []string{"1", "65535", "007"} {
		_, verdict, _ := checkL2TPID(accepted)
		require.Equal(t, command.ValueAccepted, verdict, "%q", accepted)
		_, err := parseTeardownID(accepted, argSessionID)
		require.NoError(t, err, "parseTeardownID accepts %q", accepted)
	}
	for _, refused := range []string{"", "0", "65536", "abc", "-1", "+1", " 1"} {
		_, verdict, _ := checkL2TPID(refused)
		require.Equal(t, command.ValueMalformed, verdict, "%q", refused)
		_, err := parseTeardownID(refused, argSessionID)
		require.Error(t, err, "parseTeardownID refuses %q", refused)
	}
}
