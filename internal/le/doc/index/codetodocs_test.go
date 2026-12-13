// A reader searches the reverse index when the reader edits code. Its two
// checks find claims that nobody can verify. These cases exercise the anchor
// grammar, declaration scan, severity rules, and fail-closed unreadable-file
// path.

package docindex

import (
	"encoding/json"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestAnchorSegmentsReadsBothFormats(t *testing.T) {
	cases := []struct {
		name    string
		content string
		want    []Segment
	}{
		{
			"one path and its description",
			"internal/a/a.go -- Run",
			[]Segment{{Paths: []string{"internal/a/a.go"}, Description: "Run"}},
		},
		{
			"a comma-separated name is relative to the last directory",
			"internal/a/a.go, b.go -- Run",
			[]Segment{{Paths: []string{"internal/a/a.go", "internal/a/b.go"}, Description: "Run"}},
		},
		{
			"semicolons separate segments, each with its own description",
			"internal/a/a.go -- Run; cmd/x/main.go -- Main",
			[]Segment{
				{Paths: []string{"internal/a/a.go"}, Description: "Run"},
				{Paths: []string{"cmd/x/main.go"}, Description: "Main"},
			},
		},
		{
			"an em dash separates as readily as two hyphens",
			"internal/a/a.go — Run",
			[]Segment{{Paths: []string{"internal/a/a.go"}, Description: "Run"}},
		},
		{
			"a token under no known root and no directory before it is dropped",
			"nowhere.go -- Ghost",
			nil,
		},
		{
			"a path with no description carries none",
			"internal/a/a.go",
			[]Segment{{Paths: []string{"internal/a/a.go"}, Description: ""}},
		},
	}
	for _, tc := range cases {
		got := anchorSegments(tc.content)
		if len(got) != len(tc.want) {
			t.Errorf("%s: %d segment(s), want %d: %+v", tc.name, len(got), len(tc.want), got)
			continue
		}
		for i := range got {
			if !slices.Equal(got[i].Paths, tc.want[i].Paths) || got[i].Description != tc.want[i].Description {
				t.Errorf("%s: segment %d is %+v, want %+v", tc.name, i, got[i], tc.want[i])
			}
		}
	}
}

func TestAnchorSymbolTokensKeepsOnlyDeclarationClaims(t *testing.T) {
	got := anchorSymbolTokens("Run(), Peer.Name, the wire format, ze-installer, routing, sa_count, StateIdle..StateEstablished")
	want := []string{"Run", "Peer.Name", "sa_count"}
	if !slices.Equal(got, want) {
		t.Errorf("anchorSymbolTokens answered %v, want %v", got, want)
	}
}

const declarationFixture = `package a

func Run() {}

func (p *Peer) Send() {}

type Peer struct {
	Name string

	Age int
}

type Reader interface {
	Read() error
}

const (
	First = 1
	Second, Third = 2, 3
)

var Live = true

func hidden() { Untouched := 1; _ = Untouched }
`

func TestGoDeclarationsReadsDeclarationsAndNeverABody(t *testing.T) {
	decls := goDeclarations(declarationFixture)

	for _, name := range []string{"Run", "Send", "Peer", "Name", "Age", "Reader", "Read", "First", "Second", "Third", "Live", "hidden"} {
		if !decls.Names[name] {
			t.Errorf("%q is declared and was not found", name)
		}
	}
	for _, dotted := range []string{"Peer.Send", "Peer.Name", "Peer.Age", "Reader.Read"} {
		if !decls.Dotted[dotted] {
			t.Errorf("%q is declared and was not found", dotted)
		}
	}
	// A blank line inside a struct body does not open or close that body.
	// Treating it as a top-level line would drop every later member.
	if !decls.Dotted["Peer.Age"] {
		t.Error("a member after a blank line was dropped")
	}
	if decls.Names["Untouched"] {
		t.Error("a local inside a function body was read as a declaration")
	}
}

func TestClaimIsDeclaredNeverResolvesOnThePrefix(t *testing.T) {
	names := map[string]bool{"Register": false, "Run": true}
	dotted := map[string]bool{"Peer.Send": true}

	cases := []struct {
		claim string
		want  bool
	}{
		{"Run", true},
		{"Peer.Send", true},
		{"events.Register", false},
		{"Missing", false},
	}
	for _, tc := range cases {
		if got := claimIsDeclared(tc.claim, names, dotted); got != tc.want {
			t.Errorf("claimIsDeclared(%q) = %v, want %v", tc.claim, got, tc.want)
		}
	}
}

func TestClaimAppearsAsWordDemotesAMentionAndNotAPrefix(t *testing.T) {
	texts := []string{"func Run() { p.Send(); events.Register(x) }\n"}

	for _, claim := range []string{"Send", "events.Register"} {
		if !claimAppearsAsWord(claim, texts) {
			t.Errorf("%q is in the text and was not found", claim)
		}
	}
	for _, claim := range []string{"Sen", "Register.Extra"} {
		if claimAppearsAsWord(claim, texts) {
			t.Errorf("%q is not a whole word of the text and was found", claim)
		}
	}
}

// TestCheckAnchorsFailsClosedOnAFileItCannotRead exercises the fail-closed path.
// An unreadable anchored file is a finding. Its unresolved claims are UNKNOWN,
// not absent. Otherwise, "not declared" would itself be a false claim about
// unread text.
func TestCheckAnchorsFailsClosedOnAFileItCannotRead(t *testing.T) {
	if os.Geteuid() == 0 || runtime.GOOS == "windows" {
		t.Skip("an unreadable file needs a mode this user cannot be exempt from")
	}

	root := t.TempDir()
	path := filepath.Join(root, "internal", "a", "a.go")
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatalf("fixture directory: %v", err)
	}
	if err := os.WriteFile(path, []byte("package a\n"), 0o200); err != nil {
		t.Fatalf("fixture file: %v", err)
	}

	problems := checkAnchors(root, []Anchor{
		{Doc: "docs/one.md", Line: 4, Paths: []string{"internal/a/a.go"}, Descrip: "Nowhere"},
	})

	if len(problems) != 1 {
		t.Fatalf("an unreadable anchored file produced %d finding(s): %v", len(problems), problems)
	}
	if !strings.Contains(problems[0], "cannot read the anchored file") {
		t.Errorf("the finding does not say the file was unreadable: %q", problems[0])
	}
	if strings.Contains(problems[0], "not declared there") {
		t.Errorf("an unreadable file produced an absence claim: %q", problems[0])
	}
}

