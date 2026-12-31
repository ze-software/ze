// VALIDATES: spec-le-is-a-ze-binary AC-5, AC-7, AC-8 -- the grammar gate is
// called as a function, answers structured data, and keeps its three exit codes
// apart.
// PREVENTS: the fail-open the script carried. Three of its five feeders walk the
// working directory, and it skipped a file it could not open, ignored a scanner
// error and ignored a Go file it could not parse, so a tree it never read
// printed `cli-grammar: OK`.

package cligrammar

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command/grammar"
	"github.com/ze-software/ze/internal/core/textbuf"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

// writeTree writes a tree from a path-to-body map and answers its root.
func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for rel, body := range files {
		path := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatalf("create %s: %v", filepath.Dir(path), err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}
	return dir
}

// cleanFixture is a tree holding one of every population the gate reads, and no
// violation in any of them.
func cleanFixture(t *testing.T) map[string]string {
	t.Helper()
	return map[string]string{
		"internal/a/yang/ze-a-conf.yang": "module ze-a-conf {\n  container traffic {\n    leaf x { type string; }\n  }\n}\n",
		"cmd/ze/roots.go":                "package main\n\nfunc wire() { registry.MustRegisterRootHandler(\"env\", nil, meta) }\n",
		"demos/terminal/one/demo.tape":   "Type \"ze show interface\"\n",
	}
}

// VALIDATES: the gate passes over this checkout and read every population.
// PREVENTS: a port whose walk roots resolve to nothing, which would look
// identical to a clean tree.
func TestTheRealCheckoutPassesAndWasRead(t *testing.T) {
	tree, err := lepath.Root()
	if err != nil {
		t.Fatalf("resolve the repository root: %v", err)
	}

	result, err := Check(tree, DefaultFloor, leProbeRoots())
	if err != nil {
		t.Fatalf("the gate could not read this checkout: %v", err)
	}
	if !result.Valid {
		t.Errorf("this checkout fails the grammar gate:\n%s", result.Text())
	}
	if result.Checked == 0 || result.RootsChecked == 0 || result.DemoScripts == 0 {
		t.Errorf("the gate checked %d commands, %d roots and %d demo scripts; a zero is a population it never read",
			result.Checked, result.RootsChecked, result.DemoScripts)
	}
}

// VALIDATES: spec-fixit-selector-narrows-through-a-pipe AC-1 -- the real
// checkout carries zero R10 display-selector findings across a non-zero
// display-command population.
// PREVENTS: display commands reintroducing mandatory path selectors instead of
// `| limit <key> <value>`, or R10 silently passing over a zero population.
func TestTheRealCheckoutHasNoDisplaySelector(t *testing.T) {
	tree, err := lepath.Root()
	if err != nil {
		t.Fatalf("resolve the repository root: %v", err)
	}

	result, err := Check(tree, DefaultFloor, leProbeRoots())
	if err != nil {
		t.Fatalf("the gate could not read this checkout: %v", err)
	}
	if result.DisplayCommandsChecked == 0 {
		t.Fatalf("R10 checked 0 display commands; a zero population proves nothing")
	}

	var r10 []grammar.Finding
	for _, finding := range result.Findings {
		if finding.Rule == grammar.RuleDisplaySelector {
			r10 = append(r10, finding)
		}
	}
	if len(r10) > 0 {
		var tb textbuf.Buffer
		tb.Str("checkout has ").Int(int64(len(r10))).Str(" R10 display-selector finding(s) across ").
			Int(int64(result.DisplayCommandsChecked)).Str(" checked display commands:\n")
		for _, finding := range r10 {
			tb.Str("  ").Str(finding.Command).Str(": ").Str(finding.Message).Byte('\n')
		}
		t.Error(tb.String())
	}
}

// VALIDATES: a tree holding none of the gate's populations is an ERROR.
// PREVENTS: the script's fail-open. Run outside a checkout it read no .yang
// file, resolved no root and opened no demo script, and still printed OK.
func TestATreeTooSmallToBeTheOneAskedAboutIsAnError(t *testing.T) {
	tree := writeTree(t, cleanFixture(t))

	if _, err := Check(tree, DefaultFloor, leProbeRoots()); err == nil {
		t.Fatal("a tree holding one file per population passed the default floor")
	}

	for _, floor := range []Floor{
		{YANGFiles: 2, Roots: 0, DemoScripts: 0},
		{YANGFiles: 0, Roots: 2, DemoScripts: 0},
		{YANGFiles: 0, Roots: 0, DemoScripts: 2},
		{GoFiles: 2},
		{FlagSets: 1},
	} {
		if _, err := Check(tree, floor, leProbeRoots()); err == nil {
			t.Errorf("a tree under the floor %+v passed", floor)
		}
	}
}

