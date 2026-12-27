// Related: editor_mount.go -- the mount these tests drive
// Related: editor_routes.go -- the table they pin
// Related: handler_golden_test.go -- newWebGoldenEnv, the handwritten mux the mount is compared with

package web

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/test/golden"
)

// editorAddress is what one address of the editor asks for today.
type editorAddress struct {
	pattern string
	// edit is true when the route itself asks for the edit permission.
	edit bool
	// origin is true when the route refuses a changing request from another
	// origin.
	origin bool
	// hub is true when only the hub's own editor serves the address.
	hub bool
}

// editorAddresses is written by hand and not derived from the table, because it
// is what the table is checked against.
var editorAddresses = []editorAddress{
	{pattern: "/fragment/detail"},
	{pattern: "POST /config/set/", origin: true},
	{pattern: "POST /config/form/", origin: true},
	{pattern: "POST /config/add/", origin: true},
	{pattern: "GET /config/add-form/", edit: true},
	{pattern: "POST /config/rename/", origin: true},
	{pattern: "POST /config/delete/", origin: true},
	{pattern: "POST /config/action", origin: true},
	{pattern: "POST /config/import", origin: true},
	{pattern: "GET /config/changes"},
	{pattern: "/config/diff"},
	{pattern: "/config/diff-close"},
	{pattern: "/config/commit", origin: true},
	{pattern: "/config/commit/", origin: true},
	{pattern: "POST /config/discard", origin: true},
	{pattern: "POST /config/discard/", origin: true},
	{pattern: "GET /config/recover"},
	{pattern: "POST /config/recover", origin: true},
	{pattern: "GET /config/download", edit: true, hub: true},
	{pattern: "POST /config/upload", edit: true, origin: true, hub: true},
	{pattern: "GET /config/inspect/form", hub: true},
	{pattern: "POST /config/inspect", origin: true, hub: true},
	{pattern: "/events", hub: true},
	{pattern: "/admin/", edit: true, origin: true, hub: true},
	{pattern: "GET /cli", hub: true},
	{pattern: "POST /cli", origin: true, hub: true},
	{pattern: "/cli/complete", hub: true},
	{pattern: "POST /cli/terminal", origin: true, hub: true},
	{pattern: "POST /cli/stream", origin: true, hub: true},
	{pattern: "POST /cli/view/action", origin: true, hub: true},
	{pattern: "POST /cli/mode", origin: true, hub: true},
	{pattern: "POST /tools/related/run", origin: true, hub: true},
}

// editorCatchAllAddresses are the addresses the hub's "/" answers.
var editorCatchAllAddresses = []editorAddress{
	{pattern: "/show"},
	{pattern: "/show/"},
	{pattern: "/config/edit"},
	{pattern: "/config/edit/"},
	{pattern: "/fragment/detail/"},
	{pattern: "/monitor", hub: true},
	{pattern: "/monitor/", hub: true},
	{pattern: "/", hub: true},
}

// everyEditorAddress answers the registered addresses and the catch-all ones. A
// catch-all row states its access as a registered row does, so every check of
// an access runs over both.
func everyEditorAddress() []editorAddress {
	return append(append([]editorAddress{}, editorAddresses...), editorCatchAllAddresses...)
}

// editorReadOnlyRefusal is what RequireEditAuthz answers, and no handler does.
const editorReadOnlyRefusal = "forbidden: this account has read-only access"

