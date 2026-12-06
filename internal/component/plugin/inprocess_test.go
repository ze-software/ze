package plugin

import (
	"net"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/yang/model"
	"github.com/ze-software/ze/internal/component/plugin/registry"
)

// TestInternalPluginRunnerRegistry verifies all internal plugins have runners.
//
// VALIDATES: Each internal plugin has a corresponding runner function.
// PREVENTS: Missing runner registrations.
func TestInternalPluginRunnerRegistry(t *testing.T) {
	if len(registry.All()) < 5 {
		t.Skip("skipping: plugin/all not imported (test cycle avoidance)")
	}

	// All plugins from AvailableInternalPlugins should have runners
	for _, name := range AvailableInternalPlugins() {
		t.Run(name, func(t *testing.T) {
			runner := GetInternalPluginRunner(name)
			require.NotNil(t, runner, "plugin %s should have a runner", name)
		})
	}

	// Unknown plugins should return nil
	t.Run("unknown", func(t *testing.T) {
		runner := GetInternalPluginRunner("unknown")
		assert.Nil(t, runner)
	})
}

// TestCanonicalSubsystemName verifies the hyphen-to-dot transform used
// by GetInternalPluginRunner when it calls a plugin's
// ConfigureEngineLogger callback.
//
// VALIDATES: Plugin registry names (hyphen-separated) map to the
// dot-separated slog subsystem names the rest of the engine uses, so
// a config file key like `environment.log { bgp.gr debug; }` routes
// via ApplyLogConfig -> ze.log.bgp.gr -> getLogEnv("bgp.gr") to the
// gr plugin's engine logger.
// PREVENTS: Regressing to the pre-fix state where the plugin's logger
// was registered under the raw registry name "bgp-gr" and the
// config file key had to be the unintuitive `bgp-gr debug`.
func TestCanonicalSubsystemName(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"bgp-gr", "bgp.gr"},
		{"bgp-filter-community", "bgp.filter.community"},
		{"bgp-filter-prefix", "bgp.filter.prefix"},
		{"bgp-nlri-mup", "bgp.nlri.mup"},
		{"bgp-rib", "bgp.rib"},
		{"iface-dhcp", "iface.dhcp"},
		{"fib-kernel", "fib.kernel"},
		// Idempotent: already-canonical names are unchanged.
		{"rib", "rib"},
		{"interface", "interface"},
		{"bgp.reactor", "bgp.reactor"},
		{"", ""},
	}
	for _, tc := range tests {
		t.Run(tc.in, func(t *testing.T) {
			got := CanonicalSubsystemName(tc.in)
			assert.Equal(t, tc.want, got)
		})
	}
}

// TestGetInternalPluginRunner verifies runner lookup.
//
// VALIDATES: All known plugins return non-nil runners.
// PREVENTS: Missing runner registrations breaking in-process execution.
func TestGetInternalPluginRunner(t *testing.T) {
	if len(registry.All()) < 5 {
		t.Skip("skipping: plugin/all not imported (test cycle avoidance)")
	}

	tests := []struct {
		name    string
		wantNil bool
	}{
		{"bgp-rib", false},
		{"bgp-gr", false},
		{"bgp-rs", false},
		{"unknown", true},
		{"", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := GetInternalPluginRunner(tt.name)
			if tt.wantNil {
				assert.Nil(t, runner)
			} else {
				assert.NotNil(t, runner)
			}
		})
	}
}

// TestDeriveName verifies plugin name derivation from command.
//
// VALIDATES: Name is correctly derived from various command formats.
// PREVENTS: Name collisions or incorrect naming.
func TestDeriveName(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"ze_plugin_rib", "ze plugin rib", "ze"},
		{"ze_plugin_gr", "ze plugin gr", "ze"},
		{"local_path", "./myplugin", "myplugin"},
		{"local_nested", "./path/to/plugin", "plugin"},
		{"absolute_path", "/usr/lib/ze/myplugin", "myplugin"},
		{"single_command", "myplugin", "myplugin"},
		{"with_args", "plugin --flag value", "plugin"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			parts := strings.Fields(tt.input)
			got := deriveName(parts)
			assert.Equal(t, tt.want, got)
		})
	}
}

// TestDeriveNameEdgeCases verifies edge cases in name derivation.
//
// VALIDATES: Edge cases are handled gracefully.
// PREVENTS: Panics or incorrect names for unusual inputs.
func TestDeriveNameEdgeCases(t *testing.T) {
	tests := []struct {
		name  string
		parts []string
		want  string
	}{
		{"ze_plugin_missing_name", []string{"ze", "plugin"}, "ze"},
		{"trailing_slash", []string{"./path/to/"}, "to"}, // filepath.Base of "./path/to/" is "to"
		{"single_dot", []string{"."}, "."},               // Current dir
		{"double_dot", []string{".."}, ".."},             // Parent dir
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := deriveName(tt.parts)
			assert.Equal(t, tt.want, got)
		})
	}
}

