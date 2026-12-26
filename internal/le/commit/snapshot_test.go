package commit

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestTheCommitCarriesThePreparedContentAndNotAConcurrentSessionsEdit prepares
// a commit with `Create`, lets a second session move HEAD, stage a path of its
// own and edit the file this commit names, and then runs the generated script.
//
// VALIDATES: the script commits the blob each named path held when the commit
// was PREPARED, from an index of its own, so its population is what it names
// and its content is what its author saw.
// PREVENTS: the eight rows of
// plan/journal/concurrent-session-corruption.md. `git add -f -- <path>` took
// the WORKING TREE at the moment the script ran, so an edit that arrived after
// the commit was prepared went to main under somebody else's subject: commit
// 0e72b398f2 alone carried a second session's isolated-CPU work and half of a
// third session's two-file change, which left main unable to compile. The
// staged-file guard could not see either one, because both edits sat in files
// the commit legitimately named.
func TestTheCommitCarriesThePreparedContentAndNotAConcurrentSessionsEdit(t *testing.T) {
	root := newCommitRepository(t)
	t.Setenv("CLAUDE_CODE_SESSION_ID", "prepared-content-fixture")
	configureCommitAuthor(t, root)
	writeCommitFixture(t, root, "mine.txt", "the author wrote this\n")

	prepared, err := Create(root, &Options{
		Subject: "carry the prepared content", Files: []string{"mine.txt"},
	})
	if err != nil {
		t.Fatal(err)
	}

	// A second session, between the preparation and the run: it commits work of
	// its own, stages another path, and edits the file this commit names.
	writeCommitFixture(t, root, "peer.txt", "peer work\n")
	runCommitGit(t, root, "add", "--", "peer.txt")
	runCommitGit(t, root, "commit", "-q", "-m", "peer commit")
	writeCommitFixture(t, root, "foreign.txt", "staged by a peer\n")
	runCommitGit(t, root, "add", "--", "foreign.txt")
	writeCommitFixture(t, root, "mine.txt", "the author wrote this\nand a second session added this\n")
	// A dirty tracked path this commit does not name. The drift note must not
	// mention it: the first commit through this route reported 190 such paths,
	// nine of which were its own, and a note nobody can read is not a note.
	writeCommitFixture(t, root, "tracked.txt", "a third session is mid-edit here\n")

	output := runCommitScript(t, root, prepared.Script)

	if content := runCommitGitOutput(t, root, "show", "HEAD:mine.txt"); content != "the author wrote this\n" {
		t.Fatalf("the commit carried the other session's edit: %q\n%s", content, output)
	}
	// The population to assert is what Create PREPARED. The peer's staged path
	// is not in it.
	names := strings.Fields(runCommitGitOutput(t, root, "show", "--name-only", "--format=", "HEAD"))
	want := append([]string{}, prepared.Added...)
	slices.Sort(names)
	slices.Sort(want)
	if !slices.Equal(names, want) {
		t.Fatalf("the commit population = %q, want the prepared %q\n%s", names, want, output)
	}
	if parent := strings.TrimSpace(runCommitGitOutput(t, root, "log", "--format=%s", "-n", "1", "HEAD^")); parent != "peer commit" {
		t.Fatalf("the commit did not build on the peer commit: parent subject = %q", parent)
	}
	if content := runCommitGitOutput(t, root, "show", "HEAD:peer.txt"); content != "peer work\n" {
		t.Fatalf("the peer commit was reverted: peer.txt = %q", content)
	}

	// The other session's edit is untouched, and is theirs to commit.
	onDisk, err := os.ReadFile(filepath.Join(root, "mine.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(onDisk) != "the author wrote this\nand a second session added this\n" {
		t.Fatalf("the run changed the working tree: mine.txt = %q", onDisk)
	}
	// The shared index is left holding the peer's staged path and nothing of
	// this commit's, so the next session's `git status` reads as it should.
	if staged := strings.Fields(runCommitGitOutput(t, root, "diff", "--cached", "--name-only")); !slices.Equal(staged, []string{"foreign.txt"}) {
		t.Fatalf("shared index after the run = %q, want only the peer's staged path", staged)
	}
	if !strings.Contains(output, "these paths changed on disk after this commit was prepared") ||
		!strings.Contains(output, "mine.txt") {
		t.Fatalf("the run did not report the drift it left behind:\n%s", output)
	}
	if strings.Contains(output, "tracked.txt") {
		t.Fatalf("the drift note named a path this commit does not carry:\n%s", output)
	}
}

// TestABlockLeavesTheSharedIndexAloneWhenItsCommitFails asserts the failure
// path stages nothing, which the private index gives for free.
//
// VALIDATES: nothing in a block writes the shared index before `git commit`
// succeeds.
// PREVENTS: the deadlock of 2026-08-30
// (plan/journal/concurrent-session-corruption.md). A block that stages into the
// shared index and then fails leaves paths staged that only `git restore
// --staged` clears, and no agent may run it, so both sessions stop and the
// owner is reached.
func TestABlockLeavesTheSharedIndexAloneWhenItsCommitFails(t *testing.T) {
	root := newCommitRepository(t)
	t.Setenv("CLAUDE_CODE_SESSION_ID", "failed-block-fixture")
	configureCommitAuthor(t, root)
	writeCommitFixture(t, root, "mine.txt", "mine\n")

	prepared, err := Create(root, &Options{
		Subject: "a commit whose message goes missing", Files: []string{"mine.txt"},
	})
	if err != nil {
		t.Fatal(err)
	}
	writeCommitFixture(t, root, "foreign.txt", "staged by a peer\n")
	runCommitGit(t, root, "add", "--", "foreign.txt")
	head := strings.TrimSpace(runCommitGitOutput(t, root, "rev-parse", "HEAD"))
	if err := os.Remove(filepath.Join(root, filepath.FromSlash(prepared.Message))); err != nil {
		t.Fatal(err)
	}

	command := exec.CommandContext(t.Context(), "bash", filepath.Join(root, filepath.FromSlash(prepared.Script)))
	command.Dir = root
	output, err := command.CombinedOutput()
	if err == nil {
		t.Fatalf("the block committed with no message file: %s", output)
	}
	if staged := strings.Fields(runCommitGitOutput(t, root, "diff", "--cached", "--name-only")); !slices.Equal(staged, []string{"foreign.txt"}) {
		t.Fatalf("the failed block changed the shared index: staged = %q", staged)
	}
	if now := strings.TrimSpace(runCommitGitOutput(t, root, "rev-parse", "HEAD")); now != head {
		t.Fatal("the failed block moved HEAD")
	}
}

// TestATwoBlockScriptCommitsEachBlockFromItsOwnIndex runs the shape a spec
// closure runs: one script, two commits, the second one a removal.
//
// VALIDATES: `append` still works, each block seeds its index from the HEAD its
// own commit will build on, and a removal reaches the commit without `git rm`.
// PREVENTS: a two-commit closure whose second block commits the first block's
// tree. What a removal does to the working-tree copy is proved separately, by
// TestAClosureLeavesNoSpecBehind and the removal tests below it.
func TestATwoBlockScriptCommitsEachBlockFromItsOwnIndex(t *testing.T) {
	root := newCommitRepository(t)
	t.Setenv("CLAUDE_CODE_SESSION_ID", "two-block-fixture")
	configureCommitAuthor(t, root)
	writeCommitFixture(t, root, "first.txt", "first block\n")

	first, err := Create(root, &Options{
		Subject: "the first block", Files: []string{"first.txt"},
	})
	if err != nil {
		t.Fatal(err)
	}
	second, err := Create(root, &Options{
		Subject: "the second block removes a file", Remove: []string{"tracked.txt"},
		Append: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if second.Script != first.Script {
		t.Fatalf("append wrote a second script: %s and %s", first.Script, second.Script)
	}

	output := runCommitScript(t, root, first.Script)

	subjects := strings.Fields(runCommitGitOutput(t, root, "log", "--format=%f", "-n", "2"))
	if !slices.Equal(subjects, []string{"the-second-block-removes-a-file", "the-first-block"}) {
		t.Fatalf("the script made %q\n%s", subjects, output)
	}
	if code, _ := gitExit(root, "cat-file", "-e", "HEAD:tracked.txt"); code == 0 {
		t.Fatal("the removal did not reach the commit")
	}
	if content := runCommitGitOutput(t, root, "show", "HEAD^:first.txt"); content != "first block\n" {
		t.Fatalf("the first block's content = %q", content)
	}
	if staged := strings.TrimSpace(runCommitGitOutput(t, root, "diff", "--cached", "--name-only")); staged != "" {
		t.Fatalf("the run left the shared index staged: %q", staged)
	}
}

// TestSnapshotRefusesAPathGitStagedNothingFor drives checkSnapshot from the
// verdict it must fail closed on.
//
// VALIDATES: an entry git did not write for a named path is an error, never an
// entry silently missing from the script.
// PREVENTS: a commit whose block NAMES a path and carries no content for it,
// which reads in `git log` as the path being unchanged.
func TestSnapshotRefusesAPathGitStagedNothingFor(t *testing.T) {
	t.Parallel()
	entries, err := checkSnapshot([]string{"a.txt", "b.txt"},
		"100644 0000000000000000000000000000000000000000 0\ta.txt\x00")
	if err == nil {
		t.Fatalf("checkSnapshot accepted a missing entry: %q", entries)
	}
	if !strings.Contains(err.Error(), "b.txt") {
		t.Fatalf("the refusal does not name the path: %v", err)
	}
	if _, err := checkSnapshot([]string{"a.txt"},
		"100644 0000000000000000000000000000000000000000 0\t\"a\\tb.txt\"\x00"); err == nil {
		t.Fatal("checkSnapshot accepted an entry for a path this commit does not name")
	}
}

func configureCommitAuthor(t *testing.T, root string) {
	t.Helper()
	runCommitGit(t, root, "config", "user.email", "t@t")
	runCommitGit(t, root, "config", "user.name", "t")
	runCommitGit(t, root, "config", "commit.gpgsign", "false")
}

func runCommitScript(t *testing.T, root, script string) string {
	t.Helper()
	command := exec.CommandContext(t.Context(), "bash", filepath.Join(root, filepath.FromSlash(script)))
	command.Dir = root
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("the generated script failed: %v: %s", err, output)
	}
	return string(output)
}

// TestAPreparedBlobSurvivesAnOrdinaryGC validates A-2 of
// spec-commit-stages-in-a-private-index (closed): the snapshot blob `create`
// writes is unreferenced until the script commits it, so a collection between
// preparation and the run is the one thing that could lose it.
//
// The method is both collections. `git gc` with its default expiry keeps a
// young unreachable object, so the script still commits the prepared content.
// `git gc --prune=now` does collect it, and then the script must fail over the
// missing object with HEAD and the shared index untouched.
//
// VALIDATES: a prepared script survives the collection git runs on its own,
// and fails closed under the one that removes its blob.
// PREVENTS: a script prepared before a collection committing a tree that lacks
// its path, or failing after it has moved HEAD.
func TestAPreparedBlobSurvivesAnOrdinaryGC(t *testing.T) {
	t.Run("default expiry", func(t *testing.T) {
		root := newCommitRepository(t)
		t.Setenv("CLAUDE_CODE_SESSION_ID", "gc-default-fixture")
		configureCommitAuthor(t, root)
		writeCommitFixture(t, root, "mine.txt", "prepared before the collection\n")
		prepared, err := Create(root, &Options{Subject: "survive a gc", Files: []string{"mine.txt"}})
		if err != nil {
			t.Fatal(err)
		}
		runCommitGit(t, root, "gc", "-q")

		output := runCommitScript(t, root, prepared.Script)
		if content := runCommitGitOutput(t, root, "show", "HEAD:mine.txt"); content != "prepared before the collection\n" {
			t.Fatalf("after git gc the commit carried %q\n%s", content, output)
		}
	})
	t.Run("prune now", func(t *testing.T) {
		root := newCommitRepository(t)
		t.Setenv("CLAUDE_CODE_SESSION_ID", "gc-prune-fixture")
		configureCommitAuthor(t, root)
		writeCommitFixture(t, root, "mine.txt", "prepared before the collection\n")
		prepared, err := Create(root, &Options{Subject: "lose the blob", Files: []string{"mine.txt"}})
		if err != nil {
			t.Fatal(err)
		}
		// The working tree moves on, so no index or file still names the blob.
		writeCommitFixture(t, root, "mine.txt", "edited after preparation\n")
		runCommitGit(t, root, "gc", "-q", "--prune=now")
		head := strings.TrimSpace(runCommitGitOutput(t, root, "rev-parse", "HEAD"))
		indexBefore := runCommitGitOutput(t, root, "ls-files", "-s")

		command := exec.CommandContext(t.Context(), "bash", filepath.Join(root, filepath.FromSlash(prepared.Script)))
		command.Dir = root
		output, err := command.CombinedOutput()
		if err == nil {
			t.Fatalf("the script committed with its snapshot blob collected:\n%s", output)
		}
		// The failure must be the missing blob, not some other refusal that would
		// pass this test for the wrong reason. `update-index --index-info`
		// accepts an entry whose object is gone; `git commit` is what refuses to
		// write the tree, measured 2026-10-07, and it still refuses before HEAD
		// or the shared index moves.
		if !strings.Contains(string(output), "invalid object") ||
			!strings.Contains(string(output), "'mine.txt'") {
			t.Fatalf("the script failed, but not over the collected blob:\n%s", output)
		}
		if now := strings.TrimSpace(runCommitGitOutput(t, root, "rev-parse", "HEAD")); now != head {
			t.Fatalf("the failed script moved HEAD:\n%s", output)
		}
		if indexAfter := runCommitGitOutput(t, root, "ls-files", "-s"); indexAfter != indexBefore {
			t.Fatalf("the failed script changed the shared index:\nbefore %s\nafter %s", indexBefore, indexAfter)
		}
	})
}

// TestAPeerStagedEntryForANamedPathIsResetToTheCommit settles A-3 of
// spec-commit-stages-in-a-private-index (closed) for the case the other tests
// leave open: a peer has staged THIS block's path in the shared index.
//
// The method is a peer `git add` of the named path with its own content after
// preparation, then the run. The repair rewrites the shared index entry for
// every named path to what was committed, so the peer's staged ENTRY is
// replaced; its CONTENT is what the peer staged from the working tree, and the
// working tree is never written, so it stays on disk and the drift note names
// the path.
//
// VALIDATES: the committed content is the prepared one, the shared index agrees
// with HEAD for the path afterwards, and the peer's content is still on disk
// and reported.
// PREVENTS: an unannounced loss of a peer's edit to a path both sessions name.
func TestAPeerStagedEntryForANamedPathIsResetToTheCommit(t *testing.T) {
	root := newCommitRepository(t)
	t.Setenv("CLAUDE_CODE_SESSION_ID", "same-path-fixture")
	configureCommitAuthor(t, root)
	writeCommitFixture(t, root, "shared.txt", "the author's content\n")
	prepared, err := Create(root, &Options{Subject: "carry shared.txt", Files: []string{"shared.txt"}})
	if err != nil {
		t.Fatal(err)
	}
	writeCommitFixture(t, root, "shared.txt", "the peer's content\n")
	runCommitGit(t, root, "add", "--", "shared.txt")

	output := runCommitScript(t, root, prepared.Script)

	if content := runCommitGitOutput(t, root, "show", "HEAD:shared.txt"); content != "the author's content\n" {
		t.Fatalf("the commit carried %q, want the prepared content\n%s", content, output)
	}
	if staged := strings.TrimSpace(runCommitGitOutput(t, root, "diff", "--cached", "--name-only", "--", "shared.txt")); staged != "" {
		t.Fatalf("the shared index still differs from HEAD for shared.txt: %q", staged)
	}
	onDisk, err := os.ReadFile(filepath.Join(root, "shared.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(onDisk) != "the peer's content\n" {
		t.Fatalf("the run changed the peer's working-tree content: %q", onDisk)
	}
	if !strings.Contains(output, "these paths changed on disk after this commit was prepared") ||
		!strings.Contains(output, "shared.txt") {
		t.Fatalf("the run did not report the peer's content it left on disk:\n%s", output)
	}
}

// removalFixture prepares a one-block commit removing tracked.txt, the path
// newCommitRepository commits, and answers the prepared commit.
func removalFixture(t *testing.T, session string) (string, Prepared) {
	t.Helper()
	root := newCommitRepository(t)
	t.Setenv("CLAUDE_CODE_SESSION_ID", session)
	configureCommitAuthor(t, root)
	prepared, err := Create(root, &Options{Subject: "remove tracked.txt", Remove: []string{"tracked.txt"}})
	if err != nil {
		t.Fatal(err)
	}
	return root, prepared
}

// TestARemovalDeletesTheWorkingTreeCopyItCommitted is AC-1 of the closed
// spec-remove-takes-the-working-tree-copy (contract: docs/contributing/committing.md,
// "What the generated script contains", step 9): the file the
// commit removed, identical to what git held, is gone from disk afterwards.
//
// PREVENTS: plan/journal/removal-leaves-the-file-on-disk.md, a closed spec left
// untracked on disk and counted as open work.
func TestARemovalDeletesTheWorkingTreeCopyItCommitted(t *testing.T) {
	root, prepared := removalFixture(t, "removal-deletes-fixture")
	output := runCommitScript(t, root, prepared.Script)
	if code, _ := gitExit(root, "cat-file", "-e", "HEAD:tracked.txt"); code == 0 {
		t.Fatalf("the removal did not reach the commit\n%s", output)
	}
	if _, err := os.Lstat(filepath.Join(root, "tracked.txt")); err == nil {
		t.Fatalf("the removed file is still on disk\n%s", output)
	}
	if status := strings.TrimSpace(runCommitGitOutput(t, root, "status", "--porcelain", "--", "tracked.txt")); status != "" {
		t.Fatalf("git status still names the removed path: %q", status)
	}
}

// TestADivergentWorkingTreeCopySurvivesTheRemoval is AC-2: a copy edited after
// preparation is not what git held, so it stays with its bytes and is named.
// MUTATION: render the deletion without the entry comparison and this goes red.
func TestADivergentWorkingTreeCopySurvivesTheRemoval(t *testing.T) {
	root, prepared := removalFixture(t, "removal-divergent-fixture")
	writeCommitFixture(t, root, "tracked.txt", "edited after preparation\n")
	output := runCommitScript(t, root, prepared.Script)
	if code, _ := gitExit(root, "cat-file", "-e", "HEAD:tracked.txt"); code == 0 {
		t.Fatal("the removal did not reach the commit")
	}
	content, err := os.ReadFile(filepath.Join(root, "tracked.txt"))
	if err != nil {
		t.Fatalf("the divergent copy was deleted: %v\n%s", err, output)
	}
	if string(content) != "edited after preparation\n" {
		t.Fatalf("the divergent copy changed: %q", content)
	}
	if !strings.Contains(output, "kept tracked.txt") {
		t.Fatalf("the run did not name the copy it kept:\n%s", output)
	}
}

// TestAModeOnlyDifferenceLeavesTheFile is AC-3: identical bytes with the
// execute bit set are a different entry to git, so the file stays.
// MUTATION: render the deletion without the entry comparison and this goes red.
func TestAModeOnlyDifferenceLeavesTheFile(t *testing.T) {
	root, prepared := removalFixture(t, "removal-mode-fixture")
	if err := os.Chmod(filepath.Join(root, "tracked.txt"), 0o755); err != nil { //nolint:gosec // the fixture needs the execute bit so the copy differs in mode only
		t.Fatal(err)
	}
	output := runCommitScript(t, root, prepared.Script)
	if _, err := os.Lstat(filepath.Join(root, "tracked.txt")); err != nil {
		t.Fatalf("a copy differing in mode only was deleted\n%s", output)
	}
	if !strings.Contains(output, "kept tracked.txt") {
		t.Fatalf("the run did not name the copy it kept:\n%s", output)
	}
}

// TestAnIdenticalCopyEarlyInALargeRemovalIsDeleted removes enough long paths
// that the captured entry lines (`_ze_removed`) outgrow a pipe's buffer, keeps
// on disk only the first path in index order, unchanged, and the second,
// edited, and runs the script.
//
// VALIDATES: a copy byte for byte equal to the removed blob is deleted however
// early its entry line sits in the capture, and a differing copy beside it is
// still kept and named.
// PREVENTS: commit da39ab438f, which kept ten identical files of its hundred.
// The comparison piped the capture from `printf` into `grep -q` under
// `set -o pipefail`; grep exits at its first match, the printf still writing
// died of SIGPIPE, and pipefail read the match as a miss. The capture here is
// far past the 64 KiB a pipe holds and the match is its first line, so the
// writer always has bytes left when grep exits, and the old pipeline goes red
// every run rather than by chance.
// MUTATION: render the comparison as `printf '%s\n' "$_ze_removed" | grep -q
// -x -F -- "$_ze_now"` again and this goes red on the first path.
func TestAnIdenticalCopyEarlyInALargeRemovalIsDeleted(t *testing.T) {
	root := newCommitRepository(t)
	t.Setenv("CLAUDE_CODE_SESSION_ID", "removal-large-capture-fixture")
	configureCommitAuthor(t, root)
	// About 580 bytes per entry line: 256 lines make a capture near 148 KiB.
	directory := "removed/" + strings.Repeat("d", 180) + "/" + strings.Repeat("e", 180)
	paths := make([]string, 0, 256)
	for index := range 256 {
		number := strconv.Itoa(1000 + index)[1:]
		path := directory + "/" + number + "-" + strings.Repeat("f", 150) + ".txt"
		writeCommitFixture(t, root, path, "removed copy "+number+"\n")
		paths = append(paths, path)
	}
	runCommitGit(t, root, "add", "--", "removed")
	runCommitGit(t, root, "commit", "-q", "-m", "the files to remove")
	prepared, err := Create(root, &Options{Subject: "remove the long paths", Remove: paths})
	if err != nil {
		t.Fatal(err)
	}
	identical, edited := paths[0], paths[1]
	for _, path := range paths[2:] {
		if err := os.Remove(filepath.Join(root, filepath.FromSlash(path))); err != nil {
			t.Fatal(err)
		}
	}
	writeCommitFixture(t, root, edited, "edited after preparation\n")
	output := runCommitScript(t, root, prepared.Script)
	if code, _ := gitExit(root, "cat-file", "-e", "HEAD:"+identical); code == 0 {
		t.Fatalf("the removal did not reach the commit\n%s", output)
	}
	if _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(identical))); err == nil {
		t.Fatalf("a copy identical to the removed blob is still on disk\n%s", output)
	}
	if strings.Contains(output, "kept "+identical) {
		t.Fatalf("the run reported an identical copy as kept:\n%s", output)
	}
	content, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(edited)))
	if err != nil {
		t.Fatalf("the differing copy was deleted: %v\n%s", err, output)
	}
	if string(content) != "edited after preparation\n" {
		t.Fatalf("the differing copy changed: %q", content)
	}
	if !strings.Contains(output, "kept "+edited) {
		t.Fatalf("the run did not name the differing copy it kept:\n%s", output)
	}
}

