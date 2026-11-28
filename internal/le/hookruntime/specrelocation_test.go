// VALIDATES: the spec gates of the pre-write hook, and the post-write spec
// validation, stand aside for a write that only re-files specs, and judge
// every other write as before.
// PREVENTS: a spec that cannot move between buckets because the hooks refuse
// the new file for text it held at HEAD (the 15 specs left in plan/release/ on
// 2026-11-28), and a design edit passing those gates under cover of a move.
// Related: specrelocation.go -- the recognition these cases drive
package hookruntime

import (
	"path/filepath"
	"strings"
	"testing"
)

// The paths of the relocation fixture: spec-widget leaves fixes for features,
// and spec-citer, which stays, cites it.
const (
	relocationOldPath   = "plan/release/fixes/spec-widget.md"
	relocationNewPath   = "plan/post-release/features/spec-widget.md"
	relocationCiterPath = "plan/release/fixes/spec-citer.md"
)

// relocationSpec is the committed spec that moves. Every spec gate refuses it
// written new: it is ready, it cites a source line in prose, it has no
// Existing Mechanisms section and none of the sections the validation asks.
const relocationSpec = "# Spec: widget\n\n" +
	"| Field | Value |\n|-------|-------|\n" +
	"| Status | ready |\n| Priority | P1 |\n| Release reason | Widget is in the first release. |\n| Updated | 2026-11-19 |\n\n" +
	"## Task\n\n" +
	"Widget. This spec is " + relocationOldPath + ", and session.go:12 is where the work starts.\n"

// relocationCiter is the committed spec that cites the one that moves, from
// the checkout root and relative to itself. The design-source gate refuses
// every edit of it: its Files to Modify name a producer the checkout does not
// hold and git history never deleted.
const relocationCiter = "# Spec: citer\n\n" +
	"| Field | Value |\n|-------|-------|\n" +
	"| Status | design |\n| Priority | P1 |\n| Updated | 2026-11-19 |\n\n" +
	"## Task\n\n" +
	"Citer waits for " + relocationOldPath + " to land.\n\n" +
	"It also needs [widget](./spec-widget.md).\n\n" + // <!-- doc-links: ignore (a synthetic path in a test fixture; these tests are about dead-path detection, so the paths must not resolve) -->
	"## Files to Modify\n\n" +
	"- `cmd/announce/missing.go`\n" // <!-- doc-links: ignore (this relocation fixture deliberately names a missing source) -->

// relocatedSpec is relocationSpec as a move writes it: the two re-filing rows
// and the spec's own path, and no other line.
func relocatedSpec() string {
	moved := strings.Replace(relocationSpec, "| Priority | P1 |", "| Priority | P3 |", 1)
	moved = strings.Replace(moved, "| Release reason | Widget is in the first release. |",
		"| Release reason | Widget ships Experimental in the first release, so this is post-release work. |", 1)
	return strings.Replace(moved, relocationOldPath, relocationNewPath, 1)
}

// relocationFixture is a checkout whose HEAD holds the two fixture specs and
// the directory the citer's missing producer would lie in.
func relocationFixture(t *testing.T) string {
	t.Helper()
	return relocationFixtureOf(t, relocationSpec)
}

// relocationFixtureOf is relocationFixture with spec as the committed text of
// the spec that moves.
func relocationFixtureOf(t *testing.T, spec string) string {
	t.Helper()
	root := t.TempDir()
	writeFixtureFile(t, root, relocationOldPath, spec)
	writeFixtureFile(t, root, relocationCiterPath, relocationCiter)
	writeFixtureFile(t, root, "cmd/announce/keep.go", "package main\n")
	derivedDebtGit(t, root, "init", "-q")
	derivedDebtGit(t, root, "add", "--", "plan", "cmd")
	derivedDebtGit(t, root, "-c", "user.email=t@t", "-c", "user.name=t", "-c", "commit.gpgsign=false",
		"commit", "-q", "-m", "baseline")
	return root
}

// relocationPayload is one tool call of a subagent of session sess-a, which
// has read no door and no source: the context every gate refuses a design in.
func relocationPayload(tool string, input map[string]any) map[string]any {
	return map[string]any{"session_id": "sess-a", "agent_id": "agent-1", "tool_name": tool, "tool_input": input}
}

// TestRelocationOfASpecPassesThePreWriteHook is the move the hooks refused.
// Method: the whole pretool-writeedit chain over a subagent's Write of the
// committed spec at its new bucket path, with the two re-filing rows and its
// own path rewritten.
func TestRelocationOfASpecPassesThePreWriteHook(t *testing.T) {
	root := relocationFixture(t)
	code, _, message := runHook(t, root, "pretool-writeedit", relocationPayload(toolWrite,
		map[string]any{"file_path": relocationNewPath, "content": relocatedSpec()}))
	if code != 0 {
		t.Fatalf("the relocation of a ready spec with a line citation and no Existing Mechanisms was refused (%d):\n%s", code, message)
	}
}

