// Design: docs/architecture/api/architecture.md -- REST config session path words
// Related: server.go -- handleConfigSet, handleConfigDeleteOrDiscard, ServeMux

package rest

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/api"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

type recordingPathEditor struct {
	sets    [][]string
	deletes [][]string
	value   string
	diff    string
	discard bool
}

func (e *recordingPathEditor) SetValue(path []string, key, value string) error {
	words := make([]string, 0, len(path)+1)
	words = append(words, path...)
	words = append(words, key)
	e.sets = append(e.sets, words)
	e.value = value
	e.diff = "+changed\n"
	return nil
}

func (e *recordingPathEditor) DeleteByPath(fullPath []string) error {
	words := make([]string, len(fullPath))
	copy(words, fullPath)
	e.deletes = append(e.deletes, words)
	e.diff = "-deleted\n"
	return nil
}

func (e *recordingPathEditor) EnableDeltaTracking()              {}
func (e *recordingPathEditor) Diff() string                      { return e.diff }
func (e *recordingPathEditor) ClearCandidate() error             { return nil }
func (e *recordingPathEditor) MarkCommittedContent(string) error { return nil }
func (e *recordingPathEditor) Discard() error                    { e.discard = true; return nil }
func (e *recordingPathEditor) OriginalContent() string           { return "" }
func (e *recordingPathEditor) WorkingContent() string            { return "" }
func (e *recordingPathEditor) CommitDelta(sourceaccess.CommitOrigin, func(string, string) error) ([]string, error) {
	return nil, nil
}
func (e *recordingPathEditor) VerifyDelta(sourceaccess.CommitOrigin, func(string, string) error) (previous, candidate string, err error) {
	return "", "", nil
}

func (e *recordingPathEditor) StageDeltaCandidate(time.Time, sourceaccess.CommitOrigin, func(string, string) error) (string, string, []string, error) {
	return "", "v1", nil, nil
}

func newPathWordsRESTServer(t *testing.T, editor *recordingPathEditor) (*RESTServer, string, map[string]string) {
	t.Helper()
	engine := testEngine()
	openAPI, err := api.OpenAPISchema(listCommandsForTest(t, engine))
	require.NoError(t, err)
	sessions := api.NewConfigSessionManager(func() (api.ConfigEditor, error) {
		return editor, nil
	})
	srv, err := NewRESTServer(RESTConfig{
		ListenAddrs:    []string{"127.0.0.1:0"},
		Authentication: testAuthentication("secret", nil, nil),
	}, engine, sessions, func() []byte { return openAPI })
	require.NoError(t, err)
	headers := map[string]string{"Authorization": "Bearer secret", "Content-Type": "application/json"}
	created := doWithHeader(t, srv, http.MethodPost, "/api/v1/config/sessions", "", headers)
	require.Equal(t, http.StatusCreated, created.Status, created.Body)
	var body map[string]string
	require.NoError(t, json.Unmarshal([]byte(created.Body), &body))
	id := body["session-id"]
	require.NotEmpty(t, id)
	return srv, id, headers
}