// TestAKeptCopyNamesTheCommandThatComparesIt removes tracked.txt after its
// copy was edited, then runs the command the note prints.
//
// VALIDATES: the note for a kept copy ends with an exact command, naming the
// landed commit, that shows the difference between the copy and the blob the
// commit removed (ai/rules/user-facing-errors.md: what, why, the command).
// PREVENTS: a note that says a file was kept and leaves the reader to work out
// how to judge it.
func TestAKeptCopyNamesTheCommandThatComparesIt(t *testing.T) {
	root, prepared := removalFixture(t, "removal-compare-fixture")
	writeCommitFixture(t, root, "tracked.txt", "edited after preparation\n")
	output := runCommitScript(t, root, prepared.Script)
	head := strings.TrimSpace(runCommitGitOutput(t, root, "rev-parse", "HEAD"))
	command := "git show " + head + "~1:tracked.txt | diff - tracked.txt"
	if !strings.Contains(output, "\n  "+command+"\n") {
		t.Fatalf("the note does not end with the compare command %q:\n%s", command, output)
	}
	compare := exec.CommandContext(t.Context(), "bash", "-c", command)
	compare.Dir = root
	// diff exits 1 when the two differ, which is the case here: any other
	// answer means the command did not run as printed.
	said, err := compare.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		t.Fatalf("the compare command did not report a difference: %v:\n%s", err, said)
	}
	if exit.ExitCode() != 1 {
		t.Fatalf("the compare command failed with exit %d:\n%s", exit.ExitCode(), said)
	}
	for _, want := range []string{"< tracked", "> edited after preparation"} {
		if !strings.Contains(string(said), want) {
			t.Fatalf("the compare command did not show %q:\n%s", want, said)
		}
	}
}

