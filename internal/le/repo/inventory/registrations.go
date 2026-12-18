// Design: docs/architecture/plugin/feature-gates.md -- membership is reachable registration, not literal census.
// Related: expressions.go -- exact metadata expressions; source.go -- target build population.
package repoinventory

import (
	"fmt"
	"go/ast"
	"path"
	"slices"
	"strings"
)

const registrationPackage = "internal/component/plugin/registry"
const moduleRegistrationPackage = "internal/component/config/yang"
const registrationFunction = "Register"
const configNeedFunction = "AddConfigNeed"
const moduleRegistrationFunction = "RegisterModule"
const compiledModuleRegistrationFunction = "RegisterCompiledModule"

// configNeedProviders is the field of a registry.ConfigNeed the walk reads.
const configNeedProviders = "Providers"

// registeredPlugin retains report-only metadata that Plugin's published shape
// does not carry, without dropping the family support fields of Inventory.
type registeredPlugin struct {
	plugin        Plugin
	yang          string
	yangFile      string
	routeEncoder  bool
	configBuilder bool
}

// declaredNeed is one registry.AddConfigNeed call the walk reached: the plugin
// it is added to, the providers it names, and the call, for a refusal.
type declaredNeed struct {
	owner     string
	providers []string
	call      sourceExpr
}

type registrations struct {
	eval             *expression
	active           map[*ast.FuncDecl]bool
	visited          map[*ast.FuncDecl]bool
	plugins          map[string]registeredPlugin
	needs            []declaredNeed
	modules          map[string]string
	moduleIdentities map[string]bool
}

// initializationScope distinguishes a function's lexical block from a package
// initializer expression, which has no enclosing local block.
type initializationScope struct {
	file *ast.File
	pkg  *sourcePackage
	body *ast.BlockStmt
}

// DeclaredPlugins resolves every registration the committed build's init walk
// reaches through retained declarations. It returns no partial list when a
// declaration or its metadata is unresolved. It answers what the source
// declares, never that nothing else registers: the registry seal, the
// registration-sites check and the comparison with the built ze's registry
// (internal/le/plugin/registered) answer that.
func (s *Snapshot) DeclaredPlugins() ([]Plugin, error) {
	reader, err := s.declaredRegistrations()
	if err != nil {
		return nil, err
	}
	registrations := sortedRegistrations(reader)
	result := make([]Plugin, 0, len(registrations))
	for index := range registrations {
		result = append(result, registrations[index].plugin)
	}
	return result, nil
}

// declaredRegistrations walks every package initializer of the snapshot
// through retained declarations, and keeps what the walk resolved per plugin:
// the registration, its YANG document, its route encoder and the module
// identities. DeclaredPlugins and the inventory
// report both read it, so the two cannot disagree about the population. It
// refuses a walk that found no registration rather than answer an empty one.
func (s *Snapshot) declaredRegistrations() (*registrations, error) {
	reader, err := s.walkRegistrations()
	if err != nil {
		return nil, err
	}
	if err := s.refuseEmpty(reader); err != nil {
		return nil, err
	}
	return reader, nil
}

func sortedRegistrations(reader *registrations) []registeredPlugin {
	result := make([]registeredPlugin, 0, len(reader.plugins))
	for name := range reader.plugins {
		result = append(result, reader.plugins[name])
	}
	slices.SortFunc(result, func(a, b registeredPlugin) int { return strings.Compare(a.plugin.Name, b.plugin.Name) })
	return result
}

// refuseEmpty refuses a walk that found no registration: an empty population
// is an unreadable composition, never an answer.
func (s *Snapshot) refuseEmpty(reader *registrations) error {
	if len(reader.plugins) == 0 {
		return fmt.Errorf("committed Linux le at %s registers no plugins; commit its composition imports before publishing inventory", s.revision)
	}
	return nil
}

