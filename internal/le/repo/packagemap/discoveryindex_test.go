// VALIDATES: spec-le-is-a-ze-binary AC-11 -- the generated package map is
// derived from the tree, and a tree the generator cannot read is refused
// rather than described.
// PREVENTS: an unreadable file counted as a package that declares nothing,
// whose write half then commits that omission into ai/PACKAGE-MAP.md.

package repopackagemap

import (
	"encoding/json"
	"errors"
	"os"
	"path"
	"path/filepath"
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

func TestBuildReadsThePackageDoc(t *testing.T) {
	root := tree(t, map[string]string{
		"internal/core/thing/thing.go": "// Package thing does a thing. And more.\npackage thing\n",
	})

	packages, err := Build(root)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if len(packages) != 1 {
		t.Fatalf("Build found %d packages, want 1: %+v", len(packages), packages)
	}
	if packages[0].Path != "internal/core/thing" {
		t.Errorf("path is %q", packages[0].Path)
	}
	if packages[0].Responsibility != "does a thing" {
		t.Errorf("responsibility is %q, want the first sentence", packages[0].Responsibility)
	}
}

func TestBuildRefusesAFileItCannotRead(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads a mode-000 file, so the case cannot be built")
	}
	root := tree(t, map[string]string{
		"internal/core/thing/thing.go": "// Package thing does a thing.\npackage thing\n",
	})
	unreadable := filepath.Join(root, "internal", "core", "thing", "thing.go")
	if err := os.Chmod(unreadable, 0o000); err != nil {
		t.Fatalf("chmod: %v", err)
	}

	_, err := Build(root)
	if err == nil {
		t.Fatal("Build described a tree holding a file it could not read")
	}
	if !strings.Contains(err.Error(), "thing.go") {
		t.Errorf("the error does not name the file: %v", err)
	}
}

func TestBuildRefusesADirectoryItCannotEnter(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root enters a mode-000 directory, so the case cannot be built")
	}
	root := tree(t, map[string]string{
		"internal/core/thing/thing.go": "// Package thing does a thing.\npackage thing\n",
		"internal/core/closed/shut.go": "// Package shut is unreachable.\npackage shut\n",
	})
	closed := filepath.Join(root, "internal", "core", "closed")
	if err := os.Chmod(closed, 0o000); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(closed, 0o750) })

	if _, err := Build(root); err == nil {
		t.Fatal("Build described a tree holding a directory it could not enter")
	}
}

func TestBuildReportsADanglingSymbolicLink(t *testing.T) {
	// A link with a missing target is a directory entry that is STILL THERE but
	// unreadable. It differs from a file that another session removed. This
	// tree cannot be described, so the two cases must have different answers.
	root := tree(t, map[string]string{
		"internal/core/thing/thing.go": "// Package thing does a thing.\npackage thing\n",
	})
	if err := os.Symlink(filepath.Join(root, "gone.go"),
		filepath.Join(root, "internal", "core", "thing", "aaa.go")); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	if _, err := Build(root); err == nil {
		t.Fatal("Build described a tree holding a link that resolves to nothing")
	}
}

func TestVanishedTellsAGoneFileFromAnEntryThatIsStillThere(t *testing.T) {
	// Another session can remove a file between the listing and read in this
	// shared checkout. That file was never in the described tree. Refusing the
	// run would report another session's timing as a defect.
	root := t.TempDir()

	gone := filepath.Join(root, "gone.go")
	lines, err := head(gone, HeaderLines)
	if err != nil {
		t.Errorf("a file that is no longer there was refused: %v", err)
	}
	if lines != nil {
		t.Errorf("a file that is no longer there answered %v", lines)
	}

	link := filepath.Join(root, "link.go")
	if err := os.Symlink(gone, link); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	if _, err := head(link, HeaderLines); err == nil {
		t.Error("a link that resolves to nothing was read as a file that vanished")
	}
}

