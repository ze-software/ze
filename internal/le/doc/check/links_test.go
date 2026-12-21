package doccheck

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/le/doc/citation"
	docwiring "github.com/ze-software/ze/internal/le/doc/wiring"
	leaction "github.com/ze-software/ze/internal/le/le/action"
)

func TestDocumentActionsCoverNativeOperations(t *testing.T) {
	want := []leaction.Row{
		{Verb: "links", Why: actions[0].Why},
		{Verb: "all", Why: actions[1].Why},
		{Verb: "templ-output", Why: actions[2].Why},
		{Verb: "retired-commands", Why: actions[3].Why},
		{Verb: "retired-selector-values", Why: actions[4].Why},
		{Verb: "hierarchy", Why: actions[5].Why},
	}
	got := Actions().Actions
	if len(got) != len(want) {
		t.Fatalf("actions=%v, want %v", got, want)
	}
	for index := range want {
		if got[index].Verb != want[index].Verb || got[index].Why != want[index].Why {
			t.Errorf("action %d=%+v, want %+v", index, got[index], want[index])
		}
		if got[index].Writes || len(got[index].Parameters) != 0 || got[index].Forwards {
			t.Errorf("action %d=%+v: a documentation check writes nothing and takes no value", index, got[index])
		}
	}
}

func TestTrackedCitationFixtureParity(t *testing.T) {
	// VALIDATES: citations outside the instruction corpus are checked by citing-file/target pair.
	// PREVENTS: widening the scan but losing the pair-based grandfathering contract.
	root := fixtureRepository(t, map[string]string{
		"docs/architecture/live.md": "Read `internal/live/owner.go`.\n",
		"docs/architecture/dead.md": "Read `internal/absent/owner.go`.\n",
		"internal/live/owner.go":    "package live\n",
	})
	report, err := checkLinks(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Errors) != 1 || !strings.Contains(report.Errors[0],
		"docs/architecture/dead.md:1: dead path reference: internal/absent/owner.go") {
		t.Fatalf("errors=%q", report.Errors)
	}
}

func TestInstructionCorpusGeneratedAndMissingTargets(t *testing.T) {
	// VALIDATES: an ignored generated target is accepted while an ordinary missing target fails.
	// PREVENTS: treating a fresh checkout's generated files as broken, or ignoring every miss.
	root := fixtureRepository(t, map[string]string{
		".gitignore":         "CLAUDE.md\n",
		"ai/rules/sample.md": "`CLAUDE.md` is generated; `ai/rules/absent.md` is not.\n",
	})
	report, err := checkLinks(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Errors) != 1 || !strings.Contains(report.Errors[0], "ai/rules/absent.md") {
		t.Fatalf("errors=%q", report.Errors)
	}
	if strings.Contains(report.Text(), "broken path reference: CLAUDE.md") {
		t.Fatalf("generated target reported: %s", report.Text())
	}
}

func TestInstructionCorpusGeneratedDirectoryTarget(t *testing.T) {
	// VALIDATES: a generated DIRECTORY the gitignore names with a trailing slash
	// is accepted while it is absent, which is the state of every fresh checkout.
	// PREVENTS: the shape that made this check green on a machine where the
	// generator had run and red in every verify worktree. A gitignore pattern
	// ending in a slash matches only a directory and git decides that from the
	// filesystem, so the bare path answers "not ignored" exactly when the
	// artifact is missing (measured 2026-09-19 over standards/rfc/requirements).
	root := fixtureRepository(t, map[string]string{
		".gitignore":         "/standards/rfc/requirements/\n",
		"ai/rules/sample.md": "`standards/rfc/requirements` is generated; `standards/rfc/absent` is not.\n",
	})
	report, err := checkLinks(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Errors) != 1 || !strings.Contains(report.Errors[0], "standards/rfc/absent") {
		t.Fatalf("errors=%q", report.Errors)
	}
	if strings.Contains(report.Text(), "standards/rfc/requirements") {
		t.Fatalf("generated directory reported: %s", report.Text())
	}
}
func TestDeclaredAbsentPopulationsStayFailOpen(t *testing.T) {
	// VALIDATES: no baseline yet, upstream citations, and historical handovers are deliberate opens.
	// PREVENTS: turning the producer's explicit exclusions into fixture-only hard failures.
	root := fixtureRepository(t, map[string]string{
		"docs/live.md":           "Read `internal/live/owner.go`.\n",
		"internal/live/owner.go": "package live\n",
		"vendor/upstream.md":     "Read `internal/upstream/missing.go`.\n",
		"third_party/source.md":  "Read `internal/upstream/missing.go`.\n",
		"plan/handover/old.md":   "Read `internal/retired/owner.go`.\n",
	})
	report, err := checkLinks(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Errors) != 0 {
		t.Fatalf("declared exclusions failed:\n%s", report.Text())
	}
}