// VALIDATES: a Go file the parser cannot read stops the run.
// PREVENTS: a root registration nobody resolved being counted as no
// registration at all, which is how a bad name would reach the shipped CLI with
// the gate green.
func TestAFileThatWillNotParseStopsTheRun(t *testing.T) {
	files := cleanFixture(t)
	files["cmd/ze/bad.go"] = "package main\n\nfunc broken( {\n"
	tree := writeTree(t, files)

	_, err := Check(tree, Floor{}, leProbeRoots())
	if err == nil {
		t.Fatal("a file that will not parse was walked past")
	}
	if !strings.Contains(err.Error(), "parse") {
		t.Errorf("the error is %v, want one naming the parse", err)
	}
}

// VALIDATES: each of the three row sets is drawn over a tree that carries one.
// PREVENTS: a feeder that stopped firing, which no clean-tree run can show.
func TestEachFeederDrawsItsRowOverAFixture(t *testing.T) {
	files := cleanFixture(t)
	files["internal/a/yang/ze-a-cmd.yang"] = "module ze-a-cmd {\n  leaf detail { description \"--detail is banned here\"; }\n}\n"
	files["demos/terminal/one/demo.tape"] = "Type \"ze show interface\"\nType \"ze mystery-verb\"\n"
	tree := writeTree(t, files)

	result, err := Check(tree, Floor{}, leProbeRoots())
	if err != nil {
		t.Fatalf("the gate failed over the fixture: %v", err)
	}
	if result.Valid {
		t.Fatalf("a tree holding a flag in YANG and a dead launch form passed:\n%s", result.Text())
	}
	if len(result.FlagInYANG) != 1 {
		t.Errorf("the R3 feeder drew %d rows, want the one --detail line: %+v", len(result.FlagInYANG), result.FlagInYANG)
	}
	if len(result.DemoLaunch) != 1 || result.DemoLaunch[0].Token != "mystery-verb" {
		t.Fatalf("the call-site feeder drew %+v, want the one dead launch form", result.DemoLaunch)
	}
	if result.DemoLaunch[0].File != "demos/terminal/one/demo.tape" {
		t.Errorf("the row names %q, want the tree-relative path", result.DemoLaunch[0].File)
	}
}

// VALIDATES: a comment in a demo definition is prose rather than a call site.
// PREVENTS: false positives that would make the feeder unusable and get it
// switched off.
func TestProseInADemoDefinitionIsNotACallSite(t *testing.T) {
	files := cleanFixture(t)
	files["demos/terminal/one/demo.tape"] = "# ze narrated-verb\nType \"ze show interface\"\n"
	tree := writeTree(t, files)

	result, err := Check(tree, Floor{}, leProbeRoots())
	if err != nil {
		t.Fatalf("the gate failed over the fixture: %v", err)
	}
	if len(result.DemoLaunch) != 0 {
		t.Errorf("prose was read as a call site: %+v", result.DemoLaunch)
	}
}

func TestAFlagOnlyZeInvocationStopsAtTheShellBoundary(t *testing.T) {
	got := launchTokens(strings.Fields(`ze --version | ze pipe count`))
	if strings.Join(got, ",") != "pipe" {
		t.Fatalf("launch tokens = %v, want only the second ze command", got)
	}
}

