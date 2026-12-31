// Design: docs/architecture/fleet-interface.md -- the fleet page handler: an address resolved to a page inside the shell
// Related: shell.templ -- the markup this handler renders
// Related: pages.go -- the page registry and PageRequest
// Related: shell_view.go -- the views this handler fills
// Related: shell_states.go -- the states a page shows in place of content
// Related: handler_fragment.go -- the handler of the fragments of a page
// Related: register.go -- the routes that reach these handlers

package fleetui

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/a-h/templ"

	"github.com/ze-software/ze/internal/component/web"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// The addresses the fleet interface is served at. Every fleet route sits under
// fleetPath, which no other web route uses.
const (
	fleetPath       = "/fleet/"
	fleetAssetsPath = "/fleet/assets/"
	stepPath        = fleetPath + "prototype/step"
	holdPath        = fleetPath + "prototype/hold"
)

// The request headers htmx sends, and the values the page handler reads. A
// request htmx makes for a part of the page is answered with the regions that
// change, and every other request with the whole shell. HX-Current-URL is the
// address of the page the request leaves, which says whether the sidebar
// changes.
const (
	headerHTMXRequest    = "HX-Request"
	headerHTMXType       = "HX-Request-Type"
	headerHTMXRestore    = "HX-History-Restore-Request"
	headerHTMXCurrent    = "HX-Current-URL"
	headerHTMXPushURL    = "HX-Push-Url"
	headerHTMXReplaceURL = "HX-Replace-Url"
	htmxTrue             = "true"
	htmxPartial          = "partial"
)

// assetsFS holds the fleet styles and scripts. The package embeds its own, so
// a build without the fleet package carries none of them.
//
//go:embed assets
var assetsFS embed.FS

// pageOutcome is what one address resolved to: the status of the answer, the
// main pane around the content, and the two components the page supplied.
type pageOutcome struct {
	status  int
	title   string
	main    MainView
	panel   SidePanelView
	content templ.Component
	// side is the side panel's content. It is set only while panel.Open.
	side templ.Component
	// selects is false for an address that names no page or no object, so
	// no row of the tree is marked.
	selects bool
}

// fleetHandler answers the pages and the fragments of the fleet interface
// from one source. It holds no state of its own, so it is safe for
// concurrent use.
type fleetHandler struct {
	source *Parts
	// pages is the registry an address is resolved in.
	pages *pageRegistry
	// fragments is the registry a fragment address is resolved in.
	fragments *fragmentRegistry
}

// newFleetHandler builds the handler over source and the page registry of
// this build. It takes the source itself, so it cannot be built before one
// is registered.
func newFleetHandler(source *Parts) *fleetHandler {
	return &fleetHandler{source: source, pages: &registeredPages, fragments: &registeredFragments}
}

// answerRefusal writes an operator error as the whole answer, for a request
// the shell cannot be drawn for. An error that is not an operator error yet
// is wrapped, so the answer always ends with a fix.
func answerRefusal(w http.ResponseWriter, err error, status int) {
	var refusal *opererr.Error
	if !errors.As(err, &refusal) {
		refusal = opererr.Wrap(err, "The fleet interface could not answer the request.",
			"The request failed before a page could be built, so there is nothing to show.",
			"ze show doctor")
	}

	http.Error(w, refusal.Error(), status)
}

