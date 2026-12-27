// Design: docs/architecture/web-interface.md -- the editor mount and its table of routes
// Related: editor_mount_file.go -- the mount these tests drive
// Related: editor_mount_test.go -- the general mount, and the addresses written by hand

package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/confirm"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/internal/test/golden"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// The mount the tests below build. One segment of its address holds a slash, so
// the prefix has an encoded character in it.
const (
	otherPrefix = "/elsewhere/other%2Ffile"
	otherFile   = "other.conf"
)

func otherAddress() []string { return []string{"elsewhere", "other/file"} }

// The router-id of the hub's file (webGoldenConfig), and the one that stands in
// its place in the mounted file. Each tells which file a page shows.
const (
	hubRouterID   = "1.2.3.4"
	otherRouterID = "9.8.7.6"
)

// newOtherManager builds the manager of the mounted file, in a store of its own.
func newOtherManager(t *testing.T, schema *config.Schema) *EditorManager {
	t.Helper()
	return ofAnotherFile(newManagerOf(t, schema, strings.ReplaceAll(webGoldenConfig, hubRouterID, otherRouterID)))
}

// ofAnotherFile makes mgr one that NewFileEditorMount accepts: it takes the
// parts of the hub's own commits away, and gives it a commit scope that only
// runs the commit when it has none.
func ofAnotherFile(mgr *EditorManager) *EditorManager {
	mgr.SetCommitHook(nil)
	mgr.SetCommitOriginHook(nil)
	mgr.SetLiveVerifyHook(nil)
	mgr.SetConfirmWindow(nil)
	if !mgr.hasCommitScope() {
		mgr.SetCommitScope(func(_ string, commit func() (string, error)) error {
			_, err := commit()
			return err
		})
	}
	return mgr
}

// newManagerOf builds the manager of a file that holds content, in a store of
// its own.
func newManagerOf(t *testing.T, schema *config.Schema, content string) *EditorManager {
	t.Helper()
	configPath := filepath.Join(t.TempDir(), otherFile)
	require.NoError(t, os.WriteFile(configPath, []byte(content), 0o600))
	mgr := NewEditorManager(testConfigStore(t, configPath), configPath, schema, testEditorFactory(), testEditSessionFactory())
	t.Cleanup(func() { require.NoError(t, mgr.Close()) })
	return mgr
}

// serveFileMount serves the mount of another file, built from the parts of the
// hub's editor and the manager of that file, which it also answers.
func serveFileMount(t *testing.T, env *webGoldenEnv) (http.Handler, *EditorManager) {
	t.Helper()
	parts := env.parts
	parts.Manager = newOtherManager(t, parts.Schema)
	return serveMountOf(t, parts), parts.Manager
}

// serveMountOf registers a mount built from parts on a mux of the hub's kind.
// No request of a test may reach "/", which is where the hub's own editor is. A
// request with no name gets the name of this mount, which its pages send.
func serveMountOf(t *testing.T, parts EditorParts) http.Handler {
	t.Helper()
	return namedBy(otherPrefix+"/", serveUnnamedMountOf(t, parts))
}

// serveUnnamedMountOf is serveMountOf for a test that states the name of the
// editor itself.
func serveUnnamedMountOf(t *testing.T, parts EditorParts) http.Handler {
	t.Helper()
	if parts.OtherEditors == nil {
		parts.OtherEditors = otherEditorsPresent()
	}
	ofAnotherFile(parts.Manager)
	mount := NewFileEditorMount(otherAddress(), parts)
	mux := http.NewServeMux()
	mux.Handle(otherPrefix, mount)
	mux.Handle(otherPrefix+"/", mount)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("%s %s left the mount", r.Method, r.URL)
		w.WriteHeader(http.StatusTeapot)
	})
	return serverHandler(mux)
}

// serveCase answers one case, and does not follow a redirect.
func serveCase(t *testing.T, handler http.Handler, env *webGoldenEnv, c webHandlerCase) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, webGoldenRequest(t, env, c))
	return rec
}

