// Design: docs/architecture/api/commands.md — route R9: a forwarded word judged into a pipe stage reaches the plugin
// Related: command.go — routeToProcessWithEvents, modelJudgedArgs, ForwardToPluginWithPipe

package server

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestForwardedWordReachesThePluginAsItsStage drives route R9 with a plugin
// command whose model declares no leaf and whose default selector is
// `| limit name`, as `show interface rate` declares, and reads each request
// off the wire.
//
// VALIDATES: a word a proxy forwards, which R9's judgment rewrites into the
// command's default selector stage, reaches the plugin as the operation
// `limit name <word>` with no argument left; when the proxy also names a
// list, the word's stage comes first, because the word was written before
// any chain; a proxy that names its narrowing forwards no word and the
// plugin receives exactly that list.
// PREVENTS: R9 sending the judged tokens alone, which dropped the stage the
// word became, so `show interface rate eth0` reached the iface plugin as a
// bare `show interface rate` and answered every interface.
func TestForwardedWordReachesThePluginAsItsStage(t *testing.T) {
	resetPipeOperationRegistries(t)
	const path = "request target narrowed"
	d := dispatch.NewDispatcher()
	var requested [3]rpc.ExecuteCommandInput
	done := registerExecuteCommandTarget(t, d, path, len(requested), func(call int, input *rpc.ExecuteCommandInput) (*rpc.ExecuteCommandOutput, error) {
		requested[call] = *input
		return &rpc.ExecuteCommandOutput{Status: plugin.StatusDone}, nil
	})
	command.RegisterPipeFilters([]string{path}, command.PipeFilter{
		Name:        "limit",
		Description: "Narrow the target by name",
		Argument:    command.ArgText,
		Keys:        []string{"name"},
		KeyKinds:    map[string]string{"name": command.ValueKindName},
	})
	command.RegisterDefaultSelector([]string{path}, command.SelectByKey("name"))
	narrowTo := func(name string) []command.PipeOperation {
		return []command.PipeOperation{{Name: "limit", Args: []string{"name", name}}}
	}

	_, err := d.ForwardToPlugin(&dispatch.CommandContext{}, path, []string{"eth0"}, "")
	require.NoError(t, err, "the forwarded word is the default selector's value")
	_, err = d.ForwardToPluginWithPipe(&dispatch.CommandContext{}, path, []string{"eth0"}, narrowTo("eth1"), "")
	require.NoError(t, err)
	_, err = d.ForwardToPluginWithPipe(&dispatch.CommandContext{}, path, nil, narrowTo("eth2"), "")
	require.NoError(t, err)
	require.NoError(t, <-done)

	assert.Empty(t, requested[0].Args, "the word became a stage, so no argument is left")
	assert.Equal(t, []rpc.PipeOperation{{Name: "limit", Args: []string{"name", "eth0"}}}, requested[0].Pipe,
		"the stage the word became reaches the plugin")

	assert.Empty(t, requested[1].Args)
	assert.Equal(t, []rpc.PipeOperation{
		{Name: "limit", Args: []string{"name", "eth0"}},
		{Name: "limit", Args: []string{"name", "eth1"}},
	}, requested[1].Pipe, "the word's stage precedes the list the proxy names")

	assert.Empty(t, requested[2].Args)
	assert.Equal(t, []rpc.PipeOperation{{Name: "limit", Args: []string{"name", "eth2"}}}, requested[2].Pipe,
		"a proxy's own narrowing reaches the plugin as it named it")
}

// TestForwardedWordTheCommandDoesNotTakeIsRefused proves R9 still refuses a
// word that is neither a view nor a default selector's value, before any
// process is asked.
//
// VALIDATES: with no default selector declared, a forwarded word is refused
// and the plugin is never asked.
// PREVENTS: the staged-operation path letting an unjudged word through.
func TestForwardedWordTheCommandDoesNotTakeIsRefused(t *testing.T) {
	resetPipeOperationRegistries(t)
	const path = "request target unnarrowed"
	d := dispatch.NewDispatcher()
	asked := false
	done := registerExecuteCommandTarget(t, d, path, 1, func(int, *rpc.ExecuteCommandInput) (*rpc.ExecuteCommandOutput, error) {
		asked = true
		return &rpc.ExecuteCommandOutput{Status: plugin.StatusDone}, nil
	})

	resp, err := d.ForwardToPlugin(&dispatch.CommandContext{}, path, []string{"eth0"}, "")
	require.Error(t, err, "a word the command does not take is refused")
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusError, resp.Status)
	select {
	case served := <-done:
		t.Fatalf("the plugin process was asked, and its serving ended with %v", served)
	default:
	}
	assert.False(t, asked)
}

