// VALIDATES: CheckHierarchy verifies documentation hierarchy invariants (door
// targets, directory README coverage, local README link validity, root
// reachability, non-docs index trees, and ai/INDEX.md path integrity) over
// clean and broken fixtures, handles strict markdown fences and inline code
// spans, and respects gitignored subtrees while working cleanly in non-git
// fixture directories.
// PREVENTS: broken door-base headers, missing directory READMEs, broken local
// README links, orphan docs unreachable from docs/README.md, missing non-docs
// index entries, and unprefixed/missing markdown paths in ai/INDEX.md slipping
// into the repository.

package docwiring

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func cleanHierarchyFiles() map[string]string {
	return map[string]string{
		"internal/.keep":       "",
		"ai/doors/README.md":   "# Doors\n\n- `system.md`\n",
		"ai/doors/system.md":   "# System\n\n<!-- door-base: internal -->\n",
		"docs/README.md":       "# Docs\n\n- [Overview](overview.md)\n- `guide/`\n",
		"docs/overview.md":     "# Overview\n",
		"docs/guide/README.md": "# Guide\n\n- [Intro](intro.md)\n",
		"docs/guide/intro.md":  "# Intro\n",
		"ai/INDEX.md":          "# Index\n\n- `docs/overview.md`\n- `docs/guide/intro.md#getting-started`\n- `ai/doors/<subsystem>.md`\n", // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
	}
}

func TestCheckHierarchyPassesCleanTree(t *testing.T) {
	root := tree(t, cleanHierarchyFiles())

	report, err := CheckHierarchy(root)
	if err != nil {
		t.Fatalf("CheckHierarchy: %v", err)
	}
	if len(report.Findings) != 0 {
		t.Fatalf("clean tree produced findings:\n%s", report.Text())
	}
	if !strings.Contains(report.Text(), "documentation hierarchy is complete") {
		t.Errorf("unexpected summary: %q", report.Text())
	}

	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	if strings.Contains(string(raw), "_") {
		t.Errorf("report JSON contains snake_case keys: %s", raw)
	}
}

func TestCheckHierarchyReportsMissingSubdirReadme(t *testing.T) {
	files := cleanHierarchyFiles()
	delete(files, "docs/guide/README.md")
	root := tree(t, files)

	report, err := CheckHierarchy(root)
	if err != nil {
		t.Fatalf("CheckHierarchy: %v", err)
	}
	foundReadme := false
	foundUnreachable := false
	for _, f := range report.Findings {
		if f.Check == hierarchyCheckReadmeCoverage && f.Path == "docs/guide" {
			foundReadme = true
		}
		if f.Check == hierarchyCheckRootReachability && f.Path == "docs/guide/intro.md:1" {
			foundUnreachable = true
		}
	}
	if !foundReadme {
		t.Errorf("expected readme-coverage finding for docs/guide:\n%s", report.Text())
	}
	if !foundUnreachable {
		t.Errorf("expected root-reachability finding for docs/guide/intro.md:1:\n%s", report.Text())
	}
}

func TestCheckHierarchyReportsOrphanDocAndUnlinkedSubdir(t *testing.T) {
	files := cleanHierarchyFiles()
	files["docs/guide/orphan.md"] = "# Orphan\n"
	files["docs/secret/README.md"] = "# Secret\n\n- [Note](note.md)\n"
	files["docs/secret/note.md"] = "# Note\n"
	root := tree(t, files)

	report, err := CheckHierarchy(root)
	if err != nil {
		t.Fatalf("CheckHierarchy: %v", err)
	}
	wantChecks := map[string]bool{
		hierarchyCheckReadmeCoverage + ":docs/guide/README.md:1":    false,
		hierarchyCheckReadmeCoverage + ":docs/README.md:1":          false,
		hierarchyCheckRootReachability + ":docs/guide/orphan.md:1":  false,
		hierarchyCheckRootReachability + ":docs/secret/README.md:1": false,
		hierarchyCheckRootReachability + ":docs/secret/note.md:1":   false,
	}
	for _, f := range report.Findings {
		key := f.Check + ":" + f.Path
		if _, ok := wantChecks[key]; ok {
			wantChecks[key] = true
		}
	}
	for key, seen := range wantChecks {
		if !seen {
			t.Errorf("missing expected finding %s in:\n%s", key, report.Text())
		}
	}
}