// TestARemovalOfAnAbsentPathReportsNothing is AC-4: the author already deleted
// the file, so the run succeeds and says nothing about it.
func TestARemovalOfAnAbsentPathReportsNothing(t *testing.T) {
	root, prepared := removalFixture(t, "removal-absent-fixture")
	if err := os.Remove(filepath.Join(root, "tracked.txt")); err != nil {
		t.Fatal(err)
	}
	output := runCommitScript(t, root, prepared.Script)
	// `git commit` itself prints "delete mode 100644 tracked.txt", so the
	// assertion is on this section's own report line.
	if strings.Contains(output, "kept tracked.txt") {
		t.Fatalf("the run reported a path that was already gone:\n%s", output)
	}
}

// TestAnUnreadableCopyIsKeptAndReported is AC-5, the unreadable half: a copy
// git cannot read cannot be staged, so no entry proves it is the removed
// content, and it stays. Method: the copy loses every permission bit before
// the run. Root reads through that, so the test skips as root rather than
// pass vacuously; the unstageable half below runs everywhere.
// MUTATION: render the deletion without the entry comparison and this goes red.
func TestAnUnreadableCopyIsKeptAndReported(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads a file with no permission bits, so the copy stays readable")
	}
	root, prepared := removalFixture(t, "removal-unreadable-fixture")
	copyPath := filepath.Join(root, "tracked.txt")
	if err := os.Chmod(copyPath, 0); err != nil {
		t.Fatal(err)
	}
	assertKeptAfterRemoval(t, root, prepared.Script, copyPath)
}

