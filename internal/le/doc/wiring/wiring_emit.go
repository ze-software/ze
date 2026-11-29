// Design: docs/contributing/documentation-testing.md -- the emit-without-subscribe wiring check
// Overview: wiring.go -- the added-symbol check this one runs beside
//
// wiring_emit.go reports every typed EventBus topic that production code emits
// and that no production code subscribes. A topic with no subscriber compiles,
// passes every test of its producer, and delivers nothing: the producer reads
// as wired while its consumer was never written or was moved to another topic.
//
// The check is static because the bus cannot answer the question at run time.
// EventBus.Emit counts only plugin-process subscribers and leaves the
// in-process ones out (pkg/ze/eventbus.go), so a zero from Emit proves nothing.
//
// The topics judged are the ones a package-level variable binds through
// events.Register or events.RegisterSignal: those are the typed topics Ze
// declares. A topic counts as emitted when a production call to Emit names
// such a handle. A topic counts as subscribed when production code does any of
// these:
//   - calls Subscribe on a handle of the same topic, in any package
//   - calls a three-argument Subscribe, SubscribeEvent or SubscribeEngineEvent
//     whose namespace and event type resolve to the topic
//   - declares the topic in a MessageReceiveDecl, the reception list an SDK
//     plugin hands the engine
//
// A namespace or event type the source computes at run time is a wildcard on
// the subscriber side, because such a subscription can receive any value there:
// bgp-redistribute registers one handle per producer protocol in a loop. A
// subscription that resolves neither part names no topic and counts for none,
// because it is a forwarder that passes its caller's topic through. On the
// emitter side such a topic is outside what the check can judge, and a
// package-level handle whose topic does not resolve is a finding of its own.
//
// Production code is every non-test Go file under internal/, cmd/ and pkg/,
// except internal/le (tooling) and internal/test (harnesses), whose code no
// shipped binary carries.

package docwiring

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// emitWiringCheckName names the check in the report and in its failure group.
const emitWiringCheckName = "emit-wiring"

// emitWiringFix is the last line of a failed check: what the author does next.
const emitWiringFix = "Subscribe the topic where its consumer runs, or delete the emit and the handle." +
	" A topic only external plugin processes receive is exempted in wiringAllowlist" +
	" (internal/le/doc/wiring/allowlist.go) with the reason, keyed by the handle's file and name."

// moduleImportPath is the import path prefix of every package this check reads.
const moduleImportPath = "github.com/ze-software/ze"

// coreEventsImport is the package whose Register and RegisterSignal declare a
// typed topic.
const coreEventsImport = moduleImportPath + "/internal/core/events"

// constantDepthMax bounds the chain of constants and handles one topic
// expression may follow. A chain longer than this is a cycle, which the Go
// compiler refuses, or a spelling no topic needs.
const constantDepthMax = 16

// emitSkippedTrees hold code no shipped binary carries.
var emitSkippedTrees = [...]string{"internal/le", "internal/test"}

// eventTopic is one EventBus topic.
type eventTopic struct {
	namespace string
	eventType string
}

// topicPattern is the topic a subscription names. A part marked any is computed
// at run time, so the subscription can receive any value of that part.
type topicPattern struct {
	topic        eventTopic
	anyNamespace bool
	anyEventType bool
}

// exact reports whether the pattern names one topic: no part is computed at
// run time.
func (p topicPattern) exact() bool {
	if p.anyNamespace {
		return false
	}
	return !p.anyEventType
}

// namesNothing reports whether neither part resolved, which is a forwarder
// passing its caller's topic through.
func (p topicPattern) namesNothing() bool {
	if !p.anyNamespace {
		return false
	}
	return p.anyEventType
}

// matches reports whether a subscription of this pattern receives the topic.
func (p topicPattern) matches(topic eventTopic) bool {
	if !p.anyNamespace {
		if p.topic.namespace != topic.namespace {
			return false
		}
	}
	if p.anyEventType {
		return true
	}
	return p.topic.eventType == topic.eventType
}

// emitSource is one parsed production file.
type emitSource struct {
	dir     string            // repository-relative package directory
	path    string            // repository-relative file path
	file    *ast.File         // the parsed file
	aliases map[string]string // local import name -> repository-relative directory
}

// constantDecl is one package-level constant and the file that declares it,
// whose imports its expression is read against.
type constantDecl struct {
	value  ast.Expr
	source *emitSource
}

