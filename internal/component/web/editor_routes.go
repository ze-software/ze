// Design: docs/architecture/web-interface.md -- the editor mount and its table of routes
// Related: editor_mount.go -- the mount that wraps and serves these rows
// Related: webroute.go -- the registry of the routes that are not the editor's

package web

import "net/http"

// editorRouteScope says which mounts serve a row.
type editorRouteScope int

const (
	editorRouteScopeUnspecified editorRouteScope = iota
	// editorRouteEveryMount is a route about the file its mount edits.
	editorRouteEveryMount
	// editorRouteHubOnly is a route that runs commands on the hub, shows the
	// hub's state, or moves raw configuration text. Only the general mount
	// serves it.
	editorRouteHubOnly
)

// editorRouteAccess names the checks a row takes after authentication, which
// every row takes, and before the name of the editor, which every row takes too
// (EditorMount.requireName). EditorMount.protect applies them, so a row states
// its access and wraps nothing itself.
type editorRouteAccess int

const (
	editorRouteAccessUnspecified editorRouteAccess = iota
	// editorRouteRead asks for nothing more than an authenticated account. The
	// handler hides or refuses what the account may not see.
	editorRouteRead
	// editorRouteChange also refuses a changing request from another origin.
	// The handler asks for the permission of the command it runs.
	editorRouteChange
	// editorRouteEdit also asks for the permission to edit configuration.
	editorRouteEdit
	// editorRouteEditChange asks for the permission to edit configuration, and
	// then refuses a changing request from another origin.
	editorRouteEditChange
	// editorRouteEditForm asks for the permission to edit configuration, on a
	// route that only reads. A page puts the form it answers in itself, so a form
	// of another editor would show the values of another configuration, and post
	// to it. So a request must name its editor as a change does.
	editorRouteEditForm
)

// editorRoute is one row of the table.
type editorRoute struct {
	// pattern is the http.ServeMux pattern below the prefix of the mount.
	pattern string
	scope   editorRouteScope
	access  editorRouteAccess
	// catchAll marks an address the general mount MUST NOT register. The hub
	// registers "/" itself, and passes every such address to
	// EditorMount.CatchAll. Registering "/show/" would make ServeMux redirect
	// "/show", which answers a page. The mount of another file has a mux of its
	// own, where the mark has no effect (EditorMount.fileMux).
	catchAll bool
	// build answers the bare handler of the row on one mount.
	build func(*EditorMount) http.Handler
}

