// Design: docs/architecture/fleet-interface.md -- the page and fragment registries, and what a builder is handed
// Related: handler_shell.go -- the handlers that resolve an address to a registered page
// Related: handler_fragment.go -- the handler that answers a registered fragment
// Related: tabs.go -- the tabs a page is registered under
// Related: register.go -- the fragments the shell registers for its own regions
//
// The shell knows no page. A page family registers each of its pages here,
// from the init() of its own register file, under the kind of object and the
// tab the page shows. The shell resolves an address to the registered page,
// and a tab nobody registered a page for renders the "not built yet" state,
// so the shell is complete on its own.

package fleetui

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/a-h/templ"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/web"
	"github.com/ze-software/ze/internal/core/opererr"
)

// Snapshot is the hub-held state one request reads: the estate, the hub's
// clock, and the devices joined with the open alarms and the tasks. It is
// read once per request, so the tree, the header and the page of one answer
// agree with each other.
type Snapshot struct {
	Estate Estate
	// Now is the hub's clock. Every age on the page is measured against it.
	Now time.Time
	// Views holds one view per device of the estate, in the source's order.
	Views []DeviceView
	// Alarms and Tasks hold what the activity part answers. Without the part,
	// or when it fails, each holds the state of the part, and so do the counts
	// of Views.
	Alarms     Fact[[]Alarm]
	AlarmsList Fact[AlarmsAnswer]
	Tasks      Fact[[]Task]
	TasksList  Fact[TasksAnswer]
	// InventoryHealth, LatestSample, RelayGrant and Assignment hold the
	// batch state of each device-fact part for this snapshot (given when the
	// part answered, or not-available / failed with its cause). They carry
	// the status even when Views is empty, so callers never infer batch
	// status by peeking at Views[0].
	InventoryHealth Fact[struct{}]
	LatestSample    Fact[struct{}]
	RelayGrant      Fact[struct{}]
	Assignment      Fact[struct{}]
	// TreeViews holds the tree views the hub declares. The built-in views
	// are not among them. Without the views part, or when it fails, it holds
	// the state of the part, and the built-in views are all there is.
	TreeViews Fact[[]TreeView]
}

// ReadSnapshot asks source for the hub-held state of one request. A question
// the source cannot answer fails the whole snapshot with the source's own
// operator error: a shell drawn over half an estate would show wrong counts.
// The device-fact parts, the views part and the activity part are the
// exceptions, and the snapshot stands when one of them fails. The
// inventory-health, latest-sample, relay-grant and assignment parts give their
// state in Snapshot (InventoryHealth, LatestSample, RelayGrant, Assignment) as
// well as in each of their facts (Parts.Devices). The views part gives its state
// in TreeViews, and the activity part in Alarms and Tasks.
func ReadSnapshot(ctx context.Context, source *Parts) (*Snapshot, error) {
	now, err := source.Now(ctx)
	if err != nil {
		return nil, err
	}

	estate, err := source.Estate(ctx)
	if err != nil {
		return nil, err
	}

	devices, states, err := source.devicesWithStates(ctx)
	if err != nil {
		return nil, err
	}

	alarmsList := partFact(ctx, source.ActivityPart, partActivity, func(part ActivityPart, ctx context.Context) (AlarmsAnswer, error) {
		return ReadAllAlarms(ctx, part)
	})
	tasksList := partFact(ctx, source.ActivityPart, partActivity, ActivityPart.Tasks)
	alarms := factOf(alarmsList, func(list AlarmsAnswer) []Alarm { return list.Alarms })
	tasks := factOf(tasksList, func(list TasksAnswer) []Task { return list.Tasks })

	views := DeriveDevices(devices, alarms, tasks, now)
	if list, given := alarmsList.Value(); given && list.Degraded {
		for index := range views {
			views[index].AlarmsDegraded = true
			views[index].AlarmsDegradedReason = list.DegradedReason
		}
	}

	return &Snapshot{
		Estate:          estate,
		Now:             now,
		Views:           views,
		Alarms:          alarms,
		AlarmsList:      alarmsList,
		Tasks:           tasks,
		TasksList:       tasksList,
		InventoryHealth: states.inventory,
		LatestSample:    states.samples,
		RelayGrant:      states.grants,
		Assignment:      states.assignment,
		TreeViews:       partFact(ctx, source.ViewsPart, partViews, ViewsPart.TreeViews),
	}, nil
}

