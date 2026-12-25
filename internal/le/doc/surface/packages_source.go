// Design: docs/architecture/le-tooling.md -- which commands and settings a change touches
// Overview: packages.go -- the comparison of the Go packages
// Related: packages_registering.go -- which functions register a command

package docsurface

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/scanner"
	"go/token"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// goSource is what the detection keeps of one Go file.
type goSource struct {
	path, directory, packageName string
	imports                      []goImport
	declarations                 []declaration
	values                       []packageValue
}

// declaration is one command, pipe or flag declaration. A registration or a
// CommandDecl or PipeDecl literal is the whole top-level function or variable
// that holds it. A flag is its defining call alone.
type declaration struct {
	path string
	// holder is the top-level function or variable the declaration stands in.
	holder string
	// flag is the name argument of a flag, as written, and empty otherwise.
	flag string
	// text is the declaration as Go prints it, without comments and prose.
	text string
	// spelling is text without its layout: what two sides are compared by.
	spelling string
	names    nameUses
}

// title names the declaration within its package.
func (d declaration) title() string {
	if d.flag == "" {
		return d.holder
	}
	return "flag " + d.flag + " in " + d.holder
}

// group names what a renamed flag shares with the flag it replaced.
func (d declaration) group() string {
	if d.flag == "" {
		return d.holder
	}
	return "flag in " + d.holder
}

func (d declaration) where() string { return d.path + ": " + d.title() }

// packageValue is a package-level constant or variable and the value it is
// declared with.
type packageValue struct {
	path, name, text, spelling string
	names                      nameUses
}

// qualifiedName is a name read through an import: command.ArgNone.
type qualifiedName struct{ qualifier, name string }

// nameUses holds the names an expression reads that no function declares.
type nameUses struct {
	plain     map[string]bool
	qualified map[qualifiedName]bool
}

func newNameUses() nameUses {
	return nameUses{plain: make(map[string]bool), qualified: make(map[qualifiedName]bool)}
}

// importedAs answers the name source knows an import by: the alias it writes,
// "." for a dot import, or the package's own name.
func (s *goSource) importedAs(importPath, packageName string) (local string, imported bool) {
	for _, entry := range s.imports {
		if entry.path != importPath {
			continue
		}
		if entry.name == "" {
			return packageName, true
		}
		return entry.name, true
	}
	return "", false
}

// proseFields are the fields that hold help or description text, in lower case
// so an unexported table field counts too. They are Description and ShortHelp
// (registry.Meta), Description (PipeDecl, PipeFilter, Alias, FlagSpec) and
// Summary (CommandExampleDecl, CommandExample). The message, why and fix of a
// failure are compared: they are what the command answers, not its help.
var proseFields = []string{"description", "shorthelp", "help", "summary"}

func isProseField(name string) bool {
	return slices.Contains(proseFields, strings.ToLower(name))
}

// flagMethod is one method of flag.FlagSet that defines a flag.
type flagMethod struct {
	arguments, name, usage int
	// followed is the first argument whose names are followed. A pointer the
	// flag only writes to comes before it.
	followed int
}

var (
	flagReturned = flagMethod{arguments: 3, name: 0, usage: 2}
	flagWritten  = flagMethod{arguments: 4, name: 1, usage: 3, followed: 1}
	flagCallback = flagMethod{arguments: 3, name: 0, usage: 1}
)

// flagMethods is the method set of flag.FlagSet that defines a flag, a closed
// list of the standard library's own.
var flagMethods = map[string]flagMethod{
	"Bool": flagReturned, "Duration": flagReturned, "Float64": flagReturned, "Int": flagReturned,
	"Int64": flagReturned, "String": flagReturned, "Uint": flagReturned, "Uint64": flagReturned,
	"BoolVar": flagWritten, "DurationVar": flagWritten, "Float64Var": flagWritten, "IntVar": flagWritten,
	"Int64Var": flagWritten, "StringVar": flagWritten, "TextVar": flagWritten, "UintVar": flagWritten,
	"Uint64Var": flagWritten,
	"Func":      flagCallback, "BoolFunc": flagCallback,
	// The value given to Var holds the flag's default.
	"Var": {arguments: 3, name: 1, usage: 2},
}

// sourceReader reads one parsed file into a goSource.
type sourceReader struct {
	files       *token.FileSet
	source      *goSource
	registering registeringFunctions
	flags       map[*ast.CallExpr]flagMethod
	// packageLevel holds the constants and variables declared outside every
	// function of this file.
	packageLevel map[*ast.ValueSpec]bool
}

