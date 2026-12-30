// Related: editor_mount.go -- the mount these tests drive
// Related: editor_routes.go -- the table they pin
// Related: handler_golden_test.go -- newWebGoldenEnv, the handwritten mux the mount is compared with

package web

import (
	"context"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/net/html"

	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/test/golden"
	"github.com/ze-software/ze/internal/test/yangtest"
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

// markupAddress is an attribute of an answer that holds an address.
type markupAddress struct {
	element, attribute, value string
}

// addressAttributes are the attributes a browser, htmx or cli.js reads an
// address from.
var addressAttributes = map[string]bool{
	"href": true, "src": true, "action": true, "formaction": true,
	"hx-get": true, "hx-post": true, "hx-put": true, "hx-patch": true, "hx-delete": true,
	"hx-push-url": true, "hx-replace-url": true,
	"data-url": true, "data-base-url": true,
}

// hubPath finds an address of the hub in an attribute that addressAttributes
// does not name.
var hubPath = regexp.MustCompile(`^/(?:show|config|fragment|monitor|cli|tools|admin|events|portal)(?:[/?]|$)`)

// readMarkupAddresses answers the addresses in the markup of an answer.
func readMarkupAddresses(t *testing.T, rec *httptest.ResponseRecorder) []markupAddress {
	t.Helper()
	if !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") {
		return nil
	}
	root, err := html.Parse(strings.NewReader(rec.Body.String()))
	require.NoError(t, err)
	var found []markupAddress
	for node := range root.Descendants() {
		if node.Type != html.ElementNode {
			continue
		}
		for _, attribute := range node.Attr {
			if addressAttributes[attribute.Key] || hubPath.MatchString(attribute.Val) {
				found = append(found, markupAddress{node.Data, attribute.Key, attribute.Val})
			}
		}
	}
	return found
}

// strayMarkup answers the addresses in the markup of an answer that leave the
// mount of the other file. An asset of the web interface has one address for
// every mount.
func strayMarkup(t *testing.T, rec *httptest.ResponseRecorder) []string {
	t.Helper()
	var stray []string
	for _, address := range readMarkupAddresses(t, rec) {
		switch {
		case otherMountServes(address.value), strings.HasPrefix(address.value, "/assets/"):
			continue
		case address.attribute == "hx-push-url" && (address.value == "true" || address.value == "false"):
			continue
		}
		stray = append(stray, address.element+" "+address.attribute+"="+address.value)
	}
	return stray
}

// mountPage is one page or fragment of an editor, asked of the mount of another
// file. Its Target has no prefix.
type mountPage struct {
	webHandlerCase
	setup  func(t *testing.T, mgr *EditorManager)
	status int
	// draws holds the addresses the answer must hold, each as the attribute and
	// the path without the prefix. They show that the answer drew the component
	// the page is here for.
	draws []string
	// says holds parts of the answer, with its entities decoded. They show which
	// of two answers with the same status and the same addresses it is.
	says []string
	// manager builds the manager of the file. Nil means newOtherManager.
	manager func(t *testing.T) *EditorManager
}

// serve asks a new mount of another file for the page, and requires the status
// and the text of the page.
func (p mountPage) serve(t *testing.T, env *webGoldenEnv) *httptest.ResponseRecorder {
	t.Helper()
	parts := env.parts
	if p.manager == nil {
		parts.Manager = newOtherManager(t, parts.Schema)
	} else {
		parts.Manager = p.manager(t)
	}
	handler := serveMountOf(t, parts)
	if p.setup != nil {
		p.setup(t, parts.Manager)
	}
	request := p.webHandlerCase
	request.Target = otherPrefix + request.Target
	rec := serveCase(t, handler, env, request)
	require.Equal(t, p.status, rec.Code, rec.Body.String())
	for _, text := range p.says {
		require.Contains(t, html.UnescapeString(rec.Body.String()), text)
	}
	return rec
}

// committingManager builds the manager of a file that passes the validation of
// a commit, which the file of newOtherManager is not written for.
func committingManager(t *testing.T) *EditorManager {
	t.Helper()
	mgr, _ := newPromotingEditorManagerOver(t, windowCommittedConfig)
	return mgr
}

// blockedChange leaves a change that validation refuses to commit: a password
// that is no hash is a warning, which blocks a commit that is not forced.
func blockedChange(t *testing.T, mgr *EditorManager) {
	t.Helper()
	require.NoError(t, mgr.SetValue(webGoldenUser, []string{"system", "authentication", "user", "bob"}, "password", "notahash"))
}

