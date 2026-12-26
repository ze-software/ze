// Design: docs/architecture/api/architecture.md -- a caller nobody authenticated may run nothing
// Related: auth.go -- callerIdentity and requireWriteAccess under test

package rest

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/api"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

// callHandler calls handler directly, so no login gate runs before it. A nil
// caller leaves the request without a stored identity.
func callHandler(t *testing.T, handler http.HandlerFunc, caller *api.CallerIdentity, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	ctx := t.Context()
	if caller != nil {
		ctx = context.WithValue(ctx, callerKey, *caller)
	}
	w := httptest.NewRecorder()
	handler(w, httptest.NewRequestWithContext(ctx, method, path, strings.NewReader(body)))
	return w
}

// VALIDATES: requireWriteAccess answers 403 to a caller marked read-only on
// every route that changes configuration, opens no config session for it, and
// leaves the session it already has as it was.
// PREVENTS: a caller limited to reads editing the configuration over REST.
//
// Method: the login admits a read-only caller that carries no authorizer, so
// the read-only mark is the only reason to refuse. That caller owns the session
// the requests name, so ownership is not a reason either.
//
// MUTATION: remove the caller.ReadOnly check from requireWriteAccess.
func TestRESTReadOnlyCallerCannotModifyConfiguration(t *testing.T) {
	const reader = "reader"
	editor := &fakeEditor{values: map[string]string{"bgp.router-id": "192.0.2.1"}}
	editorsOpened := 0
	sessions := api.NewConfigSessionManager(func() (api.ConfigEditor, error) {
		editorsOpened++
		return editor, nil
	})
	srv, err := NewRESTServer(RESTConfig{
		ListenAddrs: []string{"127.0.0.1:0"},
		Authentication: func() api.Authentication {
			return api.Authentication{Authenticate: func(string, string) (api.CallerIdentity, bool) {
				return api.CallerIdentity{Username: reader, ReadOnly: true}, true
			}}
		},
	}, testEngine(), sessions, nil)
	require.NoError(t, err)
	id, err := sessions.Enter(reader)
	require.NoError(t, err)
	require.Equal(t, 1, editorsOpened)

	session := configSessionsPrefix + id
	for _, request := range []struct{ name, method, path, body string }{
		{name: "enter", method: http.MethodPost, path: strings.TrimSuffix(configSessionsPrefix, "/")},
		{name: "set", method: http.MethodPut, path: session, body: `{"path":"bgp.router-id","value":"192.0.2.2"}`},
		{name: "delete", method: http.MethodDelete, path: session + "/bgp/router-id"},
		{name: "commit", method: http.MethodPost, path: session + "/commit"},
		{name: "discard", method: http.MethodDelete, path: session},
	} {
		refused := do(t, srv, request.method, request.path, request.body)
		assert.Equal(t, http.StatusForbidden, refused.Status, "%s: %s", request.name, refused.Body)
		assert.Contains(t, refused.Body, "read-only API caller cannot modify configuration", request.name)
	}

	assert.Equal(t, 1, editorsOpened, "a refused request opened a config session")
	assert.Equal(t, map[string]string{"bgp.router-id": "192.0.2.1"}, editor.values)
	assert.Empty(t, editor.committedContent)
	_, err = sessions.Diff(&api.ConfigDiffRequest{Username: reader, SessionID: id})
	assert.NoError(t, err, "a refused discard ended the session")
}