// editorRoutes is the one table of the editor's routes. A route under these
// addresses is added here and nowhere else: TestEditorRouteTableIsComplete
// compares the table with what a running web server registered.
func editorRoutes() []editorRoute {
	return []editorRoute{
		// The pages of the editor.
		{pattern: "/show", scope: editorRouteEveryMount, access: editorRouteRead, catchAll: true, build: (*EditorMount).detailHandler},
		{pattern: showPathPrefix, scope: editorRouteEveryMount, access: editorRouteRead, catchAll: true, build: (*EditorMount).viewHandler},
		{pattern: "/config/edit", scope: editorRouteEveryMount, access: editorRouteRead, catchAll: true, build: (*EditorMount).viewHandler},
		{pattern: configEditPath, scope: editorRouteEveryMount, access: editorRouteRead, catchAll: true, build: (*EditorMount).viewHandler},
		{pattern: "/fragment/detail", scope: editorRouteEveryMount, access: editorRouteRead, build: (*EditorMount).detailHandler},
		{pattern: "/fragment/detail/", scope: editorRouteEveryMount, access: editorRouteRead, catchAll: true, build: (*EditorMount).detailHandler},
		// Every address no other route takes. The YANG editor redirects one it
		// does not know to the root page, with the reason.
		{pattern: "/", scope: editorRouteHubOnly, access: editorRouteRead, catchAll: true, build: (*EditorMount).detailHandler},

		// Changes to the candidate.
		{pattern: "POST /config/set/", scope: editorRouteEveryMount, access: editorRouteChange, build: func(m *EditorMount) http.Handler {
			return HandleConfigSetWithAuthorizer(m.parts.Manager, m.parts.Schema, m.parts.Renderer, m.parts.Authorizer)
		}},
		{pattern: "POST /config/form/", scope: editorRouteEveryMount, access: editorRouteChange, build: func(m *EditorMount) http.Handler {
			return HandleConfigFormWithAuthorizer(m.parts.Manager, m.parts.Schema, m.parts.Renderer, m.parts.Authorizer)
		}},
		{pattern: "POST /config/add/", scope: editorRouteEveryMount, access: editorRouteChange, build: func(m *EditorMount) http.Handler {
			return HandleConfigAddWithAuthorizer(m.parts.Manager, m.parts.Schema, m.parts.Renderer, m.parts.Authorizer)
		}},
		{pattern: "GET /config/add-form/", scope: editorRouteEveryMount, access: editorRouteEditForm, build: func(m *EditorMount) http.Handler {
			return HandleConfigAddForm(m.parts.Manager, m.parts.Schema, m.parts.Renderer)
		}},
		{pattern: "POST /config/rename/", scope: editorRouteEveryMount, access: editorRouteChange, build: func(m *EditorMount) http.Handler {
			return HandleConfigRenameWithAuthorizer(m.parts.Manager, m.parts.Schema, m.parts.Authorizer)
		}},
		{pattern: "POST /config/delete/", scope: editorRouteEveryMount, access: editorRouteChange, build: func(m *EditorMount) http.Handler {
			return HandleConfigDeleteWithAuthorizer(m.parts.Manager, m.parts.Authorizer)
		}},
		{pattern: "POST /config/action", scope: editorRouteEveryMount, access: editorRouteChange, build: func(m *EditorMount) http.Handler {
			return HandleGraphicalAction(m.parts.Manager, m.parts.Schema, m.parts.Renderer, m.parts.Authorizer,
				m.parts.Recorder, m.parts.Broker, m.parts.CommandTrees)
		}},
		{pattern: "POST /config/import", scope: editorRouteEveryMount, access: editorRouteChange, build: func(m *EditorMount) http.Handler {
			return HandleGraphicalImport(m.parts.Manager, m.parts.Schema, m.parts.Renderer, m.parts.Authorizer, m.parts.CommandTrees)
		}},

		// Review, commit, discard and recovery of the candidate.
		{pattern: "GET /config/changes", scope: editorRouteEveryMount, access: editorRouteRead, build: func(m *EditorMount) http.Handler {
			return HandleConfigChanges(m.parts.Manager, m.parts.Renderer, m.parts.Authorizer)
		}},
		{pattern: "/config/diff", scope: editorRouteEveryMount, access: editorRouteRead, build: func(m *EditorMount) http.Handler {
			return handleConfigDiff(m.parts.Manager, m.parts.Renderer)
		}},
		{pattern: "/config/diff-close", scope: editorRouteEveryMount, access: editorRouteRead, build: func(m *EditorMount) http.Handler {
			return handleConfigDiffClose(m.parts.Renderer)
		}},
		{pattern: "/config/commit", scope: editorRouteEveryMount, access: editorRouteChange, build: (*EditorMount).commitHandler},
		{pattern: "/config/commit/", scope: editorRouteEveryMount, access: editorRouteChange, build: (*EditorMount).commitHandler},
		{pattern: "POST /config/discard", scope: editorRouteEveryMount, access: editorRouteChange, build: (*EditorMount).discardHandler},
		{pattern: "POST /config/discard/", scope: editorRouteEveryMount, access: editorRouteChange, build: (*EditorMount).discardHandler},
		{pattern: "GET " + configRecoveryPath, scope: editorRouteEveryMount, access: editorRouteRead, build: (*EditorMount).recoveryHandler},
		{pattern: "POST " + configRecoveryPath, scope: editorRouteEveryMount, access: editorRouteChange, build: (*EditorMount).recoveryHandler},

		// Raw configuration text. The download streams the committed file with
		// its secrets, the password hashes among them, and a hash is a
		// credential on the local CLI path. So it asks for the edit permission
		// as the upload does.
		{pattern: "GET /config/download", scope: editorRouteHubOnly, access: editorRouteEdit, build: func(m *EditorMount) http.Handler { return m.hub.Download }},
		{pattern: "POST /config/upload", scope: editorRouteHubOnly, access: editorRouteEditChange, build: func(m *EditorMount) http.Handler { return m.hub.Upload }},

		// Inspection of a file the operator supplies.
		{pattern: "GET /config/inspect/form", scope: editorRouteHubOnly, access: editorRouteRead, build: func(m *EditorMount) http.Handler { return m.hub.InspectForm }},
		{pattern: "POST /config/inspect", scope: editorRouteHubOnly, access: editorRouteChange, build: func(m *EditorMount) http.Handler { return m.hub.Inspect }},

		// The running state of the hub, and commands that run on it.
		{pattern: "/monitor", scope: editorRouteHubOnly, access: editorRouteRead, catchAll: true, build: (*EditorMount).detailHandler},
		{pattern: "/monitor/", scope: editorRouteHubOnly, access: editorRouteRead, catchAll: true, build: (*EditorMount).viewHandler},
		{pattern: "/events", scope: editorRouteHubOnly, access: editorRouteRead, build: func(m *EditorMount) http.Handler { return m.hub.Events }},
		// The admin console runs operational commands, so a read-only session
		// is refused at the route and not for each command.
		{pattern: "/admin/", scope: editorRouteHubOnly, access: editorRouteEditChange, build: func(m *EditorMount) http.Handler { return m.hub.Admin }},
		{pattern: "GET /cli", scope: editorRouteHubOnly, access: editorRouteRead, build: func(m *EditorMount) http.Handler { return m.hub.CLIPage }},
		{pattern: "POST /cli", scope: editorRouteHubOnly, access: editorRouteChange, build: func(m *EditorMount) http.Handler { return m.hub.CLICommand }},
		{pattern: "/cli/complete", scope: editorRouteHubOnly, access: editorRouteRead, build: func(m *EditorMount) http.Handler { return m.hub.CLIComplete }},
		{pattern: "POST /cli/terminal", scope: editorRouteHubOnly, access: editorRouteChange, build: func(m *EditorMount) http.Handler { return m.hub.CLITerminal }},
		{pattern: "POST /cli/stream", scope: editorRouteHubOnly, access: editorRouteChange, build: func(m *EditorMount) http.Handler { return m.hub.CLIStream }},
		{pattern: "POST /cli/view/action", scope: editorRouteHubOnly, access: editorRouteChange, build: func(m *EditorMount) http.Handler { return m.hub.CLIViewAction }},
		{pattern: "POST /cli/mode", scope: editorRouteHubOnly, access: editorRouteChange, build: func(m *EditorMount) http.Handler { return m.hub.CLIMode }},
		// The browser submits a tool id and a context path. The handler finds
		// the descriptor on the server and dispatches its command.
		{pattern: "POST /tools/related/run", scope: editorRouteHubOnly, access: editorRouteChange, build: func(m *EditorMount) http.Handler { return m.hub.RelatedTool }},
	}
}

// EditorRoutePatterns answers the pattern of every row of the table, in two
// lists: the ones the general mount registers, and the ones the hub's "/"
// answers through EditorMount.CatchAll. It needs no mount, so a check can hold
// the table against the routes a running server has.
func EditorRoutePatterns() (registered, catchAll []string) {
	for _, row := range editorRoutes() {
		if row.catchAll {
			catchAll = append(catchAll, row.pattern)
			continue
		}
		registered = append(registered, row.pattern)
	}
	return registered, catchAll
}