func TestPackageDirGroupsByDirectory(t *testing.T) {
	cases := map[string]string{
		"internal/a/a.go": "internal/a",
		"internal/a/":     "internal/a",
	}
	for path, want := range cases {
		if got := packageDir(path); got != want {
			t.Errorf("packageDir(%q) = %q, want %q", path, got, want)
		}
	}
}

// TestTheStaleReportNamesThreeDocumentsAndCountsTheRest is the bound of the
// finding's rendering.
func TestTheStaleReportNamesThreeDocumentsAndCountsTheRest(t *testing.T) {
	report := CodeReport{File: CodeOutputRel, Paths: 1, Packages: 1}
	for i := range namedRefs + 2 {
		report.Stale = append(report.Stale, StaleRef{Path: "internal/gone/gone.go", Doc: "docs/one.md", Line: i + 1})
	}

	text := report.Text()
	if !strings.Contains(text, "  MISSING: internal/gone/gone.go") {
		t.Errorf("the stale path is not named:\n%s", text)
	}
	if got := strings.Count(text, "           <- "); got != namedRefs {
		t.Errorf("the report names %d documents, want %d", got, namedRefs)
	}
	if !strings.Contains(text, "... and 2 more") {
		t.Errorf("the documents past the bound were not counted:\n%s", text)
	}
}

