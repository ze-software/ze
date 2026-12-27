// Design: docs/architecture/web-interface.md -- the addresses a mounted editor answers with
// Related: editor_address.go -- the address rules these tests drive
// Related: editor_routes_test.go -- the mount of another file, and its prefix

package web

import (
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/opererr"
)

// mountMark stands for the prefix of the mount in the cases below. The same
// cases are asked of the general mount, whose prefix is empty.
const mountMark = "@"

// addressCase is one request to a row of the table, and the address that its
// answer names. An empty header and an empty fix mean the answer names none.
type addressCase struct {
	name string
	// target is the address below the prefix. The method is the one of the row,
	// or GET, unless method is set.
	method, target string
	form           url.Values
	htmx           bool
	// referer and current are the page address a browser sends.
	referer, current string
	setup            func(t *testing.T, mgr *EditorManager)
	status           int
	// header names the header that carries address.
	header, address string
	// fix is a part of the refusal, with the address in it.
	fix string
}

func on(path string) string { return mountMark + path }

func editorCannotOpen(_ *testing.T, mgr *EditorManager) {
	mgr.editorFactory = func(any, string) (contract.Editor, error) { return nil, errors.New("injected open failure") }
}

func reviewCannotRead(t *testing.T, mgr *EditorManager) {
	t.Helper()
	session, err := mgr.GetOrCreate(webGoldenUser)
	require.NoError(t, err)
	session.editor = &reviewFailureEditor{Editor: session.editor, err: errors.New("injected review failure")}
}

func corruptAfterOpen(t *testing.T, mgr *EditorManager) {
	t.Helper()
	_, err := mgr.GetOrCreate(webGoldenUser)
	require.NoError(t, err)
	webGoldenCorruptChangeFile(t, mgr)
}

func editorIsBusy(t *testing.T, mgr *EditorManager) {
	t.Helper()
	session, err := mgr.GetOrCreate(webGoldenUser)
	require.NoError(t, err)
	webGoldenCorruptChangeFile(t, mgr)
	session.mu.Lock()
	t.Cleanup(session.mu.Unlock)
}

