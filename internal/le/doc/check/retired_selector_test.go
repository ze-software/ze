package doccheck

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	docconsistency "github.com/ze-software/ze/internal/le/doc/consistency"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

// selectorMatchesOf returns every finding for file as "old@line".
func selectorMatchesOf(report retiredSelectorReport, file string) []string {
	var found []string
	for _, match := range report.Matches {
		if match.File == file {
			found = append(found, match.Old+"@"+strconv.Itoa(match.Line))
		}
	}
	return found
}

// loadFixtureDir reads every file under dir into a map keyed by slash-separated
// path relative to dir.
func loadFixtureDir(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := make(map[string]string)
	err := filepath.WalkDir(dir, func(curr string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(dir, curr)
		if err != nil {
			return err
		}
		raw, err := os.ReadFile(curr)
		if err != nil {
			return err
		}
		files[filepath.ToSlash(rel)] = string(raw)
		return nil
	})
	if err != nil {
		t.Fatalf("loading fixture dir %s: %v", dir, err)
	}
	return files
}

func TestRetiredSelectorValueSweepRefusesEachShape(t *testing.T) {
	// VALIDATES: AC-20 -- over the fixture tree under
	// internal/le/doc/check/testdata/retired_selector/ plus every historical
	// record read directly from retiredRecords, the sweep refuses every
	// required selector shape (naming file, line, old value, and kernel) and
	// separates every covered/near-miss pair for F-1 to F-4, O-1 to O-8, and
	// line exceptions with zero unexpected findings and zero missed refusals.
	// PREVENTS: dropping a sub-rule (turning a covered occurrence into an
	// unexpected refusal) or widening a sub-rule past its near-miss (silently
	// passing a retired selector value).
	files := loadFixtureDir(t, filepath.Join("testdata", "retired_selector"))

	// F-1 records: read directly from retiredRecords so a sweep that copies
	// only a subset of paths goes red.
	var expectedSkipped []string
	for _, record := range retiredRecords {
		target := record.path
		if strings.HasSuffix(target, "/") {
			target += "nested/record.md"
		}
		files[target] = "backend nft\n"
		expectedSkipped = append(expectedSkipped, target)
	}

	root := fixtureRepository(t, files)
	report, err := sweepRetiredSelectors(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Unreadable) != 0 {
		t.Fatalf("unexpected unreadable files: %v", report.Unreadable)
	}

	want := []RetiredSelectorMatch{
		// Part A: required refused shapes.
		{File: "test/parse/sample.ci", Line: 1, Old: selectorValNFT, Replacement: retiredSelectorReplacement},
		{File: "internal/component/sample/sample.yang", Line: 2, Old: selectorValNetlink, Replacement: retiredSelectorReplacement},
		{File: "internal/component/sample/sample.yang", Line: 3, Old: selectorValTC, Replacement: retiredSelectorReplacement},
		{File: "internal/component/sample/sample.yang", Line: 4, Old: selectorValNFT, Replacement: retiredSelectorReplacement},
		{File: "docs/sample.md", Line: 1, Old: selectorValNetlink, Replacement: retiredSelectorReplacement},
		{File: "docs/sample.md", Line: 2, Old: selectorValNetlink, Replacement: retiredSelectorReplacement},
		{File: "docs/sample.md", Line: 3, Old: selectorValNetlink, Replacement: retiredSelectorReplacement},
		{File: "docs/sample.md", Line: 3, Old: selectorValNFT, Replacement: retiredSelectorReplacement},
		{File: "docs/sample.md", Line: 4, Old: selectorValNFT, Replacement: retiredSelectorReplacement},
		{File: "docs/sample.md", Line: 5, Old: selectorValNetlink, Replacement: retiredSelectorReplacement},
		{File: "docs/sample.md", Line: 6, Old: selectorValTC, Replacement: retiredSelectorReplacement},
		{File: "docs/sample.md", Line: 7, Old: selectorValNetlink, Replacement: retiredSelectorReplacement},
		{File: "docs/sample.md", Line: 8, Old: selectorValNetlink, Replacement: retiredSelectorReplacement},
		{File: "docs/sample.md", Line: 9, Old: selectorValNetlink, Replacement: retiredSelectorReplacement},
		{File: "docs/sample.md", Line: 10, Old: selectorValTC, Replacement: retiredSelectorReplacement},
		{File: "internal/sample/sample.go", Line: 2, Old: selectorValNetlink, Replacement: retiredSelectorReplacement},
		{File: "internal/sample/sample.go", Line: 3, Old: selectorValNFT, Replacement: retiredSelectorReplacement},

		// F-1 near-misses (outside verify/engine/testdata, owned rows outside section / non-spec).
		{File: "internal/le/verify/engine/outside.go", Line: 2, Old: selectorValNFT, Replacement: retiredSelectorReplacement},
		{File: "plan/release/fixes/spec-fixture.md", Line: 5, Old: selectorValNFT, Replacement: retiredSelectorReplacement},
		{File: "docs/not-a-spec.md", Line: 2, Old: selectorValNFT, Replacement: retiredSelectorReplacement},

		// F-2 near-misses.
		{File: "standards/rfc/short/rfc9999.md", Line: 1, Old: selectorValNFT, Replacement: retiredSelectorReplacement},
		{File: "deploy/kernel/runtime/live.txt", Line: 1, Old: selectorValNFT, Replacement: retiredSelectorReplacement},
		{File: "internal/le/vendorpatch/live.txt", Line: 1, Old: selectorValNFT, Replacement: retiredSelectorReplacement},

		// F-3 near-misses.
		{File: "internal/le/doc/check/retired.go", Line: 2, Old: selectorValNFT, Replacement: retiredSelectorReplacement},
		{File: "plan/release/fixes/spec-other.md", Line: 1, Old: selectorValNFT, Replacement: retiredSelectorReplacement},

		// F-4 near-misses.
		{File: "test/parse/other-proof.ci", Line: 1, Old: selectorValNFT, Replacement: retiredSelectorReplacement},
		{File: "test/plugin/other-proof.ci", Line: 1, Old: selectorValNFT, Replacement: retiredSelectorReplacement},
		{File: "internal/component/config/other_retired_test.go", Line: 2, Old: selectorValNFT, Replacement: retiredSelectorReplacement},

		// O-1 near-misses.
		{File: "internal/sample/o1_sample.go", Line: 5, Old: selectorValTC, Replacement: retiredSelectorReplacement},
		{File: "internal/sample/o1_sample.go", Line: 6, Old: selectorValNetlink, Replacement: retiredSelectorReplacement},

		// O-2 near-misses.
		{File: "docs/o2_sample.md", Line: 4, Old: selectorValNetlink, Replacement: retiredSelectorReplacement},
		{File: "docs/o2_sample.md", Line: 5, Old: selectorValNetlink, Replacement: retiredSelectorReplacement},
		{File: "docs/o2_sample.md", Line: 6, Old: selectorValNetlink, Replacement: retiredSelectorReplacement},
		{File: "docs/o2_sample.md", Line: 7, Old: selectorValNetlink, Replacement: retiredSelectorReplacement},
		{File: "docs/o2_sample.md", Line: 8, Old: selectorValNFT, Replacement: retiredSelectorReplacement},
		{File: "docs/o2_sample.md", Line: 8, Old: selectorValTC, Replacement: retiredSelectorReplacement},
		{File: "docs/o2_sample.md", Line: 9, Old: selectorValTC, Replacement: retiredSelectorReplacement},
		{File: "docs/o2_sample.md", Line: 10, Old: selectorValNetlink, Replacement: retiredSelectorReplacement},

		// O-3 near-misses.
		{File: "docs/o3_sample.md", Line: 2, Old: selectorValTC, Replacement: retiredSelectorReplacement},
		{File: "docs/o3_sample.md", Line: 3, Old: selectorValTC, Replacement: retiredSelectorReplacement},
		{File: "docs/o3_sample.md", Line: 4, Old: selectorValTC, Replacement: retiredSelectorReplacement},
		{File: "docs/o3_sample.md", Line: 5, Old: selectorValNFT, Replacement: retiredSelectorReplacement},

		// O-4 near-misses.
		{File: "internal/sample/o4_sample.yang", Line: 5, Old: selectorValTC, Replacement: retiredSelectorReplacement},
		{File: "internal/sample/o4_sample.yang", Line: 6, Old: selectorValTC, Replacement: retiredSelectorReplacement},
		{File: "internal/sample/o4_sample.yang", Line: 7, Old: selectorValTC, Replacement: retiredSelectorReplacement},
		{File: "internal/sample/o4_sample.yang", Line: 8, Old: selectorValTC, Replacement: retiredSelectorReplacement},
		{File: "docs/o4_sample.md", Line: 2, Old: selectorValTC, Replacement: retiredSelectorReplacement},

		// O-5 near-misses.
		{File: "docs/o5_sample.md", Line: 8, Old: selectorValNetlink, Replacement: retiredSelectorReplacement},
		{File: "docs/o5_sample.md", Line: 9, Old: selectorValNFT, Replacement: retiredSelectorReplacement},
		{File: "docs/o5_sample.md", Line: 10, Old: selectorValTC, Replacement: retiredSelectorReplacement},
		{File: "docs/o5_sample.md", Line: 11, Old: selectorValNetlink, Replacement: retiredSelectorReplacement},

		// O-6 near-misses.
		{File: "docs/o6_sample.md", Line: 4, Old: selectorValNetlink, Replacement: retiredSelectorReplacement},
		{File: "docs/o6_sample.md", Line: 5, Old: selectorValNetlink, Replacement: retiredSelectorReplacement},
		{File: "docs/o6_sample.md", Line: 6, Old: selectorValNetlink, Replacement: retiredSelectorReplacement},
		{File: "docs/o6_sample.md", Line: 7, Old: selectorValNetlink, Replacement: retiredSelectorReplacement},
		{File: "docs/o6_sample.md", Line: 8, Old: selectorValNetlink, Replacement: retiredSelectorReplacement},
		{File: "docs/o6_sample.md", Line: 9, Old: selectorValNetlink, Replacement: retiredSelectorReplacement},

		// O-7 near-misses.
		{File: "internal/sample/o7_sample.go", Line: 5, Old: selectorValNFT, Replacement: retiredSelectorReplacement},
		{File: "internal/sample/o7_sample.go", Line: 6, Old: selectorValTC, Replacement: retiredSelectorReplacement},

		// O-8 near-misses. Lines 1 (the command name) and 2 (a netlink group,
		// O-5) are covered.
		{File: "docs/o8_sample.md", Line: 3, Old: selectorValNetlink, Replacement: retiredSelectorReplacement},
		{File: "docs/o8_sample.md", Line: 4, Old: selectorValNetlink, Replacement: retiredSelectorReplacement},
		{File: "docs/o8_sample.md", Line: 5, Old: selectorValNFT, Replacement: retiredSelectorReplacement},
		{File: "docs/o8_sample.md", Line: 6, Old: selectorValNetlink, Replacement: retiredSelectorReplacement},

		// Line exception near-miss: undeclared line in the same file.
		{File: "internal/component/gtsm/doctor.go", Line: 5, Old: selectorValNetlink, Replacement: retiredSelectorReplacement},
	}

	// Verify every F-1 record path was skipped.
	for _, skipped := range expectedSkipped {
		if got := selectorMatchesOf(report, skipped); len(got) != 0 {
			t.Errorf("F-1 record %s was not skipped: %v", skipped, got)
		}
	}

	// Exact comparison: every expected refusal present, no unexpected refusal.
	sortMatches := func(list []RetiredSelectorMatch) {
		slices.SortFunc(list, func(a, b RetiredSelectorMatch) int {
			if a.File != b.File {
				return strings.Compare(a.File, b.File)
			}
			if a.Line != b.Line {
				return a.Line - b.Line
			}
			return strings.Compare(a.Old, b.Old)
		})
	}
	got := slices.Clone(report.Matches)
	sortMatches(got)
	sortMatches(want)

	for _, expected := range want {
		if !slices.Contains(got, expected) {
			t.Errorf("missing expected refusal %s:%d (%s -> %s)",
				expected.File, expected.Line, expected.Old, expected.Replacement)
		}
	}
	for _, actual := range got {
		if !slices.Contains(want, actual) {
			t.Errorf("unexpected refusal %s:%d (%s -> %s)",
				actual.File, actual.Line, actual.Old, actual.Replacement)
		}
	}

	// Verify rendered text names file, line, old value, and kernel for each finding.
	rendered := report.Text()
	for _, expected := range want {
		needle := expected.File + ":" + strconv.Itoa(expected.Line) +
			": retired selector value " + expected.Old + " (use " + retiredSelectorReplacement + ")\n"
		if !strings.Contains(rendered, needle) {
			t.Errorf("report.Text() lacks %q", needle)
		}
	}
}

