// Design: docs/architecture/plugin/feature-gates.md -- generated-table proof is required and remains symbol-scoped

package archenumeration

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"github.com/ze-software/ze/internal/le/plugin/gatedtable"
)

// commandWalk is the walk the command itself runs. It is read before init
// replaces judgeCheckout, so the shared walk below is the one a user gets.
var commandWalk = judgeCheckout

// walkAnswer is what one walk of the checkout answered.
type walkAnswer struct {
	found Findings
	code  int
}

// sharedWalk walks the checkout once for the test binary. The walk takes no
// argument, reads the checkout and its commit alone, and no test writes there,
// so a second walk answers what the first did. The scope a test publishes is
// read after the walk, by the action. A refusal is kept the same way, and every
// test that runs an action then fails on it.
var sharedWalk = sync.OnceValue(func() walkAnswer {
	found, code := commandWalk()
	return walkAnswer{found: found, code: code}
})

func init() {
	judgeCheckout = func() (Findings, int) {
		answer := sharedWalk()
		return slices.Clone(answer.found), answer.code
	}
}

// TestGeneratedPluginTablesRequireCurrentProof rejects stale, missing and
// absent-file proof before a generated table receives declaration status.
func TestGeneratedPluginTablesRequireCurrentProof(t *testing.T) {
	for _, proof := range []gatedtable.CheckReport{
		{File: "internal/component/plugin/registry/gated_plugins_gen.go", Reason: "is stale"},
		{File: "internal/component/plugin/registry/gated_plugins_gen.go", Reason: "is missing"},
		{},
	} {
		if corpora, err := verifiedPluginCorpora(nil, proof); err == nil {
			t.Fatalf("unverified report %+v admitted corpora %v", proof, corpora)
		}
	}
}

// TestGeneratedPluginProofExemptsOnlyItsThreeTables checks the positive
// boundary and an extra handwritten copy in the same file. Current-table
// proof cannot exempt that fourth symbol or mutate the input corpus.
func TestGeneratedPluginProofExemptsOnlyItsThreeTables(t *testing.T) {
	root := t.TempDir()
	file := "internal/component/plugin/registry/gated_plugins_gen.go"
	path := filepath.Join(root, filepath.FromSlash(file))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	const source = `package registry
var gatedPluginTags = []string{"alpha", "beta"}
var gatedConfigRoots = []string{"alpha", "beta"}
var gatedDataPlaneWriters = []string{"alpha", "beta"}
var manualCopy = []string{"alpha", "beta"}
`
	if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	original := []Corpus{{Name: "plugin names", Groups: []Group{{Name: "plugin names", Keys: []string{"alpha", "beta"}}}}}
	corpora, err := verifiedPluginCorpora(original, gatedtable.CheckReport{File: file})
	if err != nil {
		t.Fatal(err)
	}
	if len(original[0].Declarations) != 0 {
		t.Fatal("proof mutated the caller's corpus")
	}
	found, err := Check(root, []string{"internal"}, corpora, 0)
	if err != nil {
		t.Fatal(err)
	}
	wantOneCopy(t, found, "plugin names", "manualCopy")
}

// TestGeneratedPluginProofExemptsGatedAddedNodes proves gatedAddedNodes
// receives the same byte-for-byte verified table exemption as the other
// generated tables, while a handwritten symbol beside it is still reported.
//
// VALIDATES: verifiedPluginCorpora admits gatedAddedNodes without admitting
// unverified symbols in the same file.
// PREVENTS: arch enumeration check failing on generated gatedAddedNodes maps.
func TestGeneratedPluginProofExemptsGatedAddedNodes(t *testing.T) {
	root := t.TempDir()
	file := "internal/component/plugin/registry/gated_plugins_gen.go"
	path := filepath.Join(root, filepath.FromSlash(file))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	const source = `package registry
var gatedAddedNodes = map[string][][]string{"alpha": {{"ze_alpha"}}, "beta": {{"ze_beta"}}}
var manualCopy = []string{"alpha", "beta"}
`
	if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	original := []Corpus{{Name: pluginNamesCorpus, Groups: []Group{{Name: pluginNamesCorpus, Keys: []string{"alpha", "beta"}}}}}
	corpora, err := verifiedPluginCorpora(original, gatedtable.CheckReport{File: file})
	if err != nil {
		t.Fatal(err)
	}
	found, err := Check(root, []string{"internal"}, corpora, 0)
	if err != nil {
		t.Fatal(err)
	}
	wantOneCopy(t, found, pluginNamesCorpus, "manualCopy")
}

