// Design: docs/architecture/testing/qemu-integration.md -- what the guest's unit phase runs, and why only that

package testqemu

import (
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/le/test/buildtag"
	testintegrationspec "github.com/ze-software/ze/internal/le/test/integration/spec"
)

// VALIDATES: the unit phase runs a package holding a Linux-only test, and
// leaves out one with none, one another phase runs, and one only a build host
// can run.
// PREVENTS: the phase compiling ./..., which filled the guest's /tmp and
// repeated the verify workflow in a system with no git and no GNU tar.
func TestGuestUnitPackagesFollowTheRule(t *testing.T) {
	root := t.TempDir()
	for path, text := range map[string]string{
		"internal/core/added/kernel_linux_test.go":           "package added\n",
		"internal/core/tagged/kernel_test.go":                "//go:build linux\n\npackage tagged\n",
		"internal/core/feature/kernel_test.go":               "//go:build linux && ze_bgp\n\npackage feature\n",
		"internal/core/portable/any_test.go":                 "package portable\n",
		"internal/core/everywhere/any_test.go":               "//go:build linux || darwin\n\npackage everywhere\n",
		"internal/core/docker/lab_linux_test.go":             "//go:build docker\n\npackage docker\n",
		"internal/core/network/dial_linux_test.go":           "package network\n",
		"internal/install/disk/disk_linux_test.go":           "package disk\n",
		"internal/le/tool/tool_linux_test.go":                "package tool\n",
		"internal/appliance/kernelbuilder/tar_linux_test.go": "package kernelbuilder\n",
		"cmd/ze/launcher_linux_test.go":                      "package main\n",
	} {
		file := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(file), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	got, err := guestUnitPackages(root, "ze_core ze_bgp")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"./internal/core/added", "./internal/core/feature", "./internal/core/tagged"}
	if !slices.Equal(got, want) {
		t.Errorf("the unit phase runs %v, want %v", got, want)
	}
}

// unitFixture is vmFixture's workspace holding count packages with a
// Linux-only test each, and answers their go test patterns in run order.
func unitFixture(t *testing.T, count int) (*allTestsRun, []string) {
	t.Helper()
	run := vmFixture(t)
	packages := []string{"./" + linuxUnitPackage}
	for i := range count - 1 {
		dir := "internal/core/unit" + string(rune('a'+i))
		writeFile(t, run.Workspace, dir+"/kernel_linux_test.go", "package unit\n")
		packages = append(packages, "./"+dir)
	}
	return run, packages
}

// goTestLine is the verdict line `go test` prints for one package pattern.
func goTestLine(verdict, pattern, rest string) string {
	return verdict + "\tgithub.com/ze-software/ze" + strings.TrimPrefix(pattern, ".") + rest + "\n"
}

// VALIDATES: the unit phase runs its packages in `go test` children of at most
// unitBatchSize packages, and every package is in exactly one of them. The
// count covers full batches and a partial last one.
// PREVENTS: one `go test` holding every archive it compiled in its work
// directory until it exits, which filled the guest's /tmp and left 11 packages
// of the 2026-12-21 nightly as "build failed".
func TestTheUnitPhaseRunsEachPackageOnceInBatches(t *testing.T) {
	run, packages := unitFixture(t, 2*unitBatchSize+1)
	rec := &recorder{}
	run.Run = rec.run

	phase, err := run.unitPhase(nil)
	if err != nil {
		t.Fatal(err)
	}
	if phase.Code != 0 {
		t.Errorf("a phase whose every batch answered 0 has code %d", phase.Code)
	}
	if len(phase.failedPackages()) != 0 {
		t.Errorf("a green phase names failed packages: %v", phase.failedPackages())
	}
	if len(rec.calls) != 3 {
		t.Fatalf("%d go test children ran, want exactly 3", len(rec.calls))
	}
	if len(phase.Batches) != len(rec.calls) {
		t.Fatalf("the phase reports %d batches, want the %d that ran", len(phase.Batches), len(rec.calls))
	}

	var ran []string
	for i, call := range rec.calls {
		if !slices.Equal(phase.Batches[i].Command, call) {
			t.Errorf("batch %d reports %v, and %v ran", i, phase.Batches[i].Command, call)
		}
		first := slices.IndexFunc(call, func(word string) bool { return strings.HasPrefix(word, "./") })
		if first < 0 {
			t.Fatalf("batch %d names no package: %v", i, call)
		}
		if size := len(call) - first; size > unitBatchSize {
			t.Errorf("batch %d holds %d packages, want at most %d", i, size, unitBatchSize)
		}
		ran = append(ran, call[first:]...)
	}
	if !slices.Equal(ran, packages) {
		t.Errorf("the batches ran %v, want each of %v once", ran, packages)
	}
}

