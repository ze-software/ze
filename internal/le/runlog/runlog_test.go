// Related: runlog.go -- the two answers these cases drive from their entry point
//
// VALIDATES: the lines a reader of a failed run needs first are the lines these
// functions return, and the limit is honored.
// PREVENTS: a summary that renders a whole log, and a numbering that points at
// the wrong line of it.

package runlog

import (
	"strings"
	"testing"
)

// testLog is one go test run: two packages passing, one failing, and a panic.
const testLog = `ok  	github.com/ze-software/ze/internal/core/env	0.012s
--- FAIL: TestEAPIdentity (0.00s)
    eap_test.go:41: identity was empty
FAIL	github.com/ze-software/ze/internal/core/eap	0.310s
ok  	github.com/ze-software/ze/internal/core/textbuf	0.004s
panic: send on closed channel
`

func TestTheFailureLinesCarryTheLineTheyCameFrom(t *testing.T) {
	lines, err := Key(strings.NewReader(testLog), 10)
	if err != nil {
		t.Fatalf("read the log: %v", err)
	}

	want := []string{
		"2:--- FAIL: TestEAPIdentity (0.00s)",
		"4:FAIL\tgithub.com/ze-software/ze/internal/core/eap\t0.310s",
		"6:panic: send on closed channel",
	}
	if len(lines) != len(want) {
		t.Fatalf("the log answered %d key lines, want %d:\n%s", len(lines), len(want), strings.Join(lines, "\n"))
	}
	for index := range want {
		if lines[index] != want[index] {
			t.Errorf("key line %d is %q, want %q", index, lines[index], want[index])
		}
	}
}

// TestAPassingRunHasNoKeyLines states what an empty answer means. A caller that
// read it as "the run passed" would be right here and wrong for a run that
// failed without writing a line of that shape, so the verdict stays the exit
// code's to give.
func TestAPassingRunHasNoKeyLines(t *testing.T) {
	lines, err := Key(strings.NewReader("ok  	github.com/ze-software/ze/internal/core/env	0.012s\n"), 10)
	if err != nil {
		t.Fatalf("read the log: %v", err)
	}
	if len(lines) != 0 {
		t.Errorf("a passing run answered %d key lines, want none:\n%s", len(lines), strings.Join(lines, "\n"))
	}
}

func TestTheLimitStopsTheScan(t *testing.T) {
	lines, err := Key(strings.NewReader(testLog), 2)
	if err != nil {
		t.Fatalf("read the log: %v", err)
	}
	if len(lines) != 2 {
		t.Fatalf("a limit of 2 answered %d lines:\n%s", len(lines), strings.Join(lines, "\n"))
	}
}

// TestTheHeadIsTheFirstLinesUnnumbered covers the lint stage, whose findings
// start at the first line of its log.
func TestTheHeadIsTheFirstLinesUnnumbered(t *testing.T) {
	lines, err := Head(strings.NewReader(testLog), 2)
	if err != nil {
		t.Fatalf("read the log: %v", err)
	}
	if len(lines) != 2 {
		t.Fatalf("the head answered %d lines, want 2:\n%s", len(lines), strings.Join(lines, "\n"))
	}
	if lines[1] != "--- FAIL: TestEAPIdentity (0.00s)" {
		t.Errorf("the second head line is %q, want it unnumbered", lines[1])
	}
}

// TestALastLineWithNoNewlineIsALine covers a log whose writer was killed
// mid-line, which is what a broken slot leaves behind.
func TestALastLineWithNoNewlineIsALine(t *testing.T) {
	lines, err := Key(strings.NewReader("ok  	one	0.1s\npanic: killed"), 10)
	if err != nil {
		t.Fatalf("read the log: %v", err)
	}
	if len(lines) != 1 || lines[0] != "2:panic: killed" {
		t.Errorf("the truncated log answered %v, want the panic as line 2", lines)
	}
}

