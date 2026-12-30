//go:build ze_web

// Design: docs/architecture/web-interface.md -- the editor mount and its table of routes
// Related: service_web.go -- the registrations this test reads

package hub

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	zeweb "github.com/ze-software/ze/internal/component/web"
)

// editorAddressPrefixes are the addresses the editor's route table owns.
var editorAddressPrefixes = []string{
	"/config/", "/show", "/fragment/", "/monitor", "/cli", "/tools/", "/admin/", "/events",
}

// TestEditorRouteTableIsComplete compares the editor's route table with the
// routes a started web server registered.
//
// VALIDATES: every route the hub registers under the editor's addresses is a
// row of the table, and every registered row reaches the hub's mux.
// PREVENTS: a route registered beside the table, whose checks nobody can read
// in one place, and a "/show/" registration, which would turn "/show" into a
// redirect.
// MUTATION: register one literal route under /config/ in startWebServer.
func TestEditorRouteTableIsComplete(t *testing.T) {
	resetAAABundleForTest(t)
	setAPIConfigDir(t, t.TempDir())
	store, err := storage.Create(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	require.NoError(t, store.WriteFile("config.conf", []byte("system { host route-table; }\n"), 0o600))

	users := []authz.UserConfig{{Name: "route-operator", Hash: bcryptHash(t, "synthetic-route-password")}}
	liveUsers := func() ([]authz.UserConfig, error) { return users, nil }
	server, broker, manager := startWebServer(store, "config.conf", []string{"127.0.0.1:0"}, false, "",
		nil, nil, nil, nil, nil, nil, users, liveUsers, nil, nil)
	require.NotNil(t, server)
	service := newWebService(server, broker, manager)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		require.NoError(t, service.Shutdown(ctx))
	})

	patterns := server.RoutePatterns()
	var served []string
	for _, pattern := range patterns {
		address := pattern
		if _, path, found := strings.Cut(pattern, " "); found {
			address = path
		}
		for _, prefix := range editorAddressPrefixes {
			if strings.HasPrefix(address, prefix) {
				served = append(served, pattern)
				break
			}
		}
	}

	registered, catchAll := zeweb.EditorRoutePatterns()
	require.NotEmpty(t, registered)
	assert.ElementsMatch(t, registered, served,
		"a route under the editor's addresses must be a row of the table in internal/component/web/editor_routes.go")

	assert.Contains(t, patterns, "/", "the hub's catch-all answers the rows the table does not register")
	for _, pattern := range catchAll {
		if pattern == "/" {
			continue // The hub registers "/" itself, as the line above asks.
		}
		assert.NotContains(t, patterns, pattern, "the catch-all answers %s, so the hub must not register it", pattern)
	}
}

// TestNoFeatureRouteTakesAnEditorAddress reads the registry of the feature
// routes. It ignores Enabled, because a route its feature switched off is not
// among the routes a started server has.
//
// VALIDATES: no feature route is registered under the editor's addresses,
// whether or not the feature is on.
// PREVENTS: an editor route with the access of the feature registry, which no
// row of the editor's table states.
// MUTATION: register one web route under /config/ whose Enabled answers false.
func TestNoFeatureRouteTakesAnEditorAddress(t *testing.T) {
	routes := zeweb.RegisteredWebRoutes()
	require.NotEmpty(t, routes)
	for _, route := range routes {
		address := route.Pattern
		if _, path, found := strings.Cut(route.Pattern, " "); found {
			address = path
		}
		for _, prefix := range editorAddressPrefixes {
			assert.False(t, strings.HasPrefix(address, prefix),
				"%s must be a row of the table in internal/component/web/editor_routes.go", route.Pattern)
		}
	}
}

// hubRouteCase is one request to a route whose handler the hub builds, and the
// answer that tells its handler, or its check, from the others.
type hubRouteCase struct {
	method string
	target string
	// form is the urlencoded body.
	form string
	// content is the start of the Content-Type, and body a part of the body.
	status  int
	content string
	body    string
}