// TestRelocationWithOneOtherChangedLineIsJudgedAsAnEdit is the guard on the
// recognition. Method: the same Write with one word of the Task changed, then
// with a line citation added to the Release reason row, through the whole
// chain.
func TestRelocationWithOneOtherChangedLineIsJudgedAsAnEdit(t *testing.T) {
	root := relocationFixture(t)
	edited := strings.Replace(relocatedSpec(), "Widget. This spec", "Widget, revised. This spec", 1)
	code, _, message := runHook(t, root, "pretool-writeedit", relocationPayload(toolWrite,
		map[string]any{"file_path": relocationNewPath, "content": edited}))
	if code != 2 {
		t.Fatalf("a move that also changes a line of the design exited %d, want 2:\n%s", code, message)
	}
	for _, want := range []string{
		"line-number citation in prose",
		"Missing required section: ## Existing Mechanisms",
		"a subagent cannot move a spec to ready",
	} {
		if !strings.Contains(message, want) {
			t.Errorf("the refusal does not carry %q, the refusal the same text draws as a new spec:\n%s", want, message)
		}
	}

	cited := strings.Replace(relocatedSpec(), "so this is post-release work.", "so this is post-release work (reactor.go:40).", 1)
	code, _, message = runHook(t, root, "pretool-writeedit", relocationPayload(toolWrite,
		map[string]any{"file_path": relocationNewPath, "content": cited}))
	if code != 2 {
		t.Fatalf("a move whose Release reason row cites a source line exited %d, want 2:\n%s", code, message)
	}
	if !strings.Contains(message, "reactor.go:40") {
		t.Fatalf("the refusal does not name the citation the move adds:\n%s", message)
	}
	if strings.Contains(message, "session.go:12") {
		t.Fatalf("the refusal names a citation the spec held before the move:\n%s", message)
	}
}

// TestCiterPathEditPassesThePreWriteHook is the citation repair the hooks
// refused. Method: the moved spec is written at its new path, then the whole
// chain judges a subagent's Edit that replaces the old path in the citer, a
// spec the design-source gate refuses every other edit of.
func TestCiterPathEditPassesThePreWriteHook(t *testing.T) {
	root := relocationFixture(t)
	writeFixtureFile(t, root, relocationNewPath, relocatedSpec())
	code, _, message := runHook(t, root, "pretool-writeedit", relocationPayload(toolEdit,
		map[string]any{"file_path": relocationCiterPath, "old_string": relocationOldPath, "new_string": relocationNewPath}))
	if code != 0 {
		t.Fatalf("an Edit that only repairs the path of a moved spec was refused (%d):\n%s", code, message)
	}
}

// TestCiterEditThatChangesProseIsJudgedAsAnEdit is the guard on the citer
// side. Method: the same Edit with a word of prose changed beside the path,
// an Edit that points the citation at a bucket holding no such spec, and an
// Edit that changes nothing, which re-files nothing.
func TestCiterEditThatChangesProseIsJudgedAsAnEdit(t *testing.T) {
	root := relocationFixture(t)
	writeFixtureFile(t, root, relocationNewPath, relocatedSpec())
	for name, replacement := range map[string]string{
		"a word of prose changed": "Citer follows " + relocationNewPath + " once it lands.",
		"a bucket with no spec":   "Citer waits for plan/proposals/spec-widget.md to land.",
		"nothing changed":         "Citer waits for " + relocationOldPath + " to land.",
	} {
		t.Run(name, func(t *testing.T) {
			code, _, message := runHook(t, root, "pretool-writeedit", relocationPayload(toolEdit, map[string]any{
				"file_path": relocationCiterPath, "old_string": "Citer waits for " + relocationOldPath + " to land.", "new_string": replacement,
			}))
			if code != 2 {
				t.Fatalf("the Edit exited %d, want 2:\n%s", code, message)
			}
			if !strings.Contains(message, "cannot establish design source subjects") {
				t.Fatalf("the refusal is not the design-source gate's, which refuses every edit of this spec:\n%s", message)
			}
		})
	}
}

// TestValidateSpecSkipsALandedRelocation is the post-write side. Method: the
// validate-spec hook over the moved spec once it is on disk, then over the
// same file with one more line changed.
func TestValidateSpecSkipsALandedRelocation(t *testing.T) {
	root := relocationFixture(t)
	writeFixtureFile(t, root, relocationNewPath, relocatedSpec())
	payload := relocationPayload(toolWrite, map[string]any{"file_path": relocationNewPath, "content": relocatedSpec()})
	if code, _, message := runHook(t, root, "validate-spec", payload); code != 0 {
		t.Fatalf("the validation reported a relocated spec for what its committed text held (%d):\n%s", code, message)
	}

	writeFixtureFile(t, root, relocationNewPath, strings.Replace(relocatedSpec(), "Widget. This spec", "Widget, revised. This spec", 1))
	code, _, message := runHook(t, root, "validate-spec", payload)
	if code != 2 {
		t.Fatalf("the validation of a move that also edits the design exited %d, want 2:\n%s", code, message)
	}
	if !strings.Contains(message, "Spec invalid") {
		t.Fatalf("the validation does not report the edited spec:\n%s", message)
	}
}

