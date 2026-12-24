// Design: docs/architecture/testing/ci-format.md -- shared .ci test runner logic

package cli

import (
	"github.com/ze-software/ze/internal/test/cirunner"
	"github.com/ze-software/ze/internal/test/runner"
)

// CIRunnerConfig describes one functional .ci suite executed by RunCISubcommand.
type CIRunnerConfig = cirunner.CIRunnerConfig

// RunCISubcommand runs one .ci suite and returns its CLI exit code.
func RunCISubcommand(cfg CIRunnerConfig, args []string) int {
	return cirunner.RunCISubcommand(cfg, args)
}

func runCISubcommandInner(cfg CIRunnerConfig, args []string) error {
	return cirunner.RunCISubcommandInner(cfg, args)
}

func configureCIRunnerOutput(r *runner.Runner, suite string) {
	cirunner.ConfigureOutput(r, suite)
}
