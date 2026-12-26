// Design: docs/architecture/core-design.md -- the YANG/handler contract gate
// Overview: report.go -- the answer this file produces
// Detail: contract_bgp.go -- the BGP command handlers, behind their own tag
// Detail: contract_exabgp.go -- the ExaBGP CLI owner, behind its own tag
//
// contract.go cross-checks the YANG command tree against the registered command
// handlers, in both directions: a ze:command node naming a handler nobody
// registered, and a registered handler no node names.
//
// It links the product on purpose. The question it answers is "what did ze
// register", and the only honest way to ask it is to load ze's registries and
// read them (spec-le-is-a-ze-binary, AC-3: the never-linked rule is
// directional). The blank imports below are the command islands that register
// through init() and are not reached by internal/component/plugin/all. The
// eight that register a BGP RPC live in contract_bgp.go, behind the ze_bgp tag
// the rest of that subtree is gated by.

package docyangcontract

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

	_ "github.com/ze-software/ze/internal/component/plugin/all"

	// BGP cmd plugin YANG packages (not in all.go -- triggered via reactor.go at runtime).
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/cmd/cache/yang"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/cmd/commit/yang"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/cmd/monitor/yang"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/cmd/peer/yang"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/cmd/raw/yang"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/cmd/rib/yang"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/cmd/update/yang"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/route_refresh/yang"

	// General cmd handler packages (register RPCs via init()).
	_ "github.com/ze-software/ze/internal/component/cmd/delete"
	_ "github.com/ze-software/ze/internal/component/cmd/log"
	_ "github.com/ze-software/ze/internal/component/cmd/metrics"
	_ "github.com/ze-software/ze/internal/component/cmd/monitor"
	_ "github.com/ze-software/ze/internal/component/cmd/set"
	_ "github.com/ze-software/ze/internal/component/cmd/show"
	_ "github.com/ze-software/ze/internal/component/cmd/subscribe"
	_ "github.com/ze-software/ze/internal/component/cmd/update"

	// Interface RPC handler package (register RPCs via init()).
	_ "github.com/ze-software/ze/internal/component/iface/cmd"

	// Resolve RPC handler package (DNS, IRR, PeeringDB, Cymru lookups).
	_ "github.com/ze-software/ze/internal/component/resolve/cmd"

	// Editor mode RPCs.
	_ "github.com/ze-software/ze/internal/component/cli"

	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/model"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/ipc"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// cmdModuleSuffix identifies YANG command tree modules by name convention.
// Canonical definition: internal/component/config/yang/command.go.
const cmdModuleSuffix = "-cmd"

// The two identifiers the command registry package is imported under. A
// registration's Meta is recognized under either, because a file that renames
// the import declares the same summary.
const (
	pkgRegistry    = "registry"
	pkgCmdRegistry = "cmdregistry"
)

// pkgCommand is the identifier package command is imported under. A local
// handler and a data handler register there, because their handler types take
// the validated arguments only that package can build.
const pkgCommand = "command"

// skippedWireMethods are handlers that need no YANG command tree entry.
var skippedWireMethods = map[string]bool{
	"ze-cli:editor-mode-command": true,
	"ze-cli:editor-mode-edit":    true,
}

// skipReason says why a skipped handler is skipped, for the table Text prints.
func skipReason(wireMethod string) string {
	switch {
	case strings.Contains(wireMethod, "mode-command"):
		return "run -- editor mode switch"
	case strings.Contains(wireMethod, "mode-edit"):
		return "edit -- editor mode switch"
	default:
		return "editor mode command"
	}
}

