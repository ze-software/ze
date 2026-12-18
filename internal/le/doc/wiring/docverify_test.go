package docwiring

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	docindex "github.com/ze-software/ze/internal/le/doc/index"
	"github.com/ze-software/ze/internal/le/rfc"
)

// ledgerFixtureTree writes the smallest checkout the RFC freshness stage can
// judge, then generates every page that stage compares against.
//
// One enrolled summary carrying one gated requirement, its source text, and the
// two manifests the tag scanner reads. The generated pages are written by the
// real writer rather than by hand, because the property under test is that the
// stage notices a page DIVERGING from what that writer produces.
func ledgerFixtureTree(t *testing.T) string {
	t.Helper()

	// The corpus is rfc.FixtureFiles rather than a copy of it. Three packages
	// drive the gate over a synthetic tree, none can import another, and each
	// spelled the summary itself until 2026-09-21, when `Implementation` became
	// a required Meta row and all three went red on one sentence.
	files := rfc.FixtureFiles()
	files["feature-gates.txt"] = "ze_widget  internal/widget\n"

	root := t.TempDir()
	for rel, body := range files {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatalf("fixture directory: %v", err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}
	if _, err := rfc.IndexUpdate(root); err != nil {
		t.Fatalf("generate the fixture ledger pages: %v", err)
	}
	return root
}

// pageText answers the rendered text of whatever the stage returned.
func pageText(t *testing.T, page any) string {
	t.Helper()

	rendered, held := page.(docVerifyPage)
	if !held {
		t.Fatalf("the stage answered %T, want docVerifyPage", page)
	}
	return rendered.text
}

// TestTheDocVerifyStageNoLongerJudgesTheRFCLedger is AC-9 for this package.
//
// The five generated RFC files are derived and untracked, so there is no
// committed copy to compare a re-render against. A stage that still compared
// would report every checkout stale for as long as an input sat unrendered,
// and the author would charge a debt row for a file nobody is expected to hold.
func TestTheDocVerifyStageNoLongerJudgesTheRFCLedger(t *testing.T) {
	root := ledgerFixtureTree(t)
	for _, rel := range []string{"ai/RFC-REQUIREMENTS.md", "standards/rfc/enrolled.txt",
		"standards/rfc/not-enrolled.txt", "docs/features/rfc-status.md"} {
		if err := os.Remove(filepath.Join(root, filepath.FromSlash(rel))); err != nil {
			t.Fatalf("remove %s: %v", rel, err)
		}
	}
	if err := os.RemoveAll(filepath.Join(root, "standards", "rfc", "requirements")); err != nil {
		t.Fatalf("remove standards/rfc/requirements: %v", err)
	}

	page, code := discoveryIndexesStage(root)
	text := pageText(t, page)
	for _, rel := range []string{"ai/RFC-REQUIREMENTS.md", "standards/rfc/requirements", "standards/rfc/enrolled.txt",
		"standards/rfc/not-enrolled.txt", "docs/features/rfc-status.md"} {
		if strings.Contains(text, rel) {
			t.Errorf("the stage still judges %s, which is derived and untracked:\n%s", rel, text)
		}
	}
	if code != 0 {
		t.Errorf("the stage exits %d over a tree holding no generated RFC file:\n%s", code, text)
	}
}

// TestJournalStageRedOnACaptureThatDoesNotResolve drives the doc-verify
// journal stage over a committed class whose Captured: line names a check HEAD
// does not declare. The stage exits 1 and names the refusal, because a capture
// that resolves to nothing is a label, not a capture.
func TestJournalStageRedOnACaptureThatDoesNotResolve(t *testing.T) {
	root := t.TempDir()
	body := "Captured: 2026-08-12 check internal/guard.Absent proof internal/guard.TestAbsent\n\n" +
		"| Date | Spec | Surface | Symptom | Fix |\n|------|------|---------|---------|-----|\n" +
		"| 2026-08-01 | - | cli | first | fixed: x |\n| 2026-08-02 | - | cli | second | open: x |\n"
	path := filepath.Join(root, "plan", "journal", "unresolved.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"init", "--quiet", "--initial-branch=main"},
		{"add", "--all"},
		{"-c", "user.email=t@t", "-c", "user.name=t", "-c", "commit.gpgsign=false", "commit", "--quiet", "-m", "seed"},
	} {
		if output, err := exec.CommandContext(t.Context(), "git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v: %s", args[0], err, output)
		}
	}
	page, code := journalStage(root)
	if code != 1 {
		t.Fatalf("journal stage code = %d, want 1", code)
	}
	if text := pageText(t, page); !strings.Contains(text, "CAPTURE UNRESOLVED: plan/journal/unresolved.md:1: internal/guard.Absent") {
		t.Fatalf("journal stage text = %q, want the unresolved capture named", text)
	}
}

