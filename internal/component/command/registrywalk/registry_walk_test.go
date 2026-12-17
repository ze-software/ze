// Design: docs/architecture/api/commands.md — the dispatcher judges the words after a command
// Related: census_kinds_test.go — the `| limit` key census, which reads the walk this file builds
//
// Package registrywalk walks every command the composition root registers and
// judges the per-command declarations of AC-9 and AC-10 of
// spec-cli-command-rationalization-families:
// every `| limit` key is typed by a registered value kind, every command with
// `| limit` keys declares exactly one default selector (and one without
// declares none), and a word left over after a command's grammar is refused.
// It judges each protocol provider and each command's leftover-word redirect
// the same way (TestProtocolProvidersWellFormed).
//
// It lives in its own package rather than in internal/component/command's
// external test package because that package's test binary is shared with
// its internal tests, twelve files of which call ResetPipeFiltersForTest and
// wipe every registration init() made; Go runs the external tests after them,
// so a walk there would read an empty registry. This package links only the
// composition root.
//
// Plugin-declared commands reach the command registries only at Stage 1, which
// no test here runs, so each walk reads two channels: the registries for a
// compiled-in owner, and the plugin registrations (Registration.Commands,
// Registration.Pipes) for a plugin. A path held only in the pipe-filter or
// default-selector registry, with no model node, no local route and no plugin
// declaration, is not walked: the registry exposes no enumeration.

package registrywalk

