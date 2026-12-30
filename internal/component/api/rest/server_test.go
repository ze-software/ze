package rest

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/api"
	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

func testAuthentication(token string, authenticate func(string) (string, bool), authorizer aaa.Authorizer) api.AuthenticationProvider {
	return func() api.Authentication {
		if authenticate != nil {
			return api.Authentication{
				Authenticate: func(header, _ string) (api.CallerIdentity, bool) {
					username, ok := authenticate(header)
					return api.CallerIdentity{Username: username, Authorizer: authorizer}, ok
				},
			}
		}
		if token != "" {
			return api.Authentication{
				Authenticate: func(header, _ string) (api.CallerIdentity, bool) {
					return api.CallerIdentity{
						Username:   aaa.ReservedSharedAPIUsername,
						Authorizer: authorizer,
					}, header == "Bearer "+token
				},
			}
		}
		return api.Authentication{}
	}
}

// testEngine creates an APIEngine with fake implementations for testing.
func testEngine() *api.APIEngine {
	exec := func(_ context.Context, _ api.CallerIdentity, command string) (*plugin.Response, error) {
		switch command {
		case "show bgp peer":
			return plugin.NewResponse(api.StatusDone, plugin.RawJSON(`{"peer-count":3}`)), nil
		case "show version":
			return plugin.NewResponse(api.StatusDone, plugin.RawJSON(`{"version":"1.0"}`)), nil
		default:
			return plugin.NewResponse(api.StatusDone, plugin.Map{"result": "ok", "message": command}), nil
		}
	}
	cmds := func() ([]api.CommandMeta, error) {
		return []api.CommandMeta{
			{Name: "show bgp peer", ShortHelp: "Show BGP summary", ReadOnly: true},
			{Name: "show status", ShortHelp: "Show process status", ReadOnly: true},
			{Name: "bgp monitor", ShortHelp: "Monitor BGP events", ReadOnly: true},
			{Name: "show rib", ShortHelp: "Show routes", ReadOnly: true, Params: []api.ParamMeta{
				{Name: "family", Type: "string", ShortHelp: "Address family"},
			}},
			{Name: "request reload", ShortHelp: "Reload config", ReadOnly: false},
		}, nil
	}
	auth := func(_, _ string) bool { return true }
	stream := func(_ context.Context, _ api.CallerIdentity, _ string) (<-chan string, func(), error) {
		ch := make(chan string, 2) //nolint:mnd // test events
		ch <- `{"event":"update"}`
		ch <- `{"event":"withdraw"}`
		close(ch)
		return ch, func() {}, nil
	}
	return api.NewAPIEngine(exec, cmds, auth, stream)
}

// testServer creates a RESTServer backed by httptest for testing, whose clients
// log in (logIn).
func testServer(t *testing.T) *RESTServer {
	t.Helper()
	engine := testEngine()
	openAPI, err := api.OpenAPISchema(listCommandsForTest(t, engine))
	require.NoError(t, err)

	sessions := api.NewConfigSessionManager(func() (api.ConfigEditor, error) {
		return &fakeEditor{values: make(map[string]string)}, nil
	})

	srv, err := NewRESTServer(RESTConfig{ListenAddrs: []string{"127.0.0.1:0"}, Authentication: testAuthentication(writerToken, nil, nil)}, engine, sessions, func() []byte { return openAPI })
	require.NoError(t, err)
	return logIn(srv)
}

// writerToken is the shared API token testServer and testWriterServer accept.
const writerToken = "secret"

// logIn makes every client of srv log in: a request that carries no
// Authorization header gets writerToken. It is for a test that is not about
// login, over a server built with testAuthentication(writerToken, nil, nil).
func logIn(srv *RESTServer) *RESTServer {
	gated := srv.srv.Handler
	srv.srv.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			r.Header.Set("Authorization", "Bearer "+writerToken)
		}
		gated.ServeHTTP(w, r)
	})
	return srv
}

// testWriterServer creates a RESTServer like testServer whose callers
// authenticate with writerToken themselves (doWriter): a request that sends no
// credential is refused.
func testWriterServer(t *testing.T) *RESTServer {
	t.Helper()
	engine := testEngine()
	openAPI, err := api.OpenAPISchema(listCommandsForTest(t, engine))
	require.NoError(t, err)

	sessions := api.NewConfigSessionManager(func() (api.ConfigEditor, error) {
		return &fakeEditor{values: make(map[string]string)}, nil
	})

	srv, err := NewRESTServer(RESTConfig{ListenAddrs: []string{"127.0.0.1:0"}, Authentication: testAuthentication(writerToken, nil, nil)}, engine, sessions, func() []byte { return openAPI })
	require.NoError(t, err)
	return srv
}

// doWriter sends a request with no body to a testWriterServer as the
// authenticated caller.
func doWriter(t *testing.T, srv *RESTServer, method, path string) doResult {
	t.Helper()
	return doWithHeader(t, srv, method, path, "", map[string]string{"Authorization": "Bearer " + writerToken})
}

// doResult holds the result of an HTTP request.
type doResult struct {
	Status int
	Header http.Header
	Body   string
}

// do sends an HTTP request to the test server and returns status, headers, and body.
func do(t *testing.T, srv *RESTServer, method, path, body string) doResult {
	t.Helper()
	var bodyReader io.Reader
	if body != "" {
		bodyReader = strings.NewReader(body)
	}
	req := httptest.NewRequestWithContext(t.Context(), method, path, bodyReader)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	srv.srv.Handler.ServeHTTP(w, req)
	resp := w.Result()
	data, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	require.NoError(t, err)
	return doResult{Status: resp.StatusCode, Header: resp.Header, Body: string(data)}
}

// doWithHeader sends an HTTP request with custom headers.
func doWithHeader(t *testing.T, srv *RESTServer, method, path, body string, headers map[string]string) doResult { //nolint:unparam // method is parameterized even if tests use POST today
	t.Helper()
	var bodyReader io.Reader
	if body != "" {
		bodyReader = strings.NewReader(body)
	}
	req := httptest.NewRequestWithContext(t.Context(), method, path, bodyReader)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	srv.srv.Handler.ServeHTTP(w, req)
	resp := w.Result()
	data, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	require.NoError(t, err)
	return doResult{Status: resp.StatusCode, Header: resp.Header, Body: string(data)}
}

// fakeEditor implements api.ConfigEditor for testing.
type fakeEditor struct {
	values           map[string]string
	committedContent string
}

func (e *fakeEditor) SetValue(path []string, key, value string) error {
	e.values[strings.Join(path, ".")+"."+key] = value
	return nil
}

func (e *fakeEditor) DeleteByPath(fullPath []string) error {
	delete(e.values, strings.Join(fullPath, "."))
	return nil
}

func (e *fakeEditor) Diff() string {
	if len(e.values) == 0 {
		return ""
	}
	var b strings.Builder
	for k, v := range e.values {
		b.WriteString("+" + k + " = " + v + "\n")
	}
	return b.String()
}
func (e *fakeEditor) EnableDeltaTracking() {}
func (e *fakeEditor) CommitDelta(_ sourceaccess.CommitOrigin, validate func(previous, candidate string) error) ([]string, error) {
	if validate != nil {
		if err := validate(e.OriginalContent(), e.WorkingContent()); err != nil {
			return nil, err
		}
	}
	e.committedContent = e.WorkingContent()
	return nil, nil
}
func (e *fakeEditor) VerifyDelta(_ sourceaccess.CommitOrigin, validate func(previous, candidate string) error) (previous, candidate string, err error) {
	if validate != nil {
		if err := validate(e.OriginalContent(), e.WorkingContent()); err != nil {
			return "", "", err
		}
	}
	return e.OriginalContent(), e.WorkingContent(), nil
}