// VALIDATES: AC-7 -- the payload is data a JSON encoder takes, with the native
// report's own keys.
// PREVENTS: a port that answers a rendered page, which no pipe operator can act
// on.
func TestResultIsStructuredData(t *testing.T) {
	raw, err := json.Marshal(Result{
		Findings:   []grammar.Finding{{Command: "show x", Rule: "R1", Message: "m"}},
		FlagInYANG: []FlagHit{{File: "a.yang", Line: 2, Text: "--x"}},
		DemoLaunch: []DemoLaunchHit{{File: "b.tape", Line: 3, Token: "t"}},
		Exempt:     map[string]int{"bridge": 3},
		FlagFindings: []FlagRegisterHit{{
			File: "c.go", Line: 4,
			Command: "config dump", Rule: "F3", Flag: "--json", Message: "m",
		}},
		FlagDebt: []FlagDebt{{Entry: "F3 config dump --json", Reason: "r", Tracked: 1, Present: 1}},
	})
	if err != nil {
		t.Fatalf("the payload does not encode: %v", err)
	}
	for _, key := range []string{
		`"findings"`, `"flag-in-yang"`, `"demo-launch"`, `"exempt-by-category"`,
		`"commands-checked"`, `"display-commands-checked"`, `"demo-scripts-checked"`, `"roots-checked"`,
		`"root-namespace-exempt"`, `"tree-namespace-exempt"`,
		`"pending-namespace-split"`, `"valid"`,
		`"flag-findings"`, `"flag-debt"`, `"flag-sets-read"`, `"flag"`, `"rule"`,
		`"flag-sets-in-scope"`, `"flag-sets-out-of-scope"`,
		`"flag-names-unresolved"`, `"flag-set-names-unresolved"`, `"flag-registrations-unresolved"`,
		`"client-literals-served-locally"`, `"go-files-read"`,
	} {
		if !strings.Contains(string(raw), key) {
			t.Errorf("the payload has no %s key: %s", key, raw)
		}
	}
}

// VALIDATES: the page carries a section per row set and the right verdict.
// PREVENTS: a failing gate whose page still reads OK, which is what a reader
// acts on.
func TestThePageCarriesEachSectionAndItsVerdict(t *testing.T) {
	clean := (&Result{Checked: 5, DisplayCommandsChecked: 3, RootsChecked: 2, Exempt: map[string]int{"bridge": 1}, Valid: true}).Text()
	if !strings.Contains(clean, "cli-grammar: OK") {
		t.Errorf("the clean page does not carry its verdict:\n%s", clean)
	}
	if !strings.Contains(clean, "Display commands checked (R10): 3") {
		t.Errorf("the clean page does not carry its display-command count:\n%s", clean)
	}
	if !strings.Contains(clean, "Exempt (bridge): 1") {
		t.Errorf("the clean page does not carry its exemptions:\n%s", clean)
	}

	failed := (&Result{
		Findings:     []grammar.Finding{{Command: "show x", Rule: "R1", Message: "m"}},
		FlagInYANG:   []FlagHit{{File: "a.yang", Line: 2, Text: "--x"}},
		DemoLaunch:   []DemoLaunchHit{{File: "b.sh", Line: 3, Token: "t"}},
		Exempt:       map[string]int{},
		RootExempt:   1,
		TreeExempt:   2,
		PendingSplit: 3,
		FlagFindings: []FlagRegisterHit{{
			File: "c.go", Line: 4,
			Command: "config dump", Rule: "F3", Flag: "--json", Message: "second spelling",
		}},
		FlagDebt: []FlagDebt{
			{Entry: "F4 config set", Reason: "not declared yet", Tracked: 4, Present: 4},
			{Entry: "F1 --plugins", Reason: "fix in flight", Tracked: 1, Present: 0},
		},
	}).Text()
	for _, want := range []string{
		"## Grammar violations (1)", "## --flag in YANG (1)",
		"## Dead launch form in demo scripts (1)",
		"Root namespace-exempt (indivisible compounds): 1",
		"Tree namespace-exempt (indivisible compounds): 2",
		"Pending namespace-split (R9 debt, tracked for rename migration): 3",
		"## Flag in the wrong register (1)", "[F3] config dump  (c.go:4)",
		"## Tracked flag-register debt (2)",
		"F4 config set  -- 4 flags", "F1 --plugins  -- FIXED, delete this entry",
		"cli-grammar: FAILED (1 grammar, 1 flag-in-yang, 1 demo-launch, 1 flag-register)",
	} {
		if !strings.Contains(failed, want) {
			t.Errorf("the failing page has no %q:\n%s", want, failed)
		}
	}
}

// VALIDATES: the command takes no argument.
// PREVENTS: a value read as a tree path, which would let a caller point a gate
// at something other than the checkout it is run in. The word names no action,
// so the table refuses it with the usage code 2 (spec-le-cli-usability
// D-P3-stray).
func TestTheCommandRefusesAnArgument(t *testing.T) {
	if _, code := Answer([]string{"internal"}); code != 2 {
		t.Errorf("a value after the command answers %d, want 2", code)
	}
}

