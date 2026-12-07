// Design: docs/contributing/committing.md -- the scoped compile `./le commit create` runs last
// Related: compilegate.go -- compileRefusal, the gate these tests reach through Create
// Goal: prove create refuses a selection that stops a package compiling, names
// the unselected file that repairs it, and refuses nothing else.
// Method: commit a small module in a fixture checkout, change it in the
// working tree, and prepare a commit of part of that change through Create.

package commit

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	repocompiles "github.com/ze-software/ze/internal/le/repo/compiles"
)

// The fixture module: a producer and a package that calls it. The change gives
// Value an argument, adds the producer's first test, and updates the caller.
const (
	gateProdPath     = "prod/prod.go"
	gateProdTestPath = "prod/prod_test.go"
	gateUserPath     = "user/user.go"

	gateProd       = "package prod\n\n// Value answers one.\nfunc Value() int { return 1 }\n"
	gateUser       = "package user\n\nimport \"fixture/prod\"\n\n// Twice answers two.\nfunc Twice() int { return 2 * prod.Value() }\n"
	gateProdScaled = "package prod\n\n// Value answers scale.\nfunc Value(scale int) int { return scale }\n"
	gateProdTest   = "package prod\n\nimport \"testing\"\n\nfunc TestValue(t *testing.T) {\n\tif Value(1) != 1 {\n\t\tt.Fatal(\"value\")\n\t}\n}\n"
	gateUserScaled = "package user\n\nimport \"fixture/prod\"\n\n// Twice answers two.\nfunc Twice() int { return 2 * prod.Value(1) }\n"
)

// compileGateRepository is a fixture checkout the compile gate judges: its
// HEAD holds a go.mod with a language version and a feature manifest that
// declares a gate tag, which newCommitRepository's baseline leaves out, plus
// the given sources.
func compileGateRepository(t *testing.T, sources map[string]string) string {
	t.Helper()
	root := newCommitRepository(t)
	t.Setenv("CLAUDE_CODE_SESSION_ID", "compile-gate-fixture")
	files := map[string]string{
		"go.mod":            "module fixture\n\ngo 1.22\n",
		"feature-gates.txt": "ze_fixture gated\n",
	}
	maps.Copy(files, sources)
	commitFixture(t, root, "the module before the change", files, nil)
	return root
}

// writeScaledChange writes the whole change into the working tree: the new
// signature, the test that calls it and the caller that passes the argument.
func writeScaledChange(t *testing.T, root string) {
	t.Helper()
	writeCommitFixture(t, root, gateProdPath, gateProdScaled)
	writeCommitFixture(t, root, gateProdTestPath, gateProdTest)
	writeCommitFixture(t, root, gateUserPath, gateUserScaled)
}

// compileGateCreate prepares a dry-run commit of the named files. The no-test
// reason names the one gate a throwaway module cannot satisfy and that this
// file does not judge.
func compileGateCreate(t *testing.T, root string, options *Options) (Prepared, error) {
	t.Helper()
	call := *options
	call.Session = sessionOne
	call.Subject = "compile gate fixture"
	call.NoTest = "the fixture module is the compile gate's own"
	call.DryRun = true
	return Create(root, &call)
}

// VALIDATES: a test file carried without the production change it calls is
// refused, and the refusal ends with the create line that adds the missing file.
// PREVENTS: commit ce33b20113, which carried test files calling a signature
// whose production half stayed uncommitted, so HEAD did not compile them.
func TestCreateRefusesATestCarriedWithoutItsProduction(t *testing.T) {
	root := compileGateRepository(t, map[string]string{gateProdPath: gateProd, gateUserPath: gateUser})
	writeScaledChange(t, root)

	_, err := compileGateCreate(t, root, &Options{Files: []string{gateProdTestPath}})

	if err == nil {
		t.Fatal("a test file that calls an uncommitted signature was prepared")
	}
	text := err.Error()
	if !strings.Contains(text, "this commit breaks 1 package(s) that compile without it: fixture/prod") {
		t.Fatalf("the refusal does not name the package the commit breaks:\n%s", text)
	}
	if !strings.Contains(text, "Value") {
		t.Fatalf("the refusal does not carry the compiler's words:\n%s", text)
	}
	if !strings.HasSuffix(text, "\nfix: ./le commit create ... file "+gateProdPath) {
		t.Fatalf("the refusal does not end with the create line that adds the missing file:\n%s", text)
	}
}

