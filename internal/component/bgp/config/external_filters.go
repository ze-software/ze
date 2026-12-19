// Design: docs/architecture/api/process-protocol.md -- Filter Declaration (Stage 1)
// Related: peers.go -- validateChainNames, which hands external references here

package bgpconfig

import (
	"errors"
	"slices"
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/policyview"
	"github.com/ze-software/ze/internal/component/bgp/reactor/loopdetect"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// externalChainRef is a chain member naming an external plugin's filter,
// with where the chain sits: the policy attachment and the config context its
// refusal names.
type externalChainRef struct {
	attachment string // "bgp import" or "bgp export"
	context    string // the config path the refusal names
	reference  string // the member as the config spells it: <plugin>:<filter>, or the plugin alone
	filter     string // the filter the plugin is asked for
}

// pendingExternal holds the references whose plugin had not declared when the
// config was loaded. The daemon loads its config before external plugins
// reach Stage 1, so those references are judged by checkFilterDeclarations
// when the plugin declares. Keyed by plugin, then by reference; a reference
// loaded twice is held once, so the set is bounded by the distinct references
// configs have named.
//
//nolint:gochecknoglobals // Package-level hand-off between config load and Stage 1.
var pendingExternal struct {
	mu   sync.Mutex
	refs map[string]map[externalChainRef]struct{}
}

// defaultFilterName is the declared filter a chain entry naming its plugin
// alone stands for.
const defaultFilterName = "default"

// defaultFilterRef answers the dispatch form, <plugin>:default, of a chain
// entry that names a compiled-in plugin alone. False means the entry keeps the
// name it has: a policy instance of that name always wins, and a qualified
// name (every built-in is one), a name no compiled-in plugin has, and a plugin
// declaring no filter named exactly `default` stand for nothing else. The name
// the operator wrote stays in the config; only the resolved chain holds the
// answer.
func defaultFilterRef(reg *policy.Registry, name string) (string, bool) {
	if reg != nil {
		if _, instance := reg.Lookup(name); instance {
			return "", false
		}
	}
	plugin := registry.LookupWithoutYANG(name)
	if plugin == nil {
		return "", false
	}
	if !declaresDefaultFilter(plugin) {
		return "", false
	}
	return plugin.Name + ":" + defaultFilterName, true
}

// declaresDefaultFilter reports whether a chain may name the plugin alone. A
// pattern that happens to cover the word does not count: the plugin says so by
// declaring the name.
func declaresDefaultFilter(plugin *registry.Registration) bool {
	for i := range plugin.Filters {
		if plugin.Filters[i].Name == defaultFilterName {
			return true
		}
	}
	return false
}

// namedAlone reports whether a chain may name the plugin called name alone: it is
// compiled in, so config load can read that it declares the filter.
func namedAlone(name string) bool {
	plugin := registry.LookupWithoutYANG(name)
	if plugin == nil {
		return false
	}
	return declaresDefaultFilter(plugin)
}

// defaultFilterPlugins answers, sorted, the compiled-in plugins a chain may
// name alone, for completion. The chain's own check then drops the ones whose
// declaration does not fit its direction. Safe for concurrent use.
func defaultFilterPlugins() []string {
	var names []string
	for _, plugin := range registry.AllWithoutYANG() {
		if declaresDefaultFilter(plugin) {
			names = append(names, plugin.Name)
		}
	}
	return names
}

// refusePluginAlone refuses a chain entry that names a compiled-in plugin
// alone when that plugin declares no filter named `default`. It answers nil
// for a name no compiled-in plugin has, which is an unknown filter like any
// other.
func refusePluginAlone(name, context string) error {
	plugin := registry.LookupWithoutYANG(name)
	if plugin == nil {
		return nil
	}
	offers := make([]string, len(plugin.Filters))
	for i := range plugin.Filters {
		offers[i] = plugin.Filters[i].Name
		if offers[i] == "" {
			offers[i] = "pattern " + plugin.Filters[i].NamePattern
		}
	}
	var problem, why textbuf.Buffer
	problem.Str(context).Str(": chain names plugin ").Quoted(name).Str(" alone, and that plugin has no filter named ").
		Quoted(defaultFilterName)
	why.Str("a plugin named alone runs its filter named ").Quoted(defaultFilterName).Str(", so this entry would run nothing; ")
	if len(offers) == 0 {
		why.Str("the plugin declares no filter: remove the entry, or name a policy statement")
	} else {
		why.Str("remove the entry, or write it as ").Str(name).Str(":<filter> with a filter the plugin declares: ").Join(offers, ", ")
	}
	return opererr.New(problem.String(), why.String(), "ze config edit")
}

// checkExternalChainRef judges a chain member that names a plugin's filter by
// the declarations Ze holds now (judgeKnownChainRef). A plugin whose process
// has not declared yet is judged again at its Stage 1, the only judgment a
// plugin that is not compiled in gets. reference is the dispatch form, and
// written the member as the config spells it, which a refusal names.
func checkExternalChainRef(reference, written, attachment, context string) error {
	pluginName, filter, qualified := strings.Cut(reference, ":")
	if !qualified {
		// refuse-by-default: guards validateChainNames -- Registry.ValidateName refused an unqualified unknown name
		return nil
	}
	ref := externalChainRef{attachment: attachment, context: context, reference: written, filter: filter}
	if _, err := judgeKnownChainRef(pluginName, ref); err != nil {
		return err
	}
	if _, running := registry.RuntimeFilterDeclarations(pluginName); running {
		return nil
	}
	pendingExternal.mu.Lock()
	defer pendingExternal.mu.Unlock()
	if pendingExternal.refs == nil {
		pendingExternal.refs = make(map[string]map[externalChainRef]struct{})
	}
	if pendingExternal.refs[pluginName] == nil {
		pendingExternal.refs[pluginName] = make(map[externalChainRef]struct{})
	}
	pendingExternal.refs[pluginName][ref] = struct{}{}
	return nil
}

// judgeKnownChainRef judges a reference by what Ze can read of the plugin's
// filters without starting it: the declarations of its running process, else
// its compiled-in registration, which an offline command holds too. known is
// false when neither says what the plugin serves: the plugin is not compiled
// in, or its registration declares no filter by name and serves policy
// instances. It records nothing, so a check that loads no config may ask.
//
// Load, commit and the doctor show its refusals as they are, so a name the
// plugin does not declare is worded whole here (operatorError).
func judgeKnownChainRef(pluginName string, ref externalChainRef) (known bool, err error) {
	known, err = judgeKnownDeclarations(pluginName, ref)
	if undeclared, ok := errors.AsType[*undeclaredFilterError](err); ok {
		return known, undeclared.operatorError("")
	}
	return known, err
}

func judgeKnownDeclarations(pluginName string, ref externalChainRef) (known bool, err error) {
	if declared, running := registry.RuntimeFilterDeclarations(pluginName); running {
		return true, judgeExternalChainRef(pluginName, declared, ref)
	}
	plugin := registry.LookupWithoutYANG(pluginName)
	if plugin == nil {
		return false, nil
	}
	if servesNoFilter(plugin) {
		return true, refuseFilterlessPlugin(plugin.Name, ref)
	}
	if len(plugin.Filters) == 0 {
		return false, nil
	}
	declared, err := registry.CompileFilterDeclarations(plugin.Name, plugin.Filters)
	if err != nil {
		return true, err
	}
	return true, judgeExternalChainRef(plugin.Name, declared, ref)
}

// servesNoFilter reports whether a compiled-in plugin serves no chain member
// through any seam: no Registration.Filters declaration (judged by
// judgeKnownChainRef), no Registration.FilterTypes instance, and no filterapi
// filter with a policy type (answered in process, as loop:NAME is). Such a plugin never reaches Stage 1 with a filter, so a member naming
// it would wait for a declaration that never comes.
func servesNoFilter(reg *registry.Registration) bool {
	if len(reg.Filters) > 0 {
		return false
	}
	if len(reg.FilterTypes) > 0 {
		return false
	}
	return !loopdetect.OwnsChainMembers(reg.Name)
}

// refuseFilterlessPlugin refuses at config load a member naming a compiled-in
// plugin that serves no filter (servesNoFilter). The prefix-list,
// as-path-list, as-path-length, community-match and reject-asn plugins are
// reached from a BGP chain through a policy statement, so the refusal names
// that fix.
func refuseFilterlessPlugin(pluginName string, ref externalChainRef) error {
	var tb textbuf.Buffer
	tb.Str(ref.context).Str(": chain names ").Quoted(ref.reference).Str(", and plugin ").Quoted(pluginName).
		Str(" serves no policy filter, so the member would never run; name a policy statement instead, ").
		Str("for instance policy { statement FROM-").Str(ref.filter).Str(" { rule r { when { <condition> ").Str(ref.filter).
		Str("; } action accept; } } } and filters [ FROM-").Str(ref.filter).Str(" ]")
	return errors.New(tb.String())
}

// judgeExternalChainRef judges a concrete reference by its selected declaration.
// A dynamic template retains the declaration guards but defers its concrete
// name to CompileResolved, after the peer's variables are known.
func judgeExternalChainRef(pluginName string, declared []registry.DeclaredFilter, ref externalChainRef) error {
	if isTemplatedMember(ref.filter) {
		return judgeExternalChainTemplate(pluginName, declared, ref)
	}
	d, ok := registry.FindDeclaredFilter(declared, ref.filter)
	if !ok {
		return &undeclaredFilterError{plugin: pluginName, declared: declared, ref: ref}
	}
	return judgeExternalChainDeclaration(d, ref)
}

// judgeExternalChainTemplate requires a declaration whose fields and direction
// fit the attachment. Exact names must fit the existing template pattern;
// declared patterns are judged by FindDeclaredFilter once the peer resolves
// the name, not by comparing a variable token with an ASN or guessing one.
func judgeExternalChainTemplate(pluginName string, declared []registry.DeclaredFilter, ref externalChainRef) error {
	pattern, err := templatedPattern(ref.filter)
	if err != nil {
		return errors.New(ref.context + ": " + err.Error())
	}
	var refusal error
	for i := range declared {
		d := &declared[i]
		if d.Pattern == nil {
			if !pattern.MatchString(d.Name) {
				continue
			}
		}
		if err := judgeExternalChainDeclaration(d, ref); err != nil {
			if refusal == nil {
				refusal = err
			}
			continue
		}
		return nil
	}
	if refusal != nil {
		return refusal
	}
	return &undeclaredFilterError{plugin: pluginName, declared: declared, ref: ref}
}

// undeclaredFilterError refuses a reference to a filter its plugin does not
// declare. Error is one line, because a refusal at the plugin's Stage 1 gets the
// fix for a start or a reload added behind it (plugin/server
// refuseStartupOnLoadedChain, reloadChainRefusal). A refusal made while the
// config is read gets nothing added: it is operatorError.
type undeclaredFilterError struct {
	plugin   string
	declared []registry.DeclaredFilter
	ref      externalChainRef
}

func (e *undeclaredFilterError) problem() string {
	var tb textbuf.Buffer
	return tb.Str(e.ref.context).Str(": chain names ").Quoted(e.ref.reference).Str(", and plugin ").Quoted(e.plugin).
		Str(" declares no filter of that name").String()
}

func (e *undeclaredFilterError) Error() string {
	offers := registry.LabelDeclaredFilters(e.declared)
	if offers == "" {
		offers = "no filter"
	}
	return e.problem() + "; it declares " + offers
}

// chainNameRefusal is an undeclaredFilterError worded for the operator. It keeps
// the refusal it words, so a caller that knows the config path of the chain can
// have it worded again with the commands for that path (nameChainPath).
type chainNameRefusal struct {
	worded     *opererr.Error
	undeclared *undeclaredFilterError
}

func (r *chainNameRefusal) Error() string { return r.worded.Error() }

// Unwrap answers the operator error, so every surface renders it as one.
func (r *chainNameRefusal) Unwrap() error { return r.worded }

// nameChainPath gives the refusal of an undeclared filter name the set and
// delete commands of the chain at path, the config path of its filters leaf. Any
// other err is answered unchanged.
func nameChainPath(err error, path string) error {
	if refusal, ok := errors.AsType[*chainNameRefusal](err); ok {
		return refusal.undeclared.operatorError(path)
	}
	return err
}

// operatorError words the refusal for the operator who wrote the reference: the
// forms the plugin takes, as a chain spells them, and the fix. path is the config
// path of the chain's filters leaf. It is empty at load, where a peer's chain is
// also its group's and the bgp root's and any of the three may hold the entry:
// the fix then opens the config rather than name a path that may be wrong.
//
// A set adds to the ordered chain and leaves the refused entry in it, so the
// commands are two. The fix is the set: the delete alone would be accepted too,
// and would leave the session with one filter less.
func (e *undeclaredFilterError) operatorError(path string) error {
	forms := make([]string, len(e.declared))
	for i := range e.declared {
		forms[i] = chainForm(e.plugin, &e.declared[i])
	}
	var why textbuf.Buffer
	if len(forms) == 0 {
		why.Str("the plugin declares no filter: remove the entry, or name a policy statement")
	} else {
		why.Str("the entry would run nothing: remove it, or replace it with ").Join(forms, ", or with ")
	}
	fix := "ze config edit"
	if path != "" && namedAlone(e.plugin) {
		var command textbuf.Buffer
		fix = command.Str("set ").Str(path).Byte(' ').Str(e.plugin).String()
		why.Str("; also remove the old entry, with `delete ").Str(path).Byte(' ').Str(e.ref.reference).Byte('`')
	}
	return &chainNameRefusal{worded: opererr.New(e.problem(), why.String(), fix), undeclared: e}
}

// chainForm is how a chain names the filter d declares: the plugin alone where
// defaultFilterRef resolves it, else the plugin and the filter's name.
func chainForm(plugin string, d *registry.DeclaredFilter) string {
	var tb textbuf.Buffer
	if d.Pattern != nil {
		tb.Str(plugin).Str(":<name>, where <name> is ")
		if form, registered := filterapi.FilterNameForm(plugin); registered {
			return tb.Str(form).String()
		}
		return tb.Str("a name of the ").Str(d.Label()).String()
	}
	if d.Name == defaultFilterName && namedAlone(plugin) {
		return tb.Str(plugin).Str(" alone, which runs its filter named ").Quoted(defaultFilterName).String()
	}
	return tb.Str(plugin).Byte(':').Str(d.Name).String()
}

func judgeExternalChainDeclaration(d *registry.DeclaredFilter, ref externalChainRef) error {
	if ref.attachment == attachmentImportBGP {
		if !d.AllowsDirection(rpc.FilterImport) {
			return refuseExternalChainDirection(d, ref)
		}
	}
	if ref.attachment == attachmentExport {
		if !d.AllowsDirection(rpc.FilterExport) {
			return refuseExternalChainDirection(d, ref)
		}
	}
	if err := policy.CheckDeclaredFilter(ref.attachment, ref.reference, fieldReads(d.Reads), d.Sets); err != nil {
		return errors.New(ref.context + ": " + err.Error())
	}
	return nil
}

func refuseExternalChainDirection(d *registry.DeclaredFilter, ref externalChainRef) error {
	var tb textbuf.Buffer
	return errors.New(tb.Str(ref.context).Str(": ").Str(ref.attachment).Str(" filter ").Quoted(ref.reference).
		Str(" declares direction ").Str(d.Direction.String()).Str(", so it runs on ").Str(d.Direction.String()).
		Str(" only and cannot run at this attachment; ").
		Str("remove it from this chain, use its declared direction, or declare the filter for both").String())
}

// checkFilterDeclarations is the Stage 1 judge BGP installs
// (registry.SetFilterDeclarationCheck): every declared read and set is a
// field of the policy vocabulary, the raw read is a read only, and each
// reference a loaded config made to this plugin fits what it declared.
func checkFilterDeclarations(pluginName string, declared []registry.DeclaredFilter) error {
	for i := range declared {
		d := &declared[i]
		var who textbuf.Buffer
		who.Str("plugin ").Quoted(pluginName).Str(" filter ").Str(d.Label())
		declarer := who.String()
		reads := fieldReads(d.Reads)
		if err := policy.CheckFieldNames(declarer, reads); err != nil {
			return err
		}
		// Every field read travels in the filter-update message, so a BGP
		// field this binary cannot write is refused here rather than sent
		// empty (spec-filter-wire-0-umbrella R-10, AC-29). A field no BGP
		// route carries is left to the attachment check at config load
		// (judgeExternalChainRef, checkChain), which names the attachment.
		for _, read := range reads {
			err := policyview.CheckFieldWriter(read)
			if err == nil {
				continue
			}
			if errors.Is(err, policyview.ErrNotBGPField) {
				continue
			}
			return errors.New(declarer + " reads a field Ze cannot send it: " + err.Error())
		}
		if slices.Contains(d.Sets, rpc.FilterFieldRaw) {
			return errors.New(declarer + ` declares the raw read as a set; raw is read only, and a filter ` +
				`that rewrites the whole UPDATE answers the raw modify (docs/plugin-development/protocol.md)`)
		}
		if err := policy.CheckFieldNames(declarer, d.Sets); err != nil {
			return err
		}
	}
	pendingExternal.mu.Lock()
	refs := pendingExternal.refs[pluginName]
	delete(pendingExternal.refs, pluginName)
	pendingExternal.mu.Unlock()
	// A refused reference is the loaded config's defect, not the plugin's:
	// marked so, it fails daemon startup the way a reload refuses it at load
	// (registry.ErrLoadedChainRefused).
	for ref := range refs {
		if err := judgeExternalChainRef(pluginName, declared, ref); err != nil {
			return registry.RefuseLoadedChain(err)
		}
	}
	return nil
}

// fieldReads answers the declared reads that are route fields: every read
// but the raw UPDATE body.
func fieldReads(reads []string) []string {
	fields := make([]string, 0, len(reads))
	for _, read := range reads {
		if read != rpc.FilterFieldRaw {
			fields = append(fields, read)
		}
	}
	return fields
}