// PageRequest is what a page builder and a fragment builder are handed: the
// address asked for with its view parameters, the data source, the account
// the request runs as, and the hub-held state already read for the request.
// NewPageRequest builds one. Builders read it and MUST NOT change it. It serves
// one request on one goroutine, and is not safe for concurrent use.
type PageRequest struct {
	// Address is the page asked for. Address.View holds the view
	// parameters: filter, sort, page, size, row, chart range, tree view.
	Address Address
	// Source answers what the snapshot does not hold: history, device
	// views, configuration, one task.
	Source *Parts
	// Username is the account the request runs as.
	Username string
	// viewer holds the authenticated request viewer when present in ctx.
	viewer *Viewer
	// Snapshot is the hub-held state, read once for this request. Its Now
	// is the clock of the request.
	Snapshot *Snapshot

	// pages is the registry the request's page is looked up in: the one of
	// this build, unless a test supplies its own.
	pages *pageRegistry
	// treeView is the tree view the sidebar draws: the one the address
	// names, or the default one when no view this request knows has the name.
	treeView TreeView
	// treeViewRefusal is set when the address names a tree view the hub
	// does not have. The page then shows the refusal.
	treeViewRefusal error
	// treeViewMissing is the state of the declared views when the address
	// names a tree view nobody can resolve without them, or nil. The tree
	// then says so above its rows.
	treeViewMissing *Shown
	// resolvedAddress holds the address the page actually answered with when
	// a refused filter or sort fell back to the previous valid one.
	resolvedAddress *Address
	// replaceURL reports that an htmx answer should replace the browser
	// address with resolvedAddress instead of pushing the refused one.
	replaceURL bool
	// treeOpen holds the keys of the tree rows the browser shows open, which the
	// tree fragment draws open with their rows (treeOpenKeys). It is nil for any
	// other request.
	treeOpen map[string]struct{}
	// hasDefaultFilter records whether the viewer's account has a default
	// saved filter for the estate Devices tab so links preserve ?q= when empty.
	hasDefaultFilter bool
	// hasSession reports whether the request authenticated with a browser cookie
	// session (never Basic Auth or --insecure-web).
	hasSession bool
	// system is the last answer of deviceSystem, nil until it is asked.
	system *systemAnswer
}

// NewPageRequest reads the snapshot and resolves the tree view of address. It
// fails only when the source cannot answer the snapshot. A tree view the hub
// does not have is not a failure here: the request then draws the default
// view and the page shows the refusal. While the declared views are missing
// nobody can say whether the hub has the view, so the request draws the default
// view with no refusal, and a line above the tree says why.
func NewPageRequest(ctx context.Context, source *Parts, address Address, username string) (*PageRequest, error) {
	snapshot, err := ReadSnapshot(ctx, source)
	if err != nil {
		return nil, err
	}

	request := &PageRequest{
		Address: address, Source: source, Username: username, Snapshot: snapshot,
		hasSession: web.ContextHasSession(ctx), pages: &registeredPages,
	}
	if viewer, err := ViewerOf(ctx); err == nil {
		request.viewer = viewer
	}

	declared, given := snapshot.TreeViews.Value()
	view, err := ResolveTreeView(address.View.TreeView, declared)
	if err == nil {
		request.treeView = view
		return request, nil
	}

	fallback, fallbackErr := ResolveTreeView(TreeViewDefault, declared)
	if fallbackErr != nil {
		panic("BUG: fleetui: the default tree view is not among the built-in views")
	}
	request.treeView = fallback
	if given {
		request.treeViewRefusal = err
	} else {
		request.treeViewMissing = snapshot.TreeViews.missing()
	}

	return request, nil
}