// contestedChange leaves a change of the account, and another value that bob
// has pending for the same leaf.
func contestedChange(t *testing.T, mgr *EditorManager) {
	t.Helper()
	pendingRouterChange(t, mgr)
	require.NoError(t, mgr.SetValue("bob", []string{"bgp"}, "router-id", "9.9.9.10"))
}

// savedRevision commits one change, which saves a revision of the file.
func savedRevision(t *testing.T, mgr *EditorManager) {
	t.Helper()
	pendingRouterChange(t, mgr)
	_, err := mgr.CommitNow(webGoldenUser)
	require.NoError(t, err)
}

// unappliedCommits answers the three answers to a commit that did not apply.
// Each is the open window with the status of a commit that did.
func unappliedCommits() []mountPage {
	commit := func(name string, setup func(*testing.T, *EditorManager), says string) mountPage {
		return mountPage{Name: name, Method: http.MethodPost, Target: reviewRoute, HTMX: true,
			setup: setup, status: http.StatusOK, manager: committingManager,
			draws: []string{"hx-post /config/commit", "hx-get /config/diff-close"},
			says:  []string{`class="diff-modal open"`, says}}
	}
	return []mountPage{
		commit("a refused commit", blockedChange, "Commit failed:\ncommit blocked:"),
		commit("a commit that meets a conflict", contestedChange, "Commit conflicts:\n"),
		commit("a commit of nothing", nil, contract.CommitNothingPending),
	}
}

// pendingRouterChange leaves one change of the account in the candidate.
func pendingRouterChange(t *testing.T, mgr *EditorManager) {
	t.Helper()
	require.NoError(t, mgr.SetValue(webGoldenUser, []string{"bgp"}, "router-id", "9.9.9.9"))
}