// Validate cross-checks the YANG command tree in this process against the
// handlers registered in it, and reads root for the local command
// registrations that live in source rather than in a registry.
//
// The tree is a parameter rather than the working directory, so a test names a
// fixture by calling this function (spec-le-is-a-ze-binary, step 4: the
// scripts' --root flag became ZE_REPO_ROOT and an argument).
func Validate(root string) (ValidationResult, error) {
	resolved, err := yang.DefaultLoader()
	if err != nil {
		return ValidationResult{}, err
	}

	// Discover -cmd modules dynamically from the loaded YANG modules.
	var cmdModules []string
	for _, name := range resolved.ModuleNames() {
		if strings.HasSuffix(name, cmdModuleSuffix) {
			cmdModules = append(cmdModules, name)
		}
	}
	slices.Sort(cmdModules)

	// Collect the ze:command entries from the YANG tree.
	var commands []CommandEntry
	var warnings []string
	for _, mod := range cmdModules {
		entry := resolved.ModuleRoot(mod)
		if !entry.Valid() {
			warnings = append(warnings, mod)
			continue
		}
		walkEntry(entry, "", mod, &commands)
	}
	sortCommands(commands)

	// Collect the registered handlers.
	rpcs := plugindispatch.AllBuiltinRPCs()
	handlerSet := make(map[string]bool, len(rpcs))
	var handlers []string
	var skipped []string
	for _, rpc := range rpcs {
		if skippedWireMethods[rpc.WireMethod] {
			skipped = append(skipped, rpc.WireMethod)
			continue
		}
		handlerSet[rpc.WireMethod] = true
		handlers = append(handlers, rpc.WireMethod)
	}
	slices.Sort(handlers)
	slices.Sort(skipped)

	localDaemonPaths, err := scanLocalHandlers(root)
	if err != nil {
		return ValidationResult{}, err
	}
	localHandlers := make([]string, 0, len(localDaemonPaths))
	// servedAt is the YANG path that answers a local command on the daemon:
	// its declared daemon path at an offline root, its own path otherwise.
	servedAt := make(map[string]string, len(localDaemonPaths))
	localSet := make(map[string]bool, len(localDaemonPaths))
	for path, daemonPath := range localDaemonPaths {
		localHandlers = append(localHandlers, path)
		servedAt[path] = path
		if daemonPath != "" {
			servedAt[path] = daemonPath
		}
		localSet[servedAt[path]] = true
	}
	slices.Sort(localHandlers)

	yangSet := make(map[string]bool, len(commands))
	yangCLIPathSet := make(map[string]bool, len(commands))
	for _, cmd := range commands {
		yangSet[cmd.WireMethod] = true
		yangCLIPathSet[yangPathToCLIPath(cmd.YANGPath)] = true
	}

	var orphanYANG []CommandEntry
	for _, cmd := range commands {
		if !handlerSet[cmd.WireMethod] && !localSet[yangPathToCLIPath(cmd.YANGPath)] {
			orphanYANG = append(orphanYANG, cmd)
		}
	}

	var orphanHandlers []string
	for _, wm := range handlers {
		if !yangSet[wm] {
			orphanHandlers = append(orphanHandlers, wm)
		}
	}

	var orphanLocalHandlers []string
	for _, path := range localHandlers {
		if !yangCLIPathSet[servedAt[path]] {
			orphanLocalHandlers = append(orphanLocalHandlers, path)
		}
	}

	// A skipped handler is still SERVED, so a declaration naming it is not
	// an orphan: the skip list exempts a handler from needing a node, never a
	// declaration from needing a handler.
	served := make(map[string]bool, len(rpcs))
	for _, rpc := range rpcs {
		served[rpc.WireMethod] = true
	}
	declarations, err := publishedRPCs(resolved)
	if err != nil {
		return ValidationResult{}, err
	}

	foreign := foreignPrefixes(registrations(rpcs))
	foreign = append(foreign, foreignCommandPrefixes(commands, served, yang.ModuleRegistrar)...)

	result := ValidationResult{
		YANGCommands:        commands,
		Handlers:            handlers,
		LocalHandlers:       localHandlers,
		OrphanYANG:          orphanYANG,
		OrphanHandlers:      orphanHandlers,
		OrphanLocalHandlers: orphanLocalHandlers,
		OrphanRPCs:          unservedRPCs(declarations, served),
		ForeignPrefixes:     foreign,
		SkippedHandlers:     skipped,
		Total:               len(commands),
		TotalHandlers:       len(handlers),
		TotalLocal:          len(localHandlers),
		TotalRPCs:           len(declarations),
		Warnings:            warnings,
	}
	result.Valid = contractSatisfied(&result)
	return result, nil
}

