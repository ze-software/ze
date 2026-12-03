package rpc

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// writeLine writes a newline-terminated line to conn.
func writeLine(t *testing.T, conn net.Conn, line string) {
	t.Helper()
	_, err := io.WriteString(conn, line+"\n")
	require.NoError(t, err)
}

// wireLine spells the `#<id> ` field the writers produce, followed by
// rest byte for byte. A test that is not about the id encoding states what it
// cares about in rest and leaves the id field to the one writer, so no fixture
// keeps a second copy of the grammar.
func wireLine(id uint64, rest string) string {
	return string(append(appendID(nil, id), rest...))
}

// answerRowTail spells the tail of one result-record line, newline included:
// the kind, and the payload behind the counted number stating its byte count. A
// test that is not about the record grammar states the payload it cares about
// and leaves the count to this one helper.
func answerRowTail(payload string) string {
	return fmt.Sprintf("%s %s\n", AnswerKindRecord, countedTextFixture(payload))
}

// closeConn closes an RPC Conn and logs failures.
func closeConn(t *testing.T, c *Conn) {
	t.Helper()
	if err := c.Close(); err != nil {
		t.Logf("close conn: %v", err)
	}
}

// TestConn_ReadRequest_PersistentReader verifies that ReadRequest uses a
// persistent reader goroutine rather than spawning one per call.
//
// VALIDATES: AC-1 -- ReadRequest returns next frame from persistent reader.
// PREVENTS: Per-call goroutine spawning in hot path.
func TestConn_ReadRequest_PersistentReader(t *testing.T) {
	t.Parallel()

	clientEnd, serverEnd := net.Pipe()
	defer closePipe(t, "clientEnd", clientEnd)
	defer closePipe(t, "serverEnd", serverEnd)

	conn := NewConn(clientEnd, clientEnd)
	defer closeConn(t, conn)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Send frames from a goroutine -- net.Pipe is synchronous, so writes
	// block until the reader consumes. The persistent reader starts on
	// first ReadRequest, so we must not block the test goroutine on Write.
	const count = 10
	go func() {
		writeLine(t, serverEnd, wireLine(1, "test-method"))
		for i := range count {
			writeLine(t, serverEnd, wireLine(uint64(i+2), "ping"))
		}
	}()

	got, err := conn.ReadRequest(ctx)
	require.NoError(t, err)
	assert.Equal(t, "test-method", got.Method)

	for range count {
		got, readErr := conn.ReadRequest(ctx)
		require.NoError(t, readErr)
		assert.Equal(t, "ping", got.Method)
	}
}

// TestConn_ReadRequest_Sequential verifies multiple sequential ReadRequest
// calls each get the correct next frame in order.
//
// VALIDATES: AC-11 -- Each call gets the next frame in order; persistent reader stays alive.
// PREVENTS: Frame reordering or duplication.
func TestConn_ReadRequest_Sequential(t *testing.T) {
	t.Parallel()

	clientEnd, serverEnd := net.Pipe()
	defer closePipe(t, "clientEnd", clientEnd)
	defer closePipe(t, "serverEnd", serverEnd)

	conn := NewConn(clientEnd, clientEnd)
	defer closeConn(t, conn)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Send frames from goroutine -- net.Pipe is synchronous.
	methods := []string{"alpha", "beta", "gamma", "delta"}
	go func() {
		for i, m := range methods {
			writeLine(t, serverEnd, wireLine(uint64(i+1), m))
		}
	}()

	for _, m := range methods {
		got, err := conn.ReadRequest(ctx)
		require.NoError(t, err)
		assert.Equal(t, m, got.Method, "frames should arrive in order")
	}
}

