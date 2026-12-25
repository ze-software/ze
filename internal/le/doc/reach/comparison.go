// Design: docs/architecture/le-tooling.md -- the public pages a change reaches
// Overview: reach.go -- counts a comparison page as changed when its data file changed
// Related: ../../site/docsmanifest.go -- the page rows this reads
// Related: ../../site/comparison.go -- renders the data file, and names one by a constant

package docreach

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
)

// The files ComparisonData reads, from the checkout root. The caller supplies
// their text from the tree it judges.
const (
	// ManifestFile declares the pages the website publishes, and names the data
	// of each comparison page.
	ManifestFile = "internal/le/site/docsmanifest.go"
	// ManifestConstantsFile declares the constants ManifestFile names data by.
	ManifestConstantsFile = "internal/le/site/comparison.go"
)

// comparisonDataDirectory holds the data the comparison tables come from.
const comparisonDataDirectory = "website/data/comparisons/"

// ComparisonData answers the data file each comparison page renders, by the
// page's path. manifest is the text of ManifestFile, and constants that of
// ManifestConstantsFile, or "" where the tree holds none.
//
// A row whose data it cannot name is an error. Left out, that page would read
// as unchanged when only its data moved.
func ComparisonData(manifest, constants string) (map[string]string, error) {
	file, err := parseSource(ManifestFile, manifest)
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	stringConstants(file, names)
	if constants != "" {
		declared, err := parseSource(ManifestConstantsFile, constants)
		if err != nil {
			return nil, err
		}
		stringConstants(declared, names)
	}

	data := map[string]string{}
	var problem error
	ast.Inspect(file, func(node ast.Node) bool {
		row, isRow := node.(*ast.CompositeLit)
		if !isRow {
			return true
		}
		named := rowField(row, "Comparison")
		if named == nil {
			return true
		}
		page, known := stringValue(rowField(row, "Source"), names)
		if !known {
			problem = errors.Join(problem, errors.New(ManifestFile+": a comparison row names no Source this can read"))
			return true
		}
		name, known := stringValue(named, names)
		if !known {
			problem = errors.Join(problem, errors.New(ManifestFile+": the Comparison of "+page+
				" is neither a string nor a constant of "+ManifestConstantsFile))
			return true
		}
		if name != "" {
			data[page] = comparisonDataDirectory + name + ".json"
		}
		return true
	})
	if problem != nil {
		return nil, problem
	}
	return data, nil
}

func parseSource(name, text string) (*ast.File, error) {
	file, err := parser.ParseFile(token.NewFileSet(), name, text, parser.SkipObjectResolution)
	if err != nil {
		return nil, errors.Join(errors.New("read the data files of the comparison pages"), err)
	}
	return file, nil
}

// stringConstants adds the string constants file declares at its top level to
// names.
func stringConstants(file *ast.File, names map[string]string) {
	for _, declaration := range file.Decls {
		group, isGroup := declaration.(*ast.GenDecl)
		if !isGroup {
			continue
		}
		if group.Tok != token.CONST {
			continue
		}
		for _, spec := range group.Specs {
			constant, isValue := spec.(*ast.ValueSpec)
			if !isValue {
				continue
			}
			for index, name := range constant.Names {
				if index >= len(constant.Values) {
					break
				}
				if value, known := stringValue(constant.Values[index], nil); known {
					names[name.Name] = value
				}
			}
		}
	}
}

// rowField answers the value a composite literal gives field, or nil.
func rowField(row *ast.CompositeLit, field string) ast.Expr {
	for _, element := range row.Elts {
		pair, isPair := element.(*ast.KeyValueExpr)
		if !isPair {
			continue
		}
		if key, isName := pair.Key.(*ast.Ident); isName && key.Name == field {
			return pair.Value
		}
	}
	return nil
}

// stringValue answers the string an expression holds: a literal, or a name
// that names declares.
func stringValue(expression ast.Expr, names map[string]string) (string, bool) {
	if name, isName := expression.(*ast.Ident); isName {
		value, known := names[name.Name]
		return value, known
	}
	literal, isLiteral := expression.(*ast.BasicLit)
	if !isLiteral {
		return "", false
	}
	if literal.Kind != token.STRING {
		return "", false
	}
	value, err := strconv.Unquote(literal.Value)
	return value, err == nil
}
