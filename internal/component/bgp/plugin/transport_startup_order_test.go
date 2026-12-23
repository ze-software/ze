// Design: docs/architecture/plugin/plugin-system.md -- selected provider ordering
// Related: register.go -- BGP starts its listeners during Configure

package plugin

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/registry"
)

// TestBGPStartupPlannerWaitsForSelectedInterfaces drives the actual registration
// through the startup tier planner. Every Configure in a tier may run before
// any other one completes, so the selected provider must finish an earlier
// tier. A BGP-only selection must still start without activating that provider.
func TestBGPStartupPlannerWaitsForSelectedInterfaces(t *testing.T) {
	require.NotNil(t, registry.Lookup(pluginNameBGP))
	for _, selected := range []bool{false, true} {
		t.Run(fmt.Sprintf("interface-selected=%v", selected), func(t *testing.T) {
			names := []string{pluginNameBGP}
			if selected {
				names = append(names, "interface")
			}
			tiers, err := registry.TopologicalTiers(names, nil)
			require.NoError(t, err)
			providerReady := false
			bgpStarts := 0
			for _, tier := range tiers {
				for _, name := range tier {
					if name != pluginNameBGP {
						continue
					}
					if selected {
						require.True(t, providerReady, "BGP Configure can bind only after the selected interface provider has completed")
					}
					bgpStarts++
				}
				// Publication occurs only when the whole tier has completed.
				for _, name := range tier {
					if name == "interface" {
						providerReady = true
					}
				}
			}
			assert.Equal(t, 1, bgpStarts)
			assert.Equal(t, selected, providerReady, "an absent order-only target is not loaded")
		})
	}
}

// TestBGPStartupPlannerWaitsForASelectedFirewall drives the actual BGP
// registration through dependency resolution and the startup tier planner,
// alone and beside a selected firewall plugin.
//
// VALIDATES: a selected firewall plugin completes in an earlier tier than BGP,
// and BGP alone selects no firewall plugin.
// PREVENTS: BGP publishing the GTSM filter in its Configure before the firewall
// plugin has loaded the configured backend, so that the default one gets the
// rules, and a BGP-only configuration starting a firewall nobody asked for.
func TestBGPStartupPlannerWaitsForASelectedFirewall(t *testing.T) {
	require.NotNil(t, registry.Lookup(pluginNameBGP))

	tiers, err := registry.TopologicalTiers([]string{pluginNameBGP, "firewall"}, nil)
	require.NoError(t, err)
	require.Equal(t, [][]string{{"firewall"}, {pluginNameBGP}}, tiers)

	noNeedHolds := func(string, registry.ConfigNeed) bool { return false }
	selected, err := registry.ResolveDependencies([]string{pluginNameBGP}, nil, noNeedHolds)
	require.NoError(t, err)
	assert.NotContains(t, selected, "firewall", "the order edge loaded the firewall plugin")
}
