//go:build ze_web

// Design: docs/architecture/web-interface.md -- how a request names its editor
// Related: service_web.go -- startWebServer, which joins the pieces read here

package hub

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	zeweb "github.com/ze-software/ze/internal/component/web"
)

// otherEditorServed is true while a test wants the feature route below, which
// says that it serves an editor beside the hub's own.
var otherEditorServed atomic.Bool

func init() {
	zeweb.RegisterWebRoute(zeweb.WebRoute{
		Pattern: "GET /elsewhere/", Wrap: zeweb.WrapAuth, Enabled: otherEditorServed.Load,
		Build: func(deps zeweb.RouteDeps) http.Handler {
			deps.OtherEditors.Register(func() bool { return true })
			return http.NotFoundHandler()
		},
	})
}

// TestHubAsksForTheEditorOnceAnotherIsServed starts the production server with
// a feature route that registers another editor, and without it.
//
// VALIDATES: AC-10: a registration made while the routes are built reaches the
// hub's editor, its CLI page and its admin console. Their pages carry the name,
// and an unnamed import is refused with the candidate unchanged. With nothing
// registered no page carries a name and the same import is staged.
// PREVENTS: a declaration that startWebServer passes to one of the three and
// not to the others.
// MUTATION: drop OtherEditors from EditorParts or from RouteDeps in
// startWebServer, or call OnHubEditor(nil) there.
func TestHubAsksForTheEditorOnceAnotherIsServed(t *testing.T) {
	const header = "X-Ze-Editor"
	for name, served := range map[string]bool{"one editor": false, "another editor": true} {
		t.Run(name, func(t *testing.T) {
			otherEditorServed.Store(served)
			t.Cleanup(func() { otherEditorServed.Store(false) })
			s := newGraphicalImportServer(t)

			for _, path := range []string{"/show/", "/cli", "/admin/"} {
				request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, s.base+path, http.NoBody)
				require.NoError(t, err)
				request.AddCookie(s.admin)
				response, err := s.client.Do(request)
				require.NoError(t, err)
				page, err := io.ReadAll(response.Body)
				require.NoError(t, err)
				require.NoError(t, response.Body.Close())
				require.Equal(t, http.StatusOK, response.StatusCode, path)
				require.Contains(t, string(page), "<body", path)
				assert.Equal(t, served, strings.Contains(string(page), "hx-headers:inherited="), path)
				assert.Equal(t, served, strings.Contains(string(page), header), path)
			}

			fields := url.Values{"source": {"terminal"}, "location": {"absolute"}, "action": {"merge"}, "path": {""},
				"content": {"system { host import-named; }"}}
			candidate := func() string { return s.editors.ContentAtPath("import-admin", []string{"system"}) }
			response, body := s.paste(t, fields)
			require.NoError(t, response.Body.Close())
			if !served {
				assert.Equal(t, http.StatusOK, response.StatusCode, body)
				assert.Contains(t, candidate(), "import-named")
				return
			}
			assert.Equal(t, http.StatusForbidden, response.StatusCode, body)
			assert.Contains(t, body, "This request does not say which editor it comes from.")
			assert.NotContains(t, candidate(), "import-named")

			response, body = s.request(t, http.MethodPost, "/config/import?"+header+"=%2F", strings.NewReader(fields.Encode()),
				"application/x-www-form-urlencoded", s.admin, s.base)
			require.NoError(t, response.Body.Close())
			assert.Equal(t, http.StatusOK, response.StatusCode, body)
			assert.Contains(t, candidate(), "import-named")
		})
	}
}