// parseGoSource answers what one file declares and names. An error means that
// the file does not parse.
func parseGoSource(name, text string, registering registeringFunctions) (*goSource, error) {
	files := token.NewFileSet()
	// Comments are not asked for, so none is ever compared.
	file, err := parser.ParseFile(files, name, text, 0)
	if err != nil {
		return nil, err
	}
	imports, err := goImports(file)
	if err != nil {
		return nil, err
	}
	r := &sourceReader{
		files: files,
		source: &goSource{
			path: name, directory: path.Dir(name), packageName: file.Name.Name, imports: imports,
		},
		registering:  registering,
		flags:        make(map[*ast.CallExpr]flagMethod),
		packageLevel: make(map[*ast.ValueSpec]bool),
	}
	r.leaveOutProse(file)
	for _, declared := range file.Decls {
		group, isGroup := declared.(*ast.GenDecl)
		if !isGroup {
			continue
		}
		for _, spec := range group.Specs {
			if value, isValue := spec.(*ast.ValueSpec); isValue {
				r.packageLevel[value] = true
			}
		}
	}
	for _, declared := range file.Decls {
		switch typed := declared.(type) {
		case *ast.FuncDecl:
			err = r.readHolder(holderName(typed), typed, typed)
		case *ast.GenDecl:
			err = r.readGroup(typed)
		}
		if err != nil {
			return nil, err
		}
	}
	return r.source, nil
}

// holderName names a function, with the type a method belongs to.
func holderName(function *ast.FuncDecl) string {
	if function.Recv == nil {
		return function.Name.Name
	}
	for _, receiver := range function.Recv.List {
		named := receiver.Type
		if pointer, isPointer := named.(*ast.StarExpr); isPointer {
			named = pointer.X
		}
		if identifier, plain := named.(*ast.Ident); plain {
			return identifier.Name + "." + function.Name.Name
		}
	}
	return function.Name.Name
}

// leaveOutProse removes help and description text and the usage text of each
// flag from file, and records the calls that define a flag. Everything read
// afterwards, and every name followed, is read without that text.
func (r *sourceReader) leaveOutProse(file *ast.File) {
	ast.Inspect(file, func(node ast.Node) bool {
		switch typed := node.(type) {
		case *ast.CompositeLit:
			typed.Elts = slices.DeleteFunc(typed.Elts, func(element ast.Expr) bool {
				pair, keyed := element.(*ast.KeyValueExpr)
				if !keyed {
					return false
				}
				field, plain := pair.Key.(*ast.Ident)
				return plain && isProseField(field.Name)
			})
		case *ast.AssignStmt:
			if len(typed.Lhs) != len(typed.Rhs) {
				return true
			}
			for index, assigned := range typed.Lhs {
				field, selected := assigned.(*ast.SelectorExpr)
				if !selected {
					continue
				}
				if isProseField(field.Sel.Name) {
					typed.Rhs[index] = &ast.Ident{NamePos: typed.Rhs[index].Pos(), Name: "_"}
				}
			}
		case *ast.CallExpr:
			method, defines := r.flagDefinedBy(typed)
			if !defines {
				return true
			}
			typed.Args = slices.Delete(slices.Clone(typed.Args), method.usage, method.usage+1)
			r.flags[typed] = method
		}
		return true
	})
}

// flagDefinedBy recognizes a flag by the method's name and its exact number of
// arguments. No type is known here, so the receiver is refused only when it is
// an imported package other than flag, whose own functions define flags too.
func (r *sourceReader) flagDefinedBy(call *ast.CallExpr) (flagMethod, bool) {
	selector, selected := call.Fun.(*ast.SelectorExpr)
	if !selected {
		return flagMethod{}, false
	}
	method, known := flagMethods[selector.Sel.Name]
	if !known {
		return flagMethod{}, false
	}
	if len(call.Args) != method.arguments {
		return flagMethod{}, false
	}
	return method, !r.isOtherPackage(selector.X)
}

// isOtherPackage says whether receiver names an imported package that is not
// flag.
func (r *sourceReader) isOtherPackage(receiver ast.Expr) bool {
	named, plain := receiver.(*ast.Ident)
	return plain && named.Obj == nil && slices.ContainsFunc(r.source.imports, func(entry goImport) bool {
		local := entry.name
		if local == "" {
			local = path.Base(entry.path)
		}
		return local == named.Name && entry.path != "flag"
	})
}

// readGroup reads one const or var declaration, each name with its own value.
func (r *sourceReader) readGroup(group *ast.GenDecl) error {
	// repeated is the last constant that wrote a value: Go gives that
	// expression to the constants after it that write none.
	var repeated *ast.ValueSpec
	for index, spec := range group.Specs {
		value, isValue := spec.(*ast.ValueSpec)
		if !isValue {
			continue
		}
		written := value
		if group.Tok == token.CONST {
			if len(value.Values) > 0 {
				repeated = value
			}
			if repeated != nil {
				written = repeated
			}
		}
		if err := r.readValues(value, written, index); err != nil {
			return err
		}
		alone := &ast.GenDecl{TokPos: value.Pos(), Tok: group.Tok, Specs: []ast.Spec{value}}
		if err := r.readHolder(value.Names[0].Name, alone, value); err != nil {
			return err
		}
	}
	return nil
}