func (e *fakeEditor) StageDeltaCandidate(_ time.Time, _ sourceaccess.CommitOrigin, validate func(previous, candidate string) error) (string, string, []string, error) {
	if validate != nil {
		if err := validate(e.OriginalContent(), e.WorkingContent()); err != nil {
			return "", "", nil, err
		}
	}
	return e.WorkingContent(), "test-version", nil, nil
}
func (e *fakeEditor) ClearCandidate() error { return nil }
func (e *fakeEditor) MarkCommittedContent(content string) error {
	e.committedContent = content
	return nil
}
func (e *fakeEditor) Discard() error          { e.values = make(map[string]string); return nil }
func (e *fakeEditor) OriginalContent() string { return "# original\n" }
func (e *fakeEditor) LockoutConfigMaps() (map[string]any, map[string]any, error) {
	return nil, nil, nil
}
func (e *fakeEditor) WorkingContent() string {
	if len(e.values) == 0 {
		return "# config\n"
	}
	keys := make([]string, 0, len(e.values))
	for key := range e.values {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	var b strings.Builder
	b.WriteString("# config\n")
	for _, key := range keys {
		b.WriteString(key)
		b.WriteString(" = ")
		b.WriteString(e.values[key])
		b.WriteByte('\n')
	}
	return b.String()
}

type denyAllAuthorizer struct {
	username string
	command  string
	readOnly bool
}

func (a *denyAllAuthorizer) Authorize(username, _, command string, isReadOnly bool) bool {
	a.username = username
	a.command = command
	a.readOnly = isReadOnly
	return false
}

// VALIDATES: AC-1 -- GET /api/v1/commands returns command list.
// PREVENTS: missing commands in REST response.
func TestRESTListCommands(t *testing.T) {
	srv := testServer(t)
	r := do(t, srv, "GET", "/api/v1/commands", "")
	assert.Equal(t, http.StatusOK, r.Status)

	var cmds []api.CommandMeta
	require.NoError(t, json.Unmarshal([]byte(r.Body), &cmds))
	assert.Len(t, cmds, 5)
}

// VALIDATES: AC-2 -- POST /api/v1/execute returns command output.
// PREVENTS: execute endpoint broken.
func TestRESTExecute(t *testing.T) {
	srv := testServer(t)
	r := do(t, srv, "POST", "/api/v1/execute", `{"command":"show bgp peer"}`)
	assert.Equal(t, http.StatusOK, r.Status)

	// the envelope's Data is now the marker interface ResponseData
	// (marshal-only); json.Unmarshal cannot target it, so decode only the
	// scalar status field the assertion checks.
	var result struct {
		Status string `json:"status"`
		Error  string `json:"error"`
	}
	require.NoError(t, json.Unmarshal([]byte(r.Body), &result))
	assert.Equal(t, "done", result.Status)
}

// VALIDATES: accepted lifecycle actions run only after the REST payload is
// written and flushed.
// PREVENTS: HTTP teardown racing the success response out of the daemon.
func TestRESTExecuteCompletesTransportAfterResponseWrite(t *testing.T) {
	var (
		recorder  *httptest.ResponseRecorder
		completed bool
	)
	engine := api.NewAPIEngine(
		func(context.Context, api.CallerIdentity, string) (*plugin.Response, error) {
			resp := plugin.NewResponse(api.StatusDone, plugin.RawJSON(`{"accepted":true}`))
			resp.OnTransportComplete(func() {
				assert.True(t, recorder.Flushed, "completion must follow the HTTP flush")
				assert.Contains(t, recorder.Body.String(), `"status":"done"`)
				completed = true
			})
			return resp, nil
		},
		func() ([]api.CommandMeta, error) {
			return []api.CommandMeta{{Name: "request shutdown"}}, nil
		},
		func(_, _ string) bool { return true },
		nil,
	)
	srv := &RESTServer{engine: engine}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/execute", strings.NewReader(`{"command":"request shutdown"}`))
	req.Header.Set("Content-Type", "application/json")
	ctx := context.WithValue(req.Context(), callerKey, api.CallerIdentity{
		Username: aaa.ReservedSharedAPIUsername,
	})
	req = req.WithContext(ctx)
	recorder = httptest.NewRecorder()

	srv.handleExecute(recorder, req)

	require.Equal(t, http.StatusOK, recorder.Code)
	assert.True(t, completed)
}

// VALIDATES: request context and HTTP remote address reach the API executor.
// PREVENTS: execute requests losing cancellation or accounting metadata at the REST boundary.
func TestExecutePropagatesRequestContextAndRemoteAddr(t *testing.T) {
	type ctxKey struct{}

	var (
		gotCtx  context.Context
		gotAuth api.CallerIdentity
	)

	engine := api.NewAPIEngine(
		func(ctx context.Context, auth api.CallerIdentity, command string) (*plugin.Response, error) {
			gotCtx = ctx
			gotAuth = auth
			return plugin.NewResponse(api.StatusDone, plugin.Map{"result": "ok", "message": command}), nil
		},
		func() ([]api.CommandMeta, error) {
			return []api.CommandMeta{{Name: "show bgp peer", ReadOnly: true}}, nil
		},
		func(_, _ string) bool { return true },
		nil,
	)

	openAPI, err := api.OpenAPISchema(listCommandsForTest(t, engine))
	require.NoError(t, err)

	srv, err := NewRESTServer(RESTConfig{ListenAddrs: []string{"127.0.0.1:0"}, Authentication: testAuthentication(writerToken, nil, nil)}, engine, nil, func() []byte { return openAPI })
	require.NoError(t, err)
	logIn(srv)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/execute", strings.NewReader(`{"command":"show bgp peer"}`))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = "198.51.100.10:4444"
	req = req.WithContext(context.WithValue(req.Context(), ctxKey{}, "trace-id"))

	rec := httptest.NewRecorder()
	srv.srv.Handler.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	require.NotNil(t, gotCtx)
	assert.Equal(t, "trace-id", gotCtx.Value(ctxKey{}))
	assert.Equal(t, aaa.ReservedSharedAPIUsername, gotAuth.Username)
	assert.Equal(t, "198.51.100.10:4444", gotAuth.RemoteAddr)
}

// VALIDATES: AC-3 -- POST /api/v1/execute without auth returns 401.
// PREVENTS: unauthenticated access.
func TestRESTExecuteUnauthorized(t *testing.T) {
	engine := testEngine()
	openAPI, _ := api.OpenAPISchema(nil)
	srv, err := NewRESTServer(RESTConfig{ListenAddrs: []string{"127.0.0.1:0"}, Authentication: testAuthentication("secret", nil, nil)}, engine, nil, func() []byte { return openAPI })
	require.NoError(t, err)

	// No Authorization header.
	r := do(t, srv, "POST", "/api/v1/execute", `{"command":"show bgp peer"}`)
	assert.Equal(t, http.StatusUnauthorized, r.Status)

	// Wrong token.
	r = doWithHeader(t, srv, "POST", "/api/v1/execute", `{"command":"show bgp peer"}`, map[string]string{
		"Authorization": "Bearer wrong",
		"Content-Type":  "application/json",
	})
	assert.Equal(t, http.StatusUnauthorized, r.Status)

	// Correct token.
	r = doWithHeader(t, srv, "POST", "/api/v1/execute", `{"command":"show bgp peer"}`, map[string]string{
		"Authorization": "Bearer secret",
		"Content-Type":  "application/json",
	})
	assert.Equal(t, http.StatusOK, r.Status)
}

// VALIDATES: AC-16 -- REST failed authentication emits an audit record with source IP and attempted user.
// PREVENTS: REST auth failures being visible only as HTTP 401 responses.
func TestRESTAuthFailureAuditRecord(t *testing.T) {
	engine := testEngine()
	openAPI, _ := api.OpenAPISchema(nil)
	recorder, err := audit.NewMemory(100)
	require.NoError(t, err)
	srv, err := NewRESTServer(RESTConfig{
		ListenAddrs: []string{"127.0.0.1:0"},
		Authentication: testAuthentication("", func(header string) (string, bool) {
			return "", false
		}, nil),
		AuditRecorder: recorder,
	}, engine, nil, func() []byte { return openAPI })
	require.NoError(t, err)
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/execute", strings.NewReader(`{"command":"show bgp peer"}`))
	req.Header.Set("Authorization", "Bearer alice:wrong")
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = "192.0.2.10:4444"
	rec := httptest.NewRecorder()

	srv.srv.Handler.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	entries := recorder.Query(audit.Filter{Action: audit.ActionAuthFail})
	require.Len(t, entries, 1)
	assert.Equal(t, "alice", entries[0].Actor)
	assert.Equal(t, "192.0.2.10:4444", entries[0].RemoteAddr)
	assert.Equal(t, audit.REST, entries[0].Surface)
	assert.Equal(t, audit.OutcomeDenied, entries[0].Outcome)
}

// VALIDATES: a loopback request that sends no credential is answered 401 on
// every kind of route: a read, a write, the command list, the schema, the
// running configuration and a config session. None reaches the engine.
// PREVENTS: REST serving a caller who did not log in, reads included.
func TestRESTRefusesRequestWithoutCredential(t *testing.T) {
	srv := testWriterServer(t)
	srv.engine = api.NewAPIEngine(func(_ context.Context, _ api.CallerIdentity, command string) (*plugin.Response, error) {
		t.Errorf("a request with no credential ran %q", command)
		return plugin.NewResponse(api.StatusDone, nil), nil
	}, func() ([]api.CommandMeta, error) {
		return []api.CommandMeta{{Name: "show bgp peer", ReadOnly: true}, {Name: "request reload"}}, nil
	}, func(_, _ string) bool { return true }, nil)

	for _, req := range []struct{ method, path, body string }{
		{http.MethodPost, "/api/v1/execute", `{"command":"show bgp peer"}`},
		{http.MethodPost, "/api/v1/execute", `{"command":"request reload"}`},
		{http.MethodGet, "/api/v1/commands", ""},
		{http.MethodGet, "/api/v1/peers", ""},
		{http.MethodGet, "/api/v1/config/running", ""},
		{http.MethodGet, "/api/v1/openapi.json", ""},
		{http.MethodPost, "/api/v1/config/sessions", ""},
	} {
		t.Run(req.method+" "+req.path+" "+req.body, func(t *testing.T) {
			assert.Equal(t, http.StatusUnauthorized, do(t, srv, req.method, req.path, req.body).Status)
		})
	}
}

// VALIDATES: NewRESTServer builds nothing when there is no credential to check,
// whether no provider is wired or the published generation has no
// authenticator, and the refusal names the ways to add one.
// PREVENTS: a REST listener opening over a daemon with no token and no user.
func TestNewRESTServerRefusesWithoutCredential(t *testing.T) {
	for name, provider := range map[string]api.AuthenticationProvider{
		"no provider":      nil,
		"no authenticator": func() api.Authentication { return api.Authentication{} },
	} {
		t.Run(name, func(t *testing.T) {
			srv, err := NewRESTServer(RESTConfig{ListenAddrs: []string{"127.0.0.1:0"}, Authentication: provider}, testEngine(), nil, nil)
			require.Error(t, err)
			assert.Nil(t, srv)
			assert.Contains(t, err.Error(), "REST API has no credential to check")
			assert.Contains(t, err.Error(), api.CredentialFix)
		})
	}
}

// VALIDATES: AC-7, shared-token reads and writes
// cross a strict AAA store, while a request that sends no token or a wrong one
// is refused before the authorizer and before dispatch, reads included.
// PREVENTS: REST publishing the printable unassigned username "api", which a
// strict Store correctly denies after any authorization profile is configured.
func TestRESTSharedIdentitySurvivesStrictAuthorization(t *testing.T) {
	store := authz.NewStore()
	store.AddProfile(authz.Profile{
		Name: "unrelated",
		Run:  authz.Section{Default: authz.Deny},
		Edit: authz.Section{Default: authz.Deny},
	})
	commands := func() ([]api.CommandMeta, error) {
		return []api.CommandMeta{
			{Name: "show version", ReadOnly: true},
			{Name: "request reload", ReadOnly: false},
		}, nil
	}
	var callers []api.CallerIdentity
	var authorizationCalls []string
	engine := api.NewAPIEngine(
		func(_ context.Context, caller api.CallerIdentity, command string) (*plugin.Response, error) {
			callers = append(callers, caller)
			return plugin.NewResponse(api.StatusDone, plugin.Map{"result": "ok", "message": command}), nil
		},
		commands,
		func(username, command string) bool {
			authorizationCalls = append(authorizationCalls, command)
			return store.Authorize(username, command, strings.HasPrefix(command, "show ")) == authz.Allow
		},
		nil,
	)
	newServer := func(t *testing.T, token string) *RESTServer {
		t.Helper()
		srv, err := NewRESTServer(RESTConfig{
			ListenAddrs:    []string{"127.0.0.1:0"},
			Authentication: testAuthentication(token, nil, nil),
		}, engine, nil, nil)
		require.NoError(t, err)
		return srv
	}

	token := newServer(t, "shared-secret")
	headers := map[string]string{
		"Authorization": "Bearer shared-secret",
		"Content-Type":  "application/json",
	}
	read := doWithHeader(t, token, http.MethodPost, "/api/v1/execute", `{"command":"show version"}`, headers)
	assert.Equal(t, http.StatusOK, read.Status,
		"the reserved shared identity must let a token read cross strict AAA")
	require.Len(t, callers, 1)
	assert.Equal(t, aaa.ReservedSharedAPIUsername, callers[0].Username)
	assert.Equal(t, []string{"show version"}, authorizationCalls)

	for _, command := range []string{"show version", "request reload"} {
		refused := do(t, token, http.MethodPost, "/api/v1/execute", `{"command":"`+command+`"}`)
		assert.Equal(t, http.StatusUnauthorized, refused.Status, "%q with no token", command)
		refused = doWithHeader(t, token, http.MethodPost, "/api/v1/execute", `{"command":"`+command+`"}`,
			map[string]string{"Authorization": "Bearer wrong"})
		assert.Equal(t, http.StatusUnauthorized, refused.Status, "%q with a wrong token", command)
	}
	assert.Len(t, authorizationCalls, 1, "a request with no token or a wrong one must be refused before the authorizer")
	assert.Len(t, callers, 1, "a request with no token or a wrong one must be refused before dispatch")

	write := doWithHeader(t, token, http.MethodPost, "/api/v1/execute",
		`{"command":"request reload"}`, headers)
	assert.Equal(t, http.StatusOK, write.Status,
		"a validated token caller must retain write authority through strict AAA")
	require.Len(t, callers, 2)
	assert.Equal(t, aaa.ReservedSharedAPIUsername, callers[1].Username)
	assert.False(t, callers[1].ReadOnly)
	assert.Equal(t, []string{"show version", "request reload"}, authorizationCalls)
	wrong := doWithHeader(t, token, http.MethodPost, "/api/v1/execute",
		`{"command":"request reload"}`, map[string]string{"Authorization": "Bearer wrong"})
	assert.Equal(t, http.StatusUnauthorized, wrong.Status)
}

// VALIDATES: AC-4 -- GET /api/v1/peers returns peer summary.
// PREVENTS: convenience route broken.
func TestRESTPeersConvenience(t *testing.T) {
	srv := testServer(t)
	r := do(t, srv, "GET", "/api/v1/peers", "")
	assert.Equal(t, http.StatusOK, r.Status)

	// the envelope's Data is now the marker interface ResponseData
	// (marshal-only); json.Unmarshal cannot target it, so decode only the
	// scalar status field the assertion checks.
	var result struct {
		Status string `json:"status"`
		Error  string `json:"error"`
	}
	require.NoError(t, json.Unmarshal([]byte(r.Body), &result))
	assert.Equal(t, "done", result.Status)

	peerResp := do(t, srv, "GET", "/api/v1/peers/edge1", "")
	assert.Equal(t, http.StatusOK, peerResp.Status)
	var peerResult struct {
		Status string `json:"status"`
		Data   struct {
			Message string `json:"message"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal([]byte(peerResp.Body), &peerResult))
	assert.Equal(t, "done", peerResult.Status)
	assert.Equal(t, "show bgp peer | limit name edge1", peerResult.Data.Message)
}

// VALIDATES: GET /api/v1/peers/{name} routes configured peer names through
// `| limit name` and IPv4/IPv6 peer addresses through `| limit ip`.
// PREVENTS: looking up a peer by remote IP address over REST dispatching
// `| limit name <ip>` and missing rows whose "name" is not the IP string.
func TestRESTPeerByAddressRoutesToLimitIP(t *testing.T) {
	srv := testServer(t)

	cases := []struct {
		name string
		path string
		want string
	}{
		{
			name: "configured name",
			path: "/api/v1/peers/edge1",
			want: "show bgp peer | limit name edge1",
		},
		{
			name: "ipv4 address",
			path: "/api/v1/peers/192.0.2.1",
			want: "show bgp peer | limit ip 192.0.2.1",
		},
		{
			name: "ipv6 address",
			path: "/api/v1/peers/2001:db8::1",
			want: "show bgp peer | limit ip 2001:db8::1",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp := do(t, srv, http.MethodGet, tc.path, "")
			assert.Equal(t, http.StatusOK, resp.Status)

			var peerResult struct {
				Status string `json:"status"`
				Data   struct {
					Message string `json:"message"`
				} `json:"data"`
			}
			require.NoError(t, json.Unmarshal([]byte(resp.Body), &peerResult))
			assert.Equal(t, "done", peerResult.Status)
			assert.Equal(t, tc.want, peerResult.Data.Message)
		})
	}
}

// VALIDATES: AC-5 -- Config session create + set + commit.
// PREVENTS: config lifecycle broken over REST.
func TestRESTConfigSession(t *testing.T) {
	engine := testEngine()
	openAPI, err := api.OpenAPISchema(listCommandsForTest(t, engine))
	require.NoError(t, err)
	var editor *fakeEditor
	sessions := api.NewConfigSessionManager(func() (api.ConfigEditor, error) {
		editor = &fakeEditor{values: make(map[string]string)}
		return editor, nil
	})
	srv, err := NewRESTServer(RESTConfig{ListenAddrs: []string{"127.0.0.1:0"}, Authentication: testAuthentication("secret", nil, nil)}, engine, sessions, func() []byte { return openAPI })
	require.NoError(t, err)
	headers := map[string]string{"Authorization": "Bearer secret", "Content-Type": "application/json"}

	// Create session.
	r := doWithHeader(t, srv, "POST", "/api/v1/config/sessions", "", headers)
	assert.Equal(t, http.StatusCreated, r.Status)
	var created map[string]string
	require.NoError(t, json.Unmarshal([]byte(r.Body), &created))
	id := created["session-id"]
	assert.NotEmpty(t, id)

	// Set value.
	r = doWithHeader(t, srv, "PUT", "/api/v1/config/sessions/"+id,
		`{"path":["bgp","router-id"],"value":"10.0.0.1"}`, headers)
	assert.Equal(t, http.StatusOK, r.Status)

	// Diff.
	r = doWithHeader(t, srv, "GET", "/api/v1/config/sessions/"+id+"/diff", "", headers)
	assert.Equal(t, http.StatusOK, r.Status)
	assert.Contains(t, r.Body, "diff")

	// Commit.
	r = doWithHeader(t, srv, "POST", "/api/v1/config/sessions/"+id+"/commit", "", headers)
	assert.Equal(t, http.StatusOK, r.Status)
	assert.Contains(t, r.Body, "committed")
	require.NotNil(t, editor)
	assert.Contains(t, editor.committedContent, "bgp.router-id = 10.0.0.1")
}

// VALIDATES: config session writes consult profile RBAC for authenticated users.
// PREVENTS: read-only config users mutating config through REST sessions.
func TestRESTConfigSessionAuthorizerDeny(t *testing.T) {
	engine := testEngine()
	openAPI, err := api.OpenAPISchema(listCommandsForTest(t, engine))
	require.NoError(t, err)
	sessions := api.NewConfigSessionManager(func() (api.ConfigEditor, error) {
		return &fakeEditor{values: make(map[string]string)}, nil
	})
	authorizer := &denyAllAuthorizer{}
	srv, err := NewRESTServer(RESTConfig{
		ListenAddrs: []string{"127.0.0.1:0"},
		Authentication: testAuthentication("", func(header string) (string, bool) {
			return "alice", header == "Bearer alice-token"
		}, authorizer),
	}, engine, sessions, func() []byte { return openAPI })
	require.NoError(t, err)

	r := doWithHeader(t, srv, "POST", "/api/v1/config/sessions", "", map[string]string{
		"Authorization": "Bearer alice-token",
	})
	assert.Equal(t, http.StatusForbidden, r.Status)
	assert.Equal(t, "alice", authorizer.username)
	assert.Equal(t, "config edit", authorizer.command)
	assert.False(t, authorizer.readOnly)
}

// VALIDATES: AC-9 -- Config commit via REST emits an audit record with actor, surface, action, and summary.
// PREVENTS: REST config session commits bypassing the unified audit trail.
func TestRESTConfigCommitAuditRecord(t *testing.T) {
	engine := testEngine()
	openAPI, err := api.OpenAPISchema(listCommandsForTest(t, engine))
	require.NoError(t, err)
	sessions := api.NewConfigSessionManager(func() (api.ConfigEditor, error) {
		return &fakeEditor{values: make(map[string]string)}, nil
	})
	recorder, err := audit.NewMemory(100)
	require.NoError(t, err)
	srv, err := NewRESTServer(RESTConfig{ListenAddrs: []string{"127.0.0.1:0"}, Authentication: testAuthentication("secret", nil, nil), AuditRecorder: recorder}, engine, sessions, func() []byte { return openAPI })
	require.NoError(t, err)
	headers := map[string]string{"Authorization": "Bearer secret", "Content-Type": "application/json"}

	created := doWithHeader(t, srv, "POST", "/api/v1/config/sessions", "", headers)
	require.Equal(t, http.StatusCreated, created.Status)
	var createdBody map[string]string
	require.NoError(t, json.Unmarshal([]byte(created.Body), &createdBody))
	id := createdBody["session-id"]

	set := doWithHeader(t, srv, "PUT", "/api/v1/config/sessions/"+id, `{"path":["bgp","router-id"],"value":"10.0.0.1"}`, headers)
	require.Equal(t, http.StatusOK, set.Status)
	commit := doWithHeader(t, srv, "POST", "/api/v1/config/sessions/"+id+"/commit", "", headers)
	require.Equal(t, http.StatusOK, commit.Status)

	entries := recorder.Query(audit.Filter{Action: audit.ActionConfigCommit})
	require.Len(t, entries, 1)
	assert.Equal(t, aaa.ReservedSharedAPIUsername, entries[0].Actor)
	assert.Equal(t, audit.REST, entries[0].Surface)
	assert.Equal(t, audit.OutcomeSuccess, entries[0].Outcome)
	assert.Contains(t, entries[0].Detail, "bgp.router-id")
}

// VALIDATES: AC-10 -- Config discard via REST emits an audit record with actor, surface, action, and summary.
// PREVENTS: REST config discards losing audit attribution.
func TestRESTConfigDiscardAuditRecord(t *testing.T) {
	engine := testEngine()
	openAPI, err := api.OpenAPISchema(listCommandsForTest(t, engine))
	require.NoError(t, err)
	sessions := api.NewConfigSessionManager(func() (api.ConfigEditor, error) {
		return &fakeEditor{values: make(map[string]string)}, nil
	})
	recorder, err := audit.NewMemory(100)
	require.NoError(t, err)
	srv, err := NewRESTServer(RESTConfig{ListenAddrs: []string{"127.0.0.1:0"}, Authentication: testAuthentication("secret", nil, nil), AuditRecorder: recorder}, engine, sessions, func() []byte { return openAPI })
	require.NoError(t, err)
	headers := map[string]string{"Authorization": "Bearer secret", "Content-Type": "application/json"}

	created := doWithHeader(t, srv, "POST", "/api/v1/config/sessions", "", headers)
	require.Equal(t, http.StatusCreated, created.Status)
	var createdBody map[string]string
	require.NoError(t, json.Unmarshal([]byte(created.Body), &createdBody))
	id := createdBody["session-id"]

	set := doWithHeader(t, srv, "PUT", "/api/v1/config/sessions/"+id, `{"path":["bgp","router-id"],"value":"10.0.0.1"}`, headers)
	require.Equal(t, http.StatusOK, set.Status)
	discard := doWithHeader(t, srv, "DELETE", "/api/v1/config/sessions/"+id, "", headers)
	require.Equal(t, http.StatusOK, discard.Status)

	entries := recorder.Query(audit.Filter{Action: audit.ActionConfigDiscard})
	require.Len(t, entries, 1)
	assert.Equal(t, aaa.ReservedSharedAPIUsername, entries[0].Actor)
	assert.Equal(t, audit.REST, entries[0].Surface)
	assert.Equal(t, audit.OutcomeSuccess, entries[0].Outcome)
	assert.Contains(t, entries[0].Detail, "bgp.router-id")
}

// VALIDATES: AC-6 -- GET /api/v1/openapi.json returns valid spec.
// PREVENTS: OpenAPI endpoint broken.
func TestRESTOpenAPISchema(t *testing.T) {
	srv := testServer(t)
	r := do(t, srv, "GET", "/api/v1/openapi.json", "")
	assert.Equal(t, http.StatusOK, r.Status)
	assert.Equal(t, "application/json", r.Header.Get("Content-Type"))

	var spec map[string]any
	require.NoError(t, json.Unmarshal([]byte(r.Body), &spec))
	assert.Equal(t, "3.1.0", spec["openapi"])
}

// VALIDATES: every operation the served OpenAPI document publishes is a route
// registerRoutes serves, for the method it is published under.
// PREVENTS: a published route a client follows and gets the mux's 404 or 405
// for, as the per-command /api/v1/execute/<command path> operations did.
// Method: read the document the server serves, then send each published
// method and path (a template segment filled with "x") and refuse only the
// mux's own answers for an unregistered route: a 405, or a 404 whose body is
// the mux's plain-text page. A handler's own refusal (400, 401, 404 JSON)
// proves the route is served.
func TestRESTEveryPublishedPathIsServed(t *testing.T) {
	srv := testServer(t)
	r := do(t, srv, "GET", "/api/v1/openapi.json", "")
	require.Equal(t, http.StatusOK, r.Status)

	var spec struct {
		Paths map[string]map[string]any `json:"paths"`
	}
	require.NoError(t, json.Unmarshal([]byte(r.Body), &spec))
	require.NotEmpty(t, spec.Paths)

	const muxNotFound = "404 page not found\n"
	for path, operations := range spec.Paths {
		segments := strings.Split(path, "/")
		for i, segment := range segments {
			if strings.HasPrefix(segment, "{") {
				segments[i] = "x"
			}
		}
		target := strings.Join(segments, "/")
		for method := range operations {
			answer := do(t, srv, strings.ToUpper(method), target, "")
			assert.NotEqual(t, http.StatusMethodNotAllowed, answer.Status,
				"%s %s is published but no handler serves that method", method, path)
			if answer.Status == http.StatusNotFound {
				assert.NotEqual(t, muxNotFound, answer.Body,
					"%s %s is published but no handler serves it", method, path)
			}
		}
	}
}

// VALIDATES: AC-7 -- GET /api/v1/docs returns HTML page referencing vendored assets.
// PREVENTS: docs endpoint broken or still using external CDN.
func TestRESTDocs(t *testing.T) {
	srv := testServer(t)
	r := do(t, srv, "GET", "/api/v1/docs", "")
	assert.Equal(t, http.StatusOK, r.Status)
	assert.Contains(t, r.Header.Get("Content-Type"), "text/html")
	assert.Contains(t, r.Body, "swagger-ui")
	// Verify no CDN references remain.
	assert.NotContains(t, r.Body, "unpkg.com")
	assert.Contains(t, r.Body, "/api/v1/docs/swagger-ui.css")
	assert.Contains(t, r.Body, "/api/v1/docs/swagger-ui-bundle.js")
}

// VALIDATES: vendored Swagger CSS served locally.
// PREVENTS: docs page broken when CDN unreachable.
func TestRESTSwaggerCSS(t *testing.T) {
	srv := testServer(t)
	r := do(t, srv, "GET", "/api/v1/docs/swagger-ui.css", "")
	assert.Equal(t, http.StatusOK, r.Status)
	assert.Contains(t, r.Header.Get("Content-Type"), "text/css")
	assert.NotEmpty(t, r.Body)
}

// VALIDATES: vendored Swagger JS served locally.
// PREVENTS: docs page broken when CDN unreachable.
func TestRESTSwaggerJS(t *testing.T) {
	srv := testServer(t)
	r := do(t, srv, "GET", "/api/v1/docs/swagger-ui-bundle.js", "")
	assert.Equal(t, http.StatusOK, r.Status)
	assert.Contains(t, r.Header.Get("Content-Type"), "javascript")
	assert.NotEmpty(t, r.Body)
}

// TestRESTDocsRequireAuthWhenConfigured verifies documentation endpoints follow
// the same auth policy as command and config APIs.
//
// VALIDATES: OpenAPI and Swagger UI are not public when REST auth is configured.
// PREVENTS: Authenticated API surface being enumerated without credentials.
func TestRESTDocsRequireAuthWhenConfigured(t *testing.T) {
	engine := testEngine()
	openAPI, _ := api.OpenAPISchema(nil)
	srv, err := NewRESTServer(RESTConfig{ListenAddrs: []string{"127.0.0.1:0"}, Authentication: testAuthentication("secret", nil, nil)}, engine, nil, func() []byte { return openAPI })
	require.NoError(t, err)

	paths := []string{
		"/api/v1/openapi.json",
		"/api/v1/docs",
		"/api/v1/docs/swagger-ui.css",
		"/api/v1/docs/swagger-ui-bundle.js",
	}
	for _, path := range paths {
		t.Run(path, func(t *testing.T) {
			unauthorized := do(t, srv, "GET", path, "")
			assert.Equal(t, http.StatusUnauthorized, unauthorized.Status)

			authorized := doWithHeader(t, srv, "GET", path, "", map[string]string{"Authorization": "Bearer secret"})
			assert.Equal(t, http.StatusOK, authorized.Status)
		})
	}
}

// TestDocsServeTheSwaggerLicenceFiles asks whether the documentation page
// carries swagger-ui's licence, its notice and the companion file the bundle's
// first line points at, behind the page's own authentication (spec
// thanks-third-party-credits AC-15, AC-20). Method: with REST auth configured,
// request each file without credentials and require a refusal, then with the
// bearer token and require 200 and the bytes of the file the assets directory
// holds.
func TestDocsServeTheSwaggerLicenceFiles(t *testing.T) {
	engine := testEngine()
	openAPI, _ := api.OpenAPISchema(nil)
	srv, err := NewRESTServer(RESTConfig{ListenAddrs: []string{"127.0.0.1:0"}, Authentication: testAuthentication("secret", nil, nil)}, engine, nil, func() []byte { return openAPI })
	require.NoError(t, err)

	for _, name := range []string{"swagger-ui.LICENSE", "swagger-ui.NOTICE", "swagger-ui-bundle.js.LICENSE.txt"} {
		t.Run(name, func(t *testing.T) {
			want, err := os.ReadFile(filepath.Join("assets", name))
			require.NoError(t, err)
			require.NotEmpty(t, want)
			route := "/api/v1/docs/" + name

			unauthorized := do(t, srv, "GET", route, "")
			assert.Equal(t, http.StatusUnauthorized, unauthorized.Status)
			assert.NotContains(t, unauthorized.Body, string(want))

			authorized := doWithHeader(t, srv, "GET", route, "", map[string]string{"Authorization": "Bearer secret"})
			assert.Equal(t, http.StatusOK, authorized.Status)
			assert.Contains(t, authorized.Header.Get("Content-Type"), "text/plain")
			assert.Equal(t, string(want), authorized.Body)
		})
	}
}

// VALIDATES: AC-8 -- SSE stream delivers events.
// PREVENTS: streaming broken.
func TestRESTStreamSSE(t *testing.T) {
	srv := testServer(t)
	r := do(t, srv, "GET", "/api/v1/execute/stream?command=bgp+monitor", "")
	assert.Equal(t, http.StatusOK, r.Status)
	assert.Equal(t, "text/event-stream", r.Header.Get("Content-Type"))
	assert.Contains(t, r.Body, "data: {\"event\":\"update\"}")
	assert.Contains(t, r.Body, "data: {\"event\":\"withdraw\"}")
}

// VALIDATES: AC-9 -- CORS preflight returns headers.
// PREVENTS: CORS broken for browser clients.
func TestRESTCORS(t *testing.T) {
	engine := testEngine()
	openAPI, _ := api.OpenAPISchema(nil)
	srv, err := NewRESTServer(RESTConfig{
		ListenAddrs:    []string{"127.0.0.1:0"},
		CORSOrigin:     "https://dashboard.example.com",
		Authentication: testAuthentication(writerToken, nil, nil),
	}, engine, nil, func() []byte { return openAPI })
	require.NoError(t, err)

	r := do(t, srv, "OPTIONS", "/api/v1/execute", "")
	assert.Equal(t, http.StatusNoContent, r.Status)
	assert.Equal(t, "https://dashboard.example.com", r.Header.Get("Access-Control-Allow-Origin"))
	assert.Contains(t, r.Header.Get("Access-Control-Allow-Methods"), "POST")
}

// VALIDATES: AC-10 -- POST /api/v1/execute with missing command returns 400.
// PREVENTS: empty command accepted.
func TestRESTExecuteMissingCommand(t *testing.T) {
	srv := testServer(t)
	r := do(t, srv, "POST", "/api/v1/execute", `{"command":""}`)
	assert.Equal(t, http.StatusBadRequest, r.Status)
}

// VALIDATES: POST /api/v1/execute with invalid JSON returns 400.
// PREVENTS: malformed request accepted.
func TestRESTExecuteInvalidJSON(t *testing.T) {
	srv := testServer(t)
	r := do(t, srv, "POST", "/api/v1/execute", `not json`)
	assert.Equal(t, http.StatusBadRequest, r.Status)
}

// VALIDATES: GET /api/v1/commands/{path} returns command metadata.
// PREVENTS: describe endpoint broken.
func TestRESTDescribeCommand(t *testing.T) {
	srv := testServer(t)
	r := do(t, srv, "GET", "/api/v1/commands/show/rib", "")
	assert.Equal(t, http.StatusOK, r.Status)

	var cmd api.CommandMeta
	require.NoError(t, json.Unmarshal([]byte(r.Body), &cmd))
	assert.Equal(t, "show rib", cmd.Name)
	assert.Len(t, cmd.Params, 1)
}

// VALIDATES: the command list and a described command carry kebab-case keys
// (name, short-help, read-only, params, and the param's name, type,
// short-help, required), the key set the rest of the REST API uses.
// PREVENTS: Go field names (ShortHelp, ReadOnly) leaking onto the wire. The
// test decodes into maps, so a struct round-trip cannot hide a key mismatch.
func TestRESTCommandKeysAreKebabCase(t *testing.T) {
	srv := testServer(t)

	r := do(t, srv, "GET", "/api/v1/commands", "")
	require.Equal(t, http.StatusOK, r.Status)
	var list []map[string]any
	require.NoError(t, json.Unmarshal([]byte(r.Body), &list))
	require.NotEmpty(t, list)
	assert.Equal(t, "show bgp peer", list[0]["name"])
	assert.Equal(t, "Show BGP summary", list[0]["short-help"])
	assert.Equal(t, true, list[0]["read-only"])

	r = do(t, srv, "GET", "/api/v1/commands/request/reload", "")
	require.Equal(t, http.StatusOK, r.Status)
	var reload map[string]any
	require.NoError(t, json.Unmarshal([]byte(r.Body), &reload))
	assert.Equal(t, false, reload["read-only"], "read-only false MUST be sent, not omitted")

	r = do(t, srv, "GET", "/api/v1/commands/show/rib", "")
	require.Equal(t, http.StatusOK, r.Status)
	var rib map[string]any
	require.NoError(t, json.Unmarshal([]byte(r.Body), &rib))
	for _, goName := range []string{"Name", "ShortHelp", "Description", "ReadOnly", "Params"} {
		assert.NotContains(t, rib, goName)
	}
	params, ok := rib["params"].([]any)
	require.True(t, ok, "params must be a JSON array, got %T", rib["params"])
	require.Len(t, params, 1)
	param, ok := params[0].(map[string]any)
	require.True(t, ok, "param must be a JSON object, got %T", params[0])
	assert.Equal(t, "family", param["name"])
	assert.Equal(t, "string", param["type"])
	assert.Equal(t, "Address family", param["short-help"])
	assert.Equal(t, false, param["required"], "required false MUST be sent, not omitted")
}

// VALIDATES: GET /api/v1/commands/{unknown} returns 404.
// PREVENTS: unknown command returns 200.
func TestRESTDescribeCommandNotFound(t *testing.T) {
	srv := testServer(t)
	r := do(t, srv, "GET", "/api/v1/commands/nonexistent/cmd", "")
	assert.Equal(t, http.StatusNotFound, r.Status)
}

// VALIDATES: Execute with params appends key-value pairs to command.
// PREVENTS: params silently ignored.
func TestRESTExecuteWithParams(t *testing.T) {
	srv := testServer(t)
	r := do(t, srv, "POST", "/api/v1/execute", `{"command":"show rib","params":{"family":"ipv4/unicast"}}`)
	assert.Equal(t, http.StatusOK, r.Status)
	// The fake executor answers an unknown command with {"result":"ok","message":"<command>"}.
	assert.Contains(t, r.Body, "show rib family ipv4/unicast")
}

// VALIDATES: Execute rejects param keys with whitespace.
// PREVENTS: command injection via param keys.
func TestRESTExecuteParamKeyInjection(t *testing.T) {
	srv := testServer(t)
	r := do(t, srv, "POST", "/api/v1/execute", `{"command":"show bgp peer","params":{"bad key":"value"}}`)
	assert.Equal(t, http.StatusBadRequest, r.Status)
	assert.Contains(t, r.Body, "whitespace")
}

// VALIDATES: Execute rejects param values with whitespace.
// PREVENTS: command injection via param values.
func TestRESTExecuteParamValueInjection(t *testing.T) {
	srv := testServer(t)
	r := do(t, srv, "POST", "/api/v1/execute", `{"command":"show bgp peer","params":{"family":"ipv4 unicast"}}`)
	assert.Equal(t, http.StatusBadRequest, r.Status)
	assert.Contains(t, r.Body, "whitespace")
}

// VALIDATES: Peer name with whitespace in URL returns 400.
// PREVENTS: command injection via URL path.
func TestRESTPeerNameWhitespace(t *testing.T) {
	srv := testServer(t)
	r := do(t, srv, "GET", "/api/v1/peers/10.0.0.1%20teardown", "")
	assert.Equal(t, http.StatusBadRequest, r.Status)
	assert.Contains(t, r.Body, "whitespace")
}

// VALIDATES: RIB family with whitespace in URL returns 400.
// PREVENTS: command injection via family path.
func TestRESTRIBFamilyWhitespace(t *testing.T) {
	srv := testServer(t)
	r := do(t, srv, "GET", "/api/v1/rib/ipv4%20unicast", "")
	assert.Equal(t, http.StatusBadRequest, r.Status)
	assert.Contains(t, r.Body, "whitespace")
}

// TestRESTRIBRouteSendsThePipeForm checks the line each RIB convenience route
// hands the engine.
//
// Method: the test engine's executor answers an unknown command with the line
// it received as its message, so the body shows what the route sent. The RIB
// takes its selection as canonical pipe operations with every `| limit` before
// the view: `show rib | limit protocol bgp | limit family <family>` followed by
// `| sent-received` (for the family route) or `| best` (for best-path queries).
//
// VALIDATES: GET /api/v1/rib/<family> and /api/v1/rib/<family>/best send the
// canonical pipe form.
// PREVENTS: a convenience route spelling a deleted or misordered RIB read.
func TestRESTRIBRouteSendsThePipeForm(t *testing.T) {
	cases := []struct {
		url  string
		want string
	}{
		{url: "/api/v1/rib/ipv4%2Funicast", want: `"message":"show rib | limit protocol bgp | limit family ipv4/unicast | sent-received"`},
		{url: "/api/v1/rib/ipv4%2Funicast/best", want: `"message":"show rib | limit protocol bgp | limit family ipv4/unicast | best"`},
	}
	for _, c := range cases {
		t.Run(c.url, func(t *testing.T) {
			srv := testServer(t)
			r := do(t, srv, "GET", c.url, "")
			require.Equal(t, http.StatusOK, r.Status, r.Body)
			assert.Contains(t, r.Body, c.want)
		})
	}
}

// VALIDATES: AC-3 -- REST /api/v1/rib/{family} dispatches the exact canonical
// `| sent-received` line, /api/v1/rib/{family}/best dispatches the exact
// canonical `| best` line, an invalid family answers 400 without dispatching,
// and an unauthorized caller answers 403 after judging the canonical line.
// PREVENTS: drifting to the default received view on the family route, putting
// `| limit` after a view, or bypassing authorization on RIB convenience routes.
func TestRESTRIBRouteLines(t *testing.T) {
	var dispatched []string
	exec := func(_ context.Context, _ api.CallerIdentity, cmd string) (*plugin.Response, error) {
		dispatched = append(dispatched, cmd)
		return plugin.NewResponse(api.StatusDone, plugin.Map{"result": "ok"}), nil
	}
	cmds := func() ([]api.CommandMeta, error) {
		return []api.CommandMeta{
			{Name: "show rib", ShortHelp: "Show routes", ReadOnly: true},
		}, nil
	}
	engine := api.NewAPIEngine(exec, cmds, func(_, _ string) bool { return true }, nil)
	sessions := api.NewConfigSessionManager(func() (api.ConfigEditor, error) {
		return &fakeEditor{values: make(map[string]string)}, nil
	})
	srv, err := NewRESTServer(RESTConfig{ListenAddrs: []string{"127.0.0.1:0"}, Authentication: testAuthentication(writerToken, nil, nil)}, engine, sessions, func() []byte { return []byte("{}") })
	require.NoError(t, err)
	logIn(srv)

	cases := []struct {
		url  string
		want string
	}{
		{url: "/api/v1/rib/ipv4%2Funicast", want: "show rib | limit protocol bgp | limit family ipv4/unicast | sent-received"},
		{url: "/api/v1/rib/ipv4%2Funicast/best", want: "show rib | limit protocol bgp | limit family ipv4/unicast | best"},
	}
	for _, c := range cases {
		dispatched = nil
		r := do(t, srv, "GET", c.url, "")
		require.Equal(t, http.StatusOK, r.Status, r.Body)
		require.Equal(t, []string{c.want}, dispatched)
	}

	dispatched = nil
	bad := do(t, srv, "GET", "/api/v1/rib/ipv4%20unicast", "")
	assert.Equal(t, http.StatusBadRequest, bad.Status)
	assert.Empty(t, dispatched)

	var authUser, authCmd string
	deniedEngine := api.NewAPIEngine(exec, cmds, func(username, command string) bool {
		authUser = username
		authCmd = command
		return false
	}, nil)
	deniedSrv, err := NewRESTServer(RESTConfig{
		ListenAddrs: []string{"127.0.0.1:0"},
		Authentication: testAuthentication("", func(header string) (string, bool) {
			return "alice", header == "Bearer alice-token"
		}, nil),
	}, deniedEngine, sessions, func() []byte { return []byte("{}") })
	require.NoError(t, err)

	dispatched = nil
	denied := doWithHeader(t, deniedSrv, "GET", "/api/v1/rib/ipv4%2Funicast", "", map[string]string{
		"Authorization": "Bearer alice-token",
	})
	assert.Equal(t, http.StatusForbidden, denied.Status)
	assert.Equal(t, "alice", authUser)
	assert.Equal(t, "show rib | limit protocol bgp | limit family ipv4/unicast | sent-received", authCmd)
	assert.Empty(t, dispatched)
}

// TestRESTPeerRefreshSendsTheFamily checks the line the refresh route hands
// the engine.
//
// Method: the test engine's executor answers an unknown command with the line
// it received as its message, so the body shows what the route sent. The
// family is the rest of the path after /refresh/, typed with its slash raw or
// escaped.
//
// VALIDATES: POST /api/v1/peers/<name>/refresh/<family> sends
// `request peer <name> refresh family <family>`.
// PREVENTS: a refresh with no family, which the refresh command refuses
// because a ROUTE-REFRESH carries exactly one AFI/SAFI (RFC 2918 Section 3).
func TestRESTPeerRefreshSendsTheFamily(t *testing.T) {
	family.RegisterTestFamilies()
	cases := []struct {
		url  string
		want string
	}{
		{url: "/api/v1/peers/edge1/refresh/ipv4/unicast", want: `"message":"request peer edge1 refresh family ipv4/unicast"`},
		{url: "/api/v1/peers/edge1/refresh/ipv6%2Funicast", want: `"message":"request peer edge1 refresh family ipv6/unicast"`},
	}
	for _, c := range cases {
		t.Run(c.url, func(t *testing.T) {
			srv := testWriterServer(t)
			r := doWriter(t, srv, "POST", c.url)
			require.Equal(t, http.StatusOK, r.Status, r.Body)
			assert.Contains(t, r.Body, c.want)
		})
	}
}

// TestRESTPeerRefreshRefusesAnUnknownFamily checks that a family the registry
// does not hold, or none at all, is refused before any command is sent.
//
// Method: the test engine echoes every command it runs as its message, so a
// body holding no "request peer" proves nothing was dispatched.
//
// VALIDATES: an unregistered or empty family answers 400 with the problem
// naming what was typed, the families this router knows, and a fix line
// holding the route for ipv4/unicast, which is served.
// PREVENTS: a refresh request reaching the daemon with a family it cannot
// send, or a refusal that does not say how to fix it.
func TestRESTPeerRefreshRefusesAnUnknownFamily(t *testing.T) {
	family.RegisterTestFamilies()
	cases := []struct {
		url     string
		problem string
	}{
		{url: "/api/v1/peers/edge1/refresh/ipv9/bogus", problem: `\"ipv9/bogus\" is not an address family this router knows`},
		{url: "/api/v1/peers/edge1/refresh/", problem: "the refresh route names no address family"},
	}
	for _, c := range cases {
		t.Run(c.url, func(t *testing.T) {
			srv := testWriterServer(t)
			r := doWriter(t, srv, "POST", c.url)
			assert.Equal(t, http.StatusBadRequest, r.Status, r.Body)
			assert.NotContains(t, r.Body, "request peer", "a refused family must not reach the engine")

			var answer api.ExecResult
			require.NoError(t, json.Unmarshal([]byte(r.Body), &answer))
			lines := strings.Split(answer.Error, "\n")
			require.Len(t, lines, 3, "an operator error is problem, why and fix: %q", answer.Error)
			assert.Contains(t, r.Body, c.problem)
			assert.Contains(t, lines[1], "ipv4/unicast", "the why lists the registered families")
			fixRoute, hasFix := strings.CutPrefix(lines[2], "fix: POST ")
			require.True(t, hasFix, "the fix is a route: %q", lines[2])
			assert.Equal(t, "/api/v1/peers/edge1/refresh/ipv4/unicast", fixRoute,
				"the fix offers ipv4/unicast, not the first registered family in name order")
			fixed := doWriter(t, srv, "POST", fixRoute)
			assert.Equal(t, http.StatusOK, fixed.Status, "the fix route %q is served: %s", fixRoute, fixed.Body)
		})
	}
}

// TestRESTPeerRefreshRefusesAPathWithNoPeerName checks that a refresh route
// whose peer segment is empty or holds whitespace is refused before any
// command is sent.
//
// Method: an escaped slash (%2F) opens the peer segment, so the path reaches
// the handler with an empty peer name; a literal // is redirected by the HTTP
// mux and never reaches it. The test engine echoes every command it runs, so a
// body holding no "request peer" proves nothing was dispatched. The fix holds
// the {name} placeholder and is checked as text, and the peer list the why
// names is followed and must be served.
//
// VALIDATES: an empty or whitespace peer segment answers 400 with an operator
// error whose problem names what was typed, whose why names GET /api/v1/peers,
// and whose fix is the refresh route with {name} and the family asked, or
// ipv4/unicast when the family asked is not registered.
// PREVENTS: the bare "peer name required" and "peer must not contain
// whitespace" answers, which named no fix.
func TestRESTPeerRefreshRefusesAPathWithNoPeerName(t *testing.T) {
	family.RegisterTestFamilies()
	const peerList = "GET /api/v1/peers"
	cases := []struct {
		name    string
		url     string
		problem string
		fix     string
	}{
		{
			name: "empty peer", url: "/api/v1/peers/%2Frefresh/ipv6/unicast",
			problem: "the refresh route names no peer",
			fix:     "POST /api/v1/peers/{name}/refresh/ipv6/unicast",
		},
		{
			name: "peer with whitespace", url: "/api/v1/peers/edge%201/refresh/ipv6/unicast",
			problem: `"edge 1" is not a peer name: it holds whitespace`,
			fix:     "POST /api/v1/peers/{name}/refresh/ipv6/unicast",
		},
		{
			name: "peer with whitespace and an unknown family", url: "/api/v1/peers/edge%091/refresh/ipv9/bogus",
			problem: `"edge\t1" is not a peer name: it holds whitespace`,
			fix:     "POST /api/v1/peers/{name}/refresh/ipv4/unicast",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := testWriterServer(t)
			r := doWriter(t, srv, "POST", c.url)
			assert.Equal(t, http.StatusBadRequest, r.Status, r.Body)
			assert.NotContains(t, r.Body, "request peer", "a refused peer name must not reach the engine")

			problem, why, fix := operatorErrorParts(t, r.Body)
			assert.Equal(t, c.problem, problem)
			assert.Contains(t, why, peerList, "the why names the route that lists the peer names")
			assert.Equal(t, c.fix, fix)

			listed := doWriter(t, srv, "GET", strings.TrimPrefix(peerList, "GET "))
			assert.Equal(t, http.StatusOK, listed.Status, "the peer list the why names is served: %s", listed.Body)
		})
	}
}

// TestRESTPeerRefreshWithoutFamilyIsNotServed checks that the family-less
// refresh route is gone rather than kept beside the family route.
//
// VALIDATES: POST /api/v1/peers/<name>/refresh answers the REST layer's 404
// and dispatches nothing.
// PREVENTS: the old route coming back and sending a refresh with no family,
// which never worked.
func TestRESTPeerRefreshWithoutFamilyIsNotServed(t *testing.T) {
	family.RegisterTestFamilies()
	srv := testServer(t)
	r := do(t, srv, "POST", "/api/v1/peers/edge1/refresh", "")
	assert.Equal(t, http.StatusNotFound, r.Status, r.Body)
	assert.NotContains(t, r.Body, "request peer")
}

// TestRESTPeerNameIsQuotedInTheCommand checks that a peer name holding a pipe
// or a quote reaches the engine as one quoted value.
//
// Method: the test engine echoes the command line it received; the JSON body
// escapes the quotes the route wrote around the name.
//
// VALIDATES: the refresh and teardown routes write the peer name the way the
// dispatcher's tokenizer reads a value.
// PREVENTS: a name such as `edge1|count` cutting the command line at the pipe
// and running `request peer edge1` with a pipe operation after it.
func TestRESTPeerNameIsQuotedInTheCommand(t *testing.T) {
	family.RegisterTestFamilies()
	cases := []struct {
		method string
		url    string
		want   string
	}{
		{method: "POST", url: "/api/v1/peers/edge1%7Ccount/refresh/ipv4/unicast", want: `"message":"request peer \"edge1|count\" refresh family ipv4/unicast"`},
		{method: "DELETE", url: "/api/v1/peers/edge1%7Ccount", want: `"message":"request peer \"edge1|count\" teardown"`},
		{method: "DELETE", url: "/api/v1/peers/edge%221", want: `"message":"request peer \"edge\\\"1\" teardown"`},
	}
	for _, c := range cases {
		t.Run(c.method+" "+c.url, func(t *testing.T) {
			srv := testWriterServer(t)
			r := doWriter(t, srv, c.method, c.url)
			require.Equal(t, http.StatusOK, r.Status, r.Body)
			assert.Contains(t, r.Body, c.want)
		})
	}
}

// operatorErrorParts decodes the error of a REST answer and splits it into
// the three lines of an operator error: problem, why and fix.
func operatorErrorParts(t *testing.T, body string) (problem, why, fix string) {
	t.Helper()
	var answer api.ExecResult
	require.NoError(t, json.Unmarshal([]byte(body), &answer), body)
	lines := strings.Split(answer.Error, "\n")
	require.Len(t, lines, 3, "an operator error is problem, why and fix: %q", answer.Error)
	fix, hasFix := strings.CutPrefix(lines[2], "fix: ")
	require.True(t, hasFix, "the last line is the fix: %q", lines[2])
	return lines[0], lines[1], fix
}

// TestRESTNotFoundNamesTheRouteServed checks that every 404 the REST handlers
// answer under a prefix they serve says what path was not found, what the
// server serves under that prefix, and the served route closest to what was
// asked.
//
// Method: each path is one the handler behind its prefix does not serve. The
// fix is followed where it names a concrete route, and must be served; a fix
// holding a placeholder ({name}, {id}) is checked as text only.
//
// VALIDATES: the peer refresh 404s (no family, no action, another action, no
// peer), the describe-command 404 (no command under the first word, and a
// known first word), and the config session diff and commit 404s each answer
// 404 with a problem naming the method and path, a why naming the served
// route, and a fix naming it for what was asked.
// PREVENTS: the bare "not found" or "command not found: <path>" answer, which
// named neither why nor the route to use instead.
func TestRESTNotFoundNamesTheRouteServed(t *testing.T) {
	family.RegisterTestFamilies()
	families := family.RegisteredFamilyNames()
	require.NotEmpty(t, families)
	slices.Sort(families)
	// The fix offers ipv4/unicast though another family sorts first, which a
	// ROUTE-REFRESH fix would be odd to suggest.
	require.Less(t, families[0], "ipv4/unicast", "a family sorts before the one the fix offers")
	const suggestedFamily = "ipv4/unicast"
	const refreshWhy = "under POST /api/v1/peers/ this server serves only /api/v1/peers/{name}/refresh/{family}"
	cases := []struct {
		name    string
		method  string
		url     string
		problem string
		why     string
		fix     string
		// fixAnswer is a text the answer of the followed fix holds; empty
		// when the fix holds a placeholder and is not followed.
		fixAnswer string
	}{
		{
			name: "refresh without family", method: "POST", url: "/api/v1/peers/edge1/refresh",
			problem: "POST /api/v1/peers/edge1/refresh is not a route", why: refreshWhy,
			fix: "POST /api/v1/peers/edge1/refresh/" + suggestedFamily, fixAnswer: "request peer edge1 refresh family " + suggestedFamily,
		},
		{
			name: "peer with no action", method: "POST", url: "/api/v1/peers/edge1",
			problem: "POST /api/v1/peers/edge1 is not a route", why: refreshWhy,
			fix: "POST /api/v1/peers/edge1/refresh/" + suggestedFamily, fixAnswer: "request peer edge1 refresh family " + suggestedFamily,
		},
		{
			name: "peer action not served", method: "POST", url: "/api/v1/peers/edge1/teardown",
			problem: "POST /api/v1/peers/edge1/teardown is not a route", why: refreshWhy,
			fix: "POST /api/v1/peers/edge1/refresh/" + suggestedFamily, fixAnswer: "request peer edge1 refresh family " + suggestedFamily,
		},
		{
			name: "no peer", method: "POST", url: "/api/v1/peers/",
			problem: "POST /api/v1/peers/ is not a route", why: refreshWhy,
			fix: "POST /api/v1/peers/{name}/refresh/" + suggestedFamily,
		},
		{
			name: "unknown command", method: "GET", url: "/api/v1/commands/nonexistent/cmd",
			problem: `no command is registered at "nonexistent cmd"`, why: `no command starts with "nonexistent"`,
			fix: "GET /api/v1/commands", fixAnswer: `"show bgp peer"`,
		},
		{
			name: "unknown command under a known word", method: "GET", url: "/api/v1/commands/show/nothing",
			problem: `no command is registered at "show nothing"`, why: `the commands that start with "show" are listed by the fix`,
			fix: "GET /api/v1/commands?prefix=show", fixAnswer: `"show status"`,
		},
		{
			name: "diff with no session", method: "GET", url: "/api/v1/config/sessions/",
			problem: "GET /api/v1/config/sessions/ is not a route", why: "serves only /api/v1/config/sessions/{id}/diff",
			fix: "GET /api/v1/config/sessions/{id}/diff",
		},
		{
			name: "diff misspelled", method: "GET", url: "/api/v1/config/sessions/abc/dif",
			problem: "GET /api/v1/config/sessions/abc/dif is not a route", why: "serves only /api/v1/config/sessions/{id}/diff",
			fix: "GET /api/v1/config/sessions/abc/diff",
		},
		{
			name: "commit with no session", method: "POST", url: "/api/v1/config/sessions/",
			problem: "POST /api/v1/config/sessions/ is not a route", why: "serves only /api/v1/config/sessions/{id}/commit",
			fix: "POST /api/v1/config/sessions/{id}/commit",
		},
		{
			name: "commit misspelled", method: "POST", url: "/api/v1/config/sessions/abc/comit",
			problem: "POST /api/v1/config/sessions/abc/comit is not a route", why: "serves only /api/v1/config/sessions/{id}/commit",
			fix: "POST /api/v1/config/sessions/abc/commit",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := testWriterServer(t)
			r := doWriter(t, srv, c.method, c.url)
			require.Equal(t, http.StatusNotFound, r.Status, r.Body)
			assert.NotContains(t, r.Body, "request peer", "a path that is not a route must not reach the engine")

			problem, why, fix := operatorErrorParts(t, r.Body)
			assert.Equal(t, c.problem, problem)
			assert.Contains(t, why, c.why)
			assert.Equal(t, c.fix, fix)
			if c.fixAnswer == "" {
				return
			}
			fixMethod, fixRoute, hasRoute := strings.Cut(fix, " ")
			require.True(t, hasRoute, "the fix is a method and a route: %q", fix)
			followed := doWriter(t, srv, fixMethod, fixRoute)
			assert.Equal(t, http.StatusOK, followed.Status, "the fix %q is served: %s", fix, followed.Body)
			assert.Contains(t, followed.Body, c.fixAnswer)
		})
	}
}