// VALIDATES: a production signature change carried without its callers is
// refused for the importing package, and the refusal names the caller's file.
// PREVENTS: a commit whose own package compiles while it breaks a package that
// imports it, the second incident shape.
func TestCreateRefusesASignatureCarriedWithoutItsCallers(t *testing.T) {
	root := compileGateRepository(t, map[string]string{gateProdPath: gateProd, gateUserPath: gateUser})
	writeScaledChange(t, root)

	_, err := compileGateCreate(t, root, &Options{Files: []string{gateProdPath, gateProdTestPath}})

	if err == nil {
		t.Fatal("a signature change that breaks its importer was prepared")
	}
	text := err.Error()
	if !strings.Contains(text, "that compile without it: fixture/user") {
		t.Fatalf("the refusal does not name the importer the commit breaks:\n%s", text)
	}
	if !strings.HasSuffix(text, "\nfix: ./le commit create ... file "+gateUserPath) {
		t.Fatalf("the refusal does not end with the create line that adds the caller:\n%s", text)
	}
}

// VALIDATES: a selection that carries everything it needs is prepared, and the
// report says the packages it reaches were compiled.
// PREVENTS: a green that comes from a gate that compiled nothing.
func TestCreatePreparesACommitThatCarriesWhatItNeeds(t *testing.T) {
	root := compileGateRepository(t, map[string]string{gateProdPath: gateProd, gateUserPath: gateUser})
	writeScaledChange(t, root)

	prepared, err := compileGateCreate(t, root, &Options{Files: []string{gateProdPath, gateProdTestPath, gateUserPath}})

	if err != nil {
		t.Fatalf("a self-consistent selection was refused: %v", err)
	}
	if prepared.Compile.State != compileOK {
		t.Fatalf("compile = %s, want the selection judged and compiled", prepared.Compile.label())
	}
	if !strings.Contains(prepared.Compile.Detail, "2 package(s) and their tests compile") {
		t.Fatalf("the report does not count the changed package and its importer: %s", prepared.Compile.Detail)
	}
	if !strings.Contains(prepared.Text(), "\ncompile=OK (") {
		t.Fatalf("the create report prints no compile line:\n%s", prepared.Text())
	}
}

// VALIDATES: a package that did not compile at HEAD never refuses a commit
// that reaches it, and the report names it as already broken.
// PREVENTS: the gate refusing a commit for a red it did not cause
// (ai/META-DECISIONS.md, "A red prevents a release, never a commit").
func TestCreateNeverRefusesAPackageBrokenBeforeTheCommit(t *testing.T) {
	const brokenUser = "package user\n\nimport \"fixture/prod\"\n\n// Twice answers two.\nfunc Twice() int { return 2 * prod.Absent() }\n"
	root := compileGateRepository(t, map[string]string{gateProdPath: gateProd, gateUserPath: brokenUser})
	writeCommitFixture(t, root, gateProdPath, gateProd+"\n// Other answers two.\nfunc Other() int { return 2 }\n")

	prepared, err := compileGateCreate(t, root, &Options{Files: []string{gateProdPath}})

	if err != nil {
		t.Fatalf("a commit was refused for a package HEAD already broke: %v", err)
	}
	if prepared.Compile.State != compileOK {
		t.Fatalf("compile = %s, want the commit judged", prepared.Compile.label())
	}
	if !strings.Contains(prepared.Compile.Detail, "not compiling before it either, on this host and tag set: fixture/user") {
		t.Fatalf("the report does not name the package broken before the commit: %s", prepared.Compile.Detail)
	}
}

// VALIDATES: no-compile prepares the commit without compiling it and reports
// the reason given.
// PREVENTS: a defect of the compile gate refusing the commit that repairs it.
func TestCreateNoCompileSkipsTheCompile(t *testing.T) {
	root := compileGateRepository(t, map[string]string{gateProdPath: gateProd, gateUserPath: gateUser})
	writeScaledChange(t, root)

	prepared, err := compileGateCreate(t, root, &Options{
		Files: []string{gateProdTestPath}, NoCompile: "the gate is what this commit repairs",
	})

	if err != nil {
		t.Fatalf("no-compile did not skip the compile: %v", err)
	}
	if prepared.Compile.State != compileSkipped {
		t.Fatalf("compile = %s, want skipped", prepared.Compile.label())
	}
	if !strings.Contains(prepared.Compile.Detail, "the gate is what this commit repairs") {
		t.Fatalf("the report does not carry the reason: %s", prepared.Compile.Detail)
	}
}