// TestDeviceMountIgnoresTheWorkbenchCookie asks for the pages of another file's
// editor in every way that selects the Workbench.
//
// VALIDATES: the mount of another file answers the YANG editor when the switch
// cookie, the startup mode or the address asks for the Workbench. The general
// mount answers the Workbench to the same requests.
// PREVENTS: a page of the Workbench, which runs commands on the hub, over a
// configuration that is not the hub's.
// MUTATION: build m.view with handleViewByMode, or drop the mount from
// workbenchAsked.
func TestDeviceMountIgnoresTheWorkbenchCookie(t *testing.T) {
	const workbenchShell = `data-ui-mode="workbench"`
	env := newWebGoldenEnv(t, false)
	require.Equal(t, UIModeWorkbench, env.parts.UIMode, "the startup mode of these requests")
	other, _ := serveFileMount(t, env)
	_, general := newGeneralMountMux(t, env)

	cookie := func(mode string) map[string]string { return map[string]string{uiModeSwitchCookie: mode} }
	for _, target := range []string{"/show/", "/show/bgp/", "/config/edit", "/config/edit/", "/config/edit/bgp/"} {
		inWorkbench := webHandlerCase{Method: http.MethodGet, Target: target, Cookies: cookie(uiModeTokenWorkbench)}
		assert.Contains(t, serveCase(t, general, env, inWorkbench).Body.String(), workbenchShell,
			"%s of the general mount follows the cookie", target)

		target = otherPrefix + target
		finder := serveCase(t, other, env, webHandlerCase{Method: http.MethodGet, Target: target, Cookies: cookie(uiModeTokenFinder)})
		require.Equal(t, http.StatusOK, finder.Code, target)
		require.Contains(t, finder.Body.String(), `id="finder"`, target)
		require.NotContains(t, finder.Body.String(), workbenchShell, target)
		for name, cookies := range map[string]map[string]string{
			"the cookie": cookie(uiModeTokenWorkbench), "the startup mode": nil,
		} {
			got := serveCase(t, other, env, webHandlerCase{Method: http.MethodGet, Target: target, Cookies: cookies})
			assert.Equal(t, string(golden.Response(finder, nil)), string(golden.Response(got, nil)), "%s, by %s", target, name)
		}
	}

	for _, target := range []string{"/fragment/detail?path=bgp", "/config/add-form/bgp/peer/?format=html"} {
		plain := webHandlerCase{Method: http.MethodGet, Target: target, HTMX: true}
		asked := webHandlerCase{Method: http.MethodGet, Target: target + "&ui=workbench", HTMX: true}
		assert.NotEqual(t, serveCase(t, general, env, plain).Body.String(), serveCase(t, general, env, asked).Body.String(),
			"%s of the general mount follows the address", target)

		plain.Target, asked.Target = otherPrefix+plain.Target, otherPrefix+asked.Target
		want := serveCase(t, other, env, plain)
		require.Equal(t, http.StatusOK, want.Code, target)
		assert.Equal(t, want.Body.String(), serveCase(t, other, env, asked).Body.String(), target)
	}
}

// TestFileMountAnswersNotFoundForAnAbsentAddress sends a request to every
// address of the hub's editor, below the prefix of another file's mount.
//
// VALIDATES: a "hub only" address and an unknown one answer 404 and name the
// first page of the mount. Every other address of the table is served.
// PREVENTS: raw configuration text, a command or the running state of the hub
// below the prefix, and a redirect that carries a request to the hub's editor.
// MUTATION: select every row in everyMountRow, or drop the exact addresses that
// fileMux adds.
func TestFileMountAnswersNotFoundForAnAbsentAddress(t *testing.T) {
	env := newWebGoldenEnv(t, false)
	other, _ := serveFileMount(t, env)

	absent := func(c webHandlerCase) {
		name := c.Method + " " + c.Target
		c.Target = otherPrefix + c.Target
		rec := serveCase(t, other, env, c)
		assert.Equal(t, http.StatusNotFound, rec.Code, name)
		assert.Empty(t, rec.Header().Get("Location"), name)
		assert.Contains(t, rec.Body.String(), "fix: Open "+otherPrefix+"/show/", name)
	}
	for _, address := range everyEditorAddress() {
		probe := editorProbe(address.pattern)
		if address.hub {
			absent(probe)
			continue
		}
		probe.Target = otherPrefix + probe.Target
		assert.NotEqual(t, http.StatusNotFound, serveCase(t, other, env, probe).Code, address.pattern)
	}

	for _, target := range []string{
		"/nothing-here", "/showroom", "/config/", "/config/nothing", "/login", "/assets/ze.svg", "/portal/", "/health",
		// One segment with an encoded slash is not two segments.
		"/show%2Fbgp", "/config%2Fdownload",
		// The rows below these addresses are served, and they are not.
		"/config/set", "/config/form", "/config/add", "/config/add-form", "/config/rename", "/config/delete",
	} {
		absent(webHandlerCase{Method: http.MethodGet, Target: target})
		absent(webHandlerCase{Method: http.MethodPost, Target: target})
	}
}

