// VALIDATES: coverage inventory discovers plugins from both plugin/registry.All
// and command/registry.ListRoot, per-unit and per-path inspection render clean
// text and kebab-case JSON, and the shrink-only baseline ratchet refuses new
// uncovered items, covered leftovers, and baseline growth relative to HEAD.
// PREVENTS: CLI-root plugins escaping documentation coverage, or new
// undocumented subsystems/files slipping into ai/doc-coverage-baseline.txt.
package doccoverage

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/env"
	docindex "github.com/ze-software/ze/internal/le/doc/index"
	"github.com/ze-software/ze/internal/le/doc/readrecord"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

const testValidReadme = `# Demo (internal/plugins/demo)

Owns demo behavior.

## Primary design document (read first)

- ` + "`docs/architecture/demo/overview.md`" + `

## What to read before editing

| Document | Why |
|----------|-----|
| ` + "`ai/doors/system.md`" + ` | Platform boundaries |

## Packages here

- ` + "`internal/plugins/demo`" + ` -- demo plugin
`

func writeFixtureTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for rel, body := range files {
		abs := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(abs), 0o750); err != nil {
			t.Fatalf("mkdir %s: %v", rel, err)
		}
		if err := os.WriteFile(abs, []byte(body), 0o600); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}
	return root
}

func initGitFixture(t *testing.T, root string) {
	t.Helper()
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "git", append([]string{"-C", root}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	runGit("init", "--quiet", "--initial-branch=main")
	runGit("add", "--all")
	runGit("-c", "user.email=t@t", "-c", "user.name=t", "-c", "commit.gpgsign=false", "commit", "--quiet", "-m", "seed")
}

func TestCoverageSeesCLIAndPluginRegistries(t *testing.T) {
	live := LiveRegistries()
	if len(live.Plugins) == 0 {
		t.Fatal("LiveRegistries().Plugins is empty, want compiled-in plugins from plugin/registry.All")
	}
	if len(live.CLIRoots) == 0 {
		t.Fatal("LiveRegistries().CLIRoots is empty, want compiled-in CLI roots from command/registry.ListRoot")
	}
	// Verify a CLI-root-only plugin (registered via command/registry, absent from
	// plugin/registry.All) is discovered alongside plugin/registry plugins.
	foundCLIOnly := false
	for _, rootName := range live.CLIRoots {
		if !slices.Contains(live.Plugins, rootName) {
			foundCLIOnly = true
			break
		}
	}
	if !foundCLIOnly {
		t.Fatalf("expected at least one CLI-root entry absent from plugin/registry.All; plugins=%v cliRoots=%v",
			live.Plugins, live.CLIRoots)
	}

	root := writeFixtureTree(t, map[string]string{
		"ai/doors/system.md":                 "# System\n",
		"docs/architecture/demo/overview.md": "# Demo\n",
		"internal/plugins/demo/README.md":    testValidReadme,
		"internal/plugins/demo/demo.go":      "// Design: docs/architecture/demo/overview.md -- demo\npackage demo\n",
		"internal/plugins/demo/register.go": "package demo\nimport \"github.com/ze-software/ze/internal/component/plugin/registry\"\n" +
			"func init() { _ = registry.Registration{Name: \"demo\"} }\n",
		"internal/plugins/clionly/register.go": "package clionly\nimport \"github.com/ze-software/ze/internal/component/command/registry\"\n" +
			"func init() { registry.RegisterRoot(\"clionly\", registry.Meta{}) }\n",
		"internal/plugins/clionly/run.go": "package clionly\n",
		"internal/extra/register.go": "package extra\nimport \"github.com/ze-software/ze/internal/component/command/registry\"\n" +
			"func init() { registry.RegisterRoot(\"extra-cli\", registry.Meta{}) }\n",
		"internal/extra/extra.go": "package extra\n",
	})

	report, err := BuildReport(root)
	if err != nil {
		t.Fatalf("BuildReport: %v", err)
	}
	if report.RegisteredPlugins != 1 {
		t.Errorf("RegisteredPlugins = %d, want 1 (%+v)", report.RegisteredPlugins, report.Registries)
	}
	if report.RegisteredCLIRoots != 2 {
		t.Errorf("RegisteredCLIRoots = %d, want 2 (%+v)", report.RegisteredCLIRoots, report.Registries)
	}
	if report.UncoveredRegistries != 2 {
		t.Errorf("UncoveredRegistries = %d, want 2 (%+v)", report.UncoveredRegistries, report.Registries)
	}

	entries, _, _, regCount := UncoveredEntries(report)
	if regCount != 1 {
		t.Errorf("UncoveredEntries registry count = %d, want 1 (cli-root:extra-cli outside required subsystem dirs); entries=%v",
			regCount, entries)
	}
	if !slices.Contains(entries, "internal/plugins/clionly") {
		t.Errorf("UncoveredEntries missing internal/plugins/clionly: %v", entries)
	}
	if !slices.Contains(entries, "cli-root:extra-cli") {
		t.Errorf("UncoveredEntries missing cli-root:extra-cli: %v", entries)
	}

	rawJSON, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("json.Marshal(report): %v", err)
	}
	if strings.Contains(string(rawJSON), "_") {
		t.Errorf("Report JSON contains snake_case keys: %s", rawJSON)
	}
}