const (
	hubReadOnlyRefusal    = "forbidden: this account has read-only access"
	hubEditorEntryRefusal = "Your profile does not allow access to the configuration editor."
	hubAnswerHTML         = "text/html"
	hubAnswerJSON         = "application/json"
)

// serveHubRouteCases sends each case as the account of cookie.
func serveHubRouteCases(t *testing.T, s *graphicalImportServer, cookie *http.Cookie, cases []hubRouteCase) {
	t.Helper()
	for _, c := range cases {
		name := c.method + " " + c.target
		response, body := s.request(t, c.method, c.target, strings.NewReader(c.form),
			"application/x-www-form-urlencoded", cookie, s.base)
		require.NoError(t, response.Body.Close())
		assert.Equal(t, c.status, response.StatusCode, "%s: %s", name, body)
		assert.True(t, strings.HasPrefix(response.Header.Get("Content-Type"), c.content),
			"%s answers %q", name, response.Header.Get("Content-Type"))
		assert.Contains(t, body, c.body, name)
	}
}

// TestEditorHubHandlersReachTheirRoutes sends a request to each route whose
// handler startWebServer passes in HubHandlers, on the production server.
//
// VALIDATES: each address reaches its own handler. An account without the edit
// permission is refused the raw configuration, the admin console and the
// configuration mode of the CLI, the last by the policy cliPolicy supplies.
// PREVENTS: two handlers exchanged in the HubHandlers literal, whose fields all
// have one type, and a CLI handler passed without cliPolicy.
// MUTATION: exchange CLICommand and CLITerminal, or pass modeHandler without
// cliPolicy.
func TestEditorHubHandlersReachTheirRoutes(t *testing.T) {
	s := newGraphicalImportServer(t)

	// request() marks every request as one from htmx, so a plain refusal comes
	// back inside an HTML fragment.
	t.Run("without the edit permission", func(t *testing.T) {
		serveHubRouteCases(t, s, s.reader, []hubRouteCase{
			{method: http.MethodGet, target: "/config/download", status: http.StatusForbidden, content: hubAnswerHTML, body: hubReadOnlyRefusal},
			{method: http.MethodPost, target: "/config/upload", status: http.StatusForbidden, content: hubAnswerHTML, body: hubReadOnlyRefusal},
			{method: http.MethodGet, target: "/admin/", status: http.StatusForbidden, content: hubAnswerHTML, body: hubReadOnlyRefusal},
			{method: http.MethodGet, target: "/cli?command=load", status: http.StatusForbidden, content: hubAnswerHTML, body: hubEditorEntryRefusal},
			{method: http.MethodGet, target: "/cli/complete?mode=config", status: http.StatusForbidden, content: hubAnswerHTML, body: hubEditorEntryRefusal},
			{method: http.MethodPost, target: "/cli/stream", form: "command=show&mode=config", status: http.StatusForbidden, content: hubAnswerHTML, body: hubEditorEntryRefusal},
			{method: http.MethodPost, target: "/cli/mode", form: "mode=terminal", status: http.StatusForbidden, content: hubAnswerHTML, body: hubEditorEntryRefusal},
		})
	})

	t.Run("with the edit permission", func(t *testing.T) {
		serveHubRouteCases(t, s, s.admin, []hubRouteCase{
			{method: http.MethodGet, target: "/config/download", status: http.StatusOK, content: "text/plain", body: "import-original"},
			{method: http.MethodPost, target: "/config/upload", status: http.StatusBadRequest, content: hubAnswerHTML, body: "upload: "},
			{method: http.MethodGet, target: "/admin/?format=json", status: http.StatusOK, content: hubAnswerJSON, body: `"children"`},
			{method: http.MethodGet, target: "/cli", status: http.StatusOK, content: hubAnswerHTML, body: "Ze: CLI"},
			{method: http.MethodPost, target: "/cli", form: "command=top&history=0", status: http.StatusOK, content: hubAnswerHTML},
			{method: http.MethodGet, target: "/cli/complete?mode=config", status: http.StatusOK, content: hubAnswerJSON},
			{method: http.MethodPost, target: "/cli/terminal", form: "command=top&mode=config&history=0", status: http.StatusOK, content: hubAnswerJSON},
			// The stream refuses this mode, so the answer is the mode handler's.
			{method: http.MethodPost, target: "/cli/mode", form: "mode=terminal", status: http.StatusOK, content: hubAnswerHTML},
			{method: http.MethodPost, target: "/cli/view/action", form: "handle=ended&action=stop", status: http.StatusGone, content: hubAnswerHTML, body: "This live monitor has ended."},
			{method: http.MethodGet, target: "/config/inspect/form?command=show+config+supplied+validation", status: http.StatusOK, content: hubAnswerHTML, body: "graphical-supplied-inputs"},
			{method: http.MethodPost, target: "/config/inspect?x=1", status: http.StatusBadRequest, content: hubAnswerHTML, body: "Submit inspection choices in the form body."},
			{method: http.MethodPost, target: "/tools/related/run", status: http.StatusBadRequest, content: hubAnswerHTML, body: "missing tool_id"},
		})
	})

	t.Run("events", func(t *testing.T) {
		// The stream ends when the client leaves, so this reads the headers
		// alone and cancels.
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, s.base+"/events", http.NoBody)
		require.NoError(t, err)
		request.AddCookie(s.admin)
		response, err := s.client.Do(request)
		require.NoError(t, err)
		require.NoError(t, response.Body.Close())
		assert.Equal(t, http.StatusOK, response.StatusCode)
		assert.Equal(t, "text/event-stream", response.Header.Get("Content-Type"))
	})
}

