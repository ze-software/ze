// Design: docs/architecture/config/yang-config-design.md -- the schema owns each enumeration
// Related: enumeration.go -- the package walk binds directives before judging registry copies

package archenumeration

import (
	"go/ast"
	"go/token"
	"slices"
	"strconv"
	"strings"
)

// A directive keeps both the individual comment (the diagnostic site) and its
// group (a doc comment can carry prose after the directive).
type yangDirective struct {
	path    string
	comment *ast.Comment
	group   *ast.CommentGroup
}

func yangMarkerPath(comment string) (string, bool) {
	line, ok := strings.CutPrefix(comment, "//")
	if !ok {
		return "", false
	}
	tail, ok := strings.CutPrefix(strings.TrimSpace(line), markerWord)
	if !ok {
		return "", false
	}
	words := strings.Fields(tail)
	if len(words) == 0 {
		return "", false
	}
	if words[0] != "yang" {
		return "", false
	}
	return strings.Join(words[1:], " "), true
}

func (p *packageJudge) checkMappings(fset *token.FileSet, file *ast.File, rel string, directives []yangDirective, values *enumConstants) map[ast.Node]bool {
	if len(directives) == 0 {
		return nil
	}
	var leaves map[string][]string
	for _, corpus := range p.scan.corpora {
		if corpus.Name == yangEnumsCorpus {
			leaves = corpus.EnumLeaves
			break
		}
	}
	mapped := make(map[ast.Node]bool)
	for _, directive := range directives {
		node, symbol := directive.target(fset, file)
		row := Finding{
			Kind: KindMarker, File: rel, Line: fset.Position(directive.comment.Pos()).Line,
			Symbol: symbol, Corpus: yangEnumsCorpus, Mapping: &YANGMapping{Path: directive.path},
		}
		if node == nil {
			row.Detail = "the YANG directive " + directive.path + " has no Go vocabulary: move it directly onto a switch, map, array, slice or const declaration"
			p.walkFound = append(p.walkFound, row)
			continue
		}
		mapped[node] = true
		model, ok := leaves[directive.path]
		if !ok {
			row.Detail = "the YANG directive names no enumeration leaf at " + strconv.Quote(directive.path) + ": set its path to the module and full path of an enumeration leaf"
			p.walkFound = append(p.walkFound, row)
			continue
		}
		keys := make(map[string]bool)
		for _, expression := range vocabularyExpressions(node) {
			value, known := values.stringValue(file, expression)
			if !known {
				row.Mapping.Unresolved = true
				continue
			}
			if value != "" {
				keys[value] = true
			}
		}
		row.Kind = KindLiteral
		row.Line = fset.Position(node.Pos()).Line
		for _, value := range model {
			if !keys[value] {
				row.Mapping.Missing = append(row.Mapping.Missing, value)
			}
		}
		for value := range keys {
			if !slices.Contains(model, value) {
				row.Mapping.Extra = append(row.Mapping.Extra, value)
			}
		}
		slices.Sort(row.Mapping.Extra)
		if detail := row.Mapping.detail(); detail != "" {
			row.Detail = detail
			p.walkFound = append(p.walkFound, row)
		}
	}
	return mapped
}

// target binds a doc comment on a var to its one initializer, even when its
// type or its nested literals start on another line. For inline directives,
// prefer the first following unit, then the smallest unit enclosing the comment.
func (directive yangDirective) target(fset *token.FileSet, file *ast.File) (ast.Node, string) {
	var following, enclosing, trailing ast.Node
	var followingSymbol, enclosingSymbol, trailingSymbol string
	lastLine := fset.Position(directive.group.End()).Line
	line := fset.Position(directive.comment.Pos()).Line
	for _, decl := range file.Decls {
		if fset.Position(decl.Pos()).Line > lastLine+1 {
			break
		}
		if fset.Position(decl.End()).Line < line {
			continue
		}
		if function, ok := decl.(*ast.FuncDecl); ok && function.Doc == directive.group {
			// A function doc comment does not map a switch buried in its body.
			return nil, function.Name.Name
		}
		symbol := declSymbol(decl)
		var docUnit ast.Node
		ast.Inspect(decl, func(node ast.Node) bool {
			if node == nil {
				return false
			}
			switch typed := node.(type) {
			case *ast.GenDecl:
				if typed.Tok == token.VAR && typed.Doc == directive.group && len(typed.Specs) == 1 {
					if spec, ok := typed.Specs[0].(*ast.ValueSpec); ok {
						docUnit = initializerVocabulary(spec)
					}
					return false
				}
			case *ast.ValueSpec:
				if typed.Doc == directive.group {
					docUnit = initializerVocabulary(typed)
					return false
				}
			}
			if !isMappedUnit(node) {
				return true
			}
			start := fset.Position(node.Pos()).Line
			if directive.comment.End() < node.Pos() && (start == line || start == lastLine+1) {
				if following == nil || node.Pos() < following.Pos() {
					following, followingSymbol = node, symbol
				}
			}
			if node.Pos() <= directive.comment.Pos() && directive.comment.End() <= node.End() {
				if enclosing == nil || node.End()-node.Pos() < enclosing.End()-enclosing.Pos() {
					enclosing, enclosingSymbol = node, symbol
				}
			}
			if start == line && node.End() <= directive.comment.Pos() {
				if trailing == nil || node.End() > trailing.End() {
					trailing, trailingSymbol = node, symbol
				}
			}
			return true
		})
		if docUnit != nil {
			return docUnit, symbol
		}
	}
	if following != nil {
		return following, followingSymbol
	}
	if enclosing != nil {
		return enclosing, enclosingSymbol
	}
	return trailing, trailingSymbol
}

func initializerVocabulary(spec *ast.ValueSpec) ast.Node {
	if len(spec.Values) != 1 {
		return nil
	}
	node := ast.Unparen(spec.Values[0])
	if isMappedUnit(node) {
		return node
	}
	return nil
}

func isMappedUnit(node ast.Node) bool {
	if literal, ok := node.(*ast.CompositeLit); ok {
		switch literal.Type.(type) {
		case *ast.MapType, *ast.ArrayType:
			return true
		}
		return false
	}
	return isUnit(node)
}

// vocabularyExpressions selects the position that spells a value. Switch
// bodies, map payloads and array indices carry independent facts.
func vocabularyExpressions(node ast.Node) []ast.Expr {
	var expressions []ast.Expr
	switch unit := node.(type) {
	case *ast.SwitchStmt:
		for _, statement := range unit.Body.List {
			if clause, ok := statement.(*ast.CaseClause); ok {
				expressions = append(expressions, clause.List...)
			}
		}
	case *ast.CompositeLit:
		_, isMap := unit.Type.(*ast.MapType)
		for _, element := range unit.Elts {
			if pair, keyed := element.(*ast.KeyValueExpr); keyed {
				element = pair.Value
				if isMap {
					element = pair.Key
				}
			}
			expressions = append(expressions, element)
		}
	case *ast.GenDecl:
		for _, spec := range unit.Specs {
			if values, ok := spec.(*ast.ValueSpec); ok {
				// Each binding owns its ordinal and effective initializer,
				// including an expression list inherited from the prior spec.
				for _, name := range values.Names {
					if name.Name != "_" {
						expressions = append(expressions, name)
					}
				}
			}
		}
	}
	return expressions
}
