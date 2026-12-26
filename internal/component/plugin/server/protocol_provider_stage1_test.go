// Design: docs/architecture/plugin/plugin-system.md — One table of Stage 1 checks: the protocol-providers entry
// Related: stage1_checks.go — stage1Checks, JudgeDeclaration
// Related: startup.go — onRegistration, where a provider is registered under the plugin's name

package server

import (
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/yang"
	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/plugin/stage1"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// The external plugin, the command open to providers, the protocol and the
// provider's hidden command the cases below declare.
const (
	providerPlugin   = "acme-provider"
	providerCommand  = "show acme-table"
	providerProtocol = "acme-proto"
	providerRPC      = "show acme-provider rib"
)

// providerCommandsText is the -cmd module of providerPlugin: one command, the
// provider's hidden RPC, whose node carries ze:hidden and a summary.
const providerCommandsText = `module acme-provider-cmd {
    namespace "urn:acme:provider:cmd";
    prefix providercmd;
    import ze-extensions { prefix ze; }
    container show {
        config false;
        container acme-provider {
            config false;
            ze:help "Inspect the acme provider.";
            container rib {
                config false;
                ze:command "providercmd:show-rib";
                ze:help "Answer the acme protocol's routes.";
                ze:hidden true;
            }
        }
    }
}`

// providerModule is providerCommandsText as providerPlugin publishes it.
func providerModule() yang.ExternalModule {
	return yang.ExternalModule{Plugin: providerPlugin, Module: "acme-provider-cmd", Namespace: "urn:acme:provider:cmd", Text: providerCommandsText}
}

// providerRedirect is a redirect of the three entry shapes: a key and a kind,
// a key of the base command alone, and a kind alone naming no key.
func providerRedirect() []rpc.RedirectEntryDecl {
	return []rpc.RedirectEntryDecl{
		{Key: "peer-id", Kind: command.ValueKindUnsignedID, Why: "a number names a peer by its id"},
		{Key: "family", Why: "an address family is narrowed by | limit family"},
		{Kind: command.ValueKindIPAddress, Why: "an address is typed as the command's own selector"},
	}
}

// providerDeclaration is a Stage 1 declaration of providerPlugin that every
// check accepts: its hidden RPC is a command of the message and a hidden node
// of its module, and it declares one provider of providerProtocol on
// providerCommand with a key, a view, a family and a redirect.
func providerDeclaration() *rpc.DeclareRegistrationInput {
	module := providerModule()
	return &rpc.DeclareRegistrationInput{
		ProtocolVersion: rpc.ProtocolVersion,
		Schemas:         []rpc.SchemaDecl{{Module: module.Module, Namespace: module.Namespace, YANGText: module.Text}},
		Commands:        []rpc.CommandDecl{{Name: providerRPC}},
		ProtocolProviders: []rpc.ProtocolProviderDecl{{
			Command:       providerCommand,
			Protocol:      providerProtocol,
			HiddenCommand: providerRPC,
			Keys:          []rpc.KeyValueDecl{{Key: "peer-id", Kind: command.ValueKindUnsignedID}},
			Views:         []rpc.ProviderViewDecl{{Name: "received", Description: "Routes as received.", Argument: "none"}},
			Families:      []string{"ipv4/unicast"},
			Redirect:      providerRedirect(),
		}},
	}
}

// openProviderCommand registers the engine protocol providerProtocol, opens
// providerCommand to providers with its own `| limit protocol` and `family`
// keys, and publishes providerPlugin's module and the extra modules, restoring
// each registry when the test ends.
func openProviderCommand(t *testing.T, extra ...yang.ExternalModule) {
	t.Helper()
	t.Cleanup(redistevents.PreserveForTest())
	redistevents.RegisterProtocol(providerProtocol)
	t.Cleanup(command.EmptyProtocolProvidersForTest())
	t.Cleanup(command.EmptyPipeFiltersForTest())
	command.RegisterPipeFilters([]string{providerCommand}, command.PipeFilter{
		Name: "limit", Argument: command.ArgText,
		Keys:     []string{"protocol", "family"},
		KeyKinds: map[string]string{"protocol": command.ValueKindName, "family": command.ValueKindName},
	}, command.PipeFilter{Name: baseView, Argument: command.ArgNone})
	command.RegisterProviderCommand(providerCommand)
	t.Cleanup(config.ResetDeclaredSchemasForTest())
	t.Cleanup(yang.ResetPublishedModulesForTest())
	require.NoError(t, config.PublishExternalModules(append([]yang.ExternalModule{providerModule()}, extra...)))
}

// TestStage1ProtocolProviderDeclared: an external plugin's well-formed
// provider, its redirect included, passes the protocol-providers entry of the
// Stage 1 table for a program nobody started, and the daemon registers it in
// the provider registry under the plugin's name, every member and every
// redirect entry in its declared order.
//
// VALIDATES: spec-show-rib-2-plugin-declaration AC-1 (the provider side).
// PREVENTS: a Stage 1 provider the daemon ignores, one the checker and the
// daemon judge differently, a redirect entry dropped or reordered between the
// wire and the registry, or a provider owned by nobody, so never released.
func TestStage1ProtocolProviderDeclared(t *testing.T) {
	openProviderCommand(t)

	t.Run("the checker accepts it", func(t *testing.T) {
		verdict := verdictNamed(t, stage1.JudgeDeclaration(providerPlugin, providerDeclaration()), "protocol-providers")
		require.NoError(t, verdict.Err)
	})

	t.Run("the daemon registers it under the plugin's name", func(t *testing.T) {
		s, _ := newLifecycleStartupServer(t)
		sink := &engineStartupSink{s: s, proc: process.NewProcess(externalBlock(providerPlugin))}
		t.Cleanup(func() { command.UnregisterPluginProtocolProviders(providerPlugin) })
		require.NoError(t, sink.onRegistration(providerDeclaration()))

		held, found := command.ProtocolProviderFor(providerCommand, providerProtocol)
		require.True(t, found, "the daemon accepted the declaration but registered no provider")
		assert.Equal(t, command.ProtocolProvider{
			Command:       providerCommand,
			Protocol:      providerProtocol,
			HiddenCommand: providerRPC,
			Keys:          []command.ProviderKey{{Key: "peer-id", Kind: command.ValueKindUnsignedID}},
			Views:         []command.PipeFilter{{Name: "received", Description: "Routes as received.", Argument: command.ArgNone}},
			Families:      []string{"ipv4/unicast"},
			Redirect: []command.RedirectEntry{
				{Key: "peer-id", Kind: command.ValueKindUnsignedID, Why: "a number names a peer by its id"},
				{Key: "family", Why: "an address family is narrowed by | limit family"},
				{Kind: command.ValueKindIPAddress, Why: "an address is typed as the command's own selector"},
			},
		}, held)

		command.UnregisterPluginProtocolProviders(providerPlugin)
		_, found = command.ProtocolProviderFor(providerCommand, providerProtocol)
		assert.False(t, found, "the provider is not held under the plugin's name")
	})
}

// The second external plugin of the refusal cases: its module declares the
// provider's command as a ze:command node that is not hidden.
const (
	visiblePlugin = "acme-visible"
	visibleRPC    = "show acme-visible rib"
)

// visibleModule is the -cmd module of visiblePlugin, with no ze:hidden.
func visibleModule() yang.ExternalModule {
	return yang.ExternalModule{Plugin: visiblePlugin, Module: "acme-visible-cmd", Namespace: "urn:acme:visible:cmd", Text: `module acme-visible-cmd {
    namespace "urn:acme:visible:cmd";
    prefix visiblecmd;
    import ze-extensions { prefix ze; }
    container show {
        config false;
        container acme-visible {
            config false;
            ze:help "Inspect the visible provider.";
            container rib {
                config false;
                ze:command "visiblecmd:show-rib";
                ze:help "Answer the visible protocol's routes.";
            }
        }
    }
}`}
}

// baseView is a view providerCommand declares as its own.
const baseView = "received-raw"

// internalProviderDeclaration is providerDeclaration as a plugin compiled into
// ze sends it: no module, since a compiled-in plugin's modules are judged when
// ze is built and its declaration carries none of another plugin's.
func internalProviderDeclaration() *rpc.DeclareRegistrationInput {
	declaration := providerDeclaration()
	declaration.Schemas = nil
	return declaration
}

// providerWith answers providerDeclaration with its one provider changed by
// change.
func providerWith(change func(*rpc.ProtocolProviderDecl)) *rpc.DeclareRegistrationInput {
	declaration := providerDeclaration()
	change(&declaration.ProtocolProviders[0])
	return declaration
}

// numbered answers count names made of prefix and a number, each a
// lowercase token.
func numbered(prefix string, count int) []string {
	names := make([]string, 0, count)
	for i := range count {
		names = append(names, prefix+strconv.Itoa(i+1))
	}
	return names
}

// TestStage1ProtocolProviderRefusals: each fault of a Stage 1 provider
// declaration is refused with a problem, a why and a fix by the check D-8
// assigns it, the isolated ones alike by JudgeDeclaration and by the daemon;
// what needs the live registry is refused when the daemon registers, the first
// owner keeps its slot, and nothing the refused plugin declared stays
// registered.
//
// VALIDATES: spec-show-rib-2-plugin-declaration AC-2 (the provider side).
// PREVENTS: an unbounded or untyped provider field stored from a connection, a
// protocol name a plugin invents, a hidden RPC an operator can type or that
// the plugin does not serve, a second claim of one slot, or a refused
// plugin's pipes and providers left behind.
func TestStage1ProtocolProviderRefusals(t *testing.T) {
	openProviderCommand(t, visibleModule())

	isolated := map[string]struct {
		plugin      string
		declaration *rpc.DeclareRegistrationInput
		want        string
	}{
		"an empty protocol":  {providerPlugin, providerWith(func(p *rpc.ProtocolProviderDecl) { p.Protocol = "" }), "not a lowercase token of 1 to 64 bytes"},
		"a 65-byte protocol": {providerPlugin, providerWith(func(p *rpc.ProtocolProviderDecl) { p.Protocol = strings.Repeat("a", 65) }), "not a lowercase token of 1 to 64 bytes"},
		"a key not a token":  {providerPlugin, providerWith(func(p *rpc.ProtocolProviderDecl) { p.Keys[0].Key = "Peer" }), "which is not a lowercase token"},
		"a kind not a token": {providerPlugin, providerWith(func(p *rpc.ProtocolProviderDecl) { p.Keys[0].Kind = "Bad Kind" }), "which is not a lowercase token"},
		"a key named twice":  {providerPlugin, providerWith(func(p *rpc.ProtocolProviderDecl) { p.Keys = append(p.Keys, p.Keys[0]) }), "twice"},
		"a view named twice": {providerPlugin, providerWith(func(p *rpc.ProtocolProviderDecl) { p.Views = append(p.Views, p.Views[0]) }), "twice"},
		"a redirect entry with neither key nor kind": {providerPlugin, providerWith(func(p *rpc.ProtocolProviderDecl) {
			p.Redirect = append(p.Redirect, rpc.RedirectEntryDecl{Why: "nothing"})
		}), "names neither a key nor a kind"},
		"17 providers": {providerPlugin, func() *rpc.DeclareRegistrationInput {
			declaration := providerDeclaration()
			for range rpc.ProtocolProvidersMax {
				declaration.ProtocolProviders = append(declaration.ProtocolProviders, declaration.ProtocolProviders[0])
			}
			return declaration
		}(), "17 protocol providers, above the bound of 16"},
		"17 keys": {providerPlugin, providerWith(func(p *rpc.ProtocolProviderDecl) {
			p.Keys = nil
			for _, key := range numbered("k", rpc.ProviderKeysMax+1) {
				p.Keys = append(p.Keys, rpc.KeyValueDecl{Key: key, Kind: command.ValueKindUnsignedID})
			}
			p.Redirect = nil
		}), "17 | limit keys, above the bound of 16"},
		"33 views": {providerPlugin, providerWith(func(p *rpc.ProtocolProviderDecl) {
			p.Views = nil
			for _, view := range numbered("v", rpc.ProviderViewsMax+1) {
				p.Views = append(p.Views, rpc.ProviderViewDecl{Name: view, Argument: "none"})
			}
		}), "33 views, above the bound of 32"},
		"17 families": {providerPlugin, providerWith(func(p *rpc.ProtocolProviderDecl) {
			p.Families = numbered("f", rpc.ProviderFamiliesMax+1)
		}), "17 supported families, above the bound of 16"},
		"17 redirect entries": {providerPlugin, providerWith(func(p *rpc.ProtocolProviderDecl) {
			p.Redirect = nil
			for range rpc.RedirectEntriesMax + 1 {
				p.Redirect = append(p.Redirect, rpc.RedirectEntryDecl{Kind: command.ValueKindIPAddress, Why: "an address"})
			}
		}), "above the bound of 16"},
		"an empty why": {providerPlugin, providerWith(func(p *rpc.ProtocolProviderDecl) { p.Redirect[0].Why = "" }), "gives no why"},
		"a 513-byte why": {providerPlugin, providerWith(func(p *rpc.ProtocolProviderDecl) {
			p.Redirect[0].Why = strings.Repeat("w", rpc.RedirectWhyLenMax+1)
		}), "above the bound of 512"},
		"a why holding a control character": {providerPlugin, providerWith(func(p *rpc.ProtocolProviderDecl) {
			p.Redirect[0].Why = "two\nlines"
		}), "control character"},
		"a 257-byte view description": {providerPlugin, providerWith(func(p *rpc.ProtocolProviderDecl) {
			p.Views[0].Description = strings.Repeat("d", stage1.MaxSummaryLen+1)
		}), "a one-line description of at most 256 bytes"},
		"a view argument outside the vocabulary": {providerPlugin, providerWith(func(p *rpc.ProtocolProviderDecl) {
			p.Views[0].Argument = "bogus"
		}), "one of the arguments none, optional, text, count, fields or path"},
		"a protocol the engine did not register": {providerPlugin, providerWith(func(p *rpc.ProtocolProviderDecl) {
			p.Protocol = "acme-unregistered"
		}), "names a protocol the engine did not register"},
		"a key kind no package registers": {providerPlugin, providerWith(func(p *rpc.ProtocolProviderDecl) {
			p.Keys[0].Kind = "no-such-kind"
		}), "which no package in this build registers"},
		"a redirect kind no package registers": {providerPlugin, providerWith(func(p *rpc.ProtocolProviderDecl) {
			p.Redirect[0].Kind = "no-such-kind"
		}), "which no package in this build registers"},
		"a redirect key nobody declares": {providerPlugin, providerWith(func(p *rpc.ProtocolProviderDecl) {
			p.Redirect[1].Key = "nowhere"
		}), "neither the command's | limit nor the provider declares"},
		"a family neither registered nor declared": {providerPlugin, providerWith(func(p *rpc.ProtocolProviderDecl) {
			p.Families = []string{"acme/nowhere"}
		}), "neither registered nor declared by this message"},
		"a hidden command the message does not declare": {providerPlugin, providerWith(func(p *rpc.ProtocolProviderDecl) {
			p.HiddenCommand = "show acme-provider other"
		}), "which this message does not declare"},
		"a hidden command whose node is not hidden": {visiblePlugin, func() *rpc.DeclareRegistrationInput {
			declaration := providerWith(func(p *rpc.ProtocolProviderDecl) { p.HiddenCommand = visibleRPC })
			module := visibleModule()
			declaration.Schemas = []rpc.SchemaDecl{{Module: module.Module, Namespace: module.Namespace, YANGText: module.Text}}
			declaration.Commands = []rpc.CommandDecl{{Name: visibleRPC}}
			return declaration
		}(), "whose node is not hidden"},
	}
	for name, tc := range isolated {
		t.Run(name, func(t *testing.T) {
			verdict := verdictNamed(t, stage1.JudgeDeclaration(tc.plugin, tc.declaration), "protocol-providers")
			require.Error(t, verdict.Err)
			assert.Contains(t, verdict.Err.Error(), tc.want)
			assert.Contains(t, verdict.Err.Error(), "fix:", "the refusal names no fix")
		})
	}

	t.Run("a family the same message declares is accepted", func(t *testing.T) {
		declaration := providerWith(func(p *rpc.ProtocolProviderDecl) { p.Families = []string{"acme/declared"} })
		declaration.Families = []rpc.FamilyDecl{{Name: "acme/declared", Mode: "both", AFI: 1, SAFI: 241}}
		require.NoError(t, verdictNamed(t, stage1.JudgeDeclaration(providerPlugin, declaration), "protocol-providers").Err)
	})

	t.Run("the daemon refuses an isolated fault before storing anything", func(t *testing.T) {
		s, _ := newLifecycleStartupServer(t)
		sink := &engineStartupSink{s: s, proc: process.NewProcess(externalBlock(providerPlugin))}
		declaration := providerWith(func(p *rpc.ProtocolProviderDecl) { p.Protocol = "acme-unregistered" })
		err := sink.onRegistration(declaration)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "invalid protocol provider: "+providerPlugin)
		_, found := command.ProtocolProviderFor(providerCommand, "acme-unregistered")
		assert.False(t, found)
	})

	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })
	redistevents.RegisterProtocol("acme-second")

	live := map[string]struct {
		change func(*rpc.ProtocolProviderDecl)
		want   string
	}{
		"a second provider of one command and protocol": {func(*rpc.ProtocolProviderDecl) {}, "is registered a second time"},
		"a command not open to providers": {func(p *rpc.ProtocolProviderDecl) {
			p.Command = "show acme-closed"
			p.Redirect = p.Redirect[:1]
		}, "names a command not open to protocol providers"},
		"a key the command declares as its own": {func(p *rpc.ProtocolProviderDecl) {
			p.Keys = append(p.Keys, rpc.KeyValueDecl{Key: "family", Kind: command.ValueKindName})
		}, "which the command declares as its own"},
		"a view the command declares as its own": {func(p *rpc.ProtocolProviderDecl) {
			p.Views = append(p.Views, rpc.ProviderViewDecl{Name: baseView, Argument: "none"})
		}, "which the command declares as its own"},
	}
	first := command.ProtocolProvider{Command: providerCommand, Protocol: providerProtocol, HiddenCommand: "show first-owner rib"}
	require.NoError(t, command.RegisterPluginProtocolProviders("first-owner", []command.ProtocolProvider{first}))
	t.Cleanup(func() { command.UnregisterPluginProtocolProviders("first-owner") })
	for name, tc := range live {
		t.Run("the daemon refuses "+name, func(t *testing.T) {
			const owner = "acme-live-refused"
			t.Cleanup(func() { command.UnregisterPluginProtocolProviders(owner) })
			t.Cleanup(func() { command.UnregisterPluginPipeFilters(owner) })
			s, _ := newLifecycleStartupServer(t)
			sink := &engineStartupSink{s: s, proc: process.NewProcess(plugin.PluginConfig{Name: owner, Internal: true})}
			declaration := internalProviderDeclaration()
			tc.change(&declaration.ProtocolProviders[0])
			if name != "a second provider of one command and protocol" {
				declaration.ProtocolProviders[0].Protocol = "acme-second"
			}
			declaration.Pipes = []rpc.PipeDecl{{Command: providerRPC, Name: "top", Argument: "count"}}
			err := sink.onRegistration(declaration)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
			assert.Contains(t, err.Error(), "fix:", "the refusal names no fix")

			held, found := command.ProtocolProviderFor(providerCommand, providerProtocol)
			require.True(t, found, "the first owner lost its slot")
			assert.Equal(t, "show first-owner rib", held.HiddenCommand, "the first owner lost its slot")
			_, found = command.ProtocolProviderFor(declaration.ProtocolProviders[0].Command, "acme-second")
			assert.False(t, found, "a refused plugin left a provider registered")
			assert.Nil(t, command.PipeFiltersForCommand(providerRPC), "a refused plugin left its pipe operation registered")
		})
	}
}

