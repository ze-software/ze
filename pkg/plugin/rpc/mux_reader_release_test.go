// Design: docs/architecture/api/ipc_protocol.md -- releasing closed FrameReader buffers after readLoop exits.
// Related: conn.go -- Conn.readLoop releases FrameReader before closing readerDone.
// Related: mux.go -- MuxConn.readLoop exits after Conn.readLoop closes readerDone.

package rpc

import (
	"context"
	"net"
	"testing"
	"time"
)

// TestMuxConnCloseReleasesReaderBufferOnBothSides verifies that closing one
// side of a net.Pipe-backed MuxConn pair (as the SDK does on DirectBridge
// cutover after Stage 5) causes both sides' read loops to exit and drop their
// FrameReader and bufio.Scanner buffers with no data race.
//
// VALIDATES: Closing a MuxConn exits Conn.readLoop and MuxConn.readLoop on both
// local and peer ends of a net.Pipe and sets conn.reader to nil before Done
// closes.
// PREVENTS: Leaked per-plugin FrameReader / bufio.Scanner buffers remaining
// pinned on closed startup pipes for the lifetime of the daemon.
func TestMuxConnCloseReleasesReaderBufferOnBothSides(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	engineEnd, pluginEnd := net.Pipe()
	engineConn := NewConn(engineEnd, engineEnd)
	pluginConn := NewConn(pluginEnd, pluginEnd)
	engineMux := NewMuxConn(engineConn)
	pluginMux := NewMuxConn(pluginConn)

	// Exchange one request/response so both persistent readers are actively
	// running and have read through their FrameReaders before cutover.
	serverDone := make(chan error, 1)
	go func() {
		select {
		case req, ok := <-engineMux.Requests():
			if !ok {
				serverDone <- ErrMuxConnClosed
				return
			}
			serverDone <- engineMux.SendOK(ctx, req.ID)
		case <-ctx.Done():
			serverDone <- ctx.Err()
		}
	}()

	if _, err := pluginMux.CallRPC(ctx, "ze-plugin-engine:ready", nil); err != nil {
		t.Fatalf("CallRPC ready: %v", err)
	}
	if err := <-serverDone; err != nil {
		t.Fatalf("engine SendOK: %v", err)
	}

	// Simulate SDK DirectBridge cutover: plugin side closes its MuxConn.
	if err := pluginMux.Close(); err != nil {
		t.Fatalf("pluginMux.Close: %v", err)
	}

	// Both sides must observe exit on Done(); Conn.readLoop releases
	// conn.reader before closing readerDone, which happens-before MuxConn.Done.
	select {
	case <-pluginMux.Done():
	case <-ctx.Done():
		t.Fatal("pluginMux readLoop did not exit after Close")
	}
	select {
	case <-engineMux.Done():
	case <-ctx.Done():
		t.Fatal("engineMux readLoop did not exit after peer Close")
	}

	if pluginConn.reader != nil {
		t.Fatal("pluginConn.reader was not released after pluginMux.Done closed")
	}
	if engineConn.reader != nil {
		t.Fatal("engineConn.reader was not released after engineMux.Done closed")
	}
	// Close engine side for clean teardown.
	engineMux.Close() //nolint:errcheck // test teardown after peer close
}