// leProbeRoots is a le command population for the feeders this file does not
// exercise. The real surface reaches Check from the action, where every le
// package is linked; a test binary linking one package would fail the floor
// for a reason that says nothing about the grammar.
func leProbeRoots() []string {
	roots := make([]string, 0, 64)
	for index := range 64 {
		roots = append(roots, "probe"+strconv.Itoa(index))
	}
	return roots
}

// VALIDATES: AC-19 of spec-le-subject-first-command-tree. Feeder 6 flags a hyphenated
// le root whose left segment names an object, by both of its detectors: a left
// segment that is a registered root of its own, and a left segment two roots
// share.
// PREVENTS: the state this test was written to end. Every other case in this
// file feeds the feeder leProbeRoots, sixty-four names with no hyphen in any of
// them, so the finding path could not be reached and a feeder that stopped
// firing would look exactly like a clean surface.
func TestTheLeFeederFlagsAHyphenatedObjectRoot(t *testing.T) {
	for _, test := range []struct {
		name    string
		extra   []string
		flagged string
		why     string
	}{
		{
			name:    "the left segment is a registered root",
			extra:   []string{"verify", "verify-lint"},
			flagged: "verify-lint",
			why:     "verify is a command of its own, so verify-lint hides a member of it",
		},
		{
			name:    "two roots share the left segment",
			extra:   []string{"spec-citation", "spec-session"},
			flagged: "spec-citation",
			why:     "no spec root exists, and two roots sharing the segment is what names the object",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			result, err := Check(writeTree(t, cleanFixture(t)), Floor{}, append(leProbeRoots(), test.extra...))
			if err != nil {
				t.Fatalf("the gate failed over the fixture: %v", err)
			}
			if !namesLeFinding(&result, test.flagged) {
				t.Fatalf("%s was not flagged (%s); feeder 6 drew:\n%s", test.flagged, test.why, result.Text())
			}
		})
	}
}

// VALIDATES: spec-le-subject-first-command-tree AC-19. The retired hyphenated
// roots (`test-unit`, `test-chaos`) remain absent from leNamespaceExempt and
// are flagged with zero exemptions counted, while the closed set of indivisible
// compounds in leNamespaceExempt is honored and counted.
// PREVENTS: an exemption that silently excuses a retired split, or an
// exemption valve that stops counting what it excuses.
func TestTheLeExemptionIsHonouredAndCounted(t *testing.T) {
	for _, retired := range []string{"test-unit", "test-chaos"} {
		if leNamespaceExempt[retired] {
			t.Fatalf("leNamespaceExempt still holds retired root %q", retired)
		}
	}
	roots := append(leProbeRoots(), "test-unit", "test-chaos")

	result, err := Check(writeTree(t, cleanFixture(t)), Floor{}, roots)
	if err != nil {
		t.Fatalf("the gate failed over the fixture: %v", err)
	}
	for _, root := range []string{"test-unit", "test-chaos"} {
		if !namesLeFinding(&result, root) {
			t.Errorf("%s shares the test segment with another root and was not flagged:\n%s", root, result.Text())
		}
	}
	if result.LeExempt != 0 {
		t.Errorf("the run counted %d le exemptions, want 0 for retired roots", result.LeExempt)
	}

	exemptRoots := append(leProbeRoots(),
		"arch error-inventory", "arch error-wrap",
		"test container", "test container-seed",
		"test deployment vpp-lifecycle", "test deployment vpp-pppoe",
	)
	exemptResult, err := Check(writeTree(t, cleanFixture(t)), Floor{}, exemptRoots)
	if err != nil {
		t.Fatalf("the gate failed over the exempt fixture: %v", err)
	}
	if exemptResult.LeExempt != len(leNamespaceExempt) {
		t.Errorf("the run counted %d le exemptions, want %d:\n%s", exemptResult.LeExempt, len(leNamespaceExempt), exemptResult.Text())
	}
	for exempt := range leNamespaceExempt {
		if namesLeFinding(&exemptResult, exempt) {
			t.Errorf("exempt le compound %q was flagged:\n%s", exempt, exemptResult.Text())
		}
	}
}

// VALIDATES: a hyphenated root whose left segment names no object stays clean.
// PREVENTS: the rule's own trap, "a shared prefix is not a namespace", read
// backwards into a gate that flags every hyphen.
func TestALoneCompoundRootIsNotAFinding(t *testing.T) {
	result, err := Check(writeTree(t, cleanFixture(t)), Floor{}, append(leProbeRoots(), "dash-stdio"))
	if err != nil {
		t.Fatalf("the gate failed over the fixture: %v", err)
	}
	if namesLeFinding(&result, "dash-stdio") {
		t.Errorf("dash-stdio was flagged; no root is called dash and no second root shares the segment:\n%s", result.Text())
	}
}

