// Design: docs/contributing/go-style/tool-rules.md -- the wire allocation check
// Overview: style.go -- CheckAdded, which runs this check on the lines a change adds
package gostyle

import (
	"go/ast"
	"go/token"
	"go/types"
	"strings"
)

// wireAllocMarker introduces the reason an encoder must allocate its buffer.
const wireAllocMarker = "pool-fallback:"

// wireAllocRoots are the package trees that encode or rewrite BGP messages and
// routes, once per UPDATE or once per route. The check was measured on these
// alone, so another protocol joins only after the same measurement.
var wireAllocRoots = []string{
	"internal/component/bgp/message",
	"internal/component/bgp/plugins/adj_rib_in",
	"internal/component/bgp/plugins/nlri",
	"internal/component/bgp/plugins/rib",
	"internal/component/bgp/plugins/rr",
	"internal/component/bgp/plugins/rs",
	"internal/component/bgp/reactor",
	"internal/component/bgp/wireu",
	"internal/core/bgp/attribute",
	"internal/core/bgp/nlri",
	"internal/core/bgp/wire",
}

// checkWireAllocAST finds each added make([]byte) that a function returning
// []byte then fills with wire data. All three facts are required: a clone, a
// scratch buffer and a buffer that is only sent are legitimate too often to
// refuse.
func checkWireAllocAST(fset *token.FileSet, rel, source string, file *ast.File, added map[int]bool) []Finding {
	norm := strings.TrimPrefix(rel, "./")
	if !underWireAllocRoot(norm) {
		return nil
	}
	var hits []Finding
	var excused map[int]bool
	for _, decl := range file.Decls {
		fn, isFunc := decl.(*ast.FuncDecl)
		if !isFunc {
			continue
		}
		if fn.Body == nil {
			continue
		}
		if !returnsBytes(fn.Type) {
			continue
		}
		for _, alloc := range byteAllocations(fn.Body) {
			line := fset.Position(alloc.pos).Line
			if !added[line] {
				continue
			}
			if !filledWithWire(fn.Body, alloc) {
				continue
			}
			if excused == nil {
				excused = wireAllocExcusedLines(fset, source, file)
			}
			if excused[line] {
				continue
			}
			hits = append(hits, newFinding(norm, line, SeverityBlock,
				"newly added make([]byte) in "+fn.Name.Name+", which fills the buffer with wire data and returns bytes",
				"an encoder that allocates its own buffer does so for every route or UPDATE, and the garbage collector pays for it (ai/rules/performance.md)",
				"write into the caller's buffer with `WriteTo(buf []byte, off int) int`, or, when the buffer has to be allocated, write `// "+wireAllocMarker+" <reason>` on that line or in the comment directly above it, in "+norm,
			))
		}
	}
	return hits
}

func underWireAllocRoot(rel string) bool {
	for _, root := range wireAllocRoots {
		if strings.HasPrefix(rel, root+"/") {
			return true
		}
	}
	return false
}

func returnsBytes(fn *ast.FuncType) bool {
	if fn.Results == nil {
		return false
	}
	for _, result := range fn.Results.List {
		if isByteSliceType(result.Type) {
			return true
		}
	}
	return false
}

func isByteSliceType(expr ast.Expr) bool {
	return types.ExprString(expr) == "[]byte"
}

// byteAllocation is one `name = make([]byte, ...)`.
type byteAllocation struct {
	name string
	pos  token.Pos
}

func byteAllocations(body *ast.BlockStmt) []byteAllocation {
	var found []byteAllocation
	record := func(name, value ast.Expr) {
		if isMakeBytes(value) {
			found = append(found, byteAllocation{name: types.ExprString(name), pos: value.Pos()})
		}
	}
	ast.Inspect(body, func(node ast.Node) bool {
		switch typed := node.(type) {
		case *ast.AssignStmt:
			if len(typed.Lhs) != len(typed.Rhs) {
				return true
			}
			for i, value := range typed.Rhs {
				record(typed.Lhs[i], value)
			}
		case *ast.ValueSpec:
			if len(typed.Names) != len(typed.Values) {
				return true
			}
			for i, value := range typed.Values {
				record(typed.Names[i], value)
			}
		}
		return true
	})
	return found
}

func isMakeBytes(expr ast.Expr) bool {
	call, isCall := expr.(*ast.CallExpr)
	if !isCall {
		return false
	}
	if len(call.Args) == 0 {
		return false
	}
	return types.ExprString(call.Fun) == builtinMake && isByteSliceType(call.Args[0])
}

// filledWithWire reports whether a statement after the allocation places
// octets, integers or an encoded value in the buffer.
func filledWithWire(body *ast.BlockStmt, alloc byteAllocation) bool {
	filled := false
	ast.Inspect(body, func(node ast.Node) bool {
		if filled {
			return false
		}
		if node == nil {
			return false
		}
		if node.End() <= alloc.pos {
			return false
		}
		switch typed := node.(type) {
		case *ast.AssignStmt:
			if typed.Pos() < alloc.pos {
				return true
			}
			for _, target := range typed.Lhs {
				index, isIndex := target.(*ast.IndexExpr)
				if isIndex && types.ExprString(index.X) == alloc.name {
					filled = true
				}
			}
		case *ast.CallExpr:
			if typed.Pos() > alloc.pos && callWritesWire(typed, alloc.name) {
				filled = true
			}
		}
		return !filled
	})
	return filled
}

// callWritesWire reports whether call encodes into the buffer called name: a
// Put or Append of a sized integer, a write function, an appended octet, or a
// copy to an offset. A copy to the whole buffer is a clone, not an encoding.
func callWritesWire(call *ast.CallExpr, name string) bool {
	if len(call.Args) == 0 {
		return false
	}
	target := call.Args[0]
	slice, isSlice := target.(*ast.SliceExpr)
	if isSlice {
		target = slice.X
	}
	if types.ExprString(target) != name {
		return false
	}
	switch fn := call.Fun.(type) {
	case *ast.Ident:
		switch fn.Name {
		case "copy":
			return isSlice
		case "append":
			return appendsOctet(call.Args[1:])
		}
		return isWriteName(fn.Name)
	case *ast.SelectorExpr:
		return isWriteName(fn.Sel.Name)
	}
	return false
}

func isWriteName(name string) bool {
	if strings.HasPrefix(name, "PutUint") {
		return true
	}
	if strings.HasPrefix(name, "AppendUint") {
		return true
	}
	return strings.Contains(strings.ToLower(name), "write")
}

func appendsOctet(values []ast.Expr) bool {
	for _, value := range values {
		call, isCall := value.(*ast.CallExpr)
		if isCall && types.ExprString(call.Fun) == "byte" {
			return true
		}
	}
	return false
}

// wireAllocExcusedLines answers the lines that carry a marker with a reason, or
// that follow a whole-line comment that does. A trailing comment excuses its own
// line only.
func wireAllocExcusedLines(fset *token.FileSet, source string, file *ast.File) map[int]bool {
	lines := strings.Split(source, "\n")
	excused := make(map[int]bool)
	for _, group := range file.Comments {
		_, reason, marked := strings.Cut(group.Text(), wireAllocMarker)
		if !marked {
			continue
		}
		if strings.TrimSpace(reason) == "" {
			continue
		}
		first := fset.PositionFor(group.Pos(), false).Line
		if strings.HasPrefix(strings.TrimSpace(lines[first-1]), "//") {
			excused[fset.PositionFor(group.End(), false).Line+1] = true
			continue
		}
		excused[first] = true
	}
	return excused
}