// publishedRPCs answers every rpc declaration a caller can read, under the
// wire method the help surfaces publish for it, sorted by method.
//
// The methods come from yang.PublishedRPCs, the function `ze schema methods`
// (loadAPIRPCs) and `ze help ai '|' json` (aihelp.SchemaRegistry) both publish
// through, so this gate judges the spelling a caller reads rather than a
// second derivation of it: each rpc carries the method of the ze:command node
// that points at it. An rpc no node points at, and that declares no ze:method
// of its own, is answered with an empty method, which no handler serves, so
// the gate names it (AC-9). A broken pointer is an error. A loader that
// publishes no rpc at all is an error too: the run would otherwise judge
// nothing and answer that nothing is orphaned.
func publishedRPCs(schema *yang.Resolved) ([]RPCDeclaration, error) {
	pub, err := yang.PublishedRPCs(schema)
	if err != nil {
		return nil, err
	}
	// This process links every module, so a pointer at a module it did not
	// load names a module that does not exist.
	if len(pub.Unlinked) > 0 {
		return nil, fmt.Errorf("%w: %s", errUnlinkedPointer, strings.Join(pub.Unlinked, ", "))
	}
	if len(pub.Commands)+len(pub.Unnamed) == 0 {
		return nil, errNoPublishedRPC
	}
	declarations := make([]RPCDeclaration, 0, len(pub.Commands)+len(pub.Unnamed))
	for _, rpcs := range [][]yang.RPCMeta{pub.Commands, pub.Unnamed} {
		for _, rpc := range rpcs {
			declarations = append(declarations, RPCDeclaration{
				WireMethod: rpc.WireMethod,
				Module:     rpc.Module,
				RPC:        rpc.Name,
			})
		}
	}
	sort.SliceStable(declarations, func(i, j int) bool {
		return declarations[i].WireMethod < declarations[j].WireMethod
	})
	return declarations, nil
}

// errUnlinkedPointer is publishedRPCs refusing a ze:rpc pointer at a module
// the fully linked process does not hold.
var errUnlinkedPointer = errors.New("ze:rpc points at a module no linked component declares")

// errNoPublishedRPC is publishedRPCs refusing a loader that publishes no rpc.
var errNoPublishedRPC = errors.New("the loaded YANG publishes no rpc, so no published rpc can be judged")

// unservedRPCs answers the declarations whose wire method no handler in served
// answers. A declaration a caller can read and no dispatcher answers is the
// orphan AC-15 names: the method is published, and sending it fails.
func unservedRPCs(declarations []RPCDeclaration, served map[string]bool) []RPCDeclaration {
	var orphans []RPCDeclaration
	for _, rpc := range declarations {
		if !served[rpc.WireMethod] {
			orphans = append(orphans, rpc)
		}
	}
	return orphans
}

// sortCommands puts the command table in a TOTAL order: wire method, then YANG
// path, then module.
//
// The script sorted on the wire method alone, with sort.Slice, which is not
// stable. One wire method reached from two YANG paths is common -- an interface
// unit is created from two places in the tree -- and those rows arrived in
// whatever order a map walk produced, so two runs of the same gate over the
// same tree printed the table in different orders. Measured 2026-08-26: five
// runs of the script, four orders, six to eight lines apart. That table is
// pasted into documents and read by diff, and a report that changes when
// nothing changed cannot be diffed at all.
func sortCommands(commands []CommandEntry) {
	sort.Slice(commands, func(i, j int) bool {
		if commands[i].WireMethod != commands[j].WireMethod {
			return commands[i].WireMethod < commands[j].WireMethod
		}
		if commands[i].YANGPath != commands[j].YANGPath {
			return commands[i].YANGPath < commands[j].YANGPath
		}
		return commands[i].Module < commands[j].Module
	})
}

// contractSatisfied is the gate's verdict, and it reads every orphan set the
// result carries: no YANG command node without a handler, no registered
// handler without a node, no local handler without a node, and no published
// rpc declaration without a handler.
//
// Every set the report prints decides the verdict. A section printed under a
// passing verdict is a finding nobody acts on, which is what the local-handler
// rows were until this read them.
//
// It is a function of its own because it is the whole of what the gate
// ANSWERS, and the handler halves cannot be reached from any fixture tree: the
// handlers come from the process's own registry, so a test that varies the
// tree varies only the node half. Named here, the verdict is driven directly.
func contractSatisfied(result *ValidationResult) bool {
	if len(result.OrphanYANG) > 0 {
		return false
	}
	if len(result.OrphanHandlers) > 0 {
		return false
	}
	if len(result.OrphanLocalHandlers) > 0 {
		return false
	}
	if len(result.OrphanRPCs) > 0 {
		return false
	}
	return len(result.ForeignPrefixes) == 0
}