// namesLeFinding reports whether the run drew a root-namespace finding against
// one command.
func namesLeFinding(result *Result, command string) bool {
	for _, finding := range result.Findings {
		if finding.Command == command {
			return true
		}
	}
	return false
}

// flagFixture is a tree carrying one violation of each flag-register shape:
// a root spelled as a flag, a client command string with a flag in it, a flag
// that repeats a pipe operator, and a flag no registry declares.
func flagFixture(t *testing.T) map[string]string {
	t.Helper()
	files := cleanFixture(t)
	files["cmd/ze/roots.go"] = "package main\n\n" +
		"func wire() {\n" +
		"\tregistry.MustRegisterRootHandler(\"env\", nil, meta)\n" +
		"\tregistry.MustRegisterRootHandler(\"fixture\", nil, meta)\n" +
		"\tregistry.MustRegisterRootHandler(\"--everything\", nil, meta)\n" +
		"}\n"
	files["internal/fixture/client.go"] = "package fixture\n\n" +
		"const send = \"request peer teardown --reason 1\"\n"
	files["internal/fixture/tool.go"] = "package fixture\n\n" +
		"func register() {\n" +
		"\tcommand.MustRegisterLocalData(\"show fixture thing\", nil, meta, nil)\n" +
		"}\n\n" +
		"func run(args []string) int {\n" +
		"\tfs := flag.NewFlagSet(\"ze fixture thing\", flag.ContinueOnError)\n" +
		"\tjson := fs.Bool(\"json\", false, \"output as JSON\")\n" +
		"\tdepth := fs.Int(\"depth\", 0, \"how deep to walk\")\n" +
		"\treturn use(json, depth, fs.Parse(args))\n" +
		"}\n"
	return files
}

// rulesFound answers how many findings each rule drew.
func rulesFound(result *Result) map[string]int {
	counts := map[string]int{}
	for _, hit := range result.FlagFindings {
		counts[hit.Rule]++
	}
	return counts
}

// VALIDATES: feeder 7 draws a row for each of the four shapes it detects.
// PREVENTS: a check that cannot fail. A gate over an offline surface with no
// violation in it reads identically to a gate that judged nothing.
func TestTheFlagFeederDrawsARowForEachShape(t *testing.T) {
	tree := writeTree(t, flagFixture(t))

	result, err := Check(tree, Floor{}, leProbeRoots())
	if err != nil {
		t.Fatalf("the gate failed over the fixture: %v", err)
	}
	if result.Valid {
		t.Fatalf("a tree holding one violation of each flag rule passed:\n%s", result.Text())
	}

	counts := rulesFound(&result)
	for _, rule := range []string{
		grammar.RuleFlagIsACommand, grammar.RuleFlagToTheDaemon,
		grammar.RuleFlagIsAPipe, grammar.RuleFlagUndeclared,
	} {
		if counts[rule] == 0 {
			t.Errorf("rule %s drew no row over a tree that violates it:\n%s", rule, result.Text())
		}
	}
	if result.FlagSetsRead != 1 || result.FlagSetsInScope != 1 {
		t.Errorf("the scan read %d flag sets, %d in scope, want the fixture's one",
			result.FlagSetsRead, result.FlagSetsInScope)
	}
}