// VALIDATES: a red batch leaves the later ones running, makes the phase red,
// and every package that did not pass is named in the report and its summary,
// across batches: a failed test, a failed build, and a package `go test` never
// answered for.
// PREVENTS: a later green batch hiding an earlier red one, and a summary that
// says only that the unit phase failed.
func TestARedUnitBatchStopsNothingAndNamesItsPackages(t *testing.T) {
	run, packages := unitFixture(t, 2*unitBatchSize+1)
	failed := packages[0]
	unbuilt := packages[1]
	silent := packages[unitBatchSize]
	calls := 0
	run.Run = func(argv, _ []string, tally io.Writer) int {
		calls++
		code := 0
		for _, word := range argv {
			if !strings.HasPrefix(word, "./") {
				continue
			}
			line := goTestLine("ok  ", word, "\t0.010s")
			switch word {
			case failed:
				line, code = "--- FAIL: TestX (0.00s)\nFAIL\n"+goTestLine("FAIL", word, "\t0.010s"), 1
			case unbuilt:
				line, code = goTestLine("FAIL", word, " [build failed]"), 1
			case silent:
				line, code = "", 2
			}
			if _, err := io.WriteString(tally, line); err != nil {
				t.Errorf("write the tally: %v", err)
			}
		}
		return code
	}

	phase, err := run.unitPhase(nil)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 3 {
		t.Errorf("%d batches ran, want 3: a red batch must not stop the later ones", calls)
	}
	if phase.Code != 1 {
		t.Errorf("the phase answers %d, want 1, the first red batch's code", phase.Code)
	}
	want := []string{failed, unbuilt, silent}
	if !slices.Equal(phase.failedPackages(), want) {
		t.Errorf("the phase names %v as failed, want exactly %v", phase.failedPackages(), want)
	}

	report := AllTestsReport{Planned: []string{unitPhaseName}}
	report.add(phase)
	if !slices.Equal(report.Failed, []string{unitPhaseName}) {
		t.Errorf("the failed phases are %v, want exactly [%s]", report.Failed, unitPhaseName)
	}
	line := "FAILED PACKAGES in " + unitPhaseName + ": " + strings.Join(want, ", ") + "\n"
	if text := report.Text(); !strings.Contains(text, line) {
		t.Errorf("the summary lacks %q:\n%s", line, text)
	}
}

// VALIDATES: a red batch whose every package answered `ok` names the whole
// batch, because the go command failed for a reason no package line carries.
// PREVENTS: a red phase that names no package at all.
func TestARedUnitBatchWithNoFailedPackageNamesTheBatch(t *testing.T) {
	run, packages := unitFixture(t, 2)
	run.Run = func(argv, _ []string, tally io.Writer) int {
		for _, word := range argv {
			if !strings.HasPrefix(word, "./") {
				continue
			}
			if _, err := io.WriteString(tally, goTestLine("ok  ", word, "\t(cached)")); err != nil {
				t.Errorf("write the tally: %v", err)
			}
		}
		return 1
	}

	phase, err := run.unitPhase(nil)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(phase.failedPackages(), packages) {
		t.Errorf("the phase names %v, want the whole batch %v", phase.failedPackages(), packages)
	}
}

// VALIDATES: over this tree the rule finds packages, every one exists, and
// every host exclusion hides a Linux-only test file and says why.
// PREVENTS: a derivation that silently answers nothing, and an exclusion kept
// after the package it names is gone.
func TestGuestUnitPackagesAreTheOnesTheGuestAddsTo(t *testing.T) {
	root := treeRoot(t)
	tags, err := testintegrationspec.IntegrationTags(root)
	if err != nil {
		t.Fatal(err)
	}
	packages, err := guestUnitPackages(root, tags)
	if err != nil {
		t.Fatal(err)
	}
	if len(packages) == 0 {
		t.Fatal("the rule found no package, so the guest's unit phase would run nothing")
	}
	for _, pkg := range packages {
		if _, err := os.Stat(filepath.Join(root, pkg)); err != nil {
			t.Errorf("the unit phase names %s: %v", pkg, err)
		}
	}

	files, err := buildtag.TestFiles(root)
	if err != nil {
		t.Fatal(err)
	}
	for pattern, reason := range hostTestPackages {
		if strings.TrimSpace(reason) == "" {
			t.Errorf("hostTestPackages gives no reason for %s", pattern)
		}
		hides := slices.ContainsFunc(files, func(file buildtag.TestFile) bool {
			return file.Needs(linuxTag) && covered(file.Dir, []string{pattern})
		})
		if !hides {
			t.Errorf("hostTestPackages names %s, which holds no Linux-only test file; delete the entry", pattern)
		}
	}
}
