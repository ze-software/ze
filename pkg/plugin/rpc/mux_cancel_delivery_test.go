// Design: docs/architecture/api/ipc_protocol.md -- acknowledged request cancellation.
package rpc

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// deliveredRequestConn keeps the first successful Write on the stack until
// cancellation has interrupted the transport. The peer can already read
// every byte. The gate stays open for the following cancellation request.
type deliveredRequestConn struct {
	net.Conn
	interrupted context.Context
	interrupt   context.CancelFunc
}

func (c deliveredRequestConn) Write(frame []byte) (int, error) {
	n, err := c.Conn.Write(frame)
	if err == nil {
		<-c.interrupted.Done()
	}
	return n, err
}

func (c deliveredRequestConn) SetWriteDeadline(deadline time.Time) error {
	err := c.Conn.SetWriteDeadline(deadline)
	if !deadline.IsZero() && !deadline.After(time.Now()) {
		c.interrupt()
	}
	return err
}

func (c deliveredRequestConn) Close() error {
	err := c.Conn.Close()
	c.interrupt()
	return err
}

// VALIDATES: a completely delivered request still needs remote settlement
// when cancellation wins the race with the return of Write.
// PREVENTS: losing the connection and reporting an unsettled source lease
// after the engine read the whole release request.
// METHOD: cancel between reading the original frame and returning from
// Write, then require the matching cancellation and withhold its receipt.
func TestMuxCancellableSettlesDeliveredFrame(t *testing.T) {
	work, stop := context.WithTimeout(t.Context(), 5*time.Second)
	defer stop()
	client, engine := net.Pipe()
	t.Cleanup(func() { closePipe(t, "client", client); closePipe(t, "engine", engine) })
	interrupted, interrupt := context.WithCancel(work)
	defer interrupt()
	gated := deliveredRequestConn{Conn: client, interrupted: interrupted, interrupt: interrupt}
	mux := NewMuxConn(NewConn(gated, gated))
	server := NewConn(engine, engine)
	release := SourceLeaseInput{Action: SourceLeaseRelease, SourceReceipt: 97, PeerOwner: 701}
	ctx, cancel := SourceLeaseCallContext(work, &release)
	defer cancel()
	require.NoError(t, release.Validate(time.Now()))
	result := make(chan error, 1)
	go func() {
		_, err := mux.CallRPCCancellable(ctx, MethodSourceLease, release)
		result <- err
	}()
	original, err := server.ReadRequest(work)
	require.NoError(t, err)
	require.Equal(t, MethodSourceLease, original.Method)
	cancel()
	control, err := server.ReadRequest(work)
	require.NoError(t, err)
	require.Equal(t, MethodCancelRequest, control.Method)
	var input CancelRequestInput
	require.NoError(t, json.Unmarshal(control.Params, &input))
	require.Equal(t, CancelRequestInput{RequestID: original.ID, Method: original.Method}, input)
	select {
	case early := <-result:
		t.Fatalf("returned before the engine settled the release: %v", early)
	default:
	}
	require.NoError(t, server.SendResult(work, control.ID, CancelRequestOutput{RequestID: original.ID, Outcome: CancelRequestSettled}))
	select {
	case err := <-result:
		require.ErrorIs(t, err, context.Canceled)
		if _, unsettled := errors.AsType[*CancellationUnsettledError](err); unsettled {
			t.Fatalf("engine acknowledged settlement but caller reported %v", err)
		}
	case <-work.Done():
		t.Fatal(work.Err())
	}
}
