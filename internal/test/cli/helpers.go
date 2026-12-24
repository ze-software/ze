// Design: docs/architecture/testing/ci-format.md -- le test shared helpers

package cli

import (
	"github.com/ze-software/ze/internal/test/cirunner"
)

var (
	ErrTestsFailed         = cirunner.ErrTestsFailed
	ErrCouldNotFindGoModIn = cirunner.ErrCouldNotFindGoModIn
)

func FindBaseDir() (string, error) {
	return cirunner.FindBaseDir()
}

func isHelpArg(s string) bool {
	return cirunner.IsHelpArg(s)
}

func asksForHelp(args []string) bool {
	return cirunner.AsksForHelp(args)
}

const listFlagUsage = cirunner.ListFlagUsage
