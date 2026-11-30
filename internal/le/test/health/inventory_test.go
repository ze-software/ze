// Design: docs/architecture/testing/test-health.md -- the counting boundary of the inventory
// Related: inventory.go -- the rule these pin
package testhealth

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// inventoryFixture is a tree holding one file of every kind the inventory
// selects or leaves out, each with what it declares.
var inventoryFixture = map[string]string{
	"internal/a/a_test.go":          "package a\n\nfunc TestOne(t *testing.T) {}\nfunc TestTwo(t *testing.T) {}\nfunc FuzzParse(f *testing.F) {}\n",
	"cmd/b/b_test.go":               "package b\n\nfunc TestThree(t *testing.T) {}\nfunc BenchmarkRun(b *testing.B) {}\n\tfunc TestIndented(t *testing.T) {}\n",
	"pkg/c/c_test.go":               "package c\n\nfunc Testlower(t *testing.T) {}\nfunc helper() {}\n",
	"test/d/d_test.go":              "package d\n\nfunc Test_Four(t *testing.T) {}\n",
	"internal/a/a.go":               "package a\n\nfunc TestNotInATestFile() {}\n",
	"internal/a/testdata/x_test.go": "package x\n\nfunc TestFixture(t *testing.T) {}\n",
	"vendor/v/v_test.go":            "package v\n\nfunc TestVendored(t *testing.T) {}\n",
	"internal/vendor/w/w_test.go":   "package w\n\nfunc TestNestedVendor(t *testing.T) {}\n",
	"tools/e/e_test.go":             "package e\n\nfunc TestOutsideTheRoots(t *testing.T) {}\n",
	"internalx/f_test.go":           "package f\n\nfunc TestPrefixOnly(t *testing.T) {}\n",
	"test/parse/one.ci":             "cmd=foreground\n",
	"test/parse/two.ci":             "cmd=foreground\n",
	"test/parse/testdata/three.ci":  "cmd=foreground\n",
	"internal/a/four.ci":            "cmd=foreground\n",
	"test/editor/one.et":            "input=x\n",
}

// VALIDATES: InventoryFileOf says what each path counts as: a Go test file
// under internal, cmd, pkg or test, a .ci or .et file under test, and nothing
// under vendor, testdata or another tree.
// PREVENTS: the homepage test history counting a vendored or fixture test.
func TestInventoryFileOfSelectsTheCountedFiles(t *testing.T) {
	for path, want := range map[string]InventoryFile{
		"internal/a/a_test.go":          InventoryFileGoTest,
		"cmd/b/b_test.go":               InventoryFileGoTest,
		"pkg/c/c_test.go":               InventoryFileGoTest,
		"test/d/d_test.go":              InventoryFileGoTest,
		"internal/a/a.go":               InventoryFileNotCounted,
		"internal/a/testdata/x_test.go": InventoryFileNotCounted,
		"vendor/v/v_test.go":            InventoryFileNotCounted,
		"internal/vendor/w/w_test.go":   InventoryFileNotCounted,
		"tools/e/e_test.go":             InventoryFileNotCounted,
		"internalx/f_test.go":           InventoryFileNotCounted,
		"test/parse/one.ci":             InventoryFileCIScenario,
		"test/parse/testdata/three.ci":  InventoryFileNotCounted,
		"internal/a/four.ci":            InventoryFileNotCounted,
		"test/editor/one.et":            InventoryFileEditorTest,
	} {
		if got := InventoryFileOf(path); got != want {
			t.Errorf("InventoryFileOf(%q) = %d, want %d", path, got, want)
		}
	}
}

// VALIDATES: GoTestDeclarations counts the top-level Test, Fuzz and Benchmark
// functions of a blob, and drops bytes that are not UTF-8 before it counts, as
// a file read from the working tree is decoded.
func TestGoTestDeclarationsCountsTopLevelFunctions(t *testing.T) {
	got := GoTestDeclarations([]byte(inventoryFixture["cmd/b/b_test.go"]))
	if want := (GoTestDeclared{Tests: 1, Benchmarks: 1}); got != want {
		t.Errorf("declared %+v, want %+v: an indented func is not a declaration", got, want)
	}
	if got := GoTestDeclarations([]byte(inventoryFixture["pkg/c/c_test.go"])); got != (GoTestDeclared{}) {
		t.Errorf("declared %+v for Testlower and helper, want none", got)
	}
	broken := []byte("func Te\xffstBroken(t *testing.T) {}\n")
	if got := GoTestDeclarations(broken); got.Tests != 1 {
		t.Errorf("declared %d tests in a body with an invalid byte, want the 1 its decoded text declares", got.Tests)
	}
}

// VALIDATES: the published inventory and the exported rule are one rule: over
// one tree, collectInventory states the counts that InventoryFileOf and
// GoTestDeclarations give for the same files.
// PREVENTS: the homepage's count per day (internal/le/site, the test history)
// and the published test counts following two rules.
// Method: the tree's index is set by hand to every fixture path, so the
// collector selects from the same paths the exported rule is asked about.
func TestTheInventoryCollectorCountsByTheExportedRule(t *testing.T) {
	root := t.TempDir()
	fixture := &tree{root: root, tracked: map[string]bool{}}
	want := GoTestDeclared{}
	scenarios, editor := 0, 0
	for path, body := range inventoryFixture {
		writeFixtureFile(t, root, path, body)
		fixture.tracked[path] = true
		// Projects each kind onto its counter; a path that is not counted adds nothing.
		//exhaustive:ignore
		switch InventoryFileOf(path) {
		case InventoryFileGoTest:
			declared := GoTestDeclarations([]byte(body))
			want.Tests += declared.Tests
			want.Fuzz += declared.Fuzz
			want.Benchmarks += declared.Benchmarks
		case InventoryFileCIScenario:
			scenarios++
		case InventoryFileEditorTest:
			editor++
		}
	}
	if want.Tests != 4 || want.Fuzz != 1 || scenarios != 2 || editor != 1 {
		t.Fatalf("the exported rule counts %+v, %d scenarios and %d editor tests over the fixture, want 4 tests, 1 fuzz target, 2 and 1",
			want, scenarios, editor)
	}
	metric, err := collectInventory(fixture)
	if err != nil {
		t.Fatal(err)
	}
	if metric.Value != strconv.Itoa(want.Tests)+" test functions" {
		t.Errorf("the collector states %q, the exported rule %d test functions", metric.Value, want.Tests)
	}
	for _, part := range []string{
		" " + strconv.Itoa(want.Fuzz) + " fuzz targets,",
		" " + strconv.Itoa(want.Benchmarks) + " benchmarks,",
		" " + strconv.Itoa(scenarios) + " .ci scenarios,",
		" " + strconv.Itoa(editor) + " .et editor tests.",
	} {
		if !strings.Contains(metric.Detail, part) {
			t.Errorf("the collector's detail %q lacks %q, the exported rule's count", metric.Detail, part)
		}
	}
	// A tracked file gone from the working tree leaves the collector's count,
	// and the fixture proves the collector read the tree at all.
	if err := os.Remove(filepath.Join(root, "test", "parse", "two.ci")); err != nil {
		t.Fatal(err)
	}
	metric, err = collectInventory(fixture)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(metric.Detail, " 1 .ci scenarios,") {
		t.Errorf("the collector's detail %q still counts a scenario the working tree lost", metric.Detail)
	}
}
