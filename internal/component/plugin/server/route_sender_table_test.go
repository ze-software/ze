// Design: docs/architecture/forked-route-install.md -- each route entry names its table

package server

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// isRouteEntryType reports whether expr names one of the two wire route entries,
// with or without a package qualifier.
func isRouteEntryType(expr ast.Expr) bool {
	if sel, ok := expr.(*ast.SelectorExpr); ok {
		expr = sel.Sel
	}
	name, ok := expr.(*ast.Ident)
	if !ok {
		return false
	}
	switch name.Name {
	case "RouteInstallEntry", "RouteRemoveEntry":
		return true
	}
	return false
}

// routeEntryLiterals returns every literal of a wire route entry in file, the
// elements of a list that leave the type out included.
func routeEntryLiterals(file *ast.File) []*ast.CompositeLit {
	var found []*ast.CompositeLit
	ast.Inspect(file, func(node ast.Node) bool {
		lit, ok := node.(*ast.CompositeLit)
		if !ok {
			return true
		}
		if isRouteEntryType(lit.Type) {
			found = append(found, lit)
			return true
		}
		var elem ast.Expr
		switch list := lit.Type.(type) {
		case *ast.ArrayType:
			elem = list.Elt
		case *ast.MapType:
			elem = list.Value
		}
		if !isRouteEntryType(elem) {
			return true
		}
		for _, item := range lit.Elts {
			if pair, ok := item.(*ast.KeyValueExpr); ok {
				item = pair.Value
			}
			// An element that names its type is visited on its own.
			if entry, ok := item.(*ast.CompositeLit); ok && entry.Type == nil {
				found = append(found, entry)
			}
		}
		return true
	})
	return found
}

func namesTable(lit *ast.CompositeLit) bool {
	for _, item := range lit.Elts {
		pair, ok := item.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		if key, ok := pair.Key.(*ast.Ident); ok && key.Name == "TableID" {
			return true
		}
	}
	return false
}

// tablelessEntries counts the route entries src builds and returns the position
// of each one that names no table.
func tablelessEntries(t *testing.T, path string, src []byte) (int, []string) {
	t.Helper()
	files := token.NewFileSet()
	file, err := parser.ParseFile(files, path, src, parser.SkipObjectResolution)
	require.NoError(t, err)
	entries := routeEntryLiterals(file)
	var missing []string
	for _, entry := range entries {
		if !namesTable(entry) {
			missing = append(missing, files.Position(entry.Pos()).String())
		}
	}
	return len(entries), missing
}

// TestEveryInTreeRouteSenderNamesATable reads the source of every package.
//
// VALIDATES: each RouteInstallEntry and RouteRemoveEntry the tree builds sets
// TableID, in the files of every platform. An entry meant to name no table writes
// TableID: 0.
// PREVENTS: a sender whose batches the engine refuses, found only when that sender
// runs. It cannot see an entry written as raw JSON.
func TestEveryInTreeRouteSenderNamesATable(t *testing.T) {
	const control = `package p
var one = rpc.RouteInstallEntry{Prefix: "a"}
var list = []rpc.RouteRemoveEntry{{Prefix: "b"}, {Prefix: "c", TableID: 254}}
`
	count, missing := tablelessEntries(t, "control.go", []byte(control))
	require.Equal(t, 3, count, "the reader misses a literal of the control")
	require.Len(t, missing, 2, "the reader misses an entry without a table")

	root := filepath.Join("..", "..", "..", "..")
	_, err := os.Stat(filepath.Join(root, "go.mod"))
	require.NoError(t, err, "the module root moved")
	total := 0
	for _, dir := range []string{"internal", "pkg", "cmd"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() || !strings.HasSuffix(path, ".go") {
				return nil
			}
			src, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if !bytes.Contains(src, []byte("RouteInstallEntry")) && !bytes.Contains(src, []byte("RouteRemoveEntry")) {
				return nil
			}
			count, missing := tablelessEntries(t, path, src)
			total += count
			for _, position := range missing {
				t.Errorf("%s: a route entry names no table\nfix: set TableID, networkinstance.DefaultTableID for the main table", position)
			}
			return nil
		})
		require.NoError(t, err)
	}
	require.GreaterOrEqual(t, total, 90, "the walk no longer reaches the senders")
}
