// Design: docs/architecture/README.md -- the page format: a decision row binds the source files its commit changes
// Overview: decisionsbinding.go -- shippedSourceRoots, the list these tests hold to the imports

package docconsistency

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

const (
	repositoryRoot   = "../../../.."
	repositoryModule = "github.com/ze-software/ze/"
)

// unshippedImports are the trees a product tree may import without being
// shipped code themselves, each with its reason.
var unshippedImports = map[string]string{
	"internal/chaos/": "only its fault injector is linked, by the BGP config loader, and it holds no protocol rule",
	"internal/le/":    "imported behind the ze_le build tag, which no shipped build sets",
	"internal/test/":  "imported by testing packages and behind the zetest build tag, which no shipped build sets",
}

// importedTrees answers, for each tree of this repository (`internal/<name>/`
// or `pkg/`) that product Go imports, one file that imports it.
func importedTrees(t *testing.T) map[string]string {
	t.Helper()
	importers := map[string]string{}
	files := token.NewFileSet()
	for _, root := range ShippedSourceRoots() {
		walkErr := filepath.WalkDir(filepath.Join(repositoryRoot, root), func(name string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() {
				return nil
			}
			relative, err := filepath.Rel(repositoryRoot, name)
			if err != nil {
				return err
			}
			relative = filepath.ToSlash(relative)
			if !IsShippedGo(relative) {
				return nil
			}
			parsed, err := parser.ParseFile(files, name, nil, parser.ImportsOnly)
			if err != nil {
				return err
			}
			for _, spec := range parsed.Imports {
				imported, inRepository := strings.CutPrefix(strings.Trim(spec.Path.Value, `"`), repositoryModule)
				if !inRepository {
					continue
				}
				importers[treeOf(imported)] = relative
			}
			return nil
		})
		if walkErr != nil {
			t.Fatalf("walk %s: %v", root, walkErr)
		}
	}
	return importers
}

// treeOf answers the tree a root-relative package path lies in: its first two
// segments under internal/ and cmd/, and its first one elsewhere.
func treeOf(packagePath string) string {
	segments := strings.Split(packagePath, "/")
	if segments[0] == "pkg" || len(segments) < 2 {
		return segments[0] + "/"
	}
	return segments[0] + "/" + segments[1] + "/"
}

func TestShippedTreesHoldWhatShippedCodeImports(t *testing.T) {
	// VALIDATES: every tree of this repository that product Go imports is in
	// shippedSourceRoots or is a named exception, over the real tree.
	// PREVENTS: a tree the product links being judged by neither the
	// decision-page check nor the RFC citation check, as internal/exabgp was.
	importers := importedTrees(t)
	if len(importers) == 0 {
		t.Fatal("no import of this repository was found, so the walk read nothing")
	}
	for tree, importer := range importers {
		if hasShippedSourceRoot(tree) {
			continue
		}
		if _, excepted := unshippedImports[tree]; excepted {
			continue
		}
		t.Errorf("%s imports %s, which shippedSourceRoots (decisionsbinding.go) does not list; add it there, or to unshippedImports with the reason it is no product code", importer, tree)
	}
	for tree := range unshippedImports {
		if _, used := importers[tree]; !used {
			t.Errorf("no product Go imports %s any longer; remove it from unshippedImports", tree)
		}
	}
}

func TestIsShippedGoLeavesOutTestsAndFixtures(t *testing.T) {
	// VALIDATES: the predicate the RFC citation check reads names product Go
	// alone.
	// PREVENTS: a test, a fixture, a YANG module or development tooling being
	// judged as shipped Go.
	cases := map[string]bool{
		"internal/exabgp/bridge/bridge.go":        true,
		"cmd/ze/main.go":                          true,
		"pkg/plugin/sdk/sdk.go":                   true,
		"internal/exabgp/bridge/bridge_test.go":   false,
		"internal/component/bgp/testdata/x.go":    false,
		"internal/component/bgp/yang/ze-bgp.yang": false,
		"internal/le/rfc/rfc.go":                  false,
		"internal/test/runner/runner.go":          false,
	}
	for path, want := range cases {
		if got := IsShippedGo(path); got != want {
			t.Errorf("IsShippedGo(%q) = %v, want %v", path, got, want)
		}
	}
}

func TestDecisionPageCheckCoversTheAddedTrees(t *testing.T) {
	// VALIDATES: a file under each tree added to shippedSourceRoots, changed
	// beside a new decision row that does not bind it, is refused by name.
	// PREVENTS: a decision about the ExaBGP bridge landing with a code change
	// that no later edit of that code would meet.
	root := t.TempDir()
	writeDecisionsTree(t, root, map[string]string{decisionsSourceOK: "# Widget record\n"})
	check := decisionRowsCheck(t)

	const page = "docs/architecture/widget.md"
	for _, source := range []string{
		"internal/exabgp/bridge/widget.go",
		"internal/graph/widget.go",
		"internal/mrt/widget.go",
		"internal/thirdparty/fat/widget.go",
	} {
		t.Run(source, func(t *testing.T) {
			change := multiFileChange(
				root,
				map[string]string{page: "# Widget\n"},
				map[string]string{
					page:   decisionsPageWith(decisionRow),
					source: "// Design: docs/architecture/other.md -- other\npackage widget\n",
				},
				[]string{page, source},
			)
			refusal, err := check.Judge(change)
			if err != nil {
				t.Fatalf("Judge: %v", err)
			}
			if !strings.Contains(refusal, source) {
				t.Errorf("refusal does not name %s: %q", source, refusal)
			}
		})
	}
}
