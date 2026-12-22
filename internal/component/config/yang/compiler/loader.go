// Design: docs/architecture/config/yang-config-design.md — YANG schema handling
// Related: refine.go -- the refine statements process applies after goyang resolved the uses
// RFC: standards/rfc/short/rfc7950.md -- Sections 5.1 and 6.3.1, extension prefix resolution
//
// Package yang provides YANG schema loading and validation for ze.
package compiler

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/openconfig/goyang/pkg/yang"

	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/model"
)

// Loader collects YANG modules before resolution. It holds the loading
// operations and one transition, Resolve; every read of the module set is a
// method of Resolved, which only a successful Resolve produces, so no caller
// can read a module set whose checks failed or never ran. Not safe for
// concurrent use.
type Loader struct {
	modules *sourcedModules
}

// ErrLoaderResolved marks a load or a second Resolve on a Loader that Resolve
// already ran on. The Resolved that Resolve returned shares the loader's module
// set, so a module added afterwards would reach readers unchecked.
var ErrLoaderResolved = errors.New("YANG loader already resolved")

// rawResolved holds a checked compiler intermediate. It never reaches a schema reader.
type rawResolved struct {
	modules *sourcedModules
}

func (r *rawResolved) set() *sourcedModules {
	return r.modules
}

// sourcedModules is goyang's module set, keeping the text each module was
// parsed from. goyang's Statement records no block when a statement has no
// substatement, so "refine x;" and "refine x {}" parse alike; the text is
// what tells them apart (statementHasBlock). Not safe for concurrent loads,
// as yang.Modules is not; once Resolve has run, readers share it read-only.
type sourcedModules struct {
	*yang.Modules
	// texts is the text of each module and submodule Parse added, keyed by
	// the module goyang built from it. A file name cannot be the key: two
	// texts parsed under one name would share it, and the second would
	// answer for the first. A module goyang read from disk itself, resolving
	// an import, has no entry.
	texts map[*yang.Module]string
	// judged holds the modules that already passed checkExtensions,
	// checkPatterns and checkStructure when another set holding the same text
	// was resolved, and judgedPatterns every pattern that resolve compiled for
	// them. The three checks skip a judged module (sourceModules), and
	// checkPatterns starts from judgedPatterns, so the Resolved still holds
	// every pattern of its modules. Only the join marks modules judged
	// (markJudged), on the loader that reloads a resolved set beside external
	// modules. Empty on a loader NewLoader built: nothing is judged, so every
	// module is checked.
	judged         map[*yang.Module]bool
	judgedPatterns compiledPatterns
	// refined holds the properties the refine statements gave each entry. The
	// emitter reads it, since the entry's own statement declares none of them.
	refined map[*yang.Entry]model.PropertySet
	// resolved is set by the first Resolve, successful or not. Every load
	// after it is refused, so a Resolved reading this set never sees a module
	// that the checks did not.
	resolved bool
}

// markJudged marks every module and submodule the set holds now as judged,
// with patterns the compiled form of every pattern they declare. The caller
// MUST hold the proof that each of them passed the per-module checks: it was
// parsed from the text of a module of a Resolved, and patterns is that
// Resolved's. A module added afterwards is not judged, so the checks judge
// it.
func (m *sourcedModules) markJudged(patterns compiledPatterns) {
	m.judged = m.held()
	m.judgedPatterns = patterns
}

// refuseLoad answers ErrLoaderResolved once Resolve has run.
func (m *sourcedModules) refuseLoad() error {
	if m.resolved {
		return ErrLoaderResolved
	}
	return nil
}

// Parse parses data into the module set, then binds every module and
// submodule that parse added to data. goyang adds a module before it parses
// the next one in the same text, so a parse that fails part way still binds
// the modules it added.
func (m *sourcedModules) Parse(data, name string) error {
	held := m.held()
	err := m.Modules.Parse(data, name)
	found := false
	for mod := range m.held() {
		if !held[mod] {
			m.texts[mod] = data
			found = true
		}
	}
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("%s: no module or submodule declaration in YANG content", name)
	}
	return nil
}

// held answers every module and submodule in the set. goyang stores a
// revisioned module under two keys, so the set is of modules, not of names.
func (m *sourcedModules) held() map[*yang.Module]bool {
	held := make(map[*yang.Module]bool, len(m.Modules.Modules)+len(m.Modules.SubModules))
	for _, mod := range m.Modules.Modules {
		held[mod] = true
	}
	for _, mod := range m.Modules.SubModules {
		held[mod] = true
	}
	return held
}