// TestGeneratedPluginProofHoldsForEveryCorpus
//
// VALIDATES: a proved generated table whose keys cover a whole YANG enumeration
// carries no finding, while a handwritten symbol beside it still does.
// PREVENTS: gatedConfigRoots being reported against the protocol enumeration of
// `show capture raw`, in a file where no marker survives the next generation.
func TestGeneratedPluginProofHoldsForEveryCorpus(t *testing.T) {
	root := t.TempDir()
	file := "internal/component/plugin/registry/gated_plugins_gen.go"
	path := filepath.Join(root, filepath.FromSlash(file))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	const source = `package registry
var gatedConfigRoots = map[string][]string{"bfd": {"x"}, "bgp": {"x"}, "l2tp": {"x"}, "mrt": {"x"}}
var manualCopy = []string{"bfd", "bgp", "l2tp"}
`
	if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	original := []Corpus{
		{Name: pluginNamesCorpus, Groups: []Group{{Name: pluginNamesCorpus, Keys: []string{"alpha", "beta"}}}},
		{Name: yangEnumsCorpus, Closed: true, Groups: []Group{{Name: "ze-a:protocol", Keys: []string{"bfd", "bgp", "l2tp"}}}},
	}
	corpora, err := verifiedPluginCorpora(original, gatedtable.CheckReport{File: file})
	if err != nil {
		t.Fatal(err)
	}
	found, err := Check(root, []string{"internal"}, corpora, 0)
	if err != nil {
		t.Fatal(err)
	}
	wantOneCopy(t, found, yangEnumsCorpus, "manualCopy")
}

// TestProvedYANGGlueIsNotJudged
//
// VALIDATES: a compiled YANG file in the proved set carries no finding, while a
// hand-written copy beside it, and the same file outside the set, still do.
// PREVENTS: every enumeration of the schema being reported as a copy of itself,
// and the generated file name alone buying an exemption.
func TestProvedYANGGlueIsNotJudged(t *testing.T) {
	root := t.TempDir()
	const glueFile = "internal/a/yang/compiled.go"
	for file, source := range map[string]string{
		glueFile:             "package yang\nvar compiledValues = []string{\"alpha\", \"beta\", \"gamma\"}\n",
		"internal/a/copy.go": "package a\nvar manualCopy = []string{\"alpha\", \"beta\", \"gamma\"}\n",
	} {
		path := filepath.Join(root, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	corpora := []Corpus{{Name: "YANG enumerations", Closed: true, Groups: []Group{
		{Name: "ze-a:mode", Keys: []string{"alpha", "beta", "gamma"}},
	}}}

	// The floor of two proves a proved file still counts as read.
	found, err := checkBeside(root, []string{"internal"}, corpora, 2, map[string]bool{glueFile: true})
	if err != nil {
		t.Fatal(err)
	}
	wantOneCopy(t, found, "YANG enumerations", "manualCopy")

	unproved, err := checkBeside(root, []string{"internal"}, corpora, 2, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(unproved) != 2 {
		t.Fatalf("want the unproved compiled file and the copy, got:\n%s", unproved.Text())
	}
}

// TestUnprovedYANGGlueRefusesTheRun
//
// VALIDATES: a tree whose compiled YANG files cannot be proved is refused.
// PREVENTS: an empty proof reading as "nothing is generated here".
func TestUnprovedYANGGlueRefusesTheRun(t *testing.T) {
	glue, err := proveYANGGlue(t.TempDir())
	if err == nil {
		t.Fatalf("a tree with no compiled YANG manifest answered %v, want a refusal", glue)
	}
}

// TestActionsRefuseWhenTheGlueIsUnproved
//
// VALIDATES: both actions answer 2, and no report, when the proof of the
// compiled YANG files is refused.
// PREVENTS: the walk going on past a refused proof, which judges the tree
// beside files nobody proved. The narrow scope makes the check answer 0 over
// the same tree when its proof holds, so the 2 can only be the refusal. Both
// actions run the command's own walk here, because the shared one is proved.
func TestActionsRefuseWhenTheGlueIsUnproved(t *testing.T) {
	publishScope(t, checkoutRoot(t), []string{"./internal/le/arch/enumeration"})
	previousProof, previousWalk := proveYANGGlue, judgeCheckout
	t.Cleanup(func() { proveYANGGlue, judgeCheckout = previousProof, previousWalk })
	judgeCheckout = commandWalk
	asked := 0
	proveYANGGlue = func(string) (map[string]bool, error) {
		asked++
		return nil, errors.New("this test proves nothing")
	}
	for name, action := range map[string]func() (any, int){"check": runCheck, "report": runReport} {
		answer, code := action()
		if code != 2 || answer != nil {
			t.Errorf("%s answered %v with code %d over an unproved schema, want no report and 2", name, answer, code)
		}
	}
	if asked != 2 {
		t.Errorf("the two actions asked for the proof %d time(s), want 2: a 2 that did not come from the proof proves nothing here", asked)
	}
}
