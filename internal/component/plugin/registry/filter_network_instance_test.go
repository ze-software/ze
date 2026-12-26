package registry

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestRuntimeFilterInsertionsAndLoadedPluginsPerInstance verifies that pinned
// third-party ProcessFilterInsertions only match their pinned network instance,
// unpinned third-party processes match every network instance, and the
// per-instance LoadedPluginsForInstance seam stays callable after Seal.
//
// VALIDATES: spec-vrf-4e-1-bgp-vrf-foundation AC-4, AC-5 (per-VRF active plugin
// and pinned external filter insertion scoping).
// PREVENTS: a red-pinned external endpoint's filter insertions leaking into
// default or blue, or a seal panic on the runtime seam.
func TestRuntimeFilterInsertionsAndLoadedPluginsPerInstance(t *testing.T) {
	restoreIns := SetRuntimeFilterInsertions(func() []ProcessFilterInsertions {
		return []ProcessFilterInsertions{
			{
				Process:         "ext-all",
				NetworkInstance: "",
				Insertions:      []rpc.FilterInsertion{{Filter: "ext-all:check"}},
			},
			{
				Process:         "ext-red",
				NetworkInstance: "red",
				Insertions:      []rpc.FilterInsertion{{Filter: "ext-red:check"}},
			},
			{
				Process:         "ext-default",
				NetworkInstance: "default",
				Insertions:      []rpc.FilterInsertion{{Filter: "ext-default:check"}},
			},
		}
	})
	t.Cleanup(restoreIns)

	namesOf := func(entries []ProcessFilterInsertions) []string {
		out := make([]string, 0, len(entries))
		for _, e := range entries {
			out = append(out, e.Process)
		}
		return out
	}

	assert.Equal(t, []string{"ext-all", "ext-default"}, namesOf(RuntimeFilterInsertionsForInstance("")))
	assert.Equal(t, []string{"ext-all", "ext-default"}, namesOf(RuntimeFilterInsertionsForInstance("default")))
	assert.Equal(t, []string{"ext-all", "ext-red"}, namesOf(RuntimeFilterInsertionsForInstance("red")))
	assert.Equal(t, []string{"ext-all"}, namesOf(RuntimeFilterInsertionsForInstance("blue")))

	// Fallback to LoadedPlugins when per-instance seam is unset.
	restoreLoaded := SetRuntimeLoadedPlugins(func() []string { return []string{"bgp-role", "bgp-rs"} })
	t.Cleanup(restoreLoaded)
	got, known := LoadedPluginsForInstance("red")
	require.True(t, known)
	assert.Equal(t, []string{"bgp-role", "bgp-rs"}, got)

	// Per-instance seam overrides fallback and remains callable after Seal.
	sealForTest(t)
	restorePerInst := SetRuntimeLoadedPluginsForInstance(func(instance string) []string {
		if instance == "red" {
			return []string{"bgp-role", "ext-red"}
		}
		return []string{"bgp-role"}
	})
	t.Cleanup(restorePerInst)

	redLoaded, redKnown := LoadedPluginsForInstance("red")
	require.True(t, redKnown)
	assert.Equal(t, []string{"bgp-role", "ext-red"}, redLoaded)

	defLoaded, defKnown := LoadedPluginsForInstance("default")
	require.True(t, defKnown)
	assert.Equal(t, []string{"bgp-role"}, defLoaded)
}