// mountPages answers every kind of page and fragment that a mount of another
// file serves with markup.
func mountPages() []mountPage {
	get := func(name, target string, draws ...string) mountPage {
		return mountPage{Name: name, Method: http.MethodGet, Target: target, status: http.StatusOK, draws: draws}
	}
	action := func(name string, form url.Values, draws ...string) mountPage {
		return mountPage{Name: name, Method: http.MethodPost, Target: "/config/action", Form: form.Encode(), HTMX: true,
			setup: pendingRouterChange, status: http.StatusOK, draws: draws}
	}
	reader := func(p mountPage) mountPage {
		p.Name += ", for a reader"
		p.ReadOnly = true
		return p
	}
	htmx := func(p mountPage) mountPage {
		p.Name += ", by htmx"
		p.HTMX = true
		return p
	}
	after := func(setup func(*testing.T, *EditorManager), p mountPage) mountPage {
		p.setup = setup
		return p
	}
	failed := func(p mountPage) mountPage {
		p.status = http.StatusInternalServerError
		return p
	}

	// post is a request by htmx whose answer replaces a part of the page.
	post := func(name, target string, form url.Values, says string, draws ...string) mountPage {
		return mountPage{Name: name, Method: http.MethodPost, Target: target, Form: form.Encode(), HTMX: true,
			status: http.StatusOK, says: []string{says}, draws: draws}
	}
	committing := func(setup func(*testing.T, *EditorManager), p mountPage) mountPage {
		p.setup, p.manager = setup, committingManager
		return p
	}

	// The first address is the finder's, and the others are the table's.
	table := []string{"href /show/bgp/peer/", "data-url /show/bgp/peer/alpha/", "href /show/bgp/peer/alpha/",
		"hx-push-url /show/bgp/peer/alpha/", "hx-get /config/add-form/bgp/peer/", "hx-post /config/set/bgp/peer/alpha/connection/remote"}
	pathBar := []string{"href /show/", "hx-get /fragment/detail", "hx-push-url /show/"}
	bar := []string{"hx-get /config/diff", "hx-post /config/discard"}
	peer := func(name string) url.Values {
		return url.Values{"name": {name}, "field:connection/remote/ip": {"192.0.2.1"},
			"field:session/asn/local": {"65000"}, "field:session/asn/remote": {"65001"}}
	}
	members := func(second string) url.Values {
		return url.Values{"leaf": {"cidr"}, "collection": {"true"}, "operation": {"save"}, "member": {"10.0.0.1", second}}
	}
	refusedMembers := post("a refused list of values", "/config/set/policy/address-group/blocked", members(""), "A member has no value.")
	refusedMembers.status = http.StatusBadRequest
	// The finder draws its add button in the column of a list that has no table.
	// A group is such a list, and the peers of a group are a list with one.
	inGroup := after(func(t *testing.T, mgr *EditorManager) {
		t.Helper()
		require.NoError(t, mgr.CreateEntry(webGoldenUser, []string{"bgp", "group", "edge"}))
	}, post("an added entry below a list with no table", "/config/add/bgp/group/edge/peer/", peer("gamma"), `data-row-key="gamma"`,
		"data-base-url /show/bgp/group/", "href /show/bgp/group/edge/", "hx-get /config/add-form/bgp/group/edge/peer/"))
	history := action("the history with a saved revision", url.Values{"action": {"history"}, "path": {"bgp"}}, "hx-push-url /show/bgp/", "hx-post /config/action")
	history.says = []string{`id="graphical-revisions"`, `id="graphical-restore-1"`, `name="action" value="rollback"`}

	// The leaves of bgp have each of the four inputs: a choice, a truth value, a
	// number and a text.
	container := get("a container", "/show/bgp/", "href /show/", "hx-push-url /show/bgp/", "hx-post /config/import", "hx-post /config/set/bgp")
	container.says = []string{`class="ze-field-select"`, `class="ze-tristate"`, `inputmode="numeric"`, `value="` + otherRouterID + `"`}

	recovery := failed(after(webGoldenCorruptChangeFile, get("a corrupt candidate", "/show/", "href /config/recover")))
	pages := []mountPage{
		get("the root", "/show/", "href /show/bgp/", "hx-push-url /show/bgp/",
			"hx-get "+fragmentURL("bgp"), "hx-get /config/diff", "hx-post /config/discard", "hx-post /config/commit", "hx-get /config/diff-close"),
		// Only the answer to htmx draws the path bar, whose first link is the root.
		htmx(get("the root", "/show/", pathBar...)),
		reader(get("the root", "/show/", "href /show/bgp/")),
		get("a list with no table", "/show/bgp/group/", "data-base-url /show/bgp/group/"),
		container,
		reader(get("a container", "/show/bgp/", "href /show/")),
		after(pendingRouterChange, get("a container with a pending change", "/show/bgp/", "hx-get /config/diff")),
		get("a list", "/show/bgp/peer/", append(table, "href /show/bgp/")...),
		reader(get("a list", "/show/bgp/peer/", "href /show/bgp/peer/alpha/")),
		htmx(get("a list", "/show/bgp/peer/", table...)),
		get("an entry", "/show/bgp/peer/alpha/", "href /show/bgp/peer/", "hx-get "+fragmentURL("bgp/peer")),
		get("an entry with a list of values", "/show/policy/address-group/blocked/", "hx-post /config/set/policy/address-group/blocked"),
		get("an edit page", "/config/edit/bgp/peer/", table...),
		htmx(get("a fragment", "/fragment/detail?path=bgp%2Fpeer", table...)),
		get("the form of a new entry", "/config/add-form/bgp/peer/", "hx-post /config/add/bgp/peer/"),
		after(pendingRouterChange, get("the commit bar", "/config/changes", "hx-get /config/diff", "hx-post /config/discard")),
		after(pendingRouterChange, get("the open review", "/config/diff", "hx-post /config/commit", "hx-get /config/diff-close")),
		get("the closed review", "/config/diff-close", "hx-post /config/commit", "hx-get /config/diff-close"),
		after(pendingRouterChange, get("the commit page", "/config/commit/", "hx-get /config/diff")),
		recovery,
		// htmx gets the panel with status 200, on the hub's own editor too.
		htmx(after(webGoldenCorruptChangeFile, get("a corrupt candidate", "/show/", "href /config/recover"))),
		after(webGoldenCorruptChangeFile, get("the recovery page", "/config/recover", "href /show/")),
		action("the history", url.Values{"action": {"history"}, "path": {"bgp"}}, "hx-push-url /show/bgp/", "hx-get /config/diff"),
		action("a deletion", url.Values{"action": {"delete"}, "path": {"bgp/peer/beta"}}, table...),
		{Name: "an import", Method: http.MethodPost, Target: "/config/import", Form: importedHost().Encode(), HTMX: true,
			status: http.StatusOK, draws: []string{"href /show/bgp/", "hx-post /config/import", "hx-get /config/diff"}},
		committing(savedRevision, history),
		post("an added entry", "/config/add/bgp/peer/", peer("gamma"), `data-row-key="gamma"`, slices.Concat(table, bar, []string{"href /show/bgp/"})...),
		inGroup,
		post("a refused entry", "/config/add/bgp/peer/", peer("alpha"), `entry "alpha" already exists`, table[1:]...),
		post("a saved value", "/config/set/bgp/", url.Values{"leaf": {"router-id"}, "value": {"9.9.9.9"}}, `value="9.9.9.9"`,
			append([]string{"hx-post /config/set/bgp"}, bar...)...),
		post("a saved cell", "/config/set/bgp/peer/alpha/connection/remote", url.Values{"leaf": {"ip"}, "value": {"192.0.2.7"}}, `value="192.0.2.7"`,
			append([]string{"hx-post /config/set/bgp/peer/alpha/connection/remote"}, bar...)...),
		post("a saved list of values", "/config/set/policy/address-group/blocked", members("10.0.0.2"), `value="10.0.0.2/32"`,
			append([]string{"hx-post /config/set/policy/address-group/blocked"}, bar...)...),
		refusedMembers,
		post("a saved form", "/config/form/bgp/", url.Values{"field:router-id": {"9.9.9.9"}}, "1 pending change", bar...),
		committing(pendingRouterChange, post("an applied commit", reviewRoute, url.Values{}, `class="diff-modal"`,
			append([]string{"hx-post /config/commit", "hx-get /config/diff-close"}, bar...)...)),
	}
	return append(pages, unappliedCommits()...)
}