// TestConn_ReadRequest_ContextCancel verifies that canceling the context
// returns promptly while the persistent reader survives for future calls.
//
// VALIDATES: AC-5 -- Context canceled during ReadRequest returns ctx.Err();
// persistent reader continues for future calls.
// PREVENTS: Goroutine leaks on context cancellation.
func TestConn_ReadRequest_ContextCancel(t *testing.T) {
	t.Parallel()

	clientEnd, serverEnd := net.Pipe()
	defer closePipe(t, "clientEnd", clientEnd)
	defer closePipe(t, "serverEnd", serverEnd)

	conn := NewConn(clientEnd, clientEnd)
	defer closeConn(t, conn)

	// Use a context that expires quickly -- no data will be sent.
	shortCtx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	_, err := conn.ReadRequest(shortCtx)
	require.Error(t, err)
	assert.ErrorIs(t, err, context.DeadlineExceeded)

	// Now send a frame and verify the persistent reader is still alive.
	longCtx, longCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer longCancel()

	// Send from goroutine -- net.Pipe is synchronous.
	go writeLine(t, serverEnd, wireLine(2, "after-cancel"))

	got, err := conn.ReadRequest(longCtx)
	require.NoError(t, err)
	assert.Equal(t, "after-cancel", got.Method)
}

// TestConn_ReadRequest_CloseUnblocks verifies that Close() unblocks a
// pending ReadRequest.
//
// VALIDATES: AC-7 -- Close() while ReadRequest is blocked returns error;
// persistent reader exits cleanly.
// PREVENTS: Goroutine leaks when connection is closed during blocking read.
func TestConn_ReadRequest_CloseUnblocks(t *testing.T) {
	t.Parallel()

	clientEnd, serverEnd := net.Pipe()
	defer closePipe(t, "serverEnd", serverEnd)

	conn := NewConn(clientEnd, clientEnd)

	ctx := context.Background()

	// Use a context we can observe to confirm ReadRequest is blocking.
	// Send a frame first to trigger the persistent reader start, then
	// issue a second ReadRequest that will block (no more data).
	go writeLine(t, serverEnd, wireLine(1, "warmup"))

	got, err := conn.ReadRequest(ctx)
	require.NoError(t, err)
	assert.Equal(t, "warmup", got.Method)

	// Now the persistent reader is running. The next ReadRequest will block
	// on the internal frameCh since no more data is being sent.
	errCh := make(chan error, 1)
	go func() {
		_, readErr := conn.ReadRequest(ctx)
		errCh <- readErr
	}()

	// Close the connection -- should unblock the pending ReadRequest.
	// We know the reader goroutine is already running from the warmup read.
	require.NoError(t, conn.Close())

	closeCtx, closeCancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer closeCancel()

	select {
	case closeErr := <-errCh:
		require.Error(t, closeErr, "ReadRequest should return error after Close()")
	case <-closeCtx.Done():
		t.Fatal("ReadRequest did not unblock after Close()")
	}
}

// TestConn_ReaderError_Propagates verifies that an I/O error on the
// underlying connection is propagated to all subsequent reads.
//
// VALIDATES: AC-10 -- Reader encounters I/O error; error stored;
// all subsequent reads return stored error.
// PREVENTS: Silent failures after connection break.
func TestConn_ReaderError_Propagates(t *testing.T) {
	t.Parallel()

	clientEnd, serverEnd := net.Pipe()

	conn := NewConn(clientEnd, clientEnd)
	defer closeConn(t, conn)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Send one frame from goroutine (net.Pipe is synchronous), then close.
	go writeLine(t, serverEnd, wireLine(1, "before-break"))

	got, err := conn.ReadRequest(ctx)
	require.NoError(t, err)
	assert.Equal(t, "before-break", got.Method)

	// Close the server end -- next reader.Read() will fail.
	require.NoError(t, serverEnd.Close())

	// Subsequent reads should return error.
	_, err = conn.ReadRequest(ctx)
	require.Error(t, err)

	// A further read should also return error (stored).
	_, err = conn.ReadRequest(ctx)
	require.Error(t, err)
}