// mayEditConfig reports whether the request's viewer may run command on the
// hub configuration. Direct unit tests that build PageRequest without an HTTP
// viewer keep full action rendering.
func (request *PageRequest) mayEditConfig(command string) bool {
	if request.viewer == nil {
		return true
	}

	return request.viewer.MayEdit(command)
}

const rolloutPrepareCommand = "request fleet rollout prepare"

var (
	hasRolloutPrepareCommand = defaultHasRolloutPrepareCommand
	rolloutPrepareCache      struct {
		mu    sync.Mutex
		key   *yang.Resolved
		ready bool
	}
)

func defaultHasRolloutPrepareCommand() (bool, error) {
	resolved, err := yang.DefaultLoader()
	if err != nil {
		return false, err
	}

	rolloutPrepareCache.mu.Lock()
	defer rolloutPrepareCache.mu.Unlock()
	if rolloutPrepareCache.key == resolved {
		return rolloutPrepareCache.ready, nil
	}

	node := yang.BuildCommandTree(resolved)
	for word := range strings.FieldsSeq(rolloutPrepareCommand) {
		if node == nil {
			break
		}
		node = node.Children[word]
	}
	ready := node != nil && node.WireMethod != ""
	rolloutPrepareCache.key = resolved
	rolloutPrepareCache.ready = ready

	return ready, nil
}

// mayPushConfig reports whether the Push config control should be drawn and
// allowed for this request. When request fleet rollout prepare is absent from
// the build, the control remains drawn so pressing it shows the build refusal.
func (request *PageRequest) mayPushConfig() (bool, error) {
	if request.viewer == nil {
		return true, nil
	}
	present, err := hasRolloutPrepareCommand()
	if err != nil {
		return false, opererr.Wrap(err,
			"Cannot verify rollout permission.",
			"The hub could not read its YANG command tree.",
			"ze show doctor")
	}
	if !present {
		return true, nil
	}

	return request.viewer.MayRunMutating(rolloutPrepareCommand), nil
}

const (
	scopeWordRequest = "request"
	scopeWordFleet   = "fleet"
)

func mayRunLocalScope(viewer *Viewer, cmd string, args []string) bool {
	if viewer == nil {
		return true
	}
	if viewer.identity.Authorizer == nil {
		return true
	}
	allowed, supported := aaa.AuthorizeLocalScope(viewer.identity.Authorizer, viewer.identity.Username, cmd, args, false)
	if supported {
		return allowed
	}

	return true
}

func mayRunDiagnosticOn(viewer *Viewer, device, command string) bool {
	cmd, args, valid := aaa.FleetRelayClassTokens(device, aaa.FleetRelayClassRead)
	// refuse-by-default: guards diagnosticToolsFor -- empty device name or invalid relay class fails closed
	if !valid {
		return false
	}
	if !mayRunLocalScope(viewer, cmd, args) {
		return false
	}

	return mayRunLocalScope(viewer, scopeWordRequest, []string{scopeWordFleet, "command", alarmColumnDevice, device, "run", command})
}

func anyDeviceMayRunDiagnostic(viewer *Viewer, devices []string, command string) bool {
	for _, dev := range devices {
		if mayRunDiagnosticOn(viewer, dev, command) {
			return true
		}
	}

	return false
}

// diagnosticToolsFor answers the registered diagnostic tools the viewer may
// run against at least one device in devices per local profiles only, or the
// unavailable state of ActivityPart when that part is absent or fails.
func (request *PageRequest) diagnosticToolsFor(ctx context.Context, devices []string) ([]DiagnosticTool, *Shown) {
	if len(devices) == 0 {
		return nil, nil
	}
	fact := partFact(ctx, request.Source.ActivityPart, partActivity, ActivityPart.DiagnosticTools)
	if missing := fact.missing(); missing != nil {
		return nil, missing
	}
	tools, _ := fact.Value()
	if len(tools) == 0 {
		return nil, nil
	}

	allowed := make([]DiagnosticTool, 0, len(tools))
	for _, tool := range tools {
		if !mayRunLocalScope(request.viewer, scopeWordRequest, []string{scopeWordFleet, "tool", "id", tool.ID, "run"}) {
			continue
		}
		if !anyDeviceMayRunDiagnostic(request.viewer, devices, tool.Command) {
			continue
		}
		allowed = append(allowed, tool)
	}

	return allowed, nil
}