func TestRetiredSelectorGateAnswersOneOnAFindingAndZeroOnACleanTree(t *testing.T) {
	// VALIDATES: AC-20. `le doc check retired-selector-values` answers 1 when
	// an ordinary file names a retired selector value, naming that file, and
	// answers 0 on a tree that names only kernel.
	// PREVENTS: a gate that reports an occurrence and still passes, or one that
	// refuses a tree with nothing to report.
	dirty := fixtureRepository(t, map[string]string{
		"docs/live.md": "backend nft\n",
	})
	answer, code := runRetiredSelectorCheck(dirty)
	if code != 1 {
		t.Fatalf("runRetiredSelectorCheck on a retired value exited %d, want 1 (answer=%v)", code, answer)
	}
	report, ok := answer.(retiredSelectorReport)
	if !ok {
		t.Fatalf("the gate answered %T, want retiredSelectorReport", answer)
	}
	if got := selectorMatchesOf(report, "docs/live.md"); len(got) == 0 {
		t.Errorf("docs/live.md is not listed; the report holds %v", report.Matches)
	}

	clean := fixtureRepository(t, map[string]string{
		"docs/live.md": "backend kernel\n",
	})
	if _, code := runRetiredSelectorCheck(clean); code != 0 {
		t.Errorf("runRetiredSelectorCheck on a clean tree exited %d, want 0", code)
	}
}