// addressCases answers the cases of every row that every mount serves, under
// the pattern of the row.
func addressCases() map[string][]addressCase {
	const (
		location    = "Location"
		redirect    = "HX-Redirect"
		push        = "HX-Push-Url"
		reload      = "Reload @/show/"
		openRecover = "Open @/config/recover"
	)
	absentEntry := on("/show/?error=" + url.QueryEscape(`entry "nobody" does not exist`))
	peer := url.Values{
		"name":                       {"gamma"},
		"field:connection/remote/ip": {"192.0.2.1"},
		"field:session/asn/local":    {"65000"},
		"field:session/asn/remote":   {"65001"},
	}
	workbenchPeer := url.Values{"_workbench": {"1"}}
	maps.Copy(workbenchPeer, peer)
	recovery := func(content string) url.Values {
		return url.Values{"confirm": {"discard"}, "fingerprint": {recoveryFingerprint(content)}}
	}
	closed := func(target string) addressCase {
		return addressCase{name: "the editor cannot open", target: target, setup: editorCannotOpen,
			status: http.StatusInternalServerError, fix: reload + " to reopen your configuration"}
	}
	absent := func(target string) addressCase {
		return addressCase{name: "an absent entry", target: target, status: http.StatusFound, header: location, address: absentEntry}
	}
	unreadable := func(target, fix string) addressCase {
		return addressCase{name: "the changes are unreadable", target: target, setup: webGoldenCorruptChangeFile,
			status: http.StatusInternalServerError, fix: fix}
	}
	nothingToCommit := func(target string) addressCase {
		return addressCase{name: "nothing is pending", method: http.MethodPost, target: target,
			status: http.StatusSeeOther, header: location, address: on("/")}
	}
	unreviewed := func(target string) addressCase {
		return addressCase{name: "the review fails", target: target, setup: reviewCannotRead,
			status: http.StatusInternalServerError, fix: "then reopen @/config/commit/"}
	}
	discard := func(target string) []addressCase {
		return []addressCase{
			{name: "from a page", target: target, referer: on("/show/bgp/peer/"),
				status: http.StatusSeeOther, header: location, address: on("/show/bgp/")},
			{name: "from a page, by htmx", target: target, htmx: true, current: on("/show/bgp/peer/"),
				status: http.StatusOK, header: redirect, address: on("/show/bgp/")},
			unreadable(target, reload),
			{name: "the changes become unreadable", target: target, setup: corruptAfterOpen,
				status: http.StatusInternalServerError, fix: openRecover},
		}
	}

	return map[string][]addressCase{
		"/show": {closed("/show")},
		"/show/": {
			closed("/show/bgp/"),
			absent("/show/bgp/peer/nobody/"),
			{name: "an unknown path", target: "/show/bgp/no-such-node/", status: http.StatusFound, header: location,
				address: on("/show/?error=" + url.QueryEscape("invalid path: bgp/no-such-node"))},
		},
		"/config/edit":      {closed("/config/edit")},
		"/config/edit/":     {closed("/config/edit/bgp/"), absent("/config/edit/bgp/peer/nobody/")},
		"/fragment/detail":  {closed("/fragment/detail?path=bgp"), absent("/fragment/detail?path=bgp%2Fpeer%2Fnobody")},
		"/fragment/detail/": {closed("/fragment/detail/bgp/"), absent("/fragment/detail/bgp/peer/nobody/")},

		"POST /config/set/": {
			{name: "a value", target: "/config/set/bgp/", form: url.Values{"leaf": {"router-id"}, "value": {"9.9.9.9"}},
				status: http.StatusSeeOther, header: location, address: on("/config/edit/")},
			{name: "the changes are unreadable", target: "/config/set/bgp/", setup: webGoldenCorruptChangeFile,
				form:   url.Values{"leaf": {"router-id"}, "value": {"9.9.9.9"}},
				status: http.StatusBadRequest, fix: reload},
		},
		"POST /config/form/": {
			{name: "from a page", target: "/config/form/bgp/", referer: on("/show/bgp/"),
				form:   url.Values{"field:router-id": {"9.9.9.9"}},
				status: http.StatusSeeOther, header: location, address: on("/show/bgp/")},
			{name: "the changes are unreadable", target: "/config/form/bgp/", setup: webGoldenCorruptChangeFile,
				form:   url.Values{"field:router-id": {"9.9.9.9"}},
				status: http.StatusBadRequest, fix: reload},
		},
		"POST /config/add/": {
			{name: "a Workbench form", target: "/config/add/bgp/peer/", form: workbenchPeer, htmx: true,
				status: http.StatusOK, header: redirect, address: on("/show/bgp/peer/")},
			{name: "a list with no table", target: "/config/add/bfd/single-hop-session/", htmx: true,
				form:   url.Values{"name": {"fe80::b"}, "field:interface": {"zbl1"}},
				status: http.StatusOK, header: redirect, address: on("/show/bfd/single-hop-session/")},
			{name: "the changes are unreadable", target: "/config/add/bgp/peer/", form: peer, setup: webGoldenCorruptChangeFile,
				status: http.StatusConflict, fix: reload},
		},
		// The answer is a form. Its addresses are markup.
		"GET /config/add-form/": {{name: "a form", target: "/config/add-form/bgp/peer/", status: http.StatusOK}},
		"POST /config/rename/": {
			{name: "an entry", target: "/config/rename/bgp/peer/alpha/", form: url.Values{"new-key": {"renamed"}},
				status: http.StatusSeeOther, header: location, address: on("/config/edit/bgp/peer/")},
			{name: "the changes are unreadable", target: "/config/rename/bgp/peer/alpha/", setup: webGoldenCorruptChangeFile,
				form: url.Values{"new-key": {"renamed"}}, status: http.StatusBadRequest, fix: reload},
		},
		"POST /config/delete/": {
			{name: "an entry", target: "/config/delete/bgp/peer/", form: url.Values{"leaf": {"alpha"}},
				status: http.StatusSeeOther, header: location, address: on("/config/edit/bgp/")},
			{name: "by htmx", target: "/config/delete/bgp/peer/", form: url.Values{"leaf": {"alpha"}}, htmx: true,
				status: http.StatusOK, header: redirect, address: on("/config/edit/bgp/")},
			{name: "the changes are unreadable", target: "/config/delete/bgp/peer/", setup: webGoldenCorruptChangeFile,
				form: url.Values{"leaf": {"alpha"}}, status: http.StatusBadRequest, fix: reload},
		},
		"POST /config/action": {
			{name: "a deletion", target: "/config/action", form: url.Values{"action": {"delete"}, "path": {"bgp/peer/beta"}}, htmx: true,
				status: http.StatusOK, header: push, address: on("/show/bgp/peer/")},
			{name: "the changes are unreadable", target: "/config/action", setup: webGoldenCorruptChangeFile,
				form:   url.Values{"action": {"delete"}, "path": {"bgp/peer/beta"}},
				status: http.StatusInternalServerError, fix: reload},
		},
		"POST /config/import": {
			{name: "pasted text", target: "/config/import", form: importedHost(), htmx: true,
				status: http.StatusOK, header: push, address: on("/show/")},
			{name: "the changes are unreadable", target: "/config/import", form: importedHost(), setup: webGoldenCorruptChangeFile,
				status: http.StatusInternalServerError, fix: openRecover},
		},
		"GET /config/changes": {closed("/config/changes"), unreadable("/config/changes", openRecover)},
		"/config/diff":        {closed("/config/diff"), unreadable("/config/diff", openRecover), unreviewed("/config/diff")},
		// The answer is an empty window.
		"/config/diff-close": {{name: "closed", target: "/config/diff-close", status: http.StatusOK}},
		"/config/commit":     {nothingToCommit("/config/commit"), unreviewed("/config/commit")},
		"/config/commit/":    {nothingToCommit("/config/commit/bgp/"), unreviewed("/config/commit/")},

		"POST /config/discard":  discard("/config/discard"),
		"POST /config/discard/": discard("/config/discard/bgp/"),
		"GET /config/recover": {
			{name: "nothing to recover", target: "/config/recover", status: http.StatusInternalServerError, fix: openRecover},
			{name: "another method", method: http.MethodHead, target: "/config/recover",
				status: http.StatusMethodNotAllowed, fix: openRecover},
		},
		"POST /config/recover": {
			{name: "confirmed", target: "/config/recover", form: recovery(corruptRecoveryContent), setup: webGoldenCorruptChangeFile,
				status: http.StatusSeeOther, header: location, address: on("/show/")},
			{name: "not confirmed", target: "/config/recover", form: url.Values{"confirm": {"no"}}, setup: webGoldenCorruptChangeFile,
				status: http.StatusBadRequest, fix: openRecover},
			{name: "another file", target: "/config/recover", form: recovery("set other"), setup: webGoldenCorruptChangeFile,
				status: http.StatusConflict, fix: openRecover},
			{name: "a busy editor", target: "/config/recover", form: recovery(corruptRecoveryContent), setup: editorIsBusy,
				status: http.StatusConflict, fix: openRecover},
			{name: "nothing to recover", target: "/config/recover", form: recovery(corruptRecoveryContent),
				status: http.StatusInternalServerError, fix: openRecover},
		},
	}
}