// readValues records the value of each name of one spec. position is what iota
// counts. A function literal is another function, which is never entered.
func (r *sourceReader) readValues(value, written *ast.ValueSpec, position int) error {
	for index, name := range value.Names {
		if name.Name == "_" {
			continue
		}
		values := written.Values
		if len(values) == len(written.Names) && index < len(values) {
			values = values[index : index+1]
		}
		names := newNameUses()
		var tb textbuf.Buffer
		tb.Str(name.Name)
		if written.Type != nil {
			printed, err := r.print(written.Type)
			if err != nil {
				return err
			}
			tb.Byte(' ').Str(printed)
			r.collectNames(written.Type, names)
		}
		for _, expression := range values {
			if _, literal := expression.(*ast.FuncLit); literal {
				tb.Str(" = func")
				continue
			}
			printed, err := r.print(expression)
			if err != nil {
				return err
			}
			tb.Str(" = ").Str(printed)
			r.collectNames(expression, names)
		}
		if names.plain["iota"] {
			tb.Str(" with iota = ").Int(int64(position))
		}
		text := tb.String()
		r.source.values = append(r.source.values, packageValue{
			path: r.source.path, name: name.Name, text: text, spelling: goSpelling(text), names: names,
		})
	}
	return nil
}

// readHolder records the declarations one top-level function or variable
// holds: itself when it holds a registration or a declaration literal, and
// each flag it defines. printed is what Go prints for it.
func (r *sourceReader) readHolder(name string, printed, holder ast.Node) error {
	whole := false
	var calls []*ast.CallExpr
	ast.Inspect(holder, func(node ast.Node) bool {
		switch typed := node.(type) {
		case *ast.CompositeLit:
			if namesDeclarationType(typed.Type) {
				whole = true
			}
		case *ast.CallExpr:
			if r.registering.calledIn(r.source, typed) {
				whole = true
			}
			if _, defines := r.flags[typed]; defines {
				calls = append(calls, typed)
			}
		}
		return true
	})
	if whole {
		text, err := r.print(printed)
		if err != nil {
			return err
		}
		names := newNameUses()
		r.collectNames(holder, names)
		r.source.declarations = append(r.source.declarations, declaration{
			path: r.source.path, holder: name, text: text, spelling: goSpelling(text), names: names,
		})
	}
	for _, call := range calls {
		if err := r.readFlag(name, call, holder); err != nil {
			return err
		}
	}
	return nil
}

// namesDeclarationType says whether the type of a literal is a CommandDecl or
// a PipeDecl, or a slice, an array or a map of them. The elements of such a
// table may write no type of their own.
func namesDeclarationType(literal ast.Expr) bool {
	if literal == nil {
		return false
	}
	named := false
	ast.Inspect(literal, func(node ast.Node) bool {
		if identifier, plain := node.(*ast.Ident); plain {
			switch identifier.Name {
			case "CommandDecl", "PipeDecl":
				named = true
			}
		}
		return true
	})
	return named
}

// readFlag records one flag: its call, and the value of each local name the
// call reads, followed through the locals those values read. A name that
// ranges over a table brings the table. Each local is followed once, so the
// function's own locals bound the walk.
func (r *sourceReader) readFlag(holder string, call *ast.CallExpr, within ast.Node) error {
	// Only the usage argument was taken out, and it always follows the name.
	method := r.flags[call]
	text, err := r.print(call)
	if err != nil {
		return err
	}
	flagName, err := r.print(call.Args[method.name])
	if err != nil {
		return err
	}
	names := newNameUses()
	var followed []*ast.Ident
	pending := []ast.Expr{call}
	for len(pending) > 0 {
		expression := pending[0]
		pending = pending[1:]
		for _, local := range r.collectNames(expression, names) {
			if slices.ContainsFunc(followed, func(known *ast.Ident) bool { return known.Obj == local.Obj }) {
				continue
			}
			followed = append(followed, local)
			for _, value := range valuesGiven(local, within) {
				if _, literal := value.(*ast.FuncLit); literal {
					continue
				}
				printed, err := r.print(value)
				if err != nil {
					return err
				}
				text += "\nwith " + local.Name + " = " + printed
				pending = append(pending, value)
			}
		}
	}
	r.source.declarations = append(r.source.declarations, declaration{
		path: r.source.path, holder: holder, flag: flagName, text: text, spelling: goSpelling(text), names: names,
	})
	return nil
}