// TestAnUnstageableCopyIsKeptAndReported is AC-5, the unstageable half: a FIFO
// at the removed path is a file git refuses to add, so it stays and is named.
// MUTATION: render the deletion without the entry comparison and this goes red.
func TestAnUnstageableCopyIsKeptAndReported(t *testing.T) {
	root, prepared := removalFixture(t, "removal-unstageable-fixture")
	copyPath := filepath.Join(root, "tracked.txt")
	if err := os.Remove(copyPath); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(copyPath, 0o600); err != nil {
		t.Fatal(err)
	}
	assertKeptAfterRemoval(t, root, prepared.Script, copyPath)
}

// assertKeptAfterRemoval runs the removal script and asserts the commit
// removed tracked.txt from git while the copy at copyPath stayed and was named.
func assertKeptAfterRemoval(t *testing.T, root, script, copyPath string) {
	t.Helper()
	output := runCommitScript(t, root, script)
	if code, _ := gitExit(root, "cat-file", "-e", "HEAD:tracked.txt"); code == 0 {
		t.Fatalf("the removal did not reach the commit\n%s", output)
	}
	if _, err := os.Lstat(copyPath); err != nil {
		t.Fatalf("a copy git cannot stage was deleted\n%s", output)
	}
	if !strings.Contains(output, "kept tracked.txt") {
		t.Fatalf("the run did not name the copy it kept:\n%s", output)
	}
}