// source answers mod and the text it was parsed from. Only this method
// builds a moduleSource, from the binding Parse made, so its text is the
// text of its module and of no other parse.
func (m *sourcedModules) source(mod *yang.Module) moduleSource {
	text, parsed := m.texts[mod]
	return moduleSource{module: mod, text: text, parsed: parsed}
}

// moduleSource is one module or submodule and the text it was parsed from.
// Every statement under module.Source was parsed from text, so a position
// goyang reports for one of them is a position in text.
type moduleSource struct {
	module *yang.Module
	text   string
	// parsed is false for a module goyang read from disk itself, resolving
	// an import: the loader never saw its text, so text is empty, and
	// statementHasBlock refuses to answer rather than read it.
	parsed bool
}

var loaderCreations atomic.Uint64

// LoaderCreations returns the number of text loaders created in this process.
func LoaderCreations() uint64 { return loaderCreations.Load() }

// NewLoader creates a new YANG module loader.
func NewLoader() *Loader {
	loaderCreations.Add(1)
	return &Loader{
		modules: &sourcedModules{Modules: yang.NewModules(), texts: map[*yang.Module]string{}},
	}
}

// AddModuleFromText adds a YANG module from text content.
func (l *Loader) AddModuleFromText(name, content string) error {
	if err := l.modules.refuseLoad(); err != nil {
		return err
	}
	if err := l.modules.Parse(content, name); err != nil {
		return fmt.Errorf("parse YANG: %w", err)
	}
	return nil
}

// AddModuleFromFile adds a YANG module from a file path. The file is read
// here rather than by goyang's Modules.Read, so its text is recorded as every
// parsed module's is.
func (l *Loader) AddModuleFromFile(path string) error {
	if err := l.modules.refuseLoad(); err != nil {
		return err
	}
	data, err := os.ReadFile(path) //nolint:gosec // the caller names the module file to load
	if err != nil {
		return fmt.Errorf("read YANG file %s: %w", path, err)
	}
	if err := l.modules.Parse(string(data), path); err != nil {
		return fmt.Errorf("read YANG file %s: %w", path, err)
	}
	return nil
}

// resolveRaw resolves all module dependencies and imports, then refuses every
// extension statement whose prefix names no imported module, or whose keyword
// names no extension the module behind that prefix declares. The error joins
// every failure, and each undeclared extension wraps ErrUndeclaredExtension.
//
// It also refuses every `pattern` statement compilePattern cannot compile,
// each wrapping ErrUncompilablePattern, every cyclic grouping
// (ErrCyclicGrouping) or cyclic identity base chain (ErrCyclicIdentity) before
// goyang processes the modules (checkPreProcess), and every structure goyang
// accepts and RFC 7950 forbids (checkStructure): an include of a submodule that
// belongs to another module (ErrIncludeBelongsTo), length parts that overlap or descend
// (ErrLengthOrder), an enum restriction that departs from its base type
// (ErrEnumRestriction), a non-YANG statement under an extension
// (ErrExtensionSubstatement). Qualified leafrefs are checked after linking.
//
// Processing judges the whole set. The extension, pattern and structure
// checks judge each module not already marked by the external join.
//
// It answers the intermediate only when every check passed, and no value
// otherwise. It runs once: afterwards, successful or not, every load and every
// further Resolve on l returns ErrLoaderResolved.
func (l *Loader) resolveRaw() (*rawResolved, error) {
	if err := l.modules.refuseLoad(); err != nil {
		return nil, err
	}
	l.modules.resolved = true
	processErr := l.process()
	if errors.Is(processErr, ErrCyclicGrouping) {
		return nil, processErr
	}
	if errors.Is(processErr, ErrCyclicIdentity) {
		return nil, processErr
	}
	extensionErr := l.checkExtensions()
	patternErr := l.checkPatterns()
	structureErr := l.checkStructure()
	if err := errors.Join(processErr, extensionErr, patternErr, structureErr); err != nil {
		return nil, err
	}
	return &rawResolved{modules: l.modules}, nil
}

