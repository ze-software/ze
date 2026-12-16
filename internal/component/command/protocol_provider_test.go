package command

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/opererr"
)

// testProviderCommand is the test command a test opens to providers.
const testProviderCommand = "show rib"

// testChildOwner records the test command's child commands, so the test
// withdraws them by owner when it ends.
const testChildOwner = "test-provider-children"

// setUpProviderCommand empties the registries a provider reads and writes,
// opens `show rib` to providers with its own `| limit` keys (protocol, family,
// longest-match) and its view `best`, and records its child command
// `show rib rpf`. Everything it wrote is taken back when the test ends.
func setUpProviderCommand(t *testing.T) {
	t.Helper()
	t.Cleanup(EmptyProtocolProvidersForTest())
	t.Cleanup(EmptyPipeFiltersForTest())
	t.Cleanup(leftoverRedirectRegistry.emptyForTest())
	t.Cleanup(defaultSelectorRegistry.emptyForTest())
	RegisterPipeFilters([]string{testProviderCommand},
		PipeFilter{
			Name: pipeNameLimit, Argument: ArgText,
			Keys:     []string{"protocol", "family", "longest-match"},
			KeyKinds: map[string]string{"protocol": "protocol-name", "family": "address-family", "longest-match": "ip-address"},
		},
		PipeFilter{Name: "best", Argument: ArgNone},
	)
	RegisterProviderCommand(testProviderCommand)
	require.Nil(t, registerCommandPathFor(testChildOwner, testProviderCommand+" rpf"))
	t.Cleanup(func() { unregisterPluginCommandPaths(testChildOwner) })
}

// testProvider is a well-formed provider of protocol on `show rib`.
func testProvider(protocol string) ProtocolProvider {
	return ProtocolProvider{
		Command:       testProviderCommand,
		Protocol:      protocol,
		HiddenCommand: "show " + protocol + " rib",
		Keys:          []ProviderKey{{Key: "peer", Kind: "peer-selection"}, {Key: "community", Kind: "community"}},
		Views:         []PipeFilter{{Name: "received", Argument: ArgNone}, {Name: "advertised", Argument: ArgNone}},
		Families:      []string{"ipv4/unicast", "ipv6/unicast"},
		Redirect:      []RedirectEntry{{Key: "peer", Kind: "peer-selection", Why: "a peer is selected by name"}},
	}
}