// TestRESTConfigSessionNotFoundFixIsServed checks that the fix of a config
// session 404 names the session the path asked for, and that the route it
// names serves that session.
//
// VALIDATES: GET <session>/dif and POST <session>/comit answer 404 whose fix
// is GET <session>/diff and POST <session>/commit, and both fixes answer 200.
// PREVENTS: a fix that drops the session id the operator typed, or names a
// route the server does not serve.
func TestRESTConfigSessionNotFoundFixIsServed(t *testing.T) {
	engine := testEngine()
	openAPI, err := api.OpenAPISchema(listCommandsForTest(t, engine))
	require.NoError(t, err)
	sessions := api.NewConfigSessionManager(func() (api.ConfigEditor, error) {
		return &fakeEditor{values: make(map[string]string)}, nil
	})
	srv, err := NewRESTServer(RESTConfig{ListenAddrs: []string{"127.0.0.1:0"}, Authentication: testAuthentication("secret", nil, nil)}, engine, sessions, func() []byte { return openAPI })
	require.NoError(t, err)
	headers := map[string]string{"Authorization": "Bearer secret", "Content-Type": "application/json"}

	r := doWithHeader(t, srv, "POST", "/api/v1/config/sessions", "", headers)
	require.Equal(t, http.StatusCreated, r.Status, r.Body)
	var created map[string]string
	require.NoError(t, json.Unmarshal([]byte(r.Body), &created))
	id := created["session-id"]
	require.NotEmpty(t, id)
	r = doWithHeader(t, srv, "PUT", "/api/v1/config/sessions/"+id,
		`{"path":["bgp","router-id"],"value":"10.0.0.1"}`, headers)
	require.Equal(t, http.StatusOK, r.Status, r.Body)

	// The diff case runs before the commit case, so the diff it follows still
	// reads the session's uncommitted change.
	cases := []struct {
		method string
		url    string
		fix    string
		served string
	}{
		{method: "GET", url: "/api/v1/config/sessions/" + id + "/dif", fix: "GET /api/v1/config/sessions/" + id + "/diff", served: "diff"},
		{method: "POST", url: "/api/v1/config/sessions/" + id + "/comit", fix: "POST /api/v1/config/sessions/" + id + "/commit", served: "committed"},
	}
	for _, c := range cases {
		r := doWithHeader(t, srv, c.method, c.url, "", headers)
		require.Equal(t, http.StatusNotFound, r.Status, r.Body)
		problem, _, fix := operatorErrorParts(t, r.Body)
		assert.Equal(t, c.method+" "+c.url+" is not a route", problem)
		require.Equal(t, c.fix, fix)

		fixMethod, fixRoute, hasRoute := strings.Cut(fix, " ")
		require.True(t, hasRoute, "the fix is a method and a route: %q", fix)
		followed := doWithHeader(t, srv, fixMethod, fixRoute, "", headers)
		assert.Equal(t, http.StatusOK, followed.Status, "the fix %q is served: %s", fix, followed.Body)
		assert.Contains(t, followed.Body, c.served)
	}
}