func TestRetiredSelectorGateAnswersTwoOutsideAGitCheckout(t *testing.T) {
	// VALIDATES: AC-20. `le doc check retired-selector-values` answers 2 with
	// an errorReport naming the failed listing when git cannot list the
	// tracked files of root, here a directory that is not a git checkout.
	// PREVENTS: a gate that reads a failed listing as an empty tree and
	// answers 0, or reports the failure under the verdict of a finding.
	root := t.TempDir()
	// Stop git's discovery at root, so a temporary directory inside some
	// checkout is still not read as part of it.
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(root))
	answer, code := runRetiredSelectorCheck(root)
	if code != 2 {
		t.Fatalf("runRetiredSelectorCheck outside a git checkout exited %d, want 2 (answer=%v)", code, answer)
	}
	report, ok := answer.(errorReport)
	if !ok {
		t.Fatalf("the gate answered %T, want errorReport", answer)
	}
	if !strings.Contains(report.Error, "listing tracked citation population") {
		t.Errorf("the error does not name the failed listing: %q", report.Error)
	}
}

func TestRetiredSelectorValueSweepPassesTheTree(t *testing.T) {
	// VALIDATES: AC-20 -- every whole-word occurrence of netlink, nft or tc in
	// the tracked repository checkout is covered by a declared class or line
	// exception. Expected RED until the N-1 rename converts all remaining
	// repository users, and GREEN once N-1 lands.
	// PREVENTS: a retired selector value surviving in any tracked file.
	root, err := lepath.Root()
	if err != nil {
		t.Fatal(err)
	}
	report, err := sweepRetiredSelectors(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Unreadable) != 0 {
		t.Fatalf("sweep had unreadable files:\n%s", report.Text())
	}
	if len(report.Matches) != 0 {
		t.Fatalf("found %d retired selector value occurrence(s):\n%s", len(report.Matches), report.Text())
	}
}

