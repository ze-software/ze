// Design: docs/architecture/api/architecture.md -- a caller nobody authenticated may run nothing
// Related: server.go -- callerIdentityFromContext under test

package grpc

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	zepb "github.com/ze-software/ze/api/proto"
	"github.com/ze-software/ze/internal/component/api"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

// VALIDATES: with no stored caller, the gRPC Execute, Stream, GetRunningConfig
// and config-session handlers run no command and touch no session: no session
// opens, and a session another user owns is neither shown, changed, committed
// nor discarded.
// PREVENTS: a server built without its login interceptors running a command or
// touching a config session for anybody who asks.
//
// Not covered: ListCommands and DescribeCommand never read the caller, so they
// answer anybody they are reached by. The login gate alone (the interceptors)
// protects command metadata. The interactive Session RPC is not called here:
// TestOpenSessionRefusesReadOnlyCaller proves the engine's refusal it relies on.
//
// Method: the service implementations are called directly, as an ungated server
// would call them. The executor and the stream source put the caller's
// authorizer to the real dispatcher, as the hub's do (serverDispatcher in
// cmd/ze/hub/main_servers.go, apiStreamSource in cmd/ze/hub/api.go), because
// the dispatcher is what refuses a read. The dispatcher has no policy of its
// own, so it allows everything the caller's authorizer does not refuse. A
// refused change must give the reason requireWriteAccess gives, because the
// session's owner check would answer PermissionDenied as well. The second half
// is the control: Execute, Stream, GetRunningConfig and EnterSession serve a
// caller who logged in.
//
// MUTATION: answer api.CallerIdentity{} from the fallback of
// callerIdentityFromContext, or return true from refuseEveryCommand.Authorize;
// the reads then run.
func TestGRPCHandlersWithNoStoredCallerRunNoCommandAndTouchNoSession(t *testing.T) {
	const reload = "request reload"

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

	editor := &fakeEditor{values: map[string]string{"bgp.router-id": "192.0.2.77"}}
	editorsOpened := 0
	sessions := api.NewConfigSessionManager(func() (api.ConfigEditor, error) {
		editorsOpened++
		return editor, nil
	})
	id, err := sessions.Enter("owner")
	require.NoError(t, err)
	service := &zeServiceImpl{engine: engine}
	config := &zeConfigServiceImpl{engine: engine, sessions: sessions}

	execute := func(ctx context.Context, line string) error {
		_, callErr := service.Execute(ctx, &zepb.CommandRequest{Command: line})
		return callErr
	}
	running := func(ctx context.Context) error {
		_, callErr := config.GetRunningConfig(ctx, &zepb.Empty{})
		return callErr
	}
	enter := func(ctx context.Context) error {
		_, callErr := config.EnterSession(ctx, &zepb.Empty{})
		return callErr
	}

	stream := func(ctx context.Context) error {
		return service.Stream(&zepb.CommandRequest{Command: api.CommandShowConfigRunning},
			&grpc.GenericServerStream[zepb.CommandRequest, zepb.CommandResponse]{ServerStream: &wrappedStream{ctx: ctx}})
	}

	anonymous := t.Context()
	_, diffErr := config.DiffSession(anonymous, &zepb.SessionRequest{SessionId: id})
	for name, refusal := range map[string]error{
		"execute a read":  execute(anonymous, api.CommandShowConfigRunning),
		"execute a write": execute(anonymous, reload),
		"stream":          stream(anonymous),
		"running config":  running(anonymous),
		"diff a session":  diffErr,
	} {
		assert.Equal(t, codes.PermissionDenied, status.Code(refusal), "%s: %v", name, refusal)
	}
	_, setErr := config.SetConfig(anonymous, &zepb.ConfigSetRequest{SessionId: id, Path: []string{"bgp", "router-id"}, Value: "192.0.2.2"})
	_, deleteErr := config.DeleteConfig(anonymous, &zepb.ConfigDeleteRequest{SessionId: id, Path: []string{"bgp", "router-id"}})
	_, commitErr := config.CommitSession(anonymous, &zepb.CommitRequest{SessionId: id})
	_, discardErr := config.DiscardSession(anonymous, &zepb.SessionRequest{SessionId: id})
	for name, refusal := range map[string]error{
		"enter a session":     enter(anonymous),
		"set in a session":    setErr,
		"delete in a session": deleteErr,
		"commit a session":    commitErr,
		"discard a session":   discardErr,
	} {
		assert.Equal(t, codes.PermissionDenied, status.Code(refusal), "%s: %v", name, refusal)
		assert.ErrorContains(t, refusal, "read-only API caller cannot modify configuration", name)
	}
	assert.Empty(t, ran, "a command ran for a caller nobody authenticated")
	assert.Equal(t, 1, editorsOpened, "a config session opened for a caller nobody authenticated")
	assert.Equal(t, map[string]string{"bgp.router-id": "192.0.2.77"}, editor.values)
	assert.Empty(t, editor.committedContent, "a session was committed for a caller nobody authenticated")
	_, err = sessions.Diff(&api.ConfigDiffRequest{Username: "owner", SessionID: id})
	assert.NoError(t, err, "a refused discard ended the owner's session")

	operator := context.WithValue(t.Context(), callerKey, api.CallerIdentity{Username: "operator"})
	require.NoError(t, execute(operator, api.CommandShowConfigRunning))
	require.NoError(t, execute(operator, reload))
	require.NoError(t, running(operator))
	require.NoError(t, stream(operator))
	assert.Equal(t, []string{api.CommandShowConfigRunning, reload, api.CommandShowConfigRunning, "stream " + api.CommandShowConfigRunning}, ran)
	require.NoError(t, enter(operator))
	assert.Equal(t, 2, editorsOpened)
}