func TestFirstSentenceCutsAtCharactersNotBytes(t *testing.T) {
	// Python measures this bound with len(), which counts code points. A
	// byte-counting port cuts a summary carrying one non-ASCII character at a
	// different place, and the two halves then write different files.
	const accent = "é"
	text := strings.Repeat(accent+" ", MaxSummary)

	got := firstSentence(text)
	runes := []rune(got)
	if len(runes) > MaxSummary {
		t.Errorf("the summary is %d characters, above the bound of %d", len(runes), MaxSummary)
	}
	if !strings.HasSuffix(got, "...") {
		t.Errorf("a truncated summary does not say so: %q", got)
	}
	// One below the bound is untouched, which is what makes the bound a bound
	// rather than a habit.
	short := strings.TrimSpace(strings.Repeat("a ", (MaxSummary-1)/2))
	if firstSentence(short) != short {
		t.Errorf("a summary inside the bound was cut: %q", firstSentence(short))
	}

	// The case that tells the two measures apart: 150 accented characters are
	// 300 BYTES and 150 characters. A byte-counting bound truncates it and a
	// character-counting one does not, and the Python half does not.
	wide := strings.Repeat(accent, MaxSummary-50)
	if got := firstSentence(wide); got != wide {
		t.Errorf("a summary of %d characters and %d bytes was cut at the byte bound: %q",
			len([]rune(wide)), len(wide), got)
	}
}

func TestARowEscapesABarInItsResponsibility(t *testing.T) {
	// A bar ends a table cell, so an unescaped one moves every column after it
	// and the map stops parsing as a table.
	page := Render([]Package{{Path: "internal/core/x", Responsibility: "reads a | b"}})

	if !strings.Contains(page, `reads a \| b`) {
		t.Errorf("the bar is not escaped:\n%s", page)
	}
}

func TestRegistrationReadsANameHeldInAConstant(t *testing.T) {
	root := tree(t, map[string]string{
		"internal/plugins/p/p.go": "package p\n",
		"internal/plugins/p/register.go": "package p\n\nconst Name = \"the-plugin\"\n\n" +
			"var _ = R{Name: Name, Description: \"what it does\"}\n",
	})

	packages, err := Build(root)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if len(packages) != 1 {
		t.Fatalf("Build found %d packages: %+v", len(packages), packages)
	}
	if packages[0].Registered != "the-plugin" {
		t.Errorf("the registered name is %q, want the constant's value", packages[0].Registered)
	}
	if packages[0].Responsibility != "what it does" {
		t.Errorf("the responsibility is %q, want the registry Description", packages[0].Responsibility)
	}
}

func TestAnEmbedOnlyDirectoryEarnsNoRow(t *testing.T) {
	root := tree(t, map[string]string{
		"internal/plugins/p/p.go":          "// Package p does p.\npackage p\n",
		"internal/plugins/p/yang/embed.go": "package yang\n",
	})

	packages, err := Build(root)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	for _, pkg := range packages {
		if strings.HasSuffix(pkg.Path, "/yang") {
			t.Errorf("an embed-only directory earned a row: %+v", pkg)
		}
	}
}

// TestUpdateWritesAMapOfTheTreeItRead is what remains of the pair that used to
// check a committed copy and then repair it.
//
// The map is DERIVED and untracked, so there is no stored copy to compare
// against: the walk that once decided the verdict now writes the answer. What
// is owed is that the file Update leaves behind describes the tree it read, and
// that the report says a write happened.
func TestUpdateWritesAMapOfTheTreeItRead(t *testing.T) {
	root := tree(t, map[string]string{
		"ai/.keep":                     "",
		"internal/core/thing/thing.go": "// Package thing does a thing.\npackage thing\n",
	})

	written, err := Update(root)
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if !written.Written {
		t.Error("Update did not report writing")
	}

	body, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(OutputRel))) //nolint:gosec // a fixture path this test built under t.TempDir()
	if err != nil {
		t.Fatalf("read the index Update wrote: %v", err)
	}
	if !strings.Contains(string(body), "internal/core/thing") {
		t.Errorf("the map does not describe the package it was built from:\n%s", body)
	}
	if string(body) != Render(written.Packages) {
		t.Error("the file on disk and the report disagree about the same walk")
	}
}

