// Design: docs/architecture/core-design.md -- a development gate as one le area
//
// Detail: corpus.go -- the key sets a literal is judged against
// Related: corpus_index.go -- those key sets, indexed by key
// Related: package_judge.go -- the packages judged in parallel, one answer each
// Detail: yang_mapping.go -- direct agreement between a marked Go unit and a model leaf
// Detail: doctorcheck.go -- the second finding kind, a check nothing registers
// Detail: report.go -- what the actions answer
//
// Package archenumeration refuses a Go literal that enumerates what a live registry
// already holds. Two declarations of one fact drift, and the reader of the
// second cannot tell which side is wrong (ai/rules/principles.md).
//
// The judgement is syntactic and it is deliberately narrow. One syntactic unit
// is one composite literal, one const block, or one switch statement. A unit
// whose string constants include TWO OR MORE distinct keys of one registry is a
// copy, unless the unit is where the registry gets them. ONE key is never a
// finding, because every mention of a plugin name would be one.
//
// The exclusion attaches to the DECLARING SYMBOL, never to its package. A
// registry's own package holds one symbol that writes the set down, and a
// second list beside it is the copy nothing else in the tree can catch: it is
// the one place both sides of a drift can sit
// (plan/journal/gate-excludes-part-of-its-population.md).
//
// The distinction the gate turns on is not syntactic, so it is not automated: a
// list that states what is ALLOWED is policy and is legitimately written out,
// while a list that states what EXISTS is a copy (internal/le/plugin/imports/
// pluginimports.go states it for its own pluginDirs). A policy list carries an
// exemption marker with a reason, and the marker set is itself accounted for,
// so a marker that suppresses nothing turns the gate red rather than rotting in
// place.
//
// A CLOSED corpus (the YANG enumerations) has a second marker, because its rows
// have a second legitimate answer. Where the Go table carries a fact the model
// does not (a wire value, an IANA number, a kernel name, a handler), the table
// is the declaration and the model is the copy, and what the two owe each other
// is AGREEMENT: a test in the owning package that loads the module, reads the
// enumeration at the leaf the row names, and compares both ways. The gate
// cannot see a test, so the second marker, `gated by TestX` after the
// `enumeration:` word, names it. A gated row
// leaves the findings and stays in the report, so the backlog is visible while
// check stops blocking on it (owner decision, 2026-09-14). The marker is held to
// the same accounting as an exemption, plus two rules of its own: it is honored
// only on a closed-corpus row, because a registry copy derives from the
// registry and no test makes it legitimate, and the test it names must be
// declared in a _test.go of the marked unit's own package. A test in another
// package is spelled with its directory, `gated by internal/component/bgp/config:TestX`,
// because one test name is declared in many packages and each reads its own
// table. The gate verifies that the test is declared there and nothing more:
// whether it reads the leaf the row names is what a reader checks. A yang
// directive on the vocabulary instead makes the gate itself compare both sets.

package archenumeration

import (
	"errors"
	"fmt"
	"go/ast"
	"go/token"
	"io/fs"
	"maps"
	"os"
	pathpkg "path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/le/population"
)

// scanFloor is the least non-test Go files the walk must read before the gate
// believes it saw the product tree. This checkout carried 4976 on 2026-09-14,
// so the floor fires on a tree that was never read rather than on one that
// shrank (ai/rules/evidence.md).
const scanFloor = 2000

// keyThreshold is the least distinct keys of one registry that make a unit a
// copy of it. One key is a mention; two is a set being written down again.
const keyThreshold = 2

// ErrShortScan names a walk that read fewer files than the floor.
var ErrShortScan = errors.New("the walk read fewer Go files than the floor")

// markerWord opens every marker, so a file that does not hold it carries none.
const markerWord = "enumeration:"

// markerRe matches the two inline markers. What follows the word is what makes
// the marker mean something: the reason in parentheses after `exempt`, which
// markerReason reads, or the test name after `gated by`, which markerTest
// reads. A marker with neither suppresses nothing.
var markerRe = regexp.MustCompile(markerWord + `\s*(exempt|gated by)`)

// markerWordGated is the submatch markerRe answers for a gated marker.
const markerWordGated = "gated by"

// markerTestRe reads the test a gated marker opens with: a Go test name, which
// is `Test` followed by an identifier, and before it an optional package
// directory and a colon. A bare name is checked against the _test.go files of
// the marked unit's own package; a spelled one, `internal/component/bgp/config:TestX`,
// against the directory it names, relative to the checkout.
var markerTestRe = regexp.MustCompile(`^\s*(?:([A-Za-z0-9_./-]+):)?(Test[A-Za-z0-9_]*)\b`)

