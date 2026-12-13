// VALIDATES: spec-le-is-a-ze-binary AC-11 -- the reverse index from `// Design:`
// headers is derived from the tree, and a tree the generator cannot read is
// refused rather than described.
// PREVENTS: an unreadable file counted as a file that cites no design doc,
// whose write half then commits that omission into ai/DOCS-TO-CODE.md.

package docindex

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/env"
)

// tree writes a fixture checkout and answers its root.
func tree(t *testing.T, files map[string]string) string {
	t.Helper()

	root := t.TempDir()
	for rel, body := range files {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatalf("fixture directory: %v", err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatalf("fixture file: %v", err)
		}
	}
	return root
}

func TestBuildReadsTheDesignHeader(t *testing.T) {
	root := tree(t, map[string]string{
		"internal/a/a.go": "// Design: docs/architecture/x.md -- the topic\npackage a\n",
	})

	refs, err := Build(root)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if len(refs) != 1 {
		t.Fatalf("Build found %d references, want 1: %+v", len(refs), refs)
	}
	if refs[0].Doc != "docs/architecture/x.md" || refs[0].File != "internal/a/a.go" {
		t.Errorf("reference is %+v", refs[0])
	}
	if refs[0].Topic != "the topic" {
		t.Errorf("topic is %q, want the separator removed", refs[0].Topic)
	}
}

func TestBuildRefusesAFileItCannotRead(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads a mode-000 file, so the case cannot be built")
	}
	root := tree(t, map[string]string{
		"internal/a/a.go": "// Design: docs/architecture/x.md -- the topic\npackage a\n",
	})
	if err := os.Chmod(filepath.Join(root, "internal", "a", "a.go"), 0o000); err != nil {
		t.Fatalf("chmod: %v", err)
	}

	_, err := Build(root)
	if err == nil {
		t.Fatal("Build described a tree holding a file it could not read")
	}
	if !strings.Contains(err.Error(), "a.go") {
		t.Errorf("the error does not name the file: %v", err)
	}
}

func TestBuildReportsADanglingSymbolicLink(t *testing.T) {
	// A link whose target is gone is a directory entry that is STILL THERE and
	// cannot be read. Skipping it drops every citation the file made, and the
	// write half then commits that omission.
	root := tree(t, map[string]string{
		"internal/a/a.go": "// Design: docs/architecture/x.md -- topic\npackage a\n",
	})
	if err := os.Symlink(filepath.Join(root, "gone.go"), filepath.Join(root, "internal", "a", "b.go")); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	if _, err := Build(root); err == nil {
		t.Fatal("Build described a tree holding a link that resolves to nothing")
	}
}

// TestBuildReadsADesignLinePastLine25 is the header extent the index shares
// with docconsistency.DesignHeader. Method: a file whose `// Design:` line is
// line 27, after a long package comment, as in
// internal/component/command/registry/registry.go. A 25-line scan left that
// file out of ai/DOCS-TO-CODE.md while `./le doc consistency` judged its page.
func TestBuildReadsADesignLinePastLine25(t *testing.T) {
	deep := strings.Repeat("// Package widget is described at length.\n", 25) + "//\n"
	root := tree(t, map[string]string{
		"internal/a/a.go": deep + "// Design: docs/architecture/deep.md -- deep\npackage a\n",
	})

	refs, err := Build(root)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	want := Reference{Doc: "docs/architecture/deep.md", File: "internal/a/a.go", Topic: "deep"}
	if len(refs) != 1 || refs[0] != want {
		t.Fatalf("Build = %+v, want [%+v]", refs, want)
	}
}

// TestBuildIndexesEveryPageOfAHeaderLineAndNoLineAfterIt is the page rule.
// Method: one header line naming two pages, a line naming no page, a line
// naming a path that is not markdown, and a line after the package clause;
// only the two pages are indexed, each with the line's topic.
func TestBuildIndexesEveryPageOfAHeaderLineAndNoLineAfterIt(t *testing.T) {
	root := tree(t, map[string]string{
		"internal/a/a.go": "// Design: docs/architecture/one.md, docs/architecture/two.md -- both\n" +
			"// Design: (none -- a generated file)\n" +
			"// Design: docs/architecture/one -- not a page\n" +
			"package a\n\n// Design: docs/architecture/late.md -- after the header\n",
	})

	refs, err := Build(root)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	want := []Reference{
		{Doc: "docs/architecture/one.md", File: "internal/a/a.go", Topic: "both"},
		{Doc: "docs/architecture/two.md", File: "internal/a/a.go", Topic: "both"},
	}
	if !slices.Equal(refs, want) {
		t.Fatalf("Build = %+v, want %+v", refs, want)
	}
}

