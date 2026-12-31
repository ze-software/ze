// Design: docs/architecture/fleet-interface.md -- the settings of the fleet interface in a build without it
// Related: fleet_ui_bounds_test.go -- the same settings in a build with the fleet interface
//
//go:build ze_web && !ze_fleet_ui

package hub

import (
	"testing"

	"github.com/stretchr/testify/require"

	zeconfig "github.com/ze-software/ze/internal/component/config"
)

// TestTreeViewRefusedWithoutFleetUI loads a hub configuration with a tree view,
// then the same one without it.
//
// VALIDATES: A-4. A build without the fleet interface refuses the setting and
// names it, and accepts the rest of the hub configuration.
// PREVENTS: a default ze that accepts settings no page of it reads.
// MUTATION: a file of the default build that imports fleetui/yang.
func TestTreeViewRefusedWithoutFleetUI(t *testing.T) {
	const opening, server, closing = "bus { hub {\n",
		"server local { ip 127.0.0.1; port 14501; secret \"local-plugin-secret-of-32-characters\"; }\n", "} }\n"

	_, err := zeconfig.LoadConfig(opening+server+closing, "config.conf", nil)
	require.NoError(t, err)

	_, err = zeconfig.LoadConfig(opening+server+
		"tree-view customer { title \"Customer\"; level [ customer ]; }\n"+closing, "config.conf", nil)
	require.ErrorContains(t, err, "tree-view")

	_, err = zeconfig.LoadConfig(opening+server+
		"live-streams 16;\n"+closing, "config.conf", nil)
	require.ErrorContains(t, err, "live-streams")
}