func TestBaselineCheckRefusesNewUncoveredAndGrowth(t *testing.T) {
	root := writeFixtureTree(t, map[string]string{
		"ai/doors/system.md":                 "# System\n",
		"docs/architecture/demo/overview.md": "# Demo\n",
		"internal/plugins/demo/README.md":    testValidReadme,
		"internal/plugins/demo/demo.go":      "// Design: docs/architecture/demo/overview.md -- demo\npackage demo\n",
		"internal/plugins/legacy/legacy.go":  "// Design: docs/architecture/demo/overview.md -- legacy\npackage legacy\n",
		"internal/plugins/legacy/raw.go":     "package legacy\n",
	})

	// Seed initial baseline and commit it as HEAD.
	written, err := WriteBaseline(root)
	if err != nil {
		t.Fatalf("WriteBaseline: %v", err)
	}
	if written.Entries != 2 {
		t.Fatalf("WriteBaseline entries = %d, want 2 (internal/plugins/legacy + raw.go)", written.Entries)
	}
	initGitFixture(t, root)

	// Clean against HEAD baseline passes.
	clean, err := CheckBaseline(root)
	if err != nil {
		t.Fatalf("CheckBaseline(clean): %v", err)
	}
	if len(clean.Violations) != 0 {
		t.Fatalf("expected clean baseline check, got:\n%s", clean.Text())
	}

	// (a) Add a brand-new uncovered file and subsystem absent from HEAD -> refused.
	newFile := filepath.Join(root, "internal", "plugins", "brandnew", "new.go")
	if err := os.MkdirAll(filepath.Dir(newFile), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newFile, []byte("package brandnew\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	withNew, err := CheckBaseline(root)
	if err != nil {
		t.Fatalf("CheckBaseline(new uncovered): %v", err)
	}
	foundNewSub := false
	foundNewFile := false
	for _, v := range withNew.Violations {
		if v.Kind == violationNewUncovered && v.Path == "internal/plugins/brandnew" {
			foundNewSub = true
		}
		if v.Kind == violationNewUncovered && v.Path == "internal/plugins/brandnew/new.go" {
			foundNewFile = true
		}
	}
	if !foundNewSub || !foundNewFile {
		t.Fatalf("expected new-uncovered violations for brandnew dir and file, got:\n%s", withNew.Text())
	}

	// (b) Attempting to silence the refusal by growing ai/doc-coverage-baseline.txt -> refused!
	if _, err := WriteBaseline(root); err != nil {
		t.Fatalf("WriteBaseline(grow): %v", err)
	}
	grown, err := CheckBaseline(root)
	if err != nil {
		t.Fatalf("CheckBaseline(grown): %v", err)
	}
	foundGrowth := false
	for _, v := range grown.Violations {
		if v.Kind == violationBaselineGrowth && v.Path == "internal/plugins/brandnew" {
			foundGrowth = true
		}
	}
	if !foundGrowth {
		t.Fatalf("expected baseline-growth violation when adding entry absent at HEAD, got:\n%s", grown.Text())
	}

	// Clean up brandnew and restore baseline to HEAD's entries, then cover legacy/raw.go
	// without shrinking the baseline -> covered-in-baseline violation!
	if err := os.RemoveAll(filepath.Join(root, "internal", "plugins", "brandnew")); err != nil {
		t.Fatal(err)
	}
	baselinePath := filepath.Join(root, filepath.FromSlash(docindex.CoverageBaselineRel))
	if err := os.WriteFile(baselinePath, []byte("internal/plugins/legacy\ninternal/plugins/legacy/raw.go\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	rawPath := filepath.Join(root, "internal", "plugins", "legacy", "raw.go")
	if err := os.WriteFile(rawPath, []byte("// Design: docs/architecture/demo/overview.md -- raw\npackage legacy\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	stale, err := CheckBaseline(root)
	if err != nil {
		t.Fatalf("CheckBaseline(covered leftover): %v", err)
	}
	foundCovered := false
	for _, v := range stale.Violations {
		if v.Kind == violationCoveredInBaseline && v.Path == "internal/plugins/legacy/raw.go" {
			foundCovered = true
		}
	}
	if !foundCovered {
		t.Fatalf("expected covered-in-baseline violation for internal/plugins/legacy/raw.go, got:\n%s", stale.Text())
	}

	// Shrinking the baseline after covering raw.go passes!
	if _, err := WriteBaseline(root); err != nil {
		t.Fatalf("WriteBaseline(shrink): %v", err)
	}
	shrunk, err := CheckBaseline(root)
	if err != nil {
		t.Fatalf("CheckBaseline(shrunk): %v", err)
	}
	if len(shrunk.Violations) != 0 {
		t.Fatalf("shrunk baseline should pass, got:\n%s", shrunk.Text())
	}
}

func TestBaselineCheckRefusesDroppingStillUncoveredEntry(t *testing.T) {
	root := writeFixtureTree(t, map[string]string{
		"ai/doors/system.md":                 "# System\n",
		"docs/architecture/demo/overview.md": "# Demo\n",
		"internal/plugins/demo/README.md":    testValidReadme,
		"internal/plugins/demo/demo.go":      "// Design: docs/architecture/demo/overview.md -- demo\npackage demo\n",
		"internal/plugins/legacy/legacy.go":  "// Design: docs/architecture/demo/overview.md -- legacy\npackage legacy\n",
		"internal/plugins/legacy/raw.go":     "package legacy\n",
	})

	if _, err := WriteBaseline(root); err != nil {
		t.Fatalf("WriteBaseline: %v", err)
	}
	initGitFixture(t, root)

	// Delete a still-uncovered entry from the working-tree baseline while it remains in HEAD.
	baselinePath := filepath.Join(root, filepath.FromSlash(docindex.CoverageBaselineRel))
	if err := os.WriteFile(baselinePath, []byte("internal/plugins/legacy\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	dropped, err := CheckBaseline(root)
	if err != nil {
		t.Fatalf("CheckBaseline(dropped): %v", err)
	}
	foundMissing := false
	for _, v := range dropped.Violations {
		if v.Kind == violationMissingFromBaseline && v.Path == "internal/plugins/legacy/raw.go" {
			foundMissing = true
		}
	}
	if !foundMissing {
		t.Fatalf("expected %s violation for internal/plugins/legacy/raw.go, got:\n%s",
			violationMissingFromBaseline, dropped.Text())
	}

	// Removing the working-tree baseline completely while entries remain uncovered also fails.
	if err := os.Remove(baselinePath); err != nil {
		t.Fatal(err)
	}
	removed, err := CheckBaseline(root)
	if err != nil {
		t.Fatalf("CheckBaseline(removed baseline): %v", err)
	}
	if len(removed.Violations) != 2 {
		t.Fatalf("expected 2 %s violations after deleting baseline, got:\n%s",
			violationMissingFromBaseline, removed.Text())
	}
}

func TestInspectPathWorktreeLedgerIsolationAndReadError(t *testing.T) {
	t.Setenv("CLAUDE_CODE_SESSION_ID", "test-wt-coverage-session")
	t.Setenv("ZE_AGENT_ID", "")
	env.ResetCache()
	t.Cleanup(env.ResetCache)

	fp, err := lepath.AgentFingerprint("test-wt-coverage-session", "")
	if err != nil {
		t.Fatalf("AgentFingerprint: %v", err)
	}

	holder, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("EvalSymlinks: %v", err)
	}
	worktree := filepath.Join(holder, ".claude", "worktrees", "wt-iso")
	files := map[string]string{
		"ai/doors/system.md":                 "# System\n",
		"docs/architecture/demo/overview.md": "# Demo\n",
		"internal/plugins/demo/README.md":    testValidReadme,
		"internal/plugins/demo/demo.go":      "// Design: docs/architecture/demo/overview.md -- demo\npackage demo\n",
	}
	for rel, body := range files {
		abs := filepath.Join(worktree, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(abs), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(abs, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	statusFor := func(rep PathReport, page string) string {
		for _, r := range rep.Required {
			if r.Page == page {
				return r.Read
			}
		}
		return ""
	}

	// Record a bare key (main-checkout key) in the holder's ledger: it must NOT
	// match the worktree's checkout-qualified key.
	holderLedger := readrecord.DocLedgerPath(readrecord.SessionDir(holder), fp)
	if err := readrecord.AppendDocRead(holderLedger, "docs/architecture/demo/overview.md"); err != nil {
		t.Fatalf("AppendDocRead(bare): %v", err)
	}
	rep, err := InspectPath(worktree, "internal/plugins/demo/demo.go")
	if err != nil {
		t.Fatalf("InspectPath(bare holder key): %v", err)
	}
	if !rep.ReadStateKnown {
		t.Fatalf("ReadStateKnown = false, want true")
	}
	if got := statusFor(rep, "docs/architecture/demo/overview.md"); got != readStatusNo {
		t.Errorf("worktree matched main-checkout bare key in holder ledger: got %q, want %q", got, readStatusNo)
	}

	// Record the worktree-qualified key in the holder's ledger: now it MUST match.
	wtKey := readrecord.CheckoutKey(readrecord.CheckoutLabel(holder, worktree), "docs/architecture/demo/overview.md")
	if err := readrecord.AppendDocRead(holderLedger, wtKey); err != nil {
		t.Fatalf("AppendDocRead(worktree): %v", err)
	}
	rep, err = InspectPath(worktree, "internal/plugins/demo/demo.go")
	if err != nil {
		t.Fatalf("InspectPath(worktree key): %v", err)
	}
	if got := statusFor(rep, "docs/architecture/demo/overview.md"); got != readStatusYes {
		t.Errorf("worktree did not match its own checkout-qualified key: got %q, want %q", got, readStatusYes)
	}
	if got := statusFor(rep, "internal/plugins/demo/README.md"); got != readStatusNo {
		t.Errorf("unread README.md status = %q, want %q", got, readStatusNo)
	}

	// Non-ErrNotExist ledger read error (a directory at the ledger path) fails closed as unknown.
	badLedger := readrecord.DocLedgerPath(readrecord.SessionDir(worktree), fp)
	if err := os.MkdirAll(badLedger, 0o750); err != nil {
		t.Fatalf("mkdir bad ledger: %v", err)
	}
	rep, err = InspectPath(worktree, "internal/plugins/demo/demo.go")
	if err != nil {
		t.Fatalf("InspectPath(unreadable ledger): %v", err)
	}
	if rep.ReadStateKnown {
		t.Errorf("unreadable ledger reported ReadStateKnown=true, want false")
	}
	if got := statusFor(rep, "docs/architecture/demo/overview.md"); got != readStatusUnknown {
		t.Errorf("unreadable ledger status = %q, want %q", got, readStatusUnknown)
	}
}

func TestDocIndexCheckRunsRegisteredCoverageBaseline(t *testing.T) {
	root := writeFixtureTree(t, map[string]string{
		"ai/.keep":                           "",
		"ai/doors/system.md":                 "# System\n",
		"docs/architecture/demo/overview.md": "# Demo\n<!-- source: internal/plugins/demo/demo.go -->\n",
		"internal/plugins/demo/README.md":    testValidReadme,
		"internal/plugins/demo/demo.go":      "// Design: docs/architecture/demo/overview.md -- demo\npackage demo\n",
	})
	t.Setenv("ZE_REPO_ROOT", root)
	env.ResetCache()
	t.Cleanup(env.ResetCache)

	if _, code := docindex.Answer([]string{"update"}); code != 0 {
		t.Fatalf("docindex update exited %d, want 0", code)
	}
	if payload, code := docindex.Answer([]string{"check"}); code != 0 {
		t.Fatalf("clean docindex check exited %d, want 0 (payload=%+v)", code, payload)
	}

	// Adding an uncovered subsystem must make `le doc index check` fail even when both indexes are fresh.
	undocFile := filepath.Join(root, "internal", "plugins", "undoc", "undoc.go")
	if err := os.MkdirAll(filepath.Dir(undocFile), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(undocFile, []byte("package undoc\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, code := docindex.Answer([]string{"update"}); code != 0 {
		t.Fatalf("docindex update after adding undoc exited %d, want 0", code)
	}
	payload, code := docindex.Answer([]string{"check"})
	if code != 1 {
		t.Fatalf("docindex check with uncovered subsystem exited %d, want 1", code)
	}
	report, ok := payload.(docindex.IndexReport)
	if !ok {
		t.Fatalf("docindex check returned %T, want docindex.IndexReport", payload)
	}
	if !strings.Contains(report.Text(), "internal/plugins/undoc") {
		t.Errorf("docindex check output omitted internal/plugins/undoc:\n%s", report.Text())
	}
}
