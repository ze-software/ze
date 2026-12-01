//go:build ze_bgp

package bgpconfig

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
)

// TestCommandLinePluginRootParses verifies the daemon's config load accepts
// a real generated root and selects its built-in plugin from --plugin alone.
func TestCommandLinePluginRootParses(t *testing.T) {
	const configuration = `bgp-ls-export {
	domain epe-lab {
		source bgp-epe;
		protocol-id 3;
		native-instance 1;
		native-area 0;
		instance-id 42;
	}
}`
	selected := []string{"ze.bgp-ls-export"}
	loaded, err := config.LoadConfigForStart(configuration, "-", selected)
	require.NoError(t, err)

	root := loaded.Tree.GetContainer("bgp-ls-export")
	require.NotNil(t, root, "the generated root must reach the accepted config tree")
	domain := root.GetList("domain")["epe-lab"]
	require.NotNil(t, domain)
	instanceID, present := domain.Get("instance-id")
	require.True(t, present)
	require.Equal(t, "42", instanceID)
	require.True(t, slices.ContainsFunc(loaded.Plugins, func(candidate plugin.PluginConfig) bool {
		return candidate.CompiledIdentity() == "bgp-ls-export" && candidate.Internal && !candidate.Implied
	}), "the command-line plugin must be selected as a built-in")
}