func importedHost() url.Values {
	return url.Values{"source": {"terminal"}, "location": {"absolute"}, "action": {"merge"}, "content": {"system { host other; }"}}
}

// request answers the request of c to the mount at prefix, for the row at
// pattern. It asks for the YANG editor, which the general mount otherwise
// serves only when the Workbench is not its startup mode.
func (c addressCase) request(t *testing.T, env *webGoldenEnv, pattern, prefix string) *http.Request {
	t.Helper()
	method := c.method
	if method == "" {
		method = http.MethodGet
		if rowMethod, _, found := strings.Cut(pattern, " "); found {
			method = rowMethod
		}
	}
	req := webGoldenRequest(t, env, webHandlerCase{Method: method, Target: prefix + c.target, Form: c.form.Encode(),
		HTMX: c.htmx, Cookies: map[string]string{uiModeSwitchCookie: uiModeTokenFinder}})
	if c.referer != "" {
		req.Header.Set("Referer", "https://"+req.Host+strings.ReplaceAll(c.referer, mountMark, prefix))
	}
	if c.current != "" {
		req.Header.Set("HX-Current-URL", "https://"+req.Host+strings.ReplaceAll(c.current, mountMark, prefix))
	}
	return req
}

// check asserts the address the answer names, on the mount at prefix.
func (c addressCase) check(t *testing.T, rec *httptest.ResponseRecorder, prefix string) {
	t.Helper()
	require.Equal(t, c.status, rec.Code, rec.Body.String())
	for _, name := range []string{"Location", "HX-Redirect", "HX-Push-Url"} {
		want := ""
		if name == c.header {
			want = strings.ReplaceAll(c.address, mountMark, prefix)
		}
		assert.Equal(t, want, rec.Header().Get(name), name)
	}
	if c.fix != "" {
		assert.Contains(t, answerText(rec), strings.ReplaceAll(c.fix, mountMark, prefix))
	}
}

var markupTag = regexp.MustCompile(`<[^>]*>`)

// answerText answers the text a reader sees. It leaves out the tags, whose
// addresses the templates write.
func answerText(rec *httptest.ResponseRecorder) string {
	return html.UnescapeString(markupTag.ReplaceAllString(rec.Body.String(), "\n"))
}

// hubEditorAddress finds an address of the hub's own editor in a text.
var hubEditorAddress = regexp.MustCompile(`(?:^|\s)/(?:show|config|fragment)(?:/|\s|$)`)

