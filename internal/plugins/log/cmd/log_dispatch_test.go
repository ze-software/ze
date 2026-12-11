// Design: docs/architecture/api/commands.md -- per-command declarations judged by the dispatcher
// Related: register.go -- show log recent's `| limit` kinds and its `| first` default selector

package cmd

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	_ "github.com/ze-software/ze/internal/component/cmd/show/yang"
	"github.com/ze-software/ze/internal/component/command"
	_ "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
	_ "github.com/ze-software/ze/internal/plugins/log/yang"
)

// VALIDATES: AC-9, `show log recent 50` runs as `show log recent | first 50`
// (the 2026-12-09 ruling), and a level is canonicalized lower-case by the
// log-level kind. Replaces the handler's "unknown option" refusal of a
// positional word (TestHandleLogRecentErrors).
// PREVENTS: the shorthand refused, or `WARN` and `warn` answering differently.
func TestLogRecentDispatcherRewritesShorthand(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{"show log recent 50", "show log recent | first 50"},
		{"show log recent | limit level WARN", "show log recent | limit level warn"},
		{"show log recent | limit level err | limit plugin bgp-rib", "show log recent | limit level err | limit plugin bgp-rib"},
	} {
		got, err := command.CanonicalLine(tc.input)
		require.NoError(t, err, "CanonicalLine(%q)", tc.input)
		require.Equal(t, tc.want, got, "CanonicalLine(%q)", tc.input)
	}
}

// VALIDATES: AC-11 and AC-13, a level slogutil does not parse is refused by
// the log-level kind, listing the level words, with a pasteable fix; a word
// that is not a count is refused as the `| first` value. Before, the level
// was refused by the ring's parse inside the handler, and a stray word by the
// handler's "unknown option" arm.
// PREVENTS: a level typo answered with no rows, or refused twice.
func TestLogRecentDispatcherRefusesOutsideKind(t *testing.T) {
	for _, line := range []string{"show log recent | limit level verbose", "show log recent bogus"} {
		_, err := command.CanonicalLine(line)
		require.Error(t, err, "%q must be refused", line)
		refusal, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok, "refusal of %q is not an operator error: %v", line, err)
		require.NotEmpty(t, refusal.Fix(), "fix of %q", line)
	}
	_, err := command.CanonicalLine("show log recent | limit level verbose")
	refusal, ok := errors.AsType[*opererr.Error](err)
	require.True(t, ok)
	for _, level := range slogutil.LevelNames() {
		require.Contains(t, refusal.Why(), level, "why of the level refusal")
	}
	require.Contains(t, refusal.Fix(), "show log recent | limit level warn")
}

// VALIDATES: AC-13 name-kind exception, `| limit component` and `| limit
// operation` values no buffered entry carries are refused by the owner,
// listing the held values, rather than answered with no rows.
// PREVENTS: a typo in a component name read as "no such log".
func TestLogRecentRefusesUnheldName(t *testing.T) {
	const subsystem = "aaa.test.log.recent.unheld" // sorts first among the held components the refusal lists
	logger := slogutil.Logger(subsystem)
	require.NoError(t, slogutil.SetLevel(subsystem, "info"))
	logger.Info("unheld probe")

	for _, tc := range []struct{ key, value string }{
		{fieldComponent, "test.log.recent.nosuch"},
		{limitKeyOperation, "op-nosuch-0"},
	} {
		args := withLogPipes(logRecentArgs(), []command.PipeOperation{
			{Name: pipeOpLimit, Args: []string{tc.key, tc.value}},
		})
		resp, err := handleLogRecent(nil, args)
		require.NoError(t, err)
		require.Equal(t, plugin.StatusError, resp.Status, "| limit %s %s", tc.key, tc.value)
		require.Contains(t, resp.Error, `"`+tc.value+`"`)
		require.True(t, strings.Contains(resp.Error, "show log recent"), "refusal names no fix: %q", resp.Error)
	}

	args := withLogPipes(logRecentArgs(), []command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{fieldComponent, "test.log.recent.nosuch"}},
	})
	resp, err := handleLogRecent(nil, args)
	require.NoError(t, err)
	require.Contains(t, resp.Error, subsystem, "the refusal lists the held components")
}
