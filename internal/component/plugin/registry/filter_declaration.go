// Design: docs/architecture/api/process-protocol.md -- Filter Declaration (Stage 1)
// Related: registry.go -- the other runtime seams the plugin server fills

package registry

import (
	"errors"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// DeclaredFilter is one Stage 1 filter declaration in the form the subsystem
// that runs filters judges: the name it answers for, exactly or by pattern,
// its direction, and the route fields it reads and sets. It is a value:
// nothing in it points into the plugin's declaration.
type DeclaredFilter struct {
	Name        string              // exact filter name; empty when Pattern is set
	Pattern     *regexp.Regexp      // anchored to the whole name; nil when Name is set
	PatternText string              // the expression as the plugin declared it
	Direction   rpc.FilterDirection // explicit import/export restriction, or both
	Reads       []string            // route fields read, rpc.FilterFieldRaw included
	Sets        []string            // route fields the filter may set
}

// Covers reports whether the declaration answers for filter name.
func (d *DeclaredFilter) Covers(name string) bool {
	if d.Pattern != nil {
		return d.Pattern.MatchString(name)
	}
	return d.Name == name
}

// AllowsDirection reports whether an attachment can run the filter. Only an
// explicit import or export declaration restricts it; unspecified retains the
// compiler's existing behavior, without adding a default or wire validation.
func (d *DeclaredFilter) AllowsDirection(direction rpc.FilterDirection) bool {
	if d.Direction == rpc.FilterImport {
		return direction == rpc.FilterImport
	}
	if d.Direction == rpc.FilterExport {
		return direction == rpc.FilterExport
	}
	return true
}

// Label names the declaration in an operator message: its name, or its
// pattern.
func (d *DeclaredFilter) Label() string {
	if d.Pattern != nil {
		return "pattern " + d.PatternText
	}
	return d.Name
}

// ReadsRaw reports whether the filter declared the raw UPDATE body read.
func (d *DeclaredFilter) ReadsRaw() bool {
	return slices.Contains(d.Reads, rpc.FilterFieldRaw)
}

// FindDeclaredFilter answers the declaration that serves filter name: the one
// declaring it exactly, else the first pattern that covers it.
func FindDeclaredFilter(declared []DeclaredFilter, name string) (*DeclaredFilter, bool) {
	var covering *DeclaredFilter
	for i := range declared {
		d := &declared[i]
		if d.Pattern == nil && d.Name == name {
			return d, true
		}
		if covering == nil && d.Pattern != nil && d.Pattern.MatchString(name) {
			covering = d
		}
	}
	return covering, covering != nil
}

// LabelDeclaredFilters joins every declaration's label, for a refusal that
// lists what a plugin offers.
func LabelDeclaredFilters(declared []DeclaredFilter) string {
	labels := make([]string, len(declared))
	for i := range declared {
		labels[i] = declared[i].Label()
	}
	return strings.Join(labels, ", ")
}

// CompileFilterDeclarations turns a plugin's Stage 1 filters into declared
// filters, refusing an entry with both a name and a pattern, with neither, or
// with a pattern that does not compile. The name "*" was the text era's
// wildcard; a plugin covering every name declares the pattern ".+".
func CompileFilterDeclarations(pluginName string, filters []rpc.FilterDecl) ([]DeclaredFilter, error) {
	declared := make([]DeclaredFilter, 0, len(filters))
	for i := range filters {
		d, err := compileFilterDeclaration(pluginName, &filters[i])
		if err != nil {
			return nil, err
		}
		declared = append(declared, d)
	}
	return declared, nil
}

func compileFilterDeclaration(pluginName string, f *rpc.FilterDecl) (DeclaredFilter, error) {
	var tb textbuf.Buffer
	tb.Str("plugin ").Quoted(pluginName).Str(" declares a filter ")
	if f.Name != "" && f.NamePattern != "" {
		return DeclaredFilter{}, errors.New(tb.Str("with both name ").Quoted(f.Name).Str(" and name-pattern ").
			Quoted(f.NamePattern).Str("; declare one of them (docs/plugin-development/protocol.md)").String())
	}
	if f.Name == "" && f.NamePattern == "" {
		return DeclaredFilter{}, errors.New(tb.Str("with neither name nor name-pattern; declare one of them " +
			"(docs/plugin-development/protocol.md)").String())
	}
	if f.Name == "*" {
		return DeclaredFilter{}, errors.New(tb.Str(`named "*", the wildcard of the text era; declare ` +
			`"name-pattern": ".+" to answer for every name (docs/plugin-development/protocol.md)`).String())
	}
	if f.Readvertise && f.Direction == rpc.FilterImport {
		return DeclaredFilter{}, errors.New(tb.Str("with readvertise on an import-only filter; the stale " +
			"readvertise rail runs export chains, so declare direction export or both, or drop readvertise " +
			"(docs/architecture/api/process-protocol.md)").String())
	}
	if f.JudgesFinal && f.Direction == rpc.FilterImport {
		return DeclaredFilter{}, errors.New(tb.Str("with judges-final on an import-only filter; the pass over a " +
			"rewritten body runs export chains, so declare direction export or both, or drop judges-final " +
			"(docs/architecture/api/process-protocol.md)").String())
	}
	if f.PeersWait && f.Direction == rpc.FilterExport {
		return DeclaredFilter{}, errors.New(tb.Str("with peers-wait on an export-only filter; a peer waits for " +
			"the filters that judge the routes it sends, so declare direction import or both, or drop peers-wait " +
			"(docs/architecture/api/process-protocol.md)").String())
	}
	d := DeclaredFilter{
		Name: f.Name, Direction: f.Direction,
		Reads: append([]string(nil), f.Reads...), Sets: append([]string(nil), f.Sets...),
	}
	if f.NamePattern == "" {
		return d, nil
	}
	pattern, err := regexp.Compile("^(?:" + f.NamePattern + ")$")
	if err != nil {
		return DeclaredFilter{}, errors.New(tb.Str("whose name-pattern ").Quoted(f.NamePattern).
			Str(" is not an RE2 expression: ").Err(err).String())
	}
	d.Pattern = pattern
	d.PatternText = f.NamePattern
	return d, nil
}

type filterDeclaredLookup struct {
	query func(process string) ([]DeclaredFilter, bool)
}

type filterInsertionsLookup struct {
	query func() []ProcessFilterInsertions
}

type loadedPluginsLookup struct {
	query func() []string
}

type loadedPluginsInInstanceLookup struct {
	query func(instance string) []string
}

// filterDeclarations holds the two seams of filter declarations: the judge,
// filled from init() by the subsystem that runs filters, and the runtime
// answer, filled by the plugin server, which owns the running processes.
//
//nolint:gochecknoglobals // Package-level seams, same pattern as runtimeSessionReady.
var filterDeclarations struct {
	mu       sync.RWMutex
	check    func(pluginName string, declared []DeclaredFilter) error
	declared *filterDeclaredLookup
	// insertions answers the Stage 1 insertions of the running processes
	// no compiled registration describes (SetRuntimeFilterInsertions).
	insertions *filterInsertionsLookup
	// loaded answers the registry names of the plugins this daemon runs
	// (SetRuntimeLoadedPlugins).
	loaded *loadedPluginsLookup
	// loadedInInstance answers the plugins active for a specific network
	// instance (SetRuntimeLoadedPluginsForInstance).
	loadedInInstance *loadedPluginsInInstanceLookup
}

// SetFilterDeclarationCheck installs the judge of Stage 1 filter
// declarations: the vocabulary of what a filter reads and sets belongs to the
// subsystem that runs the filters, which the plugin server cannot import.
// Called from init() by that subsystem; nil removes it. It answers the judge
// it replaced, so a test that installs its own restores the one before it.
// After Seal it panics and installs nothing: the judge is registration.
func SetFilterDeclarationCheck(fn func(pluginName string, declared []DeclaredFilter) error) func(string, []DeclaredFilter) error {
	mu.RLock()
	defer mu.RUnlock()
	panicIfSealedLocked("SetFilterDeclarationCheck", "filter declaration check", "judge")
	filterDeclarations.mu.Lock()
	defer filterDeclarations.mu.Unlock()
	previous := filterDeclarations.check
	filterDeclarations.check = fn
	return previous
}

// ErrLoadedChainRefused marks a Stage 1 refusal of a chain reference that a
// loaded config already holds, as distinct from a refusal of the declaration
// alone. The config holding that chain cannot be applied, so the plugin
// server fails daemon startup on it, whatever the plugin's failure policy,
// the way a config reload refuses the same chain at load.
var ErrLoadedChainRefused = errors.New("a chain in the loaded config names a filter its plugin's declaration refuses")

// RefuseLoadedChain marks err, the judge's refusal of a chain reference a
// loaded config holds, as ErrLoadedChainRefused. The message stays the
// judge's own.
func RefuseLoadedChain(err error) error { return loadedChainRefusal{err: err} }

// loadedChainRefusal is the error RefuseLoadedChain answers: the judge's
// message, matching both the judge's error and ErrLoadedChainRefused.
type loadedChainRefusal struct{ err error }

func (r loadedChainRefusal) Error() string   { return r.err.Error() }
func (r loadedChainRefusal) Unwrap() []error { return []error{r.err, ErrLoadedChainRefused} }

// CheckFilterDeclarations compiles a plugin's Stage 1 filters and hands them
// to the installed judge. A build with no judge links no subsystem that runs
// filters, so a plugin declaring one is refused rather than accepted unjudged.
func CheckFilterDeclarations(pluginName string, filters []rpc.FilterDecl) error {
	if len(filters) == 0 {
		return nil
	}
	declared, err := CompileFilterDeclarations(pluginName, filters)
	if err != nil {
		return err
	}
	filterDeclarations.mu.RLock()
	check := filterDeclarations.check
	filterDeclarations.mu.RUnlock()
	if check == nil {
		var tb textbuf.Buffer
		return errors.New(tb.Str("plugin ").Quoted(pluginName).Str(" declares route filters, and this build of ze " +
			"links no subsystem that runs them; build ze with BGP (the ze_bgp tag) or remove the filters").String())
	}
	return check(pluginName, declared)
}

// SetRuntimeFilterDeclarations installs the seam that answers a running
// process's Stage 1 filter declarations, so a config reload judges a chain
// naming an external filter against what that plugin declared. Called once at
// plugin server startup; nil removes it.
//
// It is a runtime seam, callable after Seal: the plugin server starts after
// the registry is sealed.
func SetRuntimeFilterDeclarations(fn func(process string) ([]DeclaredFilter, bool)) func() {
	var publication *filterDeclaredLookup
	if fn != nil {
		publication = &filterDeclaredLookup{query: fn}
	}
	filterDeclarations.mu.Lock()
	filterDeclarations.declared = publication
	filterDeclarations.mu.Unlock()
	return func() {
		filterDeclarations.mu.Lock()
		defer filterDeclarations.mu.Unlock()
		if filterDeclarations.declared == publication {
			filterDeclarations.declared = nil
		}
	}
}

// RuntimeFilterDeclarations answers the filters a running process declared at
// Stage 1. False means the process has not declared yet (it is not running, or
// it is still before Stage 1), never that it declared no filter.
func RuntimeFilterDeclarations(process string) ([]DeclaredFilter, bool) {
	filterDeclarations.mu.RLock()
	declared := filterDeclarations.declared
	filterDeclarations.mu.RUnlock()
	if declared == nil {
		return nil, false
	}
	return declared.query(process)
}

// ProcessFilterInsertions is the filter insertions one running process
// declared at Stage 1, already judged there (CheckFilterInsertions and the
// condition-path judge), under the process name its references use.
// NetworkInstance holds the endpoint's pinned VRF name (e.g. "red" or
// "default"), or "" when the endpoint is unpinned and serves all instances.
type ProcessFilterInsertions struct {
	Process         string
	NetworkInstance string
	Insertions      []rpc.FilterInsertion
}

// SetRuntimeFilterInsertions installs the seam that answers the Stage 1
// filter insertions of every running process that no compiled registration
// describes: a third-party plugin, whose insertions no registry.All() entry
// carries. Called once at plugin server startup; nil removes it.
//
// It is a runtime seam, callable after Seal: the plugin server starts after
// the registry is sealed.
func SetRuntimeFilterInsertions(fn func() []ProcessFilterInsertions) func() {
	var publication *filterInsertionsLookup
	if fn != nil {
		publication = &filterInsertionsLookup{query: fn}
	}
	filterDeclarations.mu.Lock()
	filterDeclarations.insertions = publication
	filterDeclarations.mu.Unlock()
	return func() {
		filterDeclarations.mu.Lock()
		defer filterDeclarations.mu.Unlock()
		if filterDeclarations.insertions == publication {
			filterDeclarations.insertions = nil
		}
	}
}

// RuntimeFilterInsertions answers the Stage 1 filter insertions of the
// running processes no compiled registration describes. Config load adds
// them to the compiled registrations' own (spec-filter-wire-6-stage-filters
// A-12). Nil when no seam is installed: no plugin server runs, so no
// third-party process declared anything.
func RuntimeFilterInsertions() []ProcessFilterInsertions {
	filterDeclarations.mu.RLock()
	insertions := filterDeclarations.insertions
	filterDeclarations.mu.RUnlock()
	if insertions == nil {
		return nil
	}
	return insertions.query()
}

// RuntimeFilterInsertionsForInstance filters RuntimeFilterInsertions to the
// processes active in networkInstance ("" or "default" = default). Unpinned
// processes (NetworkInstance == "") apply to every network instance; a pinned
// process applies only when its normalized NetworkInstance matches.
func RuntimeFilterInsertionsForInstance(networkInstance string) []ProcessFilterInsertions {
	all := RuntimeFilterInsertions()
	if len(all) == 0 {
		return nil
	}
	want := normalizeRegistryInstance(networkInstance)
	out := make([]ProcessFilterInsertions, 0, len(all))
	for _, entry := range all {
		if entry.NetworkInstance == "" {
			out = append(out, entry)
			continue
		}
		if normalizeRegistryInstance(entry.NetworkInstance) == want {
			out = append(out, entry)
		}
	}
	return out
}

// SetRuntimeLoadedPlugins installs the seam that answers the registry names
// of every plugin process this daemon runs, configured or auto-loaded, under
// each name its config files it by (an alias's `use` included). Config load
// places a compiled-in plugin's filter insertions only where that plugin
// runs (LoadedPlugins), and a planned restart of BGP asks which FIB writers run
// (retainedroutes.Record). Called once at plugin server startup; nil removes it.
//
// It is a runtime seam, callable after Seal: the plugin server starts after
// the registry is sealed.
func SetRuntimeLoadedPlugins(fn func() []string) func() {
	var publication *loadedPluginsLookup
	if fn != nil {
		publication = &loadedPluginsLookup{query: fn}
	}
	filterDeclarations.mu.Lock()
	filterDeclarations.loaded = publication
	filterDeclarations.mu.Unlock()
	return func() {
		filterDeclarations.mu.Lock()
		defer filterDeclarations.mu.Unlock()
		if filterDeclarations.loaded == publication {
			filterDeclarations.loaded = nil
		}
	}
}

// LoadedPlugins answers the registry names of the plugins this daemon runs.
// known is false when no seam is installed: no plugin server runs (an
// offline `ze config validate`, a unit test), so nothing can say which
// plugins load, and the caller MUST name what it does in that case.
func LoadedPlugins() (names []string, known bool) {
	filterDeclarations.mu.RLock()
	loaded := filterDeclarations.loaded
	filterDeclarations.mu.RUnlock()
	if loaded == nil {
		return nil, false
	}
	return loaded.query(), true
}

// SetRuntimeLoadedPluginsForInstance installs the optional per-VRF seam that
// answers which plugin names are active in a specific network instance. Called
// once at plugin server startup; nil removes it.
//
// It is a runtime seam, callable after Seal: the plugin server starts after
// the registry is sealed.
func SetRuntimeLoadedPluginsForInstance(fn func(instance string) []string) func() {
	var publication *loadedPluginsInInstanceLookup
	if fn != nil {
		publication = &loadedPluginsInInstanceLookup{query: fn}
	}
	filterDeclarations.mu.Lock()
	filterDeclarations.loadedInInstance = publication
	filterDeclarations.mu.Unlock()
	return func() {
		filterDeclarations.mu.Lock()
		defer filterDeclarations.mu.Unlock()
		if filterDeclarations.loadedInInstance == publication {
			filterDeclarations.loadedInInstance = nil
		}
	}
}

// LoadedPluginsForInstance answers the registry names of the plugins active in
// networkInstance ("" or "default" = default). When no per-instance seam is
// installed, it delegates to LoadedPlugins because compiled-in plugins serve
// all configured network instances from one process.
func LoadedPluginsForInstance(networkInstance string) (names []string, known bool) {
	filterDeclarations.mu.RLock()
	perInst := filterDeclarations.loadedInInstance
	filterDeclarations.mu.RUnlock()
	if perInst != nil {
		return perInst.query(normalizeRegistryInstance(networkInstance)), true
	}
	return LoadedPlugins()
}

func normalizeRegistryInstance(instance string) string {
	var wire *string
	if instance != "" {
		wire = &instance
	}
	scope, err := networkinstance.ScopeFromWire(wire)
	if err != nil {
		panic("BUG: networkinstance.ScopeFromWire failed for checked instance: " + err.Error())
	}
	if scope.IsDefault() {
		return ""
	}
	return scope.Name()
}
