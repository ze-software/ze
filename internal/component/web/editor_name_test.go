// Design: docs/architecture/web-interface.md -- how a request names its editor
// Related: editor_name.go -- the check and the two template functions these tests drive
// Related: editor_routes_test.go -- the mount of another file, and the walk of the table

package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/net/html"
)

// The first sentence of each refusal of the check.
const (
	unnamedText     = "This request does not say which editor it comes from."
	otherEditorText = "This request comes from another editor than the one it was sent to."
)

// newHubRenderer answers a renderer that draws the pages of the hub's own
// editor, as startWebServer makes one. A form of the editor needs a mount.
func newHubRenderer() (*Renderer, error) {
	renderer, err := NewRenderer()
	if err != nil {
		return nil, err
	}
	return renderer.OnHubEditor(nil), nil
}

// hubContext is the context of a component drawn for the hub's own editor.
func hubContext() context.Context {
	return withEditorMount(context.Background(), &EditorMount{})
}

// otherEditorsPresent answers the declaration of a server that has an editor
// beside the hub's own.
func otherEditorsPresent() *OtherEditors {
	others := &OtherEditors{}
	others.Register(func() bool { return true })
	return others
}

// namedBy gives a request with no name the name a page of the editor sends.
func namedBy(name string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		names, _ := cutEditorNames(r.URL.RawQuery)
		if len(r.Header.Values(editorNameKey))+len(names) == 0 {
			r.Header.Set(editorNameKey, name)
		}
		next.ServeHTTP(w, r)
	})
}

// withQuery adds a pair to the query of target.
func withQuery(target, pair string) string {
	if strings.Contains(target, "?") {
		return target + "&" + pair
	}
	return target + "?" + pair
}

func nameQuery(name string) string { return editorNameKey + "=" + url.QueryEscape(name) }

// namedCase is one request to a row of the table, for the check of the name.
type namedCase struct {
	webHandlerCase
	// needsName is true when a request with no name is refused.
	needsName bool
}

// namedCases answers the requests of every row, under the pattern of the row. A
// row with no method answers more than one of them.
func namedCases() map[string][]namedCase {
	read := func(target string) namedCase {
		return namedCase{Method: http.MethodGet, Target: target}
	}
	change := func(target, form string) namedCase {
		return namedCase{Method: http.MethodPost, Target: target, Form: form, needsName: true}
	}
	withMethod := func(method, target string) namedCase {
		return namedCase{Method: method, Target: target, needsName: true}
	}
	both := func(target string) []namedCase { return []namedCase{read(target), change(target, "")} }
	events := read("/events")
	events.Stream = true
	addForm := read("/config/add-form/bgp/peer/")
	addForm.needsName = true
	const setRouterID = "command=set+bgp+router-id+9.9.9.9&mode=config&history=0"

	return map[string][]namedCase{
		"/fragment/detail":      both("/fragment/detail?path=bgp"),
		"/fragment/detail/":     both("/fragment/detail/bgp/"),
		"POST /config/set/":     {change("/config/set/bgp/", "leaf=router-id&value=9.9.9.9")},
		"POST /config/form/":    {change("/config/form/bgp/", "field%3Arouter-id=9.9.9.8")},
		"POST /config/add/":     {change("/config/add/bgp/peer/", "name=gamma")},
		"GET /config/add-form/": {addForm},
		"POST /config/rename/":  {change("/config/rename/bgp/peer/alpha/", "new-key=renamed")},
		"POST /config/delete/":  {change("/config/delete/bgp/peer/", "leaf=alpha")},
		"POST /config/action":   {change("/config/action", "action=delete&path=bgp%2Fpeer%2Fbeta")},
		"POST /config/import":   {change("/config/import", importedHost().Encode())},
		"GET /config/changes":   {read("/config/changes")},
		"/config/diff":          both("/config/diff"),
		"/config/diff-close":    both("/config/diff-close"),
		"/config/commit": append(both("/config/commit"),
			withMethod(http.MethodDelete, "/config/commit"), withMethod("UNKNOWN", "/config/commit")),
		"/config/commit/":          both("/config/commit/bgp/"),
		"POST /config/discard":     {change("/config/discard", "")},
		"POST /config/discard/":    {change("/config/discard/bgp/", "")},
		"GET /config/recover":      {read("/config/recover")},
		"POST /config/recover":     {change("/config/recover", "confirm=discard")},
		"GET /config/download":     {read("/config/download")},
		"POST /config/upload":      {change("/config/upload", "content=system+%7B+%7D")},
		"GET /config/inspect/form": {read("/config/inspect/form")},
		"POST /config/inspect":     {change("/config/inspect", "command=show")},
		"/events":                  {events},
		"/admin/":                  both("/admin/show/version"),
		"GET /cli":                 {read("/cli")},
		"POST /cli":                {change("/cli", setRouterID)},
		"/cli/complete":            both("/cli/complete?input=show"),
		"POST /cli/terminal":       {change("/cli/terminal", setRouterID)},
		"POST /cli/stream":         {change("/cli/stream", setRouterID)},
		"POST /cli/view/action":    {change("/cli/view/action", "handle=none&action=stop")},
		"POST /cli/mode":           {change("/cli/mode", "mode=terminal")},
		"POST /tools/related/run":  {change("/tools/related/run", "tool_id=none&context_path=bgp")},
		"/show":                    both("/show"),
		"/show/":                   both("/show/bgp/"),
		"/config/edit":             both("/config/edit"),
		"/config/edit/":            both("/config/edit/bgp/"),
		"/monitor":                 both("/monitor"),
		"/monitor/":                both("/monitor/bgp/"),
		"/":                        both("/nothing-here"),
	}
}