// TestFileMountFirstPages asks for the addresses above the pages of a mount.
//
// VALIDATES: the address of the mount goes to its own first page. "/show" and
// "/config/edit" answer a page. An address the hub's mux cleans keeps the
// prefix. A request with no session comes back to the whole address after login.
// PREVENTS: a redirect from the mount to the hub's own editor.
// MUTATION: redirect to showPathPrefix without the prefix, or remove the prefix
// before authentication.
func TestFileMountFirstPages(t *testing.T) {
	env := newWebGoldenEnv(t, false)
	other, _ := serveFileMount(t, env)

	for _, target := range []string{otherPrefix, otherPrefix + "/"} {
		rec := serveCase(t, other, env, webHandlerCase{Method: http.MethodGet, Target: target})
		assert.Equal(t, http.StatusFound, rec.Code, target)
		assert.Equal(t, otherPrefix+"/show/", rec.Header().Get("Location"), target)
	}
	for _, target := range []string{"/show", "/config/edit"} {
		rec := serveCase(t, other, env, webHandlerCase{Method: http.MethodGet, Target: otherPrefix + target})
		assert.Equal(t, http.StatusOK, rec.Code, target)
		assert.Empty(t, rec.Header().Get("Location"), target)
	}

	cleaned := serveCase(t, other, env, webHandlerCase{Method: http.MethodGet, Target: otherPrefix + "/show//bgp/"})
	assert.Equal(t, otherPrefix+"/show/bgp/", cleaned.Header().Get("Location"))

	for _, target := range []string{"/show/bgp/", "/config/download", "/nothing-here"} {
		rec := serveCase(t, other, env, webHandlerCase{Method: http.MethodGet, Target: otherPrefix + target, Anonymous: true})
		assert.Equal(t, http.StatusSeeOther, rec.Code, target)
		location, err := url.Parse(rec.Header().Get("Location"))
		require.NoError(t, err)
		assert.Equal(t, "/login", location.Path, target)
		assert.Equal(t, otherPrefix+target, location.Query().Get("return_to"))
	}
}

// TestFileMountRemovesItsPrefix reads the address a handler of a mount sees.
//
// VALIDATES: the prefix is removed however the browser encoded it, and the
// encoding of the rest is kept, so a key with a slash stays one key.
// PREVENTS: an address of another mount, or an address that is not clean,
// answered by this one.
// MUTATION: replace belowPrefix with http.StripPrefix, or compare the segment
// before it is decoded.
func TestFileMountRemovesItsPrefix(t *testing.T) {
	var seen *url.URL
	mount := &EditorMount{prefix: mountPrefix(otherAddress()), file: otherFile, parts: EditorParts{
		Authenticate: func(next http.Handler) http.Handler { return next },
	}}
	require.Equal(t, otherPrefix, mount.prefix)
	handler := mount.enter(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.URL
		w.WriteHeader(http.StatusNoContent)
	}))

	for _, c := range []struct {
		target string
		// path and escaped are empty when the mount refuses the address.
		path, escaped string
	}{
		{target: otherPrefix, path: "/", escaped: "/"},
		{target: otherPrefix + "/", path: "/", escaped: "/"},
		{target: otherPrefix + "/show/bgp", path: "/show/bgp", escaped: "/show/bgp"},
		{target: "/elsewhere/other%2ffile/show/", path: "/show/", escaped: "/show/"},
		{target: "/%65lsewhere/other%2Ffile/show/", path: "/show/", escaped: "/show/"},
		{target: otherPrefix + "/show/bgp/peer/192.0.2.0%2F24/?path=a%2Fb",
			path: "/show/bgp/peer/192.0.2.0/24/", escaped: "/show/bgp/peer/192.0.2.0%2F24/"},
		{target: "/elsewhere/other/file/show/"},
		{target: otherPrefix + "2/show/"},
		{target: "/elsewhere/show/"},
		{target: "/show/"},
		{target: otherPrefix + "//show/"},
		{target: otherPrefix + "/show//bgp"},
		{target: otherPrefix + "/show/../config/diff"},
		{target: otherPrefix + "/show/%2e%2e/config/diff"},
		{target: otherPrefix + "/show/%2E/bgp"},
	} {
		seen = nil
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, c.target, http.NoBody)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if c.path == "" {
			assert.Equal(t, http.StatusNotFound, rec.Code, c.target)
			assert.Nil(t, seen, c.target)
			continue
		}
		require.NotNil(t, seen, c.target)
		assert.Equal(t, c.path, seen.Path, c.target)
		assert.Equal(t, c.escaped, seen.EscapedPath(), c.target)
		assert.Equal(t, req.URL.RawQuery, seen.RawQuery, c.target)
	}
}

// permittedCommands allows the permissions it holds and no other. Every one of
// them is asked of the edit section of a profile.
type permittedCommands map[string]bool

func (p permittedCommands) Authorize(_, _, command string, isReadOnly bool) bool {
	return !isReadOnly && p[command]
}

// permittedChange is one change of a configuration, and the permission its
// handler asks for.
type permittedChange struct {
	permission string
	request    webHandlerCase
}

