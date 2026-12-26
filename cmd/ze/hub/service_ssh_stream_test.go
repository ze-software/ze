//go:build ze_web && ze_bgp && ze_ssh

// Design: docs/architecture/api/commands.md -- the SSH exec stream accounts and authorizes the line as read.

package hub

import (
	"bytes"
	"context"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	zessh "github.com/ze-software/ze/internal/component/ssh"
)

// recordingStreamPolicy allows every command and records what it judged.
type recordingStreamPolicy struct{ judged []string }

func (p *recordingStreamPolicy) Authorize(_, _, command string, _ bool) bool {
	p.judged = append(p.judged, command)
	return true
}

// TestSSHExecStreamAccountsAndAuthorizesLineAsRead asks whether the daemon's
// SSH exec stream executor accounts and authorizes the line as read, its
// chain included, and hands the monitor its declared operations while the
// residual chain runs over the events (AC-35). This monitor is no command of
// the dispatcher, so the line as read is the line as typed.
//
// Method: the real executor (sshStreamingExecutorFactory) over a monitor that
// declares `only`, with an accounting hook and a recording authorizer.
// Red before: execMiddleware sent the command part, so neither record held
// the chain, and the lookup handed no declared operation.
func TestSSHExecStreamAccountsAndAuthorizesLineAsRead(t *testing.T) {
	const prefix = "monitor test ssh-exec-typed-line"
	const line = prefix + " alpha | only up | json"
	withModelFreeText(t, prefix)
	var handed command.ValidatedArgs
	plugindispatch.RegisterStreamingHandler(prefix, plugindispatch.OneShotStreamingOnly,
		func(_ context.Context, _ plugindispatch.Runtime, output io.Writer, _ string, args command.ValidatedArgs) error {
			handed = args
			_, err := io.WriteString(output, "{\"state\":\"up\"}\n")
			return err
		})
	t.Cleanup(func() { plugindispatch.UnregisterStreamingHandler(prefix) })
	t.Cleanup(command.EmptyPipeFiltersForTest())
	command.RegisterPipeFilters([]string{prefix},
		command.PipeFilter{Name: "only", Description: "Keep the events of one state", Argument: command.ArgText})

	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	t.Cleanup(server.Stop)
	require.NoError(t, server.StartWithContext(t.Context()))
	accounting := &webStreamAccounting{}
	server.Dispatcher().SetAccountingHook(accounting)
	policy := &recordingStreamPolicy{}

	executor := sshStreamingExecutorFactory(server, server.Dispatcher())("alice", "192.0.2.25:1234", policy)
	var output bytes.Buffer
	require.NoError(t, executor(t.Context(), &output, zessh.StreamRequest{Line: line, Rendering: command.StreamRenderingTerminal}))

	assert.Equal(t, []string{"alice|192.0.2.25:1234|" + line}, accounting.starts, "the accounting record lost the chain")
	require.NotEmpty(t, policy.judged, "the authorizer was never asked")
	assert.True(t, strings.Contains(policy.judged[0], "only"), "the authorizer judged %q, without the chain", policy.judged[0])
	assert.Equal(t, []string{"alpha"}, handed.Tokens())
	want := []command.PipeOperation{{Name: "only", Args: []string{"up"}}}
	assert.True(t, slices.EqualFunc(want, handed.PipeOperations(), sameStreamPipeOperation),
		"declared list = %+v, want %+v", handed.PipeOperations(), want)
	// The declared `only up` shaped the event, so the `| json` answer names it
	// under "pipe", as the one-shot route answers the same line.
	assert.Equal(t,
		"{\n  \"pipe\": [\n    {\n      \"arg\": \"up\",\n      \"op\": \"only\"\n    }\n  ],\n  \"state\": \"up\"\n}\n",
		output.String(), "the residual `| json` was not applied with the chain's metadata")
	_, oneShot, msg := command.ProcessPipesDefaultFormatChecked(line, "")
	require.Empty(t, msg, "the one-shot route refused the line")
	assert.Equal(t, oneShot("{\"state\":\"up\"}")+"\n", output.String(), "the stream and one-shot routes disagree")
}

// TestSSHExecStreamAccountsTheRewrittenLine asks whether the SSH exec stream
// executor accounts and authorizes the line the stream runs when the read
// rewrote it: a view word typed after a monitor the dispatcher holds is
// accounted, authorized and run as its pipe stage, as Dispatch accounts a
// one-shot line, and a line the read refuses is accounted as typed, never
// authorized, and opens no stream.
//
// Method: the real executor over canonicalStreamFixture, with a recording
// authorizer, typing `<monitor> brief-rows` and `<monitor> | limit plugin
// bad_name`.
// Red before: the executor accounted and authorized the typed line, so the
// records held `<monitor> brief-rows` while the stream ran `<monitor> |
// brief-rows`.
func TestSSHExecStreamAccountsTheRewrittenLine(t *testing.T) {
	const prefix = "monitor test ssh-exec-line-as-read"
	server, accounting, handed := canonicalStreamFixture(t, prefix)
	policy := &lineRecordingPolicy{}
	executor := sshStreamingExecutorFactory(server, server.Dispatcher())("alice", "192.0.2.25:1234", policy)

	var output bytes.Buffer
	require.NoError(t, executor(t.Context(), &output,
		zessh.StreamRequest{Line: prefix + " brief-rows", Rendering: command.StreamRenderingTerminal}))
	assert.Equal(t, []string{"alice|192.0.2.25:1234|" + prefix + " | brief-rows"}, accounting.starts,
		"the accounting record is not the line the stream ran")
	require.Len(t, policy.judged, 1, "the authorizer was not asked once")
	assert.Contains(t, policy.judged[0], "| brief-rows", "the authorizer judged the typed line")
	args := <-handed
	assert.Empty(t, args.Tokens(), "the view word reached the monitor as an argument")
	want := []command.PipeOperation{{Name: "brief-rows"}}
	assert.True(t, slices.EqualFunc(want, args.PipeOperations(), sameStreamPipeOperation),
		"declared list = %+v, want %+v", args.PipeOperations(), want)

	const refused = prefix + " | limit plugin bad_name"
	require.Error(t, executor(t.Context(), &output,
		zessh.StreamRequest{Line: refused, Rendering: command.StreamRenderingTerminal}),
		"a value the key's kind refuses opened the stream")
	assert.Equal(t, "alice|192.0.2.25:1234|"+refused, accounting.starts[len(accounting.starts)-1],
		"a refused line is not accounted as typed")
	assert.Len(t, policy.judged, 1, "a line the read refused was authorized")
	assert.Empty(t, handed, "the monitor ran for a refused line")
}
