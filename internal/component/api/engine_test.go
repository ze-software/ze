package api

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
)

// fakeCommands returns a CommandSource with fixed test data.
func fakeCommands() CommandSource {
	return func() ([]CommandMeta, error) {
		return []CommandMeta{
			{Name: "bgp summary", ShortHelp: "Show BGP summary", ReadOnly: true},
			{Name: "show rib status", ShortHelp: "Show RIB status", ReadOnly: true},
			{Name: "show rib", ShortHelp: "Show RIB routes", ReadOnly: true, Params: []ParamMeta{
				{Name: "family", Type: "string", ShortHelp: "Address family", Required: false},
			}},
			{Name: "peer list", ShortHelp: "List peers", ReadOnly: true},
			{Name: "daemon reload", ShortHelp: "Reload config", ReadOnly: false},
		}, nil
	}
}

// fakeExecutor returns an Executor (the unified dispatcher) with typed
// responses. Every command carries a JSON value through RawJSON, including the
// ones whose answer is one sentence: RawJSON refuses a payload that is not JSON
// (internal/component/plugin/types.go), because a text answer leaves `| yaml`
// and `| table` nothing to render (ai/rules/cli.md).
func fakeExecutor() Executor {
	return func(_ context.Context, _ CallerIdentity, command string) (*plugin.Response, error) {
		switch command {
		case "bgp summary":
			return plugin.NewResponse(StatusDone, plugin.RawJSON(`{"peer-count":3,"established":2}`)), nil
		case "daemon reload":
			return plugin.NewResponse(StatusDone, plugin.RawJSON(`{"result":"ok","message":"reload initiated"}`)), nil
		default:
			return plugin.NewResponse(StatusDone, plugin.RawJSON(`{"result":"ok"}`)), nil
		}
	}
}

// denyAllAuth returns an AuthChecker that denies everything.
func denyAllAuth() AuthChecker {
	return func(_, _ string) bool { return false }
}

// allowAllAuth returns an AuthChecker that allows everything.
func allowAllAuth() AuthChecker {
	return func(_, _ string) bool { return true }
}