// TestARemovalOfAPathHeadDoesNotHoldDeletesNothing is AC-6: a path staged in
// the shared index and never committed has no captured entry, so no proof.
func TestARemovalOfAPathHeadDoesNotHoldDeletesNothing(t *testing.T) {
	root := newCommitRepository(t)
	t.Setenv("CLAUDE_CODE_SESSION_ID", "removal-unheld-fixture")
	configureCommitAuthor(t, root)
	writeCommitFixture(t, root, "staged.txt", "staged, never committed\n")
	runCommitGit(t, root, "add", "--", "staged.txt")
	// A removal of a path HEAD does not hold changes nothing, so the block
	// carries a real change beside it: an empty block is refused before its
	// deletion step, which would keep the file without proving this branch.
	writeCommitFixture(t, root, "other.txt", "the change this commit carries\n")
	prepared, err := Create(root, &Options{
		Subject: "remove staged.txt", Files: []string{"other.txt"}, Remove: []string{"staged.txt"},
	})
	if err != nil {
		t.Fatal(err)
	}
	output := runCommitScript(t, root, prepared.Script)
	if _, err := os.Lstat(filepath.Join(root, "staged.txt")); err != nil {
		t.Fatalf("a file no commit holds was deleted\n%s", output)
	}
	if !strings.Contains(output, "kept staged.txt") {
		t.Fatalf("the run did not name the copy it kept:\n%s", output)
	}
}

