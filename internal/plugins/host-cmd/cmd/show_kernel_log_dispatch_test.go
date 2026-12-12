// Design: docs/architecture/api/commands.md -- per-command declarations judged by the dispatcher
// Related: show_kernel_log.go -- kernel-log-level kind, default selector and retired spellings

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

// kernelLogRefusal answers the operator error CanonicalLine gives for line,
// failing the test when the line is accepted.
func kernelLogRefusal(t *testing.T, line string) *opererr.Error {
	t.Helper()
	got, err := command.CanonicalLine(line)
	require.Error(t, err, "%q was accepted as %q; want a refusal", line, got)
	refusal, ok := errors.AsType[*opererr.Error](err)
	require.True(t, ok, "refusal of %q is not an operator error: %v", line, err)
	return refusal
}

// VALIDATES: AC-13, the kernel-log-level kind accepts exactly what the
// handler's level parse accepted before (a kernel level name, or its priority
// number 0..7) and answers the level name; it refuses everything else.
// Replaces TestParseLevelArg, whose parse moved into the kind.
// PREVENTS: a typo widening the filter to debug, or `3` and `err` answering
// differently.
func TestKernelLogLevelKind(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"emerg", "emerg"}, {"err", "err"}, {"warning", "warning"}, {"debug", "debug"},
		{"0", "emerg"}, {"5", "notice"}, {"7", "debug"},
	} {
		got, verdict, _ := checkKernelLogLevel(tc.in)
		require.Equal(t, command.ValueAccepted, verdict, "checkKernelLogLevel(%q)", tc.in)
		require.Equal(t, tc.want, got, "checkKernelLogLevel(%q)", tc.in)
	}
	for _, in := range []string{"8", "-1", "bogus", "warn", "ERR"} {
		_, verdict, _ := checkKernelLogLevel(in)
		require.Equal(t, command.ValueUnknown, verdict, "checkKernelLogLevel(%q)", in)
	}
	for _, in := range []string{"", "two words"} {
		_, verdict, _ := checkKernelLogLevel(in)
		require.Equal(t, command.ValueMalformed, verdict, "checkKernelLogLevel(%q)", in)
	}
}

// VALIDATES: AC-9, one word after `show system kernel-log` is the value of
// its default key `level`, judged by the kind and answered in canonical form.
// PREVENTS: the shorthand refused, or a priority number reaching the handler
// unconverted.
func TestKernelLogDispatcherRewritesShorthand(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{"show system kernel-log err", "show system kernel-log | limit level err"},
		{"show system kernel-log 4", "show system kernel-log | limit level warning"},
		{"show system kernel-log | limit level 3", "show system kernel-log | limit level err"},
	} {
		got, err := command.CanonicalLine(tc.input)
		require.NoError(t, err, "CanonicalLine(%q)", tc.input)
		require.Equal(t, tc.want, got, "CanonicalLine(%q)", tc.input)
	}
}

// VALIDATES: AC-11 and AC-13, a level the kernel does not define is refused
// by the kind on the pipe, naming the word typed, listing every kernel level
// and giving a pasteable fix. Moved from the handler cases "unknown level
// word" and "level number above range" of TestParseKernelLogArgsBounds and
// from TestParseLevelArg's refusals. The shorthand's refusal of a word outside
// the kind is TestKernelLogDispatcherRefusesLeftoverWord.
// PREVENTS: an unknown level answered with every message, or refused twice.
func TestKernelLogDispatcherRefusesLevelOutsideKind(t *testing.T) {
	// The fix is the command, the pipe operations typed before the refused
	// key, the key and the kind's example (AC-11).
	for _, tc := range []struct{ line, typed, fix string }{
		{"show system kernel-log | limit level warn", "warn", "show system kernel-log | limit level err"},
		{"show system kernel-log | first 5 | limit level 8", "8", "show system kernel-log | first 5 | limit level err"},
		{"show system kernel-log | limit level -1", "-1", "show system kernel-log | limit level err"},
	} {
		refusal := kernelLogRefusal(t, tc.line)
		require.Contains(t, refusal.Error(), "unknown kernel log level", "problem of %q", tc.line)
		require.Contains(t, refusal.Error(), tc.typed, "problem of %q", tc.line)
		for _, name := range kmsgLevelNames {
			require.Contains(t, refusal.Why(), name, "why of %q", tc.line)
		}
		require.Equal(t, tc.fix, refusal.Fix(), "fix of %q", tc.line)
	}
}

