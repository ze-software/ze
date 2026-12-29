// Design: docs/architecture/testing/ci-format.md -- three-way verdict and exit 3 for examined nothing

package runner

import "errors"

// ExitExaminedNothing is the process exit code a runner answers when its run
// judged zero tests and no declaration entitled an empty population.
const ExitExaminedNothing = 3

// ErrExaminedNothing reports that a runner executed no test and reached no
// pass or fail verdict.
var ErrExaminedNothing = errors.New("examined nothing")

// RunVerdict is the three-way outcome of a runner execution beside pass and fail.
type RunVerdict uint8

const (
	// VerdictUnspecified is an unset verdict, never returned by a completed run.
	VerdictUnspecified RunVerdict = iota
	// VerdictPass reports at least one executed test and zero failures or timeouts.
	VerdictPass
	// VerdictFail reports one or more test failures or timeouts.
	VerdictFail
	// VerdictExaminedNothing reports zero executed tests (empty selection or every
	// selected test skipped).
	VerdictExaminedNothing
)

// ExitCode maps a RunVerdict to its CLI process exit status.
func (v RunVerdict) ExitCode() int {
	switch v {
	case VerdictPass:
		return 0
	case VerdictFail:
		return 1
	case VerdictExaminedNothing:
		return ExitExaminedNothing
	case VerdictUnspecified:
		panic("BUG: unspecified RunVerdict")
	}
	panic("BUG: unknown RunVerdict")
}

// String names the verdict for human diagnostics.
func (v RunVerdict) String() string {
	switch v {
	case VerdictPass:
		return "pass"
	case VerdictFail:
		return "fail"
	case VerdictExaminedNothing:
		return "examined nothing"
	case VerdictUnspecified:
		return "unspecified"
	}
	return "unknown"
}
