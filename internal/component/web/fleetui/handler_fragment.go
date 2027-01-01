// Design: docs/architecture/fleet-interface.md -- the fragment handler and the fragments of the shell's own regions
// Related: pages.go -- the fragment registry
// Related: handler_shell.go -- the page handler, whose regions these fragments refresh
// Related: handler_tree.go, handler_search.go -- the tree and the search fragments
//
// A fragment is the inside of one region of a page, fetched on its own:
// /fleet/fragment/<name>/<page path>, with the page's view parameters. The
// shell registers one per region it owns, and a page family registers its
// own the same way. A fragment that fails answers the state that matches the
// failure, under a success status, so the region shows the state.

package fleetui

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"unicode/utf8"

	"github.com/a-h/templ"

	"github.com/ze-software/ze/internal/component/web"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// The names of the fragments the shell registers for its own regions.
const (
	// fragmentTree is the tree, narrowed by the filter text its item holds.
	fragmentTree = "tree"
	// fragmentTreeBranch is the rows under the tree row its item names.
	fragmentTreeBranch = "tree-branch"
	// fragmentObject is the object header, the breadcrumb and the tab row.
	fragmentObject = "object"
	// fragmentContent is the tab's content.
	fragmentContent = "content"
	// fragmentPanel is the side panel's content.
	fragmentPanel = "panel"
	// SidePanelFragment is the whole side panel region, which an eye control
	// and the panel's close control swap in alone (PanelLink). The
	// demonstration's tour names it to record those controls as they send.
	SidePanelFragment = "side-panel"
	// fragmentTasks is the task panel.
	fragmentTasks = "tasks"
	// fragmentHeader is the Tasks button of the header, with its counts.
	fragmentHeader = "header"
	// fragmentSearch is what the header search found for its item.
	fragmentSearch = "search"
)

// fragmentItemMax is the longest item a fragment address may carry. It is the
// length a filter may have, which is the longest text an item holds.
const fragmentItemMax = FilterLengthMax

// registerShellFragments registers the fragments of the regions the shell
// owns. register.go calls it from init().
func registerShellFragments() {
	MustRegisterFragment(fragmentTree, FragmentMarkup, treeFragment)
	MustRegisterFragment(fragmentTreeBranch, FragmentMarkup, treeBranchFragment)
	MustRegisterFragment(fragmentObject, FragmentMarkup, objectFragment)
	MustRegisterFragment(fragmentContent, FragmentMarkup, contentFragment)
	MustRegisterFragment(fragmentPanel, FragmentMarkup, panelFragment)
	MustRegisterFragment(SidePanelFragment, FragmentMarkup, sidePanelFragment)
	MustRegisterFragment(fragmentTasks, FragmentMarkup, tasksFragment)
	MustRegisterFragment(fragmentHeader, FragmentMarkup, headerFragment)
	MustRegisterFragment(fragmentSearch, FragmentMarkup, searchFragment)
}

// fragmentUnknown is the refusal for a fragment name nothing registered.
func fragmentUnknown(name string) error {
	problem := textbuf.New().Str("The fleet interface has no fragment named ").Quoted(name).Str(".").Slice()

	return opererr.Wrap(ErrAddressUnknown, problem,
		"The address asks for a part of a page that does not exist, so there is nothing to answer.",
		"open "+fleetPath)
}

// itemTooLong is the refusal for a fragment address whose item is longer
// than fragmentItemMax.
func itemTooLong() error {
	return opererr.New("The text sent with this request is too long.",
		"A filter or a search text longer than "+textbuf.StringInt(fragmentItemMax)+" characters is not read, so nothing was searched.",
		"shorten the text to "+textbuf.StringInt(fragmentItemMax)+" characters or fewer")
}