// productRoots are the directories holding the Go the gate judges, relative to
// the checkout.
//
// This list is POLICY by the same test the gate applies to every other list: it
// states where product Go is ALLOWED to live, which no registry holds. A list
// derived from the tree would agree with whatever the tree contains, and would
// stop being a gate.
func productRoots() []string { return []string{"internal", "cmd", "pkg"} }

// Check walks roots under tree and answers every literal that restates one of
// corpora, plus every exemption marker that excuses nothing.
//
// fileFloor is a parameter rather than a constant because a fixture tree holds
// a handful of files: the action passes scanFloor and a test over testdata
// passes 0.
func Check(tree string, roots []string, corpora []Corpus, fileFloor int) (Findings, error) {
	return checkBeside(tree, roots, corpora, fileFloor, nil)
}

// checkBeside is Check over a tree whose compiled YANG files have been proved
// (verifiedYANGGlue). Each of those files is read for the floor and not judged.
func checkBeside(tree string, roots []string, corpora []Corpus, fileFloor int, glue map[string]bool) (Findings, error) {
	walked := newScan(corpora)
	walked.glue = glue
	for _, root := range roots {
		if err := walked.walk(tree, filepath.Join(tree, filepath.FromSlash(root))); err != nil {
			return nil, err
		}
	}
	if walked.read < fileFloor {
		return nil, fmt.Errorf("%w: %d non-test Go files under %s, below the floor of %d: this tree was not read",
			ErrShortScan, walked.read, tree, fileFloor)
	}
	if err := walked.judge(tree); err != nil {
		return nil, err
	}
	return walked.findings()
}

// scan is the state one walk accumulates: the files it read, the candidate
// copies it found, and the markers it must account for.
type scan struct {
	corpora []*indexedCorpus
	// keys holds every key a unit can be judged a copy by, whatever its corpus.
	keys map[string]bool
	// glue holds the compiled YANG files their producer check proved, by
	// repository-relative path. Each one IS the schema the YANG corpus is read
	// from, so the walk counts it as read and does not judge it.
	glue map[string]bool
	read int
	// files holds the walk's non-test Go files, by package directory. The
	// judgement is per PACKAGE rather than per file, because a const block is
	// declared in one file and registered in another: internal/plugins/ospf
	// declares its diagnostic codes in doctor.go and registers them in
	// register.go.
	files map[string][]string
	// testFiles holds the walk's _test.go files. They are read for the functions
	// they declare, once the walk has met its floor.
	testFiles []string
	// verdicts holds what every package answered, in path order.
	verdicts
	// inFile holds the candidates of each file, once every package has answered.
	// One unit encloses or excuses another only within a file. Each one points
	// into verdicts.candidates, which nothing changes after judge has filled this.
	inFile map[string][]*candidate
	// matched holds the markers that suppressed a unit, which is what tells a
	// dead marker apart from a live one.
	matched map[string]bool
	// tests holds every test function a _test.go under the walked roots
	// declares, keyed by testKey: the package directory AND the name. A gated
	// marker is checked against the tests of one package, because one name is
	// declared in many: TestParsedNamesMatchTheModel reads traffic's table in
	// internal/component/traffic and firewall's in internal/component/firewall,
	// and keyed on the name alone, deleting one left its rows gated by the other.
	tests map[string]bool
}

func newScan(corpora []Corpus) *scan {
	indexed, keys := indexCorpora(corpora)
	return &scan{
		corpora:  indexed,
		keys:     keys,
		files:    map[string][]string{},
		verdicts: newVerdicts(),
		inFile:   map[string][]*candidate{},
		matched:  map[string]bool{},
		tests:    map[string]bool{},
	}
}

// markerSite is one marker: where it stands, and what its author wrote after
// it. An exemption carries its reason; a gated marker carries the test that
// proves the agreement, and gated says which of the two this is.
type markerSite struct {
	file   string
	line   int
	reason string
	gated  bool
	test   string
}

