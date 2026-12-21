// VALIDATES: the push check record survives a write and a read unchanged,
// refuses a file it did not write, and the push-check= line names each state,
// the verdict of an ancestor of the pushed commit included.
// PREVENTS: an absent or malformed record read as a verdict, and a verdict
// about one commit printed as the verdict about the commit a push publishes.
package pushrecord

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	judged = "1111111111111111111111111111111111111111"
	pushed = "2222222222222222222222222222222222222222"
)

var at = time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

func TestRecordRoundTrip(t *testing.T) {
	root := t.TempDir()
	written, err := New(judged, judged, false, VerdictRed, 41, 2, 1, at)
	if err != nil {
		t.Fatal(err)
	}
	if err := Write(root, written); err != nil {
		t.Fatal(err)
	}
	read, err := Read(root)
	if err != nil {
		t.Fatal(err)
	}
	if read.Text() != written.Text() {
		t.Errorf("read\n%s\nwrote\n%s", read.Text(), written.Text())
	}
	if read.Commit() != judged || read.Clean() || read.Verdict() != VerdictRed || read.Reds() != 2 {
		t.Errorf("read %+v, want commit %s, uncommitted changes, red with 2 red stages", read, judged)
	}
	entries, err := os.ReadDir(filepath.Dir(filepath.Join(root, filepath.FromSlash(Path))))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("the write left %d files beside the record, want the record alone: a staging file stayed", len(entries))
	}
}

func TestAbsentRecordIsNotExist(t *testing.T) {
	if _, err := Read(t.TempDir()); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("absent record: err = %v, want os.ErrNotExist", err)
	}
}

func TestMalformedRecordIsRefused(t *testing.T) {
	good, err := New(judged, judged, true, VerdictClean, 3, 0, 0, at)
	if err != nil {
		t.Fatal(err)
	}
	text := good.Text()
	cases := map[string]string{
		"empty":         "",
		"missing key":   strings.Replace(text, "stages=3\n", "", 1),
		"duplicate key": text + "verdict=clean\n",
		"unknown tree":  strings.Replace(text, "working-tree=clean", "working-tree=maybe", 1),
		"short commit":  strings.Replace(text, judged, "1111111", 1),
		"short end":     strings.Replace(text, "end-commit="+judged, "end-commit=1111111", 1),
		"clean but red": strings.Replace(text, "red-stages=0", "red-stages=1", 1),
		"not a number":  strings.Replace(text, "stages=3", "stages=three", 1),
	}
	for name, content := range cases {
		if _, err := Parse(content); !errors.Is(err, ErrMalformed) {
			t.Errorf("%s: err = %v, want ErrMalformed", name, err)
		}
	}
	if _, err := New(judged, judged, true, VerdictRed, 3, 0, 0, at); !errors.Is(err, ErrMalformed) {
		t.Errorf("a red verdict with no red stage: err = %v, want ErrMalformed", err)
	}
}