// VALIDATES: F3 fires on a rendering flag whose command is NOT registered
// through command.MustRegisterLocalData, and stops at the ze command surface.
// PREVENTS: the condition the feeder first shipped with, which asked how a
// command was registered before it asked whether the flag renders. That made a
// command reaching no pipe layer the exempt case, when it is the defect.
func TestARenderingFlagOnAnUnregisteredCommandIsAFinding(t *testing.T) {
	files := cleanFixture(t)
	files["cmd/ze/roots.go"] = "package main\n\n" +
		"func wire() {\n" +
		"\tregistry.MustRegisterRootHandler(\"env\", nil, meta)\n" +
		"\tregistry.MustRegisterRootHandler(\"fixture\", nil, meta)\n" +
		"}\n"
	files["internal/fixture/tool.go"] = "package fixture\n\n" +
		"func run(args []string) int {\n" +
		"\tfs := flag.NewFlagSet(\"ze fixture thing\", flag.ContinueOnError)\n" +
		"\tyaml := fs.Bool(\"yaml\", false, \"output as YAML\")\n" +
		"\tdepth := fs.Int(\"depth\", 0, \"how deep to walk\")\n" +
		"\treturn use(yaml, depth, fs.Parse(args))\n" +
		"}\n\n" +
		"func perf(args []string) int {\n" +
		"\tfs := flag.NewFlagSet(\"ze-mock-server run\", flag.ContinueOnError)\n" +
		"\treturn use(fs.Bool(\"json\", false, \"output as JSON\"), fs.Parse(args))\n" +
		"}\n"
	tree := writeTree(t, files)

	result, err := Check(tree, Floor{}, leProbeRoots())
	if err != nil {
		t.Fatalf("the gate failed over the fixture: %v", err)
	}

	pipeHits := 0
	for _, hit := range result.FlagFindings {
		if hit.Rule != grammar.RuleFlagIsAPipe {
			continue
		}
		pipeHits++
		if hit.Command != "fixture thing" || hit.Flag != "--yaml" {
			t.Errorf("F3 drew %s %s, want the unregistered command's --yaml", hit.Command, hit.Flag)
		}
		if !strings.Contains(hit.Message, "MustRegisterLocalData") {
			t.Errorf("the finding does not name the registration that fixes it: %q", hit.Message)
		}
	}
	if pipeHits != 1 {
		t.Errorf("F3 drew %d rows, want the one on the unregistered ze command:\n%s", pipeHits, result.Text())
	}
}

// VALIDATES: a client command string carrying a flag on a path registered
// through command.MustRegisterLocalData is set aside as served locally,
// whether the registration spells the path as a literal, as a constant of its
// own file, or as a constant of a sibling file; with no registration the same
// string draws its F2 row.
// PREVENTS: the false F2 rows `show yang tree --commands` drew once the
// registration named its path through a constant: the scan read only literals,
// lost the registration, and reported a flag the daemon never sees.
func TestAFlagOnALocallyServedPathDrawsNoF2Row(t *testing.T) {
	const sent = "package fixture\n\nconst send = \"show yang tree --commands\"\n"
	for _, tc := range []struct {
		name       string
		files      map[string]string
		servedWant int
	}{
		{name: "unregistered", files: map[string]string{}, servedWant: 0},
		{name: "literal", servedWant: 1, files: map[string]string{
			"internal/fixture/tool.go": "package fixture\n\nfunc register() {\n" +
				"\tcommand.MustRegisterLocalData(\"show yang tree\", nil, meta, nil)\n}\n",
		}},
		{name: "file constant", servedWant: 1, files: map[string]string{
			"internal/fixture/tool.go": "package fixture\n\nconst treePath = \"show yang tree\"\n\n" +
				"func register() {\n\tcommand.MustRegisterLocalData(treePath, nil, meta, nil)\n}\n",
		}},
		{name: "sibling constant", servedWant: 1, files: map[string]string{
			"internal/fixture/paths.go": "package fixture\n\nconst treePath = \"show yang tree\"\n",
			"internal/fixture/tool.go": "package fixture\n\nfunc register() {\n" +
				"\tcommand.MustRegisterLocalData(treePath, nil, meta, nil)\n}\n",
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := cleanFixture(t)
			files["internal/fixture/client.go"] = sent
			maps.Copy(files, tc.files)
			result, err := Check(writeTree(t, files), Floor{}, leProbeRoots())
			if err != nil {
				t.Fatalf("the gate failed over the fixture: %v", err)
			}
			f2Rows := 0
			for _, hit := range result.FlagFindings {
				if hit.Rule == grammar.RuleFlagToTheDaemon {
					f2Rows++
				}
			}
			if f2Rows != 1-tc.servedWant {
				t.Errorf("F2 drew %d rows, want %d:\n%s", f2Rows, 1-tc.servedWant, result.Text())
			}
			if result.ClientLiteralsServedLocally != tc.servedWant {
				t.Errorf("%d command strings were set aside as served locally, want %d",
					result.ClientLiteralsServedLocally, tc.servedWant)
			}
		})
	}
}