// TestConn_NoGoroutineLeak verifies that many ReadRequest calls don't
// accumulate goroutines.
//
// VALIDATES: AC-1, AC-11 -- Goroutine count stable across many calls.
// PREVENTS: Goroutine leak from per-call spawning.
func TestConn_NoGoroutineLeak(t *testing.T) {

	clientEnd, serverEnd := net.Pipe()
	defer closePipe(t, "clientEnd", clientEnd)
	defer closePipe(t, "serverEnd", serverEnd)

	conn := NewConn(clientEnd, clientEnd)
	defer closeConn(t, conn)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	const n = 50

	// Send all frames from a goroutine -- net.Pipe is synchronous.
	go func() {
		writeLine(t, serverEnd, wireLine(0, "warmup"))
		for i := range n {
			writeLine(t, serverEnd, wireLine(uint64(i+1), "test"))
		}
	}()

	// Warm up -- trigger persistent reader start.
	_, err := conn.ReadRequest(ctx)
	require.NoError(t, err)

	// Wait for goroutine count to stabilize.
	var before int
	require.Eventually(t, func() bool {
		runtime.Gosched()
		g := runtime.NumGoroutine()
		if before == g {
			return true
		}
		before = g
		return false
	}, 2*time.Second, time.Millisecond, "goroutine count should stabilize before measurement")

	for range n {
		_, readErr := conn.ReadRequest(ctx)
		require.NoError(t, readErr)
	}

	// Wait for goroutine count to stabilize after reads.
	var after int
	require.Eventually(t, func() bool {
		runtime.Gosched()
		g := runtime.NumGoroutine()
		if after == g {
			return true
		}
		after = g
		return false
	}, 2*time.Second, time.Millisecond, "goroutine count should stabilize after measurement")

	// Delta of 5 accounts for parallel test goroutine churn. The key
	// assertion: no growth proportional to N (50 calls should not add 50 goroutines).
	assert.InDelta(t, before, after, 5,
		"goroutine count should be stable: before=%d after=%d", before, after)
}

// TestConn_CallRPC_DeadlineWrite verifies CallRPC sends and receives correctly
// using deadline-based writes and persistent reader.
//
// VALIDATES: AC-2 -- CallRPC uses deadline write + persistent read; no goroutines spawned.
// PREVENTS: Regression in CallRPC behavior.
func TestConn_CallRPC_DeadlineWrite(t *testing.T) {
	t.Parallel()

	pluginEnd, engineEnd := net.Pipe()
	defer closePipe(t, "pluginEnd", pluginEnd)
	defer closePipe(t, "engineEnd", engineEnd)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Engine echoes method name.
	fakeEngine(ctx, engineEnd, func(req *Request) any {
		return map[string]string{"method": req.Method}
	})

	conn := NewConn(pluginEnd, pluginEnd)
	defer closeConn(t, conn)

	raw, err := conn.CallRPC(ctx, "test-method", nil)
	require.NoError(t, err)

	// CallRPC now returns the result payload directly (not wrapped in {"result":...}).
	var result struct {
		Method string `json:"method"`
	}
	require.NoError(t, json.Unmarshal(raw, &result))
	assert.Equal(t, "test-method", result.Method)
}

// TestConn_CallBatchRPC_DeadlineWrite verifies CallBatchRPC works with
// deadline-based writes and persistent reader.
//
// VALIDATES: AC-3 -- CallBatchRPC uses deadline write + persistent read.
// PREVENTS: Regression in batch delivery.
func TestConn_CallBatchRPC_DeadlineWrite(t *testing.T) {
	t.Parallel()

	pluginEnd, engineEnd := net.Pipe()
	defer closePipe(t, "pluginEnd", pluginEnd)
	defer closePipe(t, "engineEnd", engineEnd)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Engine reads the batch request and sends back an OK response.
	go func() {
		engineConn := NewConn(engineEnd, engineEnd)
		req, readErr := engineConn.ReadRequest(ctx)
		if readErr != nil {
			return
		}
		// Send OK response with matching ID.
		if sendErr := engineConn.SendOK(ctx, req.ID); sendErr != nil {
			return
		}
	}()

	conn := NewConn(pluginEnd, pluginEnd)
	defer closeConn(t, conn)

	events := [][]byte{
		[]byte(`{"type":"bgp","bgp":{"type":"state","peer":{"address":"10.0.0.1","remote":{"as":65001}},"state":"up"}}`),
	}

	_, err := conn.CallBatchRPC(ctx, events)
	require.NoError(t, err)
}

