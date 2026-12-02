//go:build ze_bgp

package bgpconfig

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
)

// TestCommandLinePluginRootParses verifies the daemon's config load accepts
// a real generated root and selects its built-in plugin from --plugin alone.
func TestCommandLinePluginRootParses(t *testing.T) {
	const configuration = `bgp {
	ls-export {
		domain epe-lab {
			source bgp-epe;
			protocol-id 3;
			native-instance 1;
			native-area 0;
			instance-id 42;
		}
	}
}`
	selected := []string{"ze.bgp-ls-export"}
	loaded, err := config.LoadConfigForStart(configuration, "-", selected)
	require.NoError(t, err)

	root := loaded.Tree.GetContainerPath("bgp/ls-export")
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

func TestBGPTopologyConfigShowCompletion(t *testing.T) {
	completer, err := cli.NewCompleter()
	require.NoError(t, err)
	nested := completer.Complete(nil, "show bgp ", nil)
	for _, keyword := range []string{"epe", "ls-export"} {
		require.True(t, slices.ContainsFunc(nested, func(item cli.Completion) bool {
			return item.Text == keyword
		}), "missing configuration completion %s under show bgp", keyword)
	}
	roots := completer.Complete(nil, "show bgp", nil)
	require.True(t, slices.ContainsFunc(roots, func(item cli.Completion) bool {
		return item.Text == "bgp"
	}))
	require.False(t, slices.ContainsFunc(roots, func(item cli.Completion) bool {
		return item.Text == "bgp-epe" || item.Text == "bgp-ls-export"
	}))
}

// VALIDATES: the configuration editor's schema exposes EPE and BGP-LS export
// under bgp, and each presence container selects its own plugin.
// PREVENTS: the flat paths surviving in completion or a plain bgp block
// activating either plugin.
func TestBGPTopologyConfigPluginRoots(t *testing.T) {
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	require.Nil(t, schema.Get("bgp-epe"))
	require.Nil(t, schema.Get("bgp-ls-export"))
	parser := config.NewParser(schema)
	for _, tc := range []struct {
		text string
		want []string
	}{
		{text: "bgp { }"},
		{text: "bgp { ls-export { } }", want: []string{"bgp-ls-export"}},
		{text: `bgp { epe {
			srgb { lower-bound 16000; upper-bound 16099; }
			peer 198.51.100.2 { sid-index 1; }
		} }`, want: []string{"bgp-epe"}},
	} {
		tree, err := parser.Parse(tc.text)
		require.NoError(t, err)
		selected := registry.PluginsForConfigPaths(config.CollectContainerPaths(tree))
		for _, name := range []string{"bgp-epe", "bgp-ls-export"} {
			require.Equal(t, slices.Contains(tc.want, name), slices.Contains(selected, name), tc.text)
		}
	}
}
