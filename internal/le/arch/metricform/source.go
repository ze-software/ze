// Design: docs/plugin-development/metrics.md -- the form that a metric registered by its whole name does not have
// Overview: metricform.go -- what the check refuses
// Related: places.go -- the places whose names cannot be read
//
// source.go finds each call that registers a metric by its whole name, and
// reads that name. It loads no types: a call is told from another method of
// the same name by its number of arguments, and a name is a literal, a
// constant of Ze, or a sum of these.

package archmetricform

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/le/commit/changecheck"
)

// modulePrefix is the import path of this repository. A package under it is
// read from the checkout.
const modulePrefix = "github.com/ze-software/ze/"

// depthMax bounds the walk from a name to its literal: constants that name
// constants, and the terms of a sum. Source that is not finished can name a
// constant by itself, and that walk would not end.
const depthMax = 32

// registering holds each method of metrics.Registry that makes a metric, with
// the exact number of its arguments. TestRegisteringMatchesTheRegistry
// compares it with the interface.
var registering = map[string]int{
	"Counter":      2,
	"Gauge":        2,
	"CounterVec":   3,
	"GaugeVec":     3,
	"Histogram":    3,
	"HistogramVec": 4,
}

// roots are the directories that hold the Go source of Ze.
var roots = []string{"cmd", "internal", "pkg"}

// excluded are the directories below roots that register no metric of Ze: the
// package of the registry itself, the development tools and the test programs.
var excluded = []string{"internal/core/metrics/", "internal/le/", "internal/test/"}

// errUnreadable is the answer for a name that the source alone does not give.
var errUnreadable = errors.New("the name is no literal and no constant")

// registration is one call that registers a metric by its whole name.
type registration struct {
	file     string
	line     int
	dir      string
	function string
	// name is the metric, and is empty for a placeholder on a registry that
	// shows nothing. It means something only when unread is empty.
	name string
	// unread is the expression of a name that could not be read.
	unread string
}

// goFile is one parsed file.
type goFile struct {
	path   string
	set    *token.FileSet
	syntax *ast.File
}

// constant is the value of one package constant, with the file whose imports
// its expression uses.
type constant struct {
	file  *goFile
	value ast.Expr
}

// goPackage is every file of one directory, without its tests.
type goPackage struct {
	files     []*goFile
	constants map[string]constant
}

// tree is the Go source that one reading judges: the checkout at root, where
// read answers the files in carried instead. A commit has two of them, one for
// each of its sides. The whole tree has no carried file and no read.
type tree struct {
	root    string
	carried map[string]bool
	read    changecheck.Side
	// parent marks the side that the commit starts from.
	parent bool
}

// judged reports whether a metric registered in the file counts.
func judged(file string) bool {
	return isSource(file) && judgedDir(path.Dir(file))
}

func isSource(file string) bool {
	return strings.HasSuffix(file, ".go") && !strings.HasSuffix(file, "_test.go")
}

func judgedDir(dir string) bool {
	parts := strings.Split(dir, "/")
	if !slices.Contains(roots, parts[0]) {
		return false
	}
	if slices.Contains(parts, "testdata") {
		return false
	}
	return !slices.ContainsFunc(excluded, func(prefix string) bool { return strings.HasPrefix(dir+"/", prefix) })
}

// everywhere answers the registrations of every judged directory but skipped.
func (t tree) everywhere(skipped []string) ([]registration, error) {
	var found []registration
	for _, root := range roots {
		err := filepath.WalkDir(filepath.Join(t.root, root), func(full string, entry fs.DirEntry, err error) error {
			if errors.Is(err, fs.ErrNotExist) {
				return nil // a directory that is gone registers nothing
			}
			if err != nil {
				return err
			}
			if !entry.IsDir() {
				return nil
			}
			relative, err := filepath.Rel(t.root, full)
			if err != nil {
				return err
			}
			dir := filepath.ToSlash(relative)
			if !judgedDir(dir) {
				return fs.SkipDir
			}
			if slices.Contains(skipped, dir) {
				return nil
			}
			here, err := t.registrations(dir)
			found = append(found, here...)
			return err
		})
		if err != nil {
			return nil, err
		}
	}
	return found, nil
}

