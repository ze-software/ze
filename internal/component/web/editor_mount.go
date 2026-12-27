// Design: docs/architecture/web-interface.md -- the editor mount and its table of routes
// Detail: editor_routes.go -- the table of the editor's routes
// Detail: editor_mount_file.go -- the mount of a configuration file other than the hub's own
// Detail: editor_address.go -- the addresses a mount answers with
// Detail: editor_name.go -- the name of its editor that a request carries
// Related: rbac.go -- RequireEditAuthz, one of the checks a row takes
// Related: ui_mode.go -- the UI mode the view handler reads

package web

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/audit"
)

// EditorParts is what the handlers of one editor are built from.
type EditorParts struct {
	Renderer *Renderer
	Schema   *config.Schema
	// Tree is the committed baseline, read when an account has no session.
	Tree    *config.Tree
	Manager *EditorManager
	// Broker carries the live events of the hub to its pages.
	Broker *EventBroker
	// Authorizer is nil when no authorization is configured and in insecure
	// mode. Every check then allows (authorizeRequest).
	Authorizer aaa.Authorizer
	Recorder   audit.Recorder
	Dispatch   CommandDispatcher
	// CommandTrees answers the operational command tree, for the inspection
	// commands the editor offers.
	CommandTrees AdminCommandTree
	// PowerUsers names the accounts of the database, for the Users page.
	PowerUsers []string
	// UIMode is the startup mode. A request's switch cookie overrides it.
	UIMode   UIMode
	Insecure bool
	// Authenticate is the outermost wrap of every route. MUST be set.
	Authenticate func(http.Handler) http.Handler
	// OtherEditors says whether the server has an editor beside the hub's own.
	// Every editor of one server MUST hold the same one. Nil means that the
	// hub's editor is the only one.
	OtherEditors *OtherEditors
}

// HubHandlers holds the bare handlers of the "hub only" rows. They read the
// hub's own wiring, so the hub builds them. The table wraps them. Every field
// MUST be set.
type HubHandlers struct {
	Events        http.Handler
	Admin         http.Handler
	CLIPage       http.Handler
	CLICommand    http.Handler
	CLIComplete   http.Handler
	CLITerminal   http.Handler
	CLIStream     http.Handler
	CLIViewAction http.Handler
	CLIMode       http.Handler
	Download      http.Handler
	Upload        http.Handler
	InspectForm   http.Handler
	Inspect       http.Handler
	RelatedTool   http.Handler
}

// EditorMount is one configuration editor at one address prefix. The general
// mount edits the hub's own configuration, and its prefix is empty. Every other
// mount edits one other stored configuration file (NewFileEditorMount).
//
// Safe for concurrent use once built.
type EditorMount struct {
	// prefix is what every address of the mount starts with, percent-encoded as
	// url.PathEscape writes each segment, and with no slash at its end.
	prefix string
	// file is the stored configuration the mount edits, as parts.Manager names
	// it, and the name its permissions carry. Empty means the hub's own
	// configuration, whose permissions carry no name.
	file  string
	parts EditorParts
	hub   HubHandlers
	// detail is the YANG editor, which also answers the htmx detail requests
	// of both UI modes, so one out-of-band swap protocol serves both.
	detail http.Handler
	// view is the page of the active UI mode.
	view http.Handler
}

// MountedRoute is one route of a mount, with its checks already around its
// handler.
type MountedRoute struct {
	Pattern string
	Handler http.Handler
}

// NewGeneralEditorMount builds the editor of the hub's own configuration.
func NewGeneralEditorMount(parts EditorParts, hub HubHandlers) *EditorMount {
	m := &EditorMount{hub: hub}
	if parts.Manager != nil {
		parts.Manager.claim(m.prefix)
	}
	parts.Renderer = parts.Renderer.onMount(m)
	m.parts = parts
	yangEditor := HandleFragment(parts.Renderer, parts.Schema, parts.Tree, parts.Manager, parts.Insecure,
		parts.Authorizer, parts.CommandTrees)
	workbench := HandleWorkbench(parts.Renderer, parts.Schema, parts.Tree, parts.Manager, parts.Insecure,
		WithDispatch(parts.Dispatch), WithBroker(parts.Broker), WithPowerUsers(parts.PowerUsers),
		WithAuthorizer(parts.Authorizer))
	m.detail = yangEditor
	m.view = handleViewByMode(parts.UIMode, yangEditor, workbench)
	return m
}

// Routes answers the routes the caller registers on its mux. It leaves out the
// rows CatchAll answers: the caller MUST pass every request no other route
// takes to CatchAll.
func (m *EditorMount) Routes() []MountedRoute {
	return m.mounted(registeredRow, m.protect)
}

// registeredRow and catchAllRow split the table between Routes and CatchAll.
func registeredRow(row editorRoute) bool { return !row.catchAll }

func catchAllRow(row editorRoute) bool { return row.catchAll }