// editorChanges answers one request for each change an editor offers.
func editorChanges() []permittedChange {
	return []permittedChange{
		{plugin.ConfigAuthSet, webHandlerCase{Method: http.MethodPost, Target: "/config/set/bgp/", Form: "leaf=router-id&value=9.9.9.9"}},
		{plugin.ConfigAuthSet, webHandlerCase{Method: http.MethodPost, Target: "/config/form/bgp/", Form: "leaf=router-id&value=9.9.9.8"}},
		{plugin.ConfigAuthAdd, webHandlerCase{Method: http.MethodPost, Target: "/config/add/bgp/peer/", Form: "name=gamma"}},
		{plugin.ConfigAuthCommit, webHandlerCase{Method: http.MethodGet, Target: "/config/add-form/bgp/peer/"}},
		{plugin.ConfigAuthRename, webHandlerCase{Method: http.MethodPost, Target: "/config/rename/bgp/peer/alpha/", Form: "new-key=renamed"}},
		{plugin.ConfigAuthDelete, webHandlerCase{Method: http.MethodPost, Target: "/config/delete/bgp/peer/", Form: "leaf=alpha"}},
		{plugin.ConfigAuthDelete, webHandlerCase{Method: http.MethodPost, Target: "/config/action", Form: "action=delete&path=bgp%2Fpeer%2Fbeta"}},
		{plugin.ConfigAuthSave, webHandlerCase{Method: http.MethodPost, Target: "/config/import",
			Form: "source=terminal&location=absolute&action=merge&content=system+%7B+host+other%3B+%7D"}},
		{plugin.ConfigAuthCommit, webHandlerCase{Method: http.MethodPost, Target: "/config/action", Form: "action=verify"}},
		{plugin.ConfigAuthCommit, webHandlerCase{Method: http.MethodPost, Target: "/config/commit"}},
		{plugin.ConfigAuthDiscard, webHandlerCase{Method: http.MethodPost, Target: "/config/discard"}},
		{plugin.ConfigAuthDiscard, webHandlerCase{Method: http.MethodGet, Target: "/config/recover"}},
	}
}

// TestFileMountAsksForThePermissionOfItsFile sends every change to both
// editors, as an account that may edit the hub's own configuration and as one
// that may edit the other file.
//
// VALIDATES: the mount of another file asks for the permission followed by the
// file's name, and the general mount asks for the permission alone. A refusal on
// the mount says which permission is missing.
// PREVENTS: an account that changes a configuration with the permission of
// another one, in both directions.
// MUTATION: answer command from EditorMount.permission, drop mountPermission
// from authorizeRequest or from authorizeWebConfigMutation, or let
// HandleGraphicalAction run a delete without authorizeWebConfigMutation.
func TestFileMountAsksForThePermissionOfItsFile(t *testing.T) {
	changes := editorChanges()
	hubAccount, fileAccount := permittedCommands{}, permittedCommands{}
	for _, change := range changes {
		hubAccount[change.permission] = true
		fileAccount[change.permission+" other.conf"] = true
	}

	for _, c := range []struct {
		name    string
		account permittedCommands
		mounted bool
		allowed bool
	}{
		{name: "the hub's account on the hub's file", account: hubAccount, allowed: true},
		{name: "the hub's account on the other file", account: hubAccount, mounted: true},
		{name: "the other file's account on the hub's file", account: fileAccount},
		{name: "the other file's account on the other file", account: fileAccount, mounted: true, allowed: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			env := newWebGoldenEnv(t, false, c.account)
			_, handler := newGeneralMountMux(t, env)
			prefix, editors := "", env.editors
			if c.mounted {
				prefix = otherPrefix
				handler, editors = serveFileMount(t, env)
			}
			for _, change := range changes {
				request := change.request
				request.Target = prefix + request.Target
				rec := serveCase(t, handler, env, request)
				if c.allowed {
					assert.NotEqual(t, http.StatusForbidden, rec.Code, "%s: %s", request.Target, rec.Body.String())
					continue
				}
				assert.Equal(t, http.StatusForbidden, rec.Code, request.Target)
				if c.mounted {
					assert.Contains(t, rec.Body.String(), plugin.UnauthorizedMessage+": "+change.permission+" other.conf\n", request.Target)
					assert.Contains(t, rec.Body.String(), "\nfix: Ask an administrator", request.Target)
				}
			}
			if !c.allowed {
				assert.Zero(t, editors.ChangeCount(webGoldenUser), "a refused change must leave the candidate as it was")
			}
		})
	}
}