func TestARunOfCitationsCrossesFromBulletsIntoATable(t *testing.T) {
	// InlineRefs is the boundary, so the case one BELOW it must still be
	// bullets and the case one above must be a table.
	var refs []Reference
	for i := range InlineRefs {
		refs = append(refs, Reference{Doc: "docs/a.md", File: string(rune('a' + i)), Topic: "t"})
	}
	if page := Render(refs); strings.Contains(page, "| File | Topic |") {
		t.Errorf("a list at the bound became a table:\n%s", page)
	}

	refs = append(refs, Reference{Doc: "docs/a.md", File: "z", Topic: "t"})
	if page := Render(refs); !strings.Contains(page, "| File | Topic |") {
		t.Errorf("a list past the bound stayed bullets:\n%s", page)
	}
}

func TestTheWholeIndexIsRenderedByteForByte(t *testing.T) {
	// The blank line between two sections also stops the file. The file has one
	// newline after its final reference and a blank line before each heading.
	// A VERDICT comparison cannot see either fact, but both affect the committed
	// index bytes.
	const want = "# Documentation to Code Index\n" +
		"\n" +
		"<!-- GENERATED by ./le doc index update -- do not edit -->\n" +
		"<!-- Regenerate: ./le doc index update -->\n" +
		"\n" +
		"Given a doc, every code path linked to it by a Go `// Design:` header or\n" +
		"a doc `<!-- source: -->` anchor. The exact mirror of `ai/CODE-TO-DOCS.md`.\n" +
		"See `ai/rules/go-standards.md`.\n" +
		"\n" +
		"## `docs/a.md`\n" + // <!-- doc-links: ignore (a synthetic path in a test fixture; these tests are about dead-path detection, so the paths must not resolve) -->
		"\n" +
		"- `a.go` -- one\n" +
		"\n" +
		"## `docs/b.md`\n" + // <!-- doc-links: ignore (a synthetic path in a test fixture; these tests are about dead-path detection, so the paths must not resolve) -->
		"\n" +
		"- `b.go`\n"

	got := Render([]Reference{
		{Doc: "docs/a.md", File: "a.go", Topic: "one"},
		{Doc: "docs/b.md", File: "b.go"},
	})
	if got != want {
		t.Errorf("the index is rendered differently:\nwant:\n%q\ngot:\n%q", want, got)
	}
}

func TestFourCitationsOfOneDocumentAreATable(t *testing.T) {
	// A test that uses InlineRefs cannot detect a moved constant, so this test
	// names the literal size that changes a list into a table.
	var refs []Reference
	for _, file := range []string{"a.go", "b.go", "c.go"} {
		refs = append(refs, Reference{Doc: "docs/a.md", File: file, Topic: "t"})
	}
	if page := Render(refs); strings.Contains(page, "| File | Topic |") {
		t.Errorf("three citations became a table:\n%s", page)
	}

	refs = append(refs, Reference{Doc: "docs/a.md", File: "d.go", Topic: "t"})
	if page := Render(refs); !strings.Contains(page, "| File | Topic |") {
		t.Errorf("four citations stayed bullets:\n%s", page)
	}
}

func TestCheckWritesAnIndexThatWasNeverThere(t *testing.T) {
	// The index is gitignored, so a clean checkout does not contain it. A
	// missing index is not stale. Reporting it as stale failed the doc gate on
	// fresh clones but passed after a user ran the generator.
	root := tree(t, map[string]string{
		"ai/.keep":        "",
		"internal/a/a.go": "// Design: docs/architecture/x.md -- topic\npackage a\n",
	})

	report, err := Check(root)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if !report.Generated || report.Stale {
		t.Errorf("a missing index was reported as %+v", report)
	}

	fresh, err := Check(root)
	if err != nil {
		t.Fatalf("Check after Check: %v", err)
	}
	if fresh.Generated || fresh.Stale {
		t.Errorf("the index the first run wrote was reported as %+v", fresh)
	}
}

func TestReportIsStructuredDataWithKebabCaseKeys(t *testing.T) {
	raw, err := json.Marshal(Report{
		File:       OutputRel,
		Docs:       1,
		References: []Reference{{Doc: "docs/a.md", File: "a.go", Topic: "t"}},
	})
	if err != nil {
		t.Fatalf("the payload does not encode: %v", err)
	}
	for _, want := range []string{`"file"`, `"docs"`, `"references"`, `"doc"`, `"topic"`, `"stale"`, `"written"`, `"generated"`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("the payload has no %s key: %s", want, raw)
		}
	}
	if strings.Contains(string(raw), "_") {
		t.Errorf("a JSON key is snake_case: %s", raw)
	}
}