// process runs Ze's pre-process cycle guards and then goyang's import and type
// resolution over every loaded module. If checkPreProcess finds a grouping or
// identity cycle, goyang's Process is skipped so it cannot overflow the stack.
// goyang drops every refine statement, so the deviations are held back until
// applyRefines has run: a deviation changes the node the refines left.
func (l *Loader) process() error {
	if err := l.checkPreProcess(); err != nil {
		return err
	}
	deviations := l.modules.detachDeviations()
	errs := l.modules.Process()
	attachDeviations(deviations)
	if len(errs) == 0 {
		errs = l.modules.augmentErrors()
	}
	if len(errs) == 0 {
		errs = l.modules.applyRefines()
	}
	if len(errs) == 0 {
		errs = l.modules.applyDeviations()
	}
	if len(errs) > 0 {
		return &processError{text: fmt.Errorf("resolve YANG modules: %v", errs), errs: errs}
	}
	return nil
}

// processError is the errors goyang answered for one Process, kept one by one
// so a join can read each (Join names the module an error begins in). Its text
// is the one process always wrote, "resolve YANG modules: [<each error>]".
type processError struct {
	text error
	errs []error
}

func (e *processError) Error() string { return e.text.Error() }

// Unwrap answers each of goyang's errors.
func (e *processError) Unwrap() []error { return e.errs }

// augmentErrors answers the errors goyang recorded on an entry while it
// applied the augments, which Modules.Process does not report: Entry.merge
// records a node an augment adds that its target already holds on the
// target's entry, and Process collects the entry errors only of a module that
// still holds an augment it could not apply, so the added node was dropped in
// silence. Called after a Process that reported nothing, when every entry tree
// is built. Sorted by text and without repeats, as a module's errors are
// reached through each of its keys.
func (m *sourcedModules) augmentErrors() []error {
	held := m.held()
	perModule := make([][]error, 0, len(held))
	for mod := range held {
		perModule = append(perModule, yang.ToEntry(mod).GetErrors())
	}
	errs := slices.Concat(perModule...)
	slices.SortFunc(errs, func(a, b error) int { return strings.Compare(a.Error(), b.Error()) })
	return slices.CompactFunc(errs, func(a, b error) bool { return a.Error() == b.Error() })
}

// moduleCheckErrors answers what checkExtensions, checkPatterns and
// checkStructure, the three per-module checks Resolve runs, refuse in mod
// alone, over l's set as goyang processed it. A join reads it to name the
// module a failed resolve's check refused without reading the errors' text.
// l is not changed.
func (l *Loader) moduleCheckErrors(mod *yang.Module) error {
	judged := l.modules.held()
	delete(judged, mod)
	alone := &Loader{modules: &sourcedModules{
		Modules: l.modules.Modules, texts: l.modules.texts, judged: judged, resolved: true,
	}}
	extensionErr := alone.checkExtensions()
	patternErr := alone.checkPatterns()
	structureErr := alone.checkStructure()
	return errors.Join(extensionErr, patternErr, structureErr)
}

// ErrUncompilablePattern marks a `pattern` statement that compilePattern, the
// XSD-to-RE2 translation every consumer of a pattern uses, cannot compile. A
// pattern nobody can match against constrains nothing, so the module holding
// it is refused rather than loaded with the restriction dropped.
var ErrUncompilablePattern = errors.New("uncompilable YANG pattern")

// ErrUndeclaredExtension marks an extension statement that its module cannot
// resolve: the prefix names no imported module, or the module behind the
// prefix declares no extension of that keyword.
//
// RFC 7950 Section 6.3.1: "When an imported extension is used, the
// extension's keyword MUST be qualified using the prefix with which the
// extension's module was imported." A prefix that resolves to no declaring
// module breaks that requirement.
var ErrUndeclaredExtension = errors.New("undeclared YANG extension")

// checkExtensions walks the statements of every loaded module and submodule
// and returns one error per undeclared extension statement, joined.
//
// goyang keeps any `prefix:keyword` substatement in Exts without asking
// whether the prefix's module declares it (ast.go, build: "Keyword is not
// known but it has a prefix so it might be an extension"), so this is the
// only place a misspelled Ze extension is refused. The set of allowed keywords
// is derived from the `extension` statements of the module the prefix
// resolves to, never listed here.
func (l *Loader) checkExtensions() error {
	mods := l.modules.sourceModules()
	errs := make([]error, 0, len(mods))
	for _, mod := range mods {
		errs = append(errs, moduleExtensionErrors(mod)...)
	}
	return errors.Join(errs...)
}

