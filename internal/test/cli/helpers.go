// Design: docs/architecture/testing/ci-format.md -- le test shared helpers

package cli

import (
	"errors"
	"os"
	"path/filepath"
)

var (
	ErrTestsFailed         = errors.New("tests failed")
	ErrCouldNotFindGoModIn = errors.New("could not find go.mod in parent directories")
)

func FindBaseDir() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}

	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}

	return "", ErrCouldNotFindGoModIn
}

func isHelpArg(s string) bool {
	return s == "help" || s == "-h" || s == "-help" || s == "--help"
}

// asksForHelp reports whether a runner's words ask for its usage: the first
// word or the last is a help word. le reads a line whose last word is one as
// a help question that starts no work (leroot.PassThroughAsksForHelp), so
// the pretool hook lets a subagent type it and the runner answers it without
// a job slot (harnesstool.RunnerAnswer). The runner MUST then print its
// usage and run nothing: read as a test selector, `./le test bgp plugin help`
// started the plugin suite.
func asksForHelp(args []string) bool {
	if len(args) == 0 {
		return false
	}
	if isHelpArg(args[0]) {
		return true
	}
	return isHelpArg(args[len(args)-1])
}

// listFlagUsage is the flag help of -l and --list in every runner. Each hands
// the selectors on its line to the runner's List, which lists what they
// select and every test when there is none (runner.Tests.Listed).
const listFlagUsage = "list the tests the other selectors select (every test without one)"