// TestCiterRelativePathEditPassesThePreWriteHook is the repair of a citation
// written relative to the citer, which the hooks judged as an edit. Method:
// the moved spec is written at its new path, then the whole chain judges a
// subagent's Edit that rewrites the citer's ./spec-widget.md as the path that
// names the moved spec from where the citer lies; then the same Edit pointed
// at a bucket holding no such spec, and at a path that resolves to one only
// from another directory than the citer's.
func TestCiterRelativePathEditPassesThePreWriteHook(t *testing.T) {
	root := relocationFixture(t)
	writeFixtureFile(t, root, relocationNewPath, relocatedSpec())
	edit := func(t *testing.T, replacement string) (int, string) {
		t.Helper()
		code, _, message := runHook(t, root, "pretool-writeedit", relocationPayload(toolEdit, map[string]any{
			"file_path": relocationCiterPath, "old_string": "(./spec-widget.md)", "new_string": replacement,
		}))
		return code, message
	}
	if code, message := edit(t, "(../../post-release/features/spec-widget.md)"); code != 0 {
		t.Fatalf("an Edit that only repairs the relative path of a moved spec was refused (%d):\n%s", code, message)
	}
	for name, replacement := range map[string]string{
		"a bucket with no spec":          "(../../proposals/spec-widget.md)",
		"a path one directory too short": "(../post-release/features/spec-widget.md)",
	} {
		t.Run(name, func(t *testing.T) {
			code, message := edit(t, replacement)
			if code != 2 {
				t.Fatalf("the Edit exited %d, want 2:\n%s", code, message)
			}
			if !strings.Contains(message, "cannot establish design source subjects") {
				t.Fatalf("the refusal is not the design-source gate's, which refuses every edit of this spec:\n%s", message)
			}
		})
	}
}

// TestRelocationOfAnInProgressSpecPassesTheWIPGate is the move writeSpecWIP
// refused as a new WIP item. Method: the WIP gate alone (Probe) over a Write
// of a committed in-progress spec at its new bucket path, re-filed as a move
// writes it; then its guards: that move with one word of the design changed,
// the same move of a committed ready spec, whose Status it changes, and an
// in-progress spec HEAD holds nowhere.
func TestRelocationOfAnInProgressSpecPassesTheWIPGate(t *testing.T) {
	inProgress := func(text string) string {
		return strings.Replace(text, "| Status | ready |", "| Status | in-progress |", 1)
	}
	probe := func(t *testing.T, root, file, content string) (int, string) {
		t.Helper()
		code, message, found := Probe("writeSpecWIP", Payload{ToolName: toolWrite, ToolInput: map[string]any{
			"file_path": filepath.Join(root, filepath.FromSlash(file)), "content": content,
		}}, root)
		if !found {
			t.Fatal("no pre-write check is named writeSpecWIP")
		}
		return code, message
	}
	const claim = "./le spec claim spec-widget.md"

	root := relocationFixtureOf(t, inProgress(relocationSpec))
	if code, message := probe(t, root, relocationNewPath, inProgress(relocatedSpec())); code != 0 {
		t.Fatalf("the relocation of an in-progress spec was refused as new WIP (%d):\n%s", code, message)
	}
	edited := strings.Replace(inProgress(relocatedSpec()), "Widget. This spec", "Widget, revised. This spec", 1)
	if code, message := probe(t, root, relocationNewPath, edited); code != 2 || !strings.Contains(message, claim) {
		t.Fatalf("a move of an in-progress spec that also edits its design = %d, want 2 naming %q:\n%s", code, claim, message)
	}

	ready := relocationFixture(t)
	if code, message := probe(t, ready, relocationNewPath, inProgress(relocatedSpec())); code != 2 || !strings.Contains(message, claim) {
		t.Fatalf("a move that turns a ready spec in-progress = %d, want 2 naming %q:\n%s", code, claim, message)
	}
	fresh := strings.ReplaceAll(inProgress(relocatedSpec()), "spec-widget.md", "spec-fresh.md")
	if code, message := probe(t, root, "plan/post-release/features/spec-fresh.md", fresh); code != 2 || !strings.Contains(message, "./le spec claim spec-fresh.md") {
		t.Fatalf("a new in-progress spec HEAD holds nowhere = %d, want 2:\n%s", code, message)
	}
}
