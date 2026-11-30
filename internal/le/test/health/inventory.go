// Design: docs/architecture/testing/test-health.md -- the counting boundary of the inventory
// Related: collect.go -- collectInventory, which counts the index with this rule
// Related: tracked.go -- trackedMatching, which selects the index's files with this rule
//
// inventory.go is the one counting rule of the test inventory: which path
// counts as a Go test file, a .ci scenario or an .et editor test, and how many
// test, fuzz and benchmark functions a Go test file declares. collectInventory
// applies it to git's index. The website applies it to the committed tree of
// each day of a quarter (internal/le/site, the homepage test history), so a
// day's count and the published count cannot follow two rules.

package testhealth

import "strings"

// InventoryFile says what one repository-relative path counts as in the test
// inventory. The zero value is no answer.
type InventoryFile uint8

const (
	InventoryFileUnspecified InventoryFile = iota
	// InventoryFileNotCounted is a path the inventory leaves out.
	InventoryFileNotCounted
	// InventoryFileGoTest is a Go test file under one of the in-repo test trees.
	InventoryFileGoTest
	// InventoryFileCIScenario is a .ci functional scenario under test/.
	InventoryFileCIScenario
	// InventoryFileEditorTest is an .et editor test under test/.
	InventoryFileEditorTest
)

// The tree and the suffixes the inventory's functional files are selected by.
const (
	inventoryFunctionalRoot = "test"
	inventoryGoTestSuffix   = "_test.go"
	inventoryCISuffix       = ".ci"
	inventoryEditorSuffix   = ".et"
)

// GoTestDeclared counts the top-level functions one Go test file declares.
type GoTestDeclared struct {
	Tests, Fuzz, Benchmarks int
}

// InventoryFileOf answers what path counts as. A path under vendor/,
// testdata/ or node_modules/ counts as nothing, wherever it sits.
func InventoryFileOf(path string) InventoryFile {
	for _, subtree := range testRoots {
		if inventoryMember(path, subtree, inventoryGoTestSuffix) {
			return InventoryFileGoTest
		}
	}
	if inventoryMember(path, inventoryFunctionalRoot, inventoryCISuffix) {
		return InventoryFileCIScenario
	}
	if inventoryMember(path, inventoryFunctionalRoot, inventoryEditorSuffix) {
		return InventoryFileEditorTest
	}
	return InventoryFileNotCounted
}

// GoTestDeclarations counts what the Go test file holding blob declares. The
// bytes are decoded as readBody decodes a file of the working tree, so a blob
// read from a committed tree counts as the same file read from disk.
func GoTestDeclarations(blob []byte) GoTestDeclared {
	return goTestDeclared(decodeIgnoringErrors(blob))
}

// inventoryMember reports whether name sits under subtree, ends in suffix and
// has no excluded component.
func inventoryMember(name, subtree, suffix string) bool {
	rest, under := strings.CutPrefix(name, subtree)
	if !under {
		return false
	}
	if !strings.HasPrefix(rest, "/") {
		return false
	}
	if !strings.HasSuffix(name, suffix) {
		return false
	}
	return !hasExcludedPart(name)
}

// goTestDeclared counts the test, fuzz and benchmark functions a decoded Go
// test body declares.
func goTestDeclared(body string) GoTestDeclared {
	return GoTestDeclared{
		Tests:      declaredFuncs(body, "Test"),
		Fuzz:       declaredFuncs(body, "Fuzz"),
		Benchmarks: declaredFuncs(body, "Benchmark"),
	}
}