// renderAnswer renders component to memory first, so a failed render answers
// an error instead of half a page under a success status.
func renderAnswer(ctx context.Context, w http.ResponseWriter, status int, component templ.Component) {
	var page bytes.Buffer
	if err := component.Render(ctx, &page); err != nil {
		countFleetRenderFailure()
		refusal := opererr.Wrap(err, "The fleet page could not be rendered.",
			"The estate was read, but its page failed to build, so nothing can be shown.",
			"ze show doctor")
		http.Error(w, refusal.Error(), http.StatusInternalServerError)

		return
	}

	contentType := "text/html; charset=utf-8"
	if _, data := component.(jsonData); data {
		contentType = "application/json"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Vary", headerHTMXRequest)
	w.WriteHeader(status)
	w.Write(page.Bytes()) //nolint:errcheck // the answer is committed; a failed write means the browser left
}

// asksPart reports whether htmx asked for the page to swap it into the
// content region, which a navigation link does. A plain request, and the
// request htmx makes to restore a page from history, want the whole shell.
func asksPart(r *http.Request) bool {
	if r.Header.Get(headerHTMXRequest) != htmxTrue {
		return false
	}
	if r.Header.Get(headerHTMXRestore) == htmxTrue {
		return false
	}

	return r.Header.Get(headerHTMXType) == htmxPartial
}

// keepsSidebar reports whether the page the request leaves, which htmx names
// in HX-Current-URL, shows the sidebar the target page would draw: the same
// object under the same tree view, so the tree selects the same row and holds
// the same branches. The administration is never kept, since its list marks
// the page in hand. A request that names no page it leaves, or one that does
// not parse, keeps nothing.
func keepsSidebar(r *http.Request, target Address) bool {
	current := r.Header.Get(headerHTMXCurrent)
	if current == "" {
		return false
	}
	left, err := url.Parse(current)
	if err != nil {
		return false
	}
	shown, err := ParseAddress(left)
	if err != nil {
		return false
	}
	if target.Kind == ObjectAdmin {
		return false
	}

	return shown.Kind == target.Kind && shown.Device == target.Device &&
		slices.Equal(shown.Group, target.Group) && shown.View.TreeView == target.View.TreeView
}

// samePage reports whether two addresses name the same object and tab.
func samePage(a, b Address) bool {
	return a.Kind == b.Kind && a.Tab == b.Tab && a.Device == b.Device && slices.Equal(a.Group, b.Group)
}

// carryPreviousView fills PrevFilter and PrevSort on address from HX-Current-URL
// when they stay on the same page and the query did not carry them explicitly.
func carryPreviousView(r *http.Request, address *Address) {
	query := r.URL.Query()
	if query.Has(paramPrevFilter) && query.Has(paramPrevSort) {
		return
	}

	current := r.Header.Get(headerHTMXCurrent)
	if current == "" {
		return
	}
	left, err := url.Parse(current)
	if err != nil {
		return
	}
	shown, err := ParseAddress(left)
	if err != nil {
		return
	}
	if !samePage(shown, *address) {
		return
	}

	if !query.Has(paramPrevFilter) && address.View.PrevFilter == "" {
		address.View.PrevFilter = shown.View.Filter
	}
	if !query.Has(paramPrevSort) && address.View.PrevSort == (SortSpec{}) {
		address.View.PrevSort = shown.View.Sort
	}
}

// pageInHandKey is the context key of the page an answer draws, which a
// side panel control compares its address with (panelLink).
type pageInHandKey struct{}

// withPageInHand answers ctx carrying page as the page the answer draws. The
// page and the fragment handlers set it before they build anything.
func withPageInHand(ctx context.Context, page Address) context.Context {
	return context.WithValue(ctx, pageInHandKey{}, page)
}

// panelLink answers the side panel control for href, an address
// Address.String wrote. When href is an address of the page the answer draws,
// the control asks for that address's side panel fragment; for another page,
// and for an answer drawn outside a request, it is a navigation.
func panelLink(ctx context.Context, href, row, name string, current bool) PanelLinkView {
	link := PanelLinkView{Href: href, Row: row, Name: name, Current: current}

	page, drawn := ctx.Value(pageInHandKey{}).(Address)
	if !drawn {
		return link
	}
	path, query, queried := strings.Cut(href, "?")
	if path != page.Path() {
		return link
	}

	// The fragment spells the page out, the estate dashboard's included, so
	// it names the page by its object path and keeps the query of href.
	link.Panel = fragmentBase + SidePanelFragment + "/" + page.objectPath()
	if queried {
		link.Panel += "?" + query
	}

	return link
}

// ServeHTTP answers one page address. An address that names no page, no
// group or no device answers the not-found state inside the shell, with
// status 404.
func (handler *fleetHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	address, addressErr := ParseAddress(r.URL)
	if addressErr != nil {
		// The shell is still drawn, around the estate, so the operator
		// keeps the tree and the header to leave the dead address by.
		address = Address{Kind: ObjectEstate, Tab: TabDashboard, View: ParseViewParams(r.URL.Query())}
	} else {
		carryPreviousView(r, &address)
	}
	ctx = withPageInHand(ctx, address)

	request, err := NewPageRequest(ctx, handler.source, address, web.GetUsernameFromRequest(r))
	if err != nil {
		answerRefusal(w, err, refusalStatus(err))
		return
	}
	request.pages = handler.pages
	if addressErr == nil {
		request.filterExplicit = r.URL.Query().Has(paramFilter)
	}

	var outcome *pageOutcome
	if addressErr == nil {
		outcome = resolvePage(ctx, request)
	} else {
		outcome = refusedOutcome(request, addressErr, http.StatusNotFound)
	}

	view, err := shellView(ctx, request, outcome, r.URL)
	if err != nil {
		answerRefusal(w, err, http.StatusInternalServerError)
		return
	}

	if asksPart(r) {
		// A navigation that stays on its object, to another tab, sort, page,
		// filter or range, cannot change the sidebar, so it is not sent.
		sidebar := addressErr != nil || !outcome.selects || !keepsSidebar(r, address)
		if addressErr == nil && outcome.selects {
			query := r.URL.Query()
			if request.replaceURL && request.resolvedAddress != nil {
				w.Header().Set(headerHTMXReplaceURL, request.resolvedAddress.String())
			} else if query.Has(paramPrevFilter) || query.Has(paramPrevSort) {
				w.Header().Set(headerHTMXPushURL, address.String())
			}
		}
		renderAnswer(ctx, w, outcome.status, pageUpdate(view, outcome.content, outcome.side, sidebar))
		return
	}

	renderAnswer(ctx, w, outcome.status, Shell(view, outcome.content, outcome.side))
}

// shellView fills the whole shell around one outcome. target is the address
// the browser asked for, which the content region carries as the page in hand.
func shellView(ctx context.Context, request *PageRequest, outcome *pageOutcome, target *url.URL) (ShellView, error) {
	sidebar, err := sidebarView(request, outcome.selects)
	if err != nil {
		return ShellView{}, err
	}

	main := outcome.main
	main.Title = outcome.title + titleSeparator + productName
	// The page in hand is the address the browser asked for, exactly as it
	// asked: the script used to read it from the location, and an explicit
	// view that equals the default stays in it. When a refused filter or sort
	// kept an earlier valid view, or transient previous-view parameters were
	// posted by a form, the region carries the canonical valid address.
	main.PagePath = target.EscapedPath()
	main.PageAddress = target.RequestURI()
	if request.resolvedAddress != nil {
		main.PageAddress = request.resolvedAddress.String()
	} else if outcome.selects && (target.Query().Has(paramPrevFilter) || target.Query().Has(paramPrevSort)) {
		main.PageAddress = request.Address.String()
	}
	// A hub with no event part has no stream to open. With the address the
	// script would say that the updates stopped and offer a Reconnect that can
	// never work. A part that fails keeps it: its updates did stop.
	if outcome.selects && request.Source.EventPart != nil {
		main.EventsURL = EventsPath
	}
	panel := outcome.panel
	panel.PageAddress = main.PageAddress

	return ShellView{
		Header:  headerView(request),
		Sidebar: sidebar,
		Main:    main,
		Panel:   panel,
		Tasks:   taskPanelView(ctx, request),
		Pending: pendingBarView(ctx, request),
	}, nil
}

// pendingBarView asks LabelEditPart for the viewer's pending change count.
// Without the part, or when the viewer cannot commit, no bar is drawn; an
// editor read error surfaces explicitly in the bar instead of reading zero.
func pendingBarView(ctx context.Context, request *PageRequest) PendingBarView {
	if request.Source.LabelEditPart == nil {
		return PendingBarView{}
	}

	count, err := request.Source.LabelEditPart.PendingChanges(ctx)
	if errors.Is(err, ErrUnauthorized) {
		return PendingBarView{}
	}
	if err != nil {
		return PendingBarView{Visible: true, Error: err.Error()}
	}
	if count <= 0 {
		return PendingBarView{}
	}

	word := "pending configuration changes"
	if count == 1 {
		word = "pending configuration change"
	}

	return PendingBarView{
		Visible:      true,
		Count:        count,
		Message:      textbuf.New().Int(int64(count)).Byte(' ').Str(word).Byte('.').Slice(),
		ReviewAction: ActionAddress(labelReviewActionName, estateAddress(request)),
	}
}

// refusedOutcome is the outcome of an address the shell cannot show an
// object for: the state that matches err in place of the content, under a
// header that names no object. err MUST be non-nil.
func refusedOutcome(request *PageRequest, err error, status int) *pageOutcome {
	return &pageOutcome{
		status: status,
		title:  notFoundTitle,
		main: MainView{
			Object: ObjectHeaderView{Icon: ObjectIconView{Icon: iconAlert}, Name: Own(notFoundTitle)},
			Crumbs: []CrumbView{estateCrumb(request)},
		},
		content: failureHero(request, err),
	}
}

// describeObject fills the object header and the breadcrumb of the object the
// request names. The estate has no breadcrumb. It refuses a group no device is in and a device the estate
// does not hold, with the data layer's own error.
func describeObject(request *PageRequest) (ObjectHeaderView, []CrumbView, error) {
	address := request.Address
	views := request.Snapshot.Views
	degradedAlarms, degradedNote := alarmsDegraded(request)

	switch address.Kind {
	case ObjectEstate:
		name := request.Snapshot.Estate.Name
		header := ObjectHeaderView{
			Icon:               ObjectIconView{Icon: iconEstate},
			Name:               Own(name),
			AlarmsDegraded:     degradedAlarms,
			AlarmsDegradedNote: degradedNote,
		}

		// The estate is the root: a breadcrumb would only repeat the name the
		// object header shows directly above it, so it has none.
		return header, nil, nil

	case ObjectGroup:
		members, err := GroupDevices(views, address.Group)
		if err != nil {
			// A group whose members nobody can tell keeps its header and its tabs.
			// Each builder of its content is refused the members, and draws the
			// state of the part.
			if !errors.Is(err, errGroupUntold) {
				return ObjectHeaderView{}, nil, err
			}
		}

		header := ObjectHeaderView{
			Icon:               ObjectIconView{Icon: iconGroup},
			Name:               groupTitle(views, address.Group[len(address.Group)-1]),
			AlarmsDegraded:     degradedAlarms,
			AlarmsDegradedNote: degradedNote,
		}
		for index := range members {
			if members[index].busy() {
				header.Busy = true
			}
		}

		crumbs := append([]CrumbView{estateCrumb(request)}, groupCrumbs(request, address.Group, true)...)

		return header, crumbs, nil

	case ObjectDevice:
		view, err := FindDevice(views, address.Device)
		if err != nil {
			return ObjectHeaderView{}, nil, err
		}

		header := ObjectHeaderView{
			Icon:               ObjectIconView{Icon: iconDevice, Status: DisplayStatus(view.State), Marked: true},
			Name:               Own(view.Device.Name),
			Stated:             true,
			State:              view.State,
			Busy:               view.busy(),
			AlarmsDegraded:     degradedAlarms,
			AlarmsDegradedNote: degradedNote,
		}

		crumbs := append([]CrumbView{estateCrumb(request)}, groupCrumbs(request, devicePath(request, view), false)...)
		crumbs = append(crumbs, CrumbView{
			Title: Own(view.Device.Name), Href: deviceAddress(request, view.Device.Name).String(), Current: true,
		})

		return header, crumbs, nil

	case ObjectTasks:
		header := ObjectHeaderView{Icon: ObjectIconView{Icon: iconTasks}, Name: Own(tasksTitle)}
		crumbs := []CrumbView{estateCrumb(request), {Title: Own(tasksTitle), Href: address.Path(), Current: true}}

		return header, crumbs, nil

	case ObjectAdmin:
		header := ObjectHeaderView{Icon: ObjectIconView{Icon: iconAdmin}, Name: Own(adminTitle)}
		crumbs := []CrumbView{
			estateCrumb(request),
			{Title: Own(adminTitle), Href: address.Path()},
			{Title: Own(tabTitle(address)), Href: address.Path(), Current: true},
		}

		return header, crumbs, nil

	case ObjectUnspecified:
		panic(bugAddressKind)
	default:
		panic(bugAddressKind)
	}
}

// describePage fills the main pane of the page the request names, without
// its content. It answers the refused outcome, whose content is set, for an
// object the estate does not hold and for a tree view the hub does not have.
func describePage(request *PageRequest) *pageOutcome {
	object, crumbs, err := describeObject(request)
	if err != nil {
		return refusedOutcome(request, err, failureStatus(err))
	}
	// The document title and the labels hold text alone, so a name that is
	// missing is written there as the words of its state.
	name := object.Name.Words()

	if request.treeViewRefusal != nil {
		outcome := refusedOutcome(request, request.treeViewRefusal, http.StatusBadRequest)
		outcome.title = name
		outcome.main.Object = object
		outcome.selects = true

		return outcome
	}

	address := request.Address
	object.Menu = objectMenu(request, Address{
		Kind: address.Kind, Group: address.Group, Device: address.Device, Tab: TabDashboard, View: linkView(request),
	}, name)
	object.Primary, object.HasPrimary = objectPrimary(request)

	return &pageOutcome{
		status: http.StatusOK,
		title:  name,
		main: MainView{
			Object:    object,
			Crumbs:    crumbs,
			Tabs:      tabViews(request),
			TabsLabel: name + " tabs",
		},
		selects: true,
	}
}

// builtNothing is the failure of a builder that answered no component and no
// error, which its contract forbids.
func builtNothing() error {
	return opererr.New("This page built nothing to show.",
		"Its builder answered neither content nor an error, which is a defect of the fleet interface, so the pane cannot be drawn.",
		"ze show doctor")
}

// buildRegion runs one builder of a page and answers what the region shows:
// the builder's component, or the state that matches its failure. The status
// is http.StatusOK unless the builder failed.
func buildRegion(ctx context.Context, request *PageRequest, build PageBuilder) (templ.Component, int) {
	component, err := build(ctx, request)
	if err != nil {
		return failureHero(request, err), failureStatus(err)
	}
	if component == nil {
		return failureHero(request, builtNothing()), http.StatusInternalServerError
	}

	return component, http.StatusOK
}

// resolvePage resolves the request to its registered page and builds it. A
// tab no page family registered a page for shows the "not built yet" state,
// which is an answer and no failure.
func resolvePage(ctx context.Context, request *PageRequest) *pageOutcome {
	outcome := describePage(request)
	if outcome.content != nil {
		// The object or the tree view was refused: the state is the content.
		return outcome
	}

	address := request.Address

	page, built := request.pages.lookup(address.Kind, address.Tab)
	if !built {
		outcome.content = notBuiltHero(request)
		return outcome
	}

	outcome.content, outcome.status = buildRegion(ctx, request, page.Content)
	outcome.main.ContentLive = !page.Static
	outcome.panel, outcome.side = sidePanelOf(ctx, request, page)

	return outcome
}

// sidePanelOf answers the side panel region of page for the address the
// request names, and its content while the address names a row. A page with
// no side panel answers the region absent. The side panel's own failure is
// shown in the panel, and leaves the status of the page as its content set
// it.
func sidePanelOf(ctx context.Context, request *PageRequest, page Page) (SidePanelView, templ.Component) {
	if page.SidePanel == nil {
		return SidePanelView{}, nil
	}

	address := request.Address
	closed := address
	closed.View.Row = ""
	view := SidePanelView{Present: true, CloseHref: closed.String()}

	if address.View.Row == "" {
		return view, nil
	}

	view.Open = true
	view.Row = address.View.Row
	side, _ := buildRegion(ctx, request, page.SidePanel)

	return view, side
}

// refusalStatus answers the status of a request the data layer refused with
// err before there was anything to show: the whole answer is the operator
// error (answerRefusal). An object the estate does not hold answers 404, an
// account that may not read what the request needs 403, and a data layer that
// could not answer 503. It never answers a success status, because an
// EventSource reads any success as a stream.
func refusalStatus(err error) int {
	switch FailureOf(err) {
	case FailureNotFound:
		return http.StatusNotFound
	case FailureUnauthorized:
		return http.StatusForbidden
	case FailureOffline, FailureRelayRefused, FailureUnsupported, FailureDeadline, FailureFailed:
		return http.StatusServiceUnavailable
	case FailureUnspecified:
		panic("BUG: fleetui: FailureOf answered no failure")
	default:
		panic("BUG: fleetui: FailureOf answered a failure outside its set")
	}
}

// failureStatus answers the status of a page that is drawn around the state of
// err, because its object or content failed. A state that is an operating
// condition of a device (offline, a refused relay, a view its software lacks,
// no answer in time) is a page that rendered, so it answers success. So is the
// state of a group whose members nobody can tell. Not found and unauthorized
// answer as refusalStatus does.
func failureStatus(err error) int {
	if errors.Is(err, errGroupUntold) {
		return http.StatusOK
	}

	switch FailureOf(err) {
	case FailureNotFound, FailureUnauthorized:
		return refusalStatus(err)
	case FailureOffline, FailureRelayRefused, FailureUnsupported, FailureDeadline:
		return http.StatusOK
	case FailureFailed:
		return http.StatusInternalServerError
	case FailureUnspecified:
		panic("BUG: fleetui: FailureOf answered no failure")
	default:
		panic("BUG: fleetui: FailureOf answered a failure outside its set")
	}
}

// newAssetHandler serves the embedded fleet assets at fleetAssetsPath. Assets
// use no-cache, as the web package's own do, so a browser picks up a new
// binary's files without a hard refresh.
func newAssetHandler() http.Handler {
	// Stripping fleetPath leaves "assets/<file>", which is the file's path
	// in the embedded tree.
	files := http.StripPrefix(fleetPath, http.FileServerFS(assetsFS))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache, must-revalidate")
		files.ServeHTTP(w, r)
	})
}
