package command

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestDeclarationScopeSeparatesServers declares one plugin's value for two
// servers on one path of a declaration registry, then withdraws them in both
// orders.
//
// VALIDATES: an equal value of another server is recorded beside the first and
// each withdrawal takes back one; another plugin of a server that holds the
// path is refused although the first holder is another server's; a different
// value is refused; and a refusal names the plugin with no scope in it.
// PREVENTS: the second server's plugin refused, or losing its declaration when
// the first server stops.
func TestDeclarationScopeSeparatesServers(t *testing.T) {
	one, two := NewDeclarationScope(), NewDeclarationScope()
	require.NotEqual(t, one.Owner("p"), two.Owner("p"))
	assert.Equal(t, "p", ProcessScope.Owner("p"))
	assert.Equal(t, compiledInOwner, one.Owner(compiledInOwner), "a plugin with no name is not refused in a scope")
	assert.Equal(t, "p", DeclarationOwnerPlugin(one.Owner("p")))

	for _, order := range [][2]DeclarationScope{{one, two}, {two, one}} {
		registry := newOwnedProbeRegistry()
		require.NoError(t, registry.declareFor(one.Owner("p"), ownedProbePath, []string{"x"}))
		require.NoError(t, registry.declareFor(two.Owner("p"), ownedProbePath, []string{"x"}))

		for _, refused := range []struct {
			owner string
			value []string
		}{{one.Owner("q"), []string{"x"}}, {two.Owner("q"), []string{"x"}}, {NewDeclarationScope().Owner("p"), []string{"y"}}} {
			err := registry.declareFor(refused.owner, ownedProbePath, refused.value)
			require.Error(t, err, "%q declaring %q", refused.owner, refused.value)
			assert.Contains(t, err.Error(), `of plugin "p", so`)
		}

		registry.withdraw(order[0].Owner("p"))
		requireHeld(t, registry, []string{"x"})
		requireWriter(t, registry, order[1].Owner("p"))
		registry.withdraw(order[1].Owner("p"))
		requireUndeclared(t, registry)
	}
}

// TestPluginAliasesHeldByTwoServers declares one plugin's alias and the barrier
// below it for two servers, then withdraws them in both orders.
//
// VALIDATES: the alias and the barrier stay until the last server's plugin
// leaves, and then both paths are undeclared again; a second plugin of a server
// that holds the name is refused, and so is another expansion.
// PREVENTS: the first server to stop taking the alias, or the barrier that
// keeps it off the command below, from the server still running.
func TestPluginAliasesHeldByTwoServers(t *testing.T) {
	one, two := NewDeclarationScope(), NewDeclarationScope()
	commands := []string{"show q", "show q rows"}
	brief := func(expansion string) []PluginAlias {
		return []PluginAlias{{Command: "show q", Alias: Alias{Name: "brief", Expansion: expansion}}}
	}
	for _, order := range [][2]DeclarationScope{{one, two}, {two, one}} {
		resetPluginOperationRegistries(t)
		require.NoError(t, RegisterPluginAliases(one.Owner("p"), commands, brief("select name")))
		require.NoError(t, RegisterPluginAliases(two.Owner("p"), commands, brief("select name")))
		require.Error(t, RegisterPluginAliases(two.Owner("q"), commands, brief("select name")))
		require.Error(t, RegisterPluginAliases(NewDeclarationScope().Owner("p"), commands, brief("select state")))

		UnregisterPluginAliases(order[0].Owner("p"))
		held, found := aliasRegistry.get("show q")
		require.True(t, found)
		assert.Contains(t, held.byName, "brief", "the alias left with the first server")
		_, found = aliasRegistry.get("show q rows")
		assert.True(t, found, "the barrier left with the first server")

		UnregisterPluginAliases(order[1].Owner("p"))
		for _, path := range commands {
			_, found = aliasRegistry.get(path)
			assert.False(t, found, "%s is still declared after both servers left", path)
		}
	}
}

// TestProtocolProviderHeldByTwoServers registers one plugin's provider for two
// servers and withdraws it from each.
//
// VALIDATES: the provider stays until the last server's plugin leaves; a second
// plugin of a server that holds the slot is refused, and so is a provider that
// forwards elsewhere.
// PREVENTS: the second server's plugin refused as "registered a second time",
// or its provider leaving with the first server.
func TestProtocolProviderHeldByTwoServers(t *testing.T) {
	t.Cleanup(EmptyProtocolProvidersForTest())
	resetPluginOperationRegistries(t)
	RegisterProviderCommand("show q")
	one, two := NewDeclarationScope(), NewDeclarationScope()
	provider := func(hidden string) []ProtocolProvider {
		return []ProtocolProvider{{Command: "show q", Protocol: "acme", HiddenCommand: hidden}}
	}
	require.NoError(t, RegisterPluginProtocolProviders(one.Owner("p"), provider("show acme rib")))
	require.NoError(t, RegisterPluginProtocolProviders(two.Owner("p"), provider("show acme rib")))
	require.Error(t, RegisterPluginProtocolProviders(two.Owner("q"), provider("show acme rib")))
	require.Error(t, RegisterPluginProtocolProviders(NewDeclarationScope().Owner("p"), provider("show other rib")))

	UnregisterPluginProtocolProviders(one.Owner("p"))
	_, found := ProtocolProviderFor("show q", "acme")
	assert.True(t, found, "the provider left with the first server")
	UnregisterPluginProtocolProviders(two.Owner("p"))
	_, found = ProtocolProviderFor("show q", "acme")
	assert.False(t, found, "the provider outlived both servers")
}
