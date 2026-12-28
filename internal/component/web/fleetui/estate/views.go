// Design: docs/architecture/fleet-interface.md -- the tree views of a hub
// Related: register.go -- registers the part
// Related: ../viewer.go -- the viewer, which answers the accepted configuration
// Related: ../yang/ze-fleet-ui-conf.yang -- the settings this file reads, and their bounds

package estate

import (
	"context"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/web/fleetui"
	"github.com/ze-software/ze/internal/core/opererr"
)

// viewsPart is the views part of a hub (fleetui.ViewsPart). It reads the tree
// views from the configuration the hub runs, at each question, so a commit shows
// with no apply step. It keeps no saved filter yet. Safe for concurrent use.
type viewsPart struct{}

// TreeViews answers the tree views the running configuration declares, in its
// order. With no running configuration it answers an operator error.
func (viewsPart) TreeViews(ctx context.Context) ([]fleetui.TreeView, error) {
	viewer, err := fleetui.ViewerOf(ctx)
	if err != nil {
		return nil, err
	}

	return declaredTreeViews(viewer.AcceptedConfig())
}

// declaredTreeViews reads the tree views under bus hub. The bounds, the title
// and the levels are not checked again: the module of the settings carries them,
// and no configuration that breaks one is accepted.
func declaredTreeViews(tree *config.Tree) ([]fleetui.TreeView, error) {
	if tree == nil {
		return nil, noRunningConfiguration()
	}

	declared := []fleetui.TreeView{}
	bus := tree.GetContainer("bus")
	if bus == nil {
		return declared, nil
	}
	hub := bus.GetContainer("hub")
	if hub == nil {
		return declared, nil
	}
	for _, entry := range hub.GetListOrdered("tree-view") {
		title, _ := entry.Value.Get("title")
		declared = append(declared, fleetui.TreeView{
			Name: entry.Key, Title: title, Levels: entry.Value.GetSlice("level"),
		})
	}

	return declared, nil
}

// SavedFilters answers that this hub keeps no saved filter yet, and never an
// empty list, which would say that the account saved none.
func (viewsPart) SavedFilters(context.Context) ([]fleetui.SavedFilter, error) {
	return nil, savedFiltersNotKept()
}

// SaveFilter saves nothing and says so.
func (viewsPart) SaveFilter(context.Context, string, string) error {
	return savedFiltersNotKept()
}

// RemoveFilter removes nothing and says so.
func (viewsPart) RemoveFilter(context.Context, string) error {
	return savedFiltersNotKept()
}

// SetDefaultFilter changes nothing and says so.
func (viewsPart) SetDefaultFilter(context.Context, string) error {
	return savedFiltersNotKept()
}

// noRunningConfiguration is the refusal of a Ze that has accepted no
// configuration, as one started with ze start --web-only.
func noRunningConfiguration() error {
	return opererr.New("This Ze runs no configuration, so its tree views cannot be read.",
		"The tree views are declared under bus hub in the running configuration. The built-in views still work.",
		"ze start --web 3443")
}

// savedFiltersNotKept is the refusal of every question about a saved filter.
func savedFiltersNotKept() error {
	return opererr.Wrap(fleetui.ErrPartNotAvailable, "Saved filters are not available on this hub yet.",
		"This release keeps no filter for an account, so there is none to show and nothing was saved.",
		"type the filter in the devices table, then bookmark the page: its address holds the filter")
}
