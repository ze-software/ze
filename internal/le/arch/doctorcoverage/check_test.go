// VALIDATES: the check form of le arch doctor-coverage (AC-4, AC-12, and
// AC-10 of spec-rea-practices-2-error-inventory for doctor findings): a
// problem site on a changed line with no doctor code is refused, naming its
// file and line and the cover; a covered site on a changed line passes; a
// marker comment is no cover; a site on an unchanged line is never refused;
// and the covered codes are read from the tree's doctor check declarations,
// holding every code the linked registries declare (A-2).
// PREVENTS: a new Warn or Error line landing with no doctor check that
// answers for it, and a gate that refuses the sites the tree already holds.
package archdoctorcoverage

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	// The product composition root links every registry the
	// SourceHoldsEveryRegisteredCode comparison reads. Only this test links
	// it: the gate itself reads the source.
	_ "github.com/ze-software/ze/internal/component/plugin/all"

	"github.com/ze-software/ze/internal/component/gnmi"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/le/commit/changecheck"
	lepath "github.com/ze-software/ze/internal/le/le/path"
	repochanged "github.com/ze-software/ze/internal/le/repo/changed"
)

// writeTreeFile writes one file under a temporary tree.
func writeTreeFile(t *testing.T, tree, rel, text string) {
	t.Helper()
	full := filepath.Join(tree, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// changedAt is a change set that changed exactly the lines of the given sites.
func changedAt(sites ...Site) repochanged.ChangedLines {
	changed := repochanged.ChangedLines{}
	for i := range sites {
		site := &sites[i]
		changed[site.File] = append(changed[site.File], repochanged.LineSpan{From: site.Line, To: site.EndLine})
	}
	return changed
}

// TestDoctorCoverageRefusesAddedUncoveredSite is AC-4's check form: a Warn
// line in internal/plugins with no doctor code, on a changed line, is refused
// with its file and line, and the refusal prints the cover. The same line
// left unchanged is not refused.
func TestDoctorCoverageRefusesAddedUncoveredSite(t *testing.T) {
	inventory := scanFixture(t)
	uncovered := siteWith(t, inventory.Sites, "fixture: no code")
	untouched := siteWith(t, inventory.Sites, "fixture: dynamic code")

	report := checkLines(inventory.Sites, changedAt(uncovered))
	if report.exitCode() != 1 {
		t.Fatalf("exit %d, want 1: %+v", report.exitCode(), report)
	}
	if len(report.Findings) != 1 {
		t.Fatalf("findings %d, want 1: %+v", len(report.Findings), report.Findings)
	}
	if report.Findings[0].Message != uncovered.Message {
		t.Errorf("refused %q, want %q", report.Findings[0].Message, uncovered.Message)
	}
	text := report.Text()
	where := fixtureSites + ":" + strconv.Itoa(uncovered.Line)
	for _, want := range []string{where, "no code", `"code"`, "report.RaiseError", "./le arch doctor-coverage report"} {
		if !strings.Contains(text, want) {
			t.Errorf("refusal does not name %q:\n%s", want, text)
		}
	}
	// The cover sits on lines of its own, after the label.
	if !strings.Contains(text, "\nFix:") {
		t.Errorf("refusal has no fix line:\n%s", text)
	}
	for _, finding := range report.Findings {
		if finding.Message == untouched.Message {
			t.Errorf("a site on an unchanged line was refused: %+v", finding)
		}
	}

	// Each refusable status is refused on a changed line.
	for _, message := range []string{"fixture: dynamic code", "fixture: orphan code", "fixture: raise uncovered", "fixture: package logger"} {
		site := siteWith(t, inventory.Sites, message)
		refused := checkLines(inventory.Sites, changedAt(site))
		if len(refused.Findings) != 1 {
			t.Errorf("%q (%s) on a changed line: %d findings, want 1", message, site.Status, len(refused.Findings))
		}
	}
}

// findingAnchor is the findings fixture line a commit side adds a function
// after.
const findingAnchor = "// None answers the zero value beside false: no finding, so no site.\n"

// findingsSide reads the findings fixture tree from disk, with added inserted
// before the anchor in findingFile when added is not empty.
func findingsSide(t *testing.T, added string) changecheck.Side {
	t.Helper()
	return func(read string) (string, bool, error) {
		content, err := os.ReadFile(filepath.Join(findingsTree, filepath.FromSlash(read)))
		if err != nil {
			return "", false, err
		}
		text := string(content)
		if read == findingFile && added != "" {
			if !strings.Contains(text, findingAnchor) {
				t.Fatalf("fixture %s holds no %q", read, findingAnchor)
			}
			text = strings.Replace(text, findingAnchor, added+findingAnchor, 1)
		}
		return text, true, nil
	}
}

// TestDoctorCoverageCheckRefusesAddedFindingWithoutFix is AC-10's check form:
// a commit adding a diagnostic.Diagnostic literal with no Fix is refused,
// naming its file and line and the fix; one adding a literal with its Fix is
// admitted; and the findings with no Fix the parent already held are never
// refused. The changed-lines form refuses a finding with no Fix only on a
// changed line.
func TestDoctorCoverageCheckRefusesAddedFindingWithoutFix(t *testing.T) {
	content, err := os.ReadFile(filepath.Join(findingsTree, filepath.FromSlash(findingFile)))
	if err != nil {
		t.Fatal(err)
	}
	before, _, found := strings.Cut(string(content), findingAnchor)
	if !found {
		t.Fatalf("fixture %s holds no %q", findingFile, findingAnchor)
	}
	// The added function's literal opens on its second line.
	line := strings.Count(before, "\n") + 2
	added := "func Added() diagnostic.Diagnostic {\n" +
		"\treturn diagnostic.Diagnostic{Code: \"doctor-finding-added\", Message: \"finding: added without fix\"}\n" +
		"}\n\n"
	change := changecheck.Change{
		Root:   findingsTree,
		Paths:  []string{findingFile},
		Before: findingsSide(t, ""),
		After:  findingsSide(t, added),
	}
	text, err := judgeChangeAt(change, 0, 1)
	if err != nil {
		t.Fatalf("judgeChangeAt: %v", err)
	}
	where := findingFile + ":" + strconv.Itoa(line)
	for _, want := range []string{where, "finding: added without fix", "set Fix to the command or config statement that clears the finding", "\nFix:", "./le arch doctor-coverage report"} {
		if !strings.Contains(text, want) {
			t.Errorf("refusal does not name %q:\n%s", want, text)
		}
	}
	for _, held := range []string{"finding: no fix", "finding: fix empty"} {
		if strings.Contains(text, held) {
			t.Errorf("refusal names %q, a finding the parent already held:\n%s", held, text)
		}
	}

	withFix := "func Added() diagnostic.Diagnostic {\n" +
		"\treturn diagnostic.Diagnostic{Message: \"finding: added with fix\", Fix: \"ze start\"}\n" +
		"}\n\n"
	change.After = findingsSide(t, withFix)
	text, err = judgeChangeAt(change, 0, 1)
	if err != nil {
		t.Fatalf("judgeChangeAt: %v", err)
	}
	if text != "" {
		t.Errorf("a commit adding a finding with its Fix was refused:\n%s", text)
	}

	inventory, err := Scan(findingsTree, 0, subsystemIn(findingsTree))
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	missing := siteWith(t, inventory.Sites, "finding: no fix")
	fixed := siteWith(t, inventory.Sites, "finding: fix set")
	if report := checkLines(inventory.Sites, changedAt(fixed)); report.exitCode() != 0 {
		t.Errorf("a finding with its Fix on a changed line was refused: %+v", report.Findings)
	}
	report := checkLines(inventory.Sites, changedAt(missing))
	if len(report.Findings) != 1 {
		t.Fatalf("a finding with no Fix on a changed line: %d findings, want 1: %+v", len(report.Findings), report.Findings)
	}
	if !strings.Contains(report.Text(), findingFile+":"+strconv.Itoa(missing.Line)) {
		t.Errorf("refusal does not name the finding's file and line:\n%s", report.Text())
	}
}

// TestDoctorCoverageAcceptsCoveredSite proves a site whose code a registered
// check declares passes on a changed line, and a health row (which carries no
// code field) is not refused by the check.
func TestDoctorCoverageAcceptsCoveredSite(t *testing.T) {
	inventory := scanFixture(t)
	var accepted []Site
	for _, site := range inventory.Sites {
		if site.Status == StatusCovered {
			accepted = append(accepted, site)
		}
	}
	if len(accepted) < 6 {
		t.Fatalf("covered sites %d, want at least 6", len(accepted))
	}
	accepted = append(accepted, siteWith(t, inventory.Sites, "fixture-row"))
	report := checkLines(inventory.Sites, changedAt(accepted...))
	if report.exitCode() != 0 {
		t.Fatalf("exit %d, want 0: %+v", report.exitCode(), report.Findings)
	}
	if report.Judged != len(accepted) {
		t.Errorf("judged %d, want %d", report.Judged, len(accepted))
	}
	if !strings.Contains(report.Text(), "doctor-coverage: OK") {
		t.Errorf("clean check text:\n%s", report.Text())
	}
}

// TestDoctorCoverageRefusesMarkedSite is AC-12: a Warn or Error line whose
// comment claims a transient or exempt class is refused like any line with no
// doctor code. No marker is accepted.
func TestDoctorCoverageRefusesMarkedSite(t *testing.T) {
	inventory := scanFixture(t)
	transient := siteWith(t, inventory.Sites, "fixture: marked transient")
	exempt := siteWith(t, inventory.Sites, "fixture: marked exempt")
	report := checkLines(inventory.Sites, repochanged.ChangedLines{fixtureMarked: {{From: 1, To: 1000}}})
	if len(report.Findings) != 2 {
		t.Fatalf("findings %d, want 2: %+v", len(report.Findings), report.Findings)
	}
	for _, site := range []Site{transient, exempt} {
		if !slices.ContainsFunc(report.Findings, func(finding Site) bool { return finding.Line == site.Line }) {
			t.Errorf("marked site %s:%d was not refused", site.File, site.Line)
		}
	}
}

// fixtureCoveredSet reads the covered set the fixture tree's doctor check
// declarations give.
func fixtureCoveredSet(t *testing.T) Covered {
	t.Helper()
	index, err := indexTree(fixtureTree, nil)
	if err != nil {
		t.Fatalf("indexTree: %v", err)
	}
	return index.coveredCodes()
}

// TestDoctorCoverageReadsCodesFromSource is A-2's validation over the source:
// the covered set holds every code a doctor check declaration in the tree
// lists, each named by its check, in every declaration shape. The fixture has
// no composition root, so the check of internal/component/unlinked covers
// its code with no package importing it. A code given through a function
// parameter is not read, and a code no declaration lists is absent.
func TestDoctorCoverageReadsCodesFromSource(t *testing.T) {
	covered := fixtureCoveredSet(t)
	want := Covered{
		// diagnostic.DoctorCheck, its code another package's exported constant.
		"doctor-fixture-covered": {"fixture-check"},
		// registry.DoctorCheckDef in a Registration, an in-package constant.
		"doctor-fixture-plugin": {"fixture-plugin-check"},
		// rpc.DoctorCheckDecl, a literal code.
		"doctor-fixture-sdk": {"fixture-sdk-check"},
		// An elided element of a []diagnostic.DoctorCheck literal.
		"doctor-fixture-slice": {"fixture-slice-check"},
		// A code list held in another package's exported variable.
		"doctor-fixture-list": {"fixture-list-check"},
		// A kernelcap.Capability: its check is kernel-capability-<Subsystem>.
		"doctor-fixture-absent":  {"kernel-capability-fixture"},
		"doctor-fixture-unknown": {"kernel-capability-fixture"},
		// kernelcap.MustRegister adds the forced code to every capability check.
		"doctor-kernel-capability-forced": {"kernel-capability-fixture"},
		// A check setting DeclaresEventCodes to true declares its own code
		// and every diagnostic.EventCode the tree registers; one whose flag
		// is a call declares only its own.
		"doctor-fixture-events":        {"fixture-events-check"},
		"doctor-fixture-event":         {"fixture-events-check"},
		"doctor-fixture-flag-computed": {"fixture-flag-computed-check"},
	}
	if !maps.EqualFunc(covered, want, slices.Equal[[]string]) {
		t.Errorf("covered set\n got %v\nwant %v", covered, want)
	}
	if _, declared := covered["doctor-fixture-orphan"]; declared {
		t.Error("a code no doctor check declares is in the covered set")
	}
}

// TestDoctorCoverageSourceHoldsEveryRegisteredCode holds the source read to
// the registries the product links: over the real checkout, every code a
// registered in-tree or plugin doctor check declares is in the covered set
// the source gives, so checkDeclarations misses no declaration shape. The
// source set also holds the gnmi-tls-material check, which registers from
// internal/component/gnmi, a package the product composition root does not
// import, so no linked registry could hold it.
func TestDoctorCoverageSourceHoldsEveryRegisteredCode(t *testing.T) {
	root, err := lepath.Root()
	if err != nil {
		t.Fatalf("checkout root: %v", err)
	}
	index, err := indexTree(root, nil)
	if err != nil {
		t.Fatalf("indexTree: %v", err)
	}
	covered := index.coveredCodes()
	plugins := registry.PluginDoctorChecks()
	if len(plugins) == 0 {
		t.Fatal("the linked product declared no plugin doctor check, so the comparison judged nothing")
	}
	for _, check := range plugins {
		for _, code := range check.Codes {
			if len(covered[code]) == 0 {
				t.Errorf("plugin %s check %s declares %s; the source covered set does not hold it", check.PluginName, check.Name, code)
			}
		}
	}
	inTree := diagnostic.DoctorChecks()
	if len(inTree) == 0 {
		t.Fatal("the linked product registered no in-tree doctor check, so the comparison judged nothing")
	}
	for _, check := range inTree {
		for _, code := range check.Codes {
			if len(covered[code]) == 0 {
				t.Errorf("in-tree check %s declares %s; the source covered set does not hold it", check.Name, code)
			}
		}
	}
	// The event-code registration (AC-2 of spec-doctor-coverage-12): every
	// code an owner registered is covered under each linked check that
	// declares the event codes. The in-tree loop above already judged those
	// checks' Codes, which the registry lists with the event codes added; this
	// names the registration itself, so an empty one cannot pass unnoticed.
	events := diagnostic.EventCodes()
	if len(events) == 0 {
		t.Fatal("the linked product registered no event code, so the event-code comparison judged nothing")
	}
	declarers := 0
	for _, check := range inTree {
		if !check.DeclaresEventCodes {
			continue
		}
		declarers++
		for _, code := range events {
			if !slices.Contains(covered[code], check.Name) {
				t.Errorf("event code %s is declared by %s; the source covered set holds it under %v", code, check.Name, covered[code])
			}
		}
	}
	if declarers == 0 {
		t.Error("no linked in-tree check declares the event codes, so no registered event code is reported by doctor")
	}
	if !slices.Contains(covered[gnmi.CodeDoctorGNMITLSMaterial], "gnmi-tls-material") {
		t.Errorf("%s is covered by %v, want the gnmi-tls-material check", gnmi.CodeDoctorGNMITLSMaterial, covered[gnmi.CodeDoctorGNMITLSMaterial])
	}
	if err := checkCodesFloor(covered, coveredCodesFloor); err != nil {
		t.Error(err)
	}
	t.Logf("A-2: %d plugin doctor checks, %d in-tree doctor checks linked; %d covered codes in the source", len(plugins), len(inTree), len(covered))
}

// TestDoctorCoverageThinCoveredSetRefused proves a covered set below the
// floor is an error, so a declaration type the scan no longer reads cannot answer
// every site as uncovered or, worse, as judged.
func TestDoctorCoverageThinCoveredSetRefused(t *testing.T) {
	covered := fixtureCoveredSet(t)
	if err := checkCodesFloor(covered, len(covered)+1); err == nil {
		t.Fatalf("a covered set of %d codes passed a floor of %d", len(covered), len(covered)+1)
	}
	_, err := Scan(fixtureTree, len(covered)+1, subsystemIn(fixtureTree))
	if err == nil {
		t.Fatal("a scan whose tree declares fewer codes than the floor answered no error")
	}
	if !strings.Contains(err.Error(), ErrThinCoveredSet.Error()) {
		t.Errorf("thin scan error %q does not name the thin covered set", err)
	}
}

// TestBGPEngineSitesCovered holds every BGP engine log, report and doctor
// finding to the same source scan used by le arch doctor-coverage report.
// BGP plugins have a separate inventory and acceptance test.
func TestBGPEngineSitesCovered(t *testing.T) {
	root, err := lepath.Root()
	if err != nil {
		t.Fatal(err)
	}
	inventory, err := Scan(root, coveredCodesFloor, noSubsystem)
	if err != nil {
		t.Fatal(err)
	}
	const engine = "internal/component/bgp/"
	var sites []Site
	for i := range inventory.Sites {
		site := &inventory.Sites[i]
		if strings.HasPrefix(site.File, engine) && !strings.HasPrefix(site.File, engine+"plugins/") {
			sites = append(sites, *site)
		}
	}
	t.Run("log-classes", func(t *testing.T) { checkBGPLogClasses(t, sites) })
	t.Run("requested-output", func(t *testing.T) { checkBGPRequestedOutput(t, root) })
	t.Run("all-sites", func(t *testing.T) {
		// Failed startup of the BGP plugin is the one first-release exception.
		// Match the operation, message and file. Another failure from the same
		// plugin still needs a doctor code.
		var exceptions, healthRows int
		for i := range sites {
			site := &sites[i]
			if site.Kind == KindHealthRow {
				healthRows++
				if site.Message != "bgp" || site.Package != engine+"reactor" {
					t.Errorf("%s:%d: unexpected BGP health row %q", site.File, site.Line, site.Message)
				}
				continue
			}
			if site.Status.Covered() {
				continue
			}
			if site.File == engine+"plugin/register.go" && site.Kind == KindLogError &&
				site.Message == "bgp plugin failed" && site.Status == StatusNoCode {
				exceptions++
				continue
			}
			t.Errorf("%s:%d: %s %q is %s (code %q)", site.File, site.Line, site.Call, site.Message, site.Status, site.CodeExpr)
		}
		if exceptions > 1 {
			t.Errorf("found %d uncoded BGP plugin startup sites, only one is excepted", exceptions)
		}
		if healthRows != 1 {
			t.Errorf("found %d BGP health rows, want the reactor's bgp row", healthRows)
		}
	})
}