// TestRetiredSelectorDecisionCopiesCoverOnlyTheBinding exercises AC-20 over
// tracked copies of the published N-1 decision. The copy is source evidence;
// every word in the spec's own explanation remains subject to the sweep.
func TestRetiredSelectorDecisionCopiesCoverOnlyTheBinding(t *testing.T) {
	root, err := lepath.Root()
	if err != nil {
		t.Fatal(err)
	}
	page, err := os.ReadFile(filepath.Join(root, selectorCoreDesignFile))
	if err != nil {
		t.Fatal(err)
	}
	var decision string
	for _, row := range docconsistency.ParseDecisions(string(page)).Rows {
		if strings.Contains(row.Decision, "should tc and netfilter be renamed to kernel?") {
			decision = row.Decision
			break
		}
	}
	if decision == "" {
		t.Fatal("the N-1 decision must be recorded")
	}
	if selectorDecisionCopies.why == "" {
		t.Fatal("the N-1 exception must give a reason")
	}

	const spec = "plan/release/fixes/spec-network-services-1-iface-dataplane-defects.md"
	const unknown = "plan/release/fixes/spec-not-declared-for-this-decision.md"
	const header = "| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |"
	const divider = "|---|---|---|---|---|---|"
	const section = "Design decisions"
	binding := func(document, heading, statement, explanation string) string {
		return "| " + document + " | " + heading + " | decision: `scope | source` | \"" + statement + "\" | agrees | " + explanation + " |"
	}
	published := binding(selectorCoreDesignFile, section, decision, "uses the kernel plane")
	words := []string{"netlink", "nft", "tc", "tc"}
	cases := []struct {
		line string
		want []string
	}{
		{"## Design documents", nil},
		{header, nil},
		{divider, nil},
		{published, nil},
		{binding("`"+selectorCoreDesignFile+"`", section, decision, "set firewall backend nft"), []string{"nft"}},
		{binding(selectorCoreDesignFile, section, decision, decision), words},
		{binding(selectorCoreDesignFile, section, decision+" amended", "kernel"), words},
		{binding("docs/architecture/another.md", section, decision, "kernel"), words},
		{binding(selectorCoreDesignFile, "Overview", decision, "kernel"), words},
		{"", nil},
		{header, nil},
		{published, words}, // A binding in place of the delimiter cannot open the table.
		{published, words},
		{"", nil},
		{header, nil},
		{"|---|---|text|---|---|---|", nil},
		{published, words},
		{"", nil},
		{header, nil},
		{"|---|---|---|---|---|", nil},
		{published, words},
		{"", nil},
		{"    " + header, nil},
		{"    " + divider, nil},
		{"    " + published, words},
		{"", nil},
		{"\t" + header, nil},
		{divider, nil},
		{published, words},
		{"", nil},
		{header, nil},
		{" \t" + divider, nil},
		{published, words},
		{"", nil},
		{header, nil},
		{divider, nil},
		{"\t" + published, words},
		{"", nil},
		{header, nil},
		{divider, nil},
		{"    " + published, words},
		{"", nil},
		{"   " + header, nil},
		{" |:---|---:|:---:|---|---|---|", nil},
		{"  " + published, nil},
		{"```markdown", nil},
		{header, nil},
		{divider, nil},
		{published, words},
		{"```", nil},
		{"## Acceptance Criteria", nil},
		{header, nil},
		{divider, nil},
		{published, words},
		{"firewall { backend nft; }", []string{"nft"}},
		{"`monitor system netlink` and an interface backend netlink", []string{"netlink"}},
	}
	var lines, want []string
	for i, tc := range cases {
		lines = append(lines, tc.line)
		for _, word := range tc.want {
			want = append(want, word+"@"+strconv.Itoa(i+1))
		}
	}
	short := strings.Join([]string{"## Design documents", header, divider, published}, "\n")
	fixture := fixtureRepository(t, map[string]string{
		selectorCoreDesignFile:   string(page),
		spec:                     strings.Join(lines, "\n"),
		selectorFibDummySpecFile: short,
		unknown:                  short,
	})
	report, err := sweepRetiredSelectors(fixture)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Unreadable) != 0 {
		t.Fatalf("sweep found unreadable files: %v", report.Unreadable)
	}
	if got := selectorMatchesOf(report, spec); !slices.Equal(got, want) {
		t.Errorf("reviewed spec: findings %v, want %v", got, want)
	}
	if got := selectorMatchesOf(report, selectorFibDummySpecFile); len(got) != 0 {
		t.Errorf("previously declared spec: unexpected findings %v", got)
	}
	if got := selectorMatchesOf(report, unknown); !slices.Equal(got, []string{"netlink@4", "nft@4", "tc@4", "tc@4"}) {
		t.Errorf("undeclared spec must report all four words on line 4, got %v", got)
	}
}