func doRawREST(t *testing.T, srv *RESTServer, method, target, body string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var req *http.Request
	if body == "" {
		req = httptest.NewRequestWithContext(t.Context(), method, target, http.NoBody)
	} else {
		req = httptest.NewRequestWithContext(t.Context(), method, target, strings.NewReader(body))
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	w := httptest.NewRecorder()
	srv.srv.Handler.ServeHTTP(w, req)
	return w
}

// VALIDATES: AC-40 and AC-42 for REST config sessions through the server's
// real ServeMux: keys holding dots, slashes (%2F), and colons reach the editor
// as single words; dotted text and empty words are refused; internal empty URL
// words get 307 with cleaned Location; trailing slash and lone slash get 400
// without discarding the session.
// PREVENTS: REST splitting IP address keys on dots, misreading a trailing
// slash as session discard, or decoding %2F before splitting URL segments.
func TestConfigSessionPathWords(t *testing.T) {
	t.Run("set and delete preserve special keys", func(t *testing.T) {
		editor := &recordingPathEditor{}
		srv, id, headers := newPathWordsRESTServer(t, editor)
		cases := []struct {
			name       string
			setJSON    string
			wantSet    []string
			deleteURL  string
			wantDelete []string
		}{
			{
				name:       "dotted ipv4 key",
				setJSON:    `{"path":["system","name-server","192.0.2.53","source-address"],"value":"auto"}`,
				wantSet:    []string{"system", "name-server", "192.0.2.53", "source-address"},
				deleteURL:  "/api/v1/config/sessions/" + id + "/system/name-server/192.0.2.53",
				wantDelete: []string{"system", "name-server", "192.0.2.53"},
			},
			{
				name:       "slash key percent-encoded",
				setJSON:    `{"path":["policy","prefix-list","edge/in","description"],"value":"in"}`,
				wantSet:    []string{"policy", "prefix-list", "edge/in", "description"},
				deleteURL:  "/api/v1/config/sessions/" + id + "/policy/prefix-list/edge%2Fin",
				wantDelete: []string{"policy", "prefix-list", "edge/in"},
			},
			{
				name:       "colon ipv6 key",
				setJSON:    `{"path":["system","name-server","2001:db8::53","source-address"],"value":"auto"}`,
				wantSet:    []string{"system", "name-server", "2001:db8::53", "source-address"},
				deleteURL:  "/api/v1/config/sessions/" + id + "/system/name-server/2001:db8::53",
				wantDelete: []string{"system", "name-server", "2001:db8::53"},
			},
		}
		for _, tc := range cases {
			setResp := doRawREST(t, srv, http.MethodPut, "/api/v1/config/sessions/"+id, tc.setJSON, headers)
			require.Equal(t, http.StatusOK, setResp.Code, "%s: %s", tc.name, setResp.Body.String())
			assert.Equal(t, tc.wantSet, editor.sets[len(editor.sets)-1], tc.name)

			delResp := doRawREST(t, srv, http.MethodDelete, tc.deleteURL, "", headers)
			require.Equal(t, http.StatusOK, delResp.Code, "%s: %s", tc.name, delResp.Body.String())
			assert.Equal(t, tc.wantDelete, editor.deletes[len(editor.deletes)-1], tc.name)
		}
	})

	t.Run("dotted body and empty words refused", func(t *testing.T) {
		editor := &recordingPathEditor{}
		srv, id, headers := newPathWordsRESTServer(t, editor)

		dotted := doRawREST(t, srv, http.MethodPut, "/api/v1/config/sessions/"+id,
			`{"path":"bgp.router-id","value":"10.0.0.1"}`, headers)
		require.Equal(t, http.StatusBadRequest, dotted.Code, dotted.Body.String())
		problem, why, fix := operatorErrorParts(t, dotted.Body.String())
		assert.Equal(t, `path "bgp.router-id" is one text`, problem)
		assert.Contains(t, why, "192.0.2.53 holds dots")
		assert.Equal(t, `{"path":["bgp","router-id"],"value":"10.0.0.1"}`, fix)

		emptyWord := doRawREST(t, srv, http.MethodPut, "/api/v1/config/sessions/"+id,
			`{"path":["system","","name-server"],"value":"auto"}`, headers)
		require.Equal(t, http.StatusBadRequest, emptyWord.Code, emptyWord.Body.String())
		assert.Contains(t, emptyWord.Body.String(), "empty word")

		dottedDel := doRawREST(t, srv, http.MethodDelete, "/api/v1/config/sessions/"+id+"/bgp.router-id", "", headers)
		require.Equal(t, http.StatusBadRequest, dottedDel.Code, dottedDel.Body.String())
		_, _, delFix := operatorErrorParts(t, dottedDel.Body.String())
		assert.Equal(t, "DELETE /api/v1/config/sessions/"+id+"/bgp/router-id", delFix)

		assert.Empty(t, editor.sets)
		assert.Empty(t, editor.deletes)
		assert.Empty(t, editor.diff)
	})

	t.Run("servemux redirects internal empty words and refuses trailing slash", func(t *testing.T) {
		editor := &recordingPathEditor{}
		srv, id, headers := newPathWordsRESTServer(t, editor)
		base := "/api/v1/config/sessions/" + id

		mid := doRawREST(t, srv, http.MethodDelete, base+"/system//name-server", "", headers)
		assert.Equal(t, http.StatusTemporaryRedirect, mid.Code)
		assert.Equal(t, base+"/system/name-server", mid.Header().Get("Location"))

		doubleTrail := doRawREST(t, srv, http.MethodDelete, base+"/system//", "", headers)
		assert.Equal(t, http.StatusTemporaryRedirect, doubleTrail.Code)
		assert.Equal(t, base+"/system/", doubleTrail.Header().Get("Location"))

		trail := doRawREST(t, srv, http.MethodDelete, base+"/system/", "", headers)
		assert.Equal(t, http.StatusBadRequest, trail.Code, trail.Body.String())
		assert.Contains(t, trail.Body.String(), "empty word")

		loneSlash := doRawREST(t, srv, http.MethodDelete, base+"/", "", headers)
		assert.Equal(t, http.StatusBadRequest, loneSlash.Code, loneSlash.Body.String())
		assert.Contains(t, loneSlash.Body.String(), "empty word")
		assert.False(t, editor.discard, "trailing slash must not discard session")
		assert.Empty(t, editor.deletes)

		diff := doRawREST(t, srv, http.MethodGet, base+"/diff", "", headers)
		assert.Equal(t, http.StatusOK, diff.Code, "session remains open after refusals")
	})
}