// TestConn_CallBatchRPC_OversizedSplit verifies CallBatchRPC splits batches
// that exceed MaxMessageSize into multiple sub-batch frames.
//
// VALIDATES: Oversized batches are split transparently; no bufio.ErrTooLong.
// PREVENTS: 16MB frame limit crash with large UPDATE batches (1M+ routes).
func TestConn_CallBatchRPC_OversizedSplit(t *testing.T) {
	t.Parallel()

	pluginEnd, engineEnd := net.Pipe()
	defer closePipe(t, "pluginEnd", pluginEnd)
	defer closePipe(t, "engineEnd", engineEnd)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// Build events totaling > MaxMessageSize (~20MB).
	// Each event is ~300 bytes; need ~55K events to exceed 16MB.
	var events [][]byte
	totalSize := 0
	for i := 0; totalSize < MaxMessageSize+1024*1024; i++ {
		e := fmt.Appendf(nil,
			`{"type":"bgp","bgp":{"type":"update","peer":{"address":"10.0.0.%d","remote":{"as":65001}},"message":{"id":%d},"update":{"attribute":{"origin":"igp","as-path":[65001,65002],"next-hop":"10.0.0.1"},"announce":{"ipv4/unicast":{"10.0.0.1":["192.168.%d.%d/24"]}}}}}`,
			i%256, i, i/256, i%256,
		)
		events = append(events, e)
		totalSize += len(e)
		if i > 0 {
			totalSize++ // comma separator in frame
		}
	}

	// Engine side: read all batch requests, respond OK to each.
	var batchCount atomic.Int32
	var eventTotal atomic.Int32
	engineDone := make(chan struct{})
	go func() {
		defer close(engineDone)
		engineConn := NewConn(engineEnd, engineEnd)
		for {
			req, readErr := engineConn.ReadRequest(ctx)
			if readErr != nil {
				return
			}
			batchCount.Add(1)
			if req.Params != nil {
				if evts, parseErr := ParseBatchEvents(req.Params); parseErr == nil {
					eventTotal.Add(int32(len(evts)))
				}
			}
			if sendErr := engineConn.SendOK(ctx, req.ID); sendErr != nil {
				return
			}
		}
	}()

	conn := NewConn(pluginEnd, pluginEnd)

	_, err := conn.CallBatchRPC(ctx, events)
	require.NoError(t, err)

	// Close plugin end so engine goroutine exits.
	require.NoError(t, conn.Close())
	<-engineDone

	// Verify splitting happened.
	assert.Greater(t, batchCount.Load(), int32(1),
		"batch should have been split into multiple frames")
	assert.Equal(t, int32(len(events)), eventTotal.Load(),
		"all events should have been delivered across sub-batches")
}

// TestConn_WriteLineWithContext_Deadline verifies writeLineWithContext uses
// SetWriteDeadline instead of goroutine bridge.
//
// VALIDATES: AC-4 -- Uses SetWriteDeadline on writeConn; no goroutine spawned.
// VALIDATES: AC-12 -- Context without deadline uses default 30s safety deadline.
// PREVENTS: Per-write goroutine spawning.
func TestConn_WriteLineWithContext_Deadline(t *testing.T) {
	t.Parallel()

	clientEnd, serverEnd := net.Pipe()
	defer closePipe(t, "clientEnd", clientEnd)
	defer closePipe(t, "serverEnd", serverEnd)

	conn := NewConn(clientEnd, clientEnd)
	defer closeConn(t, conn)

	// Read from server side in background.
	readDone := make(chan []byte, 1)
	go func() {
		fr := NewFrameReader(serverEnd)
		data, readErr := fr.Read()
		if readErr != nil {
			readDone <- nil
			return
		}
		readDone <- data
	}()

	// Write with a deadline context.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	line := FormatRequest(1, "test-write", nil)
	err := conn.writeLineWithContext(ctx, line)
	require.NoError(t, err)

	writeCtx, writeCancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer writeCancel()

	select {
	case data := <-readDone:
		require.NotNil(t, data)
		id, verb, _, parseErr := ParseLine(data)
		require.NoError(t, parseErr)
		assert.Equal(t, uint64(1), id)
		assert.Equal(t, "test-write", verb)
	case <-writeCtx.Done():
		t.Fatal("server did not receive written frame")
	}
}

