// Design: docs/architecture/fleet-interface.md -- the bounds of the fleet interface against those of the hub
// Related: fleet_ui_absent_test.go -- the same settings in a build without the fleet interface
//
//go:build ze_web && ze_fleet_ui

package hub

import (
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	zePlugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/web/fleetui"
)

// TestFleetDevicesMaxAgreesWithManagedClientsMax compares the two bounds, which
// two packages declare because neither imports the other.
//
// VALIDATES: AC-10. A hub at its maximum of declared devices still has fleet
// pages.
// PREVENTS: one bound raised without the other, so that a configuration the hub
// accepts makes every fleet page fail.
func TestFleetDevicesMaxAgreesWithManagedClientsMax(t *testing.T) {
	assert.Equal(t, zePlugin.ManagedClientsMax, fleetui.DevicesMax)
}

// treeViewSettings writes one tree view with count levels, level-0 and on.
func treeViewSettings(name string, count int) string {
	levels := make([]string, 0, count)
	for index := range count {
		levels = append(levels, "level-"+strconv.Itoa(index))
	}

	return "tree-view " + name + ` { title "A view"; level [ ` + strings.Join(levels, " ") + " ]; }\n"
}

// loadTreeViews loads a hub configuration that holds settings under bus hub.
func loadTreeViews(settings string) (*zeconfig.LoadConfigResult, error) {
	return zeconfig.LoadConfig("bus { hub {\n"+settings+"} }\n", "config.conf", nil)
}

// TestTreeViewSchemaOnlyInFleetBuild loads a hub configuration with one tree
// view, through the loader of a start and of a commit.
//
// VALIDATES: A-4. A build with the fleet interface accepts bus hub tree-view and
// holds the title and the levels in the order written.
// TestTreeViewRefusedWithoutFleetUI is the other half.
// PREVENTS: a fleet build whose module is linked by no file, so that it refuses
// its own settings.
// MUTATION: register_fleet_ui.go without the import of fleetui/yang.
func TestTreeViewSchemaOnlyInFleetBuild(t *testing.T) {
	loaded, err := loadTreeViews("tree-view customer { title \"Customer, then site\"; level [ customer site ]; }\n")
	require.NoError(t, err)

	views := loaded.Tree.GetContainer("bus").GetContainer("hub").GetListOrdered("tree-view")
	require.Len(t, views, 1)
	assert.Equal(t, "customer", views[0].Key)
	title, held := views[0].Value.Get("title")
	assert.True(t, held)
	assert.Equal(t, "Customer, then site", title)
	assert.Equal(t, []string{"customer", "site"}, views[0].Value.GetSlice("level"))
}

// TestTreeViewBounds loads the last count and the last text each setting
// accepts, and the first it does not.
//
// VALIDATES: the module and the pages have the same bounds: TreeViewsMax views,
// and 1 to TreeLevelsMax levels. A view needs a title, and a name and a level
// have the form of a label key.
// PREVENTS: an accepted view that fails every page that opens it.
// MUTATION: another max-elements or length in ze-fleet-ui-conf.yang, or
// another TreeViewsMax or TreeLevelsMax.
func TestTreeViewBounds(t *testing.T) {
	views := func(count int) string {
		var settings strings.Builder
		for index := range count {
			settings.WriteString(treeViewSettings("view-"+strconv.Itoa(index), 1))
		}

		return settings.String()
	}
	titled := func(title string) string {
		return "tree-view customer { title \"" + title + "\"; level [ site ]; }\n"
	}
	limit := func(bound int) string { return "maximum " + strconv.Itoa(bound) }

	for _, tc := range []struct {
		name     string
		settings string
		// refused is a part of the refusal, or empty for an accepted text.
		refused string
	}{
		{"the most views", views(fleetui.TreeViewsMax), ""},
		{"one view more", views(fleetui.TreeViewsMax + 1), limit(fleetui.TreeViewsMax)},
		{"one level", treeViewSettings("customer", 1), ""},
		{"the most levels", treeViewSettings("customer", fleetui.TreeLevelsMax), ""},
		{"one level more", treeViewSettings("customer", fleetui.TreeLevelsMax+1), limit(fleetui.TreeLevelsMax)},
		{"no level", "tree-view customer { title \"Customer\"; }\n", "level"},
		{"no title", "tree-view customer { level [ site ]; }\n", "title"},
		{"the longest title", titled(strings.Repeat("a", 64)), ""},
		{"a longer title", titled(strings.Repeat("a", 65)), "outside the accepted length (65 characters)"},
		{"a blank title", titled(" "), `" " is not in the accepted format`},
		{"the longest name", treeViewSettings(strings.Repeat("a", 63), 1), ""},
		{"a longer name", treeViewSettings(strings.Repeat("a", 64), 1), "outside the accepted length (64 characters)"},
		{"a name that is no key", treeViewSettings("Customer", 1), `"Customer" is not in the accepted format`},
		{"a level that is no key", "tree-view customer { title \"Customer\"; level [ Site ]; }\n", `"Site" is not in the accepted format`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := loadTreeViews(tc.settings)
			if tc.refused == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tc.refused)
		})
	}
}
