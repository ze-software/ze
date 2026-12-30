// Design: docs/architecture/api/process-protocol.md -- cached-write errors and joined output.
// Related: mux_cancel.go -- CallCachedWrite, under test
package rpc

import (
	"context"
	"net"
	"testing"

	"github.com/stretchr/testify/require"
)

// VALIDATES: a cached write whose caller gives up while another request holds the
// connection returns CachedWriteNotDispatchedError with the caller's cause, and leaves
// the connection open.
// PREVENTS: a request that the engine never saw counting as a write whose outcome is
// unknown.
// METHOD: hold the write lock of the connection, start the call, and cancel it before the
// lock is released.
func TestCachedWriteThatWasNeverSent(t *testing.T) {
	client, engine := net.Pipe()
	t.Cleanup(func() { closePipe(t, "client", client); closePipe(t, "engine", engine) })
	mux := NewMuxConn(NewConn(client, client))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	mux.conn.mu.Lock()
	finished := make(chan error, 1)
	go func() {
		_, err := mux.CallCachedWrite(ctx, MethodForwardCached, nil)
		finished <- err
	}()
	cancel()
	mux.conn.mu.Unlock()
	err := <-finished
	require.ErrorIs(t, err, context.Canceled)
	var local *CachedWriteNotDispatchedError
	require.ErrorAs(t, err, &local)
	require.Nil(t, mux.readerErr.Load(), "the connection stays usable")
}