// TestInlineListStaysInMount opens a list of one-line entries on the mount of
// another file. No module of Ze has such a list, so the test states one, and
// the manager holds no entry of it.
//
// VALIDATES: AC-21: the form that adds an entry posts below the prefix.
// PREVENTS: an entry added to the hub's own configuration.
// MUTATION: write the form of graphicalInlineList without pageAddress.
func TestInlineListStaysInMount(t *testing.T) {
	mgr, _ := newPromotingEditorManagerOver(t, windowCommittedConfig)
	schema := config.NewSchema()
	schema.Define("routes", config.InlineList(config.TypeString, config.Field("description", config.Leaf(config.TypeString))))
	rec := httptest.NewRecorder()
	serveMountAt(t, otherPrefix, mgr, schema).ServeHTTP(rec,
		httptest.NewRequestWithContext(t.Context(), http.MethodGet, otherPrefix+"/show/routes/", http.NoBody))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `hx-post="`+otherPrefix+`/config/add/routes"`)
	assertStaysInMount(t, rec)
}

// TestDeviceMountDrawsNoRelatedTools opens a list that declares a related tool
// for its table and one for each row. The shipped schema declares row tools
// only, so the test compiles a module of its own.
//
// VALIDATES: AC-21: the mount of another file draws neither tool, with and
// without the cookie that asks for the Workbench. The Workbench of the hub draws
// both for the same list.
// PREVENTS: a button on the page of another file that runs a command on the hub.
// MUTATION: call enrichWorkbenchTable on the data of HandleFragment.
func TestDeviceMountDrawsNoRelatedTools(t *testing.T) {
	const module = `module ze-web-related-conf {
  yang-version 1.1;
  namespace "urn:ze:web-related";
  prefix probe;
  import ze-extensions { prefix ze; }
  container lab {
    list probe {
      key "name";
      unique "address";
      ze:related 'id=probe-table; label="Table"; command="show probes"; placement=table';
      ze:related 'id=probe-row; label="Row"; command="show probes ${key}"; placement=row';
      leaf name { type string; }
      leaf address { type string; }
    }
  }
}`
	const content = "lab {\n    probe first {\n        address 192.0.2.1;\n    }\n}\n"
	// The shared parts are built from the shipped schema, before the module
	// takes its place.
	env := newWebGoldenEnv(t, false)
	t.Cleanup(yangtest.UseModule(t, "ze-web-related-conf.yang", module))
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	tree, err := config.ParseTreeWithYANG(content, nil)
	require.NoError(t, err)
	parts := env.parts
	parts.Schema, parts.Tree = schema, tree

	hubParts := parts
	hubParts.Manager = newManagerOf(t, schema, content)
	hub := NewGeneralEditorMount(hubParts, everyHubHandler()).CatchAll()
	parts.Manager = newManagerOf(t, schema, content)
	other := serveMountOf(t, parts)

	tools := []string{"/tools/related/run", `data-tool-id="probe-table"`, `data-tool-id="probe-row"`}
	workbench := map[string]string{uiModeSwitchCookie: uiModeTokenWorkbench}
	list := webHandlerCase{Method: http.MethodGet, Target: "/show/lab/probe/", Cookies: workbench}
	drawn := serveCase(t, hub, env, list)
	require.Equal(t, http.StatusOK, drawn.Code, drawn.Body.String())
	for _, tool := range tools {
		assert.Contains(t, drawn.Body.String(), tool, "the hub's Workbench draws every tool")
	}

	list.Target = otherPrefix + list.Target
	for name, cookies := range map[string]map[string]string{"no cookie": nil, "the Workbench cookie": workbench} {
		t.Run(name, func(t *testing.T) {
			list.Cookies = cookies
			rec := serveCase(t, other, env, list)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			assert.Contains(t, rec.Body.String(), `data-url="`+otherPrefix+`/show/lab/probe/first/"`, "the page draws the row")
			assert.NotContains(t, rec.Body.String(), "/tools/related/run")
			assert.NotContains(t, rec.Body.String(), "data-tool-id")
			assertStaysInMount(t, rec)
		})
	}
}