// editorState is what a refused request must leave as it was: the candidate of
// the account, and the stored file.
func editorState(t *testing.T, mgr *EditorManager) string {
	t.Helper()
	pending, err := mgr.Diff(webGoldenUser)
	require.NoError(t, err)
	stored, err := mgr.store.ReadFile(mgr.configPath)
	require.NoError(t, err)
	return pending + "\n" + string(stored)
}

// TestEditorNameIsComparedAndRemoved reads what a handler sees behind the
// check.
//
// VALIDATES: a name is compared after the decoding an address gets, every name
// of a request must be right, and the handler sees no trace of it: neither the
// header nor the key, and the rest of the query as it was sent.
// PREVENTS: a handler that refuses a query it does not know, as the recovery
// does, and a second name that hides behind a right one.
// MUTATION: compare name with m.name() in isNamed for every mount, read
// Header.Get in place of Header.Values, or serve r in place of unnamed.
func TestEditorNameIsComparedAndRemoved(t *testing.T) {
	const own = otherPrefix + "/"
	for _, c := range []struct {
		name   string
		prefix string
		header []string
		query  string
		// rest is the query the handler sees, and refused is set when it sees no
		// request.
		rest    string
		refused bool
	}{
		{name: "the hub in the header", header: []string{"/"}},
		{name: "the hub in the query", query: nameQuery("/")},
		{name: "the hub, not encoded", query: editorNameKey + "=/"},
		{name: "between two other pairs", query: "a=b%2Fc&" + nameQuery("/") + "&a=%zz&d", rest: "a=b%2Fc&a=%zz&d"},
		{name: "twice the same", header: []string{"/", "/"}, query: nameQuery("/") + "&" + nameQuery("/")},
		{name: "an encoded key", query: "X%2DZe-Editor=%2F"},
		{name: "a file in the header", prefix: otherPrefix, header: []string{own}},
		{name: "a file in the query", prefix: otherPrefix, query: nameQuery(own)},
		{name: "a file with more encoded", prefix: otherPrefix, header: []string{"/%65lsewhere/other%2ffile/"}},

		{name: "a second header", header: []string{"/", own}, refused: true},
		{name: "a second key", query: nameQuery("/") + "&" + nameQuery(own), refused: true},
		{name: "a header and a key that differ", header: []string{"/"}, query: nameQuery(own), refused: true},
		{name: "an empty name", header: []string{""}, refused: true},
		{name: "a key with no value", query: editorNameKey, refused: true},
		{name: "a broken encoding", query: editorNameKey + "=%zz", refused: true},
		{name: "no slash at the end", prefix: otherPrefix, header: []string{otherPrefix}, refused: true},
		{name: "a page of the editor", prefix: otherPrefix, header: []string{own + "show/"}, refused: true},
		{name: "a slash that is decoded", prefix: otherPrefix, header: []string{"/elsewhere/other/file/"}, refused: true},
		{name: "a longer name", prefix: otherPrefix, header: []string{otherPrefix + "2/"}, refused: true},
		{name: "a page of the hub", header: []string{"/show/"}, refused: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			mount := &EditorMount{prefix: c.prefix, parts: EditorParts{OtherEditors: otherEditorsPresent()}}
			var seen *http.Request
			handler := mount.requireName(false, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { seen = r }))
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/config/recover", http.NoBody)
			req.URL.RawQuery = c.query
			req.Header[editorNameKey] = c.header
			req.Header.Set("Referer", "https://example.com/show/")
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			assert.Equal(t, c.query, req.URL.RawQuery, "the request of the caller stays as it was")

			if c.refused {
				assert.Nil(t, seen)
				assert.Equal(t, http.StatusForbidden, rec.Code)
				assert.Contains(t, rec.Body.String(), otherEditorText)
				assert.Contains(t, rec.Body.String(), "Nothing was changed.")
				assert.Contains(t, rec.Body.String(), "fix: Open "+c.prefix+"/show/")
				return
			}
			require.NotNil(t, seen, rec.Body.String())
			assert.Empty(t, seen.Header.Values(editorNameKey))
			assert.Equal(t, c.rest, seen.URL.RawQuery)
			assert.Equal(t, "/config/recover", seen.URL.Path)
			assert.Equal(t, "https://example.com/show/", seen.Header.Get("Referer"))
		})
	}
}