// Every new literal must leave a second occurrence of its own value visible,
// including when both occurrences are in a Go comment or Markdown sentence.
func TestRetiredSelectorLiteralDoesNotAuthorizeTheRestOfItsLine(t *testing.T) {
	check := func(file, word, fragment string) {
		t.Helper()
		config := "backend " + word
		line := "/* " + config + " */ " + fragment + " // " + config
		first := strings.Index(line, word)
		last := strings.LastIndex(line, word)
		for _, start := range []int{first, last} {
			if retiredSelectorExempt(file, word, line, start, start+len(word)) {
				t.Errorf("%s exempts %q outside the reviewed literal %q", file, word, fragment)
			}
		}
		inside := strings.Index(strings.ToLower(fragment), word)
		if inside < 0 {
			t.Fatalf("%s: %q is missing from its literal %q", file, word, fragment)
		}
		inside += strings.Index(line, fragment)
		if !retiredSelectorExempt(file, word, line, inside, inside+len(word)) {
			t.Errorf("%s: the literal %q must cover its own %q", file, fragment, word)
		}
		var findings []RetiredSelectorMatch
		scanRetiredSelectorFile(file, []byte(line), "", &findings)
		if len(findings) != 2 {
			t.Errorf("%s: expected both outside %q uses and no finding inside %q, got %v", file, word, fragment, findings)
			return
		}
		for _, finding := range findings {
			if finding.Old != word {
				t.Errorf("%s: the outside occurrence was %q, want %q", file, finding.Old, word)
			}
		}
	}

	// These examples are independent of the declarations. Moving either one
	// back into the whole-line table must fail even if its literal disappears.
	check("website/changes/fragments/dropped-error-4-system-plugins.md", "tc",
		"- flow-export interfaces where tc sampling was never installed")
	check("internal/plugins/flowexport/register_doctor_codes.go", "tc",
		`Title:       "flow-export tc packet-sampling filter teardown failed",`)
	for _, literal := range &retiredSelectorLiterals {
		for _, fragment := range literal.lines {
			check(literal.file, literal.old, fragment)
		}
	}
}

func TestRetiredSelectorEveryExceptionDeclaresItsLines(t *testing.T) {
	// VALIDATES: every row of retiredSelectorExceptions declares at least one
	// non-blank line and a known retired selector value.
	// PREVENTS: a blank line exception that would silence an entire file.
	for _, exception := range slices.Concat(retiredSelectorLiterals[:], retiredSelectorExceptions[:]) {
		if _, ok := matchRetiredSelectorValue(exception.old); !ok {
			t.Errorf("exception %s declares unknown old value %q", exception.file, exception.old)
		}
		if len(exception.lines) == 0 {
			t.Errorf("exception %s %q declares no line", exception.file, exception.old)
		}
		for _, line := range exception.lines {
			if strings.TrimSpace(line) == "" {
				t.Errorf("exception %s %q declares a blank line, which covers the whole file", exception.file, exception.old)
			}
		}
	}
}