// VALIDATES: discoveryIndexesStage checks freshness of BOTH ai/DOCS-TO-CODE.md
// and ai/CODE-TO-DOCS.md, failing when either is stale and passing when both
// match the tree.
// PREVENTS: a stale ai/CODE-TO-DOCS.md silently passing `./le doc check all`.
func TestDiscoveryIndexesStageChecksBothIndexes(t *testing.T) {
	root := tree(t, map[string]string{
		"ai/.keep":        "",
		"internal/a/a.go": "// Design: docs/design.md -- a\npackage a\n\nfunc Run() {}\n",
		"docs/design.md":  "# Design\n<!-- source: internal/a/a.go -- Run -->\n",
	})
	if _, err := docindex.Update(root); err != nil {
		t.Fatalf("Update: %v", err)
	}
	if _, err := docindex.UpdateCodeIndex(root); err != nil {
		t.Fatalf("UpdateCodeIndex: %v", err)
	}

	if page, code := discoveryIndexesStage(root); code != 0 {
		t.Fatalf("fresh indexes failed with code %d:\n%s", code, pageText(t, page))
	}

	if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(docindex.CodeOutputRel)), []byte("stale\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	page, code := discoveryIndexesStage(root)
	if code == 0 {
		t.Fatalf("stale %s passed:\n%s", docindex.CodeOutputRel, pageText(t, page))
	}
	if text := pageText(t, page); !strings.Contains(text, docindex.CodeOutputRel+" is stale") {
		t.Errorf("stale %s not reported:\n%s", docindex.CodeOutputRel, text)
	}

	if _, err := docindex.UpdateCodeIndex(root); err != nil {
		t.Fatalf("restore %s: %v", docindex.CodeOutputRel, err)
	}
	if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(docindex.OutputRel)), []byte("stale\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	page, code = discoveryIndexesStage(root)
	if code == 0 {
		t.Fatalf("stale %s passed:\n%s", docindex.OutputRel, pageText(t, page))
	}
	if text := pageText(t, page); !strings.Contains(text, docindex.OutputRel+" is stale") {
		t.Errorf("stale %s not reported:\n%s", docindex.OutputRel, text)
	}
}

// VALIDATES: docHierarchyStage calls Hierarchy directly (with no mutable
// registration global), passing on a clean hierarchy tree and failing with exit
// 1 on a broken hierarchy tree.
// PREVENTS: docHierarchyStage breaking when doccheck's init() has not run, or
// silently passing hierarchy defects in `doc check all`.
func TestDocHierarchyStagePassAndFail(t *testing.T) {
	cleanRoot := tree(t, cleanHierarchyFiles())
	payload, code := docHierarchyStage(cleanRoot)
	if code != 0 {
		t.Fatalf("clean docHierarchyStage exited %d:\n%s", code, prose(payload))
	}
	if !strings.Contains(prose(payload), "documentation hierarchy is complete") {
		t.Errorf("clean docHierarchyStage text = %q", prose(payload))
	}

	brokenFiles := cleanHierarchyFiles()
	brokenFiles["docs/guide/orphan.md"] = "# Orphan\n"
	brokenRoot := tree(t, brokenFiles)
	payload, code = docHierarchyStage(brokenRoot)
	if code != 1 {
		t.Fatalf("broken docHierarchyStage exited %d, want 1:\n%s", code, prose(payload))
	}
	if !strings.Contains(prose(payload), "docs/guide/orphan.md:1") {
		t.Errorf("broken docHierarchyStage text = %q, want orphan finding", prose(payload))
	}
}