// collectNames adds the names node reads to names, and answers those a
// function declares. A name the parser resolved to nothing in this file is
// another file's, or an import. The key of a literal is counted, because a
// field cannot be told from a constant without types. Of a flag-defining call
// only the followed arguments are read.
//
// It calls itself on parts of node only, so the depth of the source bounds it.
func (r *sourceReader) collectNames(node ast.Node, names nameUses) (locals []*ast.Ident) {
	descend := func(part ast.Node) { locals = append(locals, r.collectNames(part, names)...) }
	ast.Inspect(node, func(part ast.Node) bool {
		switch typed := part.(type) {
		case *ast.FuncDecl:
			descend(typed.Type)
			if typed.Body != nil {
				descend(typed.Body)
			}
			return false
		case *ast.Field:
			if typed.Type != nil {
				descend(typed.Type)
			}
			return false
		case *ast.ValueSpec:
			// The names it declares are not names it reads.
			if typed.Type != nil {
				descend(typed.Type)
			}
			for _, value := range typed.Values {
				descend(value)
			}
			return false
		case *ast.CallExpr:
			method, defines := r.flags[typed]
			if !defines {
				return true
			}
			for _, argument := range typed.Args[method.followed:] {
				descend(argument)
			}
			return false
		case *ast.SelectorExpr:
			qualifier, plain := typed.X.(*ast.Ident)
			if plain && qualifier.Obj == nil {
				names.qualified[qualifiedName{qualifier: qualifier.Name, name: typed.Sel.Name}] = true
			}
			descend(typed.X)
			return false
		case *ast.Ident:
			if r.isLocal(typed) {
				locals = append(locals, typed)
				return true
			}
			names.plain[typed.Name] = true
		}
		return true
	})
	return locals
}

// isLocal says whether the parser resolved a name to a declaration inside a
// function of this file.
func (r *sourceReader) isLocal(name *ast.Ident) bool {
	if name.Obj == nil {
		return false
	}
	switch declared := name.Obj.Decl.(type) {
	case *ast.ValueSpec:
		return !r.packageLevel[declared]
	case *ast.FuncDecl, *ast.TypeSpec:
		return false
	}
	return true
}

// valuesGiven answers each expression the function gives a local name: at its
// declaration, in a later assignment, or as the table a loop takes it from.
func valuesGiven(local *ast.Ident, within ast.Node) []ast.Expr {
	var given []ast.Expr
	same := func(expression ast.Expr) bool {
		name, plain := expression.(*ast.Ident)
		return plain && name.Obj != nil && name.Obj == local.Obj
	}
	// one answers the value at index, or all of them when one call gives
	// several names their values.
	one := func(values []ast.Expr, names, index int) []ast.Expr {
		if len(values) == names {
			return values[index : index+1]
		}
		return values
	}
	ast.Inspect(within, func(node ast.Node) bool {
		switch typed := node.(type) {
		case *ast.AssignStmt:
			for index, assigned := range typed.Lhs {
				if same(assigned) {
					given = append(given, one(typed.Rhs, len(typed.Lhs), index)...)
				}
			}
		case *ast.ValueSpec:
			for index, name := range typed.Names {
				if same(name) {
					given = append(given, one(typed.Values, len(typed.Names), index)...)
				}
			}
		case *ast.RangeStmt:
			if same(typed.Key) || same(typed.Value) {
				given = append(given, typed.X)
			}
		}
		return true
	})
	return given
}

// print answers node as Go prints it.
func (r *sourceReader) print(node ast.Node) (string, error) {
	var printed bytes.Buffer
	if err := printer.Fprint(&printed, r.files, node); err != nil {
		return "", fmt.Errorf("print a declaration of %s: %w", r.source.path, err)
	}
	return printed.String(), nil
}

// goSpelling answers the tokens of printed Go, so line breaks, the comma
// before a closing bracket and the quoting of a string compare equal.
func goSpelling(text string) string {
	files := token.NewFileSet()
	var tokens scanner.Scanner
	tokens.Init(files.AddFile("", files.Base(), len(text)), []byte(text), nil, 0)
	var words []string
	for {
		_, kind, literal := tokens.Scan()
		word := kind.String()
		switch {
		case kind == token.STRING:
			word = literal
			if held, err := strconv.Unquote(literal); err == nil {
				word = strconv.Quote(held)
			}
		case kind.IsLiteral():
			word = literal
		}
		closes := kind == token.RPAREN || kind == token.RBRACE || kind == token.RBRACK || kind == token.EOF
		if closes && len(words) > 0 {
			if last := words[len(words)-1]; last == "," || last == ";" {
				words = words[:len(words)-1]
			}
		}
		if kind == token.EOF {
			return strings.Join(words, " ")
		}
		words = append(words, word)
	}
}