func TestOnlyTheWriteActionWrites(t *testing.T) {
	list := Actions()

	// Two: one check and one write, each covering the design-doc index and
	// the source-anchor reverse index (D-5).
	if len(list.Actions) != 2 {
		t.Fatalf("the area holds %d actions, want two", len(list.Actions))
	}
	for _, row := range list.Actions {
		switch row.Verb {
		case "check":
			if row.Writes {
				t.Errorf("check is %+v", row)
			}
		case "update":
			if !row.Writes {
				t.Errorf("update is %+v", row)
			}
		default:
			t.Errorf("an unexpected action: %+v", row)
		}
	}
}

func TestAStaleIndexAnswersTheCodeACallerReadsApartFromOne(t *testing.T) {
	root := tree(t, map[string]string{
		"ai/DOCS-TO-CODE.md": "stale\n",
		"internal/a/a.go":    "// Design: docs/architecture/x.md -- topic\npackage a\n",
	})
	t.Setenv("ZE_REPO_ROOT", root)
	env.ResetCache()
	t.Cleanup(env.ResetCache)

	if _, code := Answer([]string{"check"}); code != StaleExit {
		t.Errorf("a stale index answered %d, want %d", code, StaleExit)
	}
	if _, code := Answer([]string{"update"}); code != 0 {
		t.Errorf("write answered %d over a stale index", code)
	}
}

func TestTheBuildCacheIsNotWalked(t *testing.T) {
	// Goal: a stdpatch tree another machine built into cache/ holds links that
	// name nothing on this one, and the walk must not fail on that machine
	// state. Method: a dangling .go link under cache/ beside one real citation;
	// Build answers the citation, and a package merely NAMED cache still counts.
	root := tree(t, map[string]string{
		"internal/a/a.go":       "// Design: docs/architecture/x.md -- kept\npackage a\n",
		"internal/a/cache/c.go": "// Design: docs/architecture/x.md -- a package named cache\npackage cache\n",
	})
	goroot := filepath.Join(root, "cache", "stdpatch", "guest-key", "goroot", "src", "fmt")
	if err := os.MkdirAll(goroot, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(t.TempDir(), "gone", "print.go"), filepath.Join(goroot, "print.go")); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	refs, err := Build(root)
	if err != nil {
		t.Fatalf("Build read the build cache: %v", err)
	}
	if len(refs) != 2 {
		t.Errorf("Build answered %d references, want the two outside cache/: %+v", len(refs), refs)
	}
	if IsDesignSource("cache/stdpatch/k/goroot/src/fmt/print.go") {
		t.Error("IsDesignSource answered a file under cache/, which the walk does not enter")
	}
	if !IsDesignSource("internal/component/resolve/cache/cache.go") {
		t.Error("IsDesignSource dropped a package named cache, which the walk enters")
	}
}

func TestTheModuleCacheContributesNoCitation(t *testing.T) {
	// The gokrazy module cache holds extracted external modules AND a self-copy
	// of ze, regenerated by appliance builds. Indexing it duplicates every
	// citation the working tree already makes, under paths no reader can open.
	// It is gitignored, so no comparison over the committed tree can see this.
	root := tree(t, map[string]string{
		"internal/a/a.go": "// Design: docs/architecture/x.md -- kept\npackage a\n",
		"third_party/gokrazy/modcache/ze@v1/internal/a/a.go": "// Design: docs/architecture/x.md -- a copy\npackage a\n",
	})

	refs, err := Build(root)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	for _, ref := range refs {
		if strings.HasPrefix(ref.File, ModCache) {
			t.Errorf("the module cache earned a citation: %+v", ref)
		}
	}
	if len(refs) != 1 {
		t.Errorf("Build answered %d references, want the one outside the cache: %+v", len(refs), refs)
	}
}