// serveFragment answers one fragment address.
func (handler *fleetHandler) serveFragment(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	fragment, err := ParseFragment(r.URL)
	if err != nil {
		answerRefusal(w, err, http.StatusNotFound)
		return
	}

	fragments := handler.fragments
	if fragments == nil {
		fragments = &registeredFragments
	}
	entry, held := fragments.lookup(fragment.Name)
	if !held {
		answerRefusal(w, fragmentUnknown(fragment.Name), http.StatusNotFound)
		return
	}

	if utf8.RuneCountInString(fragment.Item) > fragmentItemMax {
		answerRefusal(w, itemTooLong(), http.StatusBadRequest)
		return
	}

	ctx = withPageInHand(ctx, fragment.Page)

	request, err := NewPageRequest(ctx, handler.source, fragment.Page, web.GetUsernameFromRequest(r))
	if err != nil {
		answerRefusal(w, err, refusalStatus(err))
		return
	}
	request.pages = handler.pages
	request.treeOpen = treeOpenKeys(r.URL.Query())

	component, err := entry.build(ctx, request, fragment.Item)
	if err != nil {
		component = failureHero(request, err)
	}
	if component == nil {
		component = failureHero(request, builtNothing())
	}

	renderAnswer(ctx, w, http.StatusOK, component)
}

// jsonData is a fragment answer that is data rather than markup: the
// fragment handler serves it as JSON, which a script reads with
// fetch().json().
type jsonData interface {
	templ.Component
	// answersJSON marks the answer; it does nothing.
	answersJSON()
}

// jsonAnswer is the jsonData of one value. Its Render writes the value as
// JSON.
type jsonAnswer[T any] struct {
	data T
}

func (jsonAnswer[T]) answersJSON() {}

// Render writes the value as JSON.
func (answer jsonAnswer[T]) Render(_ context.Context, w io.Writer) error {
	body, err := json.Marshal(answer.data)
	if err != nil {
		return err
	}
	_, err = w.Write(body)

	return err
}

// fragmentJSON answers data as a fragment that is served as JSON under
// application/json, for a fragment a script reads rather than swaps.
func fragmentJSON[T any](data T) templ.Component {
	return jsonAnswer[T]{data: data}
}

// objectFragment answers the object header, the breadcrumb and the tab row
// of the page.
func objectFragment(_ context.Context, request *PageRequest, _ string) (templ.Component, error) {
	return objectRegion(describePage(request).main), nil
}

// contentFragment answers the content of the page's tab.
func contentFragment(ctx context.Context, request *PageRequest, _ string) (templ.Component, error) {
	return resolvePage(ctx, request).content, nil
}

// panelFragment answers the side panel's content: the details of the row the
// address names, or the sentence a panel with no row shows.
func panelFragment(ctx context.Context, request *PageRequest, _ string) (templ.Component, error) {
	address := request.Address

	page, built := request.pages.lookup(address.Kind, address.Tab)
	if !built {
		return notBuiltHero(request), nil
	}
	if page.SidePanel == nil {
		return panelEmpty(), nil
	}
	if address.View.Row == "" {
		return panelEmpty(), nil
	}

	side, _ := buildRegion(ctx, request, page.SidePanel)

	return side, nil
}

// sidePanelFragment answers the side panel region of the page, as the whole
// page draws it: open on the row the address names, the sentence of a panel
// with no row otherwise, and hidden for a page with no side panel. The answer
// replaces the region on the page, so opening or closing a row asks for
// neither the content nor the regions around it.
func sidePanelFragment(ctx context.Context, request *PageRequest, _ string) (templ.Component, error) {
	address := request.Address

	page, built := request.pages.lookup(address.Kind, address.Tab)
	if !built {
		return sidePanel(SidePanelView{PageAddress: address.String()}, nil, false), nil
	}

	view, side := sidePanelOf(ctx, request, page)
	view.PageAddress = address.String()

	return sidePanel(view, side, false), nil
}

// tasksFragment answers the task panel: as a page first draws it for an
// empty item, and shown on the tab the item names otherwise. The answer is
// the whole panel, which replaces the one on the page.
func tasksFragment(ctx context.Context, request *PageRequest, item string) (templ.Component, error) {
	view, err := taskPanelItem(ctx, request, item)
	if err != nil {
		return nil, err
	}

	return TaskPanel(view), nil
}

// headerFragment answers the Tasks button of the header.
func headerFragment(_ context.Context, request *PageRequest, _ string) (templ.Component, error) {
	return headerTasks(headerTasksView(request)), nil
}