// VALIDATES: CodeReport.Text prints BOTH stale path errors AND undeclared
// symbol claims when both occur, and prints "all references valid" only when
// both lists are empty.
// PREVENTS: a switch hiding bad symbol claims behind stale path errors.
func TestCodeReportTextPrintsBothStalePathsAndBadClaims(t *testing.T) {
	both := CodeReport{
		File:     CodeOutputRel,
		Paths:    2,
		Packages: 1,
		Stale:    []StaleRef{{Path: "internal/gone/gone.go", Doc: "docs/one.md", Line: 3}},
		Claims:   []string{"docs/two.md:7: source anchor internal/a/a.go names 'MissingSym', which is not declared there"},
	}
	text := both.Text()
	if !strings.Contains(text, "1 stale references") || !strings.Contains(text, "MISSING: internal/gone/gone.go") {
		t.Errorf("missing stale path block:\n%s", text)
	}
	if !strings.Contains(text, "1 anchor symbol(s) not declared where named") || !strings.Contains(text, "CLAIM: docs/two.md:7:") {
		t.Errorf("bad symbol claim hidden behind stale path:\n%s", text)
	}
	if strings.Contains(text, "all references valid") {
		t.Errorf("invalid report printed valid summary:\n%s", text)
	}

	clean := CodeReport{File: CodeOutputRel, Paths: 1, Packages: 1}
	if got := clean.Text(); !strings.Contains(got, "all references valid\n") {
		t.Errorf("clean report omitted valid summary:\n%s", got)
	}
}

// TestTheRenderingSwitchesToATableAtFourFiles is the other bound: a table of
// two rows costs more to read than it saves.
func TestTheRenderingSwitchesToATableAtFourFiles(t *testing.T) {
	index := codeIndex{Refs: map[string][]Ref{}}
	for i := range namedInline {
		index.Refs[filePath(i)] = []Ref{{Doc: "docs/one.md", Line: 1}}
	}
	if body := renderCodeIndex(index); strings.Contains(body, "| File | Docs |") {
		t.Errorf("%d files rendered as a table:\n%s", namedInline, body)
	}

	index.Refs[filePath(namedInline)] = []Ref{{Doc: "docs/one.md", Line: 1}}
	body := renderCodeIndex(index)
	if !strings.Contains(body, "| File | Docs |") {
		t.Errorf("%d files did not render as a table:\n%s", namedInline+1, body)
	}
	if !strings.Contains(body, "Files: 4 | Docs: `docs/one.md`") { // <!-- doc-links: ignore (a synthetic path in a test fixture; these tests are about dead-path detection, so the paths must not resolve) -->
		t.Errorf("the table's header does not carry the counts:\n%s", body)
	}
}

// filePath answers the nth distinct file of one package.
func filePath(n int) string {
	return "internal/a/" + string(rune('a'+n)) + ".go"
}

func TestTheReverseIndexIsStructuredDataWithKebabCaseKeys(t *testing.T) {
	raw, err := json.Marshal(CodeReport{
		File: CodeOutputRel, Paths: 1, Packages: 1,
		Stale:  []StaleRef{{Path: "internal/gone/gone.go", Doc: "docs/one.md", Line: 3}},
		Claims: []string{"docs/one.md:3: source anchor internal/a/a.go names 'X', which is not declared there"},
	})
	if err != nil {
		t.Fatalf("the payload does not encode: %v", err)
	}
	for _, key := range []string{`"file"`, `"paths"`, `"packages"`, `"stale"`, `"claims"`, `"written"`, `"doc"`, `"line"`} {
		if !strings.Contains(string(raw), key) {
			t.Errorf("the payload has no %s key: %s", key, raw)
		}
	}
}

// TestCheckAnchorsReadsAPathThatCarriesALineNumber pins the suffix removal,
// which the command cannot reach.
//
// The stale-reference check does NOT remove the suffix. Thus, it reports
// `file.go:12` as a missing path and exits before it prints a claim. This port
// preserves the SCRIPT behavior. The strip remains the function's contract, so
// this test drives it directly.
func TestCheckAnchorsReadsAPathThatCarriesALineNumber(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "internal", "a", "a.go")
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatalf("fixture directory: %v", err)
	}
	if err := os.WriteFile(path, []byte("package a\n\nfunc Run() {}\n"), 0o600); err != nil {
		t.Fatalf("fixture file: %v", err)
	}

	problems := checkAnchors(root, []Anchor{
		{Doc: "docs/one.md", Line: 3, Paths: []string{"internal/a/a.go:12"}, Descrip: "Nowhere"},
	})
	if len(problems) != 1 {
		t.Fatalf("an anchor naming a line produced %d finding(s): %v", len(problems), problems)
	}
	if !strings.Contains(problems[0], "'Nowhere'") {
		t.Errorf("the finding does not name the claim: %q", problems[0])
	}

	declared := checkAnchors(root, []Anchor{
		{Doc: "docs/one.md", Line: 3, Paths: []string{"internal/a/a.go:12"}, Descrip: "Run"},
	})
	if len(declared) != 0 {
		t.Errorf("a declared symbol behind a line number was reported: %v", declared)
	}
}

