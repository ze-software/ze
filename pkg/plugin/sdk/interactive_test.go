package sdk

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestSessionChunksAreAcknowledgedInOrder proves that interactive session
// chunks are acknowledged strictly in order in both directions:
//   - engine->plugin input: chunk 2 is neither run nor acknowledged before
//     chunk 1's callback finishes.
//   - plugin->engine output: chunk 2 is NOT sent until chunk 1's
//     interactive-output RPC acknowledgment returns.
//
// VALIDATES: ordered, acknowledged chunk delivery on both socket (eventLoop)
// and DirectBridge transports without blocking the main callback loop.
// PREVENTS: out-of-order session bytes or unacknowledged flooding across the
// plugin connection.
func TestSessionChunksAreAcknowledgedInOrder(t *testing.T) {
	t.Parallel()

	t.Run("socket-transport", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		pluginConn, engineConn := net.Pipe()
		defer func() { _ = pluginConn.Close() }()
		defer func() { _ = engineConn.Close() }()

		p := NewWithConn("test-interactive", pluginConn)
		engineMux := rpc.NewMuxConn(rpc.NewConn(engineConn, engineConn))
		defer func() { _ = engineMux.Close() }()

		var (
			inputMu      sync.Mutex
			inputLog     []string
			eofSeen      bool
			chunk1Active = make(chan struct{})
			releaseChunk = make(chan struct{})
			sessReady    = make(chan *InteractiveSession, 1)
		)

		p.OnInteractiveOpen(func(_ context.Context, sess *InteractiveSession, req InteractiveRequest) (InteractiveLimits, error) {
			sess.OnInput(func(data []byte, eof bool) error {
				label := string(data)
				if label == "first" {
					close(chunk1Active)
					<-releaseChunk
				}
				inputMu.Lock()
				inputLog = append(inputLog, label)
				if eof {
					eofSeen = true
				}
				inputMu.Unlock()
				return nil
			})
			sessReady <- sess
			return InteractiveLimits{
				IdleTimeout:     60 * time.Second,
				AbsoluteTimeout: 120 * time.Second,
			}, nil
		})

		loopDone := make(chan error, 1)
		go func() {
			loopDone <- p.eventLoop(ctx)
		}()

		openRaw, err := engineMux.CallRPC(ctx, rpc.MethodInteractiveOpen, rpc.InteractiveOpenInput{
			SessionID: "s1",
			Command:   "test echo",
			Caller:    "admin",
			Surface:   "ssh",
		})
		require.NoError(t, err)
		var openOut rpc.InteractiveOpenOutput
		require.NoError(t, json.Unmarshal(openRaw, &openOut))
		assert.Equal(t, 60, openOut.IdleTimeoutSeconds)
		assert.Equal(t, 120, openOut.AbsoluteTimeoutSeconds)

		sess := <-sessReady

		// Engine->plugin direction: send chunk 1 and chunk 2 concurrently; chunk 2
		// must wait for chunk 1's handler to return before running or acking.
		firstAck := make(chan error, 1)
		secondAck := make(chan error, 1)
		encFirst, err := rpc.EncodeInteractiveChunk([]byte("first"))
		require.NoError(t, err)
		encSecond, err := rpc.EncodeInteractiveChunk([]byte("second"))
		require.NoError(t, err)

		go func() {
			_, callErr := engineMux.CallRPC(ctx, rpc.MethodInteractiveInput, rpc.InteractiveInputInput{
				SessionID: "s1",
				Data:      encFirst,
			})
			firstAck <- callErr
		}()

		<-chunk1Active

		go func() {
			_, callErr := engineMux.CallRPC(ctx, rpc.MethodInteractiveInput, rpc.InteractiveInputInput{
				SessionID: "s1",
				Data:      encSecond,
				EOF:       true,
			})
			secondAck <- callErr
		}()

		select {
		case ackErr := <-secondAck:
			t.Fatalf("second input chunk was answered before first chunk finished (answer error: %v)", ackErr)
		case <-time.After(50 * time.Millisecond):
		}

		close(releaseChunk)
		require.NoError(t, <-firstAck)
		require.NoError(t, <-secondAck)

		inputMu.Lock()
		assert.Equal(t, []string{"first", "second"}, inputLog)
		assert.True(t, eofSeen)
		inputMu.Unlock()

		// Plugin->engine direction: WriteOutput splits >16384 bytes into chunks
		// and does not send chunk 2 until chunk 1's RPC ack is written back.
		payload := make([]byte, rpc.InteractiveChunkMaxBytes+128)
		for i := range payload {
			payload[i] = byte('a' + (i % 26))
		}

		writeDone := make(chan error, 1)
		go func() {
			writeDone <- sess.WriteOutput("stdout", payload)
		}()

		req1 := <-engineMux.Requests()
		require.Equal(t, rpc.MethodInteractiveOutput, req1.Method)
		out1, err := rpc.DecodeInteractiveMessage[rpc.InteractiveOutputInput](req1.Params)
		require.NoError(t, err)
		raw1, err := rpc.DecodeInteractiveChunk(out1.Data, false)
		require.NoError(t, err)
		assert.Equal(t, payload[:rpc.InteractiveChunkMaxBytes], raw1)

		select {
		case req2 := <-engineMux.Requests():
			t.Fatalf("second output chunk %s arrived before first was acknowledged", req2.Method)
		case <-time.After(50 * time.Millisecond):
		}

		require.NoError(t, engineMux.SendOK(ctx, req1.ID))

		req2 := <-engineMux.Requests()
		require.Equal(t, rpc.MethodInteractiveOutput, req2.Method)
		out2, err := rpc.DecodeInteractiveMessage[rpc.InteractiveOutputInput](req2.Params)
		require.NoError(t, err)
		raw2, err := rpc.DecodeInteractiveChunk(out2.Data, false)
		require.NoError(t, err)
		assert.Equal(t, payload[rpc.InteractiveChunkMaxBytes:], raw2)

		require.NoError(t, engineMux.SendOK(ctx, req2.ID))
		require.NoError(t, <-writeDone)

		// Verify clean close stops the session worker.
		_, err = engineMux.CallRPC(ctx, rpc.MethodInteractiveClose, rpc.InteractiveCloseInput{
			SessionID: "s1",
			Reason:    "client-closed",
		})
		require.NoError(t, err)
		cancel()
		require.NoError(t, <-loopDone)
	})

	t.Run("bridge-transport", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		bridge := rpc.NewDirectBridge()
		clientConn, serverConn := net.Pipe()
		defer func() { _ = clientConn.Close() }()
		defer func() { _ = serverConn.Close() }()

		p := NewWithConn("test-interactive-bridge", rpc.NewBridgedConn(clientConn, bridge))

		var (
			inputMu      sync.Mutex
			inputLog     []string
			eofSeen      bool
			chunk1Active = make(chan struct{})
			releaseChunk = make(chan struct{})
			sessReady    = make(chan *InteractiveSession, 1)

			outMu        sync.Mutex
			outChunks    [][]byte
			out1Received = make(chan struct{})
			out2Received = make(chan struct{})
			releaseOut1  = make(chan struct{})
		)

		p.OnInteractiveOpen(func(_ context.Context, sess *InteractiveSession, _ InteractiveRequest) (InteractiveLimits, error) {
			sess.OnInput(func(data []byte, eof bool) error {
				label := string(data)
				if label == "first" {
					close(chunk1Active)
					<-releaseChunk
				}
				inputMu.Lock()
				inputLog = append(inputLog, label)
				if eof {
					eofSeen = true
				}
				inputMu.Unlock()
				return nil
			})
			sessReady <- sess
			return InteractiveLimits{
				IdleTimeout:     60 * time.Second,
				AbsoluteTimeout: 120 * time.Second,
			}, nil
		})

		bridge.SetInteractiveOutput(func(_ context.Context, input rpc.InteractiveOutputInput) error {
			raw, decErr := rpc.DecodeInteractiveChunk(input.Data, false)
			if decErr != nil {
				return decErr
			}
			outMu.Lock()
			idx := len(outChunks)
			outChunks = append(outChunks, raw)
			outMu.Unlock()
			switch idx {
			case 0:
				close(out1Received)
				<-releaseOut1
			case 1:
				close(out2Received)
			}
			return nil
		})

		p.activateBridge()
		defer bridge.CloseCallbacks()

		_, err := bridge.InteractiveOpen(ctx, rpc.InteractiveOpenInput{
			SessionID: "b1",
			Command:   "test echo",
			Caller:    "admin",
			Surface:   "grpc",
		})
		require.NoError(t, err)
		sess := <-sessReady

		encFirst, err := rpc.EncodeInteractiveChunk([]byte("first"))
		require.NoError(t, err)
		encSecond, err := rpc.EncodeInteractiveChunk([]byte("second"))
		require.NoError(t, err)

		firstAck := make(chan error, 1)
		secondAck := make(chan error, 1)
		go func() {
			firstAck <- bridge.InteractiveInput(ctx, rpc.InteractiveInputInput{
				SessionID: "b1",
				Data:      encFirst,
			})
		}()
		<-chunk1Active
		go func() {
			secondAck <- bridge.InteractiveInput(ctx, rpc.InteractiveInputInput{
				SessionID: "b1",
				Data:      encSecond,
				EOF:       true,
			})
		}()

		select {
		case ackErr := <-secondAck:
			t.Fatalf("second bridge input chunk completed before first finished (answer error: %v)", ackErr)
		case <-time.After(50 * time.Millisecond):
		}

		close(releaseChunk)
		require.NoError(t, <-firstAck)
		require.NoError(t, <-secondAck)

		inputMu.Lock()
		assert.Equal(t, []string{"first", "second"}, inputLog)
		assert.True(t, eofSeen)
		inputMu.Unlock()

		payload := bytes.Repeat([]byte{0x42}, rpc.InteractiveChunkMaxBytes+64)
		writeDone := make(chan error, 1)
		go func() {
			writeDone <- sess.WriteOutput("pty", payload)
		}()

		<-out1Received
		select {
		case <-out2Received:
			t.Fatal("second bridge output chunk was sent before first was acknowledged")
		case <-time.After(50 * time.Millisecond):
		}

		close(releaseOut1)
		require.NoError(t, <-writeDone)

		outMu.Lock()
		require.Len(t, outChunks, 2)
		assert.Equal(t, payload[:rpc.InteractiveChunkMaxBytes], outChunks[0])
		assert.Equal(t, payload[rpc.InteractiveChunkMaxBytes:], outChunks[1])
		outMu.Unlock()

		require.NoError(t, bridge.InteractiveClose(ctx, rpc.InteractiveCloseInput{
			SessionID: "b1",
			Reason:    "client-closed",
		}))
		p.stopInteractiveSessions()
	})
}

