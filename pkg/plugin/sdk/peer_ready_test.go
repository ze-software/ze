package sdk

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestPeersWaitWithoutHandlerRefused proves the SDK does not start a plugin
// that holds peers back and cannot release them.
//
// VALIDATES: Run refuses before it sends Stage 1, naming the filter and the
// call that is missing. The engine end reads nothing, so a Run that sent
// anything would block until ctx ends and return another error.
// PREVENTS: every peer of the filter staying down with no cause in the plugin.
func TestPeersWaitWithoutHandlerRefused(t *testing.T) {
	t.Parallel()
	for _, filter := range []rpc.FilterDecl{
		{Name: "lists", Direction: rpc.FilterImport, PeersWait: true},
		{NamePattern: "lists", Direction: rpc.FilterImport, PeersWait: true},
	} {
		p, _ := newTestPair(t)
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		err := p.Run(ctx, &Registration{Filters: []rpc.FilterDecl{
			{Name: "plain", Direction: rpc.FilterImport}, filter,
		}})
		cancel()
		require.ErrorContains(t, err, `filter "lists" declares peers-wait`)
		require.ErrorContains(t, err, "OnPeerReady")
	}
}

// TestPeerReadyHandlerAnswersOverTheWire drives the callback over the pipe a
// forked plugin uses.
//
// VALIDATES: Stage 1 carries peers-wait, the handler reads the question as it
// was asked, and its answer returns. A nil answer and an answer Check refuses
// return an error.
// PREVENTS: a defective handler reaching the engine as an answer.
func TestPeerReadyHandlerAnswersOverTheWire(t *testing.T) {
	t.Parallel()
	p, engine := newTestPair(t)

	answers := map[string]*PeerReadyOutput{
		"ready": {Answer: PeerReadyStart},
		"wait":  {Answer: PeerReadyWait, Reason: "no list", Fix: "fetch it"},
		"bare":  {Answer: PeerReadyWait},
	}
	asked := make(chan PeerReadyInput, 4)
	p.OnPeerReady(func(input *PeerReadyInput) *PeerReadyOutput {
		asked <- *input
		return answers[input.Peer]
	})

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	go func() {
		_ = p.Run(ctx, &Registration{Filters: []rpc.FilterDecl{
			{Name: "lists", Direction: rpc.FilterImport, PeersWait: true},
		}})
	}()

	req := readEngineRequest(t, ctx, engine.mux)
	var declared rpc.DeclareRegistrationInput
	require.NoError(t, json.Unmarshal(req.Params, &declared))
	require.Len(t, declared.Filters, 1)
	assert.True(t, declared.Filters[0].PeersWait)
	require.NoError(t, engine.mux.SendResult(ctx, req.ID, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion}))
	completeStartupFromStage2(t, ctx, engine)

	question := PeerReadyInput{Peer: "wait", Group: "ix", Address: "192.0.2.1", RemoteAS: 65001, Filters: []string{"lists"}}
	result, err := engine.mux.CallRPC(ctx, rpc.MethodPeerReady, question)
	require.NoError(t, err)
	assert.JSONEq(t, `{"answer":"wait","reason":"no list","fix":"fetch it"}`, string(result))
	assert.Equal(t, question, <-asked)

	question.Peer = "ready"
	result, err = engine.mux.CallRPC(ctx, rpc.MethodPeerReady, question)
	require.NoError(t, err)
	assert.JSONEq(t, `{"answer":"ready"}`, string(result))

	question.Peer = "bare"
	_, err = engine.mux.CallRPC(ctx, rpc.MethodPeerReady, question)
	require.ErrorContains(t, err, "its reason is missing")

	question.Peer = "unknown to the handler"
	_, err = engine.mux.CallRPC(ctx, rpc.MethodPeerReady, question)
	require.ErrorContains(t, err, "returned no answer")
}
