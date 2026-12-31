package doccheck

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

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
	// record read directly from retiredRecords, the sweep refuses every line
	// that names a data plane by a retired value (naming file, line, old value,
	// and kernel), and passes every line where the word names a Linux mechanism,
	// a program, a path, a DNS flag or a YANG prefix.
	// PREVENTS: a shape of namesDataPlane that is lost (a refusal is missing) or
	// that is too wide (an unexpected refusal).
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

		// Go text, beside identifiers with the same spelling.
		{File: "internal/sample/o1_sample.go", Line: 5, Old: selectorValTC, Replacement: retiredSelectorReplacement},
		{File: "internal/sample/o1_sample.go", Line: 6, Old: selectorValNetlink, Replacement: retiredSelectorReplacement},

		// A choice and an only-form, beside paths and names of files.
		{File: "docs/o2_sample.md", Line: 4, Old: selectorValNetlink, Replacement: retiredSelectorReplacement},
		{File: "docs/o2_sample.md", Line: 6, Old: selectorValNetlink, Replacement: retiredSelectorReplacement},
		{File: "docs/o2_sample.md", Line: 7, Old: selectorValNetlink, Replacement: retiredSelectorReplacement},
		{File: "docs/o2_sample.md", Line: 8, Old: selectorValNFT, Replacement: retiredSelectorReplacement},
		{File: "docs/o2_sample.md", Line: 8, Old: selectorValTC, Replacement: retiredSelectorReplacement},
		{File: "docs/o2_sample.md", Line: 9, Old: selectorValTC, Replacement: retiredSelectorReplacement},
		{File: "docs/o2_sample.md", Line: 10, Old: selectorValNetlink, Replacement: retiredSelectorReplacement},

		// Capitals, beside the DNS flag TC.
		{File: "docs/o3_sample.md", Line: 2, Old: selectorValTC, Replacement: retiredSelectorReplacement},
		{File: "docs/o3_sample.md", Line: 3, Old: selectorValTC, Replacement: retiredSelectorReplacement},
		{File: "docs/o3_sample.md", Line: 4, Old: selectorValTC, Replacement: retiredSelectorReplacement},
		{File: "docs/o3_sample.md", Line: 5, Old: selectorValNFT, Replacement: retiredSelectorReplacement},

		// A YANG value beside the module prefix tc.
		{File: "internal/sample/o4_sample.yang", Line: 7, Old: selectorValTC, Replacement: retiredSelectorReplacement},
		{File: "internal/sample/o4_sample.yang", Line: 8, Old: selectorValTC, Replacement: retiredSelectorReplacement},

		// A backend and a data plane, beside Linux mechanisms.
		{File: "docs/o5_sample.md", Line: 8, Old: selectorValNetlink, Replacement: retiredSelectorReplacement},
		{File: "docs/o5_sample.md", Line: 9, Old: selectorValNFT, Replacement: retiredSelectorReplacement},
		{File: "docs/o5_sample.md", Line: 10, Old: selectorValTC, Replacement: retiredSelectorReplacement},

		// A choice and a backend after "via" and "through", beside Linux netlink.
		{File: "docs/o6_sample.md", Line: 4, Old: selectorValNetlink, Replacement: retiredSelectorReplacement},
		{File: "docs/o6_sample.md", Line: 5, Old: selectorValNetlink, Replacement: retiredSelectorReplacement},
		{File: "docs/o6_sample.md", Line: 7, Old: selectorValNetlink, Replacement: retiredSelectorReplacement},
		{File: "docs/o6_sample.md", Line: 8, Old: selectorValNetlink, Replacement: retiredSelectorReplacement},
		{File: "docs/o6_sample.md", Line: 9, Old: selectorValNetlink, Replacement: retiredSelectorReplacement},

		// Other phrasings of the same roles. Lines 8 to 11 and 21 to
		// 27 name mechanisms, and line 20 has a legal use before the refused one.
		{File: "docs/phrasing_sample.md", Line: 1, Old: selectorValNetlink, Replacement: retiredSelectorReplacement},
		{File: "docs/phrasing_sample.md", Line: 2, Old: selectorValNFT, Replacement: retiredSelectorReplacement},
		{File: "docs/phrasing_sample.md", Line: 3, Old: selectorValNFT, Replacement: retiredSelectorReplacement},
		{File: "docs/phrasing_sample.md", Line: 4, Old: selectorValTC, Replacement: retiredSelectorReplacement},
		{File: "docs/phrasing_sample.md", Line: 5, Old: selectorValNFT, Replacement: retiredSelectorReplacement},
		{File: "docs/phrasing_sample.md", Line: 6, Old: selectorValTC, Replacement: retiredSelectorReplacement},
		{File: "docs/phrasing_sample.md", Line: 7, Old: selectorValNetlink, Replacement: retiredSelectorReplacement},
		{File: "docs/phrasing_sample.md", Line: 12, Old: selectorValNetlink, Replacement: retiredSelectorReplacement},
		{File: "docs/phrasing_sample.md", Line: 13, Old: selectorValNFT, Replacement: retiredSelectorReplacement},
		{File: "docs/phrasing_sample.md", Line: 14, Old: selectorValNFT, Replacement: retiredSelectorReplacement},
		{File: "docs/phrasing_sample.md", Line: 15, Old: selectorValNetlink, Replacement: retiredSelectorReplacement},
		{File: "docs/phrasing_sample.md", Line: 16, Old: selectorValNFT, Replacement: retiredSelectorReplacement},
		{File: "docs/phrasing_sample.md", Line: 17, Old: selectorValTC, Replacement: retiredSelectorReplacement},
		{File: "docs/phrasing_sample.md", Line: 18, Old: selectorValNFT, Replacement: retiredSelectorReplacement},
		{File: "docs/phrasing_sample.md", Line: 19, Old: selectorValNetlink, Replacement: retiredSelectorReplacement},
		{File: "docs/phrasing_sample.md", Line: 20, Old: selectorValNetlink, Replacement: retiredSelectorReplacement},
		{File: "docs/phrasing_sample.md", Line: 28, Old: selectorValNFT, Replacement: retiredSelectorReplacement},
		{File: "docs/phrasing_sample.md", Line: 29, Old: selectorValNetlink, Replacement: retiredSelectorReplacement},
		{File: "docs/phrasing_sample.md", Line: 30, Old: selectorValNFT, Replacement: retiredSelectorReplacement},
		{File: "docs/phrasing_sample.md", Line: 31, Old: selectorValNetlink, Replacement: retiredSelectorReplacement},

		// A registration, beside the arguments of a program.
		{File: "internal/sample/o7_sample.go", Line: 5, Old: selectorValNFT, Replacement: retiredSelectorReplacement},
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
	// VALIDATES: AC-20 -- no tracked file of the repository names a data plane
	// by netlink, nft or tc.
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