// walkRegistrations follows every package initializer of the snapshot. A call
// it cannot resolve to a retained declaration, and a bodyless function, are
// opaque: their operands are walked, and no body is followed for them.
func (s *Snapshot) walkRegistrations() (*registrations, error) {
	reader := &registrations{eval: s.evaluator(), active: make(map[*ast.FuncDecl]bool), visited: make(map[*ast.FuncDecl]bool), plugins: make(map[string]registeredPlugin), modules: make(map[string]string)}
	reader.moduleIdentities = make(map[string]bool)
	packages := make([]string, 0, len(s.packages))
	for dir := range s.packages {
		packages = append(packages, dir)
	}
	slices.Sort(packages)
	for _, dir := range packages {
		for _, initializer := range s.packages[dir].initializerValues {
			scope := initializationScope{file: initializer.file, pkg: initializer.pkg}
			if err := reader.node(initializer.value, scope, false); err != nil {
				return nil, err
			}
		}
		for _, initializer := range s.packages[dir].initializers {
			if err := reader.function(initializer, false); err != nil {
				return nil, err
			}
		}
	}
	if err := reader.applyConfigNeeds(); err != nil {
		return nil, err
	}
	return reader, nil
}

// applyConfigNeeds adds each provider a reached registry.AddConfigNeed names to
// its owner's optional dependencies, once, as the registry does. It runs after
// the whole walk, because the walk visits packages by directory and can reach a
// need before the registration it is added to. Providers of several packages
// keep the order of that walk, which is not always the order Go runs their
// init. An owner with no reached registration is refused: the registry refuses
// that call at init.
func (r *registrations) applyConfigNeeds() error {
	for _, need := range r.needs {
		registration, registered := r.plugins[need.owner]
		if !registered {
			return r.eval.problem(need.call, "config need is added to plugin "+need.owner+", which no reachable registration declares")
		}
		for _, provider := range need.providers {
			if !slices.Contains(registration.plugin.OptionalDependencies, provider) {
				registration.plugin.OptionalDependencies = append(registration.plugin.OptionalDependencies, provider)
			}
		}
		r.plugins[need.owner] = registration
	}
	return nil
}

// function follows the finite init call graph, never a callback merely passed
// as a value. A registration reached under runtime control is not a known member.
func (r *registrations) function(function sourceFunction, conditional bool) error {
	if r.active[function.decl] {
		return nil
	}
	if !conditional && r.visited[function.decl] {
		return nil
	}
	if len(r.active) == 128 {
		return fmt.Errorf("committed initialization exceeds 128 call steps at %s.%s; simplify registration initialization", function.pkg.dir, function.decl.Name.Name)
	}
	r.active[function.decl] = true
	defer delete(r.active, function.decl)
	if !conditional {
		r.visited[function.decl] = true
	}
	scope := initializationScope{file: function.file, pkg: function.pkg, body: function.decl.Body}
	return r.node(function.decl.Body, scope, conditional)
}

