// Design: docs/architecture/plugin/feature-gates.md -- a registration declares what it carries, in its own package and in the one it reads from
// Related: registration_values.go -- the initializer graph one package's registrations are followed through
// Related: enumeration.go -- the const-block and literal judgement this credit feeds
// Related: package_judge.go -- the package this credit is read for

package archenumeration

import (
	"go/ast"
	"go/token"
	"maps"
	pathpkg "path"
	"strconv"
	"strings"

	repoinventory "github.com/ze-software/ze/internal/le/repo/inventory"
)

// moduleImportPrefix opens the import path of every package of this module.
// What follows it is the package's repository-relative directory.
const moduleImportPrefix = "github.com/ze-software/ze/"

// registrationCredit is what the registrations of one package declare.
type registrationCredit struct {
	// pkg is the name the package's files declare.
	pkg string
	// constants holds the package's own constants a registration carries.
	constants map[*ast.Ident]bool
	// lists holds the literals a registrar reaches through a package variable.
	// Each one declares what the same literal written inside the registration
	// would. A literal in a function body, or in a call nothing follows, is not
	// reached, so it stays judged.
	lists map[*ast.CompositeLit]bool
	// handed holds the constants of other packages a registration carries.
	handed map[handedConstant]bool
}

// handedConstant names a constant one package reads from another and hands to
// a registrar.
type handedConstant struct {
	// dir is the declaring package's repository-relative directory.
	dir string
	// pkg is the package name the selector spells. It is empty when the import
	// carries an alias, because the alias already decides which import is meant.
	pkg  string
	name string
}

// copiedConstant is one constant of a const block that no registration of its
// own package carries.
type copiedConstant struct {
	name  string
	value ast.Expr
}

// packageCredit answers what the registrations of one parsed package declare,
// following named initializers and append operands across files. Exact lexical
// identities keep shadows and unknown bindings from borrowing another
// declaration's initializer. graph answers those identities. A package that
// registers nothing and declares no corpus has nothing to follow, so it never
// asks for them.
//
// This is the const form of the declaration rule. `const
// codeOSPFRouterIDMissing = "doctor-ospf-router-id-missing"` is where that
// diagnostic code comes from, because `CodeMeta{Code: codeOSPFRouterIDMissing}`
// carries the const itself into the registry. Asking the author to derive it
// from the registry asks them to derive it from itself.
//
// A declaring symbol reaches its const block the same way. `command.Verbs`
// takes no registrar call, and the thirteen `VerbShow`-style constants it keys
// on are the spellings it is built from, so the map that uses them is what says
// the const block is their declaration. It credits no list: the symbol itself
// is excused for its own corpus alone, and a list it names may copy another.
func packageCredit(files []*ast.File, declaring map[string]bool, graph func() *registrationValueGraph) registrationCredit {
	var registrars, owners []registrationExpression
	for _, file := range files {
		for _, decl := range file.Decls {
			registrars = append(registrars, registrarRoots(file, decl)...)
			owners = append(owners, ownerRoots(file, decl, declaring)...)
		}
	}
	var credit registrationCredit
	if len(registrars)+len(owners) > 0 {
		credit = graph().follow(registrars)
		owned := graph().follow(owners)
		maps.Copy(credit.constants, owned.constants)
		maps.Copy(credit.handed, owned.handed)
	}
	if len(files) > 0 {
		credit.pkg = files[0].Name.Name
	}
	return credit
}

// ownerRoots seeds the symbols a corpus names as its declaration.
func ownerRoots(file *ast.File, decl ast.Decl, declaring map[string]bool) []registrationExpression {
	var roots []registrationExpression
	if group, grouped := decl.(*ast.GenDecl); grouped {
		for _, spec := range group.Specs {
			if value, named := spec.(*ast.ValueSpec); named {
				for _, name := range value.Names {
					if declaring[name.Name] {
						roots = append(roots, registrationExpression{expression: name, file: file})
					}
				}
			}
		}
	}
	return roots
}