// within answers the registrations of the given directories.
func (t tree) within(dirs []string) ([]registration, error) {
	var found []registration
	for _, dir := range dirs {
		here, err := t.registrations(dir)
		if err != nil {
			return nil, err
		}
		found = append(found, here...)
	}
	return found, nil
}

// registrations answers the registrations of one directory.
func (t tree) registrations(dir string) ([]registration, error) {
	loaded, err := t.load(dir)
	if err != nil {
		return nil, err
	}
	var found []registration
	for _, file := range loaded.files {
		for _, declaration := range file.syntax.Decls {
			function := "" // a declaration outside every function
			if declared, ok := declaration.(*ast.FuncDecl); ok {
				function = functionName(declared)
			}
			var failure error
			ast.Inspect(declaration, func(node ast.Node) bool {
				if failure != nil {
					return false
				}
				call, ok := node.(*ast.CallExpr)
				if !ok {
					return true
				}
				if !registers(call) {
					return true
				}
				one := registration{file: file.path, line: file.set.Position(call.Pos()).Line, dir: dir, function: function}
				one.name, failure = t.evaluate(loaded, file, call.Args[0], 0)
				if errors.Is(failure, errUnreadable) {
					failure = nil
					one.unread = types.ExprString(call.Args[0])
				}
				found = append(found, one)
				return true
			})
			if failure != nil {
				return nil, failure
			}
		}
	}
	return found, nil
}

// registers reports whether call is a method of metrics.Registry that makes a
// metric. Histogram() with no argument is another method, which the RIB has.
func registers(call *ast.CallExpr) bool {
	method, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	arguments, known := registering[method.Sel.Name]
	return known && len(call.Args) == arguments
}

// functionName answers Type.Method, or the name of a function without receiver.
func functionName(function *ast.FuncDecl) string {
	if function.Recv == nil {
		return function.Name.Name
	}
	if len(function.Recv.List) == 0 {
		return function.Name.Name
	}
	receiver := strings.TrimPrefix(types.ExprString(function.Recv.List[0].Type), "*")
	return receiver + "." + function.Name.Name
}

// evaluate answers the text of expression, or errUnreadable. It calls itself
// at most depthMax deep.
func (t tree) evaluate(loaded *goPackage, file *goFile, expression ast.Expr, depth int) (string, error) {
	if depth == depthMax {
		return "", errUnreadable
	}
	switch node := expression.(type) {
	case *ast.ParenExpr:
		return t.evaluate(loaded, file, node.X, depth+1)
	case *ast.BasicLit:
		if node.Kind != token.STRING {
			return "", errUnreadable
		}
		return strconv.Unquote(node.Value)
	case *ast.BinaryExpr:
		if node.Op != token.ADD {
			return "", errUnreadable
		}
		left, err := t.evaluate(loaded, file, node.X, depth+1)
		if err != nil {
			return "", err
		}
		right, err := t.evaluate(loaded, file, node.Y, depth+1)
		if err != nil {
			return "", err
		}
		return left + right, nil
	case *ast.Ident:
		return t.named(loaded, file, node, depth)
	case *ast.SelectorExpr:
		return t.imported(file, node, depth)
	}
	return "", errUnreadable
}

// named answers the constant that an identifier names. The parser resolves an
// identifier inside its file, so a parameter or a variable that has the name
// of a constant is not taken for it. What it leaves open stands in another
// file of the package.
func (t tree) named(loaded *goPackage, file *goFile, name *ast.Ident, depth int) (string, error) {
	if name.Obj == nil {
		declared, ok := loaded.constants[name.Name]
		if !ok {
			return "", errUnreadable
		}
		return t.evaluate(loaded, declared.file, declared.value, depth+1)
	}
	if name.Obj.Kind != ast.Con {
		return "", errUnreadable
	}
	specification, ok := name.Obj.Decl.(*ast.ValueSpec)
	if !ok {
		return "", errUnreadable
	}
	value := valueOf(specification, name.Name)
	if value == nil {
		return "", errUnreadable
	}
	return t.evaluate(loaded, file, value, depth+1)
}