// VALIDATES: both render shapes print the full path from the checkout root, on
// a package of exactly three files and on one of exactly four.
// PREVENTS: a page whose reader has to guess. The table shape printed the
// basename, so `grep resolve.go ai/CODE-TO-DOCS.md` answered five rows from five
// packages with no path on any of them, and a parser reading the page back could
// only recover the path by joining each row to the heading above it. The
// boundary is where the shapes meet, so both sides of it are checked.
func TestTheCodeIndexRendersFullPathsInBothShapes(t *testing.T) {
	bulleted := codeIndex{Refs: map[string][]Ref{}}
	for i := range namedInline {
		bulleted.Refs[filePath(i)] = []Ref{{Doc: "docs/one.md", Line: 1}}
	}
	tabled := codeIndex{Refs: map[string][]Ref{}}
	maps.Copy(tabled.Refs, bulleted.Refs)
	tabled.Refs[filePath(namedInline)] = []Ref{{Doc: "docs/one.md", Line: 1}}

	for _, shape := range []struct {
		name  string
		index codeIndex
		table bool
	}{
		{"bullets", bulleted, false},
		{"table", tabled, true},
	} {
		body := renderCodeIndex(shape.index)
		if strings.Contains(body, "| File | Docs |") != shape.table {
			t.Fatalf("%s: the package did not render in the expected shape:\n%s", shape.name, body)
		}
		for path := range shape.index.Refs {
			if !strings.Contains(body, "`"+path+"`") {
				t.Errorf("%s: %s is not printed as a full path:\n%s", shape.name, path, body)
			}
		}
	}
}

// VALIDATES: DocumentsByPath answers the anchors of a tree that sits inside an
// enclosing checkout's ignored directory, and still drops a page the tree's own
// repository ignores.
// PREVENTS: every anchor of such a tree vanishing with no error. filterGitignored
// asked git from root, git discovered the enclosing checkout, and its `tmp/*`
// rule ignored every page, so `le spec design documents` run on a functional
// test's working directory listed no anchored page. The second half keeps the
// filter itself: a ceiling that disabled it would pass the first half alone.
func TestDocumentsByPathAsksGitAboutTheRootAndNotAnEnclosingCheckout(t *testing.T) {
	enclosing := t.TempDir()
	gitInit(t, enclosing)
	writeFixture(t, filepath.Join(enclosing, ".gitignore"), "nested/\n")

	nested := filepath.Join(enclosing, "nested")
	writeFixture(t, filepath.Join(nested, "docs", "architecture", "flow.md"),
		"# Flow\n<!-- source: internal/a/a.go -- flow -->\n")
	index, err := DocumentsByPath(nested)
	if err != nil {
		t.Fatalf("DocumentsByPath(nested): %v", err)
	}
	if got := index["internal/a/a.go"]; !slices.Equal(got, []string{"docs/architecture/flow.md"}) {
		t.Errorf("a tree under an enclosing checkout's ignored directory anchored %v, want [docs/architecture/flow.md]", got)
	}

	checkout := t.TempDir()
	gitInit(t, checkout)
	writeFixture(t, filepath.Join(checkout, ".gitignore"), "docs/research/\n")
	writeFixture(t, filepath.Join(checkout, "docs", "architecture", "flow.md"),
		"# Flow\n<!-- source: internal/a/a.go -- flow -->\n")
	writeFixture(t, filepath.Join(checkout, "docs", "research", "notes.md"),
		"# Notes\n<!-- source: internal/a/a.go -- flow -->\n")
	index, err = DocumentsByPath(checkout)
	if err != nil {
		t.Fatalf("DocumentsByPath(checkout): %v", err)
	}
	if got := index["internal/a/a.go"]; !slices.Equal(got, []string{"docs/architecture/flow.md"}) {
		t.Errorf("a checkout with an ignored research page anchored %v, want only [docs/architecture/flow.md]", got)
	}
}