// TestProtocolProviderRegistry proves the registry answers a provider for its
// (command, protocol) alone, withdraws a plugin-owned provider with its owner
// and returns to what it held, and records a plugin's command redirect beside
// its default selector under the owner until the owner is withdrawn, as a
// compiled-in owner's RegisterLeftoverRedirect is held from init().
//
// VALIDATES: spec-show-rib-1-command-providers AC-1 (the registry side; the
// leftover refusal's reading of the redirect is AC-7's).
// PREVENTS: a provider answering for another protocol or command, a withdrawn
// plugin leaving its provider or its command redirect behind, or a withdrawal
// taking a compiled-in provider with it.
func TestProtocolProviderRegistry(t *testing.T) {
	setUpProviderCommand(t)
	assert.True(t, IsProviderCommand("show  RIB"), "an opened command answers under its normalized path")
	assert.False(t, IsProviderCommand("show route"))
	assert.Equal(t, []string{testProviderCommand}, ProviderCommands())

	bgp := testProvider("bgp")
	RegisterProtocolProvider(bgp)
	held, found := ProtocolProviderFor(testProviderCommand, "bgp")
	require.True(t, found)
	assert.Equal(t, bgp, held)
	_, found = ProtocolProviderFor(testProviderCommand, "ospf")
	assert.False(t, found, "another protocol of the same command")
	_, found = ProtocolProviderFor("show route", "bgp")
	assert.False(t, found, "the same protocol of another command")

	held.Keys[0].Key = "mutated"
	again, _ := ProtocolProviderFor(testProviderCommand, "bgp")
	assert.Equal(t, "peer", again.Keys[0].Key, "an answer shares no slice with the registry")

	before := ProtocolProviders()
	ospf := testProvider("ospf")
	ospf.Keys, ospf.Redirect = nil, nil
	ospf.Views = []PipeFilter{{Name: "fast-reroute", Argument: ArgNone}}
	require.NoError(t, RegisterPluginProtocolProviders("plugin-ospf", []ProtocolProvider{ospf}))
	held, found = ProtocolProviderFor(testProviderCommand, "ospf")
	require.True(t, found)
	assert.Equal(t, ospf, held)
	assert.Equal(t, []ProtocolProvider{bgp, ospf}, ProtocolProviders(), "sorted by command, then protocol")

	UnregisterPluginProtocolProviders("plugin-ospf")
	_, found = ProtocolProviderFor(testProviderCommand, "ospf")
	assert.False(t, found, "the plugin's provider is withdrawn with its owner")
	assert.Equal(t, before, ProtocolProviders(), "the registry returns to what it held")
	UnregisterPluginProtocolProviders("")
	_, found = ProtocolProviderFor(testProviderCommand, "bgp")
	assert.True(t, found, "a compiled-in provider has no owner to be withdrawn with")
	err := RegisterPluginProtocolProviders("", []ProtocolProvider{testProvider("isis")})
	require.Error(t, err, "a plugin owner is never the compiled-in owner")
	assertOneFixRefusal(t, err, []string{"under no name"})

	redirect := []RedirectEntry{
		{Key: "name", Kind: "interface-name", Why: "an interface is selected by name"},
		{Key: "table"},
		{Kind: "ip-form-mistyped"},
	}
	require.NoError(t, RegisterPluginCommandDeclarations("plugin-widget", []PluginCommandDeclaration{{
		Command: "show widget", DefaultSelector: SelectByKey("name"), LeftoverRedirect: redirect,
	}}))
	declared, found := LeftoverRedirectForCommand("show widget")
	require.True(t, found, "the owner's command redirect is held while the owner is")
	assert.Equal(t, redirect, declared)
	UnregisterPluginCommandDeclarations("plugin-widget")
	_, found = LeftoverRedirectForCommand("show widget")
	assert.False(t, found, "the command redirect is withdrawn with its owner")

	RegisterLeftoverRedirect([]string{"show gadget"}, RedirectEntry{Key: "name", Why: "a gadget is selected by name"})
	declared, found = LeftoverRedirectForCommand("show gadget")
	require.True(t, found, "a compiled-in owner's redirect is held from registration")
	assert.Equal(t, []RedirectEntry{{Key: "name", Why: "a gadget is selected by name"}}, declared)
	_, found = LeftoverRedirectForCommand("show gadget child")
	assert.False(t, found, "a redirect is never inherited by a child")
}

