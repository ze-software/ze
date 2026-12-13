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
		"internal/register.go": "package extra\nimport \"github.com/ze-software/ze/internal/component/command/registry\"\n" +
			"func init() { registry.RegisterRoot(\"extra-cli\", registry.Meta{}) }\n",
		"internal/extra.go": "package extra\n",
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

func makeValidSubsystemReadme(title, dir, docPath string) string {
	return "# " + title + " (" + dir + ")\n\n" +
		"Owns " + title + " behavior.\n\n" +
		"## Primary design document (read first)\n\n" +
		"- `" + docPath + "`\n\n" +
		"## What to read before editing\n\n" +
		"| Document | Why |\n" +
		"|----------|-----|\n" +
		"| `ai/doors/system.md` | Platform boundaries |\n\n" +
		"## Packages here\n\n" +
		"- `" + dir + "` -- subsystem root\n"
}

func TestPluginDiscoveryResolvesLocalSiblingAndImportedConsts(t *testing.T) {
	root := writeFixtureTree(t, map[string]string{
		"go.mod":                             "module github.com/ze-software/ze\n\ngo 1.27.4\n",
		"ai/doors/system.md":                 "# System\n",
		"docs/architecture/fib/overview.md":  "# FIB\n",
		"docs/architecture/fw/overview.md":   "# Firewall\n",
		"docs/architecture/bgp/overview.md":  "# BGP\n",
		"docs/architecture/misc/overview.md": "# Misc\n",

		// 1. Same-file constant: Name: pluginName (like fib-dummy / interface / routing-table).
		"internal/plugins/fib/README.md": makeValidSubsystemReadme("FIB", "internal/plugins/fib", "docs/architecture/fib/overview.md"),
		"internal/plugins/fib/dummy/register.go": `package dummy
import "github.com/ze-software/ze/internal/component/plugin/registry"
const pluginName = "fib-dummy"
func init() {
	reg := registry.Registration{Name: pluginName}
	_ = registry.Register(reg)
}
`,

		// 2. Sibling-file constant under covered nested subsystem + distractor Name field
		// (like firewall-irr under internal/component/firewall).
		"internal/component/firewall/README.md": makeValidSubsystemReadme("Firewall", "internal/component/firewall", "docs/architecture/fw/overview.md"),
		"internal/component/firewall/plugins/irr/irr.go": `// Design: docs/architecture/fw/overview.md -- irr
package irr
const pluginName = "firewall-irr"
type doctorCheck struct { Name string }
`,
		"internal/component/firewall/plugins/irr/register.go": `package irr
import "github.com/ze-software/ze/internal/component/plugin/registry"
func init() {
	_ = registry.Register(registry.Registration{Name: pluginName})
	_ = doctorCheck{Name: "firewall-irr-data-freshness"}
}
`,

		// 3. Imported-package constant: Name: loopdetect.LoopName (like loop under internal/component/bgp).
		"internal/component/bgp/README.md": makeValidSubsystemReadme("BGP", "internal/component/bgp", "docs/architecture/bgp/overview.md"),
		"internal/component/bgp/reactor/loopdetect/binding.go": `// Design: docs/architecture/bgp/overview.md -- loopdetect
package loopdetect
const LoopName = "loop"
`,
		"internal/component/bgp/reactor/filter/register.go": `package filter
import (
	"github.com/ze-software/ze/internal/component/bgp/reactor/loopdetect"
	"github.com/ze-software/ze/internal/component/plugin/registry"
)
func init() {
	_ = registry.Register(registry.Registration{Name: loopdetect.LoopName})
}
`,

		// 4. Uncovered nested subsystem using sibling-file constant (like anomaly-detect).
		"internal/plugins/anomaly/detect/config.go": `// Design: docs/architecture/misc/overview.md -- anomaly
package detect
const Name = "anomaly-detect"
`,
		"internal/plugins/anomaly/detect/register.go": `package detect
import "github.com/ze-software/ze/internal/component/plugin/registry"
func init() {
	_ = registry.Register(registry.Registration{Name: Name})
}
`,

		// 5. Non-register*.go filename registering both a plugin (local const) and CLI root (sibling const).
		"internal/plugins/misc/README.md": makeValidSubsystemReadme("Misc", "internal/plugins/misc", "docs/architecture/misc/overview.md"),
		"internal/plugins/misc/names.go": `// Design: docs/architecture/misc/overview.md -- names
package misc
const cliRootName = "misc-cli"
`,
		"internal/plugins/misc/plugin.go": `// Design: docs/architecture/misc/overview.md -- plugin
package misc
import (
	cmdreg "github.com/ze-software/ze/internal/component/command/registry"
	pluginreg "github.com/ze-software/ze/internal/component/plugin/registry"
)
const localPlugin = "misc-plugin"
func init() {
	_ = pluginreg.Register(pluginreg.Registration{Name: localPlugin})
	cmdreg.RegisterRoot(cliRootName, cmdreg.Meta{})
}
`,
	})

	report, err := BuildReport(root)
	if err != nil {
		t.Fatalf("BuildReport: %v", err)
	}

	wantPlugins := map[string]struct {
		dir     string
		covered bool
	}{
		"fib-dummy":      {dir: "internal/plugins/fib", covered: true},
		"firewall-irr":   {dir: "internal/component/firewall", covered: true},
		"loop":           {dir: "internal/component/bgp", covered: true},
		"anomaly-detect": {dir: "internal/plugins/anomaly", covered: false},
		"misc-plugin":    {dir: "internal/plugins/misc", covered: true},
	}

	seenPlugins := make(map[string]RegistryEntry)
	seenCLIRoots := make(map[string]RegistryEntry)
	for _, entry := range report.Registries {
		switch entry.Kind {
		case registryKindPlugin:
			seenPlugins[entry.Name] = entry
		case registryKindCLIRoot:
			seenCLIRoots[entry.Name] = entry
		}
	}

	if _, polluted := seenPlugins["firewall-irr-data-freshness"]; polluted {
		t.Errorf("distractor DoctorCheck.Name was falsely discovered as a plugin: %+v", seenPlugins)
	}
	if len(seenPlugins) != len(wantPlugins) {
		t.Fatalf("discovered %d plugins (%+v), want %d", len(seenPlugins), seenPlugins, len(wantPlugins))
	}
	for name, want := range wantPlugins {
		got, ok := seenPlugins[name]
		if !ok {
			t.Errorf("plugin %q not discovered; got %+v", name, seenPlugins)
			continue
		}
		if got.SubsystemDir != want.dir {
			t.Errorf("plugin %q SubsystemDir = %q, want %q", name, got.SubsystemDir, want.dir)
		}
		if got.Covered != want.covered {
			t.Errorf("plugin %q Covered = %v, want %v", name, got.Covered, want.covered)
		}
	}

	cliEntry, ok := seenCLIRoots["misc-cli"]
	if !ok {
		t.Fatalf("CLI root %q not discovered; got %+v", "misc-cli", seenCLIRoots)
	}
	if cliEntry.SubsystemDir != "internal/plugins/misc" || !cliEntry.Covered {
		t.Errorf("CLI root misc-cli = %+v, want dir=internal/plugins/misc covered=true", cliEntry)
	}

	// UncoveredEntries must list internal/plugins/anomaly once and emit zero plugin:* entries.
	entries, subCount, fileCount, regCount := UncoveredEntries(report)
	if subCount != 1 || fileCount != 0 || regCount != 0 {
		t.Errorf("UncoveredEntries counts = (sub=%d, file=%d, reg=%d), want (1, 0, 0); entries=%v",
			subCount, fileCount, regCount, entries)
	}
	if !slices.Equal(entries, []string{"internal/plugins/anomaly"}) {
		t.Errorf("UncoveredEntries = %v, want [internal/plugins/anomaly]", entries)
	}
}