// TestGetPluginForFamily verifies family-to-plugin mapping.
//
// VALIDATES: Each family maps to the correct internal plugin.
// PREVENTS: Families not auto-loading their plugins.
func TestGetPluginForFamily(t *testing.T) {
	tests := []struct {
		family string
		want   string
	}{
		// FlowSpec families
		{"ipv4/flow", "bgp-nlri-flowspec"},
		{"ipv6/flow", "bgp-nlri-flowspec"},
		{"ipv4/flow-vpn", "bgp-nlri-flowspec"},
		{"ipv6/flow-vpn", "bgp-nlri-flowspec"},
		// EVPN family
		{"l2vpn/evpn", "bgp-nlri-evpn"},
		// Unknown families
		{"ipv4/unicast", ""},
		{"ipv6/unicast", ""},
		{"unknown", ""},
		{"", ""},
	}

	for _, tt := range tests {
		t.Run(tt.family, func(t *testing.T) {
			got := GetPluginForFamily(tt.family)
			assert.Equal(t, tt.want, got, "family %q should map to plugin %q", tt.family, tt.want)
		})
	}
}

// TestGetRequiredPlugins verifies plugin list generation from families.
//
// VALIDATES: GetRequiredPlugins returns correct plugins for families.
// PREVENTS: Missing plugin auto-loading when families are configured.
func TestGetRequiredPlugins(t *testing.T) {
	tests := []struct {
		name     string
		families []string
		want     []string
	}{
		{"empty", []string{}, nil},
		{"evpn_only", []string{"l2vpn/evpn"}, []string{"bgp-nlri-evpn"}},
		{"flowspec_only", []string{"ipv4/flow"}, []string{"bgp-nlri-flowspec"}},
		{"evpn_and_flowspec", []string{"l2vpn/evpn", "ipv4/flow"}, []string{"bgp-nlri-evpn", "bgp-nlri-flowspec"}},
		{"flowspec_dedupe", []string{"ipv4/flow", "ipv6/flow"}, []string{"bgp-nlri-flowspec"}},
		{"unknown_ignored", []string{"ipv4/unicast", "l2vpn/evpn"}, []string{"bgp-nlri-evpn"}},
		{"all_unknown", []string{"ipv4/unicast", "ipv6/unicast"}, nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := getRequiredPlugins(tt.families)
			assert.Equal(t, tt.want, got)
		})
	}
}

// TestInternalRunnerAndCleanupDoNotCloneYANG verifies that resolving an
// internal plugin's runner, config roots, and cleanup flag does not trigger
// full-YANG registry.Lookup/All clones.
//
// VALIDATES: GetInternalPluginRunner, GetInternalPluginWantsConfig, and
// registry.ExitConfirmsCleanup cause zero increments to registry.FullHandouts.
// PREVENTS: Boot-time reflection cloning storms when starting internal plugins.
func TestInternalRunnerAndCleanupDoNotCloneYANG(t *testing.T) {
	saved := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(saved) })
	registry.Reset()

	const pluginName = "test-narrow-runner"
	var gotLogger string
	var ran bool
	err := registry.Register(registry.Registration{
		Name:                pluginName,
		Description:         "test runner without YANG cloning",
		YANG:                &model.Module{Name: "ze-test-narrow-runner"},
		ConfigRoots:         []string{"narrow"},
		ConfigReads:         []string{"pki"},
		ExitConfirmsCleanup: true,
		ConfigureEngineLogger: func(name string) {
			gotLogger = name
		},
		RunEngine: func(net.Conn) int {
			ran = true
			return 0
		},
		CLIHandler: func([]string) int { return 0 },
	})
	require.NoError(t, err)

	before := registry.FullHandouts()

	runner := GetInternalPluginRunner(pluginName)
	require.NotNil(t, runner)
	assert.Equal(t, 0, runner(nil))
	assert.True(t, ran)
	assert.Equal(t, "test.narrow.runner", gotLogger)
	assert.True(t, registry.ExitConfirmsCleanup(pluginName))
	assert.Equal(t, []string{"narrow", "pki"}, GetInternalPluginWantsConfig(pluginName))

	after := registry.FullHandouts()
	assert.Equal(t, before, after,
		"GetInternalPluginRunner, GetInternalPluginWantsConfig, and ExitConfirmsCleanup must not increment FullHandouts")
}