// TestFileMountDrawsNoHubMenus opens the first page of both editors while the
// hub has a service in its portal menu.
//
// VALIDATES: a page of another file has no switch of the shell, no link to the
// hub's CLI, no portal menu and no event stream. The page of the hub has all.
// PREVENTS: a menu that leaves the file, and a banner about the hub's commits on
// the page of another file.
// MUTATION: answer true from drawsHubPage.
func TestFileMountDrawsNoHubMenus(t *testing.T) {
	const key = "file-mount-probe"
	RegisterPortalService(PortalService{Key: key, Title: "Probe", Path: "/file-mount-probe/"})
	t.Cleanup(func() {
		portalMu.Lock()
		defer portalMu.Unlock()
		portalServices = slices.DeleteFunc(portalServices, func(s PortalService) bool { return s.Key == key })
	})
	env := newWebGoldenEnv(t, false)
	_, hub := newGeneralMountMux(t, env)
	other, _ := serveFileMount(t, env)

	request := webHandlerCase{Method: http.MethodGet, Target: "/show/", Cookies: map[string]string{uiModeSwitchCookie: uiModeTokenFinder}}
	hubPage := serveCase(t, hub, env, request)
	request.Target = otherPrefix + request.Target
	filePage := serveCase(t, other, env, request)
	require.Equal(t, http.StatusOK, hubPage.Code)
	require.Equal(t, http.StatusOK, filePage.Code)
	for _, part := range []string{`data-action="switch-ui"`, `title="Open CLI terminal"`, `data-action="toggle-portal"`, "/assets/sse-client.js"} {
		assert.Contains(t, hubPage.Body.String(), part)
		assert.NotContains(t, filePage.Body.String(), part)
	}
	assert.Contains(t, filePage.Body.String(), `id="theme-toggle"`)
}

// TestReviewOfAFileSaysHowToGoBack opens the review of a change on both editors.
//
// VALIDATES: the review on the mount of another file says that nothing puts the
// file back, and how to go back. The review of the hub does not say it.
// PREVENTS: an operator who waits for a rollback that never comes.
// MUTATION: drop the condition of the sentence in diffModalOpen, or the sentence.
func TestReviewOfAFileSaysHowToGoBack(t *testing.T) {
	const advice = "This configuration file puts nothing back by itself. To go back, restore a saved revision and apply it."
	env := newWebGoldenEnv(t, false)
	_, hub := newGeneralMountMux(t, env)
	other, mgr := serveFileMount(t, env)
	pendingRouterChange(t, env.parts.Manager)
	pendingRouterChange(t, mgr)

	request := webHandlerCase{Method: http.MethodGet, Target: "/config/diff", HTMX: true}
	hubReview := serveCase(t, hub, env, request)
	request.Target = otherPrefix + request.Target
	fileReview := serveCase(t, other, env, request)
	for _, review := range []*httptest.ResponseRecorder{hubReview, fileReview} {
		require.Equal(t, http.StatusOK, review.Code, review.Body.String())
		assert.Contains(t, review.Body.String(), "9.9.9.9")
	}
	assert.NotContains(t, hubReview.Body.String(), advice)
	assert.Contains(t, fileReview.Body.String(), advice)
}