// VALIDATES: BuildReport counts cmd/*, pkg/*, top-level internal/*, deploy,
// test, and examples/plugin as coverage units, classifies files under units
// lacking README.md as missing-readme, and CheckBaseline refuses uncovered
// non-subsystem code trees.
// PREVENTS: cmd/, pkg/, or top-level internal/ trees (such as internal/le)
// silently bypassing documentation coverage reporting and baseline gating.
func TestCoverageIncludesCmdPkgAndTopLevelInternalTrees(t *testing.T) {
	root := writeFixtureTree(t, map[string]string{
		"ai/doors/system.md":                  "# System\n",
		"docs/architecture/ze-bin.md":         "# ze Binary\n",
		"docs/architecture/plugin-sdk.md":     "# Plugin SDK\n",
		"docs/architecture/le-tooling.md":     "# le Tooling\n",
		"docs/architecture/deploy.md":         "# Deploy\n",
		"docs/architecture/testing.md":        "# Testing\n",
		"docs/architecture/plugin-example.md": "# Plugin Example\n",
		"cmd/ze/README.md":                    makeValidSubsystemReadme("ze", "cmd/ze", "docs/architecture/ze-bin.md"),
		"cmd/ze/main.go":                      "// Design: docs/architecture/ze-bin.md -- ze entrypoint\npackage main\n",
		"cmd/ze-installer/main.go":            "// Design: docs/architecture/ze-bin.md -- installer\npackage main\n",
		"pkg/plugin/sdk.go":                   "// Design: docs/architecture/plugin-sdk.md -- sdk\npackage plugin\n",
		"internal/le/tool.go":                 "// Design: docs/architecture/le-tooling.md -- tool\npackage le\n",
		"deploy/README.md":                    makeValidSubsystemReadme("Deploy", "deploy", "docs/architecture/deploy.md"),
		"deploy/docker/Dockerfile":            "FROM scratch\n",
		"test/README.md":                      makeValidSubsystemReadme("Test", "test", "docs/architecture/testing.md"),
		"test/functional/smoke.ci":            "# smoke\n",
		"examples/plugin/README.md":           makeValidSubsystemReadme("Example Plugin", "examples/plugin", "docs/architecture/plugin-example.md"),
		"examples/plugin/go/main.go":          "package main\n",
	})

	report, err := BuildReport(root)
	if err != nil {
		t.Fatalf("BuildReport: %v", err)
	}
	if report.Subsystems != 7 {
		t.Fatalf("Subsystems = %d, want 7 (units=%+v)", report.Subsystems, report.Units)
	}
	if report.CoveredSubsystems != 4 {
		t.Errorf("CoveredSubsystems = %d, want 4", report.CoveredSubsystems)
	}
	if report.UncoveredSubsystems != 3 {
		t.Errorf("UncoveredSubsystems = %d, want 3", report.UncoveredSubsystems)
	}
	if report.MissingReadme != 3 {
		t.Errorf("MissingReadme = %d, want 3", report.MissingReadme)
	}
	if report.CoveredFiles != 1 {
		t.Errorf("CoveredFiles = %d, want 1", report.CoveredFiles)
	}
	if report.MissingReadmeFiles != 3 {
		t.Errorf("MissingReadmeFiles = %d, want 3", report.MissingReadmeFiles)
	}

	byDir := make(map[string]SubsystemReport, len(report.Units))
	for i := range report.Units {
		unit := report.Units[i]
		byDir[unit.Dir] = unit
	}
	for _, wantCovered := range []string{"cmd/ze", "deploy", "examples/plugin", "test"} {
		unit, ok := byDir[wantCovered]
		if !ok {
			t.Errorf("missing expected covered unit %q", wantCovered)
			continue
		}
		if !unit.Covered || unit.Class != docindex.CoverageClassCovered {
			t.Errorf("unit %q = (covered=%v, class=%q, problems=%+v), want covered",
				wantCovered, unit.Covered, unit.Class, unit.ReadmeProblems)
		}
	}
	for _, wantMissing := range []string{"cmd/ze-installer", "internal/le", "pkg/plugin"} {
		unit, ok := byDir[wantMissing]
		if !ok {
			t.Errorf("missing expected uncovered unit %q", wantMissing)
			continue
		}
		if unit.Covered || unit.HasReadme || unit.Class != docindex.CoverageClassMissingReadme {
			t.Errorf("unit %q = (covered=%v, hasReadme=%v, class=%q), want missing-readme",
				wantMissing, unit.Covered, unit.HasReadme, unit.Class)
		}
		if unit.MissingReadmeFiles != 1 {
			t.Errorf("unit %q MissingReadmeFiles = %d, want 1", wantMissing, unit.MissingReadmeFiles)
		}
	}

	entries, subCount, fileCount, regCount := UncoveredEntries(report)
	wantEntries := []string{"cmd/ze-installer", "internal/le", "pkg/plugin"}
	if !slices.Equal(entries, wantEntries) {
		t.Errorf("UncoveredEntries = %v, want %v", entries, wantEntries)
	}
	if subCount != 3 || fileCount != 0 || regCount != 0 {
		t.Errorf("UncoveredEntries counts = (sub=%d, file=%d, reg=%d), want (3, 0, 0)", subCount, fileCount, regCount)
	}

	checked, err := CheckBaseline(root)
	if err != nil {
		t.Fatalf("CheckBaseline: %v", err)
	}
	seenViol := make(map[string]bool)
	for _, v := range checked.Violations {
		if v.Kind == violationNewUncovered {
			seenViol[v.Path] = true
		}
	}
	for _, wantMissing := range wantEntries {
		if !seenViol[wantMissing] {
			t.Errorf("CheckBaseline did not report %s violation for %q:\n%s",
				violationNewUncovered, wantMissing, checked.Text())
		}
	}
}