// foreignPrefixes names every registration whose wire-method prefix is not the
// one plugindispatch.OwnerPrefix derives from the package that registered it,
// and every registration from a package that owns no prefix at all. The
// derivation is the whole rule: there is no table of owners to keep, so a
// subsystem cannot declare under another's prefix and a clash between two
// subsystems cannot be written (AC-10).
func foreignPrefixes(rpcs []registration) []string {
	var violations []string
	for _, rpc := range rpcs {
		owned, err := plugindispatch.OwnerPrefix(rpc.registrar)
		if err != nil {
			violations = append(violations, rpc.method+" ("+err.Error()+")")
			continue
		}
		// The method is a handler's literal, so it is parsed here before its
		// prefix is trusted: a malformed method owns no prefix.
		prefix, _, err := ipc.ParseMethod(rpc.method)
		if err != nil {
			violations = append(violations, rpc.method+" ("+err.Error()+")")
			continue
		}
		if prefix == owned {
			continue
		}
		violations = append(violations, rpc.method+" (registered by "+rpc.registrar+
			", which owns "+owned+")")
	}
	return violations
}

// registration is the part of a builtin RPCRegistration the prefix check
// reads: its wire method and the package RegisterRPCs stamped on it.
type registration struct {
	method    string
	registrar string
}

// registrations reads the method and the stamped registrar of each builtin.
func registrations(rpcs []plugindispatch.RPCRegistration) []registration {
	out := make([]registration, 0, len(rpcs))
	for i := range rpcs {
		out = append(out, registration{method: rpcs[i].WireMethod, registrar: rpcs[i].Registrar()})
	}
	return out
}

// foreignCommandPrefixes names every ze:command node that no builtin handler
// serves and whose wire-method prefix is not the one plugindispatch.OwnerPrefix
// derives from the package that registered the node's YANG module. Such a
// command is answered by a local CLI handler or by a plugin process, so no
// RPCRegistration carries a registrar for it: the module's registrar is its
// second source, under the same rule (AC-10). A node served by a builtin
// handler is judged by foreignPrefixes, through the handler's registrar.
func foreignCommandPrefixes(commands []CommandEntry, served map[string]bool,
	registrarOf func(module string) (string, bool),
) []string {
	var violations []string
	for _, cmd := range commands {
		if served[cmd.WireMethod] {
			continue
		}
		registrar, ok := registrarOf(cmd.Module)
		if !ok {
			violations = append(violations, cmd.WireMethod+" (module "+cmd.Module+
				" was registered by no package)")
			continue
		}
		owned, err := plugindispatch.OwnerPrefix(registrar)
		if err != nil {
			violations = append(violations, cmd.WireMethod+" (module "+cmd.Module+": "+err.Error()+")")
			continue
		}
		prefix, _, _ := strings.Cut(cmd.WireMethod, ":")
		if prefix == owned {
			continue
		}
		violations = append(violations, cmd.WireMethod+" (module "+cmd.Module+" registered by "+
			registrar+", which owns "+owned+")")
	}
	return violations
}

// yangPathToCLIPath turns the tree path into the words an operator types.
func yangPathToCLIPath(path string) string {
	return strings.ReplaceAll(path, " > ", " ")
}

// collectLocalHandlers answers every command path registered from source under
// root, sorted.
func collectLocalHandlers(root string) ([]string, error) {
	paths, err := scanLocalHandlers(root)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(paths))
	for path := range paths {
		out = append(out, path)
	}
	slices.Sort(out)
	return out, nil
}