// VALIDATES: filterGitignored excludes markdown files inside a gitignored
// nested git repository, which `git ls-files` emits as a trailing-slash
// directory prefix rather than listing its files individually.
// PREVENTS: ignored nested git repos under docs/ leaking anchors into
// ai/CODE-TO-DOCS.md.
func TestFilterGitignoredExcludesNestedGitRepoDirectories(t *testing.T) {
	checkout := t.TempDir()
	gitInit(t, checkout)
	writeFixture(t, filepath.Join(checkout, ".gitignore"), "docs/research/\n")
	writeFixture(t, filepath.Join(checkout, "docs", "architecture", "flow.md"),
		"# Flow\n<!-- source: internal/a/a.go -- flow -->\n")

	nestedRepo := filepath.Join(checkout, "docs", "research", "nested-repo")
	if err := os.MkdirAll(nestedRepo, 0o750); err != nil {
		t.Fatal(err)
	}
	gitInit(t, nestedRepo)
	writeFixture(t, filepath.Join(nestedRepo, "notes.md"),
		"# Notes\n<!-- source: internal/a/a.go -- flow -->\n")

	index, err := DocumentsByPath(checkout)
	if err != nil {
		t.Fatalf("DocumentsByPath(checkout): %v", err)
	}
	if got := index["internal/a/a.go"]; !slices.Equal(got, []string{"docs/architecture/flow.md"}) {
		t.Errorf("nested ignored git repo leaked anchors: got %v, want only [docs/architecture/flow.md]", got)
	}
}

// VALIDATES: ai/patterns/*.md source anchors are scanned by buildCodeIndex and
// reported by IsAnchorSource alongside docs/*.md.
// PREVENTS: stale `<!-- source: -->` anchors inside ai/patterns/ going unchecked.
func TestPatternsAnchorsAreScannedAndValidated(t *testing.T) {
	if !IsAnchorSource("ai/patterns/plugin.md") {
		t.Fatalf("IsAnchorSource(ai/patterns/plugin.md) = false, want true")
	}
	if IsAnchorSource("ai/digests/bgp-reactor.md") {
		t.Fatalf("IsAnchorSource(ai/digests/bgp-reactor.md) = true, want false")
	}
	root := t.TempDir()
	writeFixture(t, filepath.Join(root, "internal", "a", "a.go"), "package a\n\nfunc RealSymbol() {}\n")
	writeFixture(t, filepath.Join(root, "ai", "patterns", "demo.md"),
		"# Demo\n<!-- source: internal/a/a.go -- RealSymbol -->\n<!-- source: internal/a/a.go -- MissingSymbol -->\n")

	index, err := DocumentsByPath(root)
	if err != nil {
		t.Fatalf("DocumentsByPath: %v", err)
	}
	if got := index["internal/a/a.go"]; !slices.Equal(got, []string{"ai/patterns/demo.md"}) {
		t.Fatalf("DocumentsByPath = %v, want [ai/patterns/demo.md]", got)
	}
	report, err := CheckCodeIndex(root)
	if err != nil {
		t.Fatalf("CheckCodeIndex: %v", err)
	}
	if len(report.Claims) != 1 || !strings.Contains(report.Claims[0], "MissingSymbol") {
		t.Fatalf("Claims = %v, want MissingSymbol from ai/patterns/demo.md", report.Claims)
	}
}

// gitInit makes dir a git repository, with the discovery variables of the
// test's own environment dropped so the repository is the one git answers for.
func gitInit(t *testing.T, dir string) {
	t.Helper()
	cmd := exec.Command("git", "init", "-q", dir) //nolint:gosec,noctx // a test fixture repository in t.TempDir
	cmd.Env = withoutGitDiscovery(os.Environ())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init %s: %v\n%s", dir, err, out)
	}
}

// writeFixture writes body at path, creating its directories.
func writeFixture(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatalf("fixture directory %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("fixture file %s: %v", path, err)
	}
}