// TestBridgeInteractiveSessionSurvivesOpenCancel proves that canceling the
// per-RPC context passed to DirectBridge.InteractiveOpen after open returns
// does not cancel the long-lived interactive session context.
func TestBridgeInteractiveSessionSurvivesOpenCancel(t *testing.T) {
	t.Parallel()

	bridge := rpc.NewDirectBridge()
	clientConn, serverConn := net.Pipe()
	defer func() { _ = clientConn.Close() }()
	defer func() { _ = serverConn.Close() }()

	p := NewWithConn("test-bridge-lifetime", rpc.NewBridgedConn(clientConn, bridge))

	sessReady := make(chan *InteractiveSession, 1)
	var gotOut []byte
	bridge.SetInteractiveOutput(func(_ context.Context, input rpc.InteractiveOutputInput) error {
		raw, decErr := rpc.DecodeInteractiveChunk(input.Data, false)
		if decErr != nil {
			return decErr
		}
		gotOut = append(gotOut, raw...)
		return nil
	})
	p.OnInteractiveOpen(func(_ context.Context, sess *InteractiveSession, _ InteractiveRequest) (InteractiveLimits, error) {
		sessReady <- sess
		return InteractiveLimits{
			IdleTimeout:     60 * time.Second,
			AbsoluteTimeout: 120 * time.Second,
		}, nil
	})

	p.activateBridge()
	defer bridge.CloseCallbacks()
	defer p.stopInteractiveSessions()

	openCtx, cancelOpen := context.WithTimeout(context.Background(), 5*time.Second)
	_, err := bridge.InteractiveOpen(openCtx, rpc.InteractiveOpenInput{
		SessionID: "b-survive",
		Command:   "test echo",
		Caller:    "admin",
		Surface:   "ssh",
	})
	require.NoError(t, err)
	cancelOpen()

	sess := <-sessReady
	require.NoError(t, sess.Context().Err())
	require.NoError(t, sess.WriteOutput("pty", []byte("hello-after-open")))
	assert.Equal(t, []byte("hello-after-open"), gotOut)

	closeCtx, cancelClose := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelClose()
	require.NoError(t, bridge.InteractiveClose(closeCtx, rpc.InteractiveCloseInput{
		SessionID: "b-survive",
		Reason:    "client-closed",
	}))
}