// localCommandRegistryFiles answers the source files that register a local
// command handler.
//
// Owners register their local commands from register.go or register_*.go
// through the importable registry rather than from cmd/ze. Both forms are
// scanned under internal/ and cmd/ze, excluding test files. Until the
// command-provider aggregator lands, this filesystem walk is what keeps the
// YANG/handler contract honest.
func localCommandRegistryFiles(root string) ([]string, error) {
	candidates, err := filepath.Glob(filepath.Join(root, "cmd", "ze", "*", "register*.go"))
	if err != nil {
		return nil, err
	}
	files := []string{filepath.Join(root, "cmd", "ze", "main.go")}
	for _, path := range candidates {
		if LocalCommandRegistrySource(path) {
			files = append(files, path)
		}
	}

	internalRoot := filepath.Join(root, "internal")
	walkErr := filepath.Walk(internalRoot, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			// A tree with no internal/ registers no local handler, and a file
			// that VANISHED between the walk listing it and this callback was
			// never part of the tree either: another session shares this
			// checkout (internal/le/repo/inventory, vanished). Anything else is a part
			// of the tree this scan cannot read, and a scan that silently
			// skips a registration file reports every command it holds as orphaned
			// in one direction and none in the other.
			if path == internalRoot || vanished(path) {
				return filepath.SkipAll
			}
			return err
		}
		if info.IsDir() {
			return nil
		}
		if !LocalCommandRegistrySource(path) {
			return nil
		}
		// Every registration source is read, because registration is where a
		// local handler is declared and collectLocalHandlersFromFile keeps only the
		// calls under the `command` package name. A list of owner directories
		// here was a second declaration of who registers: the help plugin
		// registered `help command` and `help ai` and was reported as having
		// no handler because its directory was not on the list.
		files = append(files, path)
		return nil
	})
	if walkErr != nil {
		return nil, walkErr
	}
	slices.Sort(files)
	return files, nil
}

// LocalCommandRegistrySource recognizes the owner's registration files at
// both discovery roots without counting tests or source backups as handlers.
// It is the one declaration of which files register a local command: the
// ui/le-docvalid-answers fixture snapshots exactly these files into the tree
// it runs the command contract over, so it MUST NOT keep a list of its own.
func LocalCommandRegistrySource(path string) bool {
	name := filepath.Base(path)
	if name == "register.go" {
		return true
	}
	if !strings.HasPrefix(name, "register_") {
		return false
	}
	if !strings.HasSuffix(name, ".go") {
		return false
	}
	return !strings.HasSuffix(name, "_test.go")
}

// vanished reports whether path is gone from the filesystem, which is how a
// read failure in a SHARED checkout is told from one this scan must report.
// The precedent and the reason are internal/le/repo/inventory, vanished.
func vanished(path string) bool {
	_, err := os.Lstat(path)
	return errors.Is(err, fs.ErrNotExist)
}

// scanLocalHandlers answers every command path registered from source under
// root, each with the daemon path its registration declares
// (registry.Meta.DaemonPath), empty when the path is its own daemon path.
func scanLocalHandlers(root string) (map[string]string, error) {
	files, err := localCommandRegistryFiles(root)
	if err != nil {
		return nil, err
	}
	paths := map[string]string{}
	for _, path := range files {
		if err := collectLocalHandlersFromFile(path, paths); err != nil {
			return nil, err
		}
	}
	return paths, nil
}

// collectLocalHandlersFromFile records every command path registered by the
// file at path, with the daemon path its registration declares.
//
// Every registration is a call under the `command` package name
// (localRegistrar). A command that answers with DATA registers a local handler too:
// command.RegisterLocalData builds one from the data handler so `ze <verb>`
// and `ze cli -c` render through one path (localRegistrar). Omitting those names reported twelve
// YANG commands as having no handler on the day they were converted, when
// every one of them had gained one.
//
// The path is read from a string literal or from a string constant the same
// file declares (registeredPath). Any other first argument REFUSES the scan
// and names the line: skipping it, as this reader once did, reported the
// command as having no handler while its owner registered one, and counted a
// population the scan did not know (ai/rules/evidence.md).
func collectLocalHandlersFromFile(path string, paths map[string]string) error {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		return err
	}
	constants := fileStringConstants(file)
	var unquoteErr error
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok || len(call.Args) == 0 {
			return true
		}
		selector, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if !localRegistrar(selector) {
			return true
		}
		cmdPath, ok := registeredPath(call.Args[0], constants)
		if !ok {
			unquoteErr = fmt.Errorf("%s: %w", fset.Position(call.Pos()), errUnreadablePath)
			return false
		}
		daemonPath, err := declaredDaemonPath(call.Args[1:])
		if err != nil {
			// The refusal names the registration, so the reader goes straight
			// to the line that must spell its DaemonPath as a literal.
			unquoteErr = fmt.Errorf("%s: registration %q: %w", fset.Position(call.Pos()), cmdPath, err)
			return false
		}
		paths[cmdPath] = daemonPath
		return true
	})
	return unquoteErr
}