// VALIDATES: with no stored caller, the REST execute, stream, running-config and
// config-session handlers run no command and touch no session: no session
// opens, and a session another user owns is neither shown, changed, committed
// nor discarded.
// PREVENTS: such a route, registered without withAuth, running a command or
// touching a config session for anybody who asks.
//
// Not covered: the handlers that list and describe commands, and the API
// documentation, never read the caller, so they answer anybody they are
// reached by. The login gate alone (withAuth) protects command metadata.
//
// Method: the handlers are called directly, as an ungated route would call
// them. The executor and the stream source put the caller's authorizer to the
// real dispatcher, as the hub's do (serverDispatcher in
// cmd/ze/hub/main_servers.go, apiStreamSource in cmd/ze/hub/api.go), because
// the dispatcher is what refuses a read. The dispatcher has no policy of its
// own, so it allows everything the caller's authorizer does not refuse. A
// refused change must give the reason requireWriteAccess gives, because the
// session's owner check would answer 403 as well. The second half is the
// control: execute, stream and enter serve a caller who logged in.
//
// MUTATION: answer api.CallerIdentity{} from the fallback of callerIdentity, or
// return true from refuseEveryCommand.Authorize; the reads then run.
func TestRESTHandlersWithNoStoredCallerRunNoCommandAndTouchNoSession(t *testing.T) {
	const (
		readOnlyText = "read-only API caller cannot modify configuration"
		reload       = "request reload"
		executePath  = "/api/v1/execute"
		sessionsPath = "/api/v1/config/sessions"
		readBody     = `{"command":"` + api.CommandShowConfigRunning + `"}`
		writeBody    = `{"command":"` + reload + `"}`
	)

	var ran []string
	dispatcher := plugindispatch.NewDispatcher()
	var metas []api.CommandMeta
	for name, readOnly := range map[string]bool{api.CommandShowConfigRunning: true, reload: false} {
		require.NoError(t, dispatcher.RegisterWithOptions(name, func(*plugindispatch.CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
			ran = append(ran, name)
			return plugin.NewResponse(plugin.StatusDone, plugin.Map{"answered": name}), nil
		}, "Fixture command", plugindispatch.RegisterOptions{ReadOnly: readOnly}))
		metas = append(metas, api.CommandMeta{Name: name, ReadOnly: readOnly})
	}
	engine := api.NewAPIEngine(func(_ context.Context, caller api.CallerIdentity, input string) (*plugin.Response, error) {
		response, err := dispatcher.Dispatch(&plugindispatch.CommandContext{
			Username: caller.Username, RemoteAddr: caller.RemoteAddr, Authorizer: caller.Authorizer,
		}, input)
		if errors.Is(err, plugindispatch.ErrUnauthorized) {
			return response, api.ErrUnauthorized
		}
		return response, err
	}, func() ([]api.CommandMeta, error) { return metas, nil }, nil, func(_ context.Context, caller api.CallerIdentity, line string) (<-chan string, func(), error) {
		if !dispatcher.IsAuthorized(&plugindispatch.CommandContext{Username: caller.Username, Authorizer: caller.Authorizer}, line, true) {
			return nil, nil, api.ErrUnauthorized
		}
		ran = append(ran, "stream "+line)
		events := make(chan string)
		close(events)
		return events, func() {}, nil
	})
	streamPath := "/api/v1/stream?command=" + url.QueryEscape(api.CommandShowConfigRunning)

	editor := &fakeEditor{values: map[string]string{"bgp.router-id": "192.0.2.77"}}
	editorsOpened := 0
	sessions := api.NewConfigSessionManager(func() (api.ConfigEditor, error) {
		editorsOpened++
		return editor, nil
	})
	srv, err := NewRESTServer(RESTConfig{
		ListenAddrs: []string{"127.0.0.1:0"}, Authentication: testAuthentication(writerToken, nil, nil),
	}, engine, sessions, nil)
	require.NoError(t, err)
	id, err := sessions.Enter("owner")
	require.NoError(t, err)
	session := configSessionsPrefix + id

	for _, request := range []struct {
		name               string
		handler            http.HandlerFunc
		method, path, body string
		reason             string
	}{
		{name: "execute a read", handler: srv.handleExecute, method: http.MethodPost, path: executePath, body: readBody},
		{name: "execute a write", handler: srv.handleExecute, method: http.MethodPost, path: executePath, body: writeBody},
		{name: "stream", handler: srv.handleStream, method: http.MethodGet, path: streamPath},
		{name: "running config", handler: srv.handleConfigRunning, method: http.MethodGet, path: "/api/v1/config/running"},
		{name: "diff a session", handler: srv.handleConfigDiff, method: http.MethodGet, path: session + "/diff"},
		{name: "enter a session", handler: srv.handleConfigEnter, method: http.MethodPost, path: sessionsPath, reason: readOnlyText},
		{name: "set in a session", handler: srv.handleConfigSet, method: http.MethodPut, path: session, body: `{"path":"bgp.router-id","value":"192.0.2.2"}`, reason: readOnlyText},
		{name: "delete in a session", handler: srv.handleConfigDeleteOrDiscard, method: http.MethodDelete, path: session + "/bgp/router-id", reason: readOnlyText},
		{name: "commit a session", handler: srv.handleConfigCommit, method: http.MethodPost, path: session + "/commit", reason: readOnlyText},
		{name: "discard a session", handler: srv.handleConfigDeleteOrDiscard, method: http.MethodDelete, path: session, reason: readOnlyText},
	} {
		refused := callHandler(t, request.handler, nil, request.method, request.path, request.body)
		assert.Equal(t, http.StatusForbidden, refused.Code, "%s: %s", request.name, refused.Body)
		assert.NotContains(t, refused.Body.String(), "192.0.2.77", request.name)
		assert.Contains(t, refused.Body.String(), request.reason, request.name)
	}
	assert.Empty(t, ran, "a command ran for a caller nobody authenticated")
	assert.Equal(t, 1, editorsOpened, "a config session opened for a caller nobody authenticated")
	assert.Equal(t, map[string]string{"bgp.router-id": "192.0.2.77"}, editor.values)
	assert.Empty(t, editor.committedContent, "a session was committed for a caller nobody authenticated")
	_, err = sessions.Diff(&api.ConfigDiffRequest{Username: "owner", SessionID: id})
	assert.NoError(t, err, "a refused discard ended the owner's session")

	operator := &api.CallerIdentity{Username: "operator"}
	for _, body := range []string{readBody, writeBody} {
		served := callHandler(t, srv.handleExecute, operator, http.MethodPost, executePath, body)
		assert.Equal(t, http.StatusOK, served.Code, "%s: %s", body, served.Body)
	}
	streamed := callHandler(t, srv.handleStream, operator, http.MethodGet, streamPath, "")
	assert.Equal(t, http.StatusOK, streamed.Code, streamed.Body.String())
	assert.Equal(t, []string{api.CommandShowConfigRunning, reload, "stream " + api.CommandShowConfigRunning}, ran)
	entered := callHandler(t, srv.handleConfigEnter, operator, http.MethodPost, sessionsPath, "")
	assert.Equal(t, http.StatusCreated, entered.Code, entered.Body.String())
	assert.Equal(t, 2, editorsOpened)
}