// VALIDATES: AC-1 -- Engine.ListCommands() returns all commands from dispatcher + plugin registry.
// PREVENTS: missing commands in API output.
func TestEngineListCommands(t *testing.T) {
	eng := NewAPIEngine(fakeExecutor(), fakeCommands(), allowAllAuth(), nil)

	cmds, err := eng.ListCommands(&ListCommandsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	assert.Len(t, cmds, 5)

	// Verify all expected commands are present.
	names := make(map[string]bool, len(cmds))
	for _, cmd := range cmds {
		names[cmd.Name] = true
	}
	assert.True(t, names["bgp summary"])
	assert.True(t, names["show rib status"])
	assert.True(t, names["show rib"])
	assert.True(t, names["peer list"])
	assert.True(t, names["daemon reload"])
}

// VALIDATES: AC-1 -- ListCommands with prefix filter.
// PREVENTS: filter returning wrong commands.
func TestEngineListCommandsWithPrefix(t *testing.T) {
	eng := NewAPIEngine(fakeExecutor(), fakeCommands(), allowAllAuth(), nil)

	cmds, err := eng.ListCommands(&ListCommandsRequest{Prefix: "show rib"})
	if err != nil {
		t.Fatal(err)
	}
	assert.Len(t, cmds, 2)
	for _, cmd := range cmds {
		assert.Contains(t, cmd.Name, "show rib")
	}
}

// VALIDATES: DescribeCommand returns full metadata for one command.
// PREVENTS: missing params in describe output.
func TestEngineDescribeCommand(t *testing.T) {
	eng := NewAPIEngine(fakeExecutor(), fakeCommands(), allowAllAuth(), nil)

	cmd, err := eng.DescribeCommand(&DescribeCommandRequest{Path: "show rib"})
	require.NoError(t, err)
	assert.Equal(t, "show rib", cmd.Name)
	assert.True(t, cmd.ReadOnly)
	require.Len(t, cmd.Params, 1)
	assert.Equal(t, "family", cmd.Params[0].Name)
}

// VALIDATES: DescribeCommand returns ErrNotFound for unknown commands.
// PREVENTS: nil results for unknown commands.
func TestEngineDescribeCommandNotFound(t *testing.T) {
	eng := NewAPIEngine(fakeExecutor(), fakeCommands(), allowAllAuth(), nil)

	_, err := eng.DescribeCommand(&DescribeCommandRequest{Path: "nonexistent command"})
	assert.ErrorIs(t, err, ErrNotFound)
}

// TestEngineCommandNotFound checks the operator error REST and gRPC share
// for a describe path no command has.
//
// VALIDATES: the problem quotes the path; the why is the transport's own,
// extended with what the first word found; the fix is the transport's
// prefix call when a command starts with the first word, and its full-list
// call when none does, when the path holds no word, and when the command
// list cannot be read.
// PREVENTS: a transport answering a bare "command not found", or a fix
// filtered on a word no command starts with.
func TestEngineCommandNotFound(t *testing.T) {
	const why = "describe answers one command"
	const listAll = "LIST"
	listByPrefix := func(word string) string { return "LIST " + word }
	broken := func() ([]CommandMeta, error) { return nil, errors.New("metadata unavailable") }
	cases := []struct {
		name     string
		commands CommandSource
		path     string
		problem  string
		why      string
		fix      string
	}{
		{
			name: "known first word", commands: fakeCommands(), path: "show nothing",
			problem: `no command is registered at "show nothing"`,
			why:     why + `; the commands that start with "show" are listed by the fix`,
			fix:     "LIST show",
		},
		{
			name: "unknown first word", commands: fakeCommands(), path: "nonexistent cmd",
			problem: `no command is registered at "nonexistent cmd"`,
			why:     why + `, and no command starts with "nonexistent"`,
			fix:     listAll,
		},
		{
			name: "no word", commands: fakeCommands(), path: "  ",
			problem: `no command is registered at "  "`,
			why:     why,
			fix:     listAll,
		},
		{
			name: "list unreadable", commands: broken, path: "show nothing",
			problem: `no command is registered at "show nothing"`,
			why:     why,
			fix:     listAll,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			eng := NewAPIEngine(fakeExecutor(), c.commands, allowAllAuth(), nil)
			refusal := eng.CommandNotFound(c.path, why, listAll, listByPrefix)
			require.NotNil(t, refusal)
			assert.Equal(t, c.problem, refusal.Problem())
			assert.Equal(t, c.why, refusal.Why())
			assert.Equal(t, c.fix, refusal.Fix())
		})
	}
}

// VALIDATES: AC-2 -- Engine.Execute returns same output as dispatcher.
// PREVENTS: data loss in command execution path.
func TestEngineExecuteDispatch(t *testing.T) {
	eng := NewAPIEngine(fakeExecutor(), fakeCommands(), allowAllAuth(), nil)

	result, err := eng.Execute(t.Context(), &ExecuteRequest{Caller: CallerIdentity{Username: "admin"}, Command: "bgp summary"})
	require.NoError(t, err)
	assert.Equal(t, StatusDone, result.Status)

	// the engine no longer re-parses executor output into a
	// map[string]any (finding 3 removed that round trip). The map-field
	// assertions are replaced by an equivalent whole-payload JSON check on the
	// typed Data that now flows through unchanged.
	data, mErr := json.Marshal(result.Data)
	require.NoError(t, mErr)
	assert.JSONEq(t, `{"peer-count":3,"established":2}`, string(data))
}

// VALIDATES: AC-2 -- a one-sentence answer reaches the caller as a JSON object.
// PREVENTS: results lost or mangled.
//
// AC-2 read "Execute with non-JSON output returns string" until 2026-08-19,
// when the owner ruled that a response payload is structured data and RawJSON
// refuses anything else (ai/rules/cli.md). A command whose answer is one
// sentence carries it in a field.
func TestEngineExecuteSentenceOutput(t *testing.T) {
	eng := NewAPIEngine(fakeExecutor(), fakeCommands(), allowAllAuth(), nil)

	result, err := eng.Execute(t.Context(), &ExecuteRequest{Caller: CallerIdentity{Username: "admin"}, Command: "daemon reload"})
	require.NoError(t, err)
	assert.Equal(t, StatusDone, result.Status)
	data, mErr := json.Marshal(result.Data)
	require.NoError(t, mErr)
	assert.JSONEq(t, `{"result":"ok","message":"reload initiated"}`, string(data))
}