func TestLineNamesEachState(t *testing.T) {
	cases := []struct {
		name    string
		record  func(root string)
		target  string
		want    []string
		wantNot []string
	}{
		{"no record", func(string) {}, pushed,
			[]string{"NOT RUN on 222222222222", "no push check is recorded", "run: ./le push check"}, nil},
		{"another commit", write(true, VerdictClean, 0), pushed,
			[]string{"NOT RUN on 222222222222 (last run on 111111111111)", "run: ./le push check"}, []string{"CLEAN"}},
		{"clean at the target", write(true, VerdictClean, 0), judged,
			[]string{"CLEAN at 111111111111"}, []string{"uncommitted", "NOT RUN"}},
		{"clean with uncommitted changes", write(false, VerdictClean, 0), judged,
			[]string{"CLEAN at 111111111111 (working tree had uncommitted changes)"}, nil},
		{"red at the target", write(true, VerdictRed, 2), judged,
			[]string{"RED at 111111111111 (2 stage(s)", "run: ./le push check"}, []string{"CLEAN"}},
		{"unreadable record", func(root string) {
			path := filepath.Join(root, filepath.FromSlash(Path))
			if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("garbage\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}, judged, []string{"NOT RUN on 111111111111", "could not be read", "run: ./le push check"}, []string{"CLEAN", "RED"}},
	}
	for _, current := range cases {
		root := t.TempDir()
		current.record(root)
		line := Line(root, current.target)
		for _, want := range current.want {
			if !strings.Contains(line, want) {
				t.Errorf("%s: line %q does not hold %q", current.name, line, want)
			}
		}
		for _, refused := range current.wantNot {
			if strings.Contains(line, refused) {
				t.Errorf("%s: line %q holds %q", current.name, line, refused)
			}
		}
	}
}

// write answers a function that writes one record into a root.
func write(clean bool, verdict Verdict, reds int) func(root string) {
	return func(root string) {
		record, err := New(judged, judged, clean, verdict, 5, reds, 0, at)
		if err != nil {
			panic("BUG: test record: " + err.Error())
		}
		if err := Write(root, record); err != nil {
			panic("BUG: test record write: " + err.Error())
		}
	}
}

// TestRecordKeepsTheCommitHeadMovedTo proves a run HEAD moved under is recorded
// about the commit it started on, with the commit HEAD ended on beside it.
func TestRecordKeepsTheCommitHeadMovedTo(t *testing.T) {
	root := t.TempDir()
	written, err := New(judged, pushed, true, VerdictClean, 5, 0, 0, at)
	if err != nil {
		t.Fatal(err)
	}
	if err := Write(root, written); err != nil {
		t.Fatal(err)
	}
	read, err := Read(root)
	if err != nil {
		t.Fatal(err)
	}
	if read.Commit() != judged || read.EndCommit() != pushed {
		t.Errorf("read start %s and end %s, want %s and %s", read.Commit(), read.EndCommit(), judged, pushed)
	}
	for _, want := range []string{"start-commit=" + judged + "\n", "end-commit=" + pushed + "\n"} {
		if !strings.Contains(read.Text(), want) {
			t.Errorf("the record does not hold %q:\n%s", want, read.Text())
		}
	}
	want := "CLEAN at 111111111111 (HEAD moved to 222222222222 during the run, " +
		"so its stages may have read content that is not in 111111111111); run: ./le push check"
	if line := Line(root, judged); line != want {
		t.Errorf("line %q, want %q", line, want)
	}
}

// TestLineNamesTheJudgedAncestor proves a push of a commit made after the check
// is told which ancestor was judged and what it found, and never that the
// pushed commit itself was judged. A commit on another line of history is not
// an ancestor, so its verdict is not printed.
func TestLineNamesTheJudgedAncestor(t *testing.T) {
	root := t.TempDir()
	repositoryGit(t, root, "init", "-q")
	tree := repositoryGit(t, root, "write-tree")
	start := repositoryGit(t, root, "commit-tree", tree, "-m", "start")
	next := repositoryGit(t, root, "commit-tree", tree, "-p", start, "-m", "next")
	unrelated := repositoryGit(t, root, "commit-tree", tree, "-m", "unrelated")

	opening := "NOT RUN on " + short(next) + ", only on its ancestor " + short(start) + ": "
	moved := "HEAD moved to " + short(next) + " during the run, so its stages may have read content that is not in " + short(start)
	cases := []struct {
		name    string
		end     string
		clean   bool
		verdict Verdict
		reds    int
		target  string
		want    string
	}{
		{"clean ancestor", start, true, VerdictClean, 0, next,
			opening + "CLEAN; run: ./le push check"},
		{"clean ancestor, HEAD moved to the target", next, true, VerdictClean, 0, next,
			opening + "CLEAN (" + moved + "); run: ./le push check"},
		{"red ancestor, HEAD moved, dirty tree", next, false, VerdictRed, 2, next,
			opening + "RED (2 stage(s), " + moved + ", working tree had uncommitted changes); " +
				"fix each red that is left, then run: ./le push check"},
		{"not an ancestor", start, true, VerdictClean, 0, unrelated,
			"NOT RUN on " + short(unrelated) + " (last run on " + short(start) + "); run: ./le push check"},
	}
	for _, current := range cases {
		record, err := New(start, current.end, current.clean, current.verdict, 5, current.reds, 0, at)
		if err != nil {
			t.Fatalf("%s: %v", current.name, err)
		}
		if err := Write(root, record); err != nil {
			t.Fatalf("%s: %v", current.name, err)
		}
		if line := Line(root, current.target); line != current.want {
			t.Errorf("%s: line\n%q, want\n%q", current.name, line, current.want)
		}
	}
}

// TestLineSaysTheAncestryIsUnknown proves a git that cannot answer is not read
// as "not an ancestor": the repository holds neither commit.
func TestLineSaysTheAncestryIsUnknown(t *testing.T) {
	root := t.TempDir()
	repositoryGit(t, root, "init", "-q")
	write(true, VerdictClean, 0)(root)
	line := Line(root, pushed)
	for _, want := range []string{
		"NOT RUN on 222222222222 (last run on 111111111111)",
		"whether 111111111111 is an ancestor could not be read: ", "; run: ./le push check",
	} {
		if !strings.Contains(line, want) {
			t.Errorf("line %q does not hold %q", line, want)
		}
	}
	if strings.Contains(line, "CLEAN") {
		t.Errorf("line %q prints the verdict of a commit nobody showed to be an ancestor", line)
	}
}

// repositoryGit runs one git command in a fixture repository and answers its
// trimmed output, with an author of its own so the runner needs none.
func repositoryGit(t *testing.T, root string, args ...string) string {
	t.Helper()
	command := exec.CommandContext(t.Context(), "git", args...) //nolint:gosec // fixed fixture commands
	command.Dir = root
	command.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, output)
	}
	return strings.TrimSpace(string(output))
}
