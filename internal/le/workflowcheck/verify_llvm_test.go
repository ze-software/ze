// Design: docs/architecture/testing/ci-workflows.md -- what every verify shard prepares
// Related: workflowcheck_test.go -- verifyStepBlock, stripComments, workflowSource

package workflowcheck

import (
	"slices"
	"strings"
	"testing"
)

// TestVerifyInstallsLLVMForTheStripTests pins Ubuntu's llvm package in the
// verify job's "Install system packages" step, before the stage loop.
// VALIDATES: AC-20 of spec-router-lab-nightly-ze. Every verify shard installs
// llvm, which puts llvm-config and llvm-strip in /usr/bin, before any stage
// runs, so the strip tests of internal/le/site (TestNightlySiteLayout,
// TestNightlyZeRefusesWithoutStrip, TestNightlyZeRefusesAnAlteredStrip) find
// llvm-strip through the llvm-config on PATH whichever shard runs them.
// PREVENTS: the package leaving the step, after which those tests fail on
// every shard that runs internal/le/site and the release check is red.
// METHOD: read verify.yml with its comments stripped, take the apt-get
// install command of the step with its continuation lines joined, and look
// for llvm as a whole package word.
func TestVerifyInstallsLLVMForTheStripTests(t *testing.T) {
	source := stripComments(workflowSource(t, "verify.yml"))
	jobStart := strings.Index(source, "\n  verify:")
	if jobStart < 0 {
		t.Fatal("verify.yml has no verify job")
	}
	const installStep = "name: Install system packages"
	const stageLoop = "name: Run this shard's native verify actions"
	install := strings.Index(source, installStep)
	loop := strings.Index(source, stageLoop)
	if install < jobStart || loop < 0 || install > loop {
		t.Fatalf("verify.yml's verify job must run %q before %q (job at %d, install at %d, loop at %d)",
			installStep, stageLoop, jobStart, install, loop)
	}
	step := strings.ReplaceAll(verifyStepBlock(t, source, installStep), "\\\n", " ")
	const command = "apt-get install -y --no-install-recommends"
	var packages []string
	for line := range strings.SplitSeq(step, "\n") {
		if _, after, found := strings.Cut(line, command); found {
			packages = append(packages, strings.Fields(after)...)
		}
	}
	if len(packages) == 0 {
		t.Fatalf("the %q step runs no %q", installStep, command)
	}
	if !slices.Contains(packages, "llvm") {
		t.Errorf("the %q step installs %v, without llvm: the strip tests of internal/le/site need its llvm-config and llvm-strip", installStep, packages)
	}
}