// VALIDATES: a payload that is not JSON is refused rather than quoted.
// PREVENTS: finished text reaching a caller as a valid-looking answer, which is
//
//	what `| json`, `| yaml` and `| table` cannot each render.
func TestEngineExecuteRefusesNonJSONPayload(t *testing.T) {
	executor := func(_ context.Context, _ CallerIdentity, _ string) (*plugin.Response, error) {
		return plugin.NewResponse(StatusDone, plugin.RawJSON("reload initiated")), nil
	}
	eng := NewAPIEngine(executor, fakeCommands(), allowAllAuth(), nil)

	result, err := eng.Execute(t.Context(), &ExecuteRequest{Caller: CallerIdentity{Username: "admin"}, Command: "daemon reload"})
	require.NoError(t, err)
	_, mErr := json.Marshal(result.Data)
	require.Error(t, mErr, "a text payload must not marshal")
	assert.Contains(t, mErr.Error(), "response payload is not JSON")
}

// VALIDATES: AC-3 -- Execute with unauthorized user returns auth error.
// PREVENTS: unauthorized command execution.
func TestEngineExecuteUnauthorized(t *testing.T) {
	eng := NewAPIEngine(fakeExecutor(), fakeCommands(), denyAllAuth(), nil)

	result, err := eng.Execute(t.Context(), &ExecuteRequest{Caller: CallerIdentity{Username: "readonly"}, Command: "daemon reload"})
	assert.ErrorIs(t, err, ErrUnauthorized)
	assert.Equal(t, StatusError, result.Status)
	assert.Contains(t, result.Error, plugin.UnauthorizedMessage)
}

// VALIDATES: AC-8 -- a caller marked ReadOnly runs a read command, and its write
// command is refused.
// PREVENTS: a write by a ReadOnly caller when the authorizer allows every command.
func TestEngineReadOnlyCallerDeniedWrite(t *testing.T) {
	eng := NewAPIEngine(fakeExecutor(), fakeCommands(), allowAllAuth(), nil)

	readResult, readErr := eng.Execute(t.Context(), &ExecuteRequest{Caller: CallerIdentity{Username: "api", ReadOnly: true}, Command: "bgp summary"})
	require.NoError(t, readErr)
	assert.Equal(t, StatusDone, readResult.Status)

	writeResult, writeErr := eng.Execute(t.Context(), &ExecuteRequest{Caller: CallerIdentity{Username: "api", ReadOnly: true}, Command: "daemon reload"})
	assert.ErrorIs(t, writeErr, ErrUnauthorized)
	assert.Equal(t, StatusError, writeResult.Status)
	assert.Contains(t, writeResult.Error, plugin.UnauthorizedMessage)
}

// TestExecutePipedReadOnlyCaller asks whether a chain can change the
// read-only verdict of a REST or gRPC caller (A-1, AC-28): a write command
// with a chain stays refused, on Execute and on Stream, and runs nothing; a
// read command with a chain is answered, and the executor receives the line
// whole, chain included, for the engine to apply it.
//
// Method: one engine over the fake declarations, an executor and a stream
// source that record what reached them.
//
// MUTATION: judge read-only on the whole line, or skip the check when the
// line holds a pipe; the piped write then reaches the executor.
func TestExecutePipedReadOnlyCaller(t *testing.T) {
	var executed []string
	executor := func(_ context.Context, _ CallerIdentity, command string) (*plugin.Response, error) {
		executed = append(executed, command)
		return plugin.NewResponse(StatusDone, plugin.RawJSON(`{"count":1}`)), nil
	}
	streamed := 0
	stream := func(_ context.Context, _ CallerIdentity, _ string) (<-chan string, func(), error) {
		streamed++
		events := make(chan string)
		close(events)
		return events, func() {}, nil
	}
	eng := NewAPIEngine(executor, fakeCommands(), allowAllAuth(), stream)
	caller := CallerIdentity{Username: "api", ReadOnly: true}

	writeResult, writeErr := eng.Execute(t.Context(), &ExecuteRequest{Caller: caller, Command: "daemon reload | count"})
	assert.ErrorIs(t, writeErr, ErrUnauthorized)
	assert.Equal(t, StatusError, writeResult.Status)
	assert.Contains(t, writeResult.Error, plugin.UnauthorizedMessage)

	_, _, streamErr := eng.Stream(t.Context(), &StreamRequest{Caller: caller, Command: "daemon reload | count"})
	assert.ErrorIs(t, streamErr, ErrUnauthorized)
	assert.Zero(t, streamed, "a refused piped write reached the stream source")
	assert.Empty(t, executed, "a refused piped write reached the executor")

	readResult, readErr := eng.Execute(t.Context(), &ExecuteRequest{Caller: caller, Command: "bgp summary | count"})
	require.NoError(t, readErr)
	assert.Equal(t, StatusDone, readResult.Status)
	assert.Equal(t, []string{"bgp summary | count"}, executed)
}