func TestAnswerRefusesATreeWithNoAIDirectory(t *testing.T) {
	root := tree(t, map[string]string{
		"internal/core/thing/thing.go": "// Package thing does a thing.\npackage thing\n",
	})

	if _, err := Update(root); !errors.Is(err, ErrNoAIDir) {
		t.Errorf("Update answered %v over a tree with nowhere to put the index", err)
	}
}

// TestIsSourcePathNamesEveryWriteThatDriftsTheMap is the population table.
//
// It asked IsSource(path, header) until 2026-09-11 and carried a header column,
// because the commit gate judged a COMMITTED file and could read both trees.
// The gate is deleted and the predicate is asked after a WRITE, so the two rows
// the header decided are the interesting change: a `.go` file with no package
// header still drifts the map, because deleting that header is itself a drift.
func TestIsSourcePathNamesEveryWriteThatDriftsTheMap(t *testing.T) {
	for _, tc := range []struct {
		path string
		want bool
	}{
		{OutputRel, true},
		{"internal/le/repo/packagemap/discoveryindex.go", true},
		{"internal/plugins/p/register.go", true},
		{"internal/core/x/x.go", true},
		// No package header. IsSource answered false here; the write that
		// REMOVED the header is exactly the write that drifts the map most.
		{"internal/core/x/headerless.go", true},
		{"internal/core/x/x_test.go", false},
		{"docs/architecture/one.md", false},
		// Outside the roots the walk covers, or inside a directory it skips.
		// The map cannot describe any of these, so writing one drifts it
		// however the file is named.
		{"vendor/github.com/x/y/y.go", false},
		{"vendor/github.com/x/y/register.go", false},
		{"internal/core/x/testdata/x.go", false},
		{"internal/core/x/.hidden/x.go", false},
		{"internal/core/x/node_modules/x/x.go", false},
		{"tools.go", false},
		{"third_party/y/y.go", false},
	} {
		if got := IsSourcePath(tc.path); got != tc.want {
			t.Errorf("IsSourcePath(%q) = %v, want %v", tc.path, got, tc.want)
		}
	}
}

// TestIsSourcePathAgreesWithTheWalkAboutTheFilesTheMapDescribes derives the
// wanted answer from Build over one tree, rather than restating it. A file the
// walk never reaches cannot change a byte of the map, so calling it a source
// spends a rebuild on an index that could not have moved. That is what a
// `go mod vendor` result met until 2026-09-08: 765 files outside the walk read
// as sources of a map whose walk skips vendor outright.
func TestIsSourcePathAgreesWithTheWalkAboutTheFilesTheMapDescribes(t *testing.T) {
	const header = "// Package x does x.\npackage x\n"
	sources := []string{
		"internal/core/x/x.go",
		"pkg/y/y.go",
		"cmd/z/z.go",
		"vendor/github.com/dep/dep/dep.go",
		"vendor/github.com/dep/dep/register.go",
		"internal/core/x/testdata/fixture.go",
		"third_party/dep/dep.go",
	}
	files := map[string]string{"ai/.keep": ""}
	for _, rel := range sources {
		files[rel] = header
	}
	root := tree(t, files)

	packages, err := Build(root)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	described := make(map[string]bool, len(packages))
	for _, pkg := range packages {
		described[pkg.Path] = true
	}

	for _, rel := range sources {
		want := described[path.Dir(rel)]
		if got := IsSourcePath(rel); got != want {
			t.Errorf("IsSourcePath(%q) = %v, but Build %s the package holding it",
				rel, got, map[bool]string{true: "describes", false: "never reaches"}[want])
		}
	}
}