// TestEditorNameRefusalIsBounded sends a name that a client made very long.
//
// VALIDATES: the refusal holds a bounded part of the name, quoted.
// PREVENTS: an answer as long as the client asks for.
// MUTATION: write name without slogutil.BoundText.
func TestEditorNameRefusalIsBounded(t *testing.T) {
	refusal := (&EditorMount{}).otherEditorRefusal(strings.Repeat("a", 4096) + "\n").Error()
	assert.Less(t, len(refusal), 1024)
	assert.Contains(t, refusal, "4097 bytes total")
}

// TestEditorNameIsAskedAtEachRequest changes the answer while the mount serves.
//
// VALIDATES: a missing name is refused while there is another editor and
// accepted while there is none, with no mount built again. With no declaration,
// and with one nobody registered in, a name is not looked at and stays in the
// query. TestPageOfARemovedEditorCannotChangeTheHub reads what a wrong name gets
// once the other editor is gone.
// PREVENTS: a hub that keeps accepting unnamed changes after a reload that adds
// the first other editor.
// MUTATION: read present once in Register, or answer true from presentNow when
// nobody registered.
func TestEditorNameIsAskedAtEachRequest(t *testing.T) {
	var present atomic.Bool
	others := &OtherEditors{}
	others.Register(present.Load)
	post := func(others *OtherEditors, query string) (int, string) {
		var served string
		mount := &EditorMount{parts: EditorParts{OtherEditors: others}}
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/config/discard", http.NoBody)
		req.URL.RawQuery = query
		rec := httptest.NewRecorder()
		mount.requireName(false, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			served = r.URL.RawQuery
		})).ServeHTTP(rec, req)
		return rec.Code, served
	}

	for _, answer := range []bool{false, true, false} {
		present.Store(answer)
		code, _ := post(others, "")
		assert.Equal(t, answer, code == http.StatusForbidden, "other editors present: %t", answer)
	}
	for name, alone := range map[string]*OtherEditors{"none": nil, "nobody registered": {}} {
		code, seen := post(alone, nameQuery(otherPrefix+"/"))
		assert.Equal(t, http.StatusOK, code, name)
		assert.Equal(t, nameQuery(otherPrefix+"/"), seen, "%s: with one editor the query stays as it was sent", name)
	}
}