// TestOnlyAReviewSaysHowToGoBack opens the review window of another file with
// nothing to commit in it: after a refused commit, a conflict and a commit of
// nothing, and as a review of no change.
//
// VALIDATES: none of the four says how to go back, because no commit applied and
// none is on offer.
// PREVENTS: a failure that reads as a commit that applied.
// MUTATION: drop v.OffersCommit from the condition in diffModalOpen, or state
// OffersCommit: true in writeCommitModal.
func TestOnlyAReviewSaysHowToGoBack(t *testing.T) {
	env := newWebGoldenEnv(t, false)
	empty := mountPage{Name: "a review of no change", Method: http.MethodGet, Target: "/config/diff", HTMX: true,
		status: http.StatusOK, says: []string{`class="diff-modal open"`}}
	for _, page := range append(unappliedCommits(), empty) {
		t.Run(page.Name, func(t *testing.T) {
			assert.NotContains(t, page.serve(t, env).Body.String(), "puts nothing back by itself")
		})
	}
}

// fieldAndViewComponents answers the inputs of a field, the views and the
// notices, each with data that makes it draw every address it holds. No route
// draws a view.
func fieldAndViewComponents() map[string]templ.Component {
	return map[string]templ.Component{
		"a truth value that is set":     inputBool(webFieldMeta("bool", "true")),
		"a truth value that is not set": inputBool(webFieldMeta("bool", "false")),
		"a truth value with no value":   inputBool(webFieldMeta("bool", "")),
		"a choice":                      inputEnum(webFieldMeta("enum", "igp")),
		"a number":                      inputNumber(webFieldMeta("uint16", "180")),
		"a text":                        inputText(webFieldMeta("string", "london")),
		"the banner":                    notificationBanner(webBannerData()),
		"the breadcrumb view":           configBreadcrumb(configBreadcrumbData{BackURL: "/show/bgp/", Segments: webBreadcrumbs()}),
		"the commit view":               configCommit(webCommitData("diff")),
		"the container view":            configContainer(webConfigViewData()),
		"the list view":                 configList(webConfigListData(true)),
		"the inline list view":          configInlineList(webConfigListData(true)),
		"the notification view":         configNotification(configNotificationData{ChangeCount: 1}),
	}
}

// TestFieldsAndViewsStayInMount draws the inputs, the views and the notices for
// the mount of another file.
//
// VALIDATES: AC-21: every address they hold is below the prefix.
// PREVENTS: a template that no page draws today, and that leads to the hub's own
// configuration on the day one does.
// MUTATION: write one address of any of these templates without pageAddress.
func TestFieldsAndViewsStayInMount(t *testing.T) {
	bare, err := NewRenderer()
	require.NoError(t, err)
	other := bare.onMount(&EditorMount{prefix: otherPrefix, file: otherFile})
	for name, component := range fieldAndViewComponents() {
		rec := httptest.NewRecorder()
		require.NoError(t, other.writeComponent(rec, name, component), name)
		assert.NotEmpty(t, readMarkupAddresses(t, rec), "%s holds no address", name)
		assert.Empty(t, strayMarkup(t, rec), name)
	}
}