// otherMountServes reports whether address is one that the mount of the other
// file answers: the prefix once, and then the path of a row that every mount
// serves. It reads the table itself and not everyMountServes, which is a part of
// what these tests check.
func otherMountServes(address string) bool {
	rest, below := strings.CutPrefix(address, otherPrefix)
	if !below {
		return false
	}
	path, _, _ := strings.Cut(rest, "?")
	return slices.ContainsFunc(editorRoutes(), func(row editorRoute) bool {
		return row.scope == editorRouteEveryMount && catchAllTakes(patternPath(row.pattern), path)
	})
}

// otherMountLeadsOn is otherMountServes for an address that a browser or a
// reader follows. The root of the mount is one: it leads to the first page.
func otherMountLeadsOn(address string) bool {
	return address == otherPrefix+"/" || otherMountServes(address)
}

// assertStaysInMount refuses every address that the mount of the other file does
// not serve, in a header that a browser or htmx follows, in the markup and in
// the text of the answer. It answers the addresses of the markup that a later
// package owes (markupOwedBy).
func assertStaysInMount(t *testing.T, rec *httptest.ResponseRecorder) []string {
	t.Helper()
	stray, owed := strayMarkup(t, rec)
	assert.Empty(t, stray, "the markup names an address outside the mount")
	for name, values := range rec.Header() {
		switch {
		case strings.HasPrefix(name, "Hx-"):
		case name == "Location", name == "Content-Location", name == "Link", name == "Refresh":
		default:
			continue
		}
		for _, value := range values {
			if strings.Contains(value, "/") {
				assert.True(t, otherMountLeadsOn(value), "%s: %s leaves the mount", name, value)
			}
		}
	}
	text := answerText(rec)
	assert.Empty(t, hubEditorAddress.FindString(text), "the answer names an address of the hub's editor")
	for word := range strings.FieldsSeq(text) {
		if strings.HasPrefix(word, otherPrefix) {
			assert.True(t, otherMountLeadsOn(strings.TrimRight(word, ".,;:")), "the text names %s, which the mount does not serve", word)
		}
	}
	return owed
}

// TestEveryDeviceMountPageStaysInMount asks every row of the table for the
// answers that name an address, and then for every kind of page and fragment
// (mountPages), on the mount of another file. It reads the headers, the fix of
// a refusal and every address in the markup.
//
// VALIDATES: AC-21: each redirect, each HX- header, each fix and each address
// of the markup holds the prefix of the mount once, and then a path that the
// mount serves. The markup that package 2h owes is named in markupOwedBy, and
// the test turns red when it is owed no more. The addresses that cli.js builds
// are package 2b's.
// PREVENTS: a click or a fix that takes the operator from the configuration of
// one file to the hub's own.
// MUTATION: return path unchanged from mountedAddress (the headers), err
// unchanged from mountedRefusal (the fixes of the cli package), path unchanged
// from pageAddress (the markup), or m.prefix+m.prefix+path from
// EditorMount.address. A row that is added to the table with no case here also
// turns it red.
func TestEveryDeviceMountPageStaysInMount(t *testing.T) {
	var owed []string
	cases := addressCases()
	env := newWebGoldenEnv(t, false)
	for _, row := range editorRoutes() {
		if row.scope != editorRouteEveryMount {
			continue
		}
		rowCases := cases[row.pattern]
		delete(cases, row.pattern)
		if !assert.NotEmpty(t, rowCases, "the row %q has no case: add one for each address its answers name", row.pattern) {
			continue
		}
		for _, c := range rowCases {
			t.Run(row.pattern+" "+c.name, func(t *testing.T) {
				path, _, _ := strings.Cut(c.target, "?")
				require.True(t, catchAllTakes(patternPath(row.pattern), path), "the case asks another row")
				handler, mgr := serveFileMount(t, env)
				if c.setup != nil {
					c.setup(t, mgr)
				}
				rec := httptest.NewRecorder()
				handler.ServeHTTP(rec, c.request(t, env, row.pattern, otherPrefix))
				c.check(t, rec, otherPrefix)
				owed = append(owed, assertStaysInMount(t, rec)...)
			})
		}
	}
	assert.Empty(t, cases, "these cases have no row in the table")

	reader := newWebGoldenEnv(t, true)
	for _, page := range mountPages() {
		t.Run("page: "+page.Name, func(t *testing.T) {
			pageEnv := env
			if page.ReadOnly {
				pageEnv = reader
			}
			rec := page.serve(t, pageEnv)
			owed = append(owed, assertStaysInMount(t, rec)...)
			drawn := map[string]bool{}
			for _, address := range readMarkupAddresses(t, rec) {
				drawn[address.attribute+" "+address.value] = true
			}
			for _, want := range page.draws {
				attribute, path, _ := strings.Cut(want, " ")
				assert.True(t, drawn[attribute+" "+otherPrefix+path], "the page does not draw %s below the prefix", want)
			}
		})
	}
	assert.NotEmpty(t, owed, "package 2h has given its templates their prefix: remove markupOwedBy")
	for _, address := range slices.Compact(slices.Sorted(slices.Values(owed))) {
		t.Logf("still without the prefix: %s", address)
	}
}