// candidate is one syntactic unit holding two or more keys of one group, before
// the exemption markers and the enclosing-unit filter have had their say.
//
// It carries the unit's extent twice, and the two are not interchangeable. from
// and to are token positions, which is what the enclosing-unit filter compares:
// two literals can open and close on one line, and a line range cannot tell one
// from the other, so a line-based filter reported both. start and end are lines,
// which is what a reader is given and what an exemption marker is matched
// against.
type candidate struct {
	file   string
	symbol string
	from   token.Pos
	to     token.Pos
	start  int
	end    int
	corpus string
	// closed says the corpus is a closed enumeration, which is the one kind of
	// row a gated marker is honored on.
	closed bool
	mapped bool // An explicit YANG check owns this unit's closed-corpus verdict.
	group  string
	detail string
	keys   []string
	// strings is how many distinct string constants the whole unit holds. The
	// flat-corpus rule is a ratio against this, and a reader is given both
	// numbers for the same reason.
	strings int
	// constants, registry and pkg are set on a const block judged against a
	// WrittenWhole corpus: the constants its package does not register, the
	// corpus, and the package name. creditHanded reads them once every package
	// is known, because another package can be the one that registers them.
	constants []copiedConstant
	registry  *indexedCorpus
	pkg       string
}

// walk collects the Go files under root, and counts the ones that are not
// tests.
//
// A root the tree does not carry is passed over, because a fixture tree holds
// only the roots its case needs. Every other stat failure stops the run: a walk
// that ended early answers the same "no findings" a clean tree answers.
func (s *scan) walk(tree, root string) error {
	info, err := os.Stat(root)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return fmt.Errorf("stat the scan root %s: %w", root, err)
	case !info.IsDir():
		return fmt.Errorf("the scan root %s is not a directory", root)
	}

	return filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("reading %s: %w", path, err)
		}
		if entry.IsDir() {
			if skipDir(entry.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		rel, relErr := filepath.Rel(tree, path)
		if relErr != nil {
			return relErr
		}
		slashed := filepath.ToSlash(rel)
		pkgDir := pathpkg.Dir(slashed)
		if strings.HasSuffix(path, "_test.go") {
			s.testFiles = append(s.testFiles, slashed)
			return nil
		}
		s.read++
		if s.glue[slashed] {
			return nil
		}
		s.files[pkgDir] = append(s.files[pkgDir], slashed)
		return nil
	})
}

// testKey names one test in one package, which is the spelling a
// cross-package gated marker uses.
func testKey(pkgDir, name string) string {
	return pkgDir + ":" + name
}

// skipDir answers the directories a product walk never enters. Generated
// dependencies, test fixtures and tool state are not the product's Go.
func skipDir(name string) bool {
	if strings.HasPrefix(name, ".") {
		return true
	}
	return name == "vendor" || name == "testdata"
}

// declaringSymbols answers the top-level symbols of pkgDir that WRITE a
// corpus's set down, so packageCredit can read the const names those symbols
// use.
func (s *scan) declaringSymbols(pkgDir string) map[string]bool {
	symbols := map[string]bool{}
	for _, corpus := range s.corpora {
		for _, site := range corpus.Declarations {
			if site.Package != pkgDir {
				continue
			}
			symbols[site.Symbol] = true
		}
	}
	return symbols
}

// readMarkers records every marker in one file. A marker that carries nothing
// after its word is reported where it stands, because it asks the next reader
// to take the exemption, or the agreement, on trust.
func (p *packageJudge) readMarkers(fset *token.FileSet, file *ast.File, rel string) []yangDirective {
	var directives []yangDirective
	for _, group := range file.Comments {
		for _, comment := range group.List {
			// Only a directive at the start of a line comment makes a mapping.
			// Documentation that quotes the spelling must not bind a Go unit.
			if path, ok := yangMarkerPath(comment.Text); ok {
				directives = append(directives, yangDirective{path: path, comment: comment, group: group})
				continue
			}
			found := markerRe.FindStringSubmatchIndex(comment.Text)
			if found == nil {
				continue
			}
			line := fset.Position(comment.Pos()).Line
			tail := comment.Text[found[1]:]
			if comment.Text[found[2]:found[3]] == markerWordGated {
				p.readGatedMarker(rel, line, tail)
				continue
			}
			reason := markerReason(tail)
			if reason == "" {
				p.walkFound = append(p.walkFound, Finding{
					Kind:   KindMarker,
					File:   rel,
					Line:   line,
					Detail: "the marker states no reason, so it suppresses nothing: write the reason in parentheses after it",
				})
				continue
			}
			p.markers[markerKey(rel, line)] = markerSite{file: rel, line: line, reason: reason}
		}
	}
	return directives
}

