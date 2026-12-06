package bmp

import (
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
)

// TestConfigRootsAutoLoadOnlyForBMPBlocks checks which configs start bgp-bmp.
//
// Startup auto-load matches the registered ConfigRoots against every container
// path of the config (config.CollectContainerPaths), and reload matches the
// same way. The test builds each config tree, collects its paths with that
// producer, and asks registry.PluginsForConfigPaths whether bgp-bmp is selected.
//
// VALIDATES: `bgp bmp` and `environment bmp` start BMP; bare `bgp`, `system`
// alone, and an environment block BMP does not own (api-server) do not.
// PREVENTS: an unrelated bgp, environment, or system block starting bgp-bmp.
func TestConfigRootsAutoLoadOnlyForBMPBlocks(t *testing.T) {
	reg := registry.Lookup("bgp-bmp")
	if reg == nil {
		t.Fatal("bgp-bmp is not registered")
	}

	tree := func(root, child string) *config.Tree {
		top := config.NewTree()
		container := config.NewTree()
		if child != "" {
			container.SetContainer(child, config.NewTree())
		}
		top.SetContainer(root, container)
		return top
	}

	cases := []struct {
		name  string
		tree  *config.Tree
		start bool
	}{
		{"environment bmp", tree(configRootEnvironment, protocolBMP), true},
		{"bgp bmp", tree(configRootBGP, protocolBMP), true},
		{"bare bgp", tree(configRootBGP, ""), false},
		{"environment api-server", tree(configRootEnvironment, "api-server"), false},
		{"system", tree(configRootSystem, "host"), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			paths := config.CollectContainerPaths(tc.tree)
			selected := registry.PluginsForConfigPaths(paths)
			start := slices.Contains(selected, bmpPluginName)
			if start != tc.start {
				t.Errorf("PluginsForConfigPaths(%v) against roots %v: auto-load %v, want %v", paths, reg.ConfigRoots, start, tc.start)
			}
		})
	}
}

// TestPluginsForConfigPathsSelectsBMPOnlyForBMPPaths checks direct path-list
// selection for bgp-bmp without constructing a config tree.
//
// VALIDATES: registry.PluginsForConfigPaths excludes bgp-bmp for bare ["bgp"]
// and includes bgp-bmp for ["bgp", "bgp/bmp"] and ["environment", "environment/bmp"].
// PREVENTS: bgp-bmp auto-loading on every BGP configuration that has no bmp block.
func TestPluginsForConfigPathsSelectsBMPOnlyForBMPPaths(t *testing.T) {
	cases := []struct {
		name  string
		paths []string
		want  bool
	}{
		{"bare bgp", []string{configRootBGP}, false},
		{"bgp with bmp", []string{configRootBGP, configPathSender}, true},
		{"environment with bmp", []string{configRootEnvironment, configPathReceiver}, true},
		{"bare environment", []string{configRootEnvironment}, false},
		{"bare system", []string{configRootSystem}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := slices.Contains(registry.PluginsForConfigPaths(tc.paths), bmpPluginName)
			if got != tc.want {
				t.Errorf("PluginsForConfigPaths(%v) includes %s = %v, want %v", tc.paths, bmpPluginName, got, tc.want)
			}
		})
	}
}