func (r *registrations) node(node ast.Node, function initializationScope, conditional bool) error {
	if node == nil {
		return nil
	}
	switch current := node.(type) {
	case *ast.FuncLit:
		return nil
	case *ast.IfStmt:
		if err := r.node(current.Init, function, conditional); err != nil {
			return err
		}
		if err := r.node(current.Cond, function, conditional); err != nil {
			return err
		}
		if err := r.node(current.Body, function, true); err != nil {
			return err
		}
		return r.node(current.Else, function, true)
	case *ast.ForStmt:
		if err := r.node(current.Init, function, conditional); err != nil {
			return err
		}
		if err := r.node(current.Cond, function, conditional); err != nil {
			return err
		}
		if err := r.node(current.Post, function, true); err != nil {
			return err
		}
		return r.node(current.Body, function, true)
	case *ast.RangeStmt:
		if err := r.node(current.X, function, conditional); err != nil {
			return err
		}
		return r.node(current.Body, function, true)
	case *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt:
		return r.children(node, function, true)
	case *ast.CallExpr:
		// Execution MUST consume this normalized source and its declaration
		// classification, never dispatch the original alias/parentheses again.
		callee, declared, err := r.callableSource(current, function)
		if err != nil {
			// The call is opaque: its operands still run here, so a
			// registration among them is read, and no owner is invented
			// for the call itself. A registration reached only through
			// it is not declared; the build comparison refuses that tree.
			if err := r.node(current.Fun, function, conditional); err != nil {
				return err
			}
			for _, argument := range current.Args {
				if err := r.node(argument, function, conditional); err != nil {
					return err
				}
			}
			return nil
		}
		// A method's receiver may be a call or a literal (method resolves
		// any typed receiver), and Go evaluates it before the arguments, so
		// x().M() executes x() here. Through an alias (f := x().M; f()) the
		// receiver ran where the method value was taken, so it is not run
		// again at the call.
		if selector, selected := callee.value.(*ast.SelectorExpr); selected {
			if ast.Unparen(current.Fun) == callee.value {
				if _, imported := r.eval.callableImport(callee, selector); !imported {
					if err := r.node(selector.X, function, conditional); err != nil {
						return err
					}
				}
			}
		}
		for _, argument := range current.Args {
			if err := r.node(argument, function, conditional); err != nil {
				return err
			}
		}
		if closure, immediate := callee.value.(*ast.FuncLit); immediate {
			return r.node(closure.Body, initializationScope{file: callee.file, pkg: callee.pkg, body: closure.Body}, conditional)
		}
		if registerModule := r.moduleCall(callee); declared && registerModule != "" {
			if conditional {
				return r.eval.problem(sourceExpr{value: current, file: function.file, pkg: function.pkg}, "YANG registration depends on an unresolved condition or iteration")
			}
			if registerModule == compiledModuleRegistrationFunction {
				return r.registerCompiledModule(current, function)
			}
			return r.registerModule(current, function)
		}
		if registryFunction := r.registryCall(callee); declared && registryFunction != "" {
			if conditional {
				return r.eval.problem(sourceExpr{value: current, file: function.file, pkg: function.pkg}, "plugin registration depends on an unresolved condition or iteration")
			}
			if registryFunction == configNeedFunction {
				return r.configNeed(current, function)
			}
			return r.register(current, function)
		}
		if declared {
			called, found := r.eval.function(callee)
			if !found {
				return r.eval.problem(sourceExpr{value: current, file: function.file, pkg: function.pkg}, "callable declaration has unresolved execution ownership")
			}
			if called.decl.Body == nil {
				// A bodyless function has no Go body the walk could read
				// for a registration, so it is opaque.
				return nil
			}
			if err := r.function(called, conditional); err != nil {
				return err
			}
		}
		return nil
	}
	return r.children(node, function, conditional)
}

// children walks immediate children only; node owns control-flow handling and
// closure exclusion, so nesting cannot accidentally turn a callback into init.
func (r *registrations) children(node ast.Node, function initializationScope, conditional bool) error {
	var result error
	first := true
	ast.Inspect(node, func(child ast.Node) bool {
		if first {
			first = false
			return true
		}
		if child == nil || result != nil {
			return false
		}
		result = r.node(child, function, conditional)
		return false
	})
	return result
}

// registryCall answers which function of the plugin registry callee names, when
// the walk reads that function's arguments, and "" for every other callee.
func (r *registrations) registryCall(callee sourceExpr) string {
	return r.registrationCall(callee, registrationPackage)
}

// moduleCall is registryCall for the YANG module registry.
func (r *registrations) moduleCall(callee sourceExpr) string {
	return r.registrationCall(callee, moduleRegistrationPackage)
}

func (r *registrations) registrationCall(callee sourceExpr, registry string) string {
	var name, directory string
	switch node := callee.value.(type) {
	case *ast.Ident:
		name, directory = node.Name, callee.pkg.dir
	case *ast.SelectorExpr:
		name = node.Sel.Name
		directory, _ = r.eval.callableImport(callee, node)
	}
	if directory != registry {
		return ""
	}
	if !registrationAPI(directory, name) {
		return ""
	}
	return name
}

