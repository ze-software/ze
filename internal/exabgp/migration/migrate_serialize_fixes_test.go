// Design: docs/exabgp/exabgp-migration.md -- serialization of environment reactor settings and graceful-restart short-lived container
// Related: migrate_serialize.go, migrate_defaults.go, migrate.go

package migration

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"

	_ "github.com/ze-software/ze/internal/component/bgp/plugins/gr"
	_ "github.com/ze-software/ze/internal/component/bgp/yang"
	_ "github.com/ze-software/ze/internal/component/hub/yang"
	_ "github.com/ze-software/ze/internal/component/plugin/yang"
)

// peerCapabilityMap parses migrated Ze config text under Ze's YANG schema and
// returns default > peer-1 > session > capability as a map.
func peerCapabilityMap(t *testing.T, output string) map[string]any {
	t.Helper()
	reparsed, err := config.ParseTreeWithYANG(output, nil)
	require.NoError(t, err, "migrated output must parse under Ze YANG:\n%s", output)

	bgpMap, ok := reparsed.ToMap()["bgp"].(map[string]any)
	require.True(t, ok, "expected bgp map in:\n%s", output)
	groups, ok := bgpMap["group"].(map[string]any)
	require.True(t, ok, "expected group map in:\n%s", output)
	defGroup, ok := groups["default"].(map[string]any)
	require.True(t, ok, "expected default group in:\n%s", output)
	peers, ok := defGroup["peer"].(map[string]any)
	require.True(t, ok, "expected peer map in:\n%s", output)
	peer, ok := peers["peer-1"].(map[string]any)
	require.True(t, ok, "expected peer-1 in:\n%s", output)
	session, ok := peer["session"].(map[string]any)
	require.True(t, ok, "expected session map in:\n%s", output)
	caps, _ := session["capability"].(map[string]any)
	return caps
}

// TestMigrateSerializesUpdateGroupsFalse verifies that SerializeTree writes
// the injected environment > reactor > update-groups false block so migrated
// configs actually keep per-peer UPDATE building on disk.
//
// VALIDATES: SerializeTree emits `environment { reactor { update-groups false } }`
// and the serialized output parses cleanly under Ze's YANG schema.
// PREVENTS: injectUpdateGroupsDisabled building a tree node that SerializeTree
// silently drops.
func TestMigrateSerializesUpdateGroupsFalse(t *testing.T) {
	const input = `
neighbor 10.0.0.1 {
	router-id 1.1.1.1;
	local-as 65001;
	peer-as 65002;
}
`
	tree, err := ParseExaBGPConfig(input)
	require.NoError(t, err)
	result, err := MigrateFromExaBGP(tree)
	require.NoError(t, err)

	output := SerializeTree(result.Tree)
	reparsed, err := config.ParseTreeWithYANG(output, nil)
	require.NoError(t, err, "migrated output must parse under Ze YANG:\n%s", output)

	envBlock := reparsed.GetContainer("environment")
	require.NotNil(t, envBlock, "serialized output must carry environment block:\n%s", output)
	reactorBlock := envBlock.GetContainer("reactor")
	require.NotNil(t, reactorBlock, "serialized output must carry environment > reactor block:\n%s", output)
	val, ok := reactorBlock.Get("update-groups")
	require.True(t, ok, "environment > reactor must carry update-groups:\n%s", output)
	assert.Equal(t, "false", val)
}

// TestMigrateSerializesGracefulRestartShortLived verifies that both value-form
// and container-form ExaBGP graceful-restart configurations serialize to Ze's
// `graceful-restart { short-lived { restart-time <N>; } }` container, and that
// `graceful-restart disable;` omits the container and does not force bgp-rib.
//
// VALIDATES: migrated graceful-restart parses into a map with short-lived >
// restart-time (matching ze-graceful-restart.yang and bgp-gr), and disabled GR
// emits no graceful-restart container.
// PREVENTS: SerializeTree dropping container-form graceful-restart or emitting
// scalar `graceful-restart <N>` that bgp-gr and reactor silently ignore.
func TestMigrateSerializesGracefulRestartShortLived(t *testing.T) {
	cases := []struct {
		name       string
		input      string
		wantTime   string
		wantAbsent bool
	}{
		{
			name: "bare graceful-restart uses default hold-time 180",
			input: `neighbor 10.0.0.1 {
				router-id 1.1.1.1;
				local-as 65001;
				peer-as 65002;
				capability { graceful-restart; }
			}`,
			wantTime: "180",
		},
		{
			name: "value-form graceful-restart 120",
			input: `neighbor 10.0.0.1 {
				router-id 1.1.1.1;
				local-as 65001;
				peer-as 65002;
				capability { graceful-restart 120; }
			}`,
			wantTime: "120",
		},
		{
			name: "container-form graceful-restart with restart-time",
			input: `neighbor 10.0.0.1 {
				router-id 1.1.1.1;
				local-as 65001;
				peer-as 65002;
				capability { graceful-restart { restart-time 240; } }
			}`,
			wantTime: "240",
		},
		{
			name: "disabled graceful-restart omits container",
			input: `neighbor 10.0.0.1 {
				router-id 1.1.1.1;
				local-as 65001;
				peer-as 65002;
				capability { graceful-restart disable; }
			}`,
			wantAbsent: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tree, err := ParseExaBGPConfig(tc.input)
			require.NoError(t, err)
			result, err := MigrateFromExaBGP(tree)
			require.NoError(t, err)

			output := SerializeTree(result.Tree)
			caps := peerCapabilityMap(t, output)

			if tc.wantAbsent {
				assert.NotContains(t, caps, "graceful-restart", "disabled GR must not emit graceful-restart:\n%s", output)
				assert.False(t, result.RIBInjected, "disabled GR alone must not inject bgp-rib")
				return
			}

			grMap, ok := caps["graceful-restart"].(map[string]any)
			require.True(t, ok, "graceful-restart must lower to a map (not scalar string):\n%s", output)
			shortMap, ok := grMap["short-lived"].(map[string]any)
			require.True(t, ok, "graceful-restart must contain short-lived container:\n%s", output)
			assert.Equal(t, tc.wantTime, shortMap["restart-time"], "short-lived restart-time mismatch:\n%s", output)
		})
	}
}