// TestPageAddressNeedsAnEditor draws components that hold an address for no
// editor, and asks for the address of a banner of the hub.
//
// VALIDATES: AC-21: the render fails, and the banner has the hub's address.
// PREVENTS: a page of another file that writes the hub's address.
// MUTATION: answer path when no mount is stated, or answer context.Background
// from hubBannerContext.
func TestPageAddressNeedsAnEditor(t *testing.T) {
	bare, err := NewRenderer()
	require.NoError(t, err)
	components := map[string]templ.Component{
		"the page chrome":   breadcrumbInner(chromeData{ActiveUI: uiModeTokenFinder}),
		"the commit bar":    commitBar(LayoutData{}),
		"a saved value":     oobSaveOK(saveOKData{}),
		"the path bar":      pathBarInner(&FragmentData{}),
		"the recovery link": configRecoveryError(configRecoveryErrorData{}),
		"a finder item":     finderItem(ColumnItem{URL: "/show/bgp/", HxPath: "bgp"}),
		"an add form":       addFormOverlay(addFormData{AddURL: "/config/add/bgp/peer/"}),
		"a list of values":  graphicalValues(GraphicalValues{Name: "cidr", Path: "bgp"}, false),
	}
	maps.Copy(components, fieldAndViewComponents())
	for name, component := range components {
		_, err := bare.draw(component)
		require.ErrorIs(t, err, errNoEditorMount, name)
		_, err = bare.OnHubEditor(nil).draw(component)
		require.NoError(t, err, name)
	}

	address, err := pageAddress(hubBannerContext(), "/show/")
	require.NoError(t, err)
	assert.Equal(t, "/show/", address)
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

// TestMountedScriptReadsAddresses inspects assets/cli.js and body attributes
// emitted by editorNameAttributes across general and mounted editors.
//
// VALIDATES: AC-21 -- cli.js removes data-editor-prefix via stripEditorPrefix
// before every /^\/show\// pattern replacement, prefixes every /config/ and
// /fragment/detail path via editorAddress, and carries X-Ze-Editor via
// editorHeaders on every fetch and htmx.ajax request. General pages with one
// editor emit neither data-editor-prefix nor hx-headers:inherited.
// PREVENTS: a mounted list add/rename/delete or CLI request escaping to the
// hub editor or being rejected when another editor is registered.
func TestMountedScriptReadsAddresses(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("assets", "cli.js"))
	require.NoError(t, err)
	script := string(raw)

	showPattern := regexp.MustCompile(`stripEditorPrefix\([^)]*\)\.replace\(/\^\\/show\\//`)
	assert.Len(t, showPattern.FindAllString(script, -1), 3,
		"expected all 3 /^\\/show\\// replacements in cli.js to strip the editor prefix first")

	rawShowReplaces := regexp.MustCompile(`replace\(/\^\\/show\\//`)
	assert.Len(t, rawShowReplaces.FindAllString(script, -1), 3,
		"expected no unwrapped /^\\/show\\// replacements in cli.js")

	// Outside string literals inside editorAddress('/config/...'), editorAddress('/fragment/detail...'),
	// or editorAddress('/show/'), no raw editor endpoint string may be passed to fetch or htmx.ajax.
	for _, snippet := range []string{
		"function editorPrefix()",
		"function editorAddress(path)",
		"function stripEditorPrefix(path)",
		"function editorName()",
		"function editorHeaders(extra)",
		"editorAddress('/config/changes')",
		"editorAddress('/fragment/detail?path='",
		"editorAddress('/show/')",
		"editorAddress(stripEditorPrefix(baseURL).replace(/^\\/show\\//, '/config/add-form/'))",
		"editorAddress(stripEditorPrefix(currentURL || '').replace(/^\\/show\\//, '/config/rename/'))",
		"editorAddress('/config/delete/'",
	} {
		assert.Contains(t, script, snippet)
	}

	assert.NotContains(t, script, "fetch('/config/")
	assert.NotContains(t, script, "htmx.ajax('GET', '/fragment/detail")

	fetchCalls := strings.Count(script, "fetch(") + strings.Count(script, "htmx.ajax(")
	headerCalls := strings.Count(script, "editorHeaders(")
	assert.GreaterOrEqual(t, headerCalls, fetchCalls,
		"every fetch() and htmx.ajax() call in cli.js must forward editorHeaders")

	// Verify body attributes: general mount with no other editors omits both attributes;
	// file mount emits data-editor-prefix and hx-headers:inherited.
	env := newWebGoldenEnv(t, false)
	_, hub := newGeneralMountMux(t, env)
	other, _ := serveFileMount(t, env)

	hubRec := serveCase(t, hub, env, webHandlerCase{Method: http.MethodGet, Target: "/show/"})
	require.Equal(t, http.StatusOK, hubRec.Code)
	assert.NotContains(t, hubRec.Body.String(), "data-editor-prefix")
	assert.NotContains(t, hubRec.Body.String(), "hx-headers:inherited")

	otherRec := serveCase(t, other, env, webHandlerCase{Method: http.MethodGet, Target: otherPrefix + "/show/"})
	require.Equal(t, http.StatusOK, otherRec.Code)
	assert.Contains(t, otherRec.Body.String(), `data-editor-prefix="`+otherPrefix+`"`)
	assert.Contains(t, otherRec.Body.String(), `hx-headers:inherited="{&#34;X-Ze-Editor&#34;:&#34;`+otherPrefix+`/&#34;}"`)
}