// readGatedMarker records one gated marker, or reports it where it stands when
// the name after `gated by` is not a Go test declared in the package it is
// checked against.
//
// Every _test.go under the roots is read before any package is judged
// (scan.readTests), so scan.tests is complete here. A bare name is checked in
// the marked unit's own package directory; a spelled `dir:TestX` in the
// directory it names. A marker naming a test that package does not declare
// gates nothing: the row it stands on stays a finding, and the marker is
// reported beside it naming what it asked for and where it looked.
func (p *packageJudge) readGatedMarker(rel string, line int, tail string) {
	dir, test := markerTest(tail)
	if test == "" {
		p.walkFound = append(p.walkFound, Finding{
			Kind:   KindMarker,
			File:   rel,
			Line:   line,
			Detail: "the marker names no Go test, so it gates nothing: write `enumeration: gated by TestX`, where TestX reads the enumeration at the leaf the row names, or `gated by <dir>:TestX` when TestX is declared in another package",
		})
		return
	}
	reference := test
	if dir == "" {
		dir = pathpkg.Dir(rel)
	} else {
		reference = testKey(dir, test)
	}
	if !p.scan.tests[testKey(dir, test)] {
		p.walkFound = append(p.walkFound, Finding{
			Kind:   KindMarker,
			File:   rel,
			Line:   line,
			Detail: "the marker names " + test + ", which no _test.go in " + dir + " declares, so it gates nothing: a test in another package is spelled `gated by <dir>:" + test + "`",
		})
		return
	}
	p.markers[markerKey(rel, line)] = markerSite{file: rel, line: line, gated: true, test: reference}
}

// markerTest answers the package directory and the test name a gated marker
// opens with. The directory is empty when the marker is bare, and the name is
// empty when what follows `gated by` is not the name of a Go test function.
func markerTest(tail string) (dir, name string) {
	match := markerTestRe.FindStringSubmatch(tail)
	if match == nil {
		return "", ""
	}
	return match[1], match[2]
}

// markerReason answers the parenthesised reason that follows a marker, or the
// empty string when the author gave none. Copied in shape from
// internal/le/doc/check/citation.go, which requires a reason for the same
// reason: the reason is the whole value of an exception.
func markerReason(tail string) string {
	open := strings.IndexByte(tail, '(')
	if open < 0 {
		return ""
	}
	closing := strings.IndexByte(tail[open+1:], ')')
	if closing < 0 {
		return ""
	}
	return strings.TrimSpace(tail[open+1 : open+1+closing])
}

func markerKey(rel string, line int) string {
	return rel + ":" + strconv.Itoa(line)
}

// declSymbol names the top-level declaration a unit was found in, so a finding
// tells the reader which symbol to open.
func declSymbol(decl ast.Decl) string {
	switch typed := decl.(type) {
	case *ast.FuncDecl:
		return typed.Name.Name
	case *ast.GenDecl:
		for _, spec := range typed.Specs {
			switch named := spec.(type) {
			case *ast.ValueSpec:
				if len(named.Names) > 0 {
					return named.Names[0].Name
				}
			case *ast.TypeSpec:
				return named.Name.Name
			}
		}
	}
	return "(file scope)"
}