// registrarRoots seeds complete registrar arguments and the separately
// recognized Registration-typed literals. That literal convention remains valid
// even inside an otherwise opaque call expression. Name-derived
// assignment/range exclusions do not establish constant credit.
func registrarRoots(file *ast.File, decl ast.Decl) []registrationExpression {
	var roots []registrationExpression
	ast.Inspect(decl, func(node ast.Node) bool {
		switch typed := node.(type) {
		case *ast.CallExpr:
			if isRegistrar(calleeName(typed.Fun)) {
				for _, argument := range typed.Args {
					roots = append(roots, registrationExpression{expression: argument, file: file})
				}
			}
		case *ast.CompositeLit:
			if strings.HasSuffix(calleeName(typed.Type), registrationSuffix) {
				roots = append(roots, registrationExpression{expression: typed, file: file})
			}
		}
		return true
	})
	return roots
}

// follow keeps unresolved expressions opaque and follows each declaration
// identity at most once, bounding aliases and cycles by the parsed package.
func (values *registrationValueGraph) follow(roots []registrationExpression) registrationCredit {
	credit := registrationCredit{
		constants: map[*ast.Ident]bool{},
		lists:     map[*ast.CompositeLit]bool{},
		handed:    map[handedConstant]bool{},
	}
	seen := map[*repoinventory.ParsedBinding]bool{}
	pending := append([]registrationExpression(nil), roots...)
	for len(pending) > 0 {
		last := len(pending) - 1
		source := pending[last]
		pending = pending[:last]
		switch typed := source.expression.(type) {
		case *ast.Ident:
			binding, known := values.bindings.Binding(source.file, typed)
			if !known {
				continue
			}
			if binding == nil {
				continue
			}
			if seen[binding] {
				continue
			}
			seen[binding] = true
			if values.written[binding] {
				continue
			}
			if binding.Kind() == repoinventory.ParsedBindingConstant {
				if binding.Package() {
					credit.constants[binding.Ident()] = true
				}
			}
			for _, initializer := range values.initializers[binding] {
				initializer.listed = binding.Package()
				pending = append(pending, initializer)
			}
		case *ast.SelectorExpr:
			values.hand(credit.handed, source.file, typed)
		case *ast.CompositeLit:
			if source.listed {
				credit.lists[typed] = true
			}
			for _, element := range typed.Elts {
				pending = append(pending, source.part(element))
			}
		case *ast.KeyValueExpr:
			pending = append(pending, source.part(typed.Key), source.part(typed.Value))
		case *ast.CallExpr:
			name, named := typed.Fun.(*ast.Ident)
			if !named {
				continue
			}
			if name.Name != "append" {
				continue
			}
			if !values.builtin(source.file, name) {
				continue
			}
			for _, argument := range typed.Args {
				pending = append(pending, source.part(argument))
			}
		case *ast.ParenExpr:
			pending = append(pending, source.part(typed.X))
		case *ast.IndexExpr:
			// An element read from a container carries what the container's
			// initializer wrote: `MustRegisterOption(options[family])` registers
			// an entry of the options literal. A container the package writes
			// to is withdrawn where its identifier is followed.
			pending = append(pending, source.part(typed.X))
		case *ast.UnaryExpr:
			if typed.Op == token.AND {
				pending = append(pending, source.part(typed.X))
			}
		}
	}
	return credit
}

