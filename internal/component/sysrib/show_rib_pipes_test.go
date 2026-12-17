// Detail: show_rib_pipes.go -- show rib's keys, views and default selector
// Detail: register.go -- show rib opened to protocol providers

package sysrib

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/ribrows"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// registerSysRIBDeclarations restates what the system RIB declares at Stage 1
// (commandDecls, pipeDecls) as plugin startup records it, after the same
// validation Stage 1 runs, and takes it back when the test ends. init()
// recorded the same declarations already (RegisterDeclaredPipes,
// RegisterDeclaredCommandDeclarations), so each test that calls it also
// proves the Stage 1 restatement is accepted as no duplicate, and that taking
// it back leaves init()'s declarations for the next test.
func registerSysRIBDeclarations(t *testing.T) {
	t.Helper()
	commands := commandDecls()
	pipes := pipeDecls()
	if err := rpc.ValidateCommandDeclarations(commands, pipes); err != nil {
		t.Fatalf("Stage 1 refuses the system RIB's declarations: %v", err)
	}
	const owner = "sysrib-declarations-test"
	t.Cleanup(func() { command.UnregisterPluginCommandDeclarations(owner) })
	t.Cleanup(func() { command.UnregisterPluginPipeFilters(owner) })
	if err := command.RegisterPluginCommandDeclarations(owner, command.PluginCommandDeclarationsFromDecls(commands)); err != nil {
		t.Fatalf("record the command declarations: %v", err)
	}
	names := make([]string, 0, len(commands))
	for i := range commands {
		names = append(names, commands[i].Name)
	}
	filters := make([]command.PluginPipeFilter, 0, len(pipes))
	for _, p := range pipes {
		argument, known := command.PipeArgKindNamed(p.Argument)
		if !known {
			t.Fatalf("pipe %s of %s states argument %q, outside the vocabulary", p.Name, p.Command, p.Argument)
		}
		kinds := make(map[string]string, len(p.KeyValues))
		for _, kv := range p.KeyValues {
			kinds[kv.Key] = kv.Kind
		}
		filters = append(filters, command.PluginPipeFilter{Command: p.Command, Filter: command.PipeFilter{
			Name: p.Name, Description: p.Description, Argument: argument, Keys: p.Keys, KeyKinds: kinds,
			ReplacesAnswer: p.ReplacesAnswer,
		}})
	}
	if err := command.RegisterPluginPipeFilters(owner, names, filters); err != nil {
		t.Fatalf("record the pipe declarations: %v", err)
	}
}

// selectorTestProtocol is a protocol this test registers, so the protocol
// choice of show rib's selector has a name to accept in a binary that links
// no protocol plugin. The redistribution registry has no unregister; the
// name is unique to this test.
const selectorTestProtocol = "show-rib-selector-test"