// scanDecl judges every syntactic unit inside one declaration, apart from the
// units that DECLARE what a registry then holds. A const block is judged
// without the constants its package registers (registrationCredit.copies).
//
// The symbol that BUILDS a registry writes its keys out once, and that once is
// the declaration, so it is not judged against its own corpus. Every other
// symbol of the same package is, because a second declaration beside the first
// is a copy wherever it stands
// (plan/journal/gate-excludes-part-of-its-population.md).
func (p *packageJudge) scanDecl(fset *token.FileSet, rel string, decl ast.Decl, mapped map[ast.Node]bool, credit registrationCredit) {
	positions := p.scan.keyPositions(decl)
	if len(positions) < keyThreshold {
		return
	}
	pkgDir, symbol := pathpkg.Dir(rel), declSymbol(decl)
	declared := declarationRanges(decl)
	ast.Inspect(decl, func(node ast.Node) bool {
		if node == nil {
			return false
		}
		if !isUnit(node) {
			return true
		}
		if !spellsACopy(positions, node) {
			return false
		}
		if within(declared, node) {
			// The subtree is skipped rather than passed over, because the keys
			// of a declaration sit in a field of it: the Dependencies slice of
			// a Registration is a nested literal of its own.
			return false
		}
		if literal, composite := node.(*ast.CompositeLit); composite {
			if credit.lists[literal] {
				// Each nested literal the registrar reaches is listed too, so
				// the walk goes on and judges the ones it does not reach.
				return true
			}
		}
		keys := stringConstants(node)
		if len(keys) < keyThreshold {
			return true
		}
		unregistered := keys
		var constants []copiedConstant
		if block, grouped := node.(*ast.GenDecl); grouped {
			constants = credit.copies(block)
			unregistered = constantTexts(constants)
		}
		start := fset.Position(node.Pos()).Line
		end := fset.Position(node.End()).Line
		for _, corpus := range p.scan.corpora {
			if corpus.declares(pkgDir, symbol) {
				continue
			}
			held := keys
			if corpus.WrittenWhole {
				held = unregistered
			}
			group, matched := corpus.bestGroup(held)
			if len(matched) < keyThreshold {
				continue
			}
			unit := candidate{
				file: rel, symbol: symbol,
				from: node.Pos(), to: node.End(), start: start, end: end,
				corpus: corpus.Name, closed: corpus.Closed, mapped: mapped[node] && corpus.Closed,
				group: group, detail: corpus.detail(group),
				keys: matched, strings: len(held),
			}
			if corpus.WrittenWhole {
				unit.constants, unit.registry, unit.pkg = constants, corpus, credit.pkg
			}
			p.candidates = append(p.candidates, unit)
		}
		return true
	})
}

// registrarPrefix is how this repository spells a call that FEEDS a registry.
// Register, RegisterBuiltinFamilies, MustRegisterLocalData: the verb is the
// convention, and the convention is what makes the call findable without a list
// of registrar names here. A registrar that panics instead of returning an
// error carries mustPrefix in front of the verb, so isRegistrar reads the verb
// after it.
const registrarPrefix = "Register"

// mustPrefix is the prefix of a registrar that panics on a refused
// registration: kernelcap.MustRegisterOption, command.MustRegisterLocalData.
const mustPrefix = "Must"

// isRegistrar reports whether a call of that name feeds a registry: its name
// begins with Register, after an optional Must.
func isRegistrar(name string) bool {
	return strings.HasPrefix(strings.TrimPrefix(name, mustPrefix), registrarPrefix)
}

// registrationSuffix is how this repository spells the TYPE of a value a
// registrar takes: registry.Registration, and every sibling named for the same
// job.
const registrationSuffix = "Registration"

// posRange is one half-open source range, used to mark the parts of a
// declaration the judgement does not enter.
type posRange struct {
	start token.Pos
	end   token.Pos
}

// declarationRanges answers the parts of decl that DECLARE a fact to a registry
// rather than read one back.
//
// This is the distinction the whole gate turns on, in its second form. A list
// that states what EXISTS is a copy; a list that CREATES what exists is the one
// declaration the copies are copies of. `registry.Registration{Name: "bgp-rpki-
// decorator", Dependencies: []string{"bgp", "bgp-rpki"}}` names three plugins
// and is not a copy of the plugin registry: it is how two of those three edges
// enter it. Flagging it would ask an author to derive a fact from the registry
// they are in the middle of populating.
//
// Four shapes carry it, and a declaration site needs only one of them. The
// value is built where it is registered, so the literal is an argument of a
// call isRegistrar recognizes. The value is built into a local first
// and that local is registered, which is what rpki_decorator and every doctor
// check do. The values are written into a range clause and registered one by
// one in its body, which is how a package registers its diagnostic codes. Or
// the value outlives the function that registers it, in which case only its
// TYPE says what it is for, and the type is named for registration.
//
// An exemption marker would be the wrong tool here, and deliberately is not
// used: a marker records a violation somebody decided to live with, and a
// declaration is not a violation.
func declarationRanges(decl ast.Decl) []posRange {
	registered := registeredNames(decl)
	var declared []posRange
	ast.Inspect(decl, func(node ast.Node) bool {
		switch typed := node.(type) {
		case *ast.CallExpr:
			if isRegistrar(calleeName(typed.Fun)) {
				declared = append(declared, posRange{start: typed.Pos(), end: typed.End()})
			}
		case *ast.CompositeLit:
			if strings.HasSuffix(calleeName(typed.Type), registrationSuffix) {
				declared = append(declared, posRange{start: typed.Pos(), end: typed.End()})
			}
		case *ast.AssignStmt:
			declared = append(declared, assignedToRegistered(registered, typed.Lhs, typed.Rhs)...)
		case *ast.ValueSpec:
			names := make([]ast.Expr, 0, len(typed.Names))
			for _, name := range typed.Names {
				names = append(names, name)
			}
			declared = append(declared, assignedToRegistered(registered, names, typed.Values)...)
		case *ast.RangeStmt:
			// The fourth shape, and it is the doctor codes: a slice of
			// registrations written into the range clause, each element handed
			// to the registrar in the body.
			if typed.Value == nil {
				return true
			}
			declared = append(declared, assignedToRegistered(registered, []ast.Expr{typed.Value}, []ast.Expr{typed.X})...)
		}
		return true
	})
	return declared
}