// VALIDATES: per-user authenticator passes username to engine.
// PREVENTS: all requests using the reserved shared API identity.
func TestRESTAuthenticator(t *testing.T) {
	var seenUser string
	exec := func(_ context.Context, auth api.CallerIdentity, _ string) (*plugin.Response, error) {
		seenUser = auth.Username
		return plugin.NewResponse(api.StatusDone, plugin.RawJSON(`{"result":"ok"}`)), nil
	}
	cmds := func() ([]api.CommandMeta, error) { return nil, nil }
	auth := func(_, _ string) bool { return true }
	engine := api.NewAPIEngine(exec, cmds, auth, nil)

	authenticator := func(header string) (string, bool) {
		switch header {
		case "Bearer alice-token":
			return "alice", true
		case "Bearer bob-token":
			return "bob", true
		default:
			return "", false
		}
	}

	openAPI, _ := api.OpenAPISchema(nil)
	srv, err := NewRESTServer(RESTConfig{
		ListenAddrs:    []string{"127.0.0.1:0"},
		Authentication: testAuthentication("", authenticator, nil),
	}, engine, nil, func() []byte { return openAPI })
	require.NoError(t, err)

	// Missing header rejected.
	r := do(t, srv, "POST", "/api/v1/execute", `{"command":"test"}`)
	assert.Equal(t, http.StatusUnauthorized, r.Status)

	// Alice.
	r = doWithHeader(t, srv, "POST", "/api/v1/execute", `{"command":"test"}`, map[string]string{
		"Authorization": "Bearer alice-token",
		"Content-Type":  "application/json",
	})
	assert.Equal(t, http.StatusOK, r.Status)
	assert.Equal(t, "alice", seenUser)

	// Bob.
	r = doWithHeader(t, srv, "POST", "/api/v1/execute", `{"command":"test"}`, map[string]string{
		"Authorization": "Bearer bob-token",
		"Content-Type":  "application/json",
	})
	assert.Equal(t, http.StatusOK, r.Status)
	assert.Equal(t, "bob", seenUser)
}