func (r *registrations) registerModule(call *ast.CallExpr, function initializationScope) error {
	source := sourceExpr{value: call, file: function.file, pkg: function.pkg}
	if len(call.Args) != 2 {
		return r.eval.problem(source, "yang.RegisterModule requires name and content")
	}
	name, err := r.eval.text(sourceExpr{value: call.Args[0], file: function.file, pkg: function.pkg})
	if err != nil {
		return err
	}
	// The module's directory comes from the walk that resolved its content,
	// never from a search of committed .yang files by module name: that
	// search also finds test copies of a module, such as those under
	// internal/le/yang/migration/testdata.
	document, origin, err := r.eval.textFrom(sourceExpr{value: call.Args[1], file: function.file, pkg: function.pkg})
	if err != nil {
		return err
	}
	if yangModuleName(document) == "" {
		return r.eval.problem(source, "registered YANG has no module identity")
	}
	if _, duplicate := r.modules[name]; duplicate {
		return r.eval.problem(source, "multiple reachable YANG registrations claim "+name)
	}
	var directory string
	switch origin.kind {
	case textOriginEmbed:
		// The embedded file is the module's committed source.
		directory = path.Dir(origin.file)
	case textOriginGo:
		// A Go string names no committed file, so the module belongs to the
		// package whose registration makes it one.
		directory = function.pkg.dir
	case textOriginMixed:
		return r.eval.problem(source, "registered YANG content joins an embedded file with other text, so no committed file is its source: register the //go:embed variable alone")
	case textOriginUnspecified:
		return r.eval.problem(source, "registered YANG content has no resolved origin")
	}
	r.modules[name] = directory
	r.moduleIdentities[yangModuleName(document)] = true
	return nil
}

func (r *registrations) register(call *ast.CallExpr, function initializationScope) error {
	if len(call.Args) != 1 {
		return r.eval.problem(sourceExpr{value: call, file: function.file, pkg: function.pkg}, "registry.Register requires one declaration")
	}
	source := sourceExpr{value: call.Args[0], file: function.file, pkg: function.pkg}
	literal, err := r.literal(source, function)
	if err != nil {
		return err
	}
	registration, err := r.metadata(literal)
	if err != nil {
		return err
	}
	if _, duplicate := r.plugins[registration.plugin.Name]; duplicate {
		return r.eval.problem(source, "multiple reachable registrations claim plugin "+registration.plugin.Name)
	}
	r.plugins[registration.plugin.Name] = registration
	return nil
}

// configNeed reads the owner and the providers of a registry.AddConfigNeed call.
// It refuses the providers the registry refuses, an empty one and the owner
// itself: the registry then adds nothing, so listing the others would publish
// dependencies the built ze lacks. The path and the value of the need are not
// inventory, so they are not read.
func (r *registrations) configNeed(call *ast.CallExpr, function initializationScope) error {
	source := sourceExpr{value: call, file: function.file, pkg: function.pkg}
	if len(call.Args) != 2 {
		return r.eval.problem(source, "registry.AddConfigNeed requires an owner and a config need")
	}
	owner, err := r.eval.text(sourceExpr{value: call.Args[0], file: function.file, pkg: function.pkg})
	if err != nil {
		return err
	}
	need, err := r.literal(sourceExpr{value: call.Args[1], file: function.file, pkg: function.pkg}, function)
	if err != nil {
		return err
	}
	literal, ok := need.value.(*ast.CompositeLit)
	if !ok {
		return r.eval.problem(need, "config need is not a literal")
	}
	var providers []string
	for _, element := range literal.Elts {
		pair, keyed := element.(*ast.KeyValueExpr)
		if !keyed {
			return r.eval.problem(need, "config need uses positional metadata")
		}
		key, named := pair.Key.(*ast.Ident)
		if !named {
			return r.eval.problem(need, "config need field is not named")
		}
		if key.Name != configNeedProviders {
			continue
		}
		providers, err = r.eval.texts(sourceExpr{value: pair.Value, file: need.file, pkg: need.pkg})
		if err != nil {
			return err
		}
	}
	if len(providers) == 0 {
		return r.eval.problem(need, "config need names no provider")
	}
	if slices.Contains(providers, "") {
		return r.eval.problem(need, "config need names an empty provider, which registry.AddConfigNeed refuses")
	}
	if slices.Contains(providers, owner) {
		return r.eval.problem(need, "config need of plugin "+owner+" names that plugin as its own provider, which registry.AddConfigNeed refuses")
	}
	r.needs = append(r.needs, declaredNeed{owner: owner, providers: providers, call: source})
	return nil
}