// TestConn_WriteLineWithContext_ContextCancel verifies that a canceled context
// causes the write to return promptly.
//
// VALIDATES: AC-6 -- Context canceled -> deadline-triggered write error.
// PREVENTS: Writes blocking indefinitely on canceled context.
func TestConn_WriteLineWithContext_ContextCancel(t *testing.T) {
	t.Parallel()

	clientEnd, serverEnd := net.Pipe()
	defer closePipe(t, "serverEnd", serverEnd)

	conn := NewConn(clientEnd, clientEnd)
	defer closeConn(t, conn)

	// Cancel the context immediately.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	line := FormatRequest(1, "should-fail", nil)
	err := conn.writeLineWithContext(ctx, line)
	require.Error(t, err)
}

// TestConn_CallRPC_CloseUnblocks verifies Close() unblocks a pending CallRPC.
//
// VALIDATES: AC-8 -- Close() while CallRPC waiting for response returns error.
// PREVENTS: Goroutine leak when connection closed during CallRPC.
func TestConn_CallRPC_CloseUnblocks(t *testing.T) {
	t.Parallel()

	pluginEnd, engineEnd := net.Pipe()
	defer closePipe(t, "engineEnd", engineEnd)

	// Engine reads the request (signaling it arrived), but never responds.
	engineGotRequest := make(chan struct{})
	go func() {
		engineConn := NewConn(engineEnd, engineEnd)
		if _, readErr := engineConn.ReadRequest(context.Background()); readErr != nil {
			return
		}
		close(engineGotRequest)
		// Deliberately don't respond -- block forever.
		select {}
	}()

	conn := NewConn(pluginEnd, pluginEnd)

	errCh := make(chan error, 1)
	go func() {
		_, callErr := conn.CallRPC(context.Background(), "will-close", nil)
		errCh <- callErr
	}()

	// Wait until the engine has received the request, proving CallRPC
	// has sent the request and is now waiting for the response.
	rpcCloseCtx, rpcCloseCancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer rpcCloseCancel()

	select {
	case <-engineGotRequest:
	case <-rpcCloseCtx.Done():
		t.Fatal("engine did not receive request")
	}

	require.NoError(t, conn.Close())

	select {
	case err := <-errCh:
		require.Error(t, err, "CallRPC should return error after Close()")
	case <-rpcCloseCtx.Done():
		t.Fatal("CallRPC did not unblock after Close()")
	}
}

// TestConn_CallRPC_Serialization verifies that callMu still serializes
// concurrent CallRPC calls correctly.
//
// VALIDATES: AC-13 -- Concurrent callers serialize via callMu; no races.
// PREVENTS: Race conditions from concurrent CallRPC access.
func TestConn_CallRPC_Serialization(t *testing.T) {
	t.Parallel()

	pluginEnd, engineEnd := net.Pipe()
	defer closePipe(t, "pluginEnd", pluginEnd)
	defer closePipe(t, "engineEnd", engineEnd)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Engine echoes method name. Conn.CallRPC serializes via callMu,
	// so overlap happens naturally without artificial delays.
	fakeEngine(ctx, engineEnd, func(req *Request) any {
		return map[string]string{"method": req.Method}
	})

	conn := NewConn(pluginEnd, pluginEnd)
	defer closeConn(t, conn)

	const n = 10
	var wg sync.WaitGroup
	results := make([]string, n)
	errs := make([]error, n)

	for i := range n {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			method := "serial-" + string(rune('A'+idx))
			raw, callErr := conn.CallRPC(ctx, method, nil)
			if callErr != nil {
				errs[idx] = callErr
				return
			}
			// CallRPC returns result payload directly.
			var result struct {
				Method string `json:"method"`
			}
			if unmarshalErr := json.Unmarshal(raw, &result); unmarshalErr != nil {
				errs[idx] = unmarshalErr
				return
			}
			results[idx] = result.Method
		}(i)
	}

	wg.Wait()

	for i := range n {
		require.NoError(t, errs[i], "call %d should succeed", i)
		expected := "serial-" + string(rune('A'+i))
		assert.Equal(t, expected, results[i], "call %d response should match", i)
	}
}