// kernelLogLeftoverFix is the fix the dispatcher gives a leftover word of
// `show system kernel-log`: the command in pipe form with its default key and
// usage text, never the refused word (leftoverRefusal).
const kernelLogLeftoverFix = "show system kernel-log | limit level err"

// VALIDATES: AC-9 and AC-13, one word after `show system kernel-log` that the
// kernel-log-level kind refuses is a leftover word: the refusal names the
// word typed, its why lists every kernel level (the refused kind's why) and
// its fix is the pipe form with usage text. Moved from the handler case
// "unexpected positional arg" of TestParseKernelLogArgsBounds.
// PREVENTS: an unknown level answered with every message, read as another
// argument, or copied into the fix.
func TestKernelLogDispatcherRefusesLeftoverWord(t *testing.T) {
	refusal := kernelLogRefusal(t, "show system kernel-log bogus")
	require.Contains(t, refusal.Problem(), "bogus", "problem of the leftover word")
	for _, name := range kmsgLevelNames {
		require.Contains(t, refusal.Why(), name, "why of the leftover word")
	}
	require.Equal(t, kernelLogLeftoverFix, refusal.Fix(), "fix of the leftover word")
}

// VALIDATES: AC-9 and AC-11, the retired path arguments `level <lvl>` and
// `count <n>` are refused by the dispatcher with the pipe that replaced
// them: a level the kind accepts is copied into the fix, any other word or
// none gets the usage fix, and a count is never copied (`| first` judges it).
// Moved from the refuseKernelLogPositionalArgs cases of
// TestParseKernelLogArgsBounds.
// PREVENTS: a retired spelling read as a level, or a fix carrying a word the
// kind refused.
func TestKernelLogDispatcherRetiredSpellings(t *testing.T) {
	for _, tc := range []struct{ line, fix, why string }{
		{"show system kernel-log level err", "show system kernel-log | limit level err", kernelLogRetiredLevelWhy},
		{"show system kernel-log level 3", "show system kernel-log | limit level err", kernelLogRetiredLevelWhy},
		{"show system kernel-log level bogus", kernelLogUsageLevel, kernelLogRetiredLevelWhy},
		{"show system kernel-log level", kernelLogUsageLevel, kernelLogRetiredLevelWhy},
		{"show system kernel-log count 5", kernelLogUsageCount, kernelLogRetiredCountWhy},
		{"show system kernel-log count", kernelLogUsageCount, kernelLogRetiredCountWhy},
	} {
		refusal := kernelLogRefusal(t, tc.line)
		require.Contains(t, refusal.Why(), tc.why, "why of %q", tc.line)
		require.Contains(t, refusal.Fix(), tc.fix, "fix of %q", tc.line)
		require.False(t, strings.Contains(refusal.Fix(), "bogus"), "fix of %q copies a refused word", tc.line)
	}

	// Two retired spellings on one line match no single pattern; the words
	// are still refused as leftover words, never passed to the handler, and
	// the fix is the pipe form with usage text.
	refusal := kernelLogRefusal(t, "show system kernel-log count 5 level warning")
	require.Contains(t, refusal.Problem(), "count", "problem of the two-spelling line")
	require.Contains(t, refusal.Problem(), "warning", "problem of the two-spelling line")
	require.Equal(t, kernelLogLeftoverFix, refusal.Fix(), "fix of the two-spelling line")
}