// TestFileMountProfileEntries commits on both editors under real profiles, whose
// entries match the words a permission begins with.
//
// VALIDATES: an entry with no file name covers every configuration, and an entry
// that names a file covers that file alone, as for an SSH session.
// PREVENTS: an entry for another file that grants a commit of the hub's own
// configuration.
// MUTATION: answer command from EditorMount.permission.
func TestFileMountProfileEntries(t *testing.T) {
	const named = plugin.ConfigAuthCommit + " " + otherFile
	for _, c := range []struct {
		name         string
		edit         authz.Section
		onHub, other bool
	}{
		{name: "allow every file", onHub: true, other: true, edit: authz.Section{Default: authz.Deny,
			Entries: []authz.Entry{{Number: 10, Action: authz.Allow, Match: plugin.ConfigAuthCommit}}}},
		{name: "allow the other file", other: true, edit: authz.Section{Default: authz.Deny,
			Entries: []authz.Entry{{Number: 10, Action: authz.Allow, Match: named}}}},
		{name: "deny the other file", onHub: true, edit: authz.Section{Default: authz.Allow,
			Entries: []authz.Entry{{Number: 10, Action: authz.Deny, Match: named}}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			store := authz.NewStore()
			store.AddProfile(authz.Profile{Name: "editor", Run: authz.Section{Default: authz.Allow}, Edit: c.edit})
			store.AssignProfiles(webGoldenUser, []string{"editor"})
			env := newWebGoldenEnv(t, false, authz.StoreAuthorizer{Store: store})
			_, general := newGeneralMountMux(t, env)
			other, _ := serveFileMount(t, env)

			commit := webHandlerCase{Method: http.MethodPost, Target: "/config/commit"}
			onHub := serveCase(t, general, env, commit)
			assert.Equal(t, c.onHub, onHub.Code != http.StatusForbidden, "the hub's file: %s", onHub.Body.String())
			commit.Target = otherPrefix + commit.Target
			onOther := serveCase(t, other, env, commit)
			assert.Equal(t, c.other, onOther.Code != http.StatusForbidden, "the other file: %s", onOther.Body.String())
		})
	}
}

// TestFileMountRefusesAnotherOrigin sends every change of a mount from a page of
// another site.
//
// VALIDATES: every row that checks the origin on the general mount checks it on
// the mount of another file, and a refused request leaves the candidate alone.
// PREVENTS: a site the browser visits that changes the file with the account's
// session cookie.
// MUTATION: in fileMux, mount the rows with a wrap that returns the handler.
func TestFileMountRefusesAnotherOrigin(t *testing.T) {
	env := newWebGoldenEnv(t, false)
	other, editors := serveFileMount(t, env)
	require.NoError(t, editors.SetValue(webGoldenUser, []string{"bgp"}, "router-id", "9.9.9.1"))
	before, err := editors.Diff(webGoldenUser)
	require.NoError(t, err)
	require.Contains(t, before, "9.9.9.1", "a pending change, for a commit or a discard to act on")

	var requests []webHandlerCase
	for _, address := range everyEditorAddress() {
		if address.origin && !address.hub {
			requests = append(requests, editorProbe(address.pattern))
		}
	}
	require.NotEmpty(t, requests)
	for _, change := range editorChanges() {
		if change.request.Method == http.MethodPost {
			requests = append(requests, change.request)
		}
	}
	for _, c := range requests {
		req := webGoldenRequest(t, env, webHandlerCase{Method: c.Method, Target: otherPrefix + c.Target, Form: c.Form})
		req.Header.Set("Origin", "https://elsewhere.example")
		rec := httptest.NewRecorder()
		other.ServeHTTP(rec, req)
		assert.Equal(t, http.StatusForbidden, rec.Code, "%s %s", c.Target, c.Form)
		assert.Equal(t, "forbidden\n", rec.Body.String(), "%s %s", c.Target, c.Form)
	}

	after, err := editors.Diff(webGoldenUser)
	require.NoError(t, err)
	assert.Equal(t, before, after, "a refused change must leave the candidate as it was")
}

// TestFileMountShowsTheFileOfItsManager builds mounts from parts that hold the
// hub's committed tree.
//
// VALIDATES: a page shows the file of the manager. A request with no account,
// which opens no editor, shows no configuration.
// PREVENTS: the hub's configuration on a page of another file.
// MUTATION: keep parts.Tree in NewFileEditorMount.
func TestFileMountShowsTheFileOfItsManager(t *testing.T) {
	env := newWebGoldenEnv(t, false)
	other, editors := serveFileMount(t, env)
	page := webHandlerCase{Method: http.MethodGet, Target: otherPrefix + "/show/bgp/"}
	own := serveCase(t, other, env, page).Body.String()
	assert.Contains(t, own, otherRouterID)
	assert.NotContains(t, own, hubRouterID)

	parts := env.parts
	parts.Manager = editors
	parts.Authenticate = func(next http.Handler) http.Handler { return next }
	nobody := serveCase(t, serveMountOf(t, parts), env, page)
	assert.Equal(t, http.StatusOK, nobody.Code)
	assert.Contains(t, nobody.Body.String(), `id="finder"`)
	assert.NotContains(t, nobody.Body.String(), hubRouterID)
}