// handleDecl is one package-level typed handle as the source spells it.
type handleDecl struct {
	call   *ast.CallExpr
	source *emitSource
	symbol Symbol
}

// topicCensus is what the production tree says about its typed topics. It is
// built once per run and NOT safe for concurrent use.
type topicCensus struct {
	fset          *token.FileSet
	sources       []*emitSource
	constants     map[string]constantDecl // "<dir>.<name>"
	handles       map[string]handleDecl   // "<dir>.<name>"
	emits         map[eventTopic][]string // topic -> emitting sites
	subscriptions []topicPattern
}

// checkEmitWiring answers one issue line per typed topic production code emits
// and no production code subscribes, and one per package-level handle whose
// topic does not resolve from constants. A topic is exempt when exempt names
// one of its declaring handles by file and name.
func checkEmitWiring(root string, exempt map[allowKey]bool) ([]string, error) {
	fset := token.NewFileSet()
	sources, err := readEmitSources(root, fset)
	if err != nil {
		return nil, err
	}
	census := &topicCensus{
		fset:      fset,
		sources:   sources,
		constants: map[string]constantDecl{},
		handles:   map[string]handleDecl{},
		emits:     map[eventTopic][]string{},
	}
	census.declare()
	for _, source := range sources {
		census.observe(source)
	}
	return census.findings(exempt), nil
}

// readEmitSources parses every production Go file of the tree, in path order.
// A file that does not parse fails the run: the topics it declares, emits or
// subscribes cannot be read, and skipping it would answer for a tree the check
// never saw.
func readEmitSources(root string, fset *token.FileSet) ([]*emitSource, error) {
	var sources []*emitSource
	for _, base := range goSourceRoots {
		basePath := filepath.Join(root, base)
		if _, err := os.Stat(basePath); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue // a tree without this root holds none of its code
			}
			return nil, fmt.Errorf("reading %s: %w", base, err)
		}
		walkErr := filepath.WalkDir(basePath, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, relErr := filepath.Rel(root, path)
			if relErr != nil {
				return relErr
			}
			rel = filepath.ToSlash(rel)
			if entry.IsDir() {
				if emitSkippedDir(rel, entry.Name()) {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(rel, ".go") {
				return nil
			}
			if strings.HasSuffix(rel, "_test.go") {
				return nil
			}
			source, parseErr := parseEmitSource(fset, path, rel)
			if parseErr != nil {
				return parseErr
			}
			sources = append(sources, source)
			return nil
		})
		if walkErr != nil {
			return nil, fmt.Errorf("reading production Go under %s: %w", base, walkErr)
		}
	}
	names := map[string]string{}
	for _, source := range sources {
		names[moduleImportPath+"/"+source.dir] = source.file.Name.Name
	}
	for _, source := range sources {
		source.aliases = emitImportAliases(source.file, names)
	}
	return sources, nil
}

// emitSkippedDir reports whether a directory holds no production code.
func emitSkippedDir(rel, name string) bool {
	if name == "testdata" {
		return true
	}
	if name == "vendor" {
		return true
	}
	if strings.HasPrefix(name, ".") {
		return true
	}
	for _, tree := range emitSkippedTrees {
		if rel == tree {
			return true
		}
	}
	return false
}