// VALIDATES: --version, -V, --help and -h pass, and so does a root with no
// hyphen at all.
// PREVENTS: the one exception ai/rules/cli.md names being gated away. A person
// meeting `ze` types one of the four before any help exists to tell them
// otherwise.
func TestTheFourUniversalFlagsPassTheGate(t *testing.T) {
	files := cleanFixture(t)
	files["cmd/ze/roots.go"] = "package main\n\n" +
		"func wire() {\n" +
		"\tregistry.MustRegisterRootHandler(\"--version\", nil, meta)\n" +
		"\tregistry.MustRegisterRootHandler(\"-V\", nil, meta)\n" +
		"\tregistry.MustRegisterRootHandler(\"--help\", nil, meta)\n" +
		"\tregistry.MustRegisterRootHandler(\"-h\", nil, meta)\n" +
		"\tregistry.MustRegisterRootHandler(\"env\", nil, meta)\n" +
		"}\n"
	tree := writeTree(t, files)

	result, err := Check(tree, Floor{}, leProbeRoots())
	if err != nil {
		t.Fatalf("the gate failed over the fixture: %v", err)
	}
	if count := rulesFound(&result)[grammar.RuleFlagIsACommand]; count != 0 {
		t.Errorf("the four universal flags drew %d findings:\n%s", count, result.Text())
	}
}

// VALIDATES: a FlagSpec whose Name is a string constant of its own package,
// declared in a sibling file, is resolved and declares the flag, and one whose
// Name resolves to nothing is counted rather than dropped.
// PREVENTS: F4 reporting a declared flag as undeclared. `init` spells
// `--managed` once, in the file that parses it, and the register file names
// that constant; a scan reading literals alone dropped the name in silence and
// failed the checkout (2026-09-17).
func TestAFlagSpecNamedByAPackageConstantIsDeclared(t *testing.T) {
	files := cleanFixture(t)
	files["cmd/ze/roots.go"] = "package main\n\n" +
		"func wire() {\n" +
		"\tregistry.MustRegisterRootHandler(\"env\", nil, meta)\n" +
		"\tregistry.MustRegisterRootHandler(\"fixture\", nil, meta)\n" +
		"}\n"
	files["internal/fixture/main.go"] = "package fixture\n\n" +
		"const flagManaged = \"--managed\"\n\n" +
		"func run(args []string) int {\n" +
		"\tfs := flag.NewFlagSet(\"fixture\", flag.ContinueOnError)\n" +
		"\tmanaged := fs.Bool(\"managed\", false, \"fleet mode\")\n" +
		"\treturn use(managed, fs.Parse(args))\n" +
		"}\n"
	files["internal/fixture/register.go"] = "package fixture\n\n" +
		"func init() {\n" +
		"\tregistry.RegisterCommandFlags(\"fixture\", []registry.FlagSpec{\n" +
		"\t\t{Name: flagManaged, Description: \"fleet mode\"},\n" +
		"\t\t{Name: flagUnknown, Description: \"declared by nothing\"},\n" +
		"\t})\n" +
		"}\n"
	tree := writeTree(t, files)

	result, err := Check(tree, Floor{}, leProbeRoots())
	if err != nil {
		t.Fatalf("the gate failed over the fixture: %v", err)
	}
	if count := rulesFound(&result)[grammar.RuleFlagUndeclared]; count != 0 {
		t.Errorf("a flag declared through a package constant drew %d F4 finding(s):\n%s", count, result.Text())
	}
	if result.FlagNamesUnresolved != 1 {
		t.Errorf("the scan reported %d unreadable flag names, want the one constant no file declares",
			result.FlagNamesUnresolved)
	}
}

// VALIDATES: a flag set outside the ze command surface is counted rather than
// judged, and a flag name no static scan can read is counted rather than
// dropped.
// PREVENTS: silence being read as coverage. A flag the scan never resolved is
// one no feeder judged, and only the count says so.
func TestWhatTheFlagScanCouldNotJudgeIsCounted(t *testing.T) {
	files := cleanFixture(t)
	files["internal/other/tool.go"] = "package other\n\n" +
		"func run(args []string) int {\n" +
		"\tfs := flag.NewFlagSet(\"ze-mock-server run\", flag.ContinueOnError)\n" +
		"\treturn use(fs.Bool(\"all\", false, \"every case\"), fs.Parse(args))\n" +
		"}\n\n" +
		"func named(args []string, name string) int {\n" +
		"\tfs := flag.NewFlagSet(name, flag.ContinueOnError)\n" +
		"\treturn use(fs.Parse(args))\n" +
		"}\n"
	tree := writeTree(t, files)

	result, err := Check(tree, Floor{}, leProbeRoots())
	if err != nil {
		t.Fatalf("the gate failed over the fixture: %v", err)
	}
	if result.FlagSetsOutOfScope != 1 {
		t.Errorf("the scan put %d flag sets outside the ze surface, want the ze-mock-server one", result.FlagSetsOutOfScope)
	}
	if result.FlagSetNamesUnresolved != 1 {
		t.Errorf("the scan reported %d unreadable flag-set names, want the one built from a variable",
			result.FlagSetNamesUnresolved)
	}
	if count := rulesFound(&result)[grammar.RuleFlagUndeclared]; count != 0 {
		t.Errorf("a flag set outside the ze command surface was judged: %d finding(s)", count)
	}
}