// TestFileMountNamesTheFileItsManagerEdits builds a mount with the hub's own
// manager, which is a mistake of the caller.
//
// VALIDATES: the permission names the file the manager changes, so an account
// that may commit other.conf cannot commit the hub's file through the mount.
// PREVENTS: a commit of one file on the permission of another one.
// MUTATION: set EditorMount.file to a constant in place of the manager's name.
func TestFileMountNamesTheFileItsManagerEdits(t *testing.T) {
	env := newWebGoldenEnv(t, false, permittedCommands{plugin.ConfigAuthCommit + " " + otherFile: true})
	rec := serveCase(t, serveMountOf(t, env.parts), env,
		webHandlerCase{Method: http.MethodPost, Target: otherPrefix + "/config/commit"})
	assert.Equal(t, http.StatusForbidden, rec.Code)
	assert.Contains(t, rec.Body.String(), plugin.UnauthorizedMessage+": "+plugin.ConfigAuthCommit+" ze.conf\n")
}

// TestFileMountLeavesTheHubsPagesAlone commits a change on each kind of mount,
// built from the same parts, while a viewer of the hub's pages listens.
//
// VALIDATES: a commit on the mount of another file sends no event, and one on
// the general mount sends one.
// PREVENTS: a "Config changed" banner on the hub's pages for a change that is
// not the hub's.
// MUTATION: keep parts.Broker in NewFileEditorMount.
func TestFileMountLeavesTheHubsPagesAlone(t *testing.T) {
	for _, c := range []struct {
		name   string
		file   bool
		events int
	}{{name: "another file", file: true}, {name: "the hub's own", events: 1}} {
		t.Run(c.name, func(t *testing.T) {
			mgr, schema := newPromotingEditorManagerOver(t, windowCommittedConfig)
			renderer, err := NewRenderer()
			require.NoError(t, err)
			broker := NewEventBroker(2)
			t.Cleanup(broker.Close)
			viewer := broker.Subscribe("bob")
			require.NotNil(t, viewer)
			require.NoError(t, mgr.SetValue("alice", []string{"bgp"}, "router-id", "10.0.0.9"))

			parts := EditorParts{Renderer: renderer, Schema: schema, Manager: mgr, Broker: broker,
				Authenticate: func(next http.Handler) http.Handler { return AccountMiddleware("alice", next) }}
			target, mux := "/config/commit", http.NewServeMux()
			if c.file {
				target = otherPrefix + target
				parts.OtherEditors = otherEditorsPresent()
				ofAnotherFile(mgr)
				mux.Handle(otherPrefix+"/", namedBy(otherPrefix+"/", NewFileEditorMount(otherAddress(), parts)))
			} else {
				for _, route := range NewGeneralEditorMount(parts, everyHubHandler()).Routes() {
					mux.Handle(route.Pattern, route.Handler)
				}
			}
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, postConfigRequest(t, target, url.Values{}, "alice"))

			requireCommitted(t, mgr, "10.0.0.9", "10.0.0.250")
			assert.Len(t, viewer.ch, c.events, rec.Body.String())
		})
	}
}

// TestFileMountDrawsNoInspectionPanel reads the panel whose form posts to a
// "hub only" row.
//
// VALIDATES: the page of another file has the configuration actions and not the
// panel for local files, which the same page of the general mount has.
// PREVENTS: a control that answers 404, or that a missing prefix sends to the
// hub.
// MUTATION: keep parts.CommandTrees and pass it to HandleFragment.
func TestFileMountDrawsNoInspectionPanel(t *testing.T) {
	const panel = "graphical-supplied-toggle"
	env := newWebGoldenEnv(t, false)
	other, _ := serveFileMount(t, env)
	_, general := newGeneralMountMux(t, env)

	request := webHandlerCase{Method: http.MethodGet, Target: "/show/bgp/", Cookies: map[string]string{uiModeSwitchCookie: uiModeTokenFinder}}
	assert.Contains(t, serveCase(t, general, env, request).Body.String(), panel)
	request.Target = otherPrefix + request.Target
	rec := serveCase(t, other, env, request)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `id="finder"`)
	assert.NotContains(t, rec.Body.String(), panel)
}