// checkPatterns walks the statements of every loaded module and submodule and
// returns one error per `pattern` statement that compilePattern refuses,
// joined. goyang keeps a pattern without compiling it (types.go: "These
// patterns are not checked because there is no support for W3C regexes by
// Go"), so this is the only place an uncompilable one is refused. Without it
// the config validator reported the pattern on every value and the command
// argument builder dropped it, leaving the argument open to any string.
//
// The walk starts from the patterns of the judged modules (markJudged), which
// it skips, so a pattern text is compiled once.
func (l *Loader) checkPatterns() error {
	mods := l.modules.sourceModules()
	compiled := make(compiledPatterns, len(l.modules.judgedPatterns))
	maps.Copy(compiled, l.modules.judgedPatterns)
	errs := make([]error, 0, len(mods))
	for _, mod := range mods {
		errs = append(errs, modulePatternErrors(mod, compiled)...)
	}
	return errors.Join(errs...)
}

// patternOwnerKeywords are the statements whose name an operator recognizes
// as the owner of a `pattern`: the node or the named type the restriction
// constrains. The pattern error names the nearest one enclosing it.
var patternOwnerKeywords = []string{keywordLeaf, keywordLeafList, "typedef", "deviation"}

// pendingPattern is one statement on the modulePatternErrors walk, carrying
// the nearest enclosing owner statement (nil at the module's top level).
type pendingPattern struct {
	statement *yang.Statement
	owner     *yang.Statement
}

// modulePatternErrors returns one error for each `pattern` statement in mod
// that compilePattern cannot compile, and records each one it compiled in
// compiled. Each error names the module, the leaf,
// leaf-list, typedef or deviation the pattern restricts, the source location, and the
// reason compilePattern gave, which quotes the pattern. The walk is an
// explicit stack, as in moduleExtensionErrors.
func modulePatternErrors(mod *yang.Module, compiled compiledPatterns) []error {
	if mod.Source == nil {
		return nil
	}
	var errs []error
	var pending []pendingPattern
	for _, statement := range mod.Source.SubStatements() {
		pending = append(pending, pendingPattern{statement: statement})
	}
	for len(pending) > 0 {
		entry := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		owner := entry.owner
		if slices.Contains(patternOwnerKeywords, entry.statement.Keyword) {
			owner = entry.statement
		}
		for _, child := range entry.statement.SubStatements() {
			pending = append(pending, pendingPattern{statement: child, owner: owner})
		}
		if entry.statement.Keyword != "pattern" {
			continue
		}
		re, err := configyang.CompilePattern(entry.statement.Argument)
		if err != nil {
			errs = append(errs, fmt.Errorf("%w: module %s: %s: %s: %w",
				ErrUncompilablePattern, mod.Name, patternOwnerName(owner),
				entry.statement.Location(), err))
			continue
		}
		compiled[entry.statement.Argument] = re
	}
	return errs
}

// patternOwnerName answers the owner statement as "<keyword> <name>", the form
// the operator wrote it in, or "module level" for a pattern no owner encloses.
func patternOwnerName(owner *yang.Statement) string {
	if owner == nil {
		return "module level"
	}
	return owner.Keyword + " " + owner.Argument
}

// sourceModules answers the modules and submodules the per-module checks
// (checkExtensions, checkPatterns, checkStructure) judge, sorted by name: every
// loaded one except those markJudged marked, skipping the revision-qualified
// duplicate keys goyang also stores. Each of those checks reads one module's
// statements and the modules it imports or includes, never another module of
// the set, so a judged module's verdict is the one it already had.
func (m *sourcedModules) sourceModules() []*yang.Module {
	names := make([]string, 0, len(m.Modules.Modules)+len(m.Modules.SubModules))
	names = append(names, m.moduleNames()...)
	for name := range m.Modules.SubModules {
		if strings.Contains(name, "@") {
			continue
		}
		names = append(names, name)
	}
	slices.Sort(names)
	mods := make([]*yang.Module, 0, len(names))
	for _, name := range names {
		mod := m.Modules.Modules[name]
		if mod == nil {
			mod = m.Modules.SubModules[name]
		}
		if m.judged[mod] {
			continue
		}
		mods = append(mods, mod)
	}
	return mods
}