// VALIDATES: a Go file carrying only a `// Design:` header (with no
// `<!-- source: -->` anchor on the doc page) appears in ai/CODE-TO-DOCS.md and
// is never misreported as a Line: 0 stale anchor by CheckCodeIndexFile.
// PREVENTS: one-way `// Design:` edges missing from ai/CODE-TO-DOCS.md or
// failing anchor validation as stale.
func TestDesignOnlyEdgesAppearInCodeToDocsAndAreNeverStaleAnchors(t *testing.T) {
	root := tree(t, map[string]string{
		"ai/.keep": "",
		"internal/onlydesign/d.go": "// Design: docs/architecture/only-design.md -- design only\n" +
			"package onlydesign\n",
		"docs/architecture/only-design.md": "# Only Design\n",
	})

	if _, err := UpdateCodeIndex(root); err != nil {
		t.Fatalf("UpdateCodeIndex: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(CodeOutputRel)))
	if err != nil {
		t.Fatalf("read %s: %v", CodeOutputRel, err)
	}
	want := "`internal/onlydesign/d.go` -> `docs/architecture/only-design.md`" // <!-- doc-links: ignore (synthetic fixture path in temporary tree) -->
	if !strings.Contains(string(raw), want) {
		t.Errorf("%s missing %q:\n%s", CodeOutputRel, want, raw)
	}

	report, err := CheckCodeIndexFile(root)
	if err != nil {
		t.Fatalf("CheckCodeIndexFile: %v", err)
	}
	if report.FileStale || len(report.Claims) != 0 || len(report.Stale) != 0 {
		t.Errorf("design-only edge drew staleness or claim finding: %+v", report)
	}
}

// VALIDATES: `<!-- source: -->`-only edges (with or without a description)
// appear in ai/DOCS-TO-CODE.md, while a (Doc, File) pair declared by both
// `// Design:` and `<!-- source: -->` deduplicates in favor of `// Design:`.
// PREVENTS: anchor-only edges missing from ai/DOCS-TO-CODE.md or bidirectional
// links duplicating a row as both design and anchored.
func TestAnchorOnlyEdgesAppearInDocsToCodeAndDeduplicateDesignHeaders(t *testing.T) {
	root := tree(t, map[string]string{
		"ai/.keep":                 "",
		"internal/onlyanchor/a.go": "package onlyanchor\n\nfunc Anchored() {}\n",
		"internal/bareanchor/b.go": "package bareanchor\n",
		"internal/both/both.go": "// Design: docs/architecture/both.md -- design topic\n" +
			"package both\n\nfunc Both() {}\n",
		"docs/architecture/only-anchor.md": "# Only Anchor\n" +
			"<!-- source: internal/onlyanchor/a.go -- Anchored -->\n" +
			"<!-- source: internal/bareanchor/b.go -->\n",
		"docs/architecture/both.md": "# Both\n<!-- source: internal/both/both.go -- Both -->\n",
	})

	allRefs, err := BuildAll(root)
	if err != nil {
		t.Fatalf("BuildAll: %v", err)
	}
	wantRefs := []Reference{
		{Doc: "docs/architecture/both.md", File: "internal/both/both.go", Topic: "design topic"},
		{Doc: "docs/architecture/only-anchor.md", File: "internal/bareanchor/b.go", Topic: "anchored"},
		{Doc: "docs/architecture/only-anchor.md", File: "internal/onlyanchor/a.go", Topic: "anchored: Anchored"},
	}
	if !slices.Equal(allRefs, wantRefs) {
		t.Fatalf("BuildAll =\n%+v\nwant:\n%+v", allRefs, wantRefs)
	}

	if _, err := Update(root); err != nil {
		t.Fatalf("Update: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(OutputRel)))
	if err != nil {
		t.Fatalf("read %s: %v", OutputRel, err)
	}
	docsToCode := string(raw)
	for _, want := range []string{
		"internal/onlyanchor/a.go` -- anchored: Anchored",
		"internal/bareanchor/b.go` -- anchored",
		"internal/both/both.go` -- design topic",
	} {
		if !strings.Contains(docsToCode, want) {
			t.Errorf("%s missing %q:\n%s", OutputRel, want, docsToCode)
		}
	}
	if strings.Contains(docsToCode, "anchored: Both") {
		t.Errorf("%s duplicated a // Design: edge as anchored:\n%s", OutputRel, docsToCode)
	}
}

// VALIDATES: `features/` and `ai/doors/` markdown files are recognized by
// IsAnchorSource and IsIndexSource and their `<!-- source: -->` anchors feed
// both ai/DOCS-TO-CODE.md and ai/CODE-TO-DOCS.md.
// PREVENTS: source anchors in features/ or ai/doors/ being omitted from either
// generated discovery index.
func TestFeaturesAndDoorsAnchorsFeedBothIndexes(t *testing.T) {
	root := tree(t, map[string]string{
		"ai/.keep":            "",
		"internal/feat/f.go":  "package feat\n\nfunc FeatureFunc() {}\n",
		"internal/door/dr.go": "package door\n\nfunc DoorFunc() {}\n",
		"features/demo.md":    "# Demo Feature\n<!-- source: internal/feat/f.go -- FeatureFunc -->\n",
		"ai/doors/demo.md":    "# Demo Door\n<!-- source: internal/door/dr.go -- DoorFunc -->\n",
	})

	if !IsAnchorSource("features/demo.md") || !IsAnchorSource("ai/doors/demo.md") {
		t.Fatal("IsAnchorSource must accept features/ and ai/doors/ markdown files")
	}
	if !IsIndexSource("internal/feat/f.go") || !IsIndexSource("features/demo.md") || IsIndexSource("README.md") {
		t.Fatal("IsIndexSource did not match the union of design and anchor sources")
	}

	if _, err := Update(root); err != nil {
		t.Fatalf("Update: %v", err)
	}
	if _, err := UpdateCodeIndex(root); err != nil {
		t.Fatalf("UpdateCodeIndex: %v", err)
	}
	docsToCodeBytes, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(OutputRel)))
	if err != nil {
		t.Fatalf("read %s: %v", OutputRel, err)
	}
	codeToDocsBytes, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(CodeOutputRel)))
	if err != nil {
		t.Fatalf("read %s: %v", CodeOutputRel, err)
	}

	for _, want := range []string{
		"internal/feat/f.go` -- anchored: FeatureFunc",
		"internal/door/dr.go` -- anchored: DoorFunc",
	} {
		if !strings.Contains(string(docsToCodeBytes), want) {
			t.Errorf("%s missing %q:\n%s", OutputRel, want, docsToCodeBytes)
		}
	}
	for _, want := range []string{
		"`internal/feat/f.go` -> `features/demo.md`",  // <!-- doc-links: ignore (synthetic fixture path in temporary tree) -->
		"`internal/door/dr.go` -> `ai/doors/demo.md`", // <!-- doc-links: ignore (synthetic fixture path in temporary tree) -->
	} {
		if !strings.Contains(string(codeToDocsBytes), want) {
			t.Errorf("%s missing %q:\n%s", CodeOutputRel, want, codeToDocsBytes)
		}
	}
}