// registerNarrowedByName declares, for path, a `| limit name` key and makes it
// the default selector, as `show interface rate` declares.
func registerNarrowedByName(path string) {
	command.RegisterPipeFilters([]string{path}, command.PipeFilter{
		Name:        "limit",
		Description: "Narrow the target by name",
		Argument:    command.ArgText,
		Keys:        []string{"name"},
		KeyKinds:    map[string]string{"name": command.ValueKindName},
	})
	command.RegisterDefaultSelector([]string{path}, command.SelectByKey("name"))
}

// TestRPCRouteHandsTheStagedOperationsToTheContext drives route R4 with a
// word its judgment stages as the command's default selector.
//
// VALIDATES: the handler wrapHandler runs reads the staged `limit name eth0`
// from its dispatch.CommandContext as well as from the validated arguments.
// PREVENTS: R4 setting the staged list on the validated arguments alone, so
// a builtin proxy that forwards ctx.PipeOperations() to its plugin
// (ForwardToPlugin, routeToProcess) sent the plugin no narrowing, and the
// plugin answered every row.
func TestRPCRouteHandsTheStagedOperationsToTheContext(t *testing.T) {
	resetPipeOperationRegistries(t)
	const path = "request target rpc-narrowed"
	registerNarrowedByName(path)

	var fromContext, fromValidated []command.PipeOperation
	s := &Server{dispatcher: dispatch.NewDispatcher()}
	handler := s.wrapHandler(func(ctx *dispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
		fromContext = ctx.PipeOperations()
		fromValidated = validated.PipeOperations()
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}, path, true)
	encoded, err := json.Marshal(rpcParams{Args: []string{"eth0"}})
	require.NoError(t, err)
	_, err = handler("m", encoded)
	require.NoError(t, err)

	staged := []command.PipeOperation{{Name: "limit", Args: []string{"name", "eth0"}}}
	assert.Equal(t, staged, fromValidated, "the judgment staged the word")
	assert.Equal(t, staged, fromContext, "the context carries the staged list a proxy forwards")
}

// TestSubsystemRouteSendsTheStagedOperations drives the subsystem route with
// a word its judgment stages as the command's default selector, beside the
// declared list of the caller's line.
//
// VALIDATES: the subsystem is sent the command without the staged word, and
// the pipe holds the staged `limit name eth0` ahead of the line's declared
// `limit name eth1`, as route R9 sends a plugin.
// PREVENTS: dispatchSubsystem discarding the operations ValidateModelArgs
// staged, so the word reached the subsystem as an argument it does not take
// while the narrowing it stood for was lost.
func TestSubsystemRouteSendsTheStagedOperations(t *testing.T) {
	resetPipeOperationRegistries(t)
	const path = "request target subsystem-narrowed"
	d := dispatch.NewDispatcher()
	var requested rpc.ExecuteCommandInput
	done := registerExecuteCommandTarget(t, d, path, 1, func(_ int, input *rpc.ExecuteCommandInput) (*rpc.ExecuteCommandOutput, error) {
		requested = *input
		return &rpc.ExecuteCommandOutput{Status: plugin.StatusDone}, nil
	})
	registerNarrowedByName(path)
	registered := d.Registry().Lookup(path)
	require.NotNil(t, registered)
	handler := &SubsystemHandler{proc: registered.Process, commands: []string{path}}

	ctx := &dispatch.CommandContext{}
	ctx.SetPipeOperations([]command.PipeOperation{{Name: "limit", Args: []string{"name", "eth1"}}})
	_, err := d.DispatchSubsystem(ctx, handler, path+" eth0")
	require.NoError(t, err)
	require.NoError(t, <-done)

	assert.Equal(t, path, requested.Command, "the staged word is not sent as an argument")
	assert.Equal(t, []rpc.PipeOperation{
		{Name: "limit", Args: []string{"name", "eth0"}},
		{Name: "limit", Args: []string{"name", "eth1"}},
	}, requested.Pipe, "the staged operation precedes the line's declared list")
}