// imported answers a constant of another package of Ze, such as
// dnssource.RejectedMetricName.
func (t tree) imported(file *goFile, selector *ast.SelectorExpr, depth int) (string, error) {
	qualifier, ok := selector.X.(*ast.Ident)
	if !ok {
		return "", errUnreadable
	}
	if qualifier.Obj != nil {
		return "", errUnreadable // a field of a value, not a package
	}
	for _, specification := range file.syntax.Imports {
		importPath, err := strconv.Unquote(specification.Path.Value)
		if err != nil {
			return "", err
		}
		dir, ours := strings.CutPrefix(importPath, modulePrefix)
		if !ours {
			continue
		}
		if specification.Name != nil && specification.Name.Name != qualifier.Name {
			continue
		}
		other, err := t.load(dir)
		if err != nil {
			return "", err
		}
		if specification.Name == nil && !other.isNamed(qualifier.Name) {
			continue
		}
		declared, ok := other.constants[selector.Sel.Name]
		if !ok {
			return "", errUnreadable
		}
		return t.evaluate(other, declared.file, declared.value, depth+1)
	}
	return "", errUnreadable
}

// isNamed reports whether a file of the package has that package clause.
func (p *goPackage) isNamed(name string) bool {
	return slices.ContainsFunc(p.files, func(file *goFile) bool {
		return file.syntax != nil && file.syntax.Name != nil && file.syntax.Name.Name == name
	})
}

// load parses the files of one directory. A file that does not parse is an
// error where this reading is its judge: in the whole tree, and for what a
// commit carries. The parent of the commit and the unfinished file of another
// session are not the fault of the commit, so what the parser could read of
// them counts.
func (t tree) load(dir string) (*goPackage, error) {
	files, err := t.filesOf(dir)
	if err != nil {
		return nil, err
	}
	loaded := &goPackage{constants: map[string]constant{}}
	for _, file := range files {
		text, present, err := t.text(file)
		if err != nil {
			return nil, err
		}
		if !present {
			continue
		}
		set := token.NewFileSet()
		syntax, err := parser.ParseFile(set, file, text, 0)
		if err != nil && t.answersFor(file) {
			return nil, err
		}
		one := &goFile{path: file, set: set, syntax: syntax}
		loaded.files = append(loaded.files, one)
		if syntax == nil {
			continue
		}
		loaded.addConstants(one)
	}
	return loaded, nil
}

// answersFor reports whether a file that does not parse is this reading's to
// report.
func (t tree) answersFor(file string) bool {
	if t.parent {
		return false
	}
	return t.carried == nil || t.carried[file]
}

// filesOf answers the Go files of one directory, sorted: what the checkout
// holds and what the commit carries.
func (t tree) filesOf(dir string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(t.root, filepath.FromSlash(dir)))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var files []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		files = append(files, dir+"/"+entry.Name())
	}
	for file := range t.carried {
		if path.Dir(file) == dir {
			files = append(files, file)
		}
	}
	files = slices.DeleteFunc(files, func(file string) bool { return !isSource(file) })
	slices.Sort(files)
	return slices.Compact(files), nil
}

// text answers the content of one file, and false when this side has no such
// file.
func (t tree) text(file string) (string, bool, error) {
	if t.carried[file] {
		return t.read(file)
	}
	content, err := os.ReadFile(filepath.Join(t.root, filepath.FromSlash(file))) //nolint:gosec // the path comes from a listing of the checkout
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return string(content), true, nil
}

// addConstants records the constants that file declares at package level.
func (p *goPackage) addConstants(file *goFile) {
	if file.syntax == nil {
		return
	}
	for _, declaration := range file.syntax.Decls {
		group, ok := declaration.(*ast.GenDecl)
		if !ok {
			continue
		}
		if group.Tok != token.CONST {
			continue
		}
		for _, one := range group.Specs {
			specification, ok := one.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for _, name := range specification.Names {
				value := valueOf(specification, name.Name)
				if value == nil {
					continue
				}
				p.constants[name.Name] = constant{file: file, value: value}
			}
		}
	}
}

// valueOf answers the expression that a constant declaration gives to name, or
// nil when it repeats the one above it.
func valueOf(specification *ast.ValueSpec, name string) ast.Expr {
	for position, declared := range specification.Names {
		if declared.Name != name {
			continue
		}
		if position < len(specification.Values) {
			return specification.Values[position]
		}
	}
	return nil
}