// VALIDATES: this checkout's flag-register debt is tracked, counted and
// printed, and every entry states a reason.
// PREVENTS: the debt list becoming an allowlist. An entry with no reason
// forgives a violation nobody can act on, and an entry nobody prints forgives
// it silently.
func TestTheTrackedFlagDebtIsPrintedAndReasoned(t *testing.T) {
	tree, err := lepath.Root()
	if err != nil {
		t.Fatalf("resolve the repository root: %v", err)
	}
	result, err := Check(tree, DefaultFloor, leProbeRoots())
	if err != nil {
		t.Fatalf("the gate could not read this checkout: %v", err)
	}
	if len(result.FlagDebt) == 0 {
		t.Fatal("the debt ledger is empty; this checkout still carries flag-register debt")
	}
	page := result.Text()
	for _, entry := range result.FlagDebt {
		if strings.TrimSpace(entry.Reason) == "" {
			t.Errorf("debt entry %q states no reason", entry.Entry)
		}
		if entry.Tracked < 1 {
			t.Errorf("debt entry %q forgives nothing", entry.Entry)
		}
		if !strings.Contains(page, entry.Entry) {
			t.Errorf("debt entry %q is forgiven but never printed", entry.Entry)
		}
	}
}

// VALIDATES: every `// ze point:` binding on the flag checker names a rule
// point that exists on disk.
// PREVENTS: a dangling binding. `./le ai rules report gate-map` reads only
// internal/le/hookruntime, so a binding on a gate's own checker is read by
// nothing else: without this test, a renamed or deleted point would leave the
// comment claiming an enforcement nobody can find.
func TestEveryPointBindingOnTheFlagCheckerResolves(t *testing.T) {
	tree, err := lepath.Root()
	if err != nil {
		t.Fatalf("resolve the repository root: %v", err)
	}
	source, err := os.ReadFile(filepath.Join(tree, "internal", "component", "command", "grammar", "flags.go"))
	if err != nil {
		t.Fatalf("read the flag checker: %v", err)
	}

	found := 0
	for line := range strings.SplitSeq(string(source), "\n") {
		_, ref, isBinding := strings.Cut(strings.TrimSpace(line), "// ze point:")
		if !isBinding {
			continue
		}
		ref = strings.TrimSpace(ref)
		if ref == "" {
			t.Error("a `// ze point:` line names no point")
			continue
		}
		found++
		point := filepath.Join(tree, "ai", "rules", "points", filepath.FromSlash(ref)+".md")
		if _, statErr := os.Stat(point); statErr != nil {
			t.Errorf("binding %s names no point on disk: %v", ref, statErr)
		}
	}
	if found < 4 {
		t.Errorf("the checker carries %d bindings, want one per flag rule", found)
	}
}

// TestLeFlagSetsAreOutOfTheOfflineScope pins the scope rule for a flag set named
// under the `le` root. The method calls offlineZeCommand with `le` among the
// roots, as the real scan passes it.
//
// `le perf send` parses the flags the separate perf program parsed. le takes
// keywords, so such a flag set belongs to a program le hands argv to, and
// judging it as a ze offline command reports 37 findings about a completion
// surface that does not exist. A declaration under `le` MUST bring it back into scope.
func TestLeFlagSetsAreOutOfTheOfflineScope(t *testing.T) {
	roots := []string{"bgp", "le"}
	if offlineZeCommand("le perf send", roots, nil) {
		t.Fatal("le perf send is judged as a ze offline command, want out of scope")
	}
	if !offlineZeCommand("bgp decode", roots, nil) {
		t.Fatal("bgp decode is out of scope, want a ze offline command")
	}
	declared := map[string][]string{"le demo": {"x"}}
	if !offlineZeCommand("le perf send", roots, declared) {
		t.Fatal("a declaration under le did not bring le perf send into scope")
	}
}
