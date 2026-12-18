package specmove

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/le/derived"
	leroot "github.com/ze-software/ze/internal/le/le/root"
	"github.com/ze-software/ze/internal/le/spec/design/designtest"
	specstatus "github.com/ze-software/ze/internal/le/spec/status"
)

const (
	alphaPath = "plan/release/fixes/spec-alpha.md"
	betaPath  = "plan/release/features/spec-beta.md"
	movedPath = "plan/post-release/features/spec-alpha.md"
	queueDir  = "plan/post-release/features"
)

// alphaText is the spec that moves. It cites itself from the root and
// relatively, cites a filed sibling relatively, and cites a spec that is gone.
const alphaText = "# Spec: alpha\n" +
	"\n" +
	"| Field | Value |\n" +
	"|-------|-------|\n" +
	"| Status | design |\n" +
	"| Priority | P1 |\n" +
	"| Release reason | ships in the first release |\n" +
	"\n" +
	"## Task\n" +
	"\n" +
	"This is `plan/release/fixes/spec-alpha.md`, also [self](./spec-alpha.md).\n" + // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
	"It needs [beta](../features/spec-beta.md) and [gone](./spec-gone.md).\n" +
	"| Priority | not the metadata row |\n"

// movedText is alphaText as the move to the post-release features queue with
// priority P3 and a new reason writes it: the two rows, the root self
// citation and the sibling's relative citation change, and nothing else.
const movedText = "# Spec: alpha\n" +
	"\n" +
	"| Field | Value |\n" +
	"|-------|-------|\n" +
	"| Status | design |\n" +
	"| Priority | P3 |\n" +
	"| Release reason | waits for the first release |\n" +
	"\n" +
	"## Task\n" +
	"\n" +
	"This is `plan/post-release/features/spec-alpha.md`, also [self](./spec-alpha.md).\n" + // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
	"It needs [beta](../../release/features/spec-beta.md) and [gone](./spec-gone.md).\n" +
	"| Priority | not the metadata row |\n"

const betaText = "# Spec: beta\n\nAfter plan/release/fixes/spec-alpha.md and [alpha](../fixes/spec-alpha.md).\n"

const guideText = "See [alpha](../plan/release/fixes/spec-alpha.md) and plan/release/fixes/spec-alpha.md.\n"

const scriptText = "#!/bin/sh\n# re-run after plan/release/fixes/spec-alpha.md lands\n"

// checkout makes a git repository holding files, committed, and answers its
// root.
func checkout(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	if err := designtest.InitRepository(root); err != nil {
		t.Fatal(err)
	}
	for name, text := range files {
		writeFixture(t, root, name, text)
	}
	if err := designtest.Git(root, "add", "-A"); err != nil {
		t.Fatal(err)
	}
	if err := designtest.Git(root, "commit", "-q", "-m", "fixture"); err != nil {
		t.Fatal(err)
	}
	return root
}