// TestNewRESTServer_RequiresListenAddrs verifies empty-slice / empty-entry
// rejection.
func TestNewRESTServer_RequiresListenAddrs(t *testing.T) {
	engine := testEngine()
	openAPI, _ := api.OpenAPISchema(nil)

	_, err := NewRESTServer(RESTConfig{}, engine, nil, func() []byte { return openAPI })
	assert.Error(t, err, "empty ListenAddrs must be rejected")
	assert.Contains(t, err.Error(), "at least one listen address")

	_, err = NewRESTServer(RESTConfig{ListenAddrs: []string{""}}, engine, nil, func() []byte { return openAPI })
	assert.Error(t, err, "empty string entry must be rejected")
	assert.Contains(t, err.Error(), "must not be empty")
}

// TestNewRESTServer_RejectsNonLoopback verifies REST rejects all non-loopback
// listen addresses regardless of auth config, since REST has no TLS transport.
//
// VALIDATES: Non-loopback REST listeners are unconditionally rejected.
// PREVENTS: Management traffic crossing the network in cleartext.
func TestNewRESTServer_RejectsNonLoopback(t *testing.T) {
	engine := testEngine()
	openAPI, _ := api.OpenAPISchema(nil)

	tests := []struct {
		name string
		cfg  RESTConfig
	}{
		{
			name: "no_auth",
			cfg:  RESTConfig{ListenAddrs: []string{"0.0.0.0:8081"}},
		},
		{
			name: "token",
			cfg:  RESTConfig{ListenAddrs: []string{"0.0.0.0:8081"}, Authentication: testAuthentication("secret", nil, nil)},
		},
		{
			name: "per_user_auth",
			cfg: RESTConfig{
				ListenAddrs:    []string{"0.0.0.0:8081"},
				Authentication: testAuthentication("", func(string) (string, bool) { return "alice", true }, nil),
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := NewRESTServer(tt.cfg, engine, nil, func() []byte { return openAPI })
			require.Error(t, err)
			assert.Contains(t, err.Error(), "must be loopback")
		})
	}
}