// parseEmitSource parses one file. Object resolution is skipped: the check
// resolves names itself, across packages, which go/parser cannot.
func parseEmitSource(fset *token.FileSet, path, rel string) (*emitSource, error) {
	raw, err := os.ReadFile(path) //nolint:gosec // path comes from a walk of the tree the caller named
	if err != nil {
		return nil, err
	}
	file, err := parser.ParseFile(fset, rel, raw, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	return &emitSource{dir: filepath.ToSlash(filepath.Dir(rel)), path: rel, file: file}, nil
}

// emitImportAliases answers each local package name one file binds to a
// package of this module, and the directory it names. An import with no alias
// binds the name the package declares, and the last path element when the
// tree holds no such package. A blank or dot import binds no name.
func emitImportAliases(file *ast.File, names map[string]string) map[string]string {
	aliases := map[string]string{}
	for _, imported := range file.Imports {
		path, err := strconv.Unquote(imported.Path.Value)
		if err != nil {
			continue // go/parser accepted the file, so the path is a quoted string
		}
		dir, inModule := strings.CutPrefix(path, moduleImportPath+"/")
		if !inModule {
			continue
		}
		local := names[path]
		if local == "" {
			local = dir[strings.LastIndex(dir, "/")+1:]
		}
		if imported.Name != nil {
			local = imported.Name.Name
		}
		if local == "_" {
			continue
		}
		if local == "." {
			continue
		}
		aliases[local] = dir
	}
	return aliases
}

// declare records every package-level constant and typed handle.
func (c *topicCensus) declare() {
	for _, source := range c.sources {
		for _, decl := range source.file.Decls {
			general, isGeneral := decl.(*ast.GenDecl)
			if !isGeneral {
				continue
			}
			for _, spec := range general.Specs {
				value, isValue := spec.(*ast.ValueSpec)
				if !isValue {
					continue
				}
				c.declareSpec(source, general.Tok, value)
			}
		}
	}
}

// declareSpec records the constants or handles one value spec declares. A
// constant spec that repeats the previous expression (an iota run) carries no
// value of its own and names no string.
func (c *topicCensus) declareSpec(source *emitSource, tok token.Token, spec *ast.ValueSpec) {
	if len(spec.Values) != len(spec.Names) {
		return
	}
	for i, name := range spec.Names {
		key := source.dir + "." + name.Name
		if tok == token.CONST {
			c.constants[key] = constantDecl{value: spec.Values[i], source: source}
			continue
		}
		call, registers := c.registerCall(spec.Values[i], source)
		if !registers {
			continue
		}
		line := c.fset.Position(name.Pos()).Line
		c.handles[key] = handleDecl{
			call:   call,
			source: source,
			symbol: Symbol{Path: source.path, Line: line, Kind: "var", Name: name.Name},
		}
	}
}

// registerCall answers the call when an expression is events.Register[T](...)
// or events.RegisterSignal(...) in the file's own spelling of the package.
func (c *topicCensus) registerCall(expr ast.Expr, source *emitSource) (*ast.CallExpr, bool) {
	call, isCall := expr.(*ast.CallExpr)
	if !isCall {
		return nil, false
	}
	fun := call.Fun
	switch indexed := fun.(type) {
	case *ast.IndexExpr:
		fun = indexed.X
	case *ast.IndexListExpr:
		fun = indexed.X
	}
	selector, isSelector := fun.(*ast.SelectorExpr)
	if !isSelector {
		return nil, false
	}
	pkg, isIdent := selector.X.(*ast.Ident)
	if !isIdent {
		return nil, false
	}
	if moduleImportPath+"/"+source.aliases[pkg.Name] != coreEventsImport {
		return nil, false
	}
	if selector.Sel.Name != "Register" && selector.Sel.Name != "RegisterSignal" {
		return nil, false
	}
	return call, true
}

// handleTopic answers the topic a declared handle binds.
func (c *topicCensus) handleTopic(key string, depth int) (eventTopic, bool) {
	handle, declared := c.handles[key]
	if !declared {
		return eventTopic{}, false
	}
	pattern := c.callPattern(handle.call, handle.source, depth)
	if !pattern.exact() {
		return eventTopic{}, false
	}
	return pattern.topic, true
}

// callPattern answers the topic a Register call or a raw subscription names
// from its first two arguments, a part that does not resolve marked any.
func (c *topicCensus) callPattern(call *ast.CallExpr, source *emitSource, depth int) topicPattern {
	if len(call.Args) < 2 {
		return topicPattern{anyNamespace: true, anyEventType: true}
	}
	namespace, namespaceKnown := c.stringOf(call.Args[0], source, depth+1)
	eventType, eventTypeKnown := c.stringOf(call.Args[1], source, depth+1)
	return topicPattern{
		topic:        eventTopic{namespace: namespace, eventType: eventType},
		anyNamespace: !namespaceKnown,
		anyEventType: !eventTypeKnown,
	}
}

// stringOf answers the string a constant expression spells: a literal, a
// constant of this package or an imported one, a concatenation, a string()
// conversion, or a handle's Namespace() or EventType().
func (c *topicCensus) stringOf(expr ast.Expr, source *emitSource, depth int) (string, bool) {
	if depth > constantDepthMax {
		return "", false
	}
	switch value := expr.(type) {
	case *ast.BasicLit:
		if value.Kind != token.STRING {
			return "", false
		}
		text, err := strconv.Unquote(value.Value)
		return text, err == nil
	case *ast.ParenExpr:
		return c.stringOf(value.X, source, depth+1)
	case *ast.BinaryExpr:
		return c.concatenation(value, source, depth)
	case *ast.Ident:
		return c.constantString(source.dir+"."+value.Name, depth)
	case *ast.SelectorExpr:
		key, found := c.qualifiedKey(value, source)
		if !found {
			return "", false
		}
		return c.constantString(key, depth)
	case *ast.CallExpr:
		return c.callString(value, source, depth)
	}
	return "", false
}

// concatenation answers a + b when both sides resolve.
func (c *topicCensus) concatenation(expr *ast.BinaryExpr, source *emitSource, depth int) (string, bool) {
	if expr.Op != token.ADD {
		return "", false
	}
	left, leftKnown := c.stringOf(expr.X, source, depth+1)
	if !leftKnown {
		return "", false
	}
	right, rightKnown := c.stringOf(expr.Y, source, depth+1)
	if !rightKnown {
		return "", false
	}
	return left + right, true
}

// constantString answers the value of a declared constant.
func (c *topicCensus) constantString(key string, depth int) (string, bool) {
	constant, declared := c.constants[key]
	if !declared {
		return "", false
	}
	return c.stringOf(constant.value, constant.source, depth+1)
}

// callString answers string(x), and H.Namespace() or H.EventType() for a
// declared handle H.
func (c *topicCensus) callString(call *ast.CallExpr, source *emitSource, depth int) (string, bool) {
	if conversion, isIdent := call.Fun.(*ast.Ident); isIdent {
		if conversion.Name != "string" {
			return "", false
		}
		if len(call.Args) != 1 {
			return "", false
		}
		return c.stringOf(call.Args[0], source, depth+1)
	}
	method, isSelector := call.Fun.(*ast.SelectorExpr)
	if !isSelector {
		return "", false
	}
	key, isHandle := c.handleKey(method.X, source)
	if !isHandle {
		return "", false
	}
	topic, known := c.handleTopic(key, depth+1)
	if !known {
		return "", false
	}
	switch method.Sel.Name {
	case "Namespace":
		return topic.namespace, true
	case "EventType":
		return topic.eventType, true
	}
	return "", false
}

// qualifiedKey answers "<dir>.<name>" for pkg.Name when pkg is an import of
// this module.
func (c *topicCensus) qualifiedKey(selector *ast.SelectorExpr, source *emitSource) (string, bool) {
	pkg, isIdent := selector.X.(*ast.Ident)
	if !isIdent {
		return "", false
	}
	dir, imported := source.aliases[pkg.Name]
	if !imported {
		return "", false
	}
	return dir + "." + selector.Sel.Name, true
}

// handleKey answers the key of the declared handle an expression names: a bare
// name in the handle's own package, or pkg.Name. Any other receiver (a local
// variable, a field, a call result) names no package-level handle.
func (c *topicCensus) handleKey(expr ast.Expr, source *emitSource) (string, bool) {
	var key string
	switch receiver := expr.(type) {
	case *ast.Ident:
		key = source.dir + "." + receiver.Name
	case *ast.SelectorExpr:
		qualified, found := c.qualifiedKey(receiver, source)
		if !found {
			return "", false
		}
		key = qualified
	default:
		return "", false
	}
	if _, declared := c.handles[key]; !declared {
		return "", false
	}
	return key, true
}

// observe records every emit and subscription one file makes.
func (c *topicCensus) observe(source *emitSource) {
	locals := c.localHandles(source)
	ast.Inspect(source.file, func(node ast.Node) bool {
		switch value := node.(type) {
		case *ast.CallExpr:
			c.observeCall(value, source, locals)
		case *ast.CompositeLit:
			c.observeReceiveDecls(value, source)
		}
		return true
	})
}

// localHandles answers the handles a file's functions register into a local
// name (`handle := events.Register[T](name, eventType)`), by that name. The
// map is per file rather than per scope: two functions of one file that reuse
// a name for handles of different topics would merge, which can only count a
// subscription the source does not make, never refuse one it makes.
func (c *topicCensus) localHandles(source *emitSource) map[string]topicPattern {
	locals := map[string]topicPattern{}
	ast.Inspect(source.file, func(node ast.Node) bool {
		assign, isAssign := node.(*ast.AssignStmt)
		if !isAssign {
			return true
		}
		if len(assign.Lhs) != len(assign.Rhs) {
			return true
		}
		for i, target := range assign.Lhs {
			name, isIdent := target.(*ast.Ident)
			if !isIdent {
				continue
			}
			call, registers := c.registerCall(assign.Rhs[i], source)
			if !registers {
				continue
			}
			locals[name.Name] = c.callPattern(call, source, 0)
		}
		return true
	})
	return locals
}

// observeCall records an Emit on a handle, and a Subscribe on a handle or on
// a bus.
func (c *topicCensus) observeCall(call *ast.CallExpr, source *emitSource, locals map[string]topicPattern) {
	method, isSelector := call.Fun.(*ast.SelectorExpr)
	if !isSelector {
		return
	}
	site := source.path + ":" + strconv.Itoa(c.fset.Position(call.Pos()).Line)
	switch method.Sel.Name {
	case "Emit":
		c.observeEmit(method.X, source, locals, site)
	case "Subscribe", "SubscribeEvent", "SubscribeEngineEvent":
		c.observeSubscribe(call, method.X, source, locals)
	}
}

// observeEmit records an Emit whose receiver is a handle with a known topic.
func (c *topicCensus) observeEmit(receiver ast.Expr, source *emitSource, locals map[string]topicPattern, site string) {
	if key, isHandle := c.handleKey(receiver, source); isHandle {
		if topic, known := c.handleTopic(key, 0); known {
			c.emits[topic] = append(c.emits[topic], site)
		}
		return
	}
	name, isIdent := receiver.(*ast.Ident)
	if !isIdent {
		return
	}
	pattern, isLocal := locals[name.Name]
	if !isLocal {
		return
	}
	if !pattern.exact() {
		return // a topic computed at run time is outside what this check judges
	}
	c.emits[pattern.topic] = append(c.emits[pattern.topic], site)
}

// observeSubscribe records the topic a Subscribe names: through a declared
// handle, a local handle, or a raw (namespace, event type, handler) call.
func (c *topicCensus) observeSubscribe(call *ast.CallExpr, receiver ast.Expr, source *emitSource, locals map[string]topicPattern) {
	if key, isHandle := c.handleKey(receiver, source); isHandle {
		if topic, known := c.handleTopic(key, 0); known {
			c.subscriptions = append(c.subscriptions, topicPattern{topic: topic})
		}
		return
	}
	if name, isIdent := receiver.(*ast.Ident); isIdent {
		if pattern, isLocal := locals[name.Name]; isLocal {
			c.subscribe(pattern)
			return
		}
	}
	if len(call.Args) != 3 {
		return // a typed handle's Subscribe takes two arguments, a bus's takes three
	}
	c.subscribe(c.callPattern(call, source, 0))
}

// subscribe records a subscription pattern that names at least one part. A
// pattern naming neither is a forwarder of its caller's topic and matches no
// topic of its own.
func (c *topicCensus) subscribe(pattern topicPattern) {
	if pattern.namesNothing() {
		return
	}
	c.subscriptions = append(c.subscriptions, pattern)
}

// observeReceiveDecls records the topics a MessageReceiveDecl literal names,
// alone or as the elements of a slice or array of them.
func (c *topicCensus) observeReceiveDecls(literal *ast.CompositeLit, source *emitSource) {
	if namesReceiveDecl(literal.Type) {
		c.observeReceiveDecl(literal, source)
		return
	}
	array, isArray := literal.Type.(*ast.ArrayType)
	if !isArray {
		return
	}
	if !namesReceiveDecl(array.Elt) {
		return
	}
	for _, element := range literal.Elts {
		inner, isLiteral := element.(*ast.CompositeLit)
		if !isLiteral {
			continue
		}
		if inner.Type != nil {
			continue // a typed element literal is visited on its own
		}
		c.observeReceiveDecl(inner, source)
	}
}

// namesReceiveDecl reports whether a type expression is MessageReceiveDecl,
// bare or package-qualified (rpc and sdk both spell it).
func namesReceiveDecl(expr ast.Expr) bool {
	switch named := expr.(type) {
	case *ast.Ident:
		return named.Name == "MessageReceiveDecl"
	case *ast.SelectorExpr:
		return named.Sel.Name == "MessageReceiveDecl"
	}
	return false
}

// observeReceiveDecl records the topic of one declaration's Message field,
// spelled "<namespace>:<event type>".
func (c *topicCensus) observeReceiveDecl(literal *ast.CompositeLit, source *emitSource) {
	for _, element := range literal.Elts {
		field, isField := element.(*ast.KeyValueExpr)
		if !isField {
			continue
		}
		key, isIdent := field.Key.(*ast.Ident)
		if !isIdent {
			continue
		}
		if key.Name != "Message" {
			continue
		}
		c.subscribe(c.messagePattern(field.Value, source))
	}
}

// messagePattern answers the topic a "<namespace>:<event type>" expression
// names. When the whole string does not resolve, the `ns + ":" + eventType`
// spelling still yields whichever side does.
func (c *topicCensus) messagePattern(expr ast.Expr, source *emitSource) topicPattern {
	if message, known := c.stringOf(expr, source, 0); known {
		namespace, eventType, separated := strings.Cut(message, ":")
		if !separated {
			return topicPattern{anyNamespace: true, anyEventType: true}
		}
		return topicPattern{topic: eventTopic{namespace: namespace, eventType: eventType}}
	}
	outer, isBinary := expr.(*ast.BinaryExpr)
	if !isBinary {
		return topicPattern{anyNamespace: true, anyEventType: true}
	}
	inner, isInnerBinary := outer.X.(*ast.BinaryExpr)
	if !isInnerBinary {
		return topicPattern{anyNamespace: true, anyEventType: true}
	}
	separator, separatorKnown := c.stringOf(inner.Y, source, 0)
	if !separatorKnown {
		return topicPattern{anyNamespace: true, anyEventType: true}
	}
	if separator != ":" {
		return topicPattern{anyNamespace: true, anyEventType: true}
	}
	namespace, namespaceKnown := c.stringOf(inner.X, source, 0)
	eventType, eventTypeKnown := c.stringOf(outer.Y, source, 0)
	return topicPattern{
		topic:        eventTopic{namespace: namespace, eventType: eventType},
		anyNamespace: !namespaceKnown,
		anyEventType: !eventTypeKnown,
	}
}

// subscribed reports whether any subscription can receive the topic.
func (c *topicCensus) subscribed(topic eventTopic) bool {
	for _, pattern := range c.subscriptions {
		if pattern.matches(topic) {
			return true
		}
	}
	return false
}

// findings answers the issue lines, sorted: one per emitted topic nothing
// subscribes, at its first declaring handle, and one per package-level handle
// whose topic does not resolve.
func (c *topicCensus) findings(exempt map[allowKey]bool) []string {
	declaring := map[eventTopic][]Symbol{}
	var issues []string
	var tb textbuf.Buffer
	for key, handle := range c.handles {
		topic, known := c.handleTopic(key, 0)
		if !known {
			issues = append(issues, tb.Reset().Str(handle.symbol.Path).Byte(':').Int(int64(handle.symbol.Line)).
				Str(": typed handle ").Str(handle.symbol.Name).
				Str(" names a topic this check cannot resolve from constants, so nobody can tell whether anything subscribes it").String())
			continue
		}
		declaring[topic] = append(declaring[topic], handle.symbol)
	}
	for topic, sites := range c.emits {
		symbols := declaring[topic]
		if len(symbols) == 0 {
			continue // emitted through a local handle no package declares: not a declared topic
		}
		if c.subscribed(topic) {
			continue
		}
		if anyExempt(symbols, exempt) {
			continue
		}
		sort.Slice(symbols, func(i, j int) bool {
			if symbols[i].Path != symbols[j].Path {
				return symbols[i].Path < symbols[j].Path
			}
			return symbols[i].Line < symbols[j].Line
		})
		slices.Sort(sites)
		first := symbols[0]
		issues = append(issues, tb.Reset().Str(first.Path).Byte(':').Int(int64(first.Line)).
			Str(": event topic ").Str(topic.namespace).Byte(' ').Str(topic.eventType).
			Str(" (var ").Str(first.Name).Str(") is emitted at ").Str(sites[0]).
			Str(" and no production code subscribes it").String())
	}
	slices.Sort(issues)
	return issues
}

// anyExempt reports whether the allowlist names one of a topic's handles.
func anyExempt(symbols []Symbol, exempt map[allowKey]bool) bool {
	for _, symbol := range symbols {
		if exempt[allowKey{Path: symbol.Path, Name: symbol.Name}] {
			return true
		}
	}
	return false
}