// VALIDATES: a commit that carries no Go file is reported as not applicable.
// PREVENTS: a prose commit, which a subagent may prepare, paying for an export
// and a compile.
func TestCreateReportsACommitWithoutGoAsNotApplicable(t *testing.T) {
	root := compileGateRepository(t, map[string]string{gateProdPath: gateProd})
	writeCommitFixture(t, root, "tracked.txt", "changed\n")

	prepared, err := compileGateCreate(t, root, &Options{Files: []string{"tracked.txt"}})

	if err != nil {
		t.Fatal(err)
	}
	if prepared.Compile.State != compileNotApplicable {
		t.Fatalf("compile = %s, want not applicable", prepared.Compile.label())
	}
}

// VALIDATES: a tree whose HEAD declares no feature manifest is reported as not
// judged, and the commit is prepared.
// PREVENTS: a compile that cannot answer refusing a commit, and that state
// reading as a clean compile.
func TestCreateReportsATreeItCannotCompileAsNotJudged(t *testing.T) {
	root := newCommitRepository(t)
	writeCommitFixture(t, root, gateProdPath, gateProd)

	prepared, err := compileGateCreate(t, root, &Options{Files: []string{gateProdPath}})

	if err != nil {
		t.Fatalf("a commit was refused because its tree could not be compiled: %v", err)
	}
	if prepared.Compile.State != compileNotJudged {
		t.Fatalf("compile = %s, want not judged", prepared.Compile.label())
	}
	if !strings.Contains(prepared.Compile.Detail, "feature-gates.txt") {
		t.Fatalf("the report does not say why the commit was not judged: %s", prepared.Compile.Detail)
	}
}