// VALIDATES: Execute propagates executor errors.
// PREVENTS: swallowed errors in dispatch path.
func TestEngineExecuteError(t *testing.T) {
	errExec := func(_ context.Context, _ CallerIdentity, _ string) (*plugin.Response, error) {
		return nil, errors.New("connection refused")
	}
	eng := NewAPIEngine(errExec, fakeCommands(), allowAllAuth(), nil)

	result, err := eng.Execute(t.Context(), &ExecuteRequest{Caller: CallerIdentity{Username: "admin"}, Command: "bgp summary"})
	require.Error(t, err)
	assert.Equal(t, StatusError, result.Status)
	assert.Equal(t, "connection refused", result.Error)
}

// TestEngineExecuteFailureKeepsItsAnswer asks what a REST or gRPC client is
// given of a command that answers and also fails.
//
// VALIDATES: the result holds the error, the data and the warnings of the
// command, and the action the transport owes after delivery still runs.
// PREVENTS: a partly completed command read as one that did nothing.
// MUTATION: build a new ExecResult from the error alone; every check after the
// error goes red.
func TestEngineExecuteFailureKeepsItsAnswer(t *testing.T) {
	failed := errors.New("one of two peers refused the route")
	delivered := false
	exec := func(_ context.Context, _ CallerIdentity, _ string) (*plugin.Response, error) {
		resp := &plugin.Response{Status: StatusDone, Data: plugin.Map{"announced": 1}, Warnings: []string{"warning: peer edge2 is down"}}
		resp.OnTransportComplete(func() { delivered = true })
		return resp, failed
	}
	eng := NewAPIEngine(exec, fakeCommands(), allowAllAuth(), nil)

	result, err := eng.Execute(t.Context(), &ExecuteRequest{Caller: CallerIdentity{Username: "admin"}, Command: "bgp summary"})
	require.ErrorIs(t, err, failed)
	assert.Equal(t, StatusError, result.Status)
	assert.Equal(t, failed.Error(), result.Error)
	assert.Equal(t, []string{"warning: peer edge2 is down"}, result.Warnings)
	data, mErr := json.Marshal(result.Data)
	require.NoError(t, mErr)
	assert.JSONEq(t, `{"announced":1}`, string(data))
	result.TransportComplete()
	assert.True(t, delivered, "the action owed after delivery is lost")
}

// VALIDATES: a caller the executor refuses is given the refusal alone.
// PREVENTS: a warning or a detail that describes what the caller may not read.
// MUTATION: drop the ErrUnauthorized case in Execute; the data comes back.
func TestEngineExecuteRefusedCallerGetsTheRefusalAlone(t *testing.T) {
	exec := func(_ context.Context, _ CallerIdentity, _ string) (*plugin.Response, error) {
		return &plugin.Response{Status: StatusError, Data: plugin.Map{"secret": true}, Warnings: []string{"warning: secret"}}, ErrUnauthorized
	}
	eng := NewAPIEngine(exec, fakeCommands(), allowAllAuth(), nil)

	result, err := eng.Execute(t.Context(), &ExecuteRequest{Caller: CallerIdentity{Username: "admin"}, Command: "bgp summary"})
	require.ErrorIs(t, err, ErrUnauthorized)
	assert.Nil(t, result.Data)
	assert.Empty(t, result.Warnings)
}