// registeredNames answers every variable decl hands to a registrar, by name.
//
// The dataflow this follows is one step long on purpose. A value built into a
// local and registered two lines later is the shape of every doctor check and
// of the plugin registrations; a value that travels further than the
// declaration it is written in is left to the type rule above.
func registeredNames(decl ast.Node) map[string]bool {
	registered := map[string]bool{}
	ast.Inspect(decl, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		if !isRegistrar(calleeName(call.Fun)) {
			return true
		}
		for _, argument := range call.Args {
			if unary, ok := argument.(*ast.UnaryExpr); ok {
				argument = unary.X
			}
			if ident, ok := argument.(*ast.Ident); ok {
				registered[ident.Name] = true
			}
		}
		return true
	})
	return registered
}

// assignedToRegistered answers the ranges of the literals assigned to a name
// that decl then registers.
func assignedToRegistered(registered map[string]bool, names, values []ast.Expr) []posRange {
	if len(names) != len(values) {
		return nil
	}
	var declared []posRange
	for i, name := range names {
		if !writesRegistered(registered, name) {
			continue
		}
		value := values[i]
		if unary, ok := value.(*ast.UnaryExpr); ok {
			value = unary.X
		}
		if literal, ok := value.(*ast.CompositeLit); ok {
			declared = append(declared, posRange{start: literal.Pos(), end: literal.End()})
		}
	}
	return declared
}

// writesRegistered reports whether this assignment target writes into a value
// decl then registers: the variable itself for `checks = ...`, a field of it
// for `reg.DoctorChecks = ...`, an element for `regs[0] = ...`.
//
// A field is as much a declaration as the variable is. `reg.DoctorChecks =
// []registry.DoctorCheckDef{{Codes: []string{"doctor-as112-port-unavailable"}}}`
// at internal/plugins/as112/register.go:143 is how that code enters the
// registry, and reading only an identifier here reported as112 and geodns for
// restating the codes their own checks emit.
func writesRegistered(registered map[string]bool, name ast.Expr) bool {
	switch typed := name.(type) {
	case *ast.Ident:
		return registered[typed.Name]
	case *ast.SelectorExpr:
		return writesRegistered(registered, typed.X)
	case *ast.IndexExpr:
		return writesRegistered(registered, typed.X)
	case *ast.StarExpr:
		return writesRegistered(registered, typed.X)
	}
	return false
}

// calleeName answers the name an expression is written as, without its package
// qualifier: `registry.Register` answers `Register`. An expression that is not a
// name answers the empty string, which matches no prefix and no suffix.
func calleeName(expr ast.Expr) string {
	switch typed := expr.(type) {
	case *ast.Ident:
		return typed.Name
	case *ast.SelectorExpr:
		return typed.Sel.Name
	case *ast.IndexExpr:
		return calleeName(typed.X)
	case *ast.StarExpr:
		return calleeName(typed.X)
	}
	return ""
}

// within reports whether node sits inside one of the declaration ranges.
func within(declared []posRange, node ast.Node) bool {
	for _, area := range declared {
		if node.Pos() >= area.start && node.End() <= area.end {
			return true
		}
	}
	return false
}

// detail says what this unit did, in the words the corpus can support.
//
// A registry corpus knows which side is the declaration, so the row names it:
// the registry holds the set and the literal restates it. A CLOSED corpus does
// not know. internal/component/ike/ipsec/types.go names the twelve ESP
// encryption algorithms and so does ze-ipsec-conf.yang, and which of the two
// the other should derive from is a design question this gate cannot answer.
// So the row states the fact it is sure of, that two declarations of one set
// must agree, and leaves the direction to whoever repairs it.
func (c Corpus) detail(group string) string {
	if c.Closed {
		return holdsEveryValue + group + ", so the two must agree"
	}
	return "restates " + group
}