// TestGeneralMountAnswersKeepTheirAddresses asks the general mount the same
// requests. The golden files show one answer of each route, and few of the
// headers and refusals here.
//
// VALIDATES: the hub's own editor names its addresses with no prefix.
// PREVENTS: a prefix, or a lost address, in an answer of the hub's editor.
// MUTATION: give the general mount a prefix, or write m.prefix+"/" in address.
func TestGeneralMountAnswersKeepTheirAddresses(t *testing.T) {
	for pattern, rowCases := range addressCases() {
		for _, c := range rowCases {
			t.Run(pattern+" "+c.name, func(t *testing.T) {
				env := newWebGoldenEnv(t, false)
				_, handler := newGeneralMountMux(t, env)
				if c.setup != nil {
					c.setup(t, env.parts.Manager)
				}
				rec := httptest.NewRecorder()
				handler.ServeHTTP(rec, c.request(t, env, pattern, ""))
				c.check(t, rec, "")
			})
		}
	}
}

// TestPageAddressOfABrowserStaysInMount sends the page address of a browser
// that is not a page of the mount to the two handlers that go back to it.
//
// VALIDATES: discard goes one level up, and a saved form goes back, only when
// the mount serves the page. Any other page gives the first page.
// PREVENTS: a redirect to another host, to another mount, or to the hub's own
// editor, from a header the client writes.
// MUTATION: drop isSameOriginPath, cutPrefix or everyMountServes from pagePath,
// or read u.Path in place of u.EscapedPath in backToRefererOrShow.
func TestPageAddressOfABrowserStaysInMount(t *testing.T) {
	const first = "/show/"
	env := newWebGoldenEnv(t, false)
	for _, c := range []struct {
		name, page string
		// parent and same are where discard and the form go.
		parent, same string
	}{
		{"no page", "", first, first},
		{"a host with no scheme", "//evil.example/show/bgp/", first, first},
		{"a host before the prefix", "//evil.example" + otherPrefix + "/show/bgp/", first, "/show/bgp/"},
		{"another site", "https://evil.example/show/bgp/", first, first},
		{"another site with no path", "https://evil.example", first, first},
		{"no address", "javascript:alert(1)//show/bgp/", first, first},
		{"a backslash", `/\evil.example/show/`, first, first},
		{"the hub's own editor", "https://example.com/show/bgp/peer/", first, first},
		{"the prefix with its slash decoded", "https://example.com/elsewhere/other/file/show/bgp/peer/", first, first},
		{"another mount", "https://example.com/elsewhere/third/show/bgp/peer/", first, first},
		{"a longer name", "https://example.com" + otherPrefix + "2/show/bgp/peer/", first, first},
		{"dot segments", "https://example.com" + otherPrefix + "/show/../../../show/bgp/", first, first},
		{"encoded dot segments", "https://example.com" + otherPrefix + "/show/%2e%2e/%2E%2E/bgp/", first, first},
		{"an empty segment", "https://example.com" + otherPrefix + "//evil.example/show/", first, first},
		{"an address of the hub alone", "https://example.com" + otherPrefix + "/config/inspect/form", first, first},
		{"the address of the mount", "https://example.com" + otherPrefix + "/", first, first},
		{"the first page", "https://example.com" + otherPrefix + "/show/", first, first},
		{"a page", "https://example.com" + otherPrefix + "/show/bgp/peer/", "/show/bgp/", "/show/bgp/peer/"},
		{"a key with a slash", "https://example.com" + otherPrefix + "/show/bgp/peer/a%2Fb/", "/show/bgp/peer/", "/show/bgp/peer/a%2Fb/"},
		{"a host in the query", "https://example.com" + otherPrefix + "/show/bgp/peer/?next=//evil.example/x/", "/show/bgp/", "/show/bgp/peer/"},
	} {
		t.Run(c.name, func(t *testing.T) {
			handler, _ := serveFileMount(t, env)
			for _, asked := range []struct {
				target, page, answer, want string
				htmx                       bool
			}{
				{"/config/discard", "HX-Current-URL", "HX-Redirect", c.parent, true},
				{"/config/discard", "Referer", "Location", c.parent, false},
				{"/config/form/bgp/", "Referer", "Location", c.same, false},
			} {
				req := webGoldenRequest(t, env, webHandlerCase{Method: http.MethodPost, Target: otherPrefix + asked.target, HTMX: asked.htmx})
				if c.page != "" {
					req.Header.Set(asked.page, c.page)
				}
				rec := httptest.NewRecorder()
				handler.ServeHTTP(rec, req)
				assert.Equal(t, otherPrefix+asked.want, rec.Header().Get(asked.answer), "%s, by %s: %s", asked.target, asked.page, rec.Body)
				assertStaysInMount(t, rec)
			}
		})
	}
}