// TestProtocolProviderRegistrationRefusals proves each registration fault is
// refused as one operator error with one fix line: an error for a plugin
// owner, with nothing of its batch recorded and the first owner keeping its
// slot, and a BUG panic for a compiled-in provider.
//
// VALIDATES: spec-show-rib-1-command-providers AC-2, the registration side
// (the registry walk side is TestProtocolProvidersWellFormed).
// PREVENTS: a second provider taking a protocol's slot; a provider on a
// command no owner opened; a protocol or view hidden by a child command or a
// view of the command; a view no command may declare; a key with two value
// kinds on one line; a redirect entry that takes no word; half a batch left
// recorded.
func TestProtocolProviderRegistrationRefusals(t *testing.T) {
	rows := []struct {
		name   string
		mutate func(p *ProtocolProvider)
		want   []string
		// inTreeTooLate is set for a fault init() order keeps a compiled-in
		// registration from judging: the walk refuses it.
		inTreeTooLate bool
	}{
		{name: "a second provider of one (command, protocol)", mutate: func(p *ProtocolProvider) { p.Protocol = "bgp" },
			want: []string{`"bgp"`, "a second time"}},
		{name: "a command not open to providers", mutate: func(p *ProtocolProvider) { p.Command = "show route" },
			want: []string{"not open to protocol providers"}, inTreeTooLate: true},
		{name: "a protocol named like a child command", mutate: func(p *ProtocolProvider) { p.Protocol = "rpf" },
			want: []string{"protocol provider rpf", `child command "show rib rpf"`}},
		{name: "a protocol named like a view of the command", mutate: func(p *ProtocolProvider) { p.Protocol = "best" },
			want: []string{"named like the pipe operation best"}},
		{name: "a view named like a child command", mutate: func(p *ProtocolProvider) { p.Views[0].Name = "rpf" },
			want: []string{"pipe operation rpf", `child command "show rib rpf"`}},
		{name: "a view named like a view of the command", mutate: func(p *ProtocolProvider) { p.Views[0].Name = "best" },
			want: []string{"the view best", "as its own pipe operation"}},
		{name: "a view named like a generic no command overrides",
			mutate: func(p *ProtocolProvider) { p.Views[0] = PipeFilter{Name: "json", Argument: ArgOptional} },
			want:   []string{"the view json", "cannot override"}},
		{name: "a key named like a key of the command",
			mutate: func(p *ProtocolProvider) { p.Keys[0] = ProviderKey{Key: "family", Kind: "address-family"} },
			want:   []string{"| limit key family", "as its own"}},
		{name: "a redirect entry with neither key nor kind",
			mutate: func(p *ProtocolProvider) { p.Redirect = []RedirectEntry{{Why: "a word"}} },
			want:   []string{"redirect entry 1", "neither a key nor a kind"}},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			setUpProviderCommand(t)
			first := testProvider("bgp")
			RegisterProtocolProvider(first)
			fresh := testProvider("isis")
			fresh.Views = []PipeFilter{{Name: "levels", Argument: ArgNone}}
			faulty := testProvider("ospf")
			row.mutate(&faulty)

			err := RegisterPluginProtocolProviders("plugin-faulty", []ProtocolProvider{fresh, faulty})
			require.Error(t, err)
			assertOneFixRefusal(t, err, row.want)
			_, found := ProtocolProviderFor(testProviderCommand, "isis")
			assert.False(t, found, "nothing of a refused batch is recorded")
			held, found := ProtocolProviderFor(testProviderCommand, "bgp")
			require.True(t, found)
			assert.Equal(t, first, held, "the first owner keeps its slot")

			if row.inTreeTooLate {
				return
			}
			assert.PanicsWithValue(t, "BUG: command.RegisterProtocolProvider: "+err.Error(),
				func() { RegisterProtocolProvider(faulty) }, "a compiled-in provider is refused with the same words")
		})
	}
}

// TestProtocolProviderChildRecordedAfter proves the other half of the
// child-command clash: a child command recorded after a provider, named like
// the provider's protocol or one of its views, is refused with the wording of
// a view named like a child, and nothing is recorded.
//
// VALIDATES: spec-show-rib-1-command-providers AC-2, a protocol or a view
// named like a child command, whichever of the two registers second.
// PREVENTS: a plugin's child command hiding a provider registered before it.
func TestProtocolProviderChildRecordedAfter(t *testing.T) {
	setUpProviderCommand(t)
	RegisterProtocolProvider(testProvider("bgp"))
	t.Cleanup(func() { unregisterPluginCommandPaths("plugin-children") })
	for word, want := range map[string]string{"bgp": "the protocol provider bgp", "received": "the pipe operation received"} {
		refusal := registerCommandPathFor("plugin-children", testProviderCommand+" "+word)
		require.NotNil(t, refusal, word)
		assertOneFixRefusal(t, refusal, []string{want, `child command "show rib ` + word + `"`})
		assert.False(t, commandPathRecorded(testProviderCommand+" "+word), "a refused child is not recorded")
	}
	assert.Nil(t, registerCommandPathFor("plugin-children", testProviderCommand+" summary"), "a word no provider uses")
}

// assertOneFixRefusal asserts err is an operator error with one fix line whose
// text holds every want.
func assertOneFixRefusal(t *testing.T, err error, want []string) {
	t.Helper()
	var refusal *opererr.Error
	require.True(t, errors.As(err, &refusal), "a refusal is an operator error: %v", err)
	assert.NotEmpty(t, refusal.Fix())
	assert.Equal(t, 1, strings.Count(err.Error(), "\nfix: "), "one fix line: %s", err.Error())
	for _, fragment := range want {
		assert.Contains(t, err.Error(), fragment)
	}
}
