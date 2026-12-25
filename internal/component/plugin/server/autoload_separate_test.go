// VALIDATES: spec-plugin-smoke-run A-3 -- getConfigPathAutoLoaded skips a
// compiled plugin whose config root is present when the config already
// declares `bus { endpoint <ep> { internal <name>; process separate; } }`
// (whether the endpoint key matches the plugin name or uses an alias).
// PREVENTS: separate-process smoke runs or operator separate-process bus
// endpoints from starting a second in-daemon copy of the same plugin via
// config-root auto-load.
package server

import (
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/instancekey"
)

func TestAutoloadSkippedWhenSeparateEndpointConfigured(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	const (
		pluginName = "autoload-separate-plugin"
		configRoot = "autoload-separate/root"
	)
	require.NoError(t, registry.Register(registry.Registration{
		Name:        pluginName,
		Description: "test plugin verifying separate-process endpoint suppresses config-root autoload",
		ConfigRoots: []string{configRoot},
		RunEngine:   func(net.Conn) int { return 0 },
		CLIHandler:  func([]string) int { return 0 },
	}))

	newServer := func(configured []plugin.PluginConfig) *Server {
		return &Server{
			config: &ServerConfig{
				ConfigNeedHolds: holdsForEmptyConfig,
				ConfiguredPaths: []string{configRoot},
				Plugins:         configured,
			},
			registry:      plugin.NewPluginRegistry(),
			loadedPlugins: make(map[instancekey.Key]bool),
		}
	}

	t.Run("autoloads-when-no-bus-endpoint-configured", func(t *testing.T) {
		s := newServer(nil)
		got, err := s.getConfigPathAutoLoaded()
		require.NoError(t, err)
		require.Len(t, got, 1, "config root should auto-load plugin when no explicit endpoint exists")
		assert.Equal(t, pluginName, got[0].Config.Name)
		assert.Equal(t, AutoLoadReasonConfigPath, got[0].Reason.Kind)
	})

	t.Run("skips-autoload-when-separate-endpoint-matches-name", func(t *testing.T) {
		s := newServer([]plugin.PluginConfig{
			{
				Name:            pluginName,
				CompiledPlugin:  pluginName,
				SeparateProcess: true,
			},
		})
		got, err := s.getConfigPathAutoLoaded()
		require.NoError(t, err)
		assert.Empty(t, got, "explicit separate-process endpoint must suppress duplicate config-root autoload")
	})

	t.Run("skips-autoload-when-aliased-separate-endpoint-targets-plugin", func(t *testing.T) {
		s := newServer([]plugin.PluginConfig{
			{
				Name:            "separate-alias",
				CompiledPlugin:  pluginName,
				SeparateProcess: true,
			},
		})
		got, err := s.getConfigPathAutoLoaded()
		require.NoError(t, err)
		assert.Empty(t, got, "aliased separate-process endpoint must suppress duplicate config-root autoload")
	})

	t.Run("still-autoloads-when-only-unrelated-separate-endpoint-configured", func(t *testing.T) {
		s := newServer([]plugin.PluginConfig{
			{
				Name:            "unrelated-plugin",
				CompiledPlugin:  "unrelated-plugin",
				SeparateProcess: true,
			},
		})
		got, err := s.getConfigPathAutoLoaded()
		require.NoError(t, err)
		require.Len(t, got, 1, "unrelated separate-process endpoint must not suppress target plugin autoload")
		assert.Equal(t, pluginName, got[0].Config.Name)
	})
}
