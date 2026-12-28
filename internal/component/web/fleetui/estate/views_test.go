package estate

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/web/fleetui"
)

// hubTree answers a configuration with a bus hub block, and that block.
func hubTree() (tree, hub *config.Tree) {
	tree = config.NewTree()

	return tree, tree.GetOrCreateContainer("bus").GetOrCreateContainer("hub")
}

// TestTreeViewsOfTheConfiguration reads two tree views, written in an order
// that is not the one of their names.
//
// VALIDATES: the views and their levels stand in the order of the
// configuration. The answer is the caller's own, so a caller that changes it
// does not change the configuration.
// PREVENTS: a menu that sorts the operator's views, or a tree whose levels
// change places.
// MUTATION: reading the views with ListKeys, whose order is random.
func TestTreeViewsOfTheConfiguration(t *testing.T) {
	tree, hub := hubTree()
	want := []fleetui.TreeView{
		{Name: "customer", Title: "Customer, then site", Levels: []string{"customer", "site"}},
		{Name: "by-rack", Title: "Rack", Levels: []string{"rack"}},
	}
	for _, view := range want {
		entry := config.NewTree()
		entry.Set("title", view.Title)
		entry.SetSlice("level", view.Levels)
		hub.AddListEntry("tree-view", view.Name, entry)
	}

	views, err := declaredTreeViews(tree)
	require.NoError(t, err)
	assert.Equal(t, want, views)

	views[0].Levels[0] = "changed"
	again, err := declaredTreeViews(tree)
	require.NoError(t, err)
	assert.Equal(t, "customer", again[0].Levels[0])
}

// TestTreeViewsWithoutConfiguration asks for the views of a configuration that
// declares none, of a Ze that runs no configuration, and for no request.
//
// VALIDATES: a configuration without a view is an empty list. A Ze with no
// configuration and a question for no account are operator errors.
// PREVENTS: a page that says nothing is declared when nothing could be read.
// MUTATION: a nil configuration answered as an empty list.
func TestTreeViewsWithoutConfiguration(t *testing.T) {
	busAlone := config.NewTree()
	busAlone.GetOrCreateContainer("bus")
	hubAlone, _ := hubTree()
	for name, tree := range map[string]*config.Tree{"empty": config.NewTree(), "bus": busAlone, "hub": hubAlone} {
		views, err := declaredTreeViews(tree)
		require.NoError(t, err, name)
		assert.NotNil(t, views, name)
		assert.Empty(t, views, name)
	}

	views, err := declaredTreeViews(nil)
	assert.Contains(t, requireOperatorError(t, err).Problem(), "runs no configuration")
	assert.Nil(t, views)

	views, err = viewsPart{}.TreeViews(t.Context())
	require.ErrorIs(t, err, fleetui.ErrUnauthorized)
	assert.Nil(t, views)
}
