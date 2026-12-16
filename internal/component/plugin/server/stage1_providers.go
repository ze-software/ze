// Design: docs/architecture/plugin/plugin-system.md -- One table of Stage 1 checks: the protocol-providers entry
// Related: stage1_checks.go -- the protocol-providers entry of the Stage 1 table, which calls validateProtocolProviderDecls
// Related: startup.go -- onRegistration, which registers the providers under the plugin's name after its pipes
// Related: stage1_commands.go -- commandModules, the module set the hidden-command check reads
// Related: restart.go -- releasePluginRegistrations, which takes the providers back with the plugin

package server

import (
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// providerBoundWhy says why each list of a provider declaration is bounded.
const providerBoundWhy = "a Stage 1 declaration is read off a connection, so every list it carries is bounded " +
	"before anything stores it, as a pipe's keys and a message's pipes are"

// validateProtocolProviderDecls judges the protocol providers the plugin named
// name declares at Stage 1, before any is stored. For each provider it asks
// command.ValidateProtocolProvider first, the one validator a compiled-in
// provider passes too, then the checks only a provider that arrives at Stage 1
// owes (spec-show-rib-2 D-8): the bounds of its lists and of its texts, since
// the declaration is read off a connection; the protocol, the kinds and the
// redirect keys the registry walk test judges for a compiled-in provider, and
// the families, because the plugin arrives after the walk ran and after the
// compiled-in set fixed those names; and its hidden command, a command of this
// message whose node in the plugin's own module carries ze:hidden, because the
// plugin's commands and modules arrive at Stage 1.
//
// What needs the live provider registry (a second provider of one command and
// protocol, a command not open to providers, a name that clashes with the
// command's children, views or keys) is judged when onRegistration registers
// the providers (registerPluginProtocolProviders).
func validateProtocolProviderDecls(name string, input *rpc.DeclareRegistrationInput, site stage1Site) error {
	decls := input.ProtocolProviders
	if len(decls) > rpc.ProtocolProvidersMax {
		var problem textbuf.Buffer
		problem.Str("the message declares ").Int(int64(len(decls))).Str(" protocol providers, above the bound of ").
			Int(rpc.ProtocolProvidersMax)
		return opererr.New(problem.String(), providerBoundWhy, "declare at most 16 protocol providers in one Stage 1 message")
	}
	for i := range decls {
		decl := &decls[i]
		provider, err := protocolProviderFromDecl(decl)
		if err != nil {
			return err
		}
		if err := command.ValidateProtocolProvider(provider); err != nil {
			return err
		}
		if err := providerBoundsRefusal(decl); err != nil {
			return err
		}
		if err := providerArrivalRefusal(provider, input.Families); err != nil {
			return err
		}
		if err := providerHiddenCommandRefusal(name, provider, input, site); err != nil {
			return err
		}
	}
	return nil
}

// protocolProviderFromDecl converts one Stage 1 provider entry into the
// provider a compiled-in plugin registers for the same meaning, every list
// kept in its declared order. A view whose argument is outside the vocabulary
// a pipe operation states is refused here, because it has no argument kind to
// convert to.
func protocolProviderFromDecl(decl *rpc.ProtocolProviderDecl) (command.ProtocolProvider, error) {
	provider := command.ProtocolProvider{
		Command:       decl.Command,
		Protocol:      decl.Protocol,
		HiddenCommand: decl.HiddenCommand,
		Families:      slices.Clone(decl.Families),
		Redirect:      command.RedirectEntriesFromDecls(decl.Redirect),
	}
	for _, kv := range decl.Keys {
		provider.Keys = append(provider.Keys, command.ProviderKey{Key: kv.Key, Kind: kv.Kind})
	}
	for i := range decl.Views {
		view := &decl.Views[i]
		argument, known := command.PipeArgKindNamed(view.Argument)
		if !known {
			return command.ProtocolProvider{}, providerDeclRefusal(decl,
				"declares the view "+clampDeclared(view.Name)+" with the argument "+quotedName(clampDeclared(view.Argument)),
				"a view is a pipe operation, and its argument is one a pipe operation states",
				"give the view "+clampDeclared(view.Name)+" one of the arguments none, optional, text, count, fields or path")
		}
		provider.Views = append(provider.Views, command.PipeFilter{
			Name:           view.Name,
			Description:    view.Description,
			Argument:       argument,
			ReplacesAnswer: view.ReplacesAnswer,
		})
	}
	return provider, nil
}

// providerBoundsRefusal refuses a provider whose keys, views, families or
// redirect entries run past their bound, a view description longer than a
// pipe's or holding a control character, and a redirect why that
// rpc.ValidateRedirectBounds refuses.
func providerBoundsRefusal(decl *rpc.ProtocolProviderDecl) error {
	if len(decl.Keys) > rpc.ProviderKeysMax {
		return providerCountRefusal(decl, len(decl.Keys), rpc.ProviderKeysMax, "| limit keys")
	}
	if len(decl.Views) > rpc.ProviderViewsMax {
		return providerCountRefusal(decl, len(decl.Views), rpc.ProviderViewsMax, "views")
	}
	if len(decl.Families) > rpc.ProviderFamiliesMax {
		return providerCountRefusal(decl, len(decl.Families), rpc.ProviderFamiliesMax, "supported families")
	}
	for i := range decl.Views {
		view := &decl.Views[i]
		// A view's description is the one-line summary completion and help
		// print, bounded as a pipe's is (validatePipeDecls).
		if err := validateDeclaredText(view.Description, maxSummaryLen, textOneLine); err != nil {
			return providerDeclRefusal(decl, "declares the view "+view.Name+" with a description of "+err.Error(),
				"a view's description is one line help and completion print, bounded as a pipe's description is",
				"give the view "+view.Name+" a one-line description of at most 256 bytes")
		}
	}
	if err := rpc.ValidateRedirectBounds(decl.Redirect); err != nil {
		return providerDeclRefusal(decl, "declares a leftover-word redirect that is refused: "+err.Error(),
			"the redirect is read off a connection, and its why reaches an operator's terminal",
			"declare at most 16 redirect entries, each with a one-line why of 1 to 512 bytes")
	}
	return nil
}

// providerCountRefusal is the refusal of a provider list of count entries,
// above its bound.
func providerCountRefusal(decl *rpc.ProtocolProviderDecl, count, bound int, list string) error {
	var fault textbuf.Buffer
	fault.Str("declares ").Int(int64(count)).Str(" ").Str(list).Str(", above the bound of ").Int(int64(bound))
	var fix textbuf.Buffer
	fix.Str("declare at most ").Int(int64(bound)).Str(" ").Str(list).Str(" on the provider")
	return providerDeclRefusal(decl, fault.String(), providerBoundWhy, fix.String())
}

// providerArrivalRefusal refuses what the registry walk test judges for a
// compiled-in provider once every init() has run, and a Stage 1 plugin arrives
// too late for: a protocol the engine did not register, a key kind or redirect
// kind no package registered, a redirect key neither the command's own
// `| limit` nor the provider declares, and a supported family neither
// registered nor declared by the same message's families member.
func providerArrivalRefusal(provider command.ProtocolProvider, declaredFamilies []rpc.FamilyDecl) error {
	// A protocol name is looked up, never registered: a name read off a
	// connection would pollute the process-global registry (resolveProtocol).
	if _, registered := redistevents.ProtocolIDOf(provider.Protocol); !registered {
		return providerKindRefusal(provider, "names a protocol the engine did not register",
			"a plugin answers for a protocol the engine knows, and cannot add a protocol name",
			"name a protocol this build of ze registers")
	}
	for _, key := range provider.Keys {
		if _, registered := command.LookupValueKind(key.Kind); !registered {
			return providerKindRefusal(provider, "gives the | limit key "+key.Key+" the value kind "+key.Kind+
				", which no package in this build registers",
				"the kind judges every value typed for the key, and an unknown kind would refuse them all",
				"give the key "+key.Key+" one of the kinds this build registers: "+strings.Join(command.ValueKindNames(), ", "))
		}
	}
	keys := providerRedirectKeys(provider)
	for i := range provider.Redirect {
		entry := &provider.Redirect[i]
		if entry.Kind != "" {
			if _, registered := command.LookupValueKind(entry.Kind); !registered {
				return providerKindRefusal(provider, "names in its leftover-word redirect the value kind "+entry.Kind+
					", which no package in this build registers",
					"the kind recognizes a word left over after the command, and an unknown kind would take no word",
					"name one of the kinds this build registers: "+strings.Join(command.ValueKindNames(), ", "))
			}
		}
		if entry.Key == "" {
			continue
		}
		if !slices.Contains(keys, entry.Key) {
			return providerKindRefusal(provider, "names in its leftover-word redirect the key "+entry.Key+
				", which neither the command's | limit nor the provider declares",
				"the refusal of a leftover word names the key in its fix, and the fix must name a key the line accepts",
				"name a | limit key of "+provider.Command+" or one of the provider's own keys")
		}
	}
	for _, name := range provider.Families {
		if _, registered := family.LookupFamily(name); registered {
			continue
		}
		if slices.ContainsFunc(declaredFamilies, func(declared rpc.FamilyDecl) bool { return declared.Name == name }) {
			continue
		}
		return providerKindRefusal(provider, "supports the family "+name+", which is neither registered nor declared by this message",
			"`| limit family` on a line selecting the provider accepts only a family the engine knows",
			"name a registered family, or declare "+name+" in the families member of the same message")
	}
	return nil
}

// providerRedirectKeys answers the keys a redirect entry of provider may name:
// the keys of its command's own `| limit` operation, then the provider's own.
func providerRedirectKeys(provider command.ProtocolProvider) []string {
	var keys []string
	for _, filter := range command.PipeFiltersForCommand(provider.Command) {
		if filter.Name == rpc.LimitOperation {
			keys = append(keys, filter.Keys...)
		}
	}
	for _, key := range provider.Keys {
		keys = append(keys, key.Key)
	}
	return keys
}

// providerHiddenCommandRefusal refuses a provider whose hidden command is not
// a command this message declares, and, for a plugin not compiled into ze,
// one whose node in the plugin's own modules is missing or is not hidden. A
// compiled-in plugin's modules are judged when ze is built, the split
// refuseUnservedCommandNodes states.
func providerHiddenCommandRefusal(name string, provider command.ProtocolProvider, input *rpc.DeclareRegistrationInput,
	site stage1Site,
) error {
	hidden := commandPathKey(provider.HiddenCommand)
	declared := slices.ContainsFunc(input.Commands, func(c rpc.CommandDecl) bool { return commandPathKey(c.Name) == hidden })
	if !declared {
		return providerKindRefusal(provider, "names the hidden command "+hidden+", which this message does not declare",
			"a line selecting the protocol is forwarded to the hidden command, and a plugin serves only the commands it declares",
			"declare "+hidden+" in the commands of the same Stage 1 message")
	}
	if site.compiledIn {
		// A compiled-in plugin's modules are judged when ze is built.
		return nil
	}
	schema, modules, err := commandModules(name, input.Schemas)
	if err != nil {
		return err
	}
	own := false
	if len(modules) > 0 {
		own = slices.ContainsFunc(yang.ModuleCommands(schema, modules), func(node yang.ModuleCommand) bool {
			return strings.ToLower(node.Path) == hidden
		})
	}
	if !own {
		return providerKindRefusal(provider, "names the hidden command "+hidden+", which no module of plugin "+
			quotedName(name)+" declares as a ze:command node",
			"the hidden command is the plugin's own command, declared in the module it brings",
			"declare the node "+hidden+" with ze:command and ze:hidden in the plugin's -cmd module")
	}
	if !command.HiddenAtPath(yang.BuildCommandTree(schema), strings.Fields(hidden)) {
		return providerKindRefusal(provider, "names the hidden command "+hidden+", whose node is not hidden",
			"the hidden command is plumbing a line selecting the protocol reaches, never a command an operator types or completes",
			"add ze:hidden true to the node "+hidden+" in the plugin's -cmd module")
	}
	return nil
}

// providerKindRefusal is the refusal of a converted provider, named as
// command.ValidateProtocolProvider names it.
func providerKindRefusal(provider command.ProtocolProvider, fault, why, fix string) error {
	var problem textbuf.Buffer
	problem.Str("the protocol provider ").Quoted(provider.Protocol).Str(" of ").Quoted(commandPathKey(provider.Command)).
		Str(" ").Str(fault)
	return opererr.New(problem.String(), why, fix)
}

// providerDeclRefusal is the refusal of a provider entry as it arrived, its
// names clamped, since they were read off a connection unjudged.
func providerDeclRefusal(decl *rpc.ProtocolProviderDecl, fault, why, fix string) error {
	var problem textbuf.Buffer
	problem.Str("the protocol provider ").Quoted(clampDeclared(decl.Protocol)).Str(" of ").
		Quoted(clampDeclared(decl.Command)).Str(" ").Str(fault)
	return opererr.New(problem.String(), why, fix)
}

// registerPluginProtocolProviders registers the providers the plugin named
// owner declares into the provider registry under its name, all or none
// (command.RegisterPluginProtocolProviders). validateProtocolProviderDecls has
// judged every entry; what needs the live registry is refused here.
//
// It runs under startupRegistrationMu right after registerPluginPipes, and
// every later failure of onRegistration takes the providers back with
// command.UnregisterPluginProtocolProviders, as releasePluginRegistrations and
// the stop hook do.
func registerPluginProtocolProviders(owner string, decls []rpc.ProtocolProviderDecl) error {
	if len(decls) == 0 {
		return nil
	}
	providers := make([]command.ProtocolProvider, 0, len(decls))
	for i := range decls {
		provider, err := protocolProviderFromDecl(&decls[i])
		if err != nil {
			return err
		}
		providers = append(providers, provider)
	}
	return command.RegisterPluginProtocolProviders(owner, providers)
}