// newGeneralMountMux serves the general mount the way startWebServer does, from
// the parts env was built from.
func newGeneralMountMux(t *testing.T, env *webGoldenEnv) (*http.ServeMux, http.Handler) {
	t.Helper()

	p := env.parts
	hubPages := p.Renderer.OnHubEditor(p.OtherEditors)
	terminal := HandleCLITerminalWithDispatchAuthorizerAndAudit(p.Manager, p.Schema, p.Tree, p.Dispatch, p.Authorizer, nil)
	mount := NewGeneralEditorMount(p, HubHandlers{
		Events: p.Broker,
		Admin: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPost {
				HandleAdminExecute(hubPages, p.Dispatch, StaticCommandTree(nil))(w, r)
				return
			}
			HandleAdminView(hubPages, StaticCommandTree(webGoldenCommandTree()))(w, r)
		}),
		CLIPage:    HandleCLIPageHTTP(hubPages, false, p.Manager),
		CLICommand: HandleCLICommandWithAuthorizer(p.Manager, p.Schema, hubPages, p.Authorizer),
		CLIComplete: HandleCLICompleteWithCommandCompleter(
			newCompleter(t), cli.NewCommandCompleter(webGoldenCommandTree()), p.Manager, p.Schema),
		CLITerminal: terminal,
		CLIStream: HandleCLITerminalStream(p.Manager, terminal,
			func(_ context.Context, _ plugin.CallerIdentity, input string, out io.Writer) (bool, error) {
				if input != "monitor fixture" {
					return false, nil
				}
				_, err := io.WriteString(out, "monitoring: fixture\nfixture event received\n")
				return true, err
			}),
		CLIViewAction: http.HandlerFunc(NewCLIViewTransport(nil, nil).Action),
		CLIMode:       HandleCLIModeToggle(p.Manager, p.Schema, hubPages),
		Download:      HandleConfigDownload(p.Manager, nil),
		Upload:        HandleConfigUpload(p.Manager, webGoldenValidate, p.Manager.configPath, p.Authorizer, nil),
		InspectForm:   HandleSuppliedInspectionForm(hubPages, p.CommandTrees),
		Inspect:       HandleSuppliedInspection(hubPages, p.Manager, env.inspect, p.CommandTrees, p.Authorizer),
		RelatedTool:   HandleRelatedToolRun(hubPages, p.Schema, p.Tree, p.Manager, p.Dispatch),
	})

	mux := http.NewServeMux()
	for _, route := range mount.Routes() {
		mux.Handle(route.Pattern, route.Handler)
	}
	catchAll := mount.CatchAll()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			http.Redirect(w, r, "/show/", http.StatusFound)
			return
		}
		catchAll.ServeHTTP(w, r)
	})
	return mux, serverHandler(mux)
}

// editorProbe is one request to the address of a pattern. A pattern with no
// method gets a POST, the method the origin check reads. The row "/" gets an
// address no other row takes, because the hub redirects "/" itself.
func editorProbe(pattern string) webHandlerCase {
	method, target, found := strings.Cut(pattern, " ")
	if !found {
		method, target = http.MethodPost, pattern
	}
	if target == "/" {
		target = "/nothing-here"
	}
	return webHandlerCase{Method: method, Target: target, Stream: target == "/events"}
}

