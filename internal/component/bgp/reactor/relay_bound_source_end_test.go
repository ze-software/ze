// Design: docs/architecture/bgp/structural-forwarding.md -- request-owned batch writes.
package reactor

import (
	"bufio"
	"context"
	"io"
	"net"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
)

// TestSourceEndKeepsTheClientBeingWritten holds the write of one source's
// route to a client half way through a BGP frame, ends the source's session,
// then lets the client read on.
//
// VALIDATES: the client receives the whole UPDATE and its connection stays
// open, because the end of another peer's session is no fault of the client.
// PREVENTS: a client session reset by the departure of an unrelated source,
// which also loses the client every route its other sources offer.
func TestSourceEndKeepsTheClientBeingWritten(t *testing.T) {
	f := newBoundRelayWireFixture(t, false)
	writer, remote := net.Pipe()
	t.Cleanup(func() { _ = writer.Close(); _ = remote.Close() })
	session := f.target.peer.currentSession()
	session.writeMu.Lock()
	session.conn = writer
	session.bufWriter = bufio.NewWriterSize(writer, 4096)
	session.writeMu.Unlock()

	result := runBoundForwardQueueRelay(t.Context(), f, f.route)
	require.NoError(t, remote.SetReadDeadline(time.Now().Add(5*time.Second)))
	// Reading the header alone leaves the writer blocked inside the frame.
	var header [message.HeaderLen]byte
	_, err := io.ReadFull(remote, header[:])
	require.NoError(t, err)
	require.Equal(t, byte(msgtype.TypeUPDATE), header[18])

	f.source.advanceForwardGeneration() // The source's session ends.
	// The client has not read on, so the write can only settle here by being
	// cut. The wait gives an interruption the time to reach the socket.
	select {
	case err := <-result:
		t.Fatalf("the source's end cut a frame the client was receiving: %v", err)
	case <-time.After(300 * time.Millisecond):
	}

	// RFC 4271 Section 4.1: the Length field counts the whole message.
	body := make([]byte, int(header[16])<<8|int(header[17])-message.HeaderLen)
	_, err = io.ReadFull(remote, body)
	require.NoError(t, err, "the client's connection must outlive another peer's session")
	select {
	case err = <-result:
		t.Logf("the relay answered: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("the relay never joined its write")
	}
	session.writeMu.Lock()
	failed := session.writeFailed
	session.writeMu.Unlock()
	require.NoError(t, failed, "the client's session must stay usable")
}

// TestSourceEndBeforeTheRouteIsRecordedRefusesIt holds the client's sent-route
// table, so the writer stops between its first check of the source and the
// record of the route. The source ends there, where its departure would find
// nothing to withdraw.
//
// VALIDATES: the write is refused, with nothing sent and nothing recorded.
// PREVENTS: a departed source's route left at the client for good, because it
// was recorded after the departure had read the table.
func TestSourceEndBeforeTheRouteIsRecordedRefusesIt(t *testing.T) {
	f := newBoundRelayWireFixture(t, false)
	peer := f.target.peer
	session := peer.currentSession()

	peer.adjOut.mu.Lock()
	result := runBoundForwardQueueRelay(t.Context(), f, f.route)
	writing := false
	for deadline := time.Now().Add(5 * time.Second); !writing && time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		writing = !session.writeMu.TryLock()
		if !writing {
			session.writeMu.Unlock()
		}
	}
	// From here the writer has only checks to run before it waits for the table.
	time.Sleep(100 * time.Millisecond)
	f.source.advanceForwardGeneration() // The source's session ends.
	peer.adjOut.mu.Unlock()
	require.True(t, writing, "the writer never took the session's write path")

	select {
	case err := <-result:
		require.ErrorIs(t, err, errForwardNoSource)
	case <-time.After(5 * time.Second):
		t.Fatal("the relay never joined its write")
	}
	require.Empty(t, f.target.conn.written(), "the client must not receive the route")
	require.Empty(t, peer.adjOut.routes, "the route must not be recorded as sent")
}

// TestRefusedUpdateKeepsTheConnection cancels a request between the moment it
// takes the session's writer and the moment it stages an UPDATE. The second
// case stages one first.
//
// VALIDATES: a refusal that put no octet on the stream leaves the connection
// open, and a request that gave up with a frame staged still closes it.
// PREVENTS: a client session reset by an UPDATE it was never sent.
func TestRefusedUpdateKeepsTheConnection(t *testing.T) {
	for _, staged := range []bool{false, true} {
		t.Run(map[bool]string{false: "nothing staged", true: "frame staged"}[staged], func(t *testing.T) {
			f := newBoundRelayWireFixture(t, false)
			writer, remote := net.Pipe()
			t.Cleanup(func() { _ = writer.Close(); _ = remote.Close() })
			session := f.target.peer.currentSession()
			session.writeMu.Lock()
			session.conn = writer
			session.bufWriter = bufio.NewWriterSize(writer, 4096)
			session.writeMu.Unlock()

			require.NoError(t, remote.SetReadDeadline(time.Now().Add(time.Second)))
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			err := session.sendUpdateCounted(ctx, &emptyBoundUpdate, nil, bgptypes.ReplayNone, nil,
				func(s *Session, _ *message.Update) error {
					if staged {
						if _, writeErr := s.bufWriter.Write(message.PackTo(message.NewKeepalive(), nil)); writeErr != nil {
							return writeErr
						}
						s.writePending = true
					}
					cancel()
					return errForwardNoSource
				})
			require.ErrorIs(t, err, context.Canceled)

			_, err = remote.Read(make([]byte, 1))
			if staged {
				require.ErrorIs(t, err, io.EOF, "a stream left with a staged frame cannot be reused")
				return
			}
			require.ErrorIs(t, err, os.ErrDeadlineExceeded, "the connection must stay open")
		})
	}
}