// TestShowRibDefaultSelectorRegistered proves the one word typed after
// show rib is rewritten by the first choice, in order, whose kind accepts it:
// an address to `| limit longest-match`, a prefix to `| limit exact`, the
// start of a prefix to `| limit prefix`, a registered protocol to
// `| limit protocol`; and that a word no choice accepts (`fe80`, `dead`: no
// colon, no registered protocol) is refused, its fix the explicit address
// form, never the word.
//
// VALIDATES: spec-show-rib-3-sysrib AC-3, the selector half: the four choices
// in order, declared once in commandDecls for init() and Stage 1 alike.
// PREVENTS: a protocol name read as prefix text, an IPv6 start without its
// colon read as a protocol, or a list of protocol names in the system RIB.
func TestShowRibDefaultSelectorRegistered(t *testing.T) {
	redistevents.RegisterProtocol(selectorTestProtocol, redistevents.NoDrain("test fixture"))
	registerSysRIBDeclarations(t)

	selector, declared := command.DefaultSelectorForCommand(cmdShowRIB)
	require.True(t, declared, "show rib declares a default selector")
	assert.Equal(t, []string{ribrows.KeyLongestMatch, ribrows.KeyExact, ribrows.KeyPrefix, ribrows.KeyProtocol}, selector.Keys())

	for input, want := range map[string]string{
		"show rib 10.1.1.1":                "show rib | limit longest-match 10.1.1.1",
		"show rib 2001:db8::1":             "show rib | limit longest-match 2001:db8::1",
		"show rib 10.0.0.0/24":             "show rib | limit exact 10.0.0.0/24",
		"show rib 10.0.":                   "show rib | limit prefix 10.0.",
		"show rib 2001:db8:":               "show rib | limit prefix 2001:db8:",
		"show rib 10.0":                    "show rib | limit prefix 10.0",
		"show rib 10":                      "show rib | limit prefix 10",
		"show rib 10.0.0.0/2":              "show rib | limit prefix 10.0.0.0/2",
		"show rib FE80:":                   "show rib | limit prefix fe80:",
		"show rib 2001:db8::/32":           "show rib | limit exact 2001:db8::/32",
		"show rib " + selectorTestProtocol: "show rib | limit protocol " + selectorTestProtocol,
		"show rib | limit protocol " + selectorTestProtocol: "show rib | limit protocol " + selectorTestProtocol,
	} {
		got, err := command.CanonicalLine(input)
		if !assert.NoError(t, err, "%q", input) {
			continue
		}
		assert.Equal(t, want, got, "%q", input)
	}
	for _, word := range []string{"fe80", "dead", "no-such-protocol"} {
		input := "show rib " + word
		_, err := command.CanonicalLine(input)
		refusal, refused := errors.AsType[*opererr.Error](err)
		if !assert.True(t, refused, "%q: want an operator refusal, got %v", input, err) {
			continue
		}
		assert.True(t, strings.HasPrefix(refusal.Fix(), "show rib | limit longest-match "),
			"%q: the fix is the address form: %s", input, refusal.Fix())
		assert.NotContains(t, refusal.Fix(), word, "%q: a word no choice took is not copied into the fix", input)
	}
}

// TestShowRibChildWinsItsWord proves the word of a registered child command
// of show rib is that child, never the value of show rib's default selector:
// `show rib rpf` reads as the child command, unchanged.
//
// VALIDATES: the child-first order of the 2026-12-09 rows of
// docs/architecture/api/commands.md on show rib, which `show bgp rib rpf`
// held before spec-show-rib-4-bgp-commands deleted it.
// PREVENTS: show rib's selector shadowing its child command, rewriting
// `show rib rpf` into a `| limit` stage.
func TestShowRibChildWinsItsWord(t *testing.T) {
	registerSysRIBDeclarations(t)
	require.NoError(t, command.RegisterCommandPath(cmdShowRIB))
	require.NoError(t, command.RegisterCommandPath(cmdShowRIBRPF))

	canonical, err := command.CanonicalLine(cmdShowRIBRPF)
	require.NoError(t, err)
	assert.Equal(t, "show rib rpf", canonical)
}

// TestShowRibFamilyKeyCanonical proves show rib's `| limit family` key is
// judged by the address-family kind: a registered family is accepted and
// answered lowered, and a short form is refused with the canonical family in
// its fix, never expanded.
//
// VALIDATES: spec-show-rib-3-sysrib AC-5 (umbrella D-4), and AC-16: the
// refusal names an address family.
// PREVENTS: `show rib | limit family ipv4` answering no rows, read as
// ipv4/unicast, or refused as an unknown BGP family.
func TestShowRibFamilyKeyCanonical(t *testing.T) {
	registerSysRIBDeclarations(t)
	for input, want := range map[string]string{
		"show rib | limit family ipv4/unicast": "show rib | limit family ipv4/unicast",
		"show rib | limit family IPv6/Unicast": "show rib | limit family ipv6/unicast",
	} {
		got, err := command.CanonicalLine(input)
		if !assert.NoError(t, err, "%q", input) {
			continue
		}
		assert.Equal(t, want, got, "%q", input)
	}
	input := "show rib | limit family ipv4"
	_, err := command.CanonicalLine(input)
	refusal, refused := errors.AsType[*opererr.Error](err)
	require.True(t, refused, "%q: want an operator refusal, got %v", input, err)
	// show rib is no BGP command, so the refusal names an address family,
	// never a BGP one (AC-16).
	assert.Equal(t, "unknown address family ipv4", refusal.Problem())
	assert.Equal(t, "show rib | limit family ipv4/unicast", refusal.Fix())
	assert.NotEmpty(t, refusal.Why(), "the refusal says why")
}