// TestPageOfARemovedEditorCannotChangeTheHub posts to the hub's editor from
// pages that were drawn before the last other editor went away.
//
// VALIDATES: AC-21: a request that names the editor that is gone is refused, in
// the header and in the query, and changes nothing. A page of the hub still
// works: the name it holds is right, and the handler does not see it. A request
// with no name is accepted again, and a new page holds no name.
// PREVENTS: a change meant for the editor that is gone that lands in the hub's
// own configuration, and a page of the hub that stops working with it.
// MUTATION: serve r in requireName whenever asksForName is false.
func TestPageOfARemovedEditorCannotChangeTheHub(t *testing.T) {
	var present atomic.Bool
	newHub := func(t *testing.T) (*webGoldenEnv, http.Handler) {
		t.Helper()
		present.Store(true)
		env := newWebGoldenEnv(t, false)
		env.parts.OtherEditors = &OtherEditors{}
		env.parts.OtherEditors.Register(present.Load)
		_, handler := newGeneralMountMux(t, env)
		return env, handler
	}

	t.Run("a page of the editor that is gone", func(t *testing.T) {
		env, handler := newHub(t)
		present.Store(false)
		post := func(value, query, header string) *httptest.ResponseRecorder {
			target := "/config/set/bgp/"
			if query != "" {
				target = withQuery(target, query)
			}
			req := webGoldenRequest(t, env, webHandlerCase{Method: http.MethodPost, Target: target,
				Form: "leaf=router-id&value=" + value})
			if header != "" {
				req.Header.Set(editorNameKey, header)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			return rec
		}

		const gone = otherPrefix + "/"
		before := editorState(t, env.editors)
		for _, rec := range []*httptest.ResponseRecorder{post("9.9.9.9", "", gone), post("9.9.9.9", nameQuery(gone), "")} {
			assert.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
			assert.Contains(t, rec.Body.String(), otherEditorText)
		}
		assert.Equal(t, before, editorState(t, env.editors), "a refused request must change nothing")

		named := post("9.9.9.8", "", "/")
		assert.Equal(t, http.StatusSeeOther, named.Code, named.Body.String())
		assert.Contains(t, editorState(t, env.editors), "9.9.9.8")
		unnamed := post("9.9.9.7", "", "")
		assert.Equal(t, http.StatusSeeOther, unnamed.Code, unnamed.Body.String())
		assert.Contains(t, editorState(t, env.editors), "9.9.9.7")
	})

	// The recovery refuses a query it does not know, so it shows that the name is
	// removed.
	t.Run("a page of the hub", func(t *testing.T) {
		env, handler := newHub(t)
		webGoldenCorruptChangeFile(t, env.editors)
		open := webHandlerCase{Method: http.MethodGet, Target: configRecoveryPath}
		page := serveCase(t, handler, env, open)
		require.Equal(t, http.StatusOK, page.Code, page.Body.String())
		address := configRecoveryPath + "?" + nameQuery("/")
		require.Contains(t, readPageNames(t, page.Body.String()).posts, address)

		present.Store(false)
		later := serveCase(t, handler, env, open)
		require.Equal(t, http.StatusOK, later.Code, later.Body.String())
		assert.NotContains(t, later.Body.String(), editorNameKey)

		form := url.Values{"confirm": {"discard"}, "fingerprint": {recoveryFingerprint(corruptRecoveryContent)}}
		rec := serveCase(t, handler, env, webHandlerCase{Method: http.MethodPost, Target: address, Form: form.Encode()})
		assert.Equal(t, http.StatusSeeOther, rec.Code, rec.Body.String())
		assert.Equal(t, showPathPrefix, rec.Header().Get("Location"))
	})
}

// TestEditorPageNeedsAnEditor draws both kinds of whole page for no editor.
//
// VALIDATES: the render answers an error and writes nothing, and the same page
// drawn for the hub's editor is written.
// PREVENTS: a page whose body names no editor, because its renderer was never
// given one, and whose changes a server with a second editor refuses.
// MUTATION: call writeComponent in place of writePage in RenderLayout or in
// RenderWorkbench.
func TestEditorPageNeedsAnEditor(t *testing.T) {
	bare, err := NewRenderer()
	require.NoError(t, err)
	for name, draw := range map[string]func(*Renderer, http.ResponseWriter) error{
		"layout": func(r *Renderer, w http.ResponseWriter) error {
			return r.RenderLayout(w, LayoutData{Title: "Ze", ActiveUI: uiModeTokenFinder})
		},
		"workbench": func(r *Renderer, w http.ResponseWriter) error {
			return r.RenderWorkbench(w, newWorkbenchData(LayoutData{Title: "Ze"}, workbenchSections(nil)))
		},
	} {
		t.Run(name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			require.ErrorIs(t, draw(bare, rec), errNoEditorMount)
			assert.Empty(t, rec.Body.String())
			assert.Empty(t, rec.Header())

			rec = httptest.NewRecorder()
			require.NoError(t, draw(bare.OnHubEditor(nil), rec))
			assert.Contains(t, rec.Body.String(), "<body")
		})
	}
}