// CatchAll answers the requests no registered route takes, from the catch-all
// rows of the table. A row whose pattern ends in "/" takes every address below
// it, and the longest pattern wins, as in http.ServeMux. The decoded path
// decides, so "/show%2Fbgp" is a page below "/show/".
func (m *EditorMount) CatchAll() http.Handler {
	routes := m.mounted(catchAllRow, m.protect)
	slices.SortFunc(routes, func(a, b MountedRoute) int { return cmp.Compare(len(b.Pattern), len(a.Pattern)) })
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, route := range routes {
			if catchAllTakes(route.Pattern, r.URL.Path) {
				route.Handler.ServeHTTP(w, r)
				return
			}
		}
		http.NotFound(w, r)
	})
}

// catchAllTakes reports whether the row at pattern answers path.
func catchAllTakes(pattern, path string) bool {
	if strings.HasSuffix(pattern, "/") {
		return strings.HasPrefix(path, pattern)
	}
	return path == pattern
}

// mounted builds the rows that serves selects, and puts the checks of each row
// around its handler with wrap, which is protect or checks. It is the only
// reader of a row, so no row is served without the access it states.
func (m *EditorMount) mounted(serves func(editorRoute) bool, wrap func(editorRouteAccess, http.Handler) http.Handler) []MountedRoute {
	var routes []MountedRoute
	for _, row := range editorRoutes() {
		if !serves(row) {
			continue
		}
		handler := row.build(m)
		if handler == nil {
			panic("BUG: web: the editor route " + row.pattern + " has no handler")
		}
		routes = append(routes, MountedRoute{Pattern: row.pattern, Handler: wrap(row.access, handler)})
	}
	return routes
}

// protect puts every check of one row around its handler. A request meets them
// in this order: authentication, the removal of the prefix, the mount in its
// context, the edit permission, the origin, the name of the editor it comes
// from, the handler.
func (m *EditorMount) protect(access editorRouteAccess, handler http.Handler) http.Handler {
	return m.enter(m.checks(access, handler))
}

// checks puts the edit permission and the origin around handler, as access
// asks, and the name of the editor around every handler. It authenticates
// nobody, so the result MUST be served behind enter.
func (m *EditorMount) checks(access editorRouteAccess, handler http.Handler) http.Handler {
	handler = m.requireName(access == editorRouteEditForm, handler)
	switch access {
	case editorRouteRead:
	case editorRouteChange:
		handler = RequireSameOrigin(handler)
	case editorRouteEdit, editorRouteEditForm:
		handler = RequireEditAuthz(m.parts.Authorizer, handler)
	case editorRouteEditChange:
		handler = RequireEditAuthz(m.parts.Authorizer, RequireSameOrigin(handler))
	case editorRouteAccessUnspecified:
		panic("BUG: web: an editor route states no access")
	default:
		panic("BUG: web: an editor route states an unknown access")
	}
	return handler
}

// enter authenticates a request, removes the prefix and puts the mount in the
// request's context, before next. The prefix goes after authentication because
// the login page returns the browser to the address it asked for, which
// includes the prefix.
func (m *EditorMount) enter(next http.Handler) http.Handler {
	return m.parts.Authenticate(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		address, found := m.belowPrefix(r)
		if !found {
			m.notFound(w, r)
			return
		}
		inside := r.WithContext(withEditorMount(r.Context(), m))
		inside.URL = address
		next.ServeHTTP(w, inside)
	}))
}

func (m *EditorMount) detailHandler() http.Handler { return m.detail }

func (m *EditorMount) viewHandler() http.Handler { return m.view }

func (m *EditorMount) commitHandler() http.Handler {
	return HandleConfigCommitWithAuthorizerAndAudit(m.parts.Manager, m.parts.Renderer, m.parts.Broker,
		m.parts.Authorizer, m.parts.Recorder)
}

func (m *EditorMount) discardHandler() http.Handler {
	return HandleConfigDiscardWithAuthorizerAndAudit(m.parts.Manager, m.parts.Authorizer, m.parts.Recorder)
}

func (m *EditorMount) recoveryHandler() http.Handler {
	return HandleConfigRecovery(m.parts.Manager, m.parts.Renderer, m.parts.Authorizer, m.parts.Recorder)
}

// handleViewByMode sends a page request to the UI its switch cookie names, or
// to the startup mode when the request has no cookie.
func handleViewByMode(startup UIMode, yangEditor, workbench http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch ReadUIModeFromRequest(r, startup) {
		case UIModeWorkbench:
			workbench.ServeHTTP(w, r)
		case UIModeFinder:
			yangEditor.ServeHTTP(w, r)
		default:
			panic("BUG: unknown web UI mode")
		}
	})
}

// ctxKeyEditorMount is the context key of the mount a request reached.
var ctxKeyEditorMount = &contextKey{"editor-mount"}

func withEditorMount(ctx context.Context, m *EditorMount) context.Context {
	return context.WithValue(ctx, ctxKeyEditorMount, m)
}

// hubBannerContext answers the context of a component about the hub's own
// configuration that no renderer draws: a banner of the hub's event stream. The
// browser puts the banner in a page of the hub, whose body holds the name of the
// editor, so this mount states none.
func hubBannerContext() context.Context {
	return withEditorMount(context.Background(), &EditorMount{})
}

// editorMountFrom answers the mount whose route served the request, or which
// draws the component, and false when there is none.
func editorMountFrom(ctx context.Context) (*EditorMount, bool) {
	m, ok := ctx.Value(ctxKeyEditorMount).(*EditorMount)
	return m, ok
}