func (r *registrations) literal(source sourceExpr, function initializationScope) (sourceExpr, error) {
	for range 64 {
		if _, ok := source.value.(*ast.CompositeLit); ok {
			return source, nil
		}
		if name, ok := source.value.(*ast.Ident); ok {
			if err := r.refuseMutation(name, function); err != nil {
				return sourceExpr{}, err
			}
		}
		resolved, err := r.eval.target(source)
		if err != nil {
			return sourceExpr{}, err
		}
		source = resolved
	}
	return sourceExpr{}, r.eval.problem(source, "registration declaration exceeds 64 steps")
}

func (r *registrations) refuseMutation(name *ast.Ident, function initializationScope) error {
	var result error
	if function.body != nil {
		ast.Inspect(function.body, func(node ast.Node) bool {
			assignment, ok := node.(*ast.AssignStmt)
			if !ok {
				return true
			}
			for _, left := range assignment.Lhs {
				field, ok := left.(*ast.SelectorExpr)
				if !ok || !metadataField(field.Sel.Name) {
					continue
				}
				owner, ok := field.X.(*ast.Ident)
				if !ok {
					continue
				}
				if sameBinding(owner, name, sourceExpr{file: function.file, pkg: function.pkg}) {
					result = r.eval.problem(sourceExpr{value: left, file: function.file, pkg: function.pkg}, "registration metadata is mutated after declaration")
				}
			}
			return result == nil
		})
	}
	if result != nil {
		return result
	}
	source := sourceExpr{value: name, file: function.file, pkg: function.pkg}
	reference, found, _ := r.eval.reference(source)
	if !found {
		return r.eval.problem(source, "registration declaration has ambiguous mutation ownership")
	}
	return r.eval.writes(reference, registrationFieldWrites)
}

// metadataField reports whether name is a field the walk reads from a
// registration or a config need, so a write to it after the declaration refuses
// the declaration.
func metadataField(name string) bool {
	switch name {
	case configNeedProviders:
		return true
	case "Name", "Description", "Families", "CapabilityCodes", "Dependencies", "OptionalDependencies", "StartAfter", "ConfigRoots", "RFCs", "Features", "DataPlane", "YANG", "RunEngine", "InProcessNLRIDecoder", "InProcessNLRIEncoder", "InProcessRouteEncoder", "InProcessConfigNLRIBuilder":
		return true
	}
	return false
}

func (r *registrations) metadata(source sourceExpr) (registeredPlugin, error) {
	literal, ok := source.value.(*ast.CompositeLit)
	if !ok {
		return registeredPlugin{}, r.eval.problem(source, "registration is not a literal")
	}
	registration := registeredPlugin{}
	seen := make(map[string]bool)
	for _, element := range literal.Elts {
		pair, ok := element.(*ast.KeyValueExpr)
		if !ok {
			return registeredPlugin{}, r.eval.problem(source, "registration uses positional metadata")
		}
		key, ok := pair.Key.(*ast.Ident)
		if !ok {
			return registeredPlugin{}, r.eval.problem(source, "registration field is not named")
		}
		if seen[key.Name] {
			return registeredPlugin{}, r.eval.problem(source, "registration repeats field "+key.Name)
		}
		seen[key.Name] = true
		value := sourceExpr{value: pair.Value, file: source.file, pkg: source.pkg}
		if err := r.field(&registration, key.Name, value); err != nil {
			return registeredPlugin{}, err
		}
	}
	if registration.plugin.Name == "" {
		return registeredPlugin{}, r.eval.problem(source, "plugin name is empty")
	}
	if registration.plugin.SourceDir == "" {
		return registeredPlugin{}, r.eval.problem(source, "plugin engine has no resolved defining package")
	}
	files, err := r.yangFiles(registration.plugin.SourceDir, registration.yangFile, registration.yang)
	if err != nil {
		return registeredPlugin{}, err
	}
	registration.plugin.YANGFiles = files
	registration.plugin.HasYANG = registration.yang != ""
	return registration, nil
}