// TestOtherEditorsRefusesAMistake registers in the ways a caller must not.
//
// VALIDATES: a missing question and a second registration stop the server.
// PREVENTS: a registration that replaces another one, so that the editors of
// the first are served with no check.
// MUTATION: drop either panic of Register.
func TestOtherEditorsRefusesAMistake(t *testing.T) {
	assert.Panics(t, func() { (&OtherEditors{}).Register(nil) })
	others := otherEditorsPresent()
	assert.Panics(t, func() { others.Register(func() bool { return false }) })
}

// TestFormAddressNeedsAnEditor draws the address of a form for no editor.
//
// VALIDATES: the render fails, so no form is shown that posts to an editor the
// page does not belong to.
// PREVENTS: a page of another file whose form writes the hub's address.
// MUTATION: answer path when no mount is stated.
func TestFormAddressNeedsAnEditor(t *testing.T) {
	_, err := formAddress(t.Context(), "/config/import")
	require.ErrorIs(t, err, errNoEditorMount)

	mount := &EditorMount{prefix: otherPrefix, file: otherFile}
	got, err := formAddress(withEditorMount(t.Context(), mount), "/config/import?a=b")
	require.NoError(t, err)
	assert.Equal(t, otherPrefix+"/config/import?a=b&X-Ze-Editor=%2Felsewhere%2Fother%252Ffile%2F", got)
}

// pageNames is what a page shows of the editor it belongs to.
type pageNames struct {
	bodies  int
	headers string
	// posts holds the action of every plain form that posts.
	posts []string
}

func readPageNames(t *testing.T, page string) pageNames {
	t.Helper()
	var found pageNames
	root, err := html.Parse(strings.NewReader(page))
	require.NoError(t, err)
	for node := range root.Descendants() {
		if node.Type != html.ElementNode {
			continue
		}
		attributes := map[string]string{}
		for _, attribute := range node.Attr {
			attributes[attribute.Key] = attribute.Val
		}
		switch node.Data {
		case "body":
			found.bodies++
			found.headers = attributes["hx-headers:inherited"]
		case "form":
			if strings.EqualFold(attributes["method"], http.MethodPost) {
				found.posts = append(found.posts, attributes["action"])
			}
		}
	}
	return found
}