// VALIDATES: DocumentsByPath and AnchoredDocumentsByPath strip `:line`
// suffixes from anchored paths, while AnchoredDocumentsByPath returns only
// `<!-- source: -->` edges and excludes `// Design:`-only edges.
// PREVENTS: `:line` keys breaking file-path lookups, or AnchoredDocumentsByPath
// leaking `// Design:` edges to callers that need real anchors alone.
func TestDocumentsByPathAndAnchoredDocumentsByPathStripLineSuffixes(t *testing.T) {
	root := tree(t, map[string]string{
		"ai/.keep": "",
		"internal/onlydesign/d.go": "// Design: docs/architecture/only-design.md -- design only\n" +
			"package onlydesign\n",
		"internal/onlyanchor/a.go":         "package onlyanchor\n\nfunc Anchored() {}\n",
		"docs/architecture/only-design.md": "# Only Design\n",
		"docs/architecture/only-anchor.md": "# Only Anchor\n<!-- source: internal/onlyanchor/a.go:12 -- Anchored -->\n",
	})

	byPath, err := DocumentsByPath(root)
	if err != nil {
		t.Fatalf("DocumentsByPath: %v", err)
	}
	if got := byPath["internal/onlydesign/d.go"]; !slices.Equal(got, []string{"docs/architecture/only-design.md"}) {
		t.Errorf("DocumentsByPath[d.go] = %v, want [docs/architecture/only-design.md]", got)
	}
	if got := byPath["internal/onlyanchor/a.go"]; !slices.Equal(got, []string{"docs/architecture/only-anchor.md"}) {
		t.Errorf("DocumentsByPath[a.go] = %v, want [docs/architecture/only-anchor.md]", got)
	}
	if _, hasRaw := byPath["internal/onlyanchor/a.go:12"]; hasRaw {
		t.Errorf("DocumentsByPath kept raw :line key: %v", byPath)
	}

	anchored, err := AnchoredDocumentsByPath(root)
	if err != nil {
		t.Fatalf("AnchoredDocumentsByPath: %v", err)
	}
	if got := anchored["internal/onlyanchor/a.go"]; !slices.Equal(got, []string{"docs/architecture/only-anchor.md"}) {
		t.Errorf("AnchoredDocumentsByPath[a.go] = %v, want [docs/architecture/only-anchor.md]", got)
	}
	if _, hasRaw := anchored["internal/onlyanchor/a.go:12"]; hasRaw {
		t.Errorf("AnchoredDocumentsByPath kept raw :line key: %v", anchored)
	}
	if _, hasDesign := anchored["internal/onlydesign/d.go"]; hasDesign {
		t.Errorf("AnchoredDocumentsByPath leaked // Design:-only edge: %v", anchored)
	}
}