// TestNewFileEditorFactoryOpensAbsentConfig verifies that newFileEditorFactory
// opens a nonexistent stored configuration via cli.NewIsolatedCreatingEditor,
// validates candidates, runs the mount's commit scope on first commit, and
// mounts under zeweb.NewFileEditorMount without hub confirm-window hooks.
func TestNewFileEditorFactoryOpensAbsentConfig(t *testing.T) {
	store, err := storage.Create(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })

	schema, err := config.YANGSchema()
	require.NoError(t, err)

	validate := func(candidate, path string) error {
		return nil
	}
	const fileName = "client-edge-01.conf"
	mgr := zeweb.NewEditorManager(store, fileName, schema, newFileEditorFactory(store, validate), newEditSessionFactory())
	t.Cleanup(func() { require.NoError(t, mgr.Close()) })

	var recordedScope bool
	mgr.SetCommitScope(func(username string, run func() (string, error)) error {
		recordedScope = true
		assert.Equal(t, "alice", username)
		content, commitErr := run()
		require.NoError(t, commitErr)
		assert.Contains(t, content, "edge-router")
		return nil
	})

	renderer, err := zeweb.NewRenderer()
	require.NoError(t, err)
	other := &zeweb.OtherEditors{}
	other.Register(func() bool { return true })

	handler := zeweb.NewFileEditorMount([]string{"edit", "edge-01"}, zeweb.EditorParts{
		Renderer:     renderer,
		Schema:       schema,
		Manager:      mgr,
		UIMode:       zeweb.UIModeFinder,
		Authenticate: func(next http.Handler) http.Handler { return zeweb.AccountMiddleware("alice", next) },
		OtherEditors: other,
	})

	getRec := httptest.NewRecorder()
	handler.ServeHTTP(getRec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/edit/edge-01/show/", http.NoBody))
	require.Equal(t, http.StatusOK, getRec.Code, getRec.Body.String())
	assert.Contains(t, getRec.Body.String(), `data-editor-prefix="/edit/edge-01"`)

	require.NoError(t, mgr.SetValue("alice", []string{"system"}, "host", "edge-router"))
	_, err = mgr.CommitNow("alice")
	require.NoError(t, err)
	assert.True(t, recordedScope)
	assert.True(t, store.Exists(fileName))
}