// TestMountedRefusalRewritesOnlyAnAddress gives the manager of each mount the
// refusals of the cli package.
//
// VALIDATES: a fix that names an address of the editor gets the prefix, and the
// rest of the refusal and its cause stay. Every other error stays as it is.
// PREVENTS: a prefix on "/login", a prefix written twice, and a changed refusal
// on the hub's own editor.
// MUTATION: drop everyMountServes, or the test of the empty prefix.
func TestMountedRefusalRewritesOnlyAnAddress(t *testing.T) {
	cause := errors.New("read failed")
	owner := opererr.Wrap(cause, "It cannot be opened.", "The file is kept", "Reload /show/")
	hub, other := &EditorManager{}, &EditorManager{}
	hub.claim("")
	other.claim(otherPrefix)

	assert.Same(t, owner, hub.mountedRefusal(owner))
	assert.NoError(t, other.mountedRefusal(nil))
	assert.Equal(t, cause, other.mountedRefusal(cause))
	login := opererr.New("Sign in.", "No session is open", "Open /login")
	assert.Same(t, login, other.mountedRefusal(login))

	got := other.mountedRefusal(owner)
	assert.Equal(t, opererr.Wrap(cause, "It cannot be opened.", "The file is kept", "Reload "+otherPrefix+"/show/").Error(), got.Error())
	assert.ErrorIs(t, got, cause)
	assert.Same(t, got, other.mountedRefusal(got), "rewritten once")

	assert.Equal(t, "Reload "+otherPrefix+"/show/", other.recoveryRefreshFailure(cause).Fix())
	assert.Equal(t, "Open "+otherPrefix+"/config/recover", other.recoveryRefusal(cause).Fix())
}

// TestOneManagerServesOneMount builds two mounts over one manager.
//
// VALIDATES: a mount built again at the same address is served, and one at
// another address is a defect of Ze, whichever of the two came first.
// PREVENTS: refusals of one file that name the addresses of another mount.
// MUTATION: drop the claim of one constructor, or read an empty prefix as no
// claim.
func TestOneManagerServesOneMount(t *testing.T) {
	general := func(parts EditorParts) { NewGeneralEditorMount(parts, everyHubHandler()) }
	other := func(parts EditorParts) { NewFileEditorMount(otherAddress(), parts) }
	third := func(parts EditorParts) { NewFileEditorMount([]string{"elsewhere", "third"}, parts) }
	const thirdPrefix = "/elsewhere/third"
	env := newWebGoldenEnv(t, false)
	for name, c := range map[string]struct {
		first, second func(EditorParts)
		// at holds the two prefixes of a refused pair, in order.
		at []string
	}{
		"the hub twice":        {first: general, second: general},
		"a file twice":         {first: other, second: other},
		"the hub, then a file": {general, other, []string{"", otherPrefix}},
		"a file, then the hub": {other, general, []string{otherPrefix, ""}},
		"two files":            {other, third, []string{otherPrefix, thirdPrefix}},
		"two files, reversed":  {third, other, []string{thirdPrefix, otherPrefix}},
	} {
		t.Run(name, func(t *testing.T) {
			parts := env.parts
			parts.Manager = newOtherManager(t, parts.Schema)
			parts.OtherEditors = otherEditorsPresent()
			c.first(parts)
			if c.at == nil {
				assert.NotPanics(t, func() { c.second(parts) })
				return
			}
			assert.PanicsWithValue(t, "BUG: web: one editor manager serves two mounts, at "+c.at[0]+"/ and at "+c.at[1]+"/",
				func() { c.second(parts) })
		})
	}
}

// resultWriteFails refuses the first write of a body, as a client that went
// away does. The refusal written after it is kept.
type resultWriteFails struct {
	*httptest.ResponseRecorder
	failed bool
}

func (w *resultWriteFails) Write(body []byte) (int, error) {
	if !w.failed {
		w.failed = true
		return 0, errors.New("injected write failure")
	}
	return w.ResponseRecorder.Write(body)
}

