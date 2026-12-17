//go:build ze_bgp

// Design: docs/architecture/api/commands.md -- a compiled-in plugin's pipe operations and default selector recorded at init

package all

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin/registry"
)

// systemRIBPlugin is the name the system RIB registers under
// (internal/component/sysrib, configRootRIB), the owner of show rib.
const systemRIBPlugin = "rib"

// requireShowRIBSelectsBGP reads each line as a client route reads it and
// requires it to select the bgp provider of show rib, forwarded to the hidden
// command that provider registered.
func requireShowRIBSelectsBGP(t *testing.T, phase string) {
	t.Helper()
	provider, found := command.ProtocolProviderFor("show rib", "bgp")
	require.True(t, found, "the BGP RIB command plugin registers the bgp provider of show rib")
	for _, input := range []string{"show rib | limit protocol bgp", "show rib bgp"} {
		line, err := command.ReadDispatchLine(input)
		require.NoError(t, err, "%s: %q", phase, input)
		protocol, hidden, selected := line.Provider()
		require.True(t, selected, "%s: %q selects a protocol provider", phase, input)
		assert.Equal(t, "bgp", protocol, "%s: %q", phase, input)
		assert.Equal(t, provider.HiddenCommand, hidden, "%s: %q is forwarded to the provider's hidden command", phase, input)
	}
}

// TestShowRIBSelectsProviderBeforeSystemRIBStage1 proves that show rib's
// `| limit` keys and default selector are recorded by the system RIB's init(),
// so `show rib | limit protocol bgp` and `show rib bgp` select the bgp
// provider in a process where the system RIB never ran Stage 1; and that its
// Stage 1 restating the same declarations is accepted, and its stop leaves
// them in place.
//
// VALIDATES: spec-show-rib-3-sysrib, the Registration step of the Data Flow:
// the declarations from init(), and the same declarations again at Stage 1.
// PREVENTS: a provider line refused as "plugin rib is not running" while the
// system RIB starts after bgp-rib, which took the RIB counts out of show bgp
// during every startup; a Stage 1 restatement refused as a duplicate; and the
// system RIB's stop or rollback withdrawing what init() recorded.
func TestShowRIBSelectsProviderBeforeSystemRIBStage1(t *testing.T) {
	requireShowRIBSelectsBGP(t, "before Stage 1")

	reg := registry.LookupWithoutYANG(systemRIBPlugin)
	require.NotNil(t, reg, "the system RIB is linked through the composition root")
	operations, aliases, err := command.PluginPipesFromDecls(reg.Pipes)
	require.NoError(t, err)
	require.Empty(t, aliases, "the system RIB declares no pipe alias")
	names := make([]string, 0, len(reg.Commands))
	for i := range reg.Commands {
		names = append(names, reg.Commands[i].Name)
	}

	// The calls registerPluginPipes and registerPluginShapes make at Stage 1,
	// under the plugin's name, and the ones its stop makes.
	t.Cleanup(func() { command.UnregisterPluginPipeFilters(systemRIBPlugin) })
	t.Cleanup(func() { command.UnregisterPluginCommandDeclarations(systemRIBPlugin) })
	require.NoError(t, command.RegisterPluginPipeFilters(systemRIBPlugin, names, operations),
		"Stage 1 restating show rib's operations is no duplicate")
	require.NoError(t, command.RegisterPluginCommandDeclarations(systemRIBPlugin,
		command.PluginCommandDeclarationsFromDecls(reg.Commands)),
		"Stage 1 restating show rib's default selector is no duplicate")
	requireShowRIBSelectsBGP(t, "after Stage 1")

	command.UnregisterPluginPipeFilters(systemRIBPlugin)
	command.UnregisterPluginCommandDeclarations(systemRIBPlugin)
	requireShowRIBSelectsBGP(t, "after the system RIB stopped")
	_, declared := command.DefaultSelectorForCommand("show rib")
	assert.True(t, declared, "the system RIB's stop leaves show rib's default selector in place")
}