func writeFixture(t *testing.T, root, name, text string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readFixture(t *testing.T, root, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func fullFixture() map[string]string {
	return map[string]string{
		alphaPath:                 alphaText,
		betaPath:                  betaText,
		"docs/guide.md":           guideText,
		"scripts/cite.sh":         scriptText,
		"notes.txt":               "spec-alpha.md is named here but not cited.\n",
		"plan/.citation-baseline": "plan/release/fixes/spec-alpha.md\n",
	}
}

// TestMoveWritesARelocation moves a spec with both re-filing rows given.
//
// VALIDATES: le spec move writes the spec at the new queue path changing only
// its Priority and Release reason rows, its root citation of itself and its
// relative citation of a filed sibling; the text it writes is one
// specstatus.Relocated accepts as a relocation; the old file stays as it was;
// a relative citation of a spec that is gone is kept and reported; every
// citer is re-pointed in its own form; the baseline and a bare file-name
// mention are left alone; a citer keeps its mode; the commit line names
// every file.
// PREVENTS: a move that edits the design, breaks a link, rewrites the
// baseline, drops an execute bit, or prints a commit that misses a citer.
func TestMoveWritesARelocation(t *testing.T) {
	files := fullFixture()
	root := checkout(t, files)
	script := filepath.Join(root, "scripts", "cite.sh")
	if err := os.Chmod(script, 0o700); err != nil { //nolint:gosec // an executable fixture
		t.Fatal(err)
	}

	report, err := Move(root, Request{Spec: alphaPath, Dir: queueDir + "/", Priority: "P3", Reason: " waits for the first release "})
	if err != nil {
		t.Fatalf("Move refused: %v", err)
	}

	moved := readFixture(t, root, movedPath)
	if moved != movedText {
		t.Fatalf("moved spec:\n%s\nwant:\n%s", moved, movedText)
	}
	holds := func(candidate string) bool { return candidate == movedPath || candidate == betaPath }
	rows, only := specstatus.Relocated(alphaText, moved, movedPath, true, holds)
	if !only {
		t.Fatal("specstatus.Relocated does not accept the moved spec as a relocation")
	}
	if len(rows) != 2 {
		t.Fatalf("re-filed rows = %q, want the Priority and Release reason rows", rows)
	}
	if got := readFixture(t, root, alphaPath); got != alphaText {
		t.Fatalf("the old spec changed:\n%s", got)
	}

	want := map[string]string{
		betaPath: "# Spec: beta\n\nAfter plan/post-release/features/spec-alpha.md and " +
			"[alpha](../../post-release/features/spec-alpha.md).\n",
		"docs/guide.md": "See [alpha](../plan/post-release/features/spec-alpha.md) and " +
			"plan/post-release/features/spec-alpha.md.\n",
		"scripts/cite.sh":         "#!/bin/sh\n# re-run after plan/post-release/features/spec-alpha.md lands\n",
		"notes.txt":               files["notes.txt"],
		"plan/.citation-baseline": files["plan/.citation-baseline"],
	}
	for name, text := range want {
		if got := readFixture(t, root, name); got != text {
			t.Errorf("%s:\n%s\nwant:\n%s", name, got, text)
		}
		if _, only := specstatus.Relocated(files[name], text, name, false, holds); !only && text != files[name] {
			t.Errorf("%s: the citer rewrite is not a relocation", name)
		}
	}
	info, err := os.Stat(script)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o700 {
		t.Errorf("scripts/cite.sh mode = %o, want 700", info.Mode().Perm())
	}

	wantWritten := []string{movedPath, "docs/guide.md", betaPath, "scripts/cite.sh"}
	if !slices.Equal(report.Written, wantWritten) {
		t.Errorf("written = %q, want %q", report.Written, wantWritten)
	}
	if !slices.Equal(report.Kept, []string{"./spec-gone.md"}) {
		t.Errorf("kept = %q, want the citation of the spec that is gone", report.Kept)
	}
	wantCommit := `./le commit create subject "plan: re-file spec-alpha to post-release/features"` +
		" file " + movedPath + " remove " + alphaPath +
		" file docs/guide.md file " + betaPath + " file scripts/cite.sh" +
		` no-test "spec relocation, prose only"`
	if report.Commit != wantCommit {
		t.Errorf("commit line:\n%s\nwant:\n%s", report.Commit, wantCommit)
	}
	if !strings.Contains(report.Text(), wantCommit) {
		t.Errorf("the text answer does not print the commit line:\n%s", report.Text())
	}
}

// TestMoveCopiesByteForByte moves a spec that cites nothing, with no row
// given.
//
// VALIDATES: the spec is written byte for byte, carriage returns and a
// missing final line break included, and with no rows the answer names none.
// PREVENTS: a move that normalises line endings or adds a trailing newline,
// either of which Relocated reads as an edit.
func TestMoveCopiesByteForByte(t *testing.T) {
	const text = "# Spec: plain\r\n\r\n| Field | Value |\r\n|-------|-------|\r\n| Status | design |\r\n| Priority | P2 |\r\n\r\nNo citations."
	root := checkout(t, map[string]string{"plan/release/fixes/spec-plain.md": text})
	report, err := Move(root, Request{Spec: "plan/release/fixes/spec-plain.md", Dir: "plan/proposals"})
	if err != nil {
		t.Fatalf("Move refused: %v", err)
	}
	if got := readFixture(t, root, "plan/proposals/spec-plain.md"); got != text {
		t.Fatalf("moved spec %q, want %q", got, text)
	}
	if len(report.Rows) != 0 {
		t.Errorf("rows = %q, want none", report.Rows)
	}
	if !slices.Equal(report.Written, []string{"plan/proposals/spec-plain.md"}) {
		t.Errorf("written = %q", report.Written)
	}
}

// TestMoveRewritesThePriorityRowOfACRLFSpec moves a spec with CRLF lines and
// a new priority.
//
// VALIDATES: the rewritten Priority row keeps its carriage return, so the
// line count and every other line stay as they were.
// PREVENTS: a row rewrite that joins two lines or leaves a bare LF.
func TestMoveRewritesThePriorityRowOfACRLFSpec(t *testing.T) {
	const text = "# Spec: crlf\r\n\r\n| Field | Value |\r\n|-------|-------|\r\n| Status | design |\r\n|  Priority  | P2 |\r\n"
	const want = "# Spec: crlf\r\n\r\n| Field | Value |\r\n|-------|-------|\r\n| Status | design |\r\n|  Priority  | P0 |\r\n"
	root := checkout(t, map[string]string{"plan/release/fixes/spec-crlf.md": text})
	if _, err := Move(root, Request{Spec: "plan/release/fixes/spec-crlf.md", Dir: "plan/release/validation", Priority: "P0"}); err != nil {
		t.Fatalf("Move refused: %v", err)
	}
	if got := readFixture(t, root, "plan/release/validation/spec-crlf.md"); got != want {
		t.Fatalf("moved spec %q, want %q", got, want)
	}
}

// TestMoveRefuses asks each refusal.
//
// VALIDATES: a move is refused, with an operator error that names the
// problem, why and the fix, and with nothing written, when the target is not
// a queue directory, is the spec's own directory, already holds the file,
// when the spec is not committed or has uncommitted edits, when a row to
// rewrite is absent, and when the reason would break the table.
// PREVENTS: a move that overwrites work, carries an uncommitted design edit,
// files a spec outside the declared queues, or adds a line to the table.
func TestMoveRefuses(t *testing.T) {
	const noRows = "# Spec: bare\n\n| Field | Value |\n|-------|-------|\n| Status | design |\n"
	for _, row := range []struct {
		name    string
		request Request
		setup   func(t *testing.T, root string)
		problem string
	}{
		{name: "not a queue", request: Request{Spec: alphaPath, Dir: "plan/nowhere"}, problem: "is not a spec queue directory"},
		{name: "own queue", request: Request{Spec: alphaPath, Dir: "plan/release/fixes"}, problem: "is already filed in"},
		{name: "not a spec", request: Request{Spec: "docs/guide.md", Dir: queueDir}, problem: "is not a spec in a current queue"},
		{
			name: "destination exists", request: Request{Spec: alphaPath, Dir: queueDir},
			setup:   func(t *testing.T, root string) { t.Helper(); writeFixture(t, root, movedPath, "another session's\n") },
			problem: "already exists",
		},
		{
			name: "uncommitted edit", request: Request{Spec: alphaPath, Dir: queueDir},
			setup:   func(t *testing.T, root string) { t.Helper(); writeFixture(t, root, alphaPath, alphaText+"more\n") },
			problem: "has uncommitted edits",
		},
		{
			name: "not committed", request: Request{Spec: "plan/release/fixes/spec-new.md", Dir: queueDir},
			setup: func(t *testing.T, root string) {
				t.Helper()
				writeFixture(t, root, "plan/release/fixes/spec-new.md", alphaText)
			},
			problem: "is not committed",
		},
		{name: "no priority row", request: Request{Spec: "plan/release/fixes/spec-bare.md", Dir: queueDir, Priority: "P2"}, problem: "has no Priority row"},
		{name: "no reason row", request: Request{Spec: "plan/release/fixes/spec-bare.md", Dir: queueDir, Reason: "why"}, problem: "has no Release reason row"},
		{name: "unknown priority", request: Request{Spec: alphaPath, Dir: queueDir, Priority: "P9"}, problem: "is not a priority"},
		{name: "pipe in reason", request: Request{Spec: alphaPath, Dir: queueDir, Reason: "a | b"}, problem: "holds a | or a line break"},
		{name: "long reason", request: Request{Spec: alphaPath, Dir: queueDir, Reason: strings.Repeat("x", reasonOctetsMax+1)}, problem: "is longer than"},
		{name: "line citation in reason", request: Request{Spec: alphaPath, Dir: queueDir, Reason: "see move.go:42"}, problem: "the reason cites a line number: move.go:42"},
		{
			name: "uncitable name", request: Request{Spec: "plan/release/fixes/spec-a_b.md", Dir: queueDir},
			setup: func(t *testing.T, root string) {
				t.Helper()
				writeFixture(t, root, "plan/release/fixes/spec-a_b.md", alphaText)
			},
			problem: "has a name no spec citation can match",
		},
		{
			// The gate judges a citing spec against HEAD, so another
			// session's uncommitted edit there would read as a design edit.
			name: "citing spec with uncommitted edits", request: Request{Spec: alphaPath, Dir: queueDir},
			setup: func(t *testing.T, root string) {
				t.Helper()
				writeFixture(t, root, betaPath, betaText+"another session's line\n")
			},
			problem: betaPath + " has uncommitted edits",
		},
	} {
		t.Run(row.name, func(t *testing.T) {
			files := fullFixture()
			files["plan/release/fixes/spec-bare.md"] = noRows
			root := checkout(t, files)
			if row.setup != nil {
				row.setup(t, root)
			}
			before := snapshot(t, root)
			_, err := Move(root, row.request)
			if err == nil {
				t.Fatal("Move accepted the line")
			}
			refusal, operator := errors.AsType[*opererr.Error](err)
			if !operator {
				t.Fatalf("refusal %v is not an operator error", err)
			}
			if !strings.Contains(refusal.Problem(), row.problem) {
				t.Errorf("problem %q, want it to say %q", refusal.Problem(), row.problem)
			}
			if refusal.Why() == "" {
				t.Error("the refusal says no why")
			}
			if refusal.Fix() == "" {
				t.Error("the refusal names no fix")
			}
			if after := snapshot(t, root); !slices.Equal(before, after) {
				t.Errorf("a refused move changed the tree:\nbefore %q\nafter  %q", before, after)
			}
		})
	}
}

// snapshot answers every file under root outside .git, with its text.
func snapshot(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(root, func(full string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if entry.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		data, err := os.ReadFile(full) //nolint:gosec // a fixture file under the test's own root
		if err != nil {
			return err
		}
		out = append(out, full+"="+string(data))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// TestSpecMoveIsRegistered asks le for the command.
//
// VALIDATES: `le spec move` is registered with its four keywords, so help,
// completion and the menu render it from the one table.
// PREVENTS: a move action only Go callers can reach.
func TestSpecMoveIsRegistered(t *testing.T) {
	list, declared := leroot.ActionsOf(commandName)
	if !declared {
		t.Fatal("spec move registers no action table")
	}
	if len(list.Actions) != 1 {
		t.Fatalf("spec move declares %d actions, want its one verbless action", len(list.Actions))
	}
	var keywords []string
	for _, parameter := range list.Actions[0].Parameters {
		keywords = append(keywords, parameter.Keyword)
	}
	want := []string{keywordSpec, keywordTo, keywordPriority, keywordReason}
	if !slices.Equal(keywords, want) {
		t.Errorf("keywords = %q, want %q", keywords, want)
	}
}

// TestInvalidateDerivedRemovesOnlyUntrackedFedArtifacts drives the removal
// over artifacts the test declares.
//
// VALIDATES: after the move's writes, an untracked artifact a written file
// feeds is removed, a tracked one and one no written file feeds are kept,
// the tracked one is answered as the one problem, as the post-write hook
// answers it (derived.Invalidate), and an artifact never built is no problem.
// PREVENTS: a stale roadmap or index left describing the spec at its old
// path, the deletion of a tracked file another session's commit would then
// carry, and a tracked registration left in place with nothing said.
func TestInvalidateDerivedRemovesOnlyUntrackedFedArtifacts(t *testing.T) {
	root := checkout(t, map[string]string{"plan/tracked-index.md": "tracked\n"})
	writeFixture(t, root, "plan/untracked-index.md", "stale\n")
	writeFixture(t, root, "plan/unfed-index.md", "other\n")
	fed := func(_, written string) bool { return written == movedPath }
	unfed := func(string, string) bool { return false }
	problems := invalidateDerived(root, []edit{{path: movedPath}}, []derived.Artifact{
		{Path: "plan/tracked-index.md", Feeds: fed},
		{Path: "plan/untracked-index.md", Feeds: fed},
		{Path: "plan/unfed-index.md", Feeds: unfed},
		{Path: "plan/never-built-index.md", Feeds: fed},
	})
	if len(problems) != 1 {
		t.Fatalf("problems = %q, want the tracked artifact alone", problems)
	}
	if !strings.HasPrefix(problems[0], "plan/tracked-index.md is registered as derived and still TRACKED") {
		t.Errorf("problem %q does not name the tracked artifact", problems[0])
	}
	for name, present := range map[string]bool{
		"plan/tracked-index.md":   true,
		"plan/untracked-index.md": false,
		"plan/unfed-index.md":     true,
	} {
		_, err := os.Lstat(filepath.Join(root, filepath.FromSlash(name)))
		if present != (err == nil) {
			t.Errorf("%s present = %v, want %v", name, err == nil, present)
		}
	}
}

// stderrOf runs fn with os.Stderr pointed at a file and answers what fn
// wrote there. A refusal is printed on os.Stderr by name, so reading it back
// means moving the file rather than injecting a writer.
func stderrOf(t *testing.T, fn func()) string {
	t.Helper()
	capture, err := os.CreateTemp(t.TempDir(), "stderr-")
	if err != nil {
		t.Fatal(err)
	}
	saved := os.Stderr
	os.Stderr = capture
	func() {
		defer func() { os.Stderr = saved }()
		fn()
	}()
	if err := capture.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(capture.Name())
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// TestSpecMoveAnswersThroughItsGrammar types the command as a developer does.
//
// VALIDATES: the registered handler finds the checkout ZE_REPO_ROOT names,
// maps each keyword onto the move, answers 2 for a line its grammar refuses
// (a priority outside the vocabulary, an empty reason), 1 for a move the body
// refuses (the spec's own queue, refused as that and not as a missing file),
// each with the refusal that names its problem, and 0 with the report for a
// move it wrote.
// PREVENTS: a keyword that reaches the wrong Request field, a refusal that
// exits 0, or a handler that reads another checkout than the one named.
func TestSpecMoveAnswersThroughItsGrammar(t *testing.T) {
	root := checkout(t, fullFixture())
	// env.Get answers from a cache filled on its first read, so the root the
	// test names reaches lepath.Root only once that cache is dropped.
	t.Setenv("ZE_REPO_ROOT", root)
	env.ResetCache()
	t.Cleanup(env.ResetCache)
	for _, row := range []struct {
		line    []string
		code    int
		problem string
	}{
		{[]string{keywordSpec, alphaPath, keywordTo, queueDir, keywordPriority, "P9"}, 2, `"P9" is not one of`},
		{[]string{keywordSpec, alphaPath, keywordTo, queueDir, keywordReason, " "}, 2, "was given an empty reason"},
		{[]string{keywordSpec, alphaPath, keywordTo, "plan/release/fixes"}, 1, alphaPath + " is already filed in plan/release/fixes"},
	} {
		var code int
		refusal := stderrOf(t, func() { _, code = Answer(row.line) })
		if code != row.code {
			t.Errorf("le spec move %q answered %d, want %d", row.line, code, row.code)
		}
		if !strings.Contains(refusal, row.problem) {
			t.Errorf("le spec move %q refused with:\n%s\nwant it to say %q", row.line, refusal, row.problem)
		}
	}
	if _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(movedPath))); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("a refused line wrote %s: %v", movedPath, err)
	}
	answer, code := Answer([]string{keywordSpec, alphaPath, keywordTo, queueDir,
		keywordPriority, "P3", keywordReason, "waits for the first release"})
	if code != 0 {
		t.Fatalf("le spec move answered %d, want 0", code)
	}
	report, isReport := answer.(Report)
	if !isReport {
		t.Fatalf("le spec move answered %T, want a Report", answer)
	}
	if report.To != movedPath {
		t.Errorf("moved to %s, want %s", report.To, movedPath)
	}
	if got := readFixture(t, root, movedPath); got != movedText {
		t.Errorf("moved spec:\n%s\nwant:\n%s", got, movedText)
	}
}

// TestMoveKeepsACitationOfAnUncommittedSpec moves a spec whose relative
// citation names a spec only the working tree holds.
//
// VALIDATES: the citation is kept as written and reported, as for a spec
// that is gone, because the commit gate (specFiled) reads a spec as filed
// only when HEAD holds it.
// PREVENTS: a re-pointed citation the gate then refuses as a design edit.
func TestMoveKeepsACitationOfAnUncommittedSpec(t *testing.T) {
	root := checkout(t, fullFixture())
	writeFixture(t, root, "plan/release/fixes/spec-gone.md", "# Spec: gone\n")
	report, err := Move(root, Request{Spec: alphaPath, Dir: queueDir, Priority: "P3", Reason: "waits for the first release"})
	if err != nil {
		t.Fatalf("Move refused: %v", err)
	}
	if got := readFixture(t, root, movedPath); got != movedText {
		t.Fatalf("moved spec:\n%s\nwant:\n%s", got, movedText)
	}
	if !slices.Equal(report.Kept, []string{"./spec-gone.md"}) {
		t.Errorf("kept = %q, want the citation of the uncommitted spec", report.Kept)
	}
}

// TestMoveRefusesACiterThatChangedWhileItRan edits a citer between the
// prepare and the write.
//
// VALIDATES: the write reads every citer again, refuses one that no longer
// holds the text the move read with an operator error, and writes nothing.
// PREVENTS: a lost update, where the move overwrites another session's edit
// with a rewrite of the text from before it.
func TestMoveRefusesACiterThatChangedWhileItRan(t *testing.T) {
	root := checkout(t, fullFixture())
	prepared, err := prepare(root, Request{Spec: alphaPath, Dir: queueDir})
	if err != nil {
		t.Fatalf("prepare refused: %v", err)
	}
	const edited = guideText + "another session's line\n"
	writeFixture(t, root, "docs/guide.md", edited)
	_, err = prepared.write(root)
	refusal, operator := errors.AsType[*opererr.Error](err)
	if !operator {
		t.Fatalf("write answered %v, want an operator error", err)
	}
	if !strings.Contains(refusal.Problem(), "docs/guide.md changed while the move ran") {
		t.Errorf("problem %q", refusal.Problem())
	}
	if got := readFixture(t, root, "docs/guide.md"); got != edited {
		t.Errorf("the edited citer was overwritten:\n%s", got)
	}
	if _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(movedPath))); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a refused write wrote %s: %v", movedPath, err)
	}
}