// TestAFailedBlockDeletesNothing is AC-7: with the message file gone the commit
// fails, and `set -e` stops the script before the deletion.
func TestAFailedBlockDeletesNothing(t *testing.T) {
	root, prepared := removalFixture(t, "removal-failed-fixture")
	if err := os.Remove(filepath.Join(root, filepath.FromSlash(prepared.Message))); err != nil {
		t.Fatal(err)
	}
	command := exec.CommandContext(t.Context(), "bash", filepath.Join(root, filepath.FromSlash(prepared.Script)))
	command.Dir = root
	if output, err := command.CombinedOutput(); err == nil {
		t.Fatalf("the block committed with no message file: %s", output)
	}
	if _, err := os.Lstat(filepath.Join(root, "tracked.txt")); err != nil {
		t.Fatal("a failed block deleted the working-tree copy")
	}
}

// TestAFailedPublicationKeepsTheUnchangedCopy is the failed-publication case of
// AC-5 / P-5 of spec-tooling-one-off-defects: a block that builds its commit
// and then fails to publish it keeps the working copy of its removed path,
// even a copy byte for byte what git holds, which a published block deletes.
// TestAFailedBlockDeletesNothing stops the block before it starts to publish;
// this one fails at the compare-and-swap, the last step before the removal.
// Method: a lock file on the branch HEAD names, so `git update-ref` refuses
// after core.filesRefLockTimeout while HEAD stays where it was. The output must
// carry the swap's own refusal, so an earlier failure cannot pass for it.
// MUTATION: (script.go, "`_ze_now=$(git rev-parse --verify 'HEAD^{commit}')`,", "`break`,"): a refused swap leaves the publish loop as if it had published, so the script runs on and deletes the unchanged copy of a commit that never landed.
func TestAFailedPublicationKeepsTheUnchangedCopy(t *testing.T) {
	root, prepared := removalFixture(t, "removal-failed-publication-fixture")
	head := strings.TrimSpace(runCommitGitOutput(t, root, "rev-parse", "HEAD"))
	// The files backend locks the branch's own ref file; reftable, which a
	// git configured with init.defaultRefFormat creates, locks its table list.
	// The backend is read from the repository itself: a reftable repository
	// always holds .git/reftable, and a files one never does. `git rev-parse
	// --show-ref-format` is not used because git before 2.45 does not know it
	// and echoes the flag back with exit 0, which read as reftable on a files
	// repository and planted a lock in a directory that does not exist.
	lock := filepath.Join(root, ".git", "reftable", "tables.list.lock")
	if _, err := os.Stat(filepath.Dir(lock)); err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("cannot tell the fixture's ref backend: %v", err)
		}
		branch := strings.TrimSpace(runCommitGitOutput(t, root, "symbolic-ref", "HEAD"))
		lock = filepath.Join(root, ".git", filepath.FromSlash(branch)+".lock")
	}
	if err := os.WriteFile(lock, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	command := exec.CommandContext(t.Context(), "bash", filepath.Join(root, filepath.FromSlash(prepared.Script)))
	command.Dir = root
	output, err := command.CombinedOutput()
	if err == nil {
		t.Fatalf("the block reported success past a held branch lock:\n%s", output)
	}
	if !strings.Contains(string(output), "git update-ref refused to move HEAD") {
		t.Fatalf("the run failed before its publication step, so it proves nothing about a failed publication:\n%s", output)
	}
	if got := strings.TrimSpace(runCommitGitOutput(t, root, "rev-parse", "HEAD")); got != head {
		t.Fatalf("the failed publication moved HEAD from %s to %s:\n%s", head, got, output)
	}
	content, err := os.ReadFile(filepath.Join(root, "tracked.txt"))
	if err != nil {
		t.Fatalf("a failed publication deleted the working-tree copy: %v\n%s", err, output)
	}
	if string(content) != "tracked\n" {
		t.Fatalf("a failed publication changed the working-tree copy: %q", content)
	}
	if _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(prepared.Message))); err != nil {
		t.Fatalf("a failed publication deleted its message, so the script cannot be run again: %v", err)
	}
}

// TestARemovedDirectoryIsKeptAndTheScriptFinishes covers a removed file that a
// directory replaced after preparation. (A `remove` naming a directory used to
// reach here too; validateRemovePath now refuses it at create time.) Staging
// the directory answers one entry per file, and
// `grep -F` reads a multi-line pattern as one pattern per line, so a single
// matching file proved the whole directory; `rm -f` then failed on it under
// `set -e` and stopped the script after its commit. A directory is never one
// entry's content, so it is kept and named, and the script runs to its end.
func TestARemovedDirectoryIsKeptAndTheScriptFinishes(t *testing.T) {
	root := newCommitRepository(t)
	t.Setenv("CLAUDE_CODE_SESSION_ID", "removal-directory-fixture")
	configureCommitAuthor(t, root)
	writeCommitFixture(t, root, "notes", "a file when the commit is prepared\n")
	runCommitGit(t, root, "add", "--", "notes")
	runCommitGit(t, root, "commit", "-q", "-m", "notes")
	prepared, err := Create(root, &Options{Subject: "remove notes", Remove: []string{"notes"}})
	if err != nil {
		t.Fatal(err)
	}
	// Create refuses a directory (TestARemovePathMustNameOneTrackedFileLiterally),
	// so the directory reaches the script the other way: the removed file is
	// replaced by one between preparation and the run.
	if err := os.Remove(filepath.Join(root, "notes")); err != nil {
		t.Fatal(err)
	}
	writeCommitFixture(t, root, "notes/a.txt", "a\n")
	writeCommitFixture(t, root, "notes/b.txt", "b\n")
	output := runCommitScript(t, root, prepared.Script)
	for _, name := range []string{"notes/a.txt", "notes/b.txt"} {
		if _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(name))); err != nil {
			t.Fatalf("a file under the removed directory was deleted: %s\n%s", name, output)
		}
	}
	if !strings.Contains(output, "kept notes") {
		t.Fatalf("the run did not name the directory it kept:\n%s", output)
	}
}