// TestFileMountRefusesAnIncompleteDeclaration builds the mounts a caller must
// not ask for.
//
// VALIDATES: a mount with a part missing, the commit scope among them, a manager
// with a part of the hub's own commits, one that edits no stored configuration,
// no address, or a segment a browser removes is a defect of Ze and stops it.
// PREVENTS: a mount that authenticates nobody, that fails on its first request,
// that answers at the hub's own addresses, whose commits nobody hears of, or
// whose commits reload the hub.
// MUTATION: drop one case of the switch in NewFileEditorMount, or the check of
// the error of storedName.
func TestFileMountRefusesAnIncompleteDeclaration(t *testing.T) {
	complete := newWebGoldenEnv(t, false).parts
	complete.Manager = newOtherManager(t, complete.Schema)
	complete.OtherEditors = otherEditorsPresent()
	require.NotPanics(t, func() { NewFileEditorMount(otherAddress(), complete) })

	for _, c := range []struct {
		want   string
		remove func(*EditorParts)
	}{
		{"BUG: web: the mount of a configuration file has no editor manager", func(p *EditorParts) { p.Manager = nil }},
		{"BUG: web: the mount of a configuration file has no renderer", func(p *EditorParts) { p.Renderer = nil }},
		{"BUG: web: the mount of a configuration file has no schema", func(p *EditorParts) { p.Schema = nil }},
		{"BUG: web: the mount of a configuration file has no authentication", func(p *EditorParts) { p.Authenticate = nil }},
		{"BUG: web: the mount of a configuration file is not registered beside the hub's own editor",
			func(p *EditorParts) { p.OtherEditors = nil }},
		{"BUG: web: the mount of a configuration file is not registered beside the hub's own editor",
			func(p *EditorParts) { p.OtherEditors = &OtherEditors{} }},
	} {
		parts := complete
		c.remove(&parts)
		assert.PanicsWithValue(t, c.want, func() { NewFileEditorMount(otherAddress(), parts) })
	}

	const hubPart = "BUG: web: the mount of a configuration file has a commit hook, a live verify hook or a confirm window, which act on the hub's own configuration"
	for name, c := range map[string]struct {
		want   string
		change func(*EditorManager)
	}{
		"no commit scope":    {"BUG: web: the mount of a configuration file has no commit scope", func(m *EditorManager) { m.SetCommitScope(nil) }},
		"commit hook":        {hubPart, func(m *EditorManager) { m.SetCommitHook(func() error { return nil }) }},
		"commit origin hook": {hubPart, func(m *EditorManager) { m.SetCommitOriginHook(func(sourceaccess.CommitOrigin) error { return nil }) }},
		"live verify hook": {hubPart, func(m *EditorManager) {
			m.SetLiveVerifyHook(func(sourceaccess.CommitOrigin, string) ([]rpc.VerifyWarning, error) { return nil, nil })
		}},
		"confirm window": {hubPart, func(m *EditorManager) { m.SetConfirmWindow(func() *confirm.Window { return nil }) }},
	} {
		parts := complete
		parts.Manager = newOtherManager(t, complete.Schema)
		c.change(parts.Manager)
		assert.PanicsWithValue(t, c.want, func() { NewFileEditorMount(otherAddress(), parts) }, name)
	}

	unnamed := complete
	unnamed.Manager = ofAnotherFile(NewEditorManager(complete.Manager.store, "meta/other", complete.Schema,
		testEditorFactory(), testEditSessionFactory()))
	t.Cleanup(func() { require.NoError(t, unnamed.Manager.Close()) })
	assert.Panics(t, func() { NewFileEditorMount(otherAddress(), unnamed) }, "a storage key names no configuration")

	for _, address := range [][]string{nil, {""}, {"elsewhere", "."}, {"elsewhere", ".."}} {
		assert.Panics(t, func() { NewFileEditorMount(address, complete) }, strings.Join(address, "/"))
	}
}