func TestSuppressionReasonsAreAuditedAcrossTrackedFiles(t *testing.T) {
	// VALIDATES: only an HTML-comment marker with a non-empty reason suppresses a citation.
	// PREVENTS: prose, examples, or empty parentheses silently opening the gate.
	root := fixtureRepository(t, map[string]string{
		"docs/reasoned.md": "`internal/gone.go` <!-- doc-links: ignore (negative example) -->\n",
		"docs/empty.md":    "`internal/gone.go` <!-- doc-links: ignore () -->\n",
		"docs/prose.md":    "Type doc-links: ignore beside `internal/gone.go`.\n",
	})
	report, err := checkLinks(root)
	if err != nil {
		t.Fatal(err)
	}
	text := report.Text()
	if strings.Contains(text, "docs/reasoned.md") {
		t.Fatalf("reasoned suppression reported: %s", text)
	}
	for _, wanted := range []string{
		"docs/empty.md:1: doc-links: ignore marker states no reason",
		"docs/empty.md:1: dead path reference: internal/gone.go",
		"docs/prose.md:1: dead path reference: internal/gone.go",
	} {
		if !strings.Contains(text, wanted) {
			t.Errorf("missing %q in:\n%s", wanted, text)
		}
	}
}

func TestBaselinePairsGrandfatherOnlyTheirCiter(t *testing.T) {
	// VALIDATES: the baseline keys on both citing file and dead target.
	// PREVENTS: one grandfathered target allowing rot to spread into another file.
	root := fixtureRepository(t, map[string]string{
		baselineRel:   "docs/old.md\tinternal/gone.go\n",
		"docs/old.md": "Read `internal/gone.go`.\n",
		"docs/new.md": "Read `internal/gone.go`.\n",
	})
	report, err := checkLinks(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Errors) != 1 || !strings.Contains(report.Errors[0], "docs/new.md") {
		t.Fatalf("errors=%q", report.Errors)
	}
	if len(report.Warnings) != 0 {
		t.Fatalf("warnings=%q", report.Warnings)
	}
}

func TestStaleBaselineIsWarningInProducerOrder(t *testing.T) {
	// VALIDATES: repaired baseline pairs warn before fatals and do not fail the gate.
	// PREVENTS: a stale baseline becoming either silent drift or a blocking error.
	root := fixtureRepository(t, map[string]string{
		baselineRel:   "docs/old.md\tinternal/gone.go\n",
		"docs/old.md": "No citation remains.\n",
	})
	report, err := checkLinks(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Errors) != 0 || len(report.Warnings) != 1 {
		t.Fatalf("errors=%q warnings=%q", report.Errors, report.Warnings)
	}
	if !strings.HasPrefix(report.Text(), "WARN "+baselineRel) {
		t.Fatalf("warning order changed:\n%s", report.Text())
	}
}