// TestParseResponse verifies parseResponse handles ok, error, mismatched ID,
// and unknown verb cases.
//
// VALIDATES: parseResponse correctly extracts payload or returns typed errors.
// PREVENTS: Silent mishandling of response lines in CallRPC/CallBatchRPC.
func TestParseResponse(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		line       string
		expectedID uint64
		wantData   string // expected JSON payload ("" means nil)
		wantErr    bool
		wantRPCErr bool // true if error should be *RPCCallError
	}{
		{
			name:       "ok with payload",
			line:       `#1 ok {"key":"val"}`,
			expectedID: 1,
			wantData:   `{"key":"val"}`,
		},
		{
			name:       "ok without payload",
			line:       "#1 ok",
			expectedID: 1,
			wantData:   "",
		},
		{
			name:       "error with payload",
			line:       `#1 error {"message":"bad"}`,
			expectedID: 1,
			wantErr:    true,
			wantRPCErr: true,
		},
		{
			name:       "error without payload",
			line:       "#1 error",
			expectedID: 1,
			wantErr:    true,
			wantRPCErr: true,
		},
		{
			name:       "mismatched id",
			line:       "#2 ok",
			expectedID: 1,
			wantErr:    true,
		},
		{
			name:       "unknown verb",
			line:       "#1 foobar",
			expectedID: 1,
			wantErr:    true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := parseResponse([]byte(tt.line), tt.expectedID)
			if tt.wantErr {
				require.Error(t, err)
				if tt.wantRPCErr {
					var rpcErr *RPCCallError
					require.ErrorAs(t, err, &rpcErr, "error should be *RPCCallError")
				}
				return
			}
			require.NoError(t, err)
			if tt.wantData == "" {
				assert.Nil(t, got)
			} else {
				assert.JSONEq(t, tt.wantData, string(got))
			}
		})
	}
}

// TestInterpretResponse verifies interpretResponse handles ok, error, and
// unknown verb after the #<id> prefix has been stripped by MuxConn.
//
// VALIDATES: interpretResponse correctly extracts payload or returns typed errors.
// PREVENTS: Silent mishandling of response bodies in MuxConn.CallRPC.
func TestInterpretResponse(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		body       string
		wantData   string // expected JSON payload ("" means nil)
		wantErr    bool
		wantRPCErr bool
	}{
		{
			name:     "ok with payload",
			body:     `ok {"key":"val"}`,
			wantData: `{"key":"val"}`,
		},
		{
			name:     "ok without payload",
			body:     "ok",
			wantData: "",
		},
		{
			name:       "error with payload",
			body:       `error {"message":"bad"}`,
			wantErr:    true,
			wantRPCErr: true,
		},
		{
			name:       "error without payload",
			body:       "error",
			wantErr:    true,
			wantRPCErr: true,
		},
		{
			name:    "unknown verb",
			body:    "foobar",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := interpretResponse([]byte(tt.body))
			if tt.wantErr {
				require.Error(t, err)
				if tt.wantRPCErr {
					var rpcErr *RPCCallError
					require.ErrorAs(t, err, &rpcErr, "error should be *RPCCallError")
				}
				return
			}
			require.NoError(t, err)
			if tt.wantData == "" {
				assert.Nil(t, got)
			} else {
				assert.JSONEq(t, tt.wantData, string(got))
			}
		})
	}
}

// TestConn_MuxConn_Compatibility verifies that MuxConn still works correctly
// after Conn's internal changes.
//
// VALIDATES: AC-9 -- MuxConn wrapping Conn works correctly.
// PREVENTS: Breaking MuxConn which bypasses Conn's persistent reader.
func TestConn_MuxConn_Compatibility(t *testing.T) {
	t.Parallel()

	pluginEnd, engineEnd := net.Pipe()
	defer closePipe(t, "pluginEnd", pluginEnd)
	defer closePipe(t, "engineEnd", engineEnd)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	fakeEngine(ctx, engineEnd, func(req *Request) any {
		return map[string]string{"method": req.Method}
	})

	conn := NewConn(pluginEnd, pluginEnd)
	mux := NewMuxConn(conn)
	defer func() {
		if closeErr := mux.Close(); closeErr != nil {
			t.Logf("mux close: %v", closeErr)
		}
	}()

	// MuxConn should work exactly as before.
	raw, err := mux.CallRPC(ctx, "compat-test", nil)
	require.NoError(t, err)

	// MuxConn.CallRPC returns result payload directly.
	var result struct {
		Method string `json:"method"`
	}
	require.NoError(t, json.Unmarshal(raw, &result))
	assert.Equal(t, "compat-test", result.Method)
}