// moduleExtensionErrors returns one error for each extension statement in mod
// that resolves to no declared extension. The walk is an explicit stack rather
// than recursion, so a deep statement tree costs heap slots, not goroutine
// stack. The prefix resolves through mod's own `prefix` (or `belongs-to`) and
// `import` statements; an import whose module is not loaded resolves to none.
func moduleExtensionErrors(mod *yang.Module) []error {
	if mod.Source == nil {
		return nil
	}
	var errs []error
	pending := slices.Clone(mod.Source.SubStatements())
	for len(pending) > 0 {
		statement := pending[len(pending)-1]
		pending = append(pending[:len(pending)-1], statement.SubStatements()...)
		prefix, keyword, isExtension := strings.Cut(statement.Keyword, ":")
		if !isExtension {
			continue
		}
		declaring := yang.FindModuleByPrefix(mod, prefix)
		if declaring == nil {
			errs = append(errs, fmt.Errorf("%w: module %s: %s: %s: prefix %q resolves to no loaded module",
				ErrUndeclaredExtension, mod.Name, statement.Location(), statement.Keyword, prefix))
			continue
		}
		if !declaresExtension(declaring, keyword) {
			errs = append(errs, fmt.Errorf("%w: module %s: %s: %s: module %s declares no extension %q",
				ErrUndeclaredExtension, mod.Name, statement.Location(), statement.Keyword, declaring.Name, keyword))
		}
	}
	return errs
}

// declaresExtension reports whether findExtension finds a declaration.
func declaresExtension(mod *yang.Module, keyword string) bool {
	return findExtension(mod, keyword) != nil
}

// findExtension answers the `extension keyword` statement of the module that
// owns mod's prefix, from its own body or from a submodule it includes, nil
// when none declares it. When mod is a submodule, the owner is the module it
// belongs to.
//
// RFC 7950 Section 5.1: "A submodule can reference any definition in the
// module it belongs to and in all submodules included by the module." So the
// owner's body and every submodule it includes are searched.
func findExtension(mod *yang.Module, keyword string) *yang.Extension {
	owner := mod
	if mod.BelongsTo != nil {
		if parent := mod.Modules.Modules[mod.BelongsTo.Name]; parent != nil {
			owner = parent
		}
	}
	if extension := moduleExtension(owner, keyword); extension != nil {
		return extension
	}
	for _, include := range owner.Include {
		submodule := owner.Modules.FindModule(include)
		if submodule == nil {
			continue
		}
		if extension := moduleExtension(submodule, keyword); extension != nil {
			return extension
		}
	}
	return nil
}

// moduleExtension answers the `extension keyword` statement of mod's own body,
// nil when it carries none.
func moduleExtension(mod *yang.Module, keyword string) *yang.Extension {
	for _, extension := range mod.Extension {
		if extension.Name == keyword {
			return extension
		}
	}
	return nil
}

// getModule returns a resolved module by name.
func (r *rawResolved) getModule(name string) *yang.Module {
	return r.set().Modules.Modules[name]
}

// getEntry returns the processed entry tree for a module.
// The entry tree has all imports resolved and mandatory fields properly set.
func (r *rawResolved) getEntry(name string) *yang.Entry {
	if mod := r.getModule(name); mod != nil {
		return yang.ToEntry(mod)
	}
	return nil
}

// moduleNames returns the selected source modules in deterministic order.
func (r *rawResolved) moduleNames() []string {
	names := r.set().moduleNames()
	slices.Sort(names)
	return names
}

// moduleNames returns the name of every loaded module, once each.
//
// goyang keys a module that declares a revision under TWO names, its bare name
// and `<name>@<revision>` (vendor/github.com/openconfig/goyang/pkg/yang/
// modules.go, Modules.add), and the bare name always names the most recent
// revision. 205 of Ze's modules declare one, so a caller that walks this map
// raw visits each of them twice and counts what it finds there twice with it.
func (m *sourcedModules) moduleNames() []string {
	names := make([]string, 0, len(m.Modules.Modules))
	for name := range m.Modules.Modules {
		if strings.Contains(name, "@") {
			continue
		}
		names = append(names, name)
	}
	return names
}

// compiledPatterns indexes expressions checked during source compilation.
type compiledPatterns map[string]*regexp.Regexp