// TestEveryEditorPageNamesItsEditor draws the pages of both editors, on a hub
// with a second editor and on one without.
//
// VALIDATES: AC-21: the body of every page holds the name for htmx, and the
// address of every plain form that posts holds it in its query. With one editor
// no page holds a name.
// PREVENTS: a page whose own changes are refused, or are accepted by another
// editor, and a changed page on a hub with one editor.
// MUTATION: drop editorNameAttributes from either page body, write the action
// of one form without formAddress, or build the hub's pages with
// OnHubEditor(nil) in newGeneralMountMux.
func TestEveryEditorPageNamesItsEditor(t *testing.T) {
	type page struct {
		target string
		// posts holds the path of each form the page must show.
		posts []string
		setup func(*testing.T, *EditorManager)
	}
	finder := map[string]string{uiModeSwitchCookie: uiModeTokenFinder}
	workbench := map[string]string{uiModeSwitchCookie: uiModeTokenWorkbench}
	everywhere := []page{
		{target: "/show/", posts: []string{"/config/import"}},
		{target: "/show/bgp/", posts: []string{"/config/import"}},
		{target: "/config/edit/bgp/peer/alpha/", posts: []string{"/config/import"}},
		{target: "/config/commit/"},
		{target: "/config/recover", posts: []string{"/config/recover"}, setup: webGoldenCorruptChangeFile},
	}
	hubAlone := []page{
		{target: "/cli"},
		{target: "/admin/"},
		{target: "/admin/show/version/", posts: []string{"/admin/show/version"}},
	}
	tools := []page{
		{target: "/show/"},
		{target: "/show/tools/ping/", posts: []string{"/show/tools/ping/"}},
		{target: "/show/tools/metrics/", posts: []string{"/show/tools/metrics/"}},
		{target: "/show/tools/bgp-decode/", posts: []string{"/show/tools/bgp-decode/"}},
		{target: "/show/tools/capture/", posts: []string{"/show/tools/capture/"}},
		{target: "/show/ssh/", posts: []string{"/config/form/environment/ssh/"}},
	}
	hubPages := append(append([]page{}, everywhere...), hubAlone...)

	for _, c := range []struct {
		name    string
		prefix  string
		others  bool
		cookies map[string]string
		pages   []page
	}{
		{name: "the hub beside another editor", others: true, cookies: finder, pages: hubPages},
		{name: "the Workbench beside another editor", others: true, cookies: workbench, pages: tools},
		{name: "another file", prefix: otherPrefix, others: true, cookies: finder, pages: everywhere},
		{name: "the hub alone", cookies: finder, pages: hubPages},
		{name: "the Workbench alone", cookies: workbench, pages: tools},
	} {
		for _, p := range c.pages {
			t.Run(c.name+p.target, func(t *testing.T) {
				env := newWebGoldenEnv(t, false)
				if c.others {
					env.parts.OtherEditors = otherEditorsPresent()
				}
				_, handler := newGeneralMountMux(t, env)
				mgr := env.editors
				if c.prefix != "" {
					handler, mgr = serveFileMount(t, env)
				}
				if p.setup != nil {
					p.setup(t, mgr)
				}
				rec := serveCase(t, handler, env, webHandlerCase{Method: http.MethodGet, Target: c.prefix + p.target, Cookies: c.cookies})
				require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
				found := readPageNames(t, rec.Body.String())
				require.Equal(t, 1, found.bodies)

				var posts []string
				for _, action := range found.posts {
					address, err := url.Parse(action)
					require.NoError(t, err)
					below, isBelow := strings.CutPrefix(address.EscapedPath(), c.prefix)
					require.True(t, isBelow, "%s leaves the mount", action)
					// POST /logout belongs to the hub session, not an editor mount.
					if c.prefix == "" && below == webLogoutPath {
						continue
					}
					posts = append(posts, below)
					if c.others {
						assert.Equal(t, url.Values{editorNameKey: {c.prefix + "/"}}, address.Query(), action)
					}
				}
				for _, want := range p.posts {
					assert.Contains(t, posts, want)
				}
				if c.others {
					assert.Equal(t, `{"X-Ze-Editor":"`+c.prefix+`/"}`, found.headers)
					return
				}
				assert.NotContains(t, rec.Body.String(), editorNameKey)
				assert.NotContains(t, rec.Body.String(), "hx-headers")
			})
		}
	}
}