// VALIDATES: a hunks path given in un-normalized form (./prod/prod.go) whose
// excluded hunk is needed to compile is recognized as a hunks selection, and
// the fix line tells the caller to replace hunks with file rather than passing
// both file and hunks together.
// PREVENTS: raw options.Hunks paths missing normalized verdict.Missing matches,
// and fix advice that selectHunks itself would refuse.
func TestCreateHunksMissingPathNormalizesAndAdvisesReplace(t *testing.T) {
	const (
		multiHunkBase = "package prod\n\n// Alpha answers one.\nfunc Alpha() int { return 1 }\n\n" +
			"// Pad1 keeps hunks apart.\nfunc Pad1() int { return 1 }\n\n" +
			"// Pad2 keeps hunks apart.\nfunc Pad2() int { return 2 }\n\n" +
			"// Pad3 keeps hunks apart.\nfunc Pad3() int { return 3 }\n\n" +
			"// Value answers one.\nfunc Value() int { return 1 }\n"
		multiHunkWork = "package prod\n\n// Alpha answers two.\nfunc Alpha() int { return 2 }\n\n" +
			"// Pad1 keeps hunks apart.\nfunc Pad1() int { return 1 }\n\n" +
			"// Pad2 keeps hunks apart.\nfunc Pad2() int { return 2 }\n\n" +
			"// Pad3 keeps hunks apart.\nfunc Pad3() int { return 3 }\n\n" +
			"// Value answers scale.\nfunc Value(scale int) int { return scale }\n"
		alphaOnlyPatch = "--- a/prod/prod.go\n+++ b/prod/prod.go\n@@ -1,7 +1,7 @@\n" +
			" package prod\n \n // Alpha answers one.\n-func Alpha() int { return 1 }\n+func Alpha() int { return 2 }\n \n // Pad1 keeps hunks apart.\n func Pad1() int { return 1 }\n"
	)
	root := compileGateRepository(t, map[string]string{gateProdPath: multiHunkBase, gateUserPath: gateUser})
	writeCommitFixture(t, root, gateProdPath, multiHunkWork)
	writeCommitFixture(t, root, gateProdTestPath, gateProdTest)
	writeCommitFixture(t, root, gateUserPath, gateUserScaled)
	patchPath := filepath.Join(t.TempDir(), "alpha.patch")
	if err := os.WriteFile(patchPath, []byte(alphaOnlyPatch), 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := compileGateCreate(t, root, &Options{
		Files: []string{gateProdTestPath},
		Hunks: []HunkSelection{{Path: "./" + gateProdPath, Patch: patchPath}},
	})

	if err == nil {
		t.Fatal("a commit whose hunks selection left out the needed signature change was prepared")
	}
	text := err.Error()
	if !strings.Contains(text, gateProdPath+" is selected by hunks") {
		t.Fatalf("the refusal did not match the normalized hunks path:\n%s", text)
	}
	wantFix := "\nfix: replace hunks " + gateProdPath + " <patch> with file " + gateProdPath +
		" (or add the needed hunk to the patch) in ./le commit create ..."
	if !strings.HasSuffix(text, wantFix) {
		t.Fatalf("fix line does not advise replacing hunks with file:\n%s", text)
	}
}

// VALIDATES: an appended commit block excludes files already carried by earlier
// blocks of the same script from its unselected missing-file candidate search.
// PREVENTS: Block 1's still-dirty working-tree files polluting Block 2's
// candidate set, pushing it past missingExactMax, and being blamed on Block 2's
// fix line.
func TestCreateAppendExcludesEarlierBlockFilesFromCandidates(t *testing.T) {
	root := compileGateRepository(t, map[string]string{gateProdPath: gateProd, gateUserPath: gateUser})
	writeScaledChange(t, root)
	block1Files := make([]string, 0, 6)
	for index := range 6 {
		id := strconv.Itoa(index + 1)
		name := "prod/block1_" + id + ".go"
		writeCommitFixture(t, root, name, "package prod\n\n// BlockOne"+id+" lives in block 1.\nfunc BlockOne"+id+"() int { return "+id+" }\n")
		block1Files = append(block1Files, name)
	}

	block1, err := Create(root, &Options{
		Session: sessionOne,
		Subject: "block 1 helpers",
		NoTest:  "the fixture module is the compile gate's own",
		Replace: true,
		Files:   block1Files,
	})
	if err != nil {
		t.Fatalf("block 1 was refused: %v", err)
	}

	_, err = compileGateCreate(t, root, &Options{
		Append: true,
		Script: block1.Script,
		Files:  []string{gateProdTestPath},
	})
	if err == nil {
		t.Fatal("block 2 missing prod/prod.go was prepared")
	}
	text := err.Error()
	if !strings.HasSuffix(text, "\nfix: ./le commit create ... file "+gateProdPath) {
		t.Fatalf("block 2 fix line blamed earlier-block files instead of only %s:\n%s", gateProdPath, text)
	}
	if strings.Contains(text, "block1_") {
		t.Fatalf("block 2 refusal mentioned block 1 files:\n%s", text)
	}
}

// VALIDATES: compileBreak shell-quotes paths containing spaces or shell
// metacharacters on the fix line, and Prepared omits zero CompileState in JSON.
// PREVENTS: unpasteable fix lines for paths with spaces and empty compile
// objects in attestation or non-checkout JSON responses.
func TestCompileBreakQuotesSpecialPathsAndPreparedOmitsZeroCompile(t *testing.T) {
	verdict := &repocompiles.ChangeVerdict{
		State:        repocompiles.ChangeBreaks,
		Broken:       []repocompiles.Breakage{{Package: "fixture/prod", Output: "undefined: Value"}},
		Missing:      []string{"dir with space/prod.go", "plain/ok.go"},
		MissingExact: true,
	}
	err := compileBreak(verdict, nil)
	if !strings.HasSuffix(err.Error(), "\nfix: ./le commit create ... file 'dir with space/prod.go' file plain/ok.go") {
		t.Fatalf("fix line did not quote the path with spaces:\n%s", err.Error())
	}

	encoded, marshalErr := json.Marshal(Prepared{Session: sessionOne})
	if marshalErr != nil {
		t.Fatal(marshalErr)
	}
	if strings.Contains(string(encoded), `"compile"`) {
		t.Fatalf("zero CompileState was not omitted from JSON: %s", encoded)
	}
}