func TestCheckHierarchyReportsBrokenDoorBaseTarget(t *testing.T) {
	files := cleanHierarchyFiles()
	files["ai/doors/system.md"] = "# System\n\n<!-- door-base: internal internal/does-not-exist -->\n"
	root := tree(t, files)

	report, err := CheckHierarchy(root)
	if err != nil {
		t.Fatalf("CheckHierarchy: %v", err)
	}
	if len(report.Findings) != 1 {
		t.Fatalf("got %d findings, want 1:\n%s", len(report.Findings), report.Text())
	}
	got := report.Findings[0]
	if got.Check != hierarchyCheckDoorTargets || got.Path != "ai/doors/system.md:1" || !strings.Contains(got.Message, "internal/does-not-exist") {
		t.Errorf("unexpected finding: %+v", got)
	}
}

func TestCheckHierarchyReportsUnprefixedAndMissingIndexPaths(t *testing.T) {
	files := cleanHierarchyFiles()
	files["ai/INDEX.md"] = "# Index\n\n- `docs/overview.md`\n- `wire/attributes.md`\n- `core-design.md`\n- `docs/missing.md`\n" // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
	root := tree(t, files)

	report, err := CheckHierarchy(root)
	if err != nil {
		t.Fatalf("CheckHierarchy: %v", err)
	}
	if len(report.Findings) != 3 {
		t.Fatalf("got %d findings, want 3:\n%s", len(report.Findings), report.Text())
	}
	text := report.Text()
	for _, want := range []string{"wire/attributes.md", "core-design.md", "docs/missing.md"} {
		if !strings.Contains(text, want) {
			t.Errorf("report missing %q:\n%s", want, text)
		}
	}
}