// holdsEveryValue opens every closed-corpus row, gated or not, so a reader
// greps one phrase for both.
const holdsEveryValue = "holds every value of "

// gatedDetail says what a gated row did and which test proves the agreement.
func gatedDetail(group, test string) string {
	return holdsEveryValue + group + ", gated by " + test
}

// isUnit reports whether node is one of the three shapes that write a set down:
// a composite literal, a const block, or a switch statement.
func isUnit(node ast.Node) bool {
	switch typed := node.(type) {
	case *ast.CompositeLit, *ast.SwitchStmt:
		return true
	case *ast.GenDecl:
		return typed.Tok == token.CONST
	}
	return false
}

// stringConstants answers the distinct string constants written inside nodes.
func stringConstants(nodes ...ast.Node) []string {
	seen := map[string]bool{}
	for _, node := range nodes {
		ast.Inspect(node, func(inner ast.Node) bool {
			lit, ok := inner.(*ast.BasicLit)
			if !ok {
				return true
			}
			if lit.Kind != token.STRING {
				return true
			}
			value, err := strconv.Unquote(lit.Value)
			if err != nil {
				// The file parsed, so a literal that will not unquote is a form the
				// standard library added rather than a defect to report here.
				return true
			}
			if value != "" {
				seen[value] = true
			}
			return true
		})
	}
	keys := make([]string, 0, len(seen))
	for key := range seen {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

// closedGroupKeysMin is the least values a closed enumeration must hold before
// a literal covering all of them means anything. A two-value enumeration is
// covered by any code that names the same two domain words, and `true`/`false`,
// `in`/`out` and `ipv4`/`ipv6` are each an enumeration somewhere in the model.
const closedGroupKeysMin = 3

// flatKeyShareMin is the least share, in percent, of a literal's strings that
// must be registry keys before the literal is judged to be MADE of them.
//
// It is the mirror of the rule above. A closed enumeration has a set to cover,
// so a copy covers it. A registry has no set small enough to cover, so the
// measure runs the other way: a transcription is a literal made of registry
// keys, and a coincidence is a literal about something else that happens to
// hold two of them. internal/core/portname/services_table.go holds 4954 IANA
// service names, six of which are also plugin names, and it is a table of
// service names.
//
// The number is measured rather than chosen. Over this checkout on 2026-09-14,
// one string in ten loses three literals that ARE copies (internal/component/
// cli/model.go:247, internal/component/config/validate_sections.go:230,
// internal/le/yang/migration/commands.go:24, each naming two or three registry
// keys inside a longer legitimate list). One string in twelve loses none of
// them and still drops fourteen literals whose share is under it.
const flatKeyShareMin = 8

// findings turns the candidates into the answer: the innermost unit for each
// copied set, minus what an exemption marker excuses, with each unit a gated
// marker covers moved to a gated row, plus every marker that excused nothing.
//
// A gated marker on a FLAT-corpus unit is the one place a marker matches a
// unit and the unit stays a finding: a copy of a registry is not made
// legitimate by a test, because the registry is the declaration and the copy
// derives from it. The marker is counted as matched so the dead-marker
// accounting does not report it a second time. It is reported as misused only
// when it gated NO closed unit, because one unit can be both: a table can hold
// every value of an enumeration and two words that are also registry keys, and
// the marker on it does its job on the first while the second stays the finding
// it was. Such a table takes a yang directive for the enumeration and an exempt
// marker, on the line above the unit, for the words.
func (s *scan) findings() (Findings, error) {
	found := s.walkFound
	gates := map[string]bool{}
	misused := map[string]markerSite{}
	for _, unit := range s.innermost() {
		if unit.mapped {
			continue
		}
		key, excused := s.excuse(unit)
		if !excused {
			found = append(found, unit.finding())
			continue
		}
		s.matched[key] = true
		site := s.markers[key]
		if !site.gated {
			continue
		}
		if unit.closed {
			gates[key] = true
			found = append(found, unit.gatedRow(site.test))
			continue
		}
		found = append(found, unit.finding())
		misused[key] = site
	}
	for _, key := range slices.Sorted(maps.Keys(misused)) {
		if gates[key] {
			continue
		}
		site := misused[key]
		found = append(found, Finding{
			Kind:   KindMarker,
			File:   site.file,
			Line:   site.line,
			Detail: "a gated marker excuses a copy of a registry; derive the set instead",
		})
	}

	dead, err := s.deadMarkers()
	if err != nil {
		return nil, err
	}
	found = append(found, dead...)
	found.sort()
	return found, nil
}

// finding is the row a unit answers when nothing excuses it.
func (c candidate) finding() Finding {
	return Finding{
		Kind:    KindLiteral,
		File:    c.file,
		Line:    c.start,
		Symbol:  c.symbol,
		Corpus:  c.corpus,
		Keys:    c.keys,
		Strings: c.strings,
		Detail:  c.detail,
	}
}

// gatedRow is the row a closed-corpus unit answers when a gated marker names
// the test that proves its agreement with the model. It carries the same keys
// as the finding it replaces, so a reader of the JSON sees what was gated.
func (c candidate) gatedRow(test string) Finding {
	return Finding{
		Kind:    KindGated,
		File:    c.file,
		Line:    c.start,
		Symbol:  c.symbol,
		Corpus:  c.corpus,
		Keys:    c.keys,
		Strings: c.strings,
		Detail:  gatedDetail(c.group, test),
	}
}

// innermost drops a candidate that encloses another candidate for the same set
// in the same file. The reader wants the literal, not the function around it.
func (s *scan) innermost() []*candidate {
	kept := make([]*candidate, 0, len(s.candidates))
	for i := range s.candidates {
		unit := &s.candidates[i]
		if s.encloses(unit) {
			continue
		}
		kept = append(kept, unit)
	}
	return kept
}

// encloses reports whether another candidate for the same set sits strictly
// inside this one.
//
// The comparison is on token positions rather than lines. `Section{Entries:
// []Entry{...}}` written on one line is two literals with one line range, and
// on lines neither encloses the other, so both were reported for one copy.
func (s *scan) encloses(outer *candidate) bool {
	for _, inner := range s.inFile[outer.file] {
		if inner.corpus != outer.corpus {
			continue
		}
		if inner.group != outer.group {
			continue
		}
		if inner.from < outer.from || inner.to > outer.to {
			continue
		}
		if inner.from > outer.from || inner.to < outer.to {
			return true
		}
	}
	return false
}

// excuse answers the marker that suppresses this unit, if one does. A marker
// counts when it stands on the unit, inside it, or on the line above it.
//
// A marker on a TABLE also excuses the rows of that table. The author marks the
// literal they can see, and the walker is what split it into an outer literal
// and one inner literal for each row: asking for a marker above every row would
// be asking the author to write the walker's decomposition out by hand.
func (s *scan) excuse(unit *candidate) (string, bool) {
	if key, found := s.markerBetween(unit.file, unit.start-1, unit.end); found {
		return key, true
	}
	for _, outer := range s.inFile[unit.file] {
		if outer.corpus != unit.corpus {
			continue
		}
		if outer.group != unit.group {
			continue
		}
		if outer.from > unit.from || outer.to < unit.to {
			continue
		}
		if key, found := s.markerBetween(unit.file, outer.start-1, outer.end); found {
			return key, true
		}
	}
	return "", false
}

// markerBetween answers the first marker standing on a line of the range.
func (s *scan) markerBetween(file string, first, last int) (string, bool) {
	for line := first; line <= last; line++ {
		key := markerKey(file, line)
		if _, found := s.markers[key]; found {
			return key, true
		}
	}
	return "", false
}

// deadMarkers accounts for every marker, exempt or gated, against the units it
// suppressed.
//
// A marker that suppresses nothing is not untidiness. It states that some
// literal at that place is legitimately written out, or that some table's
// agreement with the model is proved, and it keeps stating it for whatever
// code arrives there next, with nobody having judged it.
func (s *scan) deadMarkers() (Findings, error) {
	reasons := make(map[string]string, len(s.markers))
	for key, site := range s.markers {
		if site.gated {
			reasons[key] = markerWordGated + " " + site.test
			continue
		}
		reasons[key] = site.reason
	}
	coverage, err := population.Exemptions("enumeration markers", reasons, s.matched)
	if err != nil {
		return nil, err
	}
	dead := make(Findings, 0, len(coverage.Unexcused))
	for _, key := range coverage.Unexcused {
		site := s.markers[key]
		dead = append(dead, Finding{
			Kind:   KindMarker,
			File:   site.file,
			Line:   site.line,
			Detail: "the marker suppresses nothing in the tree the walk read: delete it, or move it to the literal it was written for",
		})
	}
	return dead, nil
}