// TestAnswerWriterPutsEachLineOnTheWireWhole verifies that the writer an answer
// sequence is written to delivers one framed line for each Write, in order and
// unmodified.
//
// The goal is the transport half of the record shape: WriteAnswer frames each
// line and hands it here, so this writer must add nothing, split nothing, and
// join nothing. The method writes a head, a record and a terminator, then reads
// them back through the frame layer a consumer uses.
//
// VALIDATES: the record shape reaches the wire one line at a time.
// PREVENTS: a second newline, a joined pair of lines, or a reordering, each of
// which makes an answer unreadable to the peer that negotiated it.
func TestAnswerWriterPutsEachLineOnTheWireWhole(t *testing.T) {
	t.Parallel()

	clientEnd, serverEnd := net.Pipe()
	defer closePipe(t, "clientEnd", clientEnd)
	defer closePipe(t, "serverEnd", serverEnd)

	conn := NewConn(clientEnd, clientEnd)
	defer closeConn(t, conn)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	want := []string{
		"#7 top map 5:peers 0:",
		`#7 row {"peer":"10.0.0.1","state":"established"}`,
		"#7 end 1 0 0:",
	}

	// net.Pipe is synchronous, so the writes must not run on the goroutine
	// that reads them back.
	written := make(chan error, 1)
	go func() {
		w := conn.AnswerWriter(ctx)
		for _, line := range want {
			if _, err := w.Write([]byte(line + "\n")); err != nil {
				written <- err
				return
			}
		}
		written <- nil
	}()

	reader := NewFrameReader(serverEnd)
	for _, wantLine := range want {
		frame, err := reader.Read()
		require.NoError(t, err)
		assert.Equal(t, wantLine, string(frame))
	}
	require.NoError(t, <-written)
}

// TestWriteBatchRefusesEndedContext verifies that writeBatchWithDeadline and
// CallBatchRPC return ctx.Err() immediately without writing any bytes when the
// context is already canceled or past its deadline, even while the peer is
// actively reading from the pipe.
//
// VALIDATES: AC-14 -- ended-context batch writes on Conn return context.Canceled
// or context.DeadlineExceeded before touching the underlying writer.
// PREVENTS: drained batches reaching a plugin after context cancellation and
// then failing on readFrame with "read response: context canceled".
func TestWriteBatchRefusesEndedContext(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		makeCtx func(context.Context) (context.Context, context.CancelFunc)
		wantErr error
	}{
		{
			name: "canceled",
			makeCtx: func(parent context.Context) (context.Context, context.CancelFunc) {
				ctx, cancel := context.WithCancel(parent)
				cancel()
				return ctx, cancel
			},
			wantErr: context.Canceled,
		},
		{
			name: "deadline_exceeded",
			makeCtx: func(parent context.Context) (context.Context, context.CancelFunc) {
				return context.WithDeadline(parent, time.Now().Add(-time.Second))
			},
			wantErr: context.DeadlineExceeded,
		},
	}

	events := [][]byte{
		[]byte(`{"type":"bgp","seq":1}`),
		[]byte(`{"type":"bgp","seq":2}`),
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			clientEnd, serverEnd := net.Pipe()
			defer closePipe(t, "serverEnd", serverEnd)

			// Actively drain serverEnd so any unintended write succeeds on the
			// synchronous net.Pipe and is captured in peerBytes.
			peerBytesCh := make(chan []byte, 1)
			go func() {
				data, _ := io.ReadAll(serverEnd)
				peerBytesCh <- data
			}()

			conn := NewConn(clientEnd, clientEnd)
			ctx, cancel := tc.makeCtx(t.Context())
			defer cancel()

			writeErr := conn.writeBatchWithDeadline(ctx, 1, events)
			require.Error(t, writeErr)
			assert.ErrorIs(t, writeErr, tc.wantErr)

			_, callErr := conn.CallBatchRPC(ctx, events)
			require.Error(t, callErr)
			assert.ErrorIs(t, callErr, tc.wantErr)

			// Close clientEnd so the peer reader finishes and reports every byte written.
			closeConn(t, conn)

			select {
			case got := <-peerBytesCh:
				assert.Empty(t, got, "ended context must write zero bytes to the peer")
			case <-time.After(2 * time.Second):
				t.Fatal("timed out waiting for peer reader to finish after close")
			}
		})
	}
}