func TestCheckHierarchySkipsGitignoredDocsSubtreesAndFileOnlyRules(t *testing.T) {
	files := cleanHierarchyFiles()
	files[".gitignore"] = "docs/research/comparison/\nai/PACKAGE-MAP.md\norphan.md/\n"
	files["ai/INDEX.md"] += "- `ai/PACKAGE-MAP.md`\n"
	root := nativeGitTree(t, files)
	// Write a gitignored markdown file with no README inside the ignored subtree.
	ignoredPath := filepath.Join(root, "docs", "research", "comparison", "notes.md")
	if err := os.MkdirAll(filepath.Dir(ignoredPath), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ignoredPath, []byte("# Private comparison\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	report, err := CheckHierarchy(root)
	if err != nil {
		t.Fatalf("CheckHierarchy: %v", err)
	}
	if len(report.Findings) != 0 {
		t.Fatalf("gitignored subtree or generated index entry drew findings:\n%s", report.Text())
	}

	// A directory-only gitignore rule (`orphan.md/`) must NOT ignore a regular
	// markdown file named `docs/guide/orphan.md`. <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
	orphanPath := filepath.Join(root, "docs", "guide", "orphan.md")
	if err := os.WriteFile(orphanPath, []byte("# Orphan\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	report, err = CheckHierarchy(root)
	if err != nil {
		t.Fatalf("CheckHierarchy with orphan.md: %v", err)
	}
	foundOrphan := false
	for _, f := range report.Findings {
		if f.Check == hierarchyCheckRootReachability && f.Path == "docs/guide/orphan.md:1" {
			foundOrphan = true
		}
	}
	if !foundOrphan {
		t.Errorf("directory-only gitignore rule falsely ignored regular file docs/guide/orphan.md:\n%s", report.Text())
	}
}

// VALIDATES: strict CommonMark fence tracking ignores mismatched closing fences
// (`~~~` inside ```` ``` ````) and single-line inline backtick spans
// (```` ```foo``` ````).
// PREVENTS: a single-line triple-backtick span flipping inFence and silencing
// the rest of the file, or a mismatched fence closing a code block early.
func TestCheckHierarchyStrictFenceTracking(t *testing.T) {
	files := cleanHierarchyFiles()
	files["ai/INDEX.md"] = "# Index\n\n" +
		"```markdown\n" +
		"~~~\n" +
		"- `docs/inside-fence-must-be-skipped.md`\n" + // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
		"```\n\n" +
		"```single-line-span``` followed by `docs/after-single-line-missing.md`\n"
	root := tree(t, files)

	report, err := CheckHierarchy(root)
	if err != nil {
		t.Fatalf("CheckHierarchy: %v", err)
	}
	if len(report.Findings) != 1 {
		t.Fatalf("got %d findings, want 1:\n%s", len(report.Findings), report.Text())
	}
	if !strings.Contains(report.Findings[0].Message, "docs/after-single-line-missing.md") {
		t.Errorf("unexpected finding: %+v", report.Findings[0])
	}
}

// VALIDATES: checkIndexPaths skips external URLs ending in `.md` and reports
// ENOTDIR typos (path traversing through a regular file) as an index-paths
// finding rather than an exit-2 operational error.
// PREVENTS: https://.../README.md false positives or ENOTDIR crashing the gate.
func TestCheckHierarchyIndexPathsSkipsExternalURLsAndHandlesENOTDIR(t *testing.T) {
	files := cleanHierarchyFiles()
	files["ai/INDEX.md"] = "# Index\n\n" +
		"- `https://example.com/repo/README.md`\n" +
		"- `http://example.com/doc.md`\n" +
		"- `mailto:ops@example.com/notes.md`\n" +
		"- `docs/overview.md/sub.md`\n" // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
	root := tree(t, files)

	payload, code := Hierarchy(root)
	if code != 1 {
		t.Fatalf("Hierarchy exited %d, want 1 (finding, not operational error 2): %#v", code, payload)
	}
	report, ok := payload.(HierarchyReport)
	if !ok {
		t.Fatalf("Hierarchy returned %T, want HierarchyReport", payload)
	}
	if len(report.Findings) != 1 {
		t.Fatalf("got %d findings, want 1:\n%s", len(report.Findings), report.Text())
	}
	if report.Findings[0].Check != hierarchyCheckIndexPaths || !strings.Contains(report.Findings[0].Message, "docs/overview.md/sub.md") {
		t.Errorf("unexpected finding: %+v", report.Findings[0])
	}
}

// VALIDATES: leading `/` links are rejected (both not satisfying coverage and
// reported as broken readme-links), inline-code markdown links do not satisfy
// coverage, and broken relative links inside README.md are reported with line
// numbers.
// PREVENTS: broken absolute links, literal code examples, or stale README
// links silently passing hierarchy verification.
func TestCheckHierarchyRejectsLeadingSlashInlineCodeAndBrokenReadmeLinks(t *testing.T) {
	files := cleanHierarchyFiles()
	files["docs/guide/orphan.md"] = "# Orphan\n"
	files["docs/guide/README.md"] = "# Guide\n\n" +
		"- [Intro](/guide/intro.md)\n" +
		"- Example: `[Orphan](orphan.md)`\n" +
		"- [Missing](does-not-exist.md)\n" +
		"- [MissingDir](no-such-dir/)\n"
	root := tree(t, files)

	report, err := CheckHierarchy(root)
	if err != nil {
		t.Fatalf("CheckHierarchy: %v", err)
	}
	text := report.Text()
	for _, want := range []string{
		"readme-links: docs/guide/README.md:3: link /guide/intro.md starts with /",
		"readme-links: docs/guide/README.md:5: link does-not-exist.md does not resolve on disk",
		"readme-links: docs/guide/README.md:6: link no-such-dir/ does not resolve on disk",
		"readme-coverage: docs/guide/README.md:1: does not link intro.md",
		"readme-coverage: docs/guide/README.md:1: does not link orphan.md",
		"root-reachability: docs/guide/intro.md:1:",
		"root-reachability: docs/guide/orphan.md:1:",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing expected finding %q in:\n%s", want, text)
		}
	}
	if strings.Contains(text, "docs/guide/README.md:4:") {
		t.Errorf("inline-code example on line 4 was reported as a broken link:\n%s", text)
	}
}

// VALIDATES: non-docs index trees (ai/patterns, ai/doors, ai/digests, and
// standards with child directories) enforce README sibling and child coverage.
// PREVENTS: unindexed patterns, doors, digests, or standards folders escaping
// the hierarchy gate.
func TestCheckHierarchyCoversNonDocsIndexTrees(t *testing.T) {
	files := cleanHierarchyFiles()
	files["ai/patterns/README.md"] = "# Patterns\n\n- [cli.md](cli.md)\n"
	files["ai/patterns/cli.md"] = "# CLI\n"
	files["ai/patterns/unlinked.md"] = "# Unlinked\n"
	files["standards/README.md"] = "# Standards\n\n- [rfc/](rfc/README.md)\n" // <!-- doc-links: ignore (a link relative to the standards/README.md this fixture writes) -->
	files["standards/rfc/README.md"] = "# RFC\n"
	files["standards/unlinked-pub/short/spec.md"] = "# Unlinked Publisher\n"
	root := tree(t, files)

	report, err := CheckHierarchy(root)
	if err != nil {
		t.Fatalf("CheckHierarchy: %v", err)
	}
	text := report.Text()
	for _, want := range []string{
		"readme-coverage: ai/patterns/README.md:1: does not link unlinked.md",
		"readme-coverage: standards/README.md:1: does not link child directory unlinked-pub/",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing expected finding %q in:\n%s", want, text)
		}
	}
}

// VALIDATES: resolveDocLink prefers a readmeDir-relative target over a
// repo-root-relative `docs/...` fallback when a nested `docs/` directory exists.
// PREVENTS: a link inside `docs/guide/README.md` to `docs/local.md` silently <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
// resolving to `docs/local.md` instead of `docs/guide/docs/local.md`, the <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
// file under the README's own directory.
func TestCheckHierarchyPrefersReadmeDirRelativeOverDocsRootFallback(t *testing.T) {
	files := cleanHierarchyFiles()
	files["docs/local.md"] = "# Root Local\n"
	files["docs/README.md"] += "- [Root Local](local.md)\n"
	files["docs/guide/README.md"] += "- [Nested Docs](docs/README.md)\n"
	files["docs/guide/docs/README.md"] = "# Nested Docs\n\n- [Local](local.md)\n"
	files["docs/guide/docs/local.md"] = "# Nested Local\n"
	root := tree(t, files)

	report, err := CheckHierarchy(root)
	if err != nil {
		t.Fatalf("CheckHierarchy: %v", err)
	}
	if len(report.Findings) != 0 {
		t.Fatalf("nested docs/ subdirectory drew findings:\n%s", report.Text())
	}
}

// VALIDATES: every file finding from CheckHierarchy carries a `:<line>` suffix
// matched by docVerifyPathRE so docVerifyPage.FailingPaths can attribute it.
// PREVENTS: unattributable hierarchy reds in `le doc check all`.
func TestCheckHierarchyFileFindingsCarryLineAttribution(t *testing.T) {
	files := cleanHierarchyFiles()
	files["ai/doors/system.md"] = "# System\n\n<!-- door-base: internal internal/absent -->\n"
	files["docs/guide/orphan.md"] = "# Orphan\n"
	files["docs/guide/README.md"] += "- [Broken](missing.md)\n"
	files["ai/INDEX.md"] += "- `docs/missing.md`\n" // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
	root := tree(t, files)

	report, err := CheckHierarchy(root)
	if err != nil {
		t.Fatalf("CheckHierarchy: %v", err)
	}
	if len(report.Findings) == 0 {
		t.Fatal("expected findings")
	}
	for _, f := range report.Findings {
		if !docVerifyPathRE.MatchString(f.Path) {
			t.Errorf("finding path %q does not match docVerifyPathRE (check=%s)", f.Path, f.Check)
		}
	}
}

// VALIDATES: CheckHierarchy enforces subsystem README.md presence, required
// headings, rejection of catch-all docs/architecture/core-design.md as primary
// design doc, and local link resolution while respecting pre-existing baseline
// entries for missing READMEs.
// PREVENTS: new subsystems landing without README.md or with broken/catch-all
// primary design doc pointers.
func TestHierarchyChecksSubsystemReadme(t *testing.T) {
	base := func() map[string]string {
		files := cleanHierarchyFiles()
		files["docs/README.md"] += "- `architecture/`\n"
		files["docs/architecture/README.md"] = "# Architecture\n\n- [Core](core-design.md)\n- [Firewall](firewall.md)\n"
		files["docs/architecture/core-design.md"] = "# Core Design\n"
		files["docs/architecture/firewall.md"] = "# Firewall\n"
		return files
	}

	t.Run("missing readme reported without baseline and exempted when baselined", func(t *testing.T) {
		files := base()
		files["internal/component/firewall/fw.go"] = "package firewall\n"
		root := tree(t, files)

		report, err := CheckHierarchy(root)
		if err != nil {
			t.Fatalf("CheckHierarchy: %v", err)
		}
		foundMissing := false
		for _, f := range report.Findings {
			if f.Check == hierarchyCheckSubsystemReadme && f.Path == "internal/component/firewall" {
				foundMissing = true
			}
		}
		if !foundMissing {
			t.Fatalf("expected subsystem-readme finding for missing README.md:\n%s", report.Text())
		}

		// Baselining firewall exempts its missing README.md, while a new
		// unbaselined plugin still fails.
		files["ai/doc-coverage-baseline.txt"] = "internal/component/firewall\n"
		files["internal/plugins/newplug/plug.go"] = "package newplug\n"
		rootWithBaseline := tree(t, files)

		report, err = CheckHierarchy(rootWithBaseline)
		if err != nil {
			t.Fatalf("CheckHierarchy(baselined): %v", err)
		}
		foundNew := false
		for _, f := range report.Findings {
			if f.Check == hierarchyCheckSubsystemReadme && f.Path == "internal/component/firewall" {
				t.Errorf("baselined missing README drew finding: %+v", f)
			}
			if f.Check == hierarchyCheckSubsystemReadme && f.Path == "internal/plugins/newplug" {
				foundNew = true
			}
		}
		if !foundNew {
			t.Fatalf("expected subsystem-readme finding for unbaselined internal/plugins/newplug:\n%s", report.Text())
		}
	})

	t.Run("rejects missing sections catch-all primary and broken links", func(t *testing.T) {
		files := base()
		files["internal/component/firewall/fw.go"] = "package firewall\n"
		files["internal/component/firewall/README.md"] = "# Firewall\n\nOwns firewall.\n\n" +
			"## Primary design document (read first)\n\n" +
			"- `docs/architecture/core-design.md`\n\n" +
			"## What to read before editing\n\n" +
			"| Document | Why |\n|----------|-----|\n" +
			"| `docs/architecture/missing.md` | Broken link |\n" // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
		root := tree(t, files)

		report, err := CheckHierarchy(root)
		if err != nil {
			t.Fatalf("CheckHierarchy: %v", err)
		}
		text := report.Text()
		for _, want := range []string{
			"docs/architecture/core-design.md",
			"docs/architecture/missing.md",
			"## Packages here",
		} {
			if !strings.Contains(text, want) {
				t.Errorf("expected finding mentioning %q in:\n%s", want, text)
			}
		}
	})

	t.Run("accepts valid subsystem readme", func(t *testing.T) {
		files := base()
		files["internal/component/firewall/fw.go"] = "package firewall\n"
		files["internal/component/firewall/README.md"] = "# Firewall (internal/component/firewall)\n\n" +
			"Owns firewall lowering and verification.\n\n" +
			"## Primary design document (read first)\n\n" +
			"- `docs/architecture/firewall.md`\n\n" + // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
			"## What to read before editing\n\n" +
			"| Document | Why |\n|----------|-----|\n" +
			"| `ai/doors/system.md` | Platform boundaries |\n\n" +
			"## Packages here\n\n" +
			"- `internal/component/firewall` -- firewall component\n"
		root := tree(t, files)

		report, err := CheckHierarchy(root)
		if err != nil {
			t.Fatalf("CheckHierarchy: %v", err)
		}
		if len(report.Findings) != 0 {
			t.Fatalf("valid subsystem README drew findings:\n%s", report.Text())
		}
	})
}

// VALIDATES: CheckHierarchy passes with ai/doors/system.md as the sole door
// under ai/doors/ and enforces valid local README.md indexes (with dedicated
// docs/architecture/ primary design docs) across cmd/*, pkg/*, top-level
// internal/*, deploy, test, and examples/plugin.
// PREVENTS: retiring coarse group doors from breaking door-target checks or
// leaving non-subsystem code trees unchecked by `le doc check hierarchy`.
func TestCheckHierarchyCoversNonSubsystemTreesAndSingleSystemDoor(t *testing.T) {
	makeReadme := func(title, dir, doc, pkgs string) string {
		return "# " + title + " (" + dir + ")\n\n" +
			"Owns " + title + ".\n\n" +
			"## Primary design document (read first)\n\n" +
			"- `" + doc + "`\n\n" +
			"## What to read before editing\n\n" +
			"| Document | Why |\n|----------|-----|\n" +
			"| `ai/doors/system.md` | Platform boundaries |\n\n" +
			"## Packages here\n\n" +
			pkgs + "\n"
	}

	base := func() map[string]string {
		return map[string]string{
			"ai/doors/README.md":                  "# Doors\n\n- [system.md](system.md)\n",
			"ai/doors/system.md":                  "# System\n\n<!-- door-base: pkg cmd internal -->\n",
			"docs/README.md":                      "# Docs\n\n- [Architecture](architecture/README.md)\n",
			"docs/architecture/README.md":         "# Architecture\n\n- [Core](core-design.md)\n- [le](le-tooling.md)\n- [ze](ze-bin.md)\n- [SDK](plugin-sdk.md)\n- [Deploy](deploy.md)\n- [Test](testing.md)\n- [Example](plugin-example.md)\n",
			"docs/architecture/core-design.md":    "# Core Design\n",
			"docs/architecture/le-tooling.md":     "# le Tooling\n",
			"docs/architecture/ze-bin.md":         "# ze Binary\n",
			"docs/architecture/plugin-sdk.md":     "# Plugin SDK\n",
			"docs/architecture/deploy.md":         "# Deploy\n",
			"docs/architecture/testing.md":        "# Testing\n",
			"docs/architecture/plugin-example.md": "# Plugin Example\n",
			"ai/INDEX.md":                         "# Index\n\n- `docs/architecture/le-tooling.md`\n",
			"cmd/ze/main.go":                      "package main\n",
			"cmd/ze/README.md":                    makeReadme("ze", "cmd/ze", "docs/architecture/ze-bin.md", "- `.` -- ze entry point"),
			"pkg/plugin/sdk/sdk.go":               "package sdk\n",
			"pkg/plugin/README.md":                makeReadme("Plugin SDK", "pkg/plugin", "docs/architecture/plugin-sdk.md", "- `sdk` -- plugin SDK"),
			"internal/le/tool.go":                 "package le\n",
			"internal/le/README.md":               makeReadme("le", "internal/le", "docs/architecture/le-tooling.md", "- `.` -- le tooling"),
			"deploy/docker/Dockerfile":            "FROM scratch\n",
			"deploy/README.md":                    makeReadme("Deploy", "deploy", "docs/architecture/deploy.md", "- `docker/` -- container images"), // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
			"test/functional/smoke.ci":            "# smoke\n",
			"test/README.md":                      makeReadme("Test", "test", "docs/architecture/testing.md", "- `functional/` -- functional tests"),
			"examples/plugin/go/main.go":          "package main\n",
			"examples/plugin/README.md":           makeReadme("Plugin Example", "examples/plugin", "docs/architecture/plugin-example.md", "- `go` -- Go example plugin"),
		}
	}

	t.Run("passes with single system door and valid non-subsystem readmes", func(t *testing.T) {
		root := tree(t, base())
		report, err := CheckHierarchy(root)
		if err != nil {
			t.Fatalf("CheckHierarchy: %v", err)
		}
		if len(report.Findings) != 0 {
			t.Fatalf("clean single-door tree drew findings:\n%s", report.Text())
		}
	})

	t.Run("reports missing readmes on non-subsystem trees", func(t *testing.T) {
		files := base()
		missingDirs := []string{"cmd/ze", "pkg/plugin", "internal/le", "deploy", "test", "examples/plugin"}
		for _, dir := range missingDirs {
			delete(files, dir+"/README.md")
		}
		root := tree(t, files)

		report, err := CheckHierarchy(root)
		if err != nil {
			t.Fatalf("CheckHierarchy: %v", err)
		}
		seen := make(map[string]bool)
		for _, f := range report.Findings {
			if f.Check == hierarchyCheckSubsystemReadme {
				seen[f.Path] = true
			}
		}
		for _, dir := range missingDirs {
			if !seen[dir] {
				t.Errorf("missing subsystem-readme finding for %s in:\n%s", dir, report.Text())
			}
		}
	})

	t.Run("rejects catch-all core-design.md primary on internal/le", func(t *testing.T) {
		files := base()
		files["internal/le/README.md"] = makeReadme("le", "internal/le", "docs/architecture/core-design.md", "- `.` -- le tooling")
		root := tree(t, files)

		report, err := CheckHierarchy(root)
		if err != nil {
			t.Fatalf("CheckHierarchy: %v", err)
		}
		if len(report.Findings) != 1 {
			t.Fatalf("got %d findings, want 1:\n%s", len(report.Findings), report.Text())
		}
		got := report.Findings[0]
		if got.Check != hierarchyCheckSubsystemReadme {
			t.Errorf("finding check = %q, want %q", got.Check, hierarchyCheckSubsystemReadme)
		}
		if !strings.HasPrefix(got.Path, "internal/le/README.md:") {
			t.Errorf("finding path = %q, want prefix internal/le/README.md:", got.Path)
		}
		if !strings.Contains(got.Message, "docs/architecture/core-design.md") {
			t.Errorf("finding message = %q, want core-design.md mention", got.Message)
		}
	})
}