// TestEditorRoutesRefuseAnotherMountsPage sends each row of the table the
// requests of a page that belongs to another editor.
//
// VALIDATES: AC-10, AC-21: the hub refuses a page of another file, a file
// refuses a page of the hub and one of a third editor, with the name in the
// header, in the query, in both, and in two that differ. A request with no name
// is refused when it can change something. Each refusal leaves the candidate
// and the stored file as they were. The right name passes with no page address,
// in the header and in the query.
// PREVENTS: a change meant for one configuration that lands in another one.
// MUTATION: drop requireName from EditorMount.checks, state editorRouteEdit in
// the row of "GET /config/add-form/", or answer true from onlyReads for DELETE.
// A row that is added to the table with no case here also turns it red.
func TestEditorRoutesRefuseAnotherMountsPage(t *testing.T) {
	const own, file, third = "/", otherPrefix + "/", "/elsewhere/third/"
	cases := namedCases()
	for _, row := range editorRoutes() {
		rowCases := cases[row.pattern]
		delete(cases, row.pattern)
		if !assert.NotEmpty(t, rowCases, "the row %q has no case: add a request for each method it answers", row.pattern) {
			continue
		}
		for _, target := range []struct {
			name, prefix, right string
			wrong               []string
		}{
			{name: "the hub", right: own, wrong: []string{file}},
			{name: "a file", prefix: otherPrefix, right: file, wrong: []string{own, third}},
		} {
			if target.prefix != "" && row.scope != editorRouteEveryMount {
				continue
			}
			for _, c := range rowCases {
				t.Run(target.name+" "+row.pattern+" by "+c.Method, func(t *testing.T) {
					path, _, _ := strings.Cut(c.Target, "?")
					require.True(t, catchAllTakes(patternPath(row.pattern), path), "the case asks another row")

					env := newWebGoldenEnv(t, false)
					env.parts.OtherEditors = otherEditorsPresent()
					_, handler := newGeneralMountMux(t, env)
					mgr := env.editors
					if target.prefix != "" {
						parts := env.parts
						parts.Manager = newOtherManager(t, parts.Schema)
						handler, mgr = serveUnnamedMountOf(t, parts), parts.Manager
					}

					send := func(query string, headers ...string) *httptest.ResponseRecorder {
						asked := c.webHandlerCase
						asked.Target = target.prefix + asked.Target
						if query != "" {
							asked.Target = withQuery(asked.Target, query)
						}
						req := webGoldenRequest(t, env, asked)
						req.Header.Del("Origin")
						for _, name := range headers {
							req.Header.Add(editorNameKey, name)
						}
						rec := httptest.NewRecorder()
						handler.ServeHTTP(rec, req)
						return rec
					}
					refused := func(rec *httptest.ResponseRecorder, problem string) {
						t.Helper()
						assert.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
						assert.Contains(t, rec.Body.String(), problem)
						assert.Contains(t, rec.Body.String(), "Nothing was changed.")
						assert.Contains(t, rec.Body.String(), "\nfix: ")
					}

					before := editorState(t, mgr)
					for _, wrong := range target.wrong {
						for _, rec := range []*httptest.ResponseRecorder{
							send("", wrong), send(nameQuery(wrong)), send(nameQuery(wrong), wrong),
							send(nameQuery(target.right), wrong), send(nameQuery(wrong), target.right), send("", target.right, wrong),
						} {
							refused(rec, otherEditorText)
							assert.Contains(t, rec.Body.String(), `"`+wrong+`"`, "the editor the page belongs to")
							assert.Contains(t, rec.Body.String(), `"`+target.right+`"`, "the editor of the address")
						}
					}
					if c.needsName {
						refused(send(""), unnamedText)
					}
					require.Equal(t, before, editorState(t, mgr), "a refused request must change nothing")

					passes := []*httptest.ResponseRecorder{send("", target.right), send(nameQuery(target.right))}
					if !c.needsName {
						passes = append(passes, send(""))
					}
					for _, rec := range passes {
						assert.NotContains(t, rec.Body.String(), unnamedText)
						assert.NotContains(t, rec.Body.String(), otherEditorText)
					}
				})
			}
		}
	}
	assert.Empty(t, cases, "these cases have no row in the table")
}

// TestEditorAcceptsFormWithoutPageAddress posts one change to the hub's editor,
// with no page address, no Origin and no name, as a script does.
//
// VALIDATES: AC-10: with one editor the change is made. Beside another editor
// it is refused, with a message that says how a script names the editor, for a
// plain request and for htmx, and the same change with a name is made.
// PREVENTS: a check on a server with one editor, and a check that reads the
// page address, which a browser may hide.
// MUTATION: answer true from presentNow with nobody registered, or refuse a
// request with no Referer.
func TestEditorAcceptsFormWithoutPageAddress(t *testing.T) {
	for _, c := range []struct {
		name     string
		others   *OtherEditors
		query    string
		htmx     bool
		accepted bool
	}{
		{name: "one editor", accepted: true},
		{name: "one editor, nobody registered", others: &OtherEditors{}, accepted: true},
		{name: "two editors", others: otherEditorsPresent()},
		{name: "two editors, by htmx", others: otherEditorsPresent(), htmx: true},
		{name: "two editors, with a name", others: otherEditorsPresent(), query: "?" + nameQuery("/"), accepted: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			env := newWebGoldenEnv(t, false)
			env.parts.OtherEditors = c.others
			_, handler := newGeneralMountMux(t, env)
			before := editorState(t, env.editors)
			req := webGoldenRequest(t, env, webHandlerCase{Method: http.MethodPost, Target: "/config/set/bgp/" + c.query,
				Form: "leaf=router-id&value=9.9.9.9", HTMX: c.htmx})
			req.Header.Del("Origin")
			require.Empty(t, req.Header.Get("Referer"))
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if c.accepted {
				assert.Equal(t, http.StatusSeeOther, rec.Code, rec.Body.String())
				assert.Contains(t, editorState(t, env.editors), "9.9.9.9")
				return
			}
			assert.Equal(t, http.StatusForbidden, rec.Code)
			for _, part := range []string{unnamedText, "Nothing was changed.", "A script must send the header X-Ze-Editor: / to this editor"} {
				assert.Contains(t, rec.Body.String(), part)
			}
			assert.Equal(t, c.htmx, strings.Contains(rec.Body.String(), "error-fragment"), rec.Body.String())
			assert.Equal(t, before, editorState(t, env.editors))
		})
	}
}