// TestShowRibOpenToProviders proves the system RIB opens show rib to protocol
// providers, so a provider a plugin declares on it is accepted, and that the
// base set a provider joins is show rib's own: a provider key or view named
// like one of show rib's is refused.
//
// VALIDATES: spec-show-rib-3-sysrib AC-12.
// PREVENTS: show rib closed to providers (every `show rib <p>` provider
// refused at Stage 1), or a provider redeclaring a shared key with another
// kind.
func TestShowRibOpenToProviders(t *testing.T) {
	require.True(t, command.IsProviderCommand(cmdShowRIB), "the system RIB opens show rib to providers")
	require.True(t, slices.Contains(command.ProviderCommands(), cmdShowRIB))
	registerSysRIBDeclarations(t)

	const owner = "show-rib-provider-test"
	t.Cleanup(func() { command.UnregisterPluginProtocolProviders(owner) })
	provider := command.ProtocolProvider{
		Command: cmdShowRIB, Protocol: "show-rib-provider-test", HiddenCommand: "show rib-provider-test",
		Keys:  []command.ProviderKey{{Key: "area", Kind: command.ValueKindName}},
		Views: []command.PipeFilter{{Name: "database", Description: "Show the provider's database"}},
	}
	require.NoError(t, command.RegisterPluginProtocolProviders(owner, []command.ProtocolProvider{provider}))
	registered, found := command.ProtocolProviderFor(cmdShowRIB, provider.Protocol)
	require.True(t, found)
	assert.Equal(t, provider.HiddenCommand, registered.HiddenCommand)

	clashKey := provider
	clashKey.Protocol = "show-rib-provider-key-clash"
	clashKey.Keys = []command.ProviderKey{{Key: ribrows.KeyFamily, Kind: valueKindAddressFamily}}
	clashKey.Views = nil
	assert.Error(t, command.RegisterPluginProtocolProviders(owner+"-key", []command.ProtocolProvider{clashKey}),
		"a provider may not declare show rib's own | limit family key again")

	clashView := provider
	clashView.Protocol = "show-rib-provider-view-clash"
	clashView.Keys = nil
	clashView.Views = []command.PipeFilter{{Name: ribrows.ViewBest, Description: "Show the provider's best"}}
	assert.Error(t, command.RegisterPluginProtocolProviders(owner+"-view", []command.ProtocolProvider{clashView}),
		"a provider may not declare show rib's own | best view again")
}

// VALIDATES: every `| limit` key show rib declares has the example its own
// value kind gives (command.KindExample), a value that kind accepts wherever
// the kind holds a value in this build, and a key show rib does not declare
// has none, so the shared query's fix falls back to a key show rib takes.
// PREVENTS: a refusal's fix that names a key with a value its kind refuses,
// or an example kept beside the kind that drifts from it.
func TestShowRIBKeyExamplesFromKinds(t *testing.T) {
	for _, decl := range showRIBKeyValues() {
		example, declared := showRIBKeyExample(decl.Key)
		require.True(t, declared, "| limit %s has no example", decl.Key)
		kind, registered := command.LookupValueKind(decl.Kind)
		require.True(t, registered, "| limit %s names the unregistered kind %s", decl.Key, decl.Kind)
		assert.Equal(t, command.KindExample(kind), example, "| limit %s example", decl.Key)
		if kind.Enumerate != nil {
			if len(kind.Enumerate()) == 0 {
				// The kind holds no value in this test binary, so no example
				// can be accepted; the declared one shows the form.
				continue
			}
		}
		_, verdict, reason := kind.Check(example)
		assert.Equal(t, command.ValueAccepted, verdict, "| limit %s example %q refused: %s", decl.Key, example, reason)
	}
	_, declared := showRIBKeyExample("peer")
	assert.False(t, declared, "show rib declares no | limit peer, so it has no example")
}