// PageBuilder builds one region of a page from a request. It answers the
// component to render, or the source's operator error: the shell then shows
// the state that matches the error (FailureOf). It MUST NOT answer a nil
// component with a nil error.
type PageBuilder func(ctx context.Context, request *PageRequest) (templ.Component, error)

// Page is one registered page: what the content region shows for one tab of
// one kind of object.
type Page struct {
	// Kind is the kind of object the page belongs to.
	Kind ObjectKind
	// Tab is the tab, or the administration page, as its address segment
	// names it. It is empty for ObjectTasks, which has no tab.
	Tab string
	// Content builds the tab's content. It is required.
	Content PageBuilder
	// SidePanel builds the details of the row the address names in its id
	// parameter. A nil SidePanel means the page has no side panel. It is
	// called only while the address names a row.
	SidePanel PageBuilder
	// Primary answers the primary action of the object header, the text
	// link with the leading plus sign, or false for none. Nil means none.
	Primary func(request *PageRequest) (ActionView, bool)
	// Actions answers the entries of the Actions menu of the object header
	// and of the object's tree row. Nil means none.
	Actions func(request *PageRequest) []ActionView
	// Static marks a page whose content holds state the browser owns, such
	// as a terminal. A live event then leaves its content region alone.
	Static bool
}

// pageKey names one page in the registry.
type pageKey struct {
	kind ObjectKind
	tab  string
}

// pageRegistry holds the registered pages. The zero value is an empty
// registry, ready for use. Safe for concurrent use.
type pageRegistry struct {
	mu    sync.RWMutex
	pages map[pageKey]Page
}

// registeredPages is the page registry of this build. Register files fill it
// from init(), and nothing removes from it.
var registeredPages pageRegistry

// The subjects a refused registration of this file names.
const (
	bugPage         = "the page"
	bugFragment     = "the fragment"
	pageSubject     = "the fleet pages"
	fragmentSubject = "the fleet fragments"
	bugNoBuilder    = "has no builder"
	bugNoKind       = "names no kind of fragment"
)

// RegisteredPageKey identifies one registered fleet page by object kind and tab.
type RegisteredPageKey struct {
	Kind ObjectKind
	Tab  string
}

// RegisteredPageKeys returns every registered page key in deterministic order.
func RegisteredPageKeys() []RegisteredPageKey {
	registeredPages.mu.RLock()
	defer registeredPages.mu.RUnlock()

	keys := make([]RegisteredPageKey, 0, len(registeredPages.pages))
	for k := range registeredPages.pages {
		keys = append(keys, RegisteredPageKey{Kind: k.kind, Tab: k.tab})
	}
	slices.SortFunc(keys, func(a, b RegisteredPageKey) int {
		if a.Kind != b.Kind {
			return strings.Compare(a.Kind.String(), b.Kind.String())
		}
		return strings.Compare(a.Tab, b.Tab)
	})
	return keys
}

// MustRegisterPage adds a page. Call it from init() in the register file of
// the page family that owns the page. It panics on a page with no kind, a
// page with no content builder and a second page for one kind and tab: each
// is a defect of the build's composition, found at process start.
//
// The tab is not checked against the registered tabs, because the init() of
// another register file may register the tab later. A page under a tab that
// is never registered is simply never reached: the address parser refuses its
// address.
func MustRegisterPage(page Page) {
	name := page.Kind.String() + "/" + page.Tab

	if page.Kind == ObjectUnspecified {
		registrationBug(bugPage, name, pageSubject, "names no kind of object")
	}
	if page.Content == nil {
		registrationBug(bugPage, name, pageSubject, bugNoBuilder)
	}

	key := pageKey{kind: page.Kind, tab: page.Tab}

	registeredPages.mu.Lock()
	defer registeredPages.mu.Unlock()

	if _, held := registeredPages.pages[key]; held {
		registrationBug(bugPage, name, pageSubject, bugTwice)
	}
	if registeredPages.pages == nil {
		registeredPages.pages = make(map[pageKey]Page)
	}
	registeredPages.pages[key] = page
}