// TestEditorMountGeneralAddressesUnchanged holds the general mount to the
// addresses, the checks and the bytes the hub's editor had when the hub
// registered each route itself.
//
// VALIDATES: every address of the hub's editor is served at the same pattern,
// behind the same checks, with the bytes the handwritten mux answers.
// PREVENTS: a row that loses its origin or edit check, an address that moves,
// and a "/show/" registration that turns "/show" into a redirect.
func TestEditorMountGeneralAddressesUnchanged(t *testing.T) {
	env := newWebGoldenEnv(t, false)
	mux, handler := newGeneralMountMux(t, env)

	t.Run("patterns", func(t *testing.T) {
		var wantRegistered, wantCatchAll, wantHub []string
		for _, address := range editorAddresses {
			wantRegistered = append(wantRegistered, address.pattern)
			if address.hub {
				wantHub = append(wantHub, address.pattern)
			}
		}
		for _, address := range editorCatchAllAddresses {
			wantCatchAll = append(wantCatchAll, address.pattern)
			if address.hub {
				wantHub = append(wantHub, address.pattern)
			}
		}

		registered, catchAll := EditorRoutePatterns()
		assert.ElementsMatch(t, wantRegistered, registered)
		assert.ElementsMatch(t, wantCatchAll, catchAll)

		var served []string
		for _, route := range NewGeneralEditorMount(env.parts, everyHubHandler()).Routes() {
			served = append(served, route.Pattern)
		}
		assert.ElementsMatch(t, wantRegistered, served, "the mount must serve every registered row")

		var hubOnly []string
		for _, row := range editorRoutes() {
			switch row.scope {
			case editorRouteHubOnly:
				hubOnly = append(hubOnly, row.pattern)
			case editorRouteEveryMount:
			case editorRouteScopeUnspecified:
				t.Errorf("the row %s does not say which mounts serve it", row.pattern)
			}
		}
		assert.ElementsMatch(t, wantHub, hubOnly)
	})

	t.Run("anonymous", func(t *testing.T) {
		for _, address := range everyEditorAddress() {
			probe := editorProbe(address.pattern)
			probe.Anonymous = true
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, webGoldenRequest(t, env, probe))
			assert.Equal(t, http.StatusSeeOther, rec.Code, address.pattern)
			assert.True(t, strings.HasPrefix(rec.Header().Get("Location"), "/login?"),
				"%s sends an anonymous request to %q", address.pattern, rec.Header().Get("Location"))
		}
	})

	t.Run("another origin", func(t *testing.T) {
		for _, address := range everyEditorAddress() {
			req := webGoldenRequest(t, env, editorProbe(address.pattern))
			req.Header.Set("Origin", "https://elsewhere.example")
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if address.origin {
				assert.Equal(t, http.StatusForbidden, rec.Code, address.pattern)
				assert.Equal(t, "forbidden\n", rec.Body.String(), address.pattern)
				continue
			}
			assert.NotEqual(t, http.StatusForbidden, rec.Code, address.pattern)
		}
	})

	// Both refusals apply to these requests, so the answer also shows that the
	// edit permission is asked for before the origin is read.
	t.Run("no edit permission, another origin", func(t *testing.T) {
		denied := newWebGoldenEnv(t, true)
		_, deniedHandler := newGeneralMountMux(t, denied)
		for _, address := range everyEditorAddress() {
			req := webGoldenRequest(t, denied, editorProbe(address.pattern))
			req.Header.Set("Origin", "https://elsewhere.example")
			rec := httptest.NewRecorder()
			deniedHandler.ServeHTTP(rec, req)
			if address.edit {
				assert.Equal(t, http.StatusForbidden, rec.Code, address.pattern)
				assert.Equal(t, editorReadOnlyRefusal+"\n", rec.Body.String(), address.pattern)
				continue
			}
			assert.NotContains(t, rec.Body.String(), editorReadOnlyRefusal, address.pattern)
		}
	})

	t.Run("fixtures", func(t *testing.T) {
		if golden.Updating() {
			t.Skip("TestWebHandlerGoldenOutput captures these fixtures from the handwritten mux")
		}
		editorPatterns := map[string]bool{"/": true}
		for _, address := range editorAddresses {
			editorPatterns[address.pattern] = true
		}
		compared := map[string]bool{}
		for _, c := range webHandlerGoldenCases {
			_, pattern := env.mux.Handler(webGoldenRequest(t, env, c))
			if !editorPatterns[pattern] {
				continue
			}
			_, mounted := mux.Handler(webGoldenRequest(t, env, c))
			require.Equal(t, pattern, mounted, "%s %s reaches another route", c.Method, c.Target)
			compared[pattern] = true

			t.Run(c.Name, func(t *testing.T) {
				if c.Setup != nil {
					c.Setup(t)
				}
				caseEnv := newWebGoldenEnv(t, c.ReadOnly, c.Authorizer)
				if c.EditorSetup != nil {
					c.EditorSetup(t, caseEnv.editors)
				}
				_, caseHandler := newGeneralMountMux(t, caseEnv)
				rec := httptest.NewRecorder()
				caseHandler.ServeHTTP(rec, webGoldenRequest(t, caseEnv, c))
				if c.CheckResponse != nil {
					c.CheckResponse(t, rec)
				}
				golden.Compare(t, filepath.Join("testdata", webHandlerFixtures, c.Name+".txt"),
					golden.Response(rec, append([]golden.Rewrite{golden.VersionHeader}, c.Rewrites...)))
			})
		}
		for pattern := range editorPatterns {
			assert.True(t, compared[pattern], "no fixture compares %s", pattern)
		}
	})

	t.Run("catch-all", func(t *testing.T) {
		rewrites := []golden.Rewrite{golden.VersionHeader, webDashboardRewrite}
		for _, target := range []string{
			"/show", "/monitor", "/config/edit", "/config/edit/", "/config/edit/bgp/", "/show/", "/show/bgp/",
			"/show%2Fbgp", "/monitor/", "/monitor/bgp/", "/fragment/detail/bgp/", "/config/set/bgp", "/nothing-here",
		} {
			for _, mode := range []string{uiModeTokenFinder, uiModeTokenWorkbench} {
				c := webHandlerCase{Method: http.MethodGet, Target: target, Cookies: map[string]string{uiModeSwitchCookie: mode}}
				_, pattern := mux.Handler(webGoldenRequest(t, env, c))
				assert.Equal(t, "/", pattern, "%s must stay with the hub's catch-all", target)

				want, got := httptest.NewRecorder(), httptest.NewRecorder()
				env.handler.ServeHTTP(want, webGoldenRequest(t, env, c))
				handler.ServeHTTP(got, webGoldenRequest(t, env, c))
				assert.Equal(t, string(golden.Response(want, rewrites)), string(golden.Response(got, rewrites)),
					"%s in %s mode", target, mode)

				if target == "/show" || target == "/monitor" {
					assert.Equal(t, http.StatusOK, got.Code, target)
					assert.Empty(t, got.Header().Get("Location"), "%s must not redirect", target)
					assert.NotContains(t, got.Body.String(), `data-ui-mode="workbench"`, target)
				}
			}
		}
	})
}