// TestProtocolProviderReleasedWithPlugin: a plugin's providers leave the
// registry on every path a plugin leaves by: a Stage 1 that fails after the
// provider write (the unwinding arms of onRegistration), and
// releasePluginRegistrations, which a failed later stage, a removal from the
// config (startup_removal.go), a restart (reload_tx.go) and an ended
// generation retired with no successor all run; and the daemon's stop hook. A
// restarted plugin's Stage 1 declaration registers them again.
//
// VALIDATES: spec-show-rib-2-plugin-declaration AC-3.
// PREVENTS: a provider outliving its plugin, so a line selecting its protocol
// is forwarded to a command nobody serves, and the plugin is refused its own
// slot when it starts again.
func TestProtocolProviderReleasedWithPlugin(t *testing.T) {
	openProviderCommand(t)
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })
	const owner = "acme-released"
	t.Cleanup(func() { command.UnregisterPluginProtocolProviders(owner) })
	internalProc := func() *process.Process {
		return process.NewProcess(plugin.PluginConfig{Name: owner, Internal: true})
	}
	held := func() bool {
		_, found := command.ProtocolProviderFor(providerCommand, providerProtocol)
		return found
	}

	t.Run("a Stage 1 failing after the provider write", func(t *testing.T) {
		s, _ := newLifecycleStartupServer(t)
		declaration := internalProviderDeclaration()
		// The conflict: the AFI number is IPv4's and the name is not.
		declaration.Families = []rpc.FamilyDecl{
			{Name: "not-ipv4/providers", Mode: "both", AFI: uint16(family.AFIIPv4), SAFI: 205},
		}
		err := (&engineStartupSink{s: s, proc: internalProc()}).onRegistration(declaration)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "family")
		assert.False(t, held(), "a Stage 1 that failed left its provider behind")
	})

	t.Run("released when the plugin leaves, and declared again when it starts again", func(t *testing.T) {
		s, _ := newLifecycleStartupServer(t)
		proc := internalProc()
		require.NoError(t, (&engineStartupSink{s: s, proc: proc}).onRegistration(internalProviderDeclaration()))
		require.True(t, held())

		s.releasePluginRegistrations(proc)
		assert.False(t, held(), "the provider outlived its plugin")

		restarted, _ := newLifecycleStartupServer(t)
		require.NoError(t, (&engineStartupSink{s: restarted, proc: internalProc()}).onRegistration(internalProviderDeclaration()),
			"the restarted plugin declares its provider again")
		assert.True(t, held())
		restarted.Stop()
		assert.False(t, held(), "the provider outlived the daemon's stop")
	})
}