func TestBaselineRatchetComparesPairsAgainstHead(t *testing.T) {
	// VALIDATES: adding a pair is refused even when it replaces one old pair at equal count.
	// PREVENTS: laundering a new dead citation by repairing one and regenerating the baseline.
	root := fixtureRepository(t, map[string]string{
		baselineRel:   "docs/old.md\tinternal/old.go\n",
		"docs/new.md": "Read `internal/new.go`.\n",
	})
	writeFixture(t, root, baselineRel, "docs/new.md\tinternal/new.go\n")
	report, err := checkLinks(root)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(report.Text(), "1 baseline pair(s) are new against HEAD") {
		t.Fatalf("ratchet did not report pair growth:\n%s", report.Text())
	}
}

func TestDesignReferencesUseTheNativeOwner(t *testing.T) {
	// VALIDATES: the links action includes test-file Design references and durable-spec refusal.
	// PREVENTS: a full links action omitting the pre-existing native Design checker.
	root := fixtureRepository(t, map[string]string{
		"internal/x/x_test.go":                       "// Design: plan/post-release/engineering/spec-live.md\npackage x\n",
		"plan/post-release/engineering/spec-live.md": "# Live\n",
	})
	report, err := checkLinks(root)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(report.Text(), "a test must cite a durable document") {
		t.Fatalf("Design finding missing:\n%s", report.Text())
	}
}

func TestMissingTrackedPopulationFailsClosed(t *testing.T) {
	// VALIDATES: a missing Git population is an operational failure, never an empty green scan.
	// PREVENTS: losing Git or invoking the action outside a checkout disabling every check.
	root := t.TempDir()
	// Stop git's discovery at root: le's Go temp base can sit inside a git
	// checkout, where git would list that checkout's (empty) population of
	// root instead of failing, and the test would not drive the outside case.
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(root))
	_, err := checkLinks(root)
	if err == nil || !strings.Contains(err.Error(), "listing tracked") {
		t.Fatalf("err=%v", err)
	}
}

func TestDeadNameSourcePopulationFailsClosed(t *testing.T) {
	// VALIDATES: losing a required checker source is a finding rather than a shortened live-name set.
	// PREVENTS: deleting a dispatcher making all its documented checks appear valid.
	root := fixtureRepository(t, map[string]string{
		"plan/learned/HOOK-FRICTION.md": "The hook calls `check_missing_source`.\n",
	})
	report, err := checkLinks(root)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(report.Text(), "dead-name lint source is missing from the tree") {
		t.Fatalf("missing source did not fail closed:\n%s", report.Text())
	}
}

func fixtureRepository(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for rel, body := range files {
		writeFixture(t, root, rel, body)
	}
	runGit(t, root, "init", "-q")
	runGit(t, root, "config", "user.email", "doccheck@example.invalid")
	runGit(t, root, "config", "user.name", "doccheck fixture")
	runGit(t, root, "add", ".")
	runGit(t, root, "commit", "-q", "-m", "fixture")
	return root
}

func writeFixture(t *testing.T, root, rel, body string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func runGit(t *testing.T, root string, args ...string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", root}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v: %s", strings.Join(args, " "), err, out)
	}
}

// TestRecordTreesAreExcludedFromCitationPolicing pins which trees hold RECORDS
// rather than live prose.
//
// The one under test/ and the site fixtures are the ones with no reachable
// repair, which is what separates them from a stale path in a live page. A
// site fixture is a frozen publication a byte comparison pins, so a marker
// fails the test and a rewrite claims a publication that never happened.
func TestRecordTreesAreExcludedFromCitationPolicing(t *testing.T) {
	cases := []struct {
		path     string
		excluded bool
		why      string
	}{
		{"plan/journal/removal-leaves-the-file-on-disk.md", true, "already a record before this change"},
		{"internal/le/site/testdata/published-plugins-index.md", true,
			"a frozen publication a byte comparison forbids anyone to edit"},
		{"docs/architecture/core-design.md", false, "a live page is read for what is true now"},
		{"test/health/latest.json", false, "not a ledger; nothing under test/ is excluded wholesale"},
		{"internal/le/doc/check/links.go", false, "Go source keeps its Design header policed"},
	}

	for _, tc := range cases {
		t.Run(tc.path, func(t *testing.T) {
			if got := citation.Excluded(tc.path); got != tc.excluded {
				t.Fatalf("citation.Excluded(%q) = %v, want %v: %s", tc.path, got, tc.excluded, tc.why)
			}
		})
	}
}