// formTag finds the opening tag of a form in a template.
var formTag = regexp.MustCompile(`(?is)<form\b[^>]*>`)

// TestEveryPlainFormTakesItsAddressFromFormAddress reads the templates, because
// the walk above opens only the pages it lists.
//
// VALIDATES: a form that posts to an editor without htmx has its address from
// formAddress, which writes the name with it.
// PREVENTS: a new form whose posts a hub with two editors refuses.
// MUTATION: write the action of any form of the editor as a plain address.
func TestEveryPlainFormTakesItsAddressFromFormAddress(t *testing.T) {
	// These post to routes that belong to no editor: the login, the backups and
	// the L2TP sessions.
	otherRoutes := map[string]bool{
		"page_login.templ": true, "page_backup_workspace.templ": true, "component_backup_source.templ": true, "l2tp_detail.templ": true,
	}
	files, err := filepath.Glob("*.templ")
	require.NoError(t, err)
	named := 0
	for _, file := range files {
		if otherRoutes[file] {
			continue
		}
		source, err := os.ReadFile(file) //nolint:gosec // a template of this package
		require.NoError(t, err)
		for _, tag := range formTag.FindAllString(string(source), -1) {
			if !strings.Contains(strings.ToLower(tag), `method="post"`) {
				continue
			}
			// POST /logout belongs to the hub session, not an editor mount.
			if strings.Contains(tag, `action="`+webLogoutPath+`"`) {
				continue
			}
			assert.Contains(t, tag, "action={ formAddress(ctx, ", file)
			named++
		}
	}
	assert.GreaterOrEqual(t, named, 13, "the forms that post were not found")
}

// TestEditorPageOpensWithNoName opens pages as a bookmark, a new tab, a reload
// and the back button do, on a hub with a second editor.
//
// VALIDATES: a page address needs no name. A session that ended comes back to
// the whole address after login, a name in it included, and that address opens.
// PREVENTS: a link that a hub refuses once it has a second editor.
// MUTATION: refuse every request with no name in requireName.
func TestEditorPageOpensWithNoName(t *testing.T) {
	env := newWebGoldenEnv(t, false)
	env.parts.OtherEditors = otherEditorsPresent()
	_, hub := newGeneralMountMux(t, env)
	parts := env.parts
	parts.Manager = newOtherManager(t, parts.Schema)
	file := serveUnnamedMountOf(t, parts)

	for prefix, handler := range map[string]http.Handler{"": hub, otherPrefix: file} {
		for _, target := range []string{"/show/bgp/", "/config/edit/bgp/", "/config/commit/", "/config/diff"} {
			target = prefix + target
			page := serveCase(t, handler, env, webHandlerCase{Method: http.MethodGet, Target: target})
			assert.Equal(t, http.StatusOK, page.Code, target)
			head := serveCase(t, handler, env, webHandlerCase{Method: http.MethodHead, Target: target})
			assert.NotEqual(t, http.StatusForbidden, head.Code, target)
		}

		asked := prefix + "/show/bgp/?" + nameQuery(prefix+"/")
		login := serveCase(t, handler, env, webHandlerCase{Method: http.MethodGet, Target: asked, Anonymous: true})
		require.Equal(t, http.StatusSeeOther, login.Code)
		location, err := url.Parse(login.Header().Get("Location"))
		require.NoError(t, err)
		back := location.Query().Get("return_to")
		assert.Equal(t, asked, back)
		assert.Equal(t, http.StatusOK, serveCase(t, handler, env, webHandlerCase{Method: http.MethodGet, Target: back}).Code)
	}
}