// VALIDATES: docCoverageStage fails closed when ai/doc-coverage-baseline.txt
// is absent and uncovered items exist, passes on a clean covered tree with or
// without a baseline file, and enforces the shrink-only baseline ratchet once
// present (failing on a new uncovered subsystem/file).
// PREVENTS: `./le doc check all` silently skipping documentation coverage when
// ai/doc-coverage-baseline.txt is missing or deleted.
func TestDocIndexCheckRunsCoverageBaseline(t *testing.T) {
	noBaselineUncovered := tree(t, map[string]string{
		"internal/plugins/demo/demo.go": "package demo\n",
	})
	payload, code := docCoverageStage(noBaselineUncovered)
	if code != 1 {
		t.Fatalf("docCoverageStage without baseline on uncovered tree exited %d, want 1:\n%s", code, prose(payload))
	}
	if !strings.Contains(prose(payload), "internal/plugins/demo") {
		t.Errorf("docCoverageStage failure omitted internal/plugins/demo:\n%s", prose(payload))
	}

	coveredNoBaseline := tree(t, map[string]string{
		"ai/doors/system.md":                 "# System\n",
		"docs/architecture/demo/overview.md": "# Demo\n",
		"internal/plugins/demo/README.md": "# Demo (internal/plugins/demo)\n\n" +
			"Owns demo behavior.\n\n" +
			"## Primary design document (read first)\n\n" +
			"- `docs/architecture/demo/overview.md`\n\n" + // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
			"## What to read before editing\n\n" +
			"| Document | Why |\n|----------|-----|\n" +
			"| `ai/doors/system.md` | Platform boundaries |\n\n" +
			"## Packages here\n\n" +
			"- `internal/plugins/demo` -- demo plugin\n", // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
		"internal/plugins/demo/demo.go": "// Design: docs/architecture/demo/overview.md -- demo\npackage demo\n",
	})
	payload, code = docCoverageStage(coveredNoBaseline)
	if code != 0 {
		t.Fatalf("clean docCoverageStage without baseline exited %d, want 0:\n%s", code, prose(payload))
	}

	root := tree(t, map[string]string{
		"ai/doors/system.md":                 "# System\n",
		"docs/architecture/demo/overview.md": "# Demo\n",
		"internal/plugins/demo/README.md": "# Demo (internal/plugins/demo)\n\n" +
			"Owns demo behavior.\n\n" +
			"## Primary design document (read first)\n\n" +
			"- `docs/architecture/demo/overview.md`\n\n" + // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
			"## What to read before editing\n\n" +
			"| Document | Why |\n|----------|-----|\n" +
			"| `ai/doors/system.md` | Platform boundaries |\n\n" +
			"## Packages here\n\n" +
			"- `internal/plugins/demo` -- demo plugin\n", // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
		"internal/plugins/demo/demo.go": "// Design: docs/architecture/demo/overview.md -- demo\npackage demo\n",
		"ai/doc-coverage-baseline.txt":  "# empty baseline\n",
	})

	payload, code = docCoverageStage(root)
	if code != 0 {
		t.Fatalf("clean docCoverageStage exited %d, want 0:\n%s", code, prose(payload))
	}

	uncoveredFile := filepath.Join(root, "internal", "plugins", "undoc", "undoc.go")
	if err := os.MkdirAll(filepath.Dir(uncoveredFile), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(uncoveredFile, []byte("package undoc\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	payload, code = docCoverageStage(root)
	if code != 1 {
		t.Fatalf("uncovered docCoverageStage exited %d, want 1:\n%s", code, prose(payload))
	}
	if !strings.Contains(prose(payload), "internal/plugins/undoc") {
		t.Errorf("docCoverageStage failure omitted internal/plugins/undoc:\n%s", prose(payload))
	}
}
