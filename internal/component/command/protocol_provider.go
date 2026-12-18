// Design: docs/architecture/api/commands.md — per-command declarations: protocol providers
// Related: leftover_redirect.go — RedirectEntry and the redirect-shape check a provider's redirect passes
// Related: view_child.go — ViewChildClash, the wording of a protocol or view named like a child
// Related: pipe_filter.go — the command's own operation set a provider never writes into

package command

import (
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// ViewProtocolProvider names a protocol provider in a refusal ViewChildClash
// words: a provider's protocol is a word typed after the command, as a view is.
const ViewProtocolProvider = "protocol provider"

// providerFamilyLenMax bounds a supported family name to the 64-byte budget
// of every other declared name.
const providerFamilyLenMax = 64

// ProtocolProvider is what the plugin that owns one protocol declares about a
// command whose owner opened it to providers: the command, the protocol (a
// name the redistribution protocol registry holds), the hidden command a line
// selecting the protocol is forwarded to, the `| limit` keys and the views the
// provider adds to the command's own, the address families it answers, and
// its leftover-word redirect. It is a pure value, so a plugin outside this
// process declares the same provider at Stage 1. The provider's keys and views
// join the command's only on a line that selects the protocol; they are never
// written into the command's own operation set.
type ProtocolProvider struct {
	Command       string
	Protocol      string
	HiddenCommand string
	// Keys are the `| limit` keys the provider adds, each with the value kind
	// that judges its value, in the order help lists them.
	Keys []ProviderKey
	// Views are the pipe operations the provider adds, each as a command
	// declares its own (PipeFilter), without keys: a provider's keys are Keys.
	Views []PipeFilter
	// Families are the canonical address-family names the provider answers;
	// none narrows nothing.
	Families []string
	// Redirect is the provider's leftover-word redirect, in its order.
	Redirect []RedirectEntry
}

// ProviderKey is one `| limit` key a protocol provider adds, and the value
// kind that judges its value.
type ProviderKey struct {
	Key  string
	Kind string
}

// providerEntry is one registered provider and who holds it: compiledInOwner for
// a compiled-in one, or one plugin of each server that declared it
// (DeclarationScope).
type providerEntry struct {
	provider ProtocolProvider
	owners   []string
}

// heldForOtherServers reports whether only plugins of other servers in this
// process hold the entry and provider is equal to it, so owner's server may
// hold it beside them.
func (e providerEntry) heldForOtherServers(owner string, provider ProtocolProvider) bool {
	if owner == compiledInOwner {
		return false
	}
	for _, holder := range e.owners {
		if holder == compiledInOwner {
			return false
		}
		if sameDeclarationScope(holder, owner) {
			return false
		}
	}
	return reflect.DeepEqual(e.provider, provider)
}

// protocolProviders holds the commands their owners opened to providers and
// each provider by (command, protocol).
//
// Safe for concurrent use.
var protocolProviders = struct {
	mu        sync.RWMutex
	open      map[string]bool
	byCommand map[string]map[string]providerEntry
}{open: make(map[string]bool), byCommand: make(map[string]map[string]providerEntry)}

// RegisterProviderCommand declares, from init(), that the owner of command
// opens it to protocol providers. An empty path is a Ze defect and panics with
// BUG; opening a path twice is no change.
func RegisterProviderCommand(command string) {
	path := normalizeCommand(command)
	if path == "" {
		panic("BUG: command.RegisterProviderCommand: no command path")
	}
	protocolProviders.mu.Lock()
	defer protocolProviders.mu.Unlock()
	protocolProviders.open[path] = true
}

// IsProviderCommand reports whether command's owner opened it to providers.
//
// Safe for concurrent use.
func IsProviderCommand(command string) bool {
	return isProviderPath(normalizeCommand(command))
}

// mayNameProvider reports, with no allocation, whether command, a command part
// as typed, begins with the path of a command open to providers followed by a
// space: only such a line can select a provider by the word after the command.
// A path typed with other spacing answers false here; its word is still
// rewritten to `| limit protocol <p>` by the tail judgment, whose rewritten
// line is read again and names the provider through its chain.
// Safe for concurrent use.
func mayNameProvider(command string) bool {
	protocolProviders.mu.RLock()
	defer protocolProviders.mu.RUnlock()
	for path := range protocolProviders.open {
		if len(command) <= len(path) {
			continue
		}
		if command[len(path)] != ' ' {
			continue
		}
		if strings.EqualFold(command[:len(path)], path) {
			return true
		}
	}
	return false
}

// isProviderPath is IsProviderCommand for path, already normalized (a
// resolved command path, a registry's path): it allocates nothing, so the line
// reader asks it on every line at no cost. Safe for concurrent use.
func isProviderPath(path string) bool {
	protocolProviders.mu.RLock()
	defer protocolProviders.mu.RUnlock()
	return protocolProviders.open[path]
}

// ProviderCommands answers every command opened to providers, sorted.
//
// Safe for concurrent use.
func ProviderCommands() []string {
	protocolProviders.mu.RLock()
	defer protocolProviders.mu.RUnlock()
	return slices.Sorted(maps.Keys(protocolProviders.open))
}

// RegisterProtocolProvider registers, from init(), the provider a compiled-in
// plugin declares. A provider ValidateProtocolProvider refuses, a second
// provider of one (command, protocol), and a name that clashes with what the
// command already holds (providerClash) are Ze defects and panic with BUG.
// Whether the command is open to providers, and a clash with what registers
// after it, are judged by the registry walk test, because init() order lets
// the provider register before the command's owner opens it, declares its
// pipe filters, or the dispatcher records its child commands.
func RegisterProtocolProvider(provider ProtocolProvider) {
	if err := ValidateProtocolProvider(provider); err != nil {
		panic("BUG: command.RegisterProtocolProvider: " + err.Error())
	}
	provider = normalizedProvider(provider)
	protocolProviders.mu.Lock()
	defer protocolProviders.mu.Unlock()
	if err := providerClash(compiledInOwner, provider, false, nil); err != nil {
		panic("BUG: command.RegisterProtocolProvider: " + err.Error())
	}
	storeProvider(compiledInOwner, provider)
}

// RegisterPluginProtocolProviders registers the providers a plugin outside
// this repository declares, under the owner DeclarationScope.Owner answers for
// it. It refuses what RegisterProtocolProvider refuses, and a provider on a
// command not open to providers, with an operator error rather than a panic:
// the declaration arrived over a socket. Nothing is recorded when any one
// provider is refused, and the first owner of a (command, protocol) keeps it.
// The equal provider a plugin of another server in this process registered is
// held beside it.
//
// The caller MUST serialize two owners' registrations, as plugin startup does
// (startupRegistrationMu), and MUST call UnregisterPluginProtocolProviders when
// the owner stops or its startup is rolled back.
func RegisterPluginProtocolProviders(owner string, providers []ProtocolProvider) error {
	if owner == "" {
		return opererr.New("a plugin registers protocol providers under no name",
			"a plugin's providers are withdrawn by its name when it stops, and the empty name holds the compiled-in providers",
			"register the providers under the plugin's name")
	}
	normalized := make([]ProtocolProvider, 0, len(providers))
	for i := range providers {
		if err := ValidateProtocolProvider(providers[i]); err != nil {
			return err
		}
		normalized = append(normalized, normalizedProvider(providers[i]))
	}
	protocolProviders.mu.Lock()
	defer protocolProviders.mu.Unlock()
	batch := make(map[string]bool, len(normalized))
	for i := range normalized {
		if err := providerClash(owner, normalized[i], true, batch); err != nil {
			return err
		}
		batch[providerSlot(normalized[i].Command, normalized[i].Protocol)] = true
	}
	for i := range normalized {
		storeProvider(owner, normalized[i])
	}
	return nil
}

// UnregisterPluginProtocolProviders takes back every provider the owner
// registered, so the registry holds what it held before. It MUST be called on
// every path that takes back the owner's other declarations. It reports
// nothing: a caller tears an owner down without knowing whether it declared a
// provider.
//
// Safe for concurrent use.
func UnregisterPluginProtocolProviders(owner string) {
	// The owner "" holds the compiled-in providers, which no plugin's stop
	// withdraws; RegisterPluginProtocolProviders refuses it as a plugin name.
	if owner == "" {
		return
	}
	protocolProviders.mu.Lock()
	defer protocolProviders.mu.Unlock()
	for command, byProtocol := range protocolProviders.byCommand {
		for protocol := range byProtocol {
			entry := byProtocol[protocol]
			entry.owners = slices.DeleteFunc(entry.owners, func(holder string) bool { return holder == owner })
			if len(entry.owners) == 0 {
				delete(byProtocol, protocol)
				continue
			}
			byProtocol[protocol] = entry
		}
		if len(byProtocol) == 0 {
			delete(protocolProviders.byCommand, command)
		}
	}
}

// ProtocolProviderFor answers the provider registered for protocol on exactly
// command, and false when none is.
//
// Safe for concurrent use.
func ProtocolProviderFor(command, protocol string) (ProtocolProvider, bool) {
	protocolProviders.mu.RLock()
	defer protocolProviders.mu.RUnlock()
	entry, found := protocolProviders.byCommand[normalizeCommand(command)][protocol]
	if !found {
		return ProtocolProvider{}, false
	}
	return cloneProvider(entry.provider), true
}

// ProtocolProviders answers every registered provider, sorted by command and
// then by protocol, for the registry walk and for help.
//
// Safe for concurrent use.
func ProtocolProviders() []ProtocolProvider {
	protocolProviders.mu.RLock()
	defer protocolProviders.mu.RUnlock()
	var providers []ProtocolProvider
	for _, command := range slices.Sorted(maps.Keys(protocolProviders.byCommand)) {
		byProtocol := protocolProviders.byCommand[command]
		for _, protocol := range slices.Sorted(maps.Keys(byProtocol)) {
			providers = append(providers, cloneProvider(byProtocol[protocol].provider))
		}
	}
	return providers
}

// EmptyProtocolProvidersForTest empties the provider registry, the opened
// commands included, for one test and answers the function that restores what
// it held, which the test MUST call when it ends, typically through t.Cleanup.
// Not safe for concurrent use with another test that empties the registry.
func EmptyProtocolProvidersForTest() (restore func()) {
	protocolProviders.mu.Lock()
	defer protocolProviders.mu.Unlock()
	open, byCommand := protocolProviders.open, protocolProviders.byCommand
	protocolProviders.open = make(map[string]bool)
	protocolProviders.byCommand = make(map[string]map[string]providerEntry)
	return func() {
		protocolProviders.mu.Lock()
		defer protocolProviders.mu.Unlock()
		protocolProviders.open, protocolProviders.byCommand = open, byCommand
	}
}

// ValidateProtocolProvider judges one provider declaration on its own, before
// any registry is read: the command and the hidden command name a path, the
// protocol is a lowercase token of 1 to 64 bytes, each key and its kind are
// lowercase tokens, each view is one a command may declare (declaredFilterRefusal)
// and carries no keys, each family is a name of at most 64 bytes, nothing is
// named twice, and the redirect passes ValidateLeftoverRedirect. The in-tree
// registration and the plugin-owner entry both call it, so a compiled-in
// provider and one a plugin declares are refused with the same words.
func ValidateProtocolProvider(provider ProtocolProvider) error {
	command := normalizeCommand(provider.Command)
	if command == "" {
		return providerRefusal(provider, "names no command",
			"a provider answers for one command its owner opened to providers, named by its path",
			"name the command path the provider answers for")
	}
	if !validPipeFilterKey(provider.Protocol) {
		var problem textbuf.Buffer
		problem.Str("names the protocol ").Quoted(provider.Protocol).Str(", which is not a lowercase token of 1 to 64 bytes")
		return providerRefusal(provider, problem.String(),
			"the protocol is the word that selects the provider, `| limit protocol <protocol>`, named as the redistribution protocol registry names it",
			"name the protocol as the redistribution protocol registry names it")
	}
	if normalizeCommand(provider.HiddenCommand) == "" {
		return providerRefusal(provider, "names no hidden command",
			"a line selecting the protocol is forwarded to the provider's hidden command, which answers it",
			"name the command path the provider answers on")
	}
	if err := providerKeysRefusal(provider); err != nil {
		return err
	}
	if err := providerViewsRefusal(provider, command); err != nil {
		return err
	}
	if err := providerFamiliesRefusal(provider); err != nil {
		return err
	}
	return ValidateLeftoverRedirect(provider.Redirect)
}

// providerKeysRefusal refuses a key or kind that is not a lowercase token and
// a key named twice.
func providerKeysRefusal(provider ProtocolProvider) error {
	seen := make(map[string]bool, len(provider.Keys))
	for _, key := range provider.Keys {
		if !validPipeFilterKey(key.Key) {
			var problem textbuf.Buffer
			problem.Str("declares the | limit key ").Quoted(key.Key).Str(", which is not a lowercase token")
			return providerRefusal(provider, problem.String(),
				"a key is spelled as every `| limit` key is: lowercase letters, digits and hyphens, at most 64 bytes",
				"spell the key as a lowercase token")
		}
		if !validPipeFilterKey(key.Kind) {
			var problem textbuf.Buffer
			problem.Str("gives the | limit key ").Str(key.Key).Str(" the kind ").Quoted(key.Kind).Str(", which is not a lowercase token")
			return providerRefusal(provider, problem.String(),
				"every `| limit` key declares the value kind that judges its value, named as the kind registers",
				"name the registered value kind of the key")
		}
		if seen[key.Key] {
			return providerRefusal(provider, "declares the | limit key "+key.Key+" twice",
				"a key has one value kind, and a second declaration would give it two",
				"declare the key "+key.Key+" once")
		}
		seen[key.Key] = true
	}
	return nil
}

// providerViewsRefusal refuses a view that is not a lowercase token, one a
// command may not declare (declaredFilterRefusal), one that carries keys, and a
// view named twice.
func providerViewsRefusal(provider ProtocolProvider, command string) error {
	seen := make(map[string]bool, len(provider.Views))
	for i := range provider.Views {
		view := &provider.Views[i]
		if !validPipeFilterKey(view.Name) {
			var problem textbuf.Buffer
			problem.Str("declares the view ").Quoted(view.Name).Str(", which is not a lowercase token")
			return providerRefusal(provider, problem.String(),
				"a view is a pipe operation, typed after a pipe as a lowercase word",
				"spell the view as a lowercase token")
		}
		if len(view.Keys) > 0 {
			return providerViewKeys(provider, view.Name)
		}
		if len(view.KeyKinds) > 0 {
			return providerViewKeys(provider, view.Name)
		}
		if refusal := declaredFilterRefusal([]string{command}, *view); refusal != "" {
			return providerRefusal(provider, "declares the view "+view.Name+", which no command may declare", refusal,
				"give the view "+view.Name+" a name and an argument a command may declare")
		}
		if seen[view.Name] {
			return providerRefusal(provider, "declares the view "+view.Name+" twice",
				"one name names one view",
				"declare the view "+view.Name+" once")
		}
		seen[view.Name] = true
	}
	return nil
}

// providerViewKeys is the refusal of a provider view that declares keys.
func providerViewKeys(provider ProtocolProvider, view string) error {
	return providerRefusal(provider, "declares keys on the view "+view,
		"a provider's keys are `| limit` keys, declared as its keys, never on a view",
		"declare the keys of the view "+view+" as the provider's | limit keys")
}

// providerFamiliesRefusal refuses an empty family, one longer than 64 bytes or
// holding a space, and a family named twice. Whether the command's
// `| limit family` key accepts each one is judged by the registry walk test,
// once every family is registered.
func providerFamiliesRefusal(provider ProtocolProvider) error {
	seen := make(map[string]bool, len(provider.Families))
	for _, family := range provider.Families {
		if family == "" {
			return providerRefusal(provider, "declares an empty supported family",
				"a supported family is the canonical name of an address family, such as the `| limit family` key accepts",
				"name each supported family by its canonical name")
		}
		if len(family) > providerFamilyLenMax {
			return providerRefusal(provider, "declares a supported family longer than 64 bytes",
				"a family name fits the 64-byte budget of every declared name",
				"name each supported family by its canonical name")
		}
		if strings.ContainsAny(family, " \t|\"'") {
			var problem textbuf.Buffer
			problem.Str("declares the supported family ").Quoted(family).Str(", which holds a space, a pipe or a quote")
			return providerRefusal(provider, problem.String(),
				"a family name is one word an operator types as the value of `| limit family`",
				"name each supported family by its canonical name")
		}
		if seen[family] {
			return providerRefusal(provider, "declares the supported family "+family+" twice",
				"a family is supported once",
				"declare the family "+family+" once")
		}
		seen[family] = true
	}
	return nil
}

// providerRefusal is the refusal of one provider declaration: the problem
// names the provider by its protocol and command, then the fault.
func providerRefusal(provider ProtocolProvider, fault, why, fix string) error {
	var problem textbuf.Buffer
	problem.Str("the protocol provider ").Quoted(provider.Protocol).Str(" of ").
		Quoted(normalizeCommand(provider.Command)).Str(" ").Str(fault)
	return opererr.New(problem.String(), why, fix)
}

// providerClash answers why a validated provider cannot join the registry as it
// stands, or nil: a second provider of its (command, protocol), already held or
// earlier in the same batch; with requireOpen, a command not opened to
// providers; a protocol named like a child command or a view of the command; a
// view named like a child command, a view of the command or a pipe alias it
// would shadow; a key the command's own `| limit` declares. The caller MUST
// hold protocolProviders.mu.
func providerClash(owner string, provider ProtocolProvider, requireOpen bool, batch map[string]bool) error {
	command, protocol := provider.Command, provider.Protocol
	if entry, held := protocolProviders.byCommand[command][protocol]; held {
		if !entry.heldForOtherServers(owner, provider) {
			return providerDuplicate(provider)
		}
	}
	if batch[providerSlot(command, protocol)] {
		return providerDuplicate(provider)
	}
	if requireOpen {
		if !protocolProviders.open[command] {
			return providerRefusal(provider, "names a command not open to protocol providers",
				"a provider's keys and views join a command only where its owner opened the command to providers",
				"register the provider on a command its owner opened to providers")
		}
	}
	if commandPathRecorded(command + " " + protocol) {
		return ViewChildClash(command, protocol, ViewProtocolProvider)
	}
	if view, named := commandViewNamed(command, protocol); named {
		return providerRefusal(provider, "is named like the "+view+" "+protocol+" of the command",
			"a word typed after a command runs its view before its default selector, so the word would never select the provider",
			"rename the "+view+" "+protocol+" of "+command)
	}
	for i := range provider.Views {
		name := provider.Views[i].Name
		if commandPathRecorded(command + " " + name) {
			return ViewChildClash(command, name, ViewPipeOperation)
		}
		if view, named := commandViewNamed(command, name); named {
			return providerRefusal(provider, "declares the view "+name+", which the command declares as its own "+view,
				"a line selecting the provider reads the command's views and the provider's together, so one name would name two views",
				"rename the view "+name+" of the protocol provider "+protocol)
		}
	}
	if name, aliasPath, shadowed := aliasShadowing([]string{command}, provider.Views); shadowed {
		var why textbuf.Buffer
		why.Str("the view would resolve before the pipe alias ").Str(name).Str(" of ")
		if aliasPath == globalPath {
			why.Str("every command")
		} else {
			why.Quoted(aliasPath)
		}
		return providerRefusal(provider, "declares the view "+name+", the name of a pipe alias",
			why.Str(", which would never be reached").String(),
			"rename the view "+name+" of the protocol provider "+protocol)
	}
	for _, key := range provider.Keys {
		if slices.Contains(commandLimitKeys(command), key.Key) {
			return providerRefusal(provider, "declares the | limit key "+key.Key+", which the command declares as its own",
				"a line selecting the provider reads the command's keys and the provider's together, so one key would have two value kinds",
				"drop the key "+key.Key+" of the protocol provider "+protocol+"; the command's own key reaches it")
		}
	}
	return nil
}

// providerDuplicate is the refusal of a second provider of one (command,
// protocol).
func providerDuplicate(provider ProtocolProvider) error {
	return providerRefusal(provider, "is registered a second time",
		"one protocol answers a command through one provider, and the first registration keeps it",
		"register the provider "+provider.Protocol+" of "+provider.Command+" once")
}

// CommandViewNamed answers which kind of view of command, if any, carries
// name: ViewPipeOperation for one of its own pipe operations, ViewPipeAlias for
// one of its pipe aliases. The registry walk judges a compiled-in provider with
// it, once every init() declared its views.
//
// Safe for concurrent use.
func CommandViewNamed(command, name string) (view string, named bool) {
	return commandViewNamed(normalizeCommand(command), name)
}

// commandViewNamed answers which kind of view of command, if any, carries
// name: one of its own pipe operations or one of its pipe aliases.
func commandViewNamed(command, name string) (view string, named bool) {
	if set, held := lookupPipeFilters(command); held {
		if _, clash := set.byName[name]; clash {
			return ViewPipeOperation, true
		}
	}
	if set, held := aliasRegistry.lookup(command); held {
		if _, clash := set.byName[name]; clash {
			return ViewPipeAlias, true
		}
	}
	return "", false
}

// commandLimitKeys answers the keys of command's own `| limit` operation.
func commandLimitKeys(command string) []string {
	set, held := lookupPipeFilters(command)
	// refuse-by-default: guards providerClash -- a command with no operation set declares no `| limit` key, so no provider key can clash with one.
	if !held {
		return nil
	}
	return set.byName[pipeNameLimit].Keys
}

// providerNamedLike answers whether a provider registered on command uses name
// as its protocol (ViewProtocolProvider) or as one of its views
// (ViewPipeOperation): the half of the child-command clash a child recorded
// after the provider meets (childNamedLikeView).
//
// Safe for concurrent use.
func providerNamedLike(command, name string) (view string, named bool) {
	protocolProviders.mu.RLock()
	defer protocolProviders.mu.RUnlock()
	byProtocol := protocolProviders.byCommand[command]
	if _, held := byProtocol[name]; held {
		return ViewProtocolProvider, true
	}
	for protocol := range byProtocol {
		views := byProtocol[protocol].provider.Views
		for i := range views {
			if views[i].Name == name {
				return ViewPipeOperation, true
			}
		}
	}
	return "", false
}

// providerSlot is the batch key of one (command, protocol).
func providerSlot(command, protocol string) string {
	return command + "|" + protocol
}

// storeProvider records provider under owner. The caller MUST hold
// protocolProviders.mu and MUST have judged providerClash.
func storeProvider(owner string, provider ProtocolProvider) {
	byProtocol := protocolProviders.byCommand[provider.Command]
	if byProtocol == nil {
		byProtocol = make(map[string]providerEntry)
		protocolProviders.byCommand[provider.Command] = byProtocol
	}
	entry := byProtocol[provider.Protocol]
	entry.provider = provider
	entry.owners = append(entry.owners, owner)
	byProtocol[provider.Protocol] = entry
}

// normalizedProvider answers an owned copy of a validated provider with both
// command paths normalized.
func normalizedProvider(provider ProtocolProvider) ProtocolProvider {
	provider = cloneProvider(provider)
	provider.Command = normalizeCommand(provider.Command)
	provider.HiddenCommand = normalizeCommand(provider.HiddenCommand)
	return provider
}

// cloneProvider answers a copy of provider that shares no slice with it.
func cloneProvider(provider ProtocolProvider) ProtocolProvider {
	provider.Keys = slices.Clone(provider.Keys)
	if len(provider.Views) > 0 {
		views := make([]PipeFilter, 0, len(provider.Views))
		for i := range provider.Views {
			views = append(views, clonePipeFilter(provider.Views[i]))
		}
		provider.Views = views
	}
	provider.Families = slices.Clone(provider.Families)
	provider.Redirect = slices.Clone(provider.Redirect)
	return provider
}