func TestReportIsStructuredDataWithKebabCaseKeys(t *testing.T) {
	raw, err := json.Marshal(Report{
		File:     OutputRel,
		Packages: []Package{{Path: "internal/core/x", Responsibility: "does x", Registered: "x"}},
	})
	if err != nil {
		t.Fatalf("the payload does not encode: %v", err)
	}
	for _, want := range []string{`"file"`, `"packages"`, `"path"`, `"responsibility"`, `"registered"`, `"todo"`, `"written"`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("the payload has no %s key: %s", want, raw)
		}
	}
	if strings.Contains(string(raw), "_") {
		t.Errorf("a JSON key is snake_case: %s", raw)
	}
}

// TestTheAreaHoldsOnlyTheWritingAction pins the surface after the check verb
// was deleted with the map's tracked copy.
//
// A `check` re-rendered the whole map to compare it against the committed file,
// and there is no committed file: the map is DERIVED, invalidated by a write to
// one of its inputs and rebuilt by a command that names it. Leaving the verb in
// place would offer a verdict nothing can now act on.
func TestTheAreaHoldsOnlyTheWritingAction(t *testing.T) {
	list := Actions()

	if len(list.Actions) != 1 {
		t.Fatalf("the area holds %d actions, want one: %+v", len(list.Actions), list.Actions)
	}
	if list.Actions[0].Verb != "update" {
		t.Errorf("the one action is %q, want update", list.Actions[0].Verb)
	}
	if !list.Actions[0].Writes {
		t.Error("update is not marked as writing")
	}
	if !strings.Contains(Subs(), "update (writes)") {
		t.Errorf("help does not say which action writes: %q", Subs())
	}
}

// TestADriftedIndexIsRewrittenRatherThanJudged is what replaced the stale-exit
// contract.
//
// The command used to answer 3 for drift, which the commit gate blocked on.
// Nothing compares the map against a stored copy now, so the only answer a
// caller can get is the rewrite, and the assertion is that the rewrite lands.
func TestADriftedIndexIsRewrittenRatherThanJudged(t *testing.T) {
	root := tree(t, map[string]string{
		"ai/PACKAGE-MAP.md":            "stale\n",
		"internal/core/thing/thing.go": "// Package thing does a thing.\npackage thing\n",
	})
	t.Setenv("ZE_REPO_ROOT", root)
	env.ResetCache()
	t.Cleanup(env.ResetCache)

	if _, code := Answer([]string{"check"}); code != 2 {
		t.Errorf("the deleted check verb answered %d, want 2 for an unknown action", code)
	}
	if _, code := Answer([]string{"update"}); code != 0 {
		t.Errorf("update answered %d over a drifted index", code)
	}
	body, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(OutputRel))) //nolint:gosec // a fixture path this test built under t.TempDir()
	if err != nil {
		t.Fatalf("read the rewritten index: %v", err)
	}
	if !strings.Contains(string(body), "internal/core/thing") {
		t.Errorf("the drifted index was not replaced by a map of the tree:\n%s", body)
	}
}

// TestRenderGroupsByAreaWithoutDuplicateHeadings pins that sibling paths whose
// hyphenated names sort between an area root and its subpackages (such as
// cmd/ze, cmd/ze-docker-host, cmd/ze/hub) emit each area heading once.
func TestRenderGroupsByAreaWithoutDuplicateHeadings(t *testing.T) {
	rendered := Render([]Package{
		{Path: "cmd/ze", Responsibility: "main binary"},
		{Path: "cmd/ze-docker-host", Responsibility: "docker host"},
		{Path: "cmd/ze/hub", Responsibility: "hub subcommand"},
	})
	const heading = "## `cmd/ze/`"
	if got := strings.Count(rendered, heading); got != 1 {
		t.Fatalf("rendered %q %d times, want 1:\n%s", heading, got, rendered)
	}
	zeIdx := strings.Index(rendered, "| `cmd/ze` |")
	hubIdx := strings.Index(rendered, "| `cmd/ze/hub` |")
	dockerIdx := strings.Index(rendered, "## `cmd/ze-docker-host/`")
	if zeIdx < 0 || hubIdx < 0 || dockerIdx < 0 {
		t.Fatalf("missing expected entries:\n%s", rendered)
	}
	if zeIdx >= hubIdx || hubIdx >= dockerIdx {
		t.Errorf("cmd/ze and cmd/ze/hub were not grouped together before cmd/ze-docker-host:\n%s", rendered)
	}
}