// lookup answers the page registered for a kind and a tab, or false when no
// page family registered one.
func (registry *pageRegistry) lookup(kind ObjectKind, tab string) (Page, bool) {
	registry.mu.RLock()
	defer registry.mu.RUnlock()

	page, held := registry.pages[pageKey{kind: kind, tab: tab}]

	return page, held
}

// FragmentKind says whether a fragment answers markup for a page region or
// data that a script fetches.
type FragmentKind uint8

const (
	// FragmentKindUnspecified is the zero value, refused at registration.
	FragmentKindUnspecified FragmentKind = iota
	// FragmentMarkup is a fragment whose builder answers HTML markup.
	FragmentMarkup
	// FragmentData is a fragment whose builder answers application/json data.
	FragmentData
)

// String answers the name of a fragment kind, or the empty text for an
// unspecified or unknown kind.
func (kind FragmentKind) String() string {
	switch kind {
	case FragmentMarkup:
		return "markup"
	case FragmentData:
		return "data"
	case FragmentKindUnspecified:
		return ""
	default:
		return ""
	}
}

// valid reports whether kind is one of the declared fragment kinds.
func (kind FragmentKind) valid() bool {
	switch kind {
	case FragmentMarkup, FragmentData:
		return true
	case FragmentKindUnspecified:
		return false
	default:
		return false
	}
}

// FragmentBuilder builds one fragment: a part of a page htmx fetches on its
// own. item is the fragment address's item parameter, which names which one
// for a fragment a page holds several of, and is empty for the others. The
// answer is the markup that goes inside the region the fragment fills, or the
// JSON component for a FragmentData registration. It MUST NOT answer a nil
// component with a nil error.
type FragmentBuilder func(ctx context.Context, request *PageRequest, item string) (templ.Component, error)

// registeredFragment pairs a fragment's declared kind with its builder.
type registeredFragment struct {
	kind  FragmentKind
	build FragmentBuilder
}

// fragmentRegistry holds the registered fragments by name. The zero value is
// an empty registry, ready for use. Safe for concurrent use.
type fragmentRegistry struct {
	mu        sync.RWMutex
	fragments map[string]registeredFragment
}

// registeredFragments is the fragment registry of this build.
var registeredFragments fragmentRegistry

// MustRegisterFragment adds a fragment under name, the second segment of its
// address: /fleet/fragment/<name>/<page path>. Call it from init() in a
// register file. It panics on an empty name, an unspecified kind, a nil
// builder and a name already registered: each is a defect of the build's
// composition.
func MustRegisterFragment(name string, kind FragmentKind, build FragmentBuilder) {
	if name == "" {
		registrationBug(bugFragment, name, fragmentSubject, bugUnnamed)
	}
	if !kind.valid() {
		registrationBug(bugFragment, name, fragmentSubject, bugNoKind)
	}
	if build == nil {
		registrationBug(bugFragment, name, fragmentSubject, bugNoBuilder)
	}

	registeredFragments.mu.Lock()
	defer registeredFragments.mu.Unlock()

	if _, held := registeredFragments.fragments[name]; held {
		registrationBug(bugFragment, name, fragmentSubject, bugTwice)
	}
	if registeredFragments.fragments == nil {
		registeredFragments.fragments = make(map[string]registeredFragment)
	}
	registeredFragments.fragments[name] = registeredFragment{kind: kind, build: build}
}

// lookup answers the registered fragment under name, or false.
func (registry *fragmentRegistry) lookup(name string) (registeredFragment, bool) {
	registry.mu.RLock()
	defer registry.mu.RUnlock()

	entry, held := registry.fragments[name]

	return entry, held
}

// FragmentLink answers the address of the fragment name of the page at
// address, with the page's view parameters, for the data attribute a region
// carries. item is empty for a fragment a page holds one of.
func FragmentLink(name string, address Address, item string) string {
	return FragmentAddress{Name: name, Page: address, Item: item}.String()
}