// commandRedirectDeclaration is a Stage 1 command with two default-selector
// choices and a leftover-redirect of a keyed entry and a kind-only entry.
func commandRedirectDeclaration() ([]rpc.CommandDecl, []rpc.PipeDecl) {
	commands, pipes := choicesDeclaration("")
	commands[0].LeftoverRedirect = []rpc.RedirectEntryDecl{
		{Key: "id", Why: "a number names a widget by its id"},
		{Kind: command.ValueKindIPAddress, Why: "an address is typed as the command's own selector"},
	}
	return commands, pipes
}

// TestStage1CommandLeftoverRedirect: a command's leftover-redirect beside its
// default-selector choices passes the command-declarations entry and is
// recorded under the plugin's name, every entry in its declared order, where
// the leftover-word refusal reads it; it leaves with the plugin; and each of
// its faults is refused by the command-declarations entry.
//
// VALIDATES: spec-show-rib-2-plugin-declaration AC-1 and AC-2 (the command
// redirect).
// PREVENTS: an external owner's leftover word refused with no owner-declared
// fix, or an unbounded, malformed or untyped redirect stored from a
// connection.
func TestStage1CommandLeftoverRedirect(t *testing.T) {
	const path = "show widget"

	t.Run("recorded under the plugin's name and released with it", func(t *testing.T) {
		snap := registry.Snapshot()
		registry.Reset()
		t.Cleanup(func() { registry.Restore(snap) })
		const owner = "acme-widget"
		t.Cleanup(func() { command.UnregisterPluginCommandDeclarations(owner) })
		t.Cleanup(func() { command.UnregisterPluginPipeFilters(owner) })
		commands, pipes := commandRedirectDeclaration()
		s, _ := newLifecycleStartupServer(t)
		proc := process.NewProcess(plugin.PluginConfig{Name: owner, Internal: true})
		require.NoError(t, (&engineStartupSink{s: s, proc: proc}).onRegistration(&rpc.DeclareRegistrationInput{
			ProtocolVersion: rpc.ProtocolVersion, Commands: commands, Pipes: pipes,
		}))

		entries, found := command.LeftoverRedirectForCommand(path)
		require.True(t, found, "the daemon accepted the redirect but recorded none")
		assert.Equal(t, []command.RedirectEntry{
			{Key: "id", Why: "a number names a widget by its id"},
			{Kind: command.ValueKindIPAddress, Why: "an address is typed as the command's own selector"},
		}, entries)

		s.releasePluginRegistrations(proc)
		_, found = command.LeftoverRedirectForCommand(path)
		assert.False(t, found, "the redirect outlived its plugin")
	})

	faults := map[string]struct {
		change func(*rpc.CommandDecl)
		want   string
	}{
		"17 entries": {func(c *rpc.CommandDecl) {
			c.LeftoverRedirect = nil
			for range rpc.RedirectEntriesMax + 1 {
				c.LeftoverRedirect = append(c.LeftoverRedirect, rpc.RedirectEntryDecl{Kind: command.ValueKindIPAddress, Why: "an address"})
			}
		}, "above the bound of 16"},
		"an empty why":                                 {func(c *rpc.CommandDecl) { c.LeftoverRedirect[0].Why = "" }, "gives no why"},
		"a 513-byte why":                               {func(c *rpc.CommandDecl) { c.LeftoverRedirect[0].Why = strings.Repeat("w", 513) }, "above the bound of 512"},
		"a why holding a control character":            {func(c *rpc.CommandDecl) { c.LeftoverRedirect[0].Why = "a\x07bell" }, "control character"},
		"a key the command's | limit does not declare": {func(c *rpc.CommandDecl) { c.LeftoverRedirect[0].Key = "nowhere" }, "does not declare"},
		"an entry with neither key nor kind": {func(c *rpc.CommandDecl) {
			c.LeftoverRedirect = append(c.LeftoverRedirect, rpc.RedirectEntryDecl{Why: "nothing"})
		}, "names neither a key nor a kind"},
		"a kind not a lowercase token": {func(c *rpc.CommandDecl) { c.LeftoverRedirect[1].Kind = "Bad Kind" }, "which is not a lowercase token"},
		"a kind no package registers":  {func(c *rpc.CommandDecl) { c.LeftoverRedirect[1].Kind = "no-such-kind" }, "which no package in this build registers"},
	}
	for name, tc := range faults {
		t.Run(name, func(t *testing.T) {
			commands, pipes := commandRedirectDeclaration()
			tc.change(&commands[0])
			err := stage1.ValidateCommandDeclarations(commands, pipes)
			require.Error(t, err)
			assert.Contains(t, err.Error(), `command "`+path+`" leftover-redirect`)
			assert.Contains(t, err.Error(), tc.want)

			verdict := verdictNamed(t, stage1.JudgeDeclaration("acme-widget", &rpc.DeclareRegistrationInput{
				ProtocolVersion: rpc.ProtocolVersion, Commands: commands, Pipes: pipes,
			}), "command-declarations")
			require.Error(t, verdict.Err, "the checker accepts what the daemon refuses")
		})
	}
}