import (
	"errors"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config/yang"
	_ "github.com/ze-software/ze/internal/component/plugin/all" // registers every compiled-in command, pipe filter, selector and value kind
	pluginregistry "github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// limitOperation is the keyed pipe operation whose keys the census types.
const limitOperation = "limit"

// commandTreeDepthMax bounds the walk of the compiled-in command tree, which
// is a handful of words deep; a deeper tree is a defect of the model.
const commandTreeDepthMax = 32

// strayWordsExtra is how many words beyond the command's leaves the stray-word
// probe types: one would be the value of a default selector, so two are
// always left over after every open leaf took one.
const strayWordsExtra = 2

// declarationChannel is where a command's declaration reaches the dispatcher
// from.
type declarationChannel uint8

const (
	channelUnspecified declarationChannel = iota
	// channelRegistry is a compiled-in owner's registration in
	// internal/component/command (RegisterPipeFilters, RegisterDefaultSelector).
	channelRegistry
	// channelPlugin is a plugin's Stage 1 declaration (rpc.CommandDecl,
	// rpc.PipeDecl), read from its registration.
	channelPlugin
	// channelLocal is a command answered by a local route only.
	channelLocal
	// channelProvider is a `| limit` key a protocol provider adds to the
	// command it registers on (command.RegisterProtocolProvider), read from
	// the provider registry TestProtocolProvidersWellFormed judges.
	channelProvider
)

// String names the channel in a census line.
func (c declarationChannel) String() string {
	switch c {
	case channelRegistry:
		return "registry"
	case channelPlugin:
		return "plugin"
	case channelLocal:
		return "local"
	case channelProvider:
		return "provider"
	case channelUnspecified:
		return "unspecified"
	}
	return "unspecified"
}

// walkedCommand is one registered command: its path, normalized, and the
// leaves the model declares for it.
type walkedCommand struct {
	path    string
	defs    []command.ArgDef
	channel declarationChannel
}

// keyedLimit is one `| limit` key one command declares, with the value kind it
// names ("" when it names none) and where the declaration came from.
type keyedLimit struct {
	command string
	// protocol is the protocol provider that adds the key to command, "" for
	// a key the command declares itself.
	protocol string
	key      string
	kind     string
	channel  declarationChannel
	// inheritedFrom is a shorter path whose own `| limit` operation is the
	// same one, when the registry answered this path through it; "" when the
	// path declares the operation itself or no ancestor matches.
	inheritedFrom string
}

// registryWalk is everything the walks read, built once per test.
type registryWalk struct {
	commands map[string]walkedCommand
	plugins  []*pluginregistry.Registration
}

// normalizePath lowers a command path and joins its words by one space.
func normalizePath(path string) string {
	return strings.Join(strings.Fields(strings.ToLower(path)), " ")
}

// readRegistryWalk walks the compiled-in command model, the local routes and
// the plugin registrations. It fails the test when the model holds no command,
// because a walk over nothing would pass every rule.
func readRegistryWalk(t *testing.T) registryWalk {
	t.Helper()
	schema, err := yang.DefaultLoader()
	if err != nil {
		t.Fatalf("yang.DefaultLoader: %v", err)
	}
	root := yang.BuildCommandTree(schema)
	if root == nil {
		t.Fatal("yang.BuildCommandTree answered no tree")
	}
	walk := registryWalk{
		commands: make(map[string]walkedCommand),
		plugins:  pluginregistry.AllWithoutYANG(),
	}
	collectModelCommands(t, root, "", 0, walk.commands)
	for _, entry := range command.ListLocal() {
		path := normalizePath(entry.Path)
		if path == "" {
			continue
		}
		if _, held := walk.commands[path]; held {
			continue
		}
		walk.commands[path] = walkedCommand{path: path, channel: channelLocal}
	}
	for _, registration := range walk.plugins {
		for i := range registration.Commands {
			path := normalizePath(registration.Commands[i].Name)
			if path == "" {
				continue
			}
			held, found := walk.commands[path]
			if !found {
				walk.commands[path] = walkedCommand{path: path, channel: channelPlugin}
				continue
			}
			held.channel = channelPlugin
			walk.commands[path] = held
		}
	}
	if len(walk.commands) == 0 {
		t.Fatal("the walk found no registered command: the composition root is not linked")
	}
	return walk
}

// collectModelCommands records every node of the model that is a command of
// its own (a ze:command, not a modifier group), with its leaves.
func collectModelCommands(t *testing.T, node *command.Node, prefix string, depth int, into map[string]walkedCommand) {
	t.Helper()
	if depth > commandTreeDepthMax {
		t.Fatalf("command tree deeper than %d words at %q", commandTreeDepthMax, prefix)
	}
	for name, child := range node.Children {
		path := normalizePath(prefix + " " + name)
		if child.WireMethod != "" && child.Modifier == command.ModifierNone {
			into[path] = walkedCommand{path: path, defs: child.ArgDefs, channel: channelRegistry}
		}
		collectModelCommands(t, child, path, depth+1, into)
	}
}

// paths answers every walked path and every path a plugin declares a pipe
// operation on, sorted.
func (w registryWalk) paths() []string {
	held := make(map[string]bool, len(w.commands))
	for path := range w.commands {
		held[path] = true
	}
	for _, registration := range w.plugins {
		for i := range registration.Pipes {
			if path := normalizePath(registration.Pipes[i].Command); path != "" {
				held[path] = true
			}
		}
	}
	return slices.Sorted(maps.Keys(held))
}

// registryLimit answers the keyed `| limit` operation the registry resolves for
// path, inherited or not.
func registryLimit(path string) (command.PipeFilter, bool) {
	for _, filter := range command.PipeFiltersForCommand(path) {
		if filter.Name != limitOperation {
			continue
		}
		if len(filter.Keys) == 0 {
			continue
		}
		return filter, true
	}
	return command.PipeFilter{}, false
}

// sameLimit reports whether two keyed `| limit` operations declare the same
// keys with the same kinds.
func sameLimit(a, b command.PipeFilter) bool {
	if !slices.Equal(a.Keys, b.Keys) {
		return false
	}
	return maps.Equal(a.KeyKinds, b.KeyKinds)
}

// limitAncestor answers the longest proper word prefix of path whose registry
// `| limit` operation equals filter, or "". It is a reading aid for a census
// line: two paths a registration names together look inherited here too.
func limitAncestor(path string, filter command.PipeFilter) string {
	words := strings.Fields(path)
	for n := len(words) - 1; n > 0; n-- {
		prefix := strings.Join(words[:n], " ")
		ancestor, found := registryLimit(prefix)
		if !found {
			continue
		}
		if sameLimit(ancestor, filter) {
			return prefix
		}
	}
	return ""
}

// limitsAt answers every `| limit` key path holds, from both channels.
func (w registryWalk) limitsAt(path string) []keyedLimit {
	var limits []keyedLimit
	if filter, found := registryLimit(path); found {
		inherited := limitAncestor(path, filter)
		for _, key := range filter.Keys {
			limits = append(limits, keyedLimit{
				command: path, key: key, kind: filter.KeyKinds[key],
				channel: channelRegistry, inheritedFrom: inherited,
			})
		}
	}
	for _, registration := range w.plugins {
		for i := range registration.Pipes {
			pipe := &registration.Pipes[i]
			if normalizePath(pipe.Command) != path {
				continue
			}
			if !strings.EqualFold(pipe.Name, limitOperation) {
				continue
			}
			kinds := make(map[string]string, len(pipe.KeyValues))
			for _, value := range pipe.KeyValues {
				kinds[strings.ToLower(value.Key)] = value.Kind
			}
			for _, key := range pipe.Keys {
				key = strings.ToLower(key)
				limits = append(limits, keyedLimit{command: path, key: key, kind: kinds[key], channel: channelPlugin})
			}
		}
	}
	return limits
}

// allLimits answers every `| limit` key of every walked path. It fails the
// test when there is none, because a walk over nothing would pass every rule.
func (w registryWalk) allLimits(t *testing.T) []keyedLimit {
	t.Helper()
	var limits []keyedLimit
	for _, path := range w.paths() {
		limits = append(limits, w.limitsAt(path)...)
	}
	limits = append(limits, providerLimits()...)
	if len(limits) == 0 {
		t.Fatal("the walk found no keyed | limit operation: the composition root is not linked")
	}
	return limits
}

// providerLimits answers every `| limit` key a registered protocol provider
// adds, each under its command and protocol (spec-show-rib-14 D-5). limitsAt
// never reports one, so a command's own default selector, leftover-word
// redirect and family judgments see only the keys the command declares.
func providerLimits() []keyedLimit {
	var limits []keyedLimit
	for _, provider := range command.ProtocolProviders() {
		for _, key := range provider.Keys {
			limits = append(limits, keyedLimit{
				command: normalizePath(provider.Command), protocol: provider.Protocol,
				key: strings.ToLower(key.Key), kind: key.Kind, channel: channelProvider,
			})
		}
	}
	return limits
}

// limitLabel names a key in a census line: a provider's key with its
// protocol, so it never reads as the command's own key of the same name.
func limitLabel(limit keyedLimit) string {
	if limit.protocol == "" {
		return "key " + limit.key
	}
	return "provider " + limit.protocol + " key " + limit.key
}

// declaredSelector is one default selector a command declares on one channel.
type declaredSelector struct {
	channel declarationChannel
	keys    []string // nil for `| first`; several for command.SelectByFirstAccepting
	kinds   []string // the own kinds of command.SelectByFirstAccepting choices that name one
	first   bool
}

// String names the selector as the pipe it rewrites to.
func (s declaredSelector) String() string {
	if s.first {
		return s.channel.String() + " | first"
	}
	return s.channel.String() + " | limit " + strings.Join(s.keys, " or ")
}

// selectorsAt answers every default selector path declares, on both channels.
func (w registryWalk) selectorsAt(path string) []declaredSelector {
	held, found := command.DefaultSelectorForCommand(path)
	return declaredSelectors(path, registrySelector{held: held, unrestated: found}, w.plugins)
}

// registrySelector is the default selector the registry holds for one path,
// and whether a plugin selector may still be its Stage 1 restatement.
type registrySelector struct {
	held command.DefaultSelector
	// unrestated is true while the registry holds a selector for the path and
	// no plugin selector has been taken as its restatement.
	unrestated bool
}

// restatedBy reports whether decl's selector is the Stage 1 restatement of
// the registry's selector, and takes that one restatement when it is.
//
// A compiled-in plugin that records its own command declarations from init()
// (command.RegisterDeclaredCommandDeclarations) sends the same list at Stage 1,
// and the runtime accepts that equal value with no record under the plugin's
// name (declareFor): one declaration that reaches both channels. The selector
// is converted by the conversion Stage 1 and init() share
// (command.PluginCommandDeclarationsFromDecls) and compared as declareFor
// compares it, so a selector that differs in any key, kind or order is a
// declaration of its own. Only one plugin selector restates the registry's: a
// second equal one is a second owner declaring the same selector.
func (r *registrySelector) restatedBy(decl rpc.CommandDecl) bool {
	if !r.unrestated {
		return false
	}
	converted := command.PluginCommandDeclarationsFromDecls([]rpc.CommandDecl{decl})
	if !reflect.DeepEqual(converted[0].DefaultSelector, r.held) {
		return false
	}
	r.unrestated = false
	return true
}

// declaredSelectors answers every default selector path declares: the
// registry's, when it holds one, and each plugin's, less the one plugin
// selector that restates the registry's (registrySelector.restatedBy).
func declaredSelectors(path string, registry registrySelector, plugins []*pluginregistry.Registration) []declaredSelector {
	var selectors []declaredSelector
	if registry.unrestated {
		declared := declaredSelector{channel: channelRegistry, keys: registry.held.Keys(), first: registry.held.IsFirst()}
		for _, choice := range registry.held.Choices() {
			if choice.Kind != "" {
				declared.kinds = append(declared.kinds, choice.Kind)
			}
		}
		selectors = append(selectors, declared)
	}
	for _, registration := range plugins {
		for i := range registration.Commands {
			decl := &registration.Commands[i]
			if normalizePath(decl.Name) != path {
				continue
			}
			// A selector of choices is a selector of its own, so a command that
			// also declares default-selector is reported as declaring two: each
			// is judged as a restatement on its own.
			if len(decl.DefaultSelectorChoices) > 0 {
				choices := rpc.CommandDecl{Name: decl.Name, DefaultSelectorChoices: decl.DefaultSelectorChoices}
				if !registry.restatedBy(choices) {
					declared := declaredSelector{channel: channelPlugin}
					for _, choice := range decl.DefaultSelectorChoices {
						declared.keys = append(declared.keys, strings.ToLower(choice.Key))
						if choice.Kind != "" {
							declared.kinds = append(declared.kinds, choice.Kind)
						}
					}
					selectors = append(selectors, declared)
				}
			}
			value := strings.ToLower(strings.TrimSpace(decl.DefaultSelector))
			if value == "" {
				continue
			}
			if registry.restatedBy(rpc.CommandDecl{Name: decl.Name, DefaultSelector: decl.DefaultSelector}) {
				continue
			}
			if value == rpc.DefaultSelectorFirst {
				selectors = append(selectors, declaredSelector{channel: channelPlugin, first: true})
				continue
			}
			selectors = append(selectors, declaredSelector{channel: channelPlugin, keys: []string{value}})
		}
	}
	return selectors
}

// censusLine is one line of a walk's failure list: the rule, the command, the
// channel and what is wrong, so the list sorts by rule then command.
func censusLine(rule, path string, channel declarationChannel, detail string) string {
	return rule + " | " + path + " | " + channel.String() + " | " + detail
}

// reportCensus fails the test with the sorted census list, one line per
// offending command, or passes when the list is empty.
func reportCensus(t *testing.T, rule string, lines []string) {
	t.Helper()
	if len(lines) == 0 {
		return
	}
	slices.Sort(lines)
	lines = slices.Compact(lines)
	t.Errorf("%s: %d offending declarations (rule | command | channel | detail):\n%s",
		rule, len(lines), strings.Join(lines, "\n"))
}

// inheritedNote is the census-line suffix naming the path a `| limit`
// operation was resolved through, or "".
func inheritedNote(limit keyedLimit) string {
	if limit.inheritedFrom == "" {
		return ""
	}
	return " (the | limit operation is resolved from " + limit.inheritedFrom + ")"
}

// TestRegistryWalkKeyKinds walks every registered command and refuses a
// `| limit` key that names no value kind or a kind no package registered.
//
// VALIDATES: AC-9 and AC-11, every keyed `| limit` key of every command, on the
// registry channel (command.PipeFilter.KeyKinds) and the plugin channel
// (rpc.PipeDecl.KeyValues), names a value kind command.LookupValueKind holds.
// PREVENTS: a key whose value no check judges, which the dispatcher then
// passes to the handler unjudged (command.KeyValueUntyped).
func TestRegistryWalkKeyKinds(t *testing.T) {
	walk := readRegistryWalk(t)
	limits := walk.allLimits(t)
	t.Logf("walked %d commands, %d keyed | limit keys", len(walk.commands), len(limits))
	var lines []string
	for _, limit := range limits {
		if limit.kind == "" {
			lines = append(lines, censusLine("key-kind", limit.command, limit.channel,
				limitLabel(limit)+" names no value kind"+inheritedNote(limit)))
			continue
		}
		if _, registered := command.LookupValueKind(limit.kind); !registered {
			lines = append(lines, censusLine("key-kind", limit.command, limit.channel,
				limitLabel(limit)+" names value kind "+limit.kind+", which no package registered"+inheritedNote(limit)))
		}
	}
	reportCensus(t, "TestRegistryWalkKeyKinds", lines)
}

// TestRegistryWalkDefaultSelector walks every registered command and refuses a
// command with `| limit` keys that declares no default selector or more than
// one, a selector naming a key the command's `| limit` operation does not
// declare, and a selector on a command with no `| limit` key.
//
// A child that answers `| limit` through an ancestor's registration has
// `| limit` keys too, and a selector is never inherited
// (command.DefaultSelectorForCommand reads the exact path), so it owes its own;
// its census line names the ancestor.
//
// A compiled-in plugin that records its selector from init() and restates it
// at Stage 1 declares it once: the one plugin selector equal to the
// registry's is that restatement (registrySelector.restatedBy), as the
// runtime's declareFor accepts it. A different selector, and a second equal
// plugin selector, still count as declarations of their own.
//
// VALIDATES: AC-9, exactly one default selector, one of the command's `| limit`
// keys or `| first`, on every command whose `| limit` operation declares keys,
// and none on a command without; RegisterDefaultSelector leaves the key check to
// this walk.
// PREVENTS: a command whose one-word shorthand has no meaning, or whose
// shorthand names a key its `| limit` refuses.
func TestRegistryWalkDefaultSelector(t *testing.T) {
	walk := readRegistryWalk(t)
	var lines []string
	keyed := 0
	for _, path := range walk.paths() {
		limits := walk.limitsAt(path)
		selectors := walk.selectorsAt(path)
		channel := channelRegistry
		if held, found := walk.commands[path]; found {
			channel = held.channel
		}
		if len(limits) == 0 {
			for _, selector := range selectors {
				lines = append(lines, censusLine("default-selector", path, selector.channel,
					"declares default selector "+selector.String()+" but has no | limit key"))
			}
			continue
		}
		keyed++
		keys := make([]string, 0, len(limits))
		for _, limit := range limits {
			keys = append(keys, limit.key)
		}
		slices.Sort(keys)
		keys = slices.Compact(keys)
		note := inheritedNote(limits[0])
		if len(selectors) == 0 {
			lines = append(lines, censusLine("default-selector", path, limits[0].channel,
				"has | limit keys "+strings.Join(keys, ",")+" and declares no default selector"+note))
			continue
		}
		if len(selectors) > 1 {
			names := make([]string, 0, len(selectors))
			for _, selector := range selectors {
				names = append(names, selector.String())
			}
			lines = append(lines, censusLine("default-selector", path, channel,
				"declares "+strconv.Itoa(len(selectors))+" default selectors: "+strings.Join(names, "; ")))
		}
		for _, selector := range selectors {
			if selector.first {
				continue
			}
			for _, key := range selector.keys {
				if slices.Contains(keys, key) {
					continue
				}
				lines = append(lines, censusLine("default-selector", path, selector.channel,
					"default selector "+selector.String()+" names key "+key+", no key of its | limit operation ("+strings.Join(keys, ",")+")"))
			}
			for _, kind := range selector.kinds {
				if _, registered := command.LookupValueKind(kind); registered {
					continue
				}
				lines = append(lines, censusLine("default-selector", path, selector.channel,
					"default selector "+selector.String()+" judges a choice by value kind "+kind+", which no package registered"))
			}
		}
	}
	if keyed == 0 {
		t.Fatal("the walk found no command with | limit keys: the composition root is not linked")
	}
	t.Logf("walked %d paths, %d with | limit keys", len(walk.paths()), keyed)
	reportCensus(t, "TestRegistryWalkDefaultSelector", lines)
}

// resolveLine is the command.CommandResolver the stray-word walk judges a line
// with: the longest leading run of words, at most commandTreeDepthMax, that is
// a walked command path (a model command, a local route or a plugin's declared
// command), as the daemon's dispatcher takes the longest command it runs
// (Dispatcher.resolveLine). A line naming none is answered as unknown.
func (w registryWalk) resolveLine(words []string) (command.CommandResolution, error) {
	for n := min(len(words), commandTreeDepthMax); n > 0; n-- {
		path := normalizePath(strings.Join(words[:n], " "))
		if _, held := w.commands[path]; held {
			return command.CommandResolution{Path: path, Consumed: n, Known: true}, nil
		}
	}
	return command.CommandResolution{}, nil
}

// strayLine answers path followed by enough filler words to fill every leaf
// the model declares and leave strayWordsExtra over. A filler is no flag, no
// leaf keyword, no view and no child name, and CanonicalLine binds a word to
// an open positional leaf without judging its value, so over-filling a
// keyword-only leaf or a flag only leaves more words over.
func strayLine(path string, defs []command.ArgDef) string {
	words := make([]string, 0, len(defs)+strayWordsExtra+1)
	words = append(words, path)
	for i := range len(defs) + strayWordsExtra {
		words = append(words, "zzstray"+strconv.Itoa(i))
	}
	return strings.Join(words, " ")
}

// takesFreeText reports whether a command declares a rest-of-line leaf, whose
// free text accepts any word (AC-10's declared free text).
func takesFreeText(defs []command.ArgDef) bool {
	for i := range defs {
		if defs[i].Rest() {
			return true
		}
	}
	return false
}

// TestRegistryWalkStrayWord types, after every registered command, a word for
// each leaf it declares and two words more, and requires the line judgment
// (command.ReadDispatchLineWith) to refuse the line with an operator error.
//
// Each line is judged under the command it was typed for, resolved by the walk
// (registryWalk.resolveLine) as the daemon's dispatcher resolves it: the
// longest leading run of words that names a command it runs, a plugin's
// included. command.CanonicalLine's own resolver knows only the commands this
// process records, holds a local route for or finds in the model, and a
// plugin's commands are recorded at Stage 1, which this test does not run: a
// plugin command with no model node would name no command there and be
// answered unchanged, never judged, and one under a model parent (`show bgp
// healthcheck`) would be judged under the parent's grammar, not its own.
//
// A command that declares a rest-of-line leaf takes free text whole and is not
// probed. On a command with a default selector, one leftover word is its
// shorthand, so two are typed; two words are refused with the `| limit` fix
// (AC-9). A plugin command's default selector reaches the registries at
// Stage 1 too, so its line is judged as on a command that declares none; its
// census line says `plugin`.
//
// VALIDATES: AC-10, every word left over after a command's declared grammar and
// after the view-word or default-selector rewrite is refused, with a problem,
// a why and a fix (*opererr.Error).
// PREVENTS: a command that passes undeclared words through to its handler,
// which reads or drops them unjudged: an escape in the tail judgment
// (tail_judgment.go judgeTailWords, leftoverRefusal) for a command that
// declares no default selector, or a handler reading an
// argument its command's model does not declare.
func TestRegistryWalkStrayWord(t *testing.T) {
	walk := readRegistryWalk(t)
	var lines []string
	probed := 0
	for _, path := range slices.Sorted(maps.Keys(walk.commands)) {
		held := walk.commands[path]
		if takesFreeText(held.defs) {
			continue
		}
		probed++
		line := strayLine(path, held.defs)
		answered, err := command.ReadDispatchLineWith(line, walk.resolveLine)
		if err == nil {
			lines = append(lines, censusLine("stray-word", path, held.channel,
				"kept the words after its grammar: "+strconv.Quote(line)+" answered "+strconv.Quote(answered.Text())))
			continue
		}
		if _, operator := errors.AsType[*opererr.Error](err); !operator {
			lines = append(lines, censusLine("stray-word", path, held.channel,
				"refused "+strconv.Quote(line)+" without an operator error: "+err.Error()))
		}
	}
	if probed == 0 {
		t.Fatal("the walk probed no command: the composition root is not linked")
	}
	t.Logf("probed %d commands with stray words", probed)
	reportCensus(t, "TestRegistryWalkStrayWord", lines)
}

// familyKey is the `| limit` key whose value kind judges a provider's
// supported families.
const familyKey = "family"

// providerWalk is what the provider judgment reads besides the walked
// commands: whether a command is open to providers, and the protocol names the
// redistribution protocol registry holds.
type providerWalk struct {
	open      func(command string) bool
	protocols []string
}

// providerFaults judges each provider once every init() has run, against what
// a registration cannot judge at its own time: its command is open to
// providers; its protocol is a redistribution protocol name; its hidden
// command is a walked command; its protocol and views are named like no child
// command and no view of its command, and its keys like no key of the
// command's `| limit`; each key's kind is registered; each redirect entry
// names a key the command or the provider declares and a registered kind; and
// each supported family is a value the kind of the command's `| limit family`
// key accepts.
func (w registryWalk) providerFaults(providers []command.ProtocolProvider, pw providerWalk) []string {
	var lines []string
	for i := range providers {
		provider := &providers[i]
		path := provider.Command
		fault := func(detail string) {
			lines = append(lines, censusLine("protocol-provider", path, channelRegistry, "provider "+provider.Protocol+" "+detail))
		}
		if !pw.open(path) {
			fault("is registered on a command not open to protocol providers")
		}
		if !slices.Contains(pw.protocols, provider.Protocol) {
			fault("names protocol " + provider.Protocol + ", no name the redistribution protocol registry holds")
		}
		if _, walked := w.commands[provider.HiddenCommand]; !walked {
			fault("names hidden command " + provider.HiddenCommand + ", no recorded command path")
		}
		baseKeys := w.limitKeysAt(path)
		names := []string{provider.Protocol}
		for j := range provider.Views {
			names = append(names, provider.Views[j].Name)
		}
		for _, name := range names {
			if _, child := w.commands[path+" "+name]; child {
				fault("uses the word " + name + ", the child command " + path + " " + name)
			}
			if view, named := command.CommandViewNamed(path, name); named {
				fault("uses the word " + name + ", a " + view + " of the command")
			}
		}
		providerKeys := make([]string, 0, len(provider.Keys))
		for _, key := range provider.Keys {
			providerKeys = append(providerKeys, key.Key)
			if slices.Contains(baseKeys, key.Key) {
				fault("declares | limit key " + key.Key + ", a key the command declares")
			}
			if _, registered := command.LookupValueKind(key.Kind); !registered {
				fault("gives key " + key.Key + " value kind " + key.Kind + ", which no package registered")
			}
		}
		for _, detail := range redirectFaults(provider.Redirect, append(slices.Clone(baseKeys), providerKeys...)) {
			fault(detail)
		}
		for _, detail := range w.familyFaults(path, provider.Families) {
			fault(detail)
		}
	}
	return lines
}

// redirectFaults judges one redirect's entries against the keys of the line
// it serves and the registered kinds.
func redirectFaults(entries []command.RedirectEntry, keys []string) []string {
	var details []string
	for _, entry := range entries {
		if entry.Key != "" {
			if !slices.Contains(keys, entry.Key) {
				details = append(details, "redirects to key "+entry.Key+", which neither the command nor the provider declares")
			}
		}
		if entry.Kind == "" {
			continue
		}
		if _, registered := command.LookupValueKind(entry.Kind); !registered {
			details = append(details, "redirects by value kind "+entry.Kind+", which no package registered")
		}
	}
	return details
}

// familyFaults judges supported families by the kind of the command's
// `| limit family` key.
func (w registryWalk) familyFaults(path string, families []string) []string {
	if len(families) == 0 {
		return nil
	}
	var kind string
	for _, limit := range w.limitsAt(path) {
		if limit.key == familyKey {
			kind = limit.kind
		}
	}
	if kind == "" {
		return []string{"declares supported families, but the command's | limit has no typed family key"}
	}
	check, registered := command.LookupValueKind(kind)
	if !registered {
		return []string{"declares supported families, but the family key's value kind " + kind + " is not registered"}
	}
	var details []string
	for _, family := range families {
		if _, verdict, _ := check.Check(family); verdict != command.ValueAccepted {
			details = append(details, "supports family "+family+", which the family key's value kind "+kind+" refuses")
		}
	}
	return details
}

// limitKeysAt answers the `| limit` keys path declares, on both channels.
func (w registryWalk) limitKeysAt(path string) []string {
	limits := w.limitsAt(path)
	keys := make([]string, 0, len(limits))
	for _, limit := range limits {
		keys = append(keys, limit.key)
	}
	return keys
}

// TestProtocolProvidersWellFormed judges every protocol provider the
// composition root registers, and every command's own leftover-word redirect,
// once every init() has run; then proves each judgment refuses the fault it
// names, over a provider built on a walked command with a typed `| limit
// family` key.
//
// VALIDATES: spec-show-rib-1-command-providers AC-2, the registry walk side:
// a provider on a command not open to providers, a protocol the
// redistribution protocol registry does not name, a hidden command that is no
// recorded command path, a protocol, view or key named like a child command,
// a view or a key of the command, a redirect key neither set declares, an
// unregistered kind, and a supported family the kind of the command's
// `| limit family` key refuses (the in-tree counterpart of the Stage 1 family
// check).
// PREVENTS: a compiled-in provider whose fault init() order hid from its
// registration reaching an operator's line.
func TestProtocolProvidersWellFormed(t *testing.T) {
	walk := readRegistryWalk(t)
	protocols := redistevents.ProtocolNames()
	if len(protocols) == 0 {
		t.Fatal("the redistribution protocol registry holds no name: the composition root is not linked")
	}
	registered := providerWalk{open: command.IsProviderCommand, protocols: protocols}

	t.Run("every registered provider and redirect", func(t *testing.T) {
		providers := command.ProtocolProviders()
		t.Logf("judged %d protocol providers on %d open commands", len(providers), len(command.ProviderCommands()))
		lines := walk.providerFaults(providers, registered)
		for _, path := range walk.paths() {
			entries, found := command.LeftoverRedirectForCommand(path)
			if !found {
				continue
			}
			for _, detail := range redirectFaults(entries, walk.limitKeysAt(path)) {
				lines = append(lines, censusLine("leftover-redirect", path, channelRegistry, detail))
			}
		}
		reportCensus(t, "TestProtocolProvidersWellFormed", lines)
	})

	t.Run("each fault is refused", func(t *testing.T) {
		base, familyKind := providerBase(t, walk)
		protocol := unclashedProtocol(t, walk, base, protocols)
		accepted := acceptedFamily(t, familyKind)
		const child = "provider-walk-child"
		walk.commands[base+" "+child] = walkedCommand{path: base + " " + child, channel: channelRegistry}
		baseView := baseViewOf(base)
		open := providerWalk{open: func(path string) bool { return path == base }, protocols: protocols}
		wellFormed := func() command.ProtocolProvider {
			return command.ProtocolProvider{
				Command: base, Protocol: protocol, HiddenCommand: base,
				Keys:     []command.ProviderKey{{Key: "provider-walk-key", Kind: familyKind}},
				Views:    []command.PipeFilter{{Name: "provider-walk-view", Argument: command.ArgNone}},
				Families: []string{accepted},
				Redirect: []command.RedirectEntry{{Key: familyKey, Kind: familyKind, Why: "a family"}, {Key: "provider-walk-key"}},
			}
		}
		if lines := walk.providerFaults([]command.ProtocolProvider{wellFormed()}, open); len(lines) != 0 {
			t.Fatalf("a well-formed provider is refused:\n%s", strings.Join(lines, "\n"))
		}
		closed := providerWalk{open: func(string) bool { return false }, protocols: protocols}
		rows := []struct {
			name   string
			mutate func(p *command.ProtocolProvider)
			pw     providerWalk
			want   string
		}{
			{"a command not open", func(*command.ProtocolProvider) {}, closed, "not open to protocol providers"},
			{"an unknown protocol", func(p *command.ProtocolProvider) { p.Protocol = "provider-walk-protocol" }, open, "no name the redistribution protocol registry holds"},
			{"an unknown hidden command", func(p *command.ProtocolProvider) { p.HiddenCommand = "show provider walk hidden" }, open, "no recorded command path"},
			{"a protocol named like a child", func(p *command.ProtocolProvider) { p.Protocol = child }, open, "the child command " + base + " " + child},
			{"a protocol named like a view", func(p *command.ProtocolProvider) { p.Protocol = baseView }, open, "uses the word " + baseView + ", a pipe operation of the command"},
			{"a view named like a child", func(p *command.ProtocolProvider) { p.Views[0].Name = child }, open, "the child command " + base + " " + child},
			{"a view named like a view", func(p *command.ProtocolProvider) { p.Views[0].Name = baseView }, open, "uses the word " + baseView + ", a pipe operation of the command"},
			{"a key named like a key", func(p *command.ProtocolProvider) { p.Keys[0].Key = familyKey }, open, "declares | limit key family, a key the command declares"},
			{"an unregistered key kind", func(p *command.ProtocolProvider) { p.Keys[0].Kind = "provider-walk-kind" }, open, "value kind provider-walk-kind, which no package registered"},
			{"an undeclared redirect key", func(p *command.ProtocolProvider) { p.Redirect[1].Key = "provider-walk-other" }, open, "redirects to key provider-walk-other"},
			{"an unregistered redirect kind", func(p *command.ProtocolProvider) { p.Redirect[0].Kind = "provider-walk-kind" }, open, "redirects by value kind provider-walk-kind"},
			{"a family the family key refuses", func(p *command.ProtocolProvider) { p.Families = []string{"provider/walk"} }, open, "supports family provider/walk, which the family key's value kind " + familyKind + " refuses"},
		}
		for _, row := range rows {
			provider := wellFormed()
			row.mutate(&provider)
			found := walk.providerFaults([]command.ProtocolProvider{provider}, row.pw)
			if !slices.ContainsFunc(found, func(line string) bool { return strings.Contains(line, row.want) }) {
				t.Errorf("%s: no fault holds %q; found:\n%s", row.name, row.want, strings.Join(found, "\n"))
			}
		}
	})
}

// providerBase answers a walked command whose `| limit family` key names a
// registered value kind and which declares a view of its own, with that kind.
// The command is its own provider's hidden command, so it is a walked command.
func providerBase(t *testing.T, walk registryWalk) (path, familyKind string) {
	t.Helper()
	for _, candidate := range slices.Sorted(maps.Keys(walk.commands)) {
		if baseViewOf(candidate) == "" {
			continue
		}
		for _, limit := range walk.limitsAt(candidate) {
			if limit.key != familyKey {
				continue
			}
			if _, registered := command.LookupValueKind(limit.kind); registered {
				return candidate, limit.kind
			}
		}
	}
	t.Fatal("no walked command has a typed | limit family key and a view: the composition root is not linked")
	return "", ""
}

// baseViewOf answers the first pipe operation of path other than `| limit`, or "".
func baseViewOf(path string) string {
	for _, filter := range command.PipeFiltersForCommand(path) {
		if filter.Name != limitOperation {
			return filter.Name
		}
	}
	return ""
}

// unclashedProtocol answers a registered protocol name that is no child
// command and no view of base.
func unclashedProtocol(t *testing.T, walk registryWalk, base string, protocols []string) string {
	t.Helper()
	for _, protocol := range protocols {
		if _, child := walk.commands[base+" "+protocol]; child {
			continue
		}
		if _, named := command.CommandViewNamed(base, protocol); named {
			continue
		}
		return protocol
	}
	t.Fatalf("every registered protocol is a child command or a view of %s", base)
	return ""
}

// acceptedFamily answers a value the family kind accepts.
func acceptedFamily(t *testing.T, kindName string) string {
	t.Helper()
	kind, _ := command.LookupValueKind(kindName)
	candidates := []string{kind.Example}
	if kind.Enumerate != nil {
		candidates = append(kind.Enumerate(), candidates...)
	}
	for _, candidate := range candidates {
		if _, verdict, _ := kind.Check(candidate); verdict == command.ValueAccepted {
			return candidate
		}
	}
	t.Fatalf("value kind %s accepts none of its own values", kindName)
	return ""
}