func (r *registrations) field(registration *registeredPlugin, field string, source sourceExpr) error {
	p := &registration.plugin
	var err error
	switch field {
	case "Name":
		p.Name, err = r.eval.text(source)
	case "Description":
		p.Description, err = r.eval.text(source)
	case "Features":
		p.Features, err = r.eval.text(source)
	case "DataPlane":
		p.DataPlane, err = r.eval.text(source)
	case "YANG":
		registration.yangFile, registration.yang, err = r.eval.schemaSource(source)
	case "Families":
		p.Families, err = r.eval.texts(source)
	case "Dependencies":
		p.Dependencies, err = r.eval.texts(source)
	case "OptionalDependencies":
		p.OptionalDependencies, err = r.eval.texts(source)
	case "StartAfter":
		p.StartAfter, err = r.eval.texts(source)
	case "ConfigRoots":
		p.ConfigRoots, err = r.eval.texts(source)
	case "RFCs":
		p.RFCs, err = r.eval.texts(source)
	case "CapabilityCodes":
		p.Capabilities, err = r.eval.octets(source)
	case "RunEngine":
		p.SourceDir, err = r.engineSource(source)
	case "InProcessNLRIDecoder":
		p.HasDecoder, err = r.functionPresent(source)
	case "InProcessNLRIEncoder":
		p.HasEncoder, err = r.functionPresent(source)
	case "InProcessRouteEncoder":
		registration.routeEncoder, err = r.functionPresent(source)
	case "InProcessConfigNLRIBuilder":
		registration.configBuilder, err = r.functionPresent(source)
	}
	return err
}

func (r *registrations) engineSource(source sourceExpr) (string, error) {
	if _, closure := source.value.(*ast.FuncLit); closure {
		return source.pkg.dir, nil
	}
	function, found := r.eval.function(source)
	if found {
		return function.pkg.dir, nil
	}
	return "", r.eval.problem(source, "RunEngine has an unsupported or ambiguous defining package")
}

func (r *registrations) functionPresent(source sourceExpr) (bool, error) {
	if predeclaredIdentifier(source, "nil") {
		return false, nil
	}
	_, err := r.engineSource(source)
	return err == nil, err
}

func (r *registrations) yangFiles(source, compiledSource, document string) ([]string, error) {
	directory := path.Join(source, yangDirectory)
	switch {
	case compiledSource != "":
		directory = path.Dir(compiledSource)
	case document != "":
		module := yangModuleName(document)
		if module == "" {
			return nil, fmt.Errorf("plugin schema from %s has no module identity; correct its committed YANG declaration", source)
		}
		found := ""
		for _, name := range r.eval.snapshot.paths {
			if !strings.HasSuffix(name, yangSuffix) {
				continue
			}
			if yangModuleName(string(r.eval.snapshot.blobs[name])) != module {
				continue
			}
			if found != "" {
				return nil, fmt.Errorf("committed schema %s has ambiguous sources %s and %s; give each module one source", module, found, name)
			}
			found = name
		}
		if found == "" {
			return nil, fmt.Errorf("committed schema %s from %s has no source blob; commit its YANG file", module, source)
		}
		directory = path.Dir(found)
	}
	var result []string
	for _, name := range r.eval.snapshot.directories[directory] {
		if strings.HasSuffix(name, yangSuffix) {
			result = append(result, name)
		}
	}
	slices.Sort(result)
	return result, nil
}