// TestNotRelocationFixDoesNotDefeatItself reads the refusal's instructions.
//
// VALIDATES: the refusal asks for an edit that keeps the old path, committed
// before the move is asked again, and its fix names the file and the spec.
// PREVENTS: a fix that re-points by hand, which leaves a spec with an
// uncommitted edit the next move refuses, or a citation of a path not filed.
func TestNotRelocationFixDoesNotDefeatItself(t *testing.T) {
	refusal, operator := errors.AsType[*opererr.Error](notRelocation(betaPath, movedPath))
	if !operator {
		t.Fatal("notRelocation is not an operator error")
	}
	if strings.Contains(refusal.Why(), "re-point") {
		t.Errorf("why %q tells the developer to re-point by hand", refusal.Why())
	}
	if !strings.Contains(refusal.Why(), "commit that edit, then run the move again") {
		t.Errorf("why %q does not order the commit before the second move", refusal.Why())
	}
	if refusal.Fix() != "grep -n spec-alpha.md "+betaPath {
		t.Errorf("fix %q", refusal.Fix())
	}
}

// fedArtifact is a derived artifact only this package's tests register: the
// moved spec feeds it, and nothing else does.
const fedArtifact = "tmp/specmove-test-index.md"

func init() {
	derived.Register(derived.Artifact{
		Path:         fedArtifact,
		Feeds:        func(_, written string) bool { return written == movedPath },
		Rebuild:      func(string) error { return nil },
		SessionStart: derived.SessionStartDefer,
	})
}

// TestMoveRemovesTheDerivedArtifactItsWriteFeeds moves a spec with a built,
// untracked artifact the moved spec feeds.
//
// VALIDATES: Move itself, through the registered artifacts, removes the
// artifact and answers no problem, so le spec move answers 0 for it.
// PREVENTS: a move that leaves a stale artifact describing the spec at its
// old path, or a removal only the helper's own test reaches.
func TestMoveRemovesTheDerivedArtifactItsWriteFeeds(t *testing.T) {
	root := checkout(t, fullFixture())
	writeFixture(t, root, fedArtifact, "stale\n")
	report, err := Move(root, Request{Spec: alphaPath, Dir: queueDir})
	if err != nil {
		t.Fatalf("Move refused: %v", err)
	}
	if len(report.Problems) != 0 {
		t.Fatalf("problems = %q", report.Problems)
	}
	if _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(fedArtifact))); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("%s was left in place: %v", fedArtifact, err)
	}
}