// TestRegistrationSkipsDashPrefixedFlagNames pins that CLI flag literals such
// as `--arch`, `--name`, or `--force` in register.go are never captured as
// registered plugin names, while a real non-flag Name later in the file still is.
func TestRegistrationSkipsDashPrefixedFlagNames(t *testing.T) {
	root := tree(t, map[string]string{
		"cmd/ze/flags_only/a.go":        "// Package flags_only declares CLI flags.\npackage flags_only\n",
		"cmd/ze/flags_only/register.go": "package flags_only\n\nvar flags = []Flag{{Name: \"--arch\"}, {Name: \"--force\"}}\n",
		"cmd/ze/flags_and_plugin/a.go":  "// Package flags_and_plugin declares flags then a plugin.\npackage flags_and_plugin\n",
		"cmd/ze/flags_and_plugin/register.go": "package flags_and_plugin\n\n" +
			"var flags = []Flag{{Name: \"--name\"}}\n" +
			"var reg = Registration{Name: \"real-plugin\", Description: \"real\"}\n",
	})

	packages, err := Build(root)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	byPath := make(map[string]Package, len(packages))
	for _, pkg := range packages {
		byPath[pkg.Path] = pkg
	}
	if got := byPath["cmd/ze/flags_only"].Registered; got != "" {
		t.Errorf("flags_only Registered = %q, want empty", got)
	}
	if got := byPath["cmd/ze/flags_and_plugin"].Registered; got != "real-plugin" {
		t.Errorf("flags_and_plugin Registered = %q, want real-plugin", got)
	}
}

// VALIDATES: registration skips empty Name: "" string literals in register.go
// (matching nameConstRe) so a later real Name literal or constant is captured.
// PREVENTS: an empty Name: "" literal earlier in register.go returning "" and
// hiding the package's real registered plugin name.
func TestRegistrationSkipsEmptyNameLiteral(t *testing.T) {
	root := tree(t, map[string]string{
		"internal/plugins/empty_then_lit/a.go": "// Package empty_then_lit tests empty literal.\npackage empty_then_lit\n",
		"internal/plugins/empty_then_lit/register.go": "package empty_then_lit\n\n" +
			"var placeholder = Entry{Name: \"\"}\n" +
			"var reg = Registration{Name: \"after-empty\", Description: \"desc\"}\n",
		"internal/plugins/empty_then_const/a.go": "// Package empty_then_const tests empty literal before const.\npackage empty_then_const\n",
		"internal/plugins/empty_then_const/register.go": "package empty_then_const\n\n" +
			"const pluginName = \"from-const\"\n" +
			"var placeholder = Entry{Name: \"\"}\n" +
			"var reg = Registration{Name: pluginName, Description: \"desc\"}\n",
	})

	packages, err := Build(root)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	byPath := make(map[string]Package, len(packages))
	for _, pkg := range packages {
		byPath[pkg.Path] = pkg
	}
	if got := byPath["internal/plugins/empty_then_lit"].Registered; got != "after-empty" {
		t.Errorf("empty_then_lit Registered = %q, want after-empty", got)
	}
	if got := byPath["internal/plugins/empty_then_const"].Registered; got != "from-const" {
		t.Errorf("empty_then_const Registered = %q, want from-const", got)
	}
}