// VALIDATES: the `le doc check hierarchy` entry point dispatches through
// Answer([]string{"hierarchy"}) to docwiring.Hierarchy, exiting 0 on a clean
// fixture and 1 on a broken fixture.
// PREVENTS: broken wiring between doccheck's action table and docwiring.Hierarchy.
func TestHierarchyActionViaAnswer(t *testing.T) {
	cleanFiles := map[string]string{
		"go.mod":              "module fixture\n",
		"feature-gates.txt":   "",
		"internal/app/app.go": "package app\n",
		"internal/app/README.md": "# App (internal/app)\n\n" +
			"Owns the fixture application.\n\n" +
			"## Primary design document (read first)\n\n" +
			"- `docs/architecture/app.md`\n\n" + // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
			"## What to read before editing\n\n" +
			"| Document | Why |\n|----------|-----|\n" +
			"| `ai/doors/system.md` | Platform boundaries |\n\n" +
			"## Packages here\n\n" +
			"- `internal/app` -- the fixture application\n",
		"ai/doors/README.md":          "# Doors\n\n- `system.md`\n",
		"ai/doors/system.md":          "# System\n\n<!-- door-base: internal -->\n",
		"docs/README.md":              "# Docs\n\n- [Overview](overview.md)\n- `guide/`\n- `architecture/`\n",
		"docs/overview.md":            "# Overview\n",
		"docs/architecture/README.md": "# Architecture\n\n- [App](app.md)\n",
		"docs/architecture/app.md":    "# App\n",
		"docs/guide/README.md":        "# Guide\n\n- [Intro](intro.md)\n",
		"docs/guide/intro.md":         "# Intro\n",
		"ai/INDEX.md":                 "# Index\n\n- `docs/overview.md`\n",
	}

	root := t.TempDir()
	for rel, body := range cleanFiles {
		writeFixture(t, root, rel, body)
	}
	t.Setenv("ZE_REPO_ROOT", root)
	env.ResetCache()
	t.Cleanup(env.ResetCache)

	payload, code := Answer([]string{"hierarchy"})
	if code != 0 {
		t.Fatalf("clean hierarchy Answer exited %d, want 0: %#v", code, payload)
	}
	report, ok := payload.(docwiring.HierarchyReport)
	if !ok {
		t.Fatalf("clean hierarchy Answer returned %T, want docwiring.HierarchyReport", payload)
	}
	if len(report.Findings) != 0 {
		t.Fatalf("clean hierarchy Answer had findings:\n%s", report.Text())
	}

	writeFixture(t, root, "docs/guide/orphan.md", "# Orphan\n")
	payload, code = Answer([]string{"hierarchy"})
	if code != 1 {
		t.Fatalf("broken hierarchy Answer exited %d, want 1: %#v", code, payload)
	}
	report, ok = payload.(docwiring.HierarchyReport)
	if !ok {
		t.Fatalf("broken hierarchy Answer returned %T, want docwiring.HierarchyReport", payload)
	}
	if !strings.Contains(report.Text(), "docs/guide/orphan.md:1") {
		t.Errorf("broken hierarchy Answer missing orphan finding:\n%s", report.Text())
	}
}

// VALIDATES: a licence text ze carries may name a file of its own project.
// PREVENTS: a red on words Ze copies byte for byte and cannot repair.
func TestLinksLeaveCreditTextsAlone(t *testing.T) {
	const citation = "See `internal/absent/owner.go` for the plots.\n"
	root := fixtureRepository(t, map[string]string{
		creditTextsPrefix + "0a1b": citation,
		"docs/page.md":             citation,
	})
	report, err := checkLinks(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Errors) != 1 || !strings.Contains(report.Errors[0], "docs/page.md") {
		t.Fatalf("errors=%q, want the page's dead citation alone", report.Errors)
	}
}