// VALIDATES: an operational error Response (Status=error, typed Data, no Error
// message, nil Go error -- e.g. as112 health {healthy:false}) reaches the API
// engine with its diagnostic Data intact, rather than being collapsed to a
// generic "unknown error" as the old marshal-to-string adapter did.
// PREVENTS: finding-3 regressing back to a lossy string flatten that drops the
// diagnostic payload on the REST/gRPC surface. Text surfaces still flatten such
// responses via plugin.ResponseJSON; only the API surface carries Data through.
func TestEngineExecuteErrorStatusPreservesData(t *testing.T) {
	exec := func(_ context.Context, _ CallerIdentity, _ string) (*plugin.Response, error) {
		return &plugin.Response{Status: StatusError, Data: plugin.Map{"healthy": false}}, nil
	}
	eng := NewAPIEngine(exec, fakeCommands(), allowAllAuth(), nil)

	result, err := eng.Execute(t.Context(), &ExecuteRequest{Caller: CallerIdentity{Username: "admin"}, Command: "bgp summary"})
	require.NoError(t, err)
	assert.Equal(t, StatusError, result.Status)
	assert.Equal(t, "", result.Error)
	data, mErr := json.Marshal(result.Data)
	require.NoError(t, mErr)
	assert.JSONEq(t, `{"healthy":false}`, string(data))
}

// VALIDATES: nil auth checker means allow all.
// PREVENTS: nil pointer on auth check.
func TestEngineExecuteNilAuth(t *testing.T) {
	eng := NewAPIEngine(fakeExecutor(), fakeCommands(), nil, nil)

	result, err := eng.Execute(t.Context(), &ExecuteRequest{Caller: CallerIdentity{Username: ""}, Command: "bgp summary"})
	require.NoError(t, err)
	assert.Equal(t, StatusDone, result.Status)
}

// fakeStream returns a StreamSource that sends N events then closes.
func fakeStream(events []string) StreamSource {
	return func(_ context.Context, _ CallerIdentity, _ string) (<-chan string, func(), error) {
		ch := make(chan string, len(events))
		for _, e := range events {
			ch <- e
		}
		close(ch)
		return ch, func() {}, nil
	}
}

// VALIDATES: AC-4 -- Engine.Stream returns channel that delivers BGP events.
// PREVENTS: streaming events lost or not delivered.
func TestEngineStream(t *testing.T) {
	events := []string{`{"type":"update","peer":"10.0.0.1"}`, `{"type":"update","peer":"10.0.0.2"}`}
	eng := NewAPIEngine(fakeExecutor(), fakeCommands(), allowAllAuth(), fakeStream(events))

	ch, cancel, err := eng.Stream(t.Context(), &StreamRequest{Caller: CallerIdentity{Username: "admin"}, Command: "bgp monitor"})
	require.NoError(t, err)
	defer cancel()

	var received []string
	for e := range ch {
		received = append(received, e)
	}
	assert.Equal(t, events, received)
}

// VALIDATES: Stream with unauthorized user returns error.
// PREVENTS: unauthorized streaming access.
func TestEngineStreamUnauthorized(t *testing.T) {
	eng := NewAPIEngine(fakeExecutor(), fakeCommands(), denyAllAuth(), fakeStream(nil))

	_, _, err := eng.Stream(t.Context(), &StreamRequest{Caller: CallerIdentity{Username: "nobody"}, Command: "bgp monitor"})
	assert.ErrorIs(t, err, ErrUnauthorized)
}

// VALIDATES: Stream with nil StreamSource returns error.
// PREVENTS: nil pointer when streaming not configured.
func TestEngineStreamNotSupported(t *testing.T) {
	eng := NewAPIEngine(fakeExecutor(), fakeCommands(), allowAllAuth(), nil)

	_, _, err := eng.Stream(t.Context(), &StreamRequest{Caller: CallerIdentity{Username: "admin"}, Command: "bgp monitor"})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "streaming not supported")
}