// TestAppliedCommitStaysInMount commits a change on each kind of mount.
//
// VALIDATES: a clean commit goes to the root of the mount. When the result page
// of a commit with an advisory cannot be written, the fix names the first page
// of the mount.
// PREVENTS: an applied commit that ends on the hub's own editor.
// MUTATION: write either address without mountedAddress.
func TestAppliedCommitStaysInMount(t *testing.T) {
	for _, prefix := range []string{"", otherPrefix} {
		for _, advised := range []bool{false, true} {
			t.Run(fmt.Sprintf("at %s/ advised %t", prefix, advised), func(t *testing.T) {
				mgr, schema := newPromotingEditorManagerOver(t, windowCommittedConfig)
				handler := serveMountAt(t, prefix, mgr, schema)
				store := &graphicalCommitCleanupStore{Storage: mgr.store}
				mgr.store = store
				mgr.SetCommitHook(func() error {
					if err := storage.PromoteCandidate(store, mgr.configPath); err != nil {
						return err
					}
					store.failNextLock = advised
					return nil
				})
				require.NoError(t, mgr.SetValue("alice", []string{"bgp"}, "router-id", "10.0.0.9"))

				rec := &resultWriteFails{ResponseRecorder: httptest.NewRecorder(), failed: !advised}
				handler.ServeHTTP(rec, postConfigRequest(t, prefix+"/config/commit", url.Values{}, "alice"))

				requireCommitted(t, mgr, "10.0.0.9", "10.0.0.250")
				if advised {
					assert.Contains(t, rec.Body.String(), "The commit applied, but its result page could not be displayed.")
					assert.Contains(t, rec.Body.String(), "fix: Open "+prefix+"/show/\n")
					return
				}
				assert.Equal(t, http.StatusSeeOther, rec.Code, rec.Body.String())
				assert.Equal(t, prefix+"/", rec.Header().Get("Location"))
			})
		}
	}
}

// serveMountAt serves one mount of either kind for the account "alice", with no
// login of its own. An empty prefix asks for the general mount.
func serveMountAt(t *testing.T, prefix string, mgr *EditorManager, schema *config.Schema) http.Handler {
	t.Helper()
	renderer, err := NewRenderer()
	require.NoError(t, err)
	parts := EditorParts{Renderer: renderer, Schema: schema, Manager: mgr,
		Authenticate: func(next http.Handler) http.Handler { return AccountMiddleware("alice", next) }}
	mux := http.NewServeMux()
	if prefix != "" {
		parts.OtherEditors = otherEditorsPresent()
		ofAnotherFile(mgr)
		mux.Handle(prefix+"/", namedBy(prefix+"/", NewFileEditorMount(otherAddress(), parts)))
		return mux
	}
	for _, route := range NewGeneralEditorMount(parts, everyHubHandler()).Routes() {
		mux.Handle(route.Pattern, route.Handler)
	}
	return mux
}

// entryCreated accepts every new entry. The schema of the test below is not the
// one the editor reads, and the redirect is what the test is about.
type entryCreated struct{ contract.Editor }

func (entryCreated) CreateEntry([]string) error { return nil }

// TestAddedEntryStaysInMount adds an entry to the two kinds of list that
// redirect to the new entry. No module of Ze has either kind, so the test
// states them.
//
// VALIDATES: the page of a new entry is on the mount that added it.
// PREVENTS: an entry added to one file, and then looked for in the hub's own.
// MUTATION: set HX-Redirect to target without htmxRedirect.
func TestAddedEntryStaysInMount(t *testing.T) {
	schema := config.NewSchema()
	schema.Define("notes", config.List(config.TypeString, config.Field("text", config.Leaf(config.TypeString))))
	schema.Define("routes", config.InlineList(config.TypeString, config.Field("description", config.Leaf(config.TypeString))))
	for _, prefix := range []string{"", otherPrefix} {
		for target, c := range map[string]struct {
			form url.Values
			want string
		}{
			"/config/add/notes/":  {url.Values{}, "/show/notes/1/"},
			"/config/add/routes/": {url.Values{"name": {"lab"}}, "/show/routes/lab/"},
		} {
			t.Run(prefix+target, func(t *testing.T) {
				mgr, _ := newHandlerTestManager(t)
				session, err := mgr.GetOrCreate("alice")
				require.NoError(t, err)
				session.editor = entryCreated{session.editor}
				req := postConfigRequest(t, prefix+target, c.form, "alice")
				req.Header.Set("HX-Request", htmxRequestTrue)
				rec := httptest.NewRecorder()
				serveMountAt(t, prefix, mgr, schema).ServeHTTP(rec, req)
				require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
				assert.Equal(t, prefix+c.want, rec.Header().Get("HX-Redirect"))
			})
		}
	}
}