// TestAnEmptyLogAnswersNothing states that no line is invented for a job that
// wrote nothing, which is what a job refused before it started leaves.
func TestAnEmptyLogAnswersNothing(t *testing.T) {
	lines, err := Key(strings.NewReader(""), 10)
	if err != nil {
		t.Fatalf("read the log: %v", err)
	}
	if len(lines) != 0 {
		t.Errorf("an empty log answered %v", lines)
	}
	head, err := Head(strings.NewReader(""), 10)
	if err != nil {
		t.Fatalf("read the log: %v", err)
	}
	if len(head) != 0 {
		t.Errorf("an empty log answered the head %v", head)
	}
}

// TestFailedTestsNamesEachTopLevelFailureOnce drives FailedTests over a log
// that holds a passing package, a failing test with a failing subtest, the
// same test failing on a second -count run, a test whose failure line carries
// no elapsed time, and a panic. Each top-level test is named once, in the
// order the log first names it, and no subtest or other line is taken for one.
func TestFailedTestsNamesEachTopLevelFailureOnce(t *testing.T) {
	log := `ok  	github.com/ze-software/ze/internal/core/env	0.012s
=== RUN   TestCommitScript
--- FAIL: TestCommitScript (0.02s)
    --- FAIL: TestCommitScript/refuses_a_directory (0.00s)
        script_test.go:12: wanted a refusal
--- FAIL: TestReviewPin (1.10s)
--- FAIL: TestCommitScript (0.01s)
--- FAIL: TestBare
FAIL	github.com/ze-software/ze/internal/le/commit	1.310s
panic: send on closed channel
`
	names, err := FailedTests(strings.NewReader(log))
	if err != nil {
		t.Fatalf("read the log: %v", err)
	}
	want := []string{"TestCommitScript", "TestReviewPin", "TestBare"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Errorf("FailedTests answered %v, want %v", names, want)
	}
}

// TestFailedTestsOfAPassingLogIsEmpty states that a log with no failure line
// answers no name, so a caller can refuse rather than judge nothing.
func TestFailedTestsOfAPassingLogIsEmpty(t *testing.T) {
	names, err := FailedTests(strings.NewReader("ok  	one	0.1s\nPASS\n"))
	if err != nil {
		t.Fatalf("read the log: %v", err)
	}
	if len(names) != 0 {
		t.Errorf("a passing log answered %v", names)
	}
}

func TestPackageCounterMatchesPackageResultsAcrossChunkBoundaries(t *testing.T) {
	log := "ok  \tgithub.com/ze-software/ze/internal/core/env\t0.012s\n" +
		"ok  \tgithub.com/ze-software/ze/internal/core/empty\t0.001s [no tests to run]\n" +
		"?   \tgithub.com/ze-software/ze/internal/core/notest\t[no test files]\n" +
		"ok  \tgithub.com/ze-software/ze/internal/core/cached\t(cached)\n" +
		"FAIL\tgithub.com/ze-software/ze/internal/core/eap\t0.310s\n"

	want, err := PackageResults(strings.NewReader(log))
	if err != nil {
		t.Fatalf("PackageResults: %v", err)
	}
	var counter PackageCounter
	for i := 0; i < len(log); i += 7 {
		end := min(i+7, len(log))
		if _, err := counter.Write([]byte(log[i:end])); err != nil {
			t.Fatalf("counter.Write: %v", err)
		}
	}
	if err := counter.Close(); err != nil {
		t.Fatalf("counter.Close: %v", err)
	}
	got := counter.Counts()
	if got != want {
		t.Fatalf("counter.Counts() = %+v, want %+v", got, want)
	}
	if got.Passed != 2 || got.NoTest != 2 || got.Failed != 1 || got.Cached != 1 {
		t.Fatalf("unexpected counts breakdown: %+v", got)
	}
	notFailed := counter.NotFailedPackages()
	if len(notFailed) != 4 {
		t.Fatalf("NotFailedPackages() = %v, want 4 packages", notFailed)
	}
}