// TestRESTServer_MultiListener verifies ListenAndServe binds every entry in
// RESTConfig.ListenAddrs and that both endpoints serve the same engine.
//
// VALIDATES: AC-5 (REST config with two server entries binds both endpoints).
// VALIDATES: AC-14 (Shutdown closes every listener).
// PREVENTS: Regression where only the first REST listener is bound.
func TestRESTServer_MultiListener(t *testing.T) {
	engine := testEngine()
	openAPI, _ := api.OpenAPISchema(nil)

	srv, err := NewRESTServer(RESTConfig{
		ListenAddrs:    []string{"127.0.0.1:0", "127.0.0.1:0"},
		Authentication: testAuthentication(writerToken, nil, nil),
	}, engine, nil, func() []byte { return openAPI })
	require.NoError(t, err)
	logIn(srv)

	serveErrCh := make(chan error, 1)
	go func() {
		serveErrCh <- srv.ListenAndServe(context.Background())
	}()

	// Wait for both listeners to be bound.
	deadline := time.Now().Add(3 * time.Second)
	for !srv.Ready() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	require.True(t, srv.Ready(), "server must become ready within 3s")

	addrs := srv.Addresses()
	require.Len(t, addrs, 2)
	assert.NotEqual(t, addrs[0], addrs[1], "two listeners must bind distinct ports")

	client := &http.Client{Timeout: 3 * time.Second}
	for i, addr := range addrs {
		req, reqErr := http.NewRequestWithContext(context.Background(), http.MethodGet, "http://"+addr.Address()+"/api/v1/commands", http.NoBody)
		require.NoError(t, reqErr, "listener %d", i)
		resp, doErr := client.Do(req)
		require.NoError(t, doErr, "listener %d (%s)", i, addr)
		body, readErr := io.ReadAll(resp.Body)
		require.NoError(t, resp.Body.Close())
		require.NoError(t, readErr)
		assert.Equal(t, http.StatusOK, resp.StatusCode, "listener %d (%s)", i, addr)
		assert.Contains(t, string(body), "show bgp peer", "listener %d (%s)", i, addr)
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	require.NoError(t, srv.Shutdown(shutdownCtx))

	select {
	case err := <-serveErrCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			t.Fatalf("ListenAndServe returned unexpected error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("ListenAndServe did not return after Shutdown")
	}
}

// TestRESTServer_BindFailureClosesPartialListeners verifies that when the
// second entry fails to bind, the first listener is closed and
// ListenAndServe returns the bind error.
//
// VALIDATES: AC-15 (fail-fast on partial bind).
func TestRESTServer_BindFailureClosesPartialListeners(t *testing.T) {
	// Squat on a port to force the second bind to fail.
	squatter, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp4", "127.0.0.1:0")
	require.NoError(t, err)
	defer squatter.Close() //nolint:errcheck // test cleanup
	squattedAddr := squatter.Addr().String()

	engine := testEngine()
	openAPI, _ := api.OpenAPISchema(nil)

	srv, err := NewRESTServer(RESTConfig{
		ListenAddrs:    []string{"127.0.0.1:0", squattedAddr},
		Authentication: testAuthentication(writerToken, nil, nil),
	}, engine, nil, func() []byte { return openAPI })
	require.NoError(t, err)

	err = srv.ListenAndServe(context.Background())
	require.Error(t, err, "ListenAndServe must fail when any bind fails")
	assert.Contains(t, err.Error(), squattedAddr)
}

func TestRESTServerStartReturnsBindFailure(t *testing.T) {
	squatter, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp4", "127.0.0.1:0")
	require.NoError(t, err)
	defer squatter.Close() //nolint:errcheck // test cleanup
	squattedAddr := squatter.Addr().String()

	engine := testEngine()
	openAPI, _ := api.OpenAPISchema(nil)

	srv, err := NewRESTServer(RESTConfig{
		ListenAddrs:    []string{"127.0.0.1:0", squattedAddr},
		Authentication: testAuthentication(writerToken, nil, nil),
	}, engine, nil, func() []byte { return openAPI })
	require.NoError(t, err)

	errCh, err := srv.Start(context.Background())
	require.Error(t, err, "Start must fail before returning when any bind fails")
	assert.Nil(t, errCh)
	assert.Contains(t, err.Error(), squattedAddr)
}

// listCommandsForTest answers the engine's full command list, failing the
// test when the command source returns an error.
func listCommandsForTest(t *testing.T, engine *api.APIEngine) []api.CommandMeta {
	t.Helper()
	cmds, err := engine.ListCommands(&api.ListCommandsRequest{})
	if err != nil {
		t.Fatalf("ListCommands: %v", err)
	}
	return cmds
}

// VALIDATES: GET /api/v1/config/running dispatches `show config running`, the
// daemon-side read of the applied configuration, and answers its payload.
// PREVENTS: the route dispatching `show config dump` with no file, a
// caller-process command the daemon cannot answer, so the route always refused.
func TestRESTConfigRunningDispatchesShowConfigRunning(t *testing.T) {
	var asked string
	exec := func(_ context.Context, _ api.CallerIdentity, command string) (*plugin.Response, error) {
		asked = command
		applied := plugin.Map{"ddos": map[string]any{"flowspec": map[string]any{"response-level": "alert"}}}
		return plugin.NewResponse(api.StatusDone, applied), nil
	}
	cmds := func() ([]api.CommandMeta, error) {
		return []api.CommandMeta{{Name: "show config running", ReadOnly: true}}, nil
	}
	engine := api.NewAPIEngine(exec, cmds, func(_, _ string) bool { return true }, nil)
	srv, err := NewRESTServer(RESTConfig{ListenAddrs: []string{"127.0.0.1:0"}, Authentication: testAuthentication(writerToken, nil, nil)}, engine, nil, func() []byte { return nil })
	require.NoError(t, err)
	logIn(srv)

	r := do(t, srv, "GET", "/api/v1/config/running", "")
	require.Equal(t, http.StatusOK, r.Status, r.Body)
	assert.Equal(t, "show config running", asked)

	var result struct {
		Status string                                  `json:"status"`
		Data   map[string]map[string]map[string]string `json:"data"`
	}
	require.NoError(t, json.Unmarshal([]byte(r.Body), &result), r.Body)
	assert.Equal(t, "done", result.Status)
	assert.Equal(t, "alert", result.Data["ddos"]["flowspec"]["response-level"])
}