// everyHubHandler sets every field, for a mount whose patterns alone are read.
func everyHubHandler() HubHandlers {
	h := http.NotFoundHandler()
	return HubHandlers{
		Events: h, Admin: h, CLIPage: h, CLICommand: h, CLIComplete: h, CLITerminal: h, CLIStream: h,
		CLIViewAction: h, CLIMode: h, Download: h, Upload: h, InspectForm: h, Inspect: h, RelatedTool: h,
	}
}

// editorOrderAuthorizer records when the edit permission is asked for.
type editorOrderAuthorizer struct{ ask func() bool }

func (a editorOrderAuthorizer) Authorize(_, _, _ string, _ bool) bool { return a.ask() }

// TestEditorMountChecksRunInOrder drives one route of a mount that has a
// prefix.
//
// VALIDATES: authentication sees the address the browser asked for and no
// mount; the handler sees the address without the prefix, and its mount.
// PREVENTS: a login that returns the browser to an address without its prefix,
// and a handler that cannot tell which editor it serves.
func TestEditorMountChecksRunInOrder(t *testing.T) {
	var steps []string
	mount := &EditorMount{prefix: "/elsewhere", parts: EditorParts{
		Authorizer: editorOrderAuthorizer{ask: func() bool {
			steps = append(steps, "edit permission")
			return true
		}},
		Authenticate: func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, mounted := editorMountFrom(r.Context())
				assert.False(t, mounted, "no request reaches the mount before it is authenticated")
				assert.Equal(t, "/elsewhere/config/set/bgp", r.URL.Path)
				steps = append(steps, "authentication")
				next.ServeHTTP(w, r.WithContext(withUsername(r.Context(), webGoldenUser)))
			})
		},
	}}
	handler := mount.protect(editorRouteEditChange, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, mounted := editorMountFrom(r.Context())
		assert.True(t, mounted)
		assert.Same(t, mount, got)
		assert.Equal(t, "/config/set/bgp", r.URL.Path)
		steps = append(steps, "handler")
		w.WriteHeader(http.StatusNoContent)
	}))

	serve := func(origin string) *httptest.ResponseRecorder {
		steps = nil
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/elsewhere/config/set/bgp", http.NoBody)
		req.Header.Set("Origin", origin)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	assert.Equal(t, http.StatusNoContent, serve("https://example.com").Code)
	assert.Equal(t, []string{"authentication", "edit permission", "handler"}, steps)

	assert.Equal(t, http.StatusForbidden, serve("https://elsewhere.example").Code)
	assert.Equal(t, []string{"authentication", "edit permission"}, steps,
		"the origin is read after the edit permission and before the handler")
}

// TestEditorMountRefusesAnIncompleteRow builds the two mistakes a new row can
// make.
//
// VALIDATES: a row with no stated access, and a hub handler left unset, stop
// the server at start.
// PREVENTS: a route served without the check its author forgot.
func TestEditorMountRefusesAnIncompleteRow(t *testing.T) {
	mount := &EditorMount{parts: EditorParts{Authenticate: func(next http.Handler) http.Handler { return next }}}
	assert.Panics(t, func() { mount.protect(editorRouteAccessUnspecified, http.NotFoundHandler()) })

	env := newWebGoldenEnv(t, false)
	hub := everyHubHandler()
	hub.Download = nil
	assert.PanicsWithValue(t, "BUG: web: the editor route GET /config/download has no handler", func() {
		NewGeneralEditorMount(env.parts, hub).Routes()
	})
}
