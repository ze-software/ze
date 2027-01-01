// Design: docs/architecture/pool-architecture.md -- every table of bgp-rib is in one list
// Related: reference.go -- AllNamedPools and the group

package pool_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage" // makes two of the tables
)

// createdTables reads the source of this package and returns the name of each
// table it creates. The source is the one place that holds a table nobody listed.
func createdTables(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob("*.go")
	require.NoError(t, err)
	var created []string
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		require.NoError(t, err)
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			callee := call.Fun
			if index, generic := callee.(*ast.IndexExpr); generic {
				callee = index.X
			}
			selector, ok := callee.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			switch selector.Sel.Name {
			case "NewValues", "NewPaths", "NewLists":
			default:
				return true
			}
			table, ok := call.Args[1].(*ast.BasicLit)
			require.True(t, ok, "%s: the name given to %s is not a literal", name, selector.Sel.Name)
			text, err := strconv.Unquote(table.Value)
			require.NoError(t, err)
			created = append(created, text)
			return true
		})
	}
	return created
}

// TestEveryRIBTableIsListed compares the tables this package creates with the
// ones that operators read and that the one worker serves.
//
// VALIDATES: AC-11, each table bgp-rib creates, labels included, is in
// AllNamedPools exactly once, and nothing else is.
// PREVENTS: a table that grows unseen, because its creation and the list of the
// tables are two places.
func TestEveryRIBTableIsListed(t *testing.T) {
	created := createdTables(t)
	require.Contains(t, created, "labels", "the source scan must see the label-stack table")

	var listed []string
	for _, table := range pool.AllNamedPools() {
		listed = append(listed, table.Name())
	}
	require.ElementsMatch(t, created, listed)
}