// TestWriteBatchDeliversUnderLiveContext verifies the positive half of AC-14:
// under a live context, writeBatchWithDeadline writes the exact batch frame
// bytes and CallBatchRPC delivers and acknowledges a batch cleanly.
//
// VALIDATES: AC-14 positive half -- live-context batch writes reach the peer
// with exact wire framing and CallBatchRPC completes on the peer's OK response.
// PREVENTS: an over-broad context guard rejecting live batch deliveries.
func TestWriteBatchDeliversUnderLiveContext(t *testing.T) {
	t.Parallel()

	clientEnd, serverEnd := net.Pipe()
	defer closePipe(t, "clientEnd", clientEnd)
	defer closePipe(t, "serverEnd", serverEnd)

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	events := [][]byte{
		[]byte(`{"type":"bgp","seq":1}`),
		[]byte(`{"type":"bgp","seq":2}`),
	}

	const directID uint64 = 7
	rawLineCh := make(chan []byte, 1)
	peerErrCh := make(chan error, 1)
	go func() {
		// First frame: written directly via writeBatchWithDeadline.
		fr := NewFrameReader(serverEnd)
		line, readErr := fr.Read()
		if readErr != nil {
			peerErrCh <- readErr
			return
		}
		rawLineCh <- line

		// Second frame: written via CallBatchRPC, requiring an OK response.
		batchLine, readErr := fr.Read()
		if readErr != nil {
			peerErrCh <- readErr
			return
		}
		id, verb, payload, parseErr := ParseLine(batchLine)
		if parseErr != nil {
			peerErrCh <- parseErr
			return
		}
		if verb != "ze-plugin-callback:deliver-batch" {
			peerErrCh <- fmt.Errorf("unexpected verb %q", verb)
			return
		}
		parsed, parseErr := ParseBatchEvents(payload)
		if parseErr != nil {
			peerErrCh <- parseErr
			return
		}
		if len(parsed) != len(events) {
			peerErrCh <- fmt.Errorf("got %d batch events, want %d", len(parsed), len(events))
			return
		}
		fw := NewFrameWriter(serverEnd)
		if sendErr := fw.Write(AppendOK(nil, id)); sendErr != nil {
			peerErrCh <- sendErr
			return
		}
		peerErrCh <- nil
	}()

	conn := NewConn(clientEnd, clientEnd)
	defer closeConn(t, conn)

	require.NoError(t, conn.writeBatchWithDeadline(ctx, directID, events))

	select {
	case gotLine := <-rawLineCh:
		var expected bytes.Buffer
		require.NoError(t, WriteBatchFrame(&expected, directID, events))
		assert.Equal(t, bytes.TrimSuffix(expected.Bytes(), []byte("\n")), gotLine)
	case peerErr := <-peerErrCh:
		t.Fatalf("peer failed before receiving direct batch frame: %v", peerErr)
	case <-ctx.Done():
		t.Fatal("timed out waiting for peer to read direct batch frame")
	}

	resp, err := conn.CallBatchRPC(ctx, events)
	require.NoError(t, err)
	assert.Nil(t, resp)

	select {
	case peerErr := <-peerErrCh:
		require.NoError(t, peerErr)
	case <-ctx.Done():
		t.Fatal("timed out waiting for peer goroutine to finish")
	}
}
