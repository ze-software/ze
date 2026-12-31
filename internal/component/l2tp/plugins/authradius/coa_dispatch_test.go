// Design: docs/architecture/l2tp/bng-5-pppoe.md -- hub builtin CoA rate dispatch routing
// Related: register.go -- wrapCoACommandDispatch, formatPPPoERateCommandLine

package l2tpauthradius

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func TestQuoteCoACommandArgRoundTripsScanExecution(t *testing.T) {
	payload := `{"operation":"prepare","note":"a\\b\"c\nd\te|pipe"}`
	var line textbuf.Buffer
	line.Str("request pppoe rate source ")
	require.NoError(t, quoteCoACommandArg(&line, "127.0.0.1"))
	line.Str(" transaction ")
	require.NoError(t, quoteCoACommandArg(&line, payload))

	tokens, pipeAt, err := command.ScanExecution(line.String())
	require.NoError(t, err)
	require.Equal(t, -1, pipeAt)
	require.Equal(t, []string{
		"request", "pppoe", "rate",
		"source", "127.0.0.1",
		"transaction", payload,
	}, tokens)

	for _, bad := range []string{"a\x00b", "a\x1bb", "a\x7fb"} {
		var badBuf textbuf.Buffer
		require.Error(t, quoteCoACommandArg(&badBuf, bad))
	}
}

func TestWrapCoACommandDispatchRoutesBuiltinAndPluginOwners(t *testing.T) {
	var (
		gotLines []string
		gotArgs  []string
		gotPeers []string
	)
	dispatch := wrapCoACommandDispatch(
		func(_ context.Context, line string) (string, json.RawMessage, error) {
			gotLines = append(gotLines, line)
			return rpc.StatusDone, json.RawMessage(`{"token":"tok-pppoe"}`), nil
		},
		func(_ context.Context, command string, _ []string, peer string) (string, json.RawMessage, error) {
			gotArgs = append(gotArgs, command)
			gotPeers = append(gotPeers, peer)
			return rpc.StatusDone, json.RawMessage(`{"token":"tok-plugin"}`), nil
		},
	)

	payload := `{"operation":"prepare","upload-rate":5000}`
	status, data, err := dispatch(t.Context(), cmdRequestPPPoERate, []string{"transaction", payload}, "127.0.0.1")
	require.NoError(t, err)
	require.Equal(t, rpc.StatusDone, status)
	require.JSONEq(t, `{"token":"tok-pppoe"}`, string(data))

	status, _, err = dispatch(t.Context(), cmdRequestPPPoERate, []string{"transaction", payload}, "")
	require.NoError(t, err)
	require.Equal(t, rpc.StatusDone, status)

	status, _, err = dispatch(t.Context(), defaultCoARateCommand, []string{"transaction", payload}, "10.0.0.5")
	require.NoError(t, err)
	require.Equal(t, rpc.StatusDone, status)

	status, _, err = dispatch(t.Context(), "request class-of-service session", []string{"transaction", payload}, "10.0.0.6")
	require.NoError(t, err)
	require.Equal(t, rpc.StatusDone, status)

	require.Len(t, gotLines, 2)
	tokensWithPeer, pipeAt, err := command.ScanExecution(gotLines[0])
	require.NoError(t, err)
	require.Equal(t, -1, pipeAt)
	require.Equal(t, []string{"request", "pppoe", "rate", "source", "127.0.0.1", "transaction", payload}, tokensWithPeer)

	tokensNoPeer, pipeAt, err := command.ScanExecution(gotLines[1])
	require.NoError(t, err)
	require.Equal(t, -1, pipeAt)
	require.Equal(t, []string{"request", "pppoe", "rate", "transaction", payload}, tokensNoPeer)

	require.Equal(t, []string{defaultCoARateCommand, "request class-of-service session"}, gotArgs)
	require.Equal(t, []string{"10.0.0.5", "10.0.0.6"}, gotPeers)
}
