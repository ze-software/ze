// Design: docs/architecture/testing/runner-architecture.md -- forwarded helpers return flag results for main to flush.

// Package commandflag handles flag results for mock servers and test commands.
package commandflag

import (
	"errors"
	"flag"
)

// ReportedError is a flag result whose usage or diagnostic is already on stderr.
// The command MUST return ExitCode without printing the error again.
type ReportedError struct {
	cause error
}

func (e *ReportedError) Error() string { return e.cause.Error() }
func (e *ReportedError) Unwrap() error { return e.cause }

// ExitCode returns the flag package's conventional status for help or invalid input.
func (e *ReportedError) ExitCode() int {
	if errors.Is(e.cause, flag.ErrHelp) {
		return 0
	}
	return 2
}

// Parse parses a ContinueOnError flag set. When it returns a reported error,
// the caller MUST stop before starting the requested command.
func Parse(fs *flag.FlagSet, args []string) *ReportedError {
	if err := fs.Parse(args); err != nil {
		return &ReportedError{cause: err}
	}
	return nil
}