// errUnreadablePath is collectLocalHandlersFromFile refusing a registration
// whose path it cannot read from source.
var errUnreadablePath = errors.New("registers a local command under a path that is neither a " +
	"string literal nor a string constant this file declares, so the yang contract cannot read " +
	"it from source: declare the path constant in the registration file, or write it as a literal")

// registeredPath answers the command path a registration's first argument
// spells: a string literal, a concatenation of them, or the name of a string
// constant in constants.
func registeredPath(expr ast.Expr, constants map[string]string) (string, bool) {
	if name, ok := expr.(*ast.Ident); ok {
		value, found := constants[name.Name]
		return value, found
	}
	return stringLiteral(expr)
}

// fileStringConstants answers every constant the file declares at top level
// whose value is a string literal, by name.
//
// The scope is the FILE, not the package: the frozen tree the
// ui/le-docvalid-answers fixture runs this contract over holds the
// registration files alone (LocalCommandRegistrySource), so a constant read
// from a sibling file would resolve in the checkout and refuse in the fixture.
// A constant declared beside the registration that uses it is readable on both.
func fileStringConstants(file *ast.File) map[string]string {
	constants := map[string]string{}
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok {
			continue
		}
		if gen.Tok != token.CONST {
			continue
		}
		for _, spec := range gen.Specs {
			value, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for i, name := range value.Names {
				if i >= len(value.Values) {
					break
				}
				text, ok := stringLiteral(value.Values[i])
				if !ok {
					continue
				}
				constants[name.Name] = text
			}
		}
	}
	return constants
}

// daemonPathField is the registry.Meta field naming a local command's daemon
// path.
const daemonPathField = "DaemonPath"

// declaredDaemonPath answers the DaemonPath a registration's registry.Meta
// literal sets, empty when it sets none. The value must be a string literal:
// a scan reading source cannot resolve a name, and guessing would report the
// command served where it is not, so a non-literal value is refused.
func declaredDaemonPath(args []ast.Expr) (string, error) {
	for _, arg := range args {
		literal, ok := arg.(*ast.CompositeLit)
		if !ok {
			continue
		}
		for _, element := range literal.Elts {
			field, ok := element.(*ast.KeyValueExpr)
			if !ok {
				continue
			}
			key, ok := field.Key.(*ast.Ident)
			if !ok {
				continue
			}
			if key.Name != daemonPathField {
				continue
			}
			value, ok := field.Value.(*ast.BasicLit)
			if !ok {
				return "", errors.New("registry.Meta.DaemonPath must be a string literal, so the yang contract can read it from source")
			}
			if value.Kind != token.STRING {
				return "", errors.New("registry.Meta.DaemonPath must be a string literal, so the yang contract can read it from source")
			}
			return strconv.Unquote(value.Value)
		}
	}
	return "", nil
}

// walkEntry collects every ze:command node under entry.
//
// Only a `config false` container is walked, which is what BuildCommandTree
// does: the command tree is the operational half of the schema.
func walkEntry(entry yang.Cursor, path, module string, commands *[]CommandEntry) {
	for cursor := range entry.Children() {
		child := cursor.Node()
		if child.Config != model.False {
			continue
		}
		if child.IsOperationSection() {
			continue
		}
		childPath := path + child.Name
		wm := yang.GetCommandExtension(child)
		if wm != "" {
			*commands = append(*commands, CommandEntry{
				WireMethod: wm,
				YANGPath:   childPath,
				Module:     module,
			})
		}
		if len(child.Children) != 0 {
			var tb textbuf.Buffer
			walkEntry(cursor, tb.Str(childPath).Str(" > ").String(), module, commands)
		}
	}
}