// TestACopyBehindASymlinkedParentIsKept covers a removed path whose parent
// directory became a symlink to a directory outside the checkout, holding a
// file with the removed content. Git refuses to stage a path beyond a symbolic
// link, so no entry proves it, and the file outside the checkout survives.
func TestACopyBehindASymlinkedParentIsKept(t *testing.T) {
	root := newCommitRepository(t)
	t.Setenv("CLAUDE_CODE_SESSION_ID", "removal-symlink-parent-fixture")
	configureCommitAuthor(t, root)
	writeCommitFixture(t, root, "linked/f.txt", "same\n")
	runCommitGit(t, root, "add", "--", "linked")
	runCommitGit(t, root, "commit", "-q", "-m", "linked")
	prepared, err := Create(root, &Options{Subject: "remove linked/f.txt", Remove: []string{"linked/f.txt"}})
	if err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	writeCommitFixture(t, outside, "f.txt", "same\n")
	if err := os.RemoveAll(filepath.Join(root, "linked")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "linked")); err != nil {
		t.Fatal(err)
	}
	output := runCommitScript(t, root, prepared.Script)
	if _, err := os.Lstat(filepath.Join(outside, "f.txt")); err != nil {
		t.Fatalf("the run deleted a file outside the checkout through a symlink\n%s", output)
	}
	if !strings.Contains(output, "kept linked/f.txt") {
		t.Fatalf("the run did not name the copy it kept:\n%s", output)
	}
}

