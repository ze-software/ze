// Design: docs/functional-tests.md -- process orchestration, a program that starts after a file appears
// Related: register_after_files.go -- the registration of this runner

package fixture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"

	"github.com/ze-software/ze/internal/core/crashlog"
)

const (
	afterFilesUsage = "usage: runner/after-files <file>... run <argv...>"
	// afterFilesPercent leaves the rest of the test's budget for the failure to
	// be reported. The wait itself may be most of the test: a peer that proves
	// nothing more arrives holds its session for a minute.
	afterFilesPercent = 90
)

// afterFilesCall is one parsed command line: the files that must exist, then
// the program that replaces this one.
type afterFilesCall struct {
	files []string
	argv  []string
}

// parseAfterFiles reads the words after the fixture's name. Everything after the
// first `run` is the program's argv, unread.
func parseAfterFiles(args []string) (afterFilesCall, error) {
	split := slices.Index(args, runToFileRun)
	if split < 0 {
		return afterFilesCall{}, errors.New("no program to run; " + afterFilesUsage)
	}
	call := afterFilesCall{files: args[:split], argv: args[split+1:]}
	if len(call.argv) == 0 {
		return afterFilesCall{}, errors.New("no program to run; " + afterFilesUsage)
	}
	if len(call.files) == 0 {
		return afterFilesCall{}, errors.New("no file to wait for; " + afterFilesUsage)
	}
	if slices.Contains(call.files, "") {
		return afterFilesCall{}, errors.New("an empty file name; " + afterFilesUsage)
	}
	return call, nil
}

// awaitFiles returns once every file exists at the same look, and names the
// first that does not when attempts are spent.
func awaitFiles(ctx context.Context, files []string, attempts int) error {
	var missing error
	found := Poll(ctx, attempts, busPollDelay, func() bool {
		missing = nil
		for _, file := range files {
			if _, err := os.Stat(file); err != nil {
				missing = err
				return false
			}
		}
		return true
	})
	if !found {
		return fmt.Errorf("a file to wait for never appeared: %w", errors.Join(missing, ctx.Err()))
	}
	return nil
}

// afterFilesDriver implements `le test fixture runner/after-files`. The program
// replaces this process, so it keeps the standard streams, the pid and the
// parent that this fixture was started with, and its status is the step's.
func afterFilesDriver(ctx context.Context, args []string) error {
	call, err := parseAfterFiles(args)
	if err != nil {
		return err
	}
	program, err := exec.LookPath(call.argv[0])
	if err != nil {
		return fmt.Errorf("find the program to run: %w", err)
	}
	// The attempts alone are no deadline: on a loaded host each one takes longer
	// than its delay, and the runner would end the test before the missing file
	// is named.
	waiting, cancel := context.WithTimeout(ctx, WaitBudget(afterFilesPercent, busPollAttempts*busPollDelay))
	defer cancel()
	if err := awaitFiles(waiting, call.files, WaitAttempts(afterFilesPercent, busPollDelay, busPollAttempts)); err != nil {
		return err
	}
	return fmt.Errorf("start %q: %w", call.argv[0], crashlog.Exec(program, call.argv, os.Environ()))
}
