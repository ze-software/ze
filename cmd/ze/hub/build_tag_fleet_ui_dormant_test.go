// Design: ai/rules/plugins.md -- the fleet routes of a ze_fleet_ui build with no sample estate
//
//go:build ze_web && ze_fleet_ui && !ze_fleet_ui_sample

package hub

// VALIDATES: a real ze_fleet_ui build (./zem, or a ze built with the tag)
// mounts the fleet routes, because it links the estate part over the hub's own
// commands. The two routes that step the sample script stay dormant:
// startWebServer skips a route whose Enabled answers false.
// PREVENTS: a manager that links the fleet interface and serves no page of it,
// and one that offers the prototype controls over a real estate.

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFleetRoutesMountOnRealBuild(t *testing.T) {
	routes := registeredFleetRoutes()
	require.NotEmpty(t, routes, "this build links the fleet interface")

	var mounted, dormant []string
	for _, route := range routes {
		require.NotNil(t, route.Enabled, "the route %q carries no Enabled gate, so every build mounts it", route.Pattern)
		if route.Enabled() {
			mounted = append(mounted, route.Pattern)
			continue
		}
		dormant = append(dormant, route.Pattern)
	}

	require.Contains(t, mounted, "GET /fleet/")
	require.ElementsMatch(t, []string{"POST /fleet/prototype/step", "POST /fleet/prototype/hold"}, dormant,
		"every other route mounts, and these two step no real estate")
}