// TestAClosureLeavesNoSpecBehind is AC-10, the two-block shape `/ze-close`
// prepares: block A commits the edited spec, block B removes it. Block B's
// private index is seeded from commit A, so the captured entry is the edited
// content and the copy on disk matches it.
func TestAClosureLeavesNoSpecBehind(t *testing.T) {
	root := newCommitRepository(t)
	t.Setenv("CLAUDE_CODE_SESSION_ID", "removal-closure-fixture")
	configureCommitAuthor(t, root)
	writeCommitFixture(t, root, "notes/spec-x.md", "# spec x, as committed before\n")
	runCommitGit(t, root, "add", "--", "notes/spec-x.md")
	runCommitGit(t, root, "commit", "-q", "-m", "spec x lands")
	writeCommitFixture(t, root, "notes/spec-x.md", "# spec x, closed\n")

	first, err := Create(root, &Options{Subject: "close spec x", Files: []string{"notes/spec-x.md"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Create(root, &Options{Subject: "remove spec x", Remove: []string{"notes/spec-x.md"}, Append: true}); err != nil {
		t.Fatal(err)
	}
	output := runCommitScript(t, root, first.Script)
	if code, _ := gitExit(root, "cat-file", "-e", "HEAD:notes/spec-x.md"); code == 0 {
		t.Fatal("the spec is still in git")
	}
	if content := runCommitGitOutput(t, root, "show", "HEAD^:notes/spec-x.md"); content != "# spec x, closed\n" {
		t.Fatalf("commit A does not hold the closed spec: %q", content)
	}
	if _, err := os.Lstat(filepath.Join(root, "notes", "spec-x.md")); err == nil {
		t.Fatalf("the closed spec is still on disk\n%s", output)
	}
}

// TestTheRepairWaitsForAPeersIndexLock holds `.git/index.lock` the way a peer's
// `git status` does, for two seconds after the commit, and runs the script.
//
// VALIDATES: AC-5 of the private-index design (docs/contributing/committing.md,
// "What the generated script contains"): the step that points the shared index
// at the commit waits for a lock another process holds, so the run ends with
// this block's paths reading as committed.
// PREVENTS: the three runs of 2026-10-04 and 2026-10-05
// (plan/journal/concurrent-session-corruption.md) whose commit landed and whose
// repair then refused the lock at once, leaving every session reading the
// committed paths as staged changes that only `git restore --staged` clears.
func TestTheRepairWaitsForAPeersIndexLock(t *testing.T) {
	root := newCommitRepository(t)
	t.Setenv("CLAUDE_CODE_SESSION_ID", "index-lock-wait-fixture")
	configureCommitAuthor(t, root)
	writeCommitFixture(t, root, "mine.txt", "mine\n")
	// A named path and a removal in one block, the shape of a closure's commit:
	// the repair then runs two git commands, and the lock refusal of the first
	// has to be read as well as that of the second.
	prepared, err := Create(root, &Options{
		Subject: "commit under a held lock", Files: []string{"mine.txt"}, Remove: []string{"tracked.txt"},
	})
	if err != nil {
		t.Fatal(err)
	}
	lock := filepath.Join(root, ".git", "index.lock")
	if err := os.WriteFile(lock, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	release := time.AfterFunc(2*time.Second, func() { _ = os.Remove(lock) })
	t.Cleanup(func() { release.Stop() })

	output := runCommitScript(t, root, prepared.Script)

	if staged := strings.TrimSpace(runCommitGitOutput(t, root, "diff", "--cached", "--name-only")); staged != "" {
		t.Fatalf("the shared index still differs from HEAD after the lock cleared: %q\n%s", staged, output)
	}
	if code, _ := gitExit(root, "cat-file", "-e", "HEAD:tracked.txt"); code == 0 {
		t.Fatalf("the removal did not reach the commit\n%s", output)
	}
	if content := runCommitGitOutput(t, root, "show", "HEAD:mine.txt"); content != "mine\n" {
		t.Fatalf("the commit carried %q", content)
	}
}

// TestARepairThatCannotTakeTheLockNamesThePathsAndTheRepair holds the lock
// for longer than the bound, so the repair has to give up.
//
// VALIDATES: a repair that cannot run fails the script loudly, names the paths
// the shared index still holds stale, and prints repair commands that, run as
// printed once the lock is gone, leave the shared index describing the commit.
// PREVENTS: a stale shared index that nobody is told about, and a repair the
// reader has to reconstruct from the script while other sessions read the
// paths as staged.
func TestARepairThatCannotTakeTheLockNamesThePathsAndTheRepair(t *testing.T) {
	indexLockWaitSeconds = 1
	t.Cleanup(func() { indexLockWaitSeconds = indexLockWaitSecondsMax })
	root := newCommitRepository(t)
	t.Setenv("CLAUDE_CODE_SESSION_ID", "index-lock-held-fixture")
	configureCommitAuthor(t, root)
	writeCommitFixture(t, root, "mine.txt", "mine\n")
	prepared, err := Create(root, &Options{Subject: "commit under a stuck lock", Files: []string{"mine.txt"}})
	if err != nil {
		t.Fatal(err)
	}
	lock := filepath.Join(root, ".git", "index.lock")
	if err := os.WriteFile(lock, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	command := exec.CommandContext(t.Context(), "bash", filepath.Join(root, filepath.FromSlash(prepared.Script)))
	command.Dir = root
	raw, err := command.CombinedOutput()
	output := string(raw)
	if err == nil {
		t.Fatalf("the script succeeded with the shared index stale:\n%s", output)
	}
	if subject := strings.TrimSpace(runCommitGitOutput(t, root, "log", "--format=%s", "-n", "1")); subject != "commit under a stuck lock" {
		t.Fatalf("the commit did not land before the repair: HEAD subject = %q\n%s", subject, output)
	}
	if !strings.Contains(output, "the shared index could not be pointed at it") {
		t.Fatalf("the failure does not say the commit landed and the index is stale:\n%s", output)
	}
	_, repair, found := strings.Cut(output, "once .git/index.lock is released:\n")
	if !found {
		t.Fatalf("the failure prints no repair:\n%s", output)
	}
	stale, _, _ := strings.Cut(output, "Run this from")
	if !strings.Contains(stale, "\nmine.txt\n") {
		t.Fatalf("the failure does not name the stale path:\n%s", output)
	}

	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	for line := range strings.SplitSeq(strings.TrimSpace(repair), "\n") {
		step := exec.CommandContext(t.Context(), "bash", "-c", line)
		step.Dir = root
		if said, err := step.CombinedOutput(); err != nil {
			t.Fatalf("the printed repair %q failed: %v: %s", line, err, said)
		}
	}
	if staged := strings.TrimSpace(runCommitGitOutput(t, root, "diff", "--cached", "--name-only")); staged != "" {
		t.Fatalf("the printed repair left the shared index staged: %q", staged)
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(indexFileFor(prepared.Script)))); !os.IsNotExist(err) {
		t.Fatalf("the printed repair left the private index behind: %v", err)
	}
}

// TestProspectiveTreeCapturesEarlierPathsOnce proves prospectiveTree records
// every added and removed path from earlier appended blocks directly on
// prospectiveContent.earlierPaths without including paths from the current
// block alone.
func TestProspectiveTreeCapturesEarlierPathsOnce(t *testing.T) {
	root := newCommitRepository(t)
	configureCommitAuthor(t, root)
	writeCommitFixture(t, root, "removed-earlier.txt", "drop me\n")
	writeCommitFixture(t, root, "removed-current.txt", "drop now\n")
	runCommitGit(t, root, "add", "removed-earlier.txt", "removed-current.txt")
	runCommitGit(t, root, "commit", "-m", "seed tracked files")
	head := strings.TrimSpace(runCommitGitOutput(t, root, "rev-parse", "HEAD"))

	writeCommitFixture(t, root, "added-earlier.txt", "from block A\n")
	writeCommitFixture(t, root, "added-current.txt", "from block B\n")
	earlierEntries, err := snapshotIndexEntries(root, []string{"added-earlier.txt"})
	if err != nil {
		t.Fatalf("snapshot earlier: %v", err)
	}
	currentEntries, err := snapshotIndexEntries(root, []string{"added-current.txt"})
	if err != nil {
		t.Fatalf("snapshot current: %v", err)
	}
	earlierScript := scriptHeader(root, "tmp/commit-test.sh", "sess") + renderBlock(commitBlock{
		Tag: "a", Subject: "earlier block",
		Paths: []string{"added-earlier.txt"}, Removed: []string{"removed-earlier.txt"},
		PreparedHead: head, IndexEntries: earlierEntries, MessagePath: "tmp/msg-a.txt",
	}, "tmp/commit-test.sh")

	content, err := prospectiveTree(root, head, "tmp/commit-test.sh", earlierScript, currentEntries, []string{"removed-current.txt"})
	if err != nil {
		t.Fatalf("prospectiveTree: %v", err)
	}
	want := []string{"added-earlier.txt", "removed-earlier.txt"}
	if !slices.Equal(content.earlierPaths, want) {
		t.Fatalf("earlierPaths = %q, want %q", content.earlierPaths, want)
	}
}
