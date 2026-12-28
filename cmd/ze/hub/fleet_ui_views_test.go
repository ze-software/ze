// Design: docs/architecture/fleet-interface.md -- the tree views of a hub, from a reload to a page
// Related: fleet_ui_declared_test.go -- the running web server this test asks
// Related: fleet_ui_estate_test.go -- the registry the pages read
//
//go:build ze_web && ze_fleet_ui && !ze_fleet_ui_sample

package hub

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestTreeViewCommitReachesNextPage opens pages of one running web server
// before and after a reload that adds a tree view and nothing else. It is not
// beside TestTreeViewBounds, because the sample build answers its own views.
//
// VALIDATES: A-5. The next page lists the view in its menu and groups the
// devices by it, with no restart.
// PREVENTS: a view that shows only after a restart, or on no page.
// MUTATION: startWebServer leaving AcceptedConfig out of the route
// dependencies, or giving a reader that answers the tree of the start.
func TestTreeViewCommitReachesNextPage(t *testing.T) {
	const (
		title = "By rack"
		page  = fleetDevicesPage + "?view=by-rack"
		// selected marks the tree the page shows.
		selected = `data-fleet-view="by-rack"`
	)
	startFleetRegistry(t)
	previous := acceptedConfigTree.Load()
	t.Cleanup(func() { acceptedConfigTree.Store(previous) })

	reloads, _ := newReloadValidationServer(t)
	configPath := filepath.Join(t.TempDir(), "router.conf")
	store := newTestFileStore(t, configPath)
	require.NoError(t, reloadThroughDisk(t, reloads, store, configPath, fleetDeclaresEdge))

	web := startFleetWeb(t)
	open := func(target string) string {
		_, _, body := web.ask(t, &fleetAsk{method: http.MethodGet, path: target})

		return body
	}

	before := open(fleetDevicesPage)
	require.Contains(t, before, fleetScopeDeviceEdge)
	assert.NotContains(t, before, title)
	assert.NotContains(t, open(page), selected)

	declared := strings.Replace(fleetDeclaresEdge, "bus { hub {",
		"bus { hub {\n\ttree-view by-rack { title \""+title+"\"; level [ rack ]; }", 1)
	require.NoError(t, reloadThroughDisk(t, reloads, store, configPath, declared))

	assert.Contains(t, open(fleetDevicesPage), title, "the menu lists the view")
	grouped := open(page)
	assert.Contains(t, grouped, selected)
	assert.Contains(t, grouped, "(no rack)", "no device has the label, so the tree says so")
}