// TestRecoveryDisplayFailureStaysInMount answers a recovery page that could not
// be drawn.
//
// VALIDATES: its fix is on the mount the request reached.
// PREVENTS: a fix that opens the recovery of the hub's own file.
// MUTATION: write configRecoveryPath with no mountedAddress.
func TestRecoveryDisplayFailureStaysInMount(t *testing.T) {
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/config/recover", http.NoBody)
	for prefix, mounted := range map[string]*http.Request{
		"":          req,
		otherPrefix: req.WithContext(withEditorMount(req.Context(), &EditorMount{prefix: otherPrefix})),
	} {
		rec := httptest.NewRecorder()
		writeConfigRecoveryDisplayFailure(rec, mounted, errors.New("injected render failure"))
		assert.Contains(t, rec.Body.String(), "fix: Open "+prefix+"/config/recover")
	}
}

// TestEveryRenderKnowsItsMount draws a component that writes the address of the
// mount it finds in its context.
//
// VALIDATES: the renderer of each mount holds that very mount and gives it to a
// component, and the renderer the mount was built from holds none.
// PREVENTS: a page that writes the hub's address because no mount was stated.
// MUTATION: drop onMount from either constructor, render with
// context.Background, or set r.mount in onMount without the copy.
func TestEveryRenderKnowsItsMount(t *testing.T) {
	const none = "no mount"
	address := templ.ComponentFunc(func(ctx context.Context, w io.Writer) error {
		text := none
		if mount, mounted := editorMountFrom(ctx); mounted {
			text = mount.address("/show/")
		}
		_, err := io.WriteString(w, text)
		return err
	})
	parts := newWebGoldenEnv(t, false).parts
	general := NewGeneralEditorMount(parts, everyHubHandler())
	otherParts := parts
	otherParts.Manager = newOtherManager(t, parts.Schema)
	otherParts.OtherEditors = otherEditorsPresent()
	other := newFileEditorMount(otherAddress(), otherParts)
	assert.Same(t, general, general.parts.Renderer.mount)
	assert.Same(t, other, other.parts.Renderer.mount)
	assert.Nil(t, parts.Renderer.mount, "a mount draws with a copy")

	for name, c := range map[string]struct {
		renderer *Renderer
		want     string
	}{
		"the general mount":  {general.parts.Renderer, "/show/"},
		"the other file":     {other.parts.Renderer, otherPrefix + "/show/"},
		"no mount stated":    {parts.Renderer, none},
		"no renderer at all": {nil, none},
	} {
		assert.Equal(t, c.want, string(c.renderer.renderComponent("address", address)), name)
		rec := httptest.NewRecorder()
		require.NoError(t, c.renderer.writeComponent(rec, "address", address), name)
		assert.Equal(t, c.want, rec.Body.String(), name)

		// The two review windows are drawn by draw. Their buttons hold addresses,
		// so neither window is drawn when no mount is stated.
		drawn, err := c.renderer.draw(address)
		require.NoError(t, err, name)
		assert.Equal(t, c.want, string(drawn), name)
		closed, closedErr := c.renderer.RenderDiffModal()
		open, openErr := c.renderer.RenderDiffModalOpen("+ router-id 192.0.2.1", 1)
		if c.want == none {
			require.ErrorIs(t, closedErr, errNoEditorMount, name)
			require.ErrorIs(t, openErr, errNoEditorMount, name)
			assert.Empty(t, closed, name)
			assert.Empty(t, open, name)
			continue
		}
		commit := `hx-post="` + strings.TrimSuffix(c.want, "/show/") + `/config/commit"`
		require.NoError(t, closedErr, name)
		assert.Contains(t, string(closed), `class="diff-modal"`, name)
		assert.Contains(t, string(closed), commit, name)
		require.NoError(t, openErr, name)
		assert.Contains(t, string(open), "+ router-id 192.0.2.1", name)
		assert.Contains(t, string(open), commit, name)
	}
}

// TestFailedComponentAnswersANotice draws a component that fails after it wrote
// a part of itself.
//
// VALIDATES: the reader is told that a part of the page is missing, why, and
// what to do, in escaped text that holds neither the cause nor the part.
// PREVENTS: an empty answer with status 200, which reads as a page with nothing
// in it.
// MUTATION: answer "" from renderComponent when draw fails.
func TestFailedComponentAnswersANotice(t *testing.T) {
	broken := templ.ComponentFunc(func(_ context.Context, w io.Writer) error {
		if _, err := io.WriteString(w, "<div>half"); err != nil {
			return err
		}
		return errors.New("injected <render> failure")
	})
	renderer, err := NewRenderer()
	require.NoError(t, err)
	for _, r := range []*Renderer{renderer, nil} {
		notice := string(r.renderComponent("broken", broken))
		assert.Contains(t, notice, "This part of the page could not be drawn.")
		assert.Contains(t, notice, "drawing it made no change")
		assert.Contains(t, notice, "fix: reload the page")
		assert.NotContains(t, notice, "<", "the notice holds no markup")
		assert.NotContains(t, notice, "injected")
		assert.NotContains(t, notice, "half")
	}
}