// hand records the constant a selector reads from another package of this
// module. The declaring package is judged from its own syntax, so the selector
// is kept by name and scan.creditHanded matches it to the declaration.
//
// A selector on a variable reads a field, which names no constant. An import
// with no alias binds the package name its files declare, and this package's
// syntax does not say which import that is. Every import without an alias is
// therefore recorded with the spelled name, and the declaring package answers
// only when its own name is that one.
func (values *registrationValueGraph) hand(handed map[handedConstant]bool, file *ast.File, selector *ast.SelectorExpr) {
	qualifier, named := selector.X.(*ast.Ident)
	if !named {
		return
	}
	binding, known := values.bindings.Binding(file, qualifier)
	if !known {
		for _, imported := range file.Imports {
			if imported.Name != nil {
				continue
			}
			if dir, internal := importedDir(imported); internal {
				handed[handedConstant{dir: dir, pkg: qualifier.Name, name: selector.Sel.Name}] = true
			}
		}
		return
	}
	if binding == nil {
		return
	}
	imported, aliased := binding.Node().(*ast.ImportSpec)
	if !aliased {
		return
	}
	if dir, internal := importedDir(imported); internal {
		handed[handedConstant{dir: dir, name: selector.Sel.Name}] = true
	}
}

// importedDir answers the repository-relative directory an import names, and
// false for a package outside this module.
func importedDir(imported *ast.ImportSpec) (string, bool) {
	path, err := strconv.Unquote(imported.Path.Value)
	if err != nil {
		return "", false
	}
	return strings.CutPrefix(path, moduleImportPrefix)
}

// copies answers the constants of a const block that the package does not
// itself register.
//
// The credit belongs to each CONSTANT, never to the block: a registered name is
// a declaration whatever stands beside it, and an unregistered one stays
// judged, so a block that mixes registered names with a copy of somebody
// else's still reports the copy.
//
// The credit reaches only a corpus whose keys are WrittenWhole. That is what
// keeps a const block of family names a finding while a const block of
// diagnostic codes is not, and the difference is not a preference: a diagnostic
// code enters the registry as the const itself, while a family name enters it
// as an AFI name and a SAFI name that family.MustRegister joins. So
// internal/component/bgp/message/family.go holds four joined strings the
// registry never received, beside a registrar call that takes those same four
// strings to say where they came from, and that call is not their declaration.
func (credit registrationCredit) copies(block *ast.GenDecl) []copiedConstant {
	var copied []copiedConstant
	for _, spec := range block.Specs {
		value, named := spec.(*ast.ValueSpec)
		if !named {
			continue
		}
		for i, name := range value.Names {
			if credit.constants[name] {
				continue
			}
			if i < len(value.Values) {
				copied = append(copied, copiedConstant{name: name.Name, value: value.Values[i]})
			}
		}
	}
	return copied
}

// constantTexts answers the distinct strings the constants hold.
func constantTexts(constants []copiedConstant) []string {
	texts := make([]ast.Node, 0, len(constants))
	for _, constant := range constants {
		texts = append(texts, constant.value)
	}
	return stringConstants(texts...)
}

// creditHanded judges each const block again, without the constants a
// registration in another package carries.
//
// A code two packages share is declared in a package both may import, and the
// one that owns it registers `CodeMeta{Code: configop.CodeX}`. Every package
// has been read when this runs, so the order of the walk does not decide the
// answer. Only the named constant is credited: a constant beside it that
// nothing registers is still a copy.
func (s *scan) creditHanded() {
	// kept reuses the array it filters. A unit is copied to its own place or to
	// an earlier one, so no unit is overwritten before it is read.
	kept := s.candidates[:0]
	for i := range s.candidates {
		unit := &s.candidates[i]
		if len(unit.constants) == 0 {
			kept = append(kept, *unit)
			continue
		}
		dir := pathpkg.Dir(unit.file)
		var copied []copiedConstant
		for _, constant := range unit.constants {
			if s.handed[handedConstant{dir: dir, name: constant.name}] {
				continue
			}
			if s.handed[handedConstant{dir: dir, pkg: unit.pkg, name: constant.name}] {
				continue
			}
			copied = append(copied, constant)
		}
		if len(copied) < len(unit.constants) {
			held := constantTexts(copied)
			group, matched := unit.registry.bestGroup(held)
			if len(matched) < keyThreshold {
				continue
			}
			unit.group, unit.detail = group, unit.registry.detail(group)
			unit.keys, unit.strings = matched, len(held)
		}
		kept = append(kept, *unit)
	}
	s.candidates = kept
}
