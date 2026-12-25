// Design: docs/architecture/core-design.md -- which declarations a change reaches
// Related: codetodocs_report.go -- ClaimsByPath, whose symbols these names are compared with
//
// touched.go answers the other half of a claim about a symbol. ClaimsByPath
// says which page claims which symbol, TouchedSymbolsIn says which symbols a
// change reached, and ClaimedSymbolsTouched compares the two.

package docindex

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	repochanged "github.com/ze-software/ze/internal/le/repo/changed"
)

// TouchedSymbolsIn answers the declarations of one copy of a file that the
// changed lines reach. The caller supplies the copy, such as the working file
// or a committed blob, and lines MUST number the lines of that same copy. The
// second result is false when the Go parser cannot read the copy, and an
// unreadable file is never a clean one.
func TouchedSymbolsIn(rel string, body []byte, lines repochanged.ChangedLines) (map[string]bool, bool) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, rel, body, parser.SkipObjectResolution)
	if err != nil {
		return nil, false
	}

	touched := map[string]bool{}
	for _, decl := range file.Decls {
		from := fset.Position(decl.Pos()).Line
		to := fset.Position(decl.End()).Line
		for _, name := range declaredNames(decl) {
			if lines.Touches(rel, from, to) {
				touched[name] = true
			}
		}
	}
	return touched, true
}

// ClaimedSymbolsTouched answers the symbols of one claim that a change reached,
// given what TouchedSymbolsIn answered for the file claimed. A dotted claim
// matches on its member as well, so `Peer.Stop` answers for a change to `Stop`.
func ClaimedSymbolsTouched(symbols []string, touched map[string]bool) []string {
	var named []string
	for _, symbol := range symbols {
		bare := symbol
		if _, member, dotted := strings.Cut(symbol, "."); dotted {
			bare = member
		}
		if touched[symbol] || touched[bare] {
			named = append(named, symbol)
		}
	}
	return named
}

// declaredNames answers what one top-level declaration declares. A method
// answers both its bare name and its Recv.Member spelling, because an anchor
// claims it either way.
func declaredNames(decl ast.Decl) []string {
	switch typed := decl.(type) {
	case *ast.FuncDecl:
		name := typed.Name.Name
		// NumFields answers 0 for a function, whose receiver list is nil.
		if typed.Recv.NumFields() == 0 {
			return []string{name}
		}
		var tb textbuf.Buffer
		return []string{name, tb.Str(receiverName(typed.Recv.List[0].Type)).Byte('.').Str(name).String()}
	case *ast.GenDecl:
		var names []string
		for _, spec := range typed.Specs {
			switch declared := spec.(type) {
			case *ast.TypeSpec:
				names = append(names, declared.Name.Name)
			case *ast.ValueSpec:
				for _, ident := range declared.Names {
					names = append(names, ident.Name)
				}
			}
		}
		return names
	default:
		return nil
	}
}

// receiverName answers a method receiver's type name, pointer or value.
func receiverName(expr ast.Expr) string {
	if star, pointer := expr.(*ast.StarExpr); pointer {
		expr = star.X
	}
	if index, generic := expr.(*ast.IndexExpr); generic {
		expr = index.X
	}
	if ident, named := expr.(*ast.Ident); named {
		return ident.Name
	}
	return ""
}
