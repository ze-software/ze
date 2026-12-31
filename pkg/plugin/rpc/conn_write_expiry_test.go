// Design: docs/architecture/api/ipc_protocol.md -- one caller's expiry and the shared connection.
// Related: write_cancel.go (armWriteCancellation, finishWrite, abortRequestStream)

package rpc

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"io"
	"math/big"
	"net"
	"os"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const tlsPipeServerName = "ze-test-plugin-hub"

// newTLSPipe returns the two ends of a real TLS connection. The transport under
// it is a net.Pipe, which holds no bytes: a write waits until the peer reads, so
// a peer that never reads blocks the first write, whatever its size.
func newTLSPipe(t *testing.T) (client, server *tls.Conn) {
	t.Helper()
	return newTLSPipeOver(t, func(transport net.Conn) net.Conn { return transport })
}

// newTLSPipeOver is newTLSPipe with wrap around the client's end of the transport.
func newTLSPipeOver(t *testing.T, wrap func(net.Conn) net.Conn) (client, server *tls.Conn) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: tlsPipeServerName},
		DNSNames:     []string{tlsPipeServerName},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	require.NoError(t, err)
	leaf, err := x509.ParseCertificate(der)
	require.NoError(t, err)
	roots := x509.NewCertPool()
	roots.AddCert(leaf)

	clientEnd, serverEnd := net.Pipe()
	t.Cleanup(func() { closePipe(t, "client", clientEnd); closePipe(t, "server", serverEnd) })
	client = tls.Client(wrap(clientEnd), &tls.Config{
		RootCAs: roots, ServerName: tlsPipeServerName, MinVersion: tls.VersionTLS13,
	})
	// A session ticket is written after the handshake, and on a net.Pipe it
	// would wait for a client that has no reason to read yet.
	server = tls.Server(serverEnd, &tls.Config{
		Certificates:           []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}},
		MinVersion:             tls.VersionTLS13,
		SessionTicketsDisabled: true,
	})
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	accepted := make(chan error, 1)
	go func() { accepted <- server.HandshakeContext(ctx) }()
	require.NoError(t, client.HandshakeContext(ctx))
	require.NoError(t, <-accepted)
	return client, server
}

// writePath is one write of Conn. It puts one line with the given id on the wire.
type writePath struct {
	name  string
	write func(ctx context.Context, conn *Conn, id uint64) error
}

// writePaths are the two writes of Conn that carry their caller's deadline.
var writePaths = []writePath{
	{"frame", func(ctx context.Context, conn *Conn, id uint64) error { return conn.SendOK(ctx, id) }},
	{"batch", func(ctx context.Context, conn *Conn, id uint64) error {
		return conn.writeBatchWithDeadline(ctx, id, batchEvents)
	}},
}

// peerIDs reads the peer's end until line 2 arrives, the last one that its callers send,
// and answers the id of every line it read, or the error that ended the read.
func peerIDs(ctx context.Context, peer *Conn) <-chan peerRead {
	result := make(chan peerRead, 1)
	go func() {
		var read peerRead
		for {
			line, err := peer.ReadRequest(ctx)
			if err != nil {
				read.err = err
				break
			}
			read.ids = append(read.ids, line.ID)
			if line.ID == 2 {
				break
			}
		}
		result <- read
	}()
	return result
}

type peerRead struct {
	ids []uint64
	err error
}

// overdueContext is a context whose deadline has passed and whose own timer has
// not run yet, so Err still answers nil. Go does not order the two.
type overdueContext struct {
	context.Context
	deadline time.Time
}

func (c overdueContext) Deadline() (time.Time, bool) { return c.deadline, true }

// TestConnSurvivesACallerWhoseDeadlinePassed proves that a call whose deadline
// passed before its write began costs the connection nothing.
//
// VALIDATES: the late call answers a NotSentError that is context.DeadlineExceeded
// and writes nothing, and the next call on the same connection reaches the peer.
// METHOD: a Conn over real TLS whose peer reads, a first call under a deadline
// that passed while Err is still nil, then a call under a live context. The peer
// must see the second id alone.
// PREVENTS: a write deadline in the past, which crypto/tls answers with an error
// it repeats for every later write: one short SDK call ended the whole plugin.
//
// MUTATION: dropping the deadline comparison in callEnded lets the late call
// write its line, so it answers nil instead of context.DeadlineExceeded.
func TestConnSurvivesACallerWhoseDeadlinePassed(t *testing.T) {
	t.Parallel()
	for _, path := range writePaths {
		t.Run(path.name, func(t *testing.T) {
			t.Parallel()
			client, server := newTLSPipe(t)
			conn := NewConn(client, client)
			live, stop := context.WithTimeout(t.Context(), 10*time.Second)
			defer stop()
			seen := peerIDs(live, NewConn(server, server))

			late := overdueContext{Context: live, deadline: time.Now().Add(-time.Millisecond)}
			require.NoError(t, late.Err(), "the context must not have ended, or ctx.Err decided the answer")
			err := path.write(late, conn, 1)
			require.ErrorIs(t, err, context.DeadlineExceeded)
			var unsent *NotSentError
			require.ErrorAs(t, err, &unsent, "the caller must learn that the connection is good")

			require.NoError(t, path.write(live, conn, 2), "the connection must survive the late caller")
			require.NoError(t, conn.CloseCause())
			got := <-seen
			require.NoError(t, got.err)
			assert.Equal(t, []uint64{2}, got.ids, "the late call must write nothing")
		})
	}
}

// TestCachedWriteWhoseDeadlinePassedIsNotDispatched proves the same for a
// cancellable write, whose failed write would close the connection.
//
// VALIDATES: CallCachedWrite answers CachedWriteNotDispatchedError with the
// deadline as its cause, and the connection still carries the next call.
// METHOD: as TestConnSurvivesACallerWhoseDeadlinePassed, through a MuxConn.
// PREVENTS: a request the engine never saw counting as a write whose outcome is
// unknown, and closing the connection of every other caller.
//
// MUTATION: dropping the deadline comparison in callEnded arms a deadline that
// has passed, and the call then answers CancellationUnsettledError.
func TestCachedWriteWhoseDeadlinePassedIsNotDispatched(t *testing.T) {
	t.Parallel()
	client, server := newTLSPipe(t)
	mux := NewMuxConn(NewConn(client, client))
	live, stop := context.WithTimeout(t.Context(), 10*time.Second)
	defer stop()
	seen := peerIDs(live, NewConn(server, server))

	late := overdueContext{Context: live, deadline: time.Now().Add(-time.Millisecond)}
	_, err := mux.CallCachedWrite(late, MethodForwardCached, nil)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	var local *CachedWriteNotDispatchedError
	require.ErrorAs(t, err, &local)

	require.NoError(t, mux.SendOK(live, 2), "the connection must survive the late caller")
	got := <-seen
	require.NoError(t, got.err)
	assert.Equal(t, []uint64{2}, got.ids, "the late call must write nothing")
}

// expiredFirstWriteConn holds the first Write until expired closes, so the
// caller's deadline passes after the write was admitted and before its first
// byte.
type expiredFirstWriteConn struct {
	net.Conn
	first   sync.Once
	expired <-chan struct{}
}

func (c *expiredFirstWriteConn) Write(frame []byte) (int, error) {
	c.first.Do(func() { <-c.expired })
	return c.Conn.Write(frame)
}

// TestConnSurvivesAnExpiryDuringTheWrite proves that a deadline which passes
// while the write is under way does not end a connection whose peer reads.
//
// VALIDATES: an ordinary write keeps at least writeInterruptGrace, however near
// its caller's deadline is, and the next call reaches the peer.
// METHOD: a call with 50 ms left, whose write is held until 50 ms after that
// deadline so the transport's own timer has run too, then a call under a live
// context. The clock of the test moves only when every goroutine waits, so the first
// call is always admitted, and its write always ends inside the grace.
// PREVENTS: arming the caller's own deadline on the shared connection.
//
// MUTATION: dropping the writeInterruptGrace floor in armWriteCancellation makes
// the first write time out, which closes the connection.
func TestConnSurvivesAnExpiryDuringTheWrite(t *testing.T) {
	t.Parallel()
	for _, path := range writePaths {
		t.Run(path.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				client, server := newTLSPipe(t)
				live, stop := context.WithTimeout(t.Context(), 10*time.Second)
				defer stop()
				seen := peerIDs(live, NewConn(server, server))

				deadline := time.Now().Add(50 * time.Millisecond)
				short, cancelShort := context.WithDeadline(live, deadline)
				defer cancelShort()
				expired, cancelExpired := context.WithDeadline(live, deadline.Add(50*time.Millisecond))
				defer cancelExpired()
				writer := &expiredFirstWriteConn{Conn: client, expired: expired.Done()}
				conn := NewConn(writer, writer)

				require.NoError(t, path.write(short, conn, 1), "a write that has begun keeps the grace")
				require.ErrorIs(t, short.Err(), context.DeadlineExceeded, "the deadline must pass during the write")
				require.NoError(t, path.write(live, conn, 2), "the connection must survive the expiry")
				got := <-seen
				require.NoError(t, got.err)
				assert.Equal(t, []uint64{1, 2}, got.ids)
			})
		})
	}
}

// TestBatchNamesItsOversizedEvents gives both batch calls two events that fit in no frame,
// between events that do.
//
// VALIDATES: the error names the place and the size of both, finds ErrMessageTooLong, and
// nothing was written, so the caller can send the others.
// PREVENTS: a line that the peer ends the connection over, and a caller that cannot tell
// which event to leave out.
//
// MUTATION: drop the refuseOversized call in Conn.CallBatchRPC, or in
// MuxConn.CallBatchRPC: that path writes.
func TestBatchNamesItsOversizedEvents(t *testing.T) {
	t.Parallel()
	small, large := []byte(`"a"`), bytes.Repeat([]byte("x"), MaxMessageSize)
	type batchCall func(context.Context, [][]byte) (json.RawMessage, error)
	for _, path := range []struct {
		name string
		open func(*Conn) batchCall
	}{
		{"conn", func(conn *Conn) batchCall { return conn.CallBatchRPC }},
		{"mux", func(conn *Conn) batchCall { return NewMuxConn(conn).CallBatchRPC }},
	} {
		t.Run(path.name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			writer := &deadlineWriter{}
			conn := NewConn(newBlockingReader(), writer)
			defer closeConn(t, conn)
			_, err := path.open(conn)(ctx, [][]byte{small, large, small, large})
			var refusal *EventsTooLargeError
			require.ErrorAs(t, err, &refusal)
			require.ErrorIs(t, err, ErrMessageTooLong)
			require.Equal(t, []OversizedEvent{{1, MaxMessageSize}, {3, MaxMessageSize}}, refusal.Events)
			require.Empty(t, writer.deadlines, "nothing may be written")
		})
	}
}

// admittedContext closes admitted at the first Err, which is the check a write
// makes before it waits for the lock.
type admittedContext struct {
	context.Context
	once     *sync.Once
	admitted chan struct{}
}

func (c admittedContext) Err() error {
	err := c.Context.Err()
	c.once.Do(func() { close(c.admitted) })
	return err
}

// TestConnWritesNothingForACallerThatEndedInTheQueue proves that a call which
// ended while another writer held the connection writes nothing.
//
// VALIDATES: the waiting call answers its own context error, and the peer sees
// the next call's line alone.
// METHOD: hold the write lock, start a call, wait until it passed its check
// before the lock, let its context end, and release the lock.
// PREVENTS: a line written for a caller that has gone, under a deadline that has
// passed.
//
// MUTATION: dropping the ctx.Err check in callEnded reddens "canceled", where
// the canceled caller's line reaches the peer. "deadline" is held by that check
// and by the deadline comparison, so it takes both cuts to redden it.
func TestConnWritesNothingForACallerThatEndedInTheQueue(t *testing.T) {
	t.Parallel()
	ends := []struct {
		name    string
		end     func(parent context.Context) (context.Context, context.CancelFunc)
		cancel  bool
		wantErr error
	}{
		{"deadline", func(parent context.Context) (context.Context, context.CancelFunc) {
			return context.WithTimeout(parent, 50*time.Millisecond)
		}, false, context.DeadlineExceeded},
		{"canceled", context.WithCancel, true, context.Canceled},
	}
	for _, path := range writePaths {
		for _, end := range ends {
			t.Run(path.name+"/"+end.name, func(t *testing.T) {
				t.Parallel()
				client, server := newTLSPipe(t)
				conn := NewConn(client, client)
				live, stop := context.WithTimeout(t.Context(), 10*time.Second)
				defer stop()
				seen := peerIDs(live, NewConn(server, server))

				ending, cancel := end.end(live)
				defer cancel()
				waiting := admittedContext{Context: ending, once: &sync.Once{}, admitted: make(chan struct{})}
				conn.mu.Lock()
				answered := make(chan error, 1)
				go func() { answered <- path.write(waiting, conn, 1) }()
				<-waiting.admitted
				if end.cancel {
					cancel()
				}
				<-ending.Done()
				conn.mu.Unlock()

				require.ErrorIs(t, <-answered, end.wantErr)
				require.NoError(t, path.write(live, conn, 2))
				got := <-seen
				require.NoError(t, got.err)
				assert.Equal(t, []uint64{2}, got.ids, "the call that ended must write nothing")
			})
		}
	}
}

// nearContext is a context whose deadline is always half the grace away. A write
// under it is admitted however long the machine stalled before, and gets the grace.
type nearContext struct{ context.Context }

func (nearContext) Deadline() (time.Time, bool) {
	return time.Now().Add(writeInterruptGrace / 2), true
}

// orderConn records the order of the writes and closes of a transport, and how much
// time the first write deadline gives.
type orderConn struct {
	net.Conn
	mu        sync.Mutex
	recording bool
	order     []string
	bounded   bool
	bound     time.Duration
}

func (c *orderConn) note(what string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.recording {
		c.order = append(c.order, what)
	}
}

func (c *orderConn) Write(record []byte) (int, error) {
	c.note("write")
	return c.Conn.Write(record)
}

func (c *orderConn) Close() error {
	c.note("close")
	return c.Conn.Close()
}

func (c *orderConn) SetWriteDeadline(deadline time.Time) error {
	c.mu.Lock()
	if c.recording && !c.bounded {
		c.bounded, c.bound = true, time.Until(deadline)
	}
	c.mu.Unlock()
	return c.Conn.SetWriteDeadline(deadline)
}

// TestConnClosesWhenThePeerNeverReads proves that a peer which does not read
// still ends the write in bounded time, and that the connection then ends.
//
// VALIDATES: the write gets no more than the grace. The caller gets
// context.DeadlineExceeded and no NotSentError, the next call is told that the
// connection is closed and why, CloseCause keeps the timeout, and the peer reads an
// end. The transport under TLS is closed before anything else is written to it.
// METHOD: a Conn over real TLS whose peer never reads, a call whose deadline is
// nearer than the grace, then a call under a live context. The write deadline and the
// order of the writes and closes are recorded, so no result depends on elapsed time.
// PREVENTS: later calls written to a corrupt TLS stream, each answered as a
// timeout, and a caller held for the five seconds that tls.Conn.Close waits to send
// its close alert to such a peer.
//
// MUTATION: dropping the abortRequestStream call in finishWrite makes the second
// call answer context.DeadlineExceeded; closing only the TLS layer in
// closeWithoutAlert makes the close alert the second write; dropping keepCloseCause
// in abortRequestStream leaves CloseCause nil.
func TestConnClosesWhenThePeerNeverReads(t *testing.T) {
	t.Parallel()
	for _, path := range writePaths {
		t.Run(path.name, func(t *testing.T) {
			t.Parallel()
			var transport *orderConn
			client, server := newTLSPipeOver(t, func(end net.Conn) net.Conn {
				transport = &orderConn{Conn: end}
				return transport
			})
			transport.mu.Lock()
			transport.recording = true
			transport.mu.Unlock()
			conn := NewConn(client, client)

			err := path.write(nearContext{t.Context()}, conn, 1)
			require.ErrorIs(t, err, context.DeadlineExceeded)
			transport.mu.Lock()
			order, bounded, bound := slices.Clone(transport.order), transport.bounded, transport.bound
			transport.mu.Unlock()
			require.True(t, bounded, "the write had no deadline")
			require.LessOrEqual(t, bound, writeInterruptGrace)
			require.GreaterOrEqual(t, len(order), 2)
			require.Equal(t, []string{"write", "close"}, order[:2])
			var unsent *NotSentError
			require.NotErrorAs(t, err, &unsent, "a write that timed out is not a message that was not sent")
			require.ErrorIs(t, conn.CloseCause(), os.ErrDeadlineExceeded)

			live, stop := context.WithTimeout(t.Context(), 10*time.Second)
			defer stop()
			err = path.write(live, conn, 2)
			require.ErrorIs(t, err, io.ErrClosedPipe, "the next call must learn that the connection is gone")
			require.NotErrorIs(t, err, context.DeadlineExceeded)
			require.ErrorContains(t, err, conn.CloseCause().Error(), "the next call must learn why")

			_, err = server.Read(make([]byte, 1))
			require.ErrorIs(t, err, io.EOF, "the peer must see the connection end")
		})
	}
}

// cutContext is a context whose deadline has passed once passed closes. Its own
// timer never runs, so Err still answers nil.
type cutContext struct {
	context.Context
	passed chan struct{}
}

func (c cutContext) Deadline() (time.Time, bool) {
	select {
	case <-c.passed:
		return time.Unix(1, 0), true
	default:
		return c.Context.Deadline()
	}
}

// TestSplitBatchThatStopsNamesWhatWasSent ends the caller's time between the two
// frames of a batch over MaxMessageSize, and then sends the rest of the batch.
//
// VALIDATES: the caller gets a BatchCutError that counts the events of the first
// frame, wraps context.DeadlineExceeded and is no NotSentError. The connection
// carries the rest, and the peer sees each event once, in order.
// PREVENTS: a caller that repeats the whole batch, because nothing seemed sent, and
// so delivers the first part twice.
//
// MUTATION: return err in place of splitBatchError in Conn.CallBatchRPC reddens
// "conn", and in MuxConn.CallBatchRPC "mux": the error is then a NotSentError.
func TestSplitBatchThatStopsNamesWhatWasSent(t *testing.T) {
	t.Parallel()
	type batchCall func(context.Context, [][]byte) (json.RawMessage, error)
	for _, path := range []struct {
		name string
		open func(*Conn) batchCall
	}{
		{"conn", func(conn *Conn) batchCall { return conn.CallBatchRPC }},
		{"mux", func(conn *Conn) batchCall { return NewMuxConn(conn).CallBatchRPC }},
	} {
		t.Run(path.name, func(t *testing.T) {
			t.Parallel()
			client, engine := net.Pipe()
			t.Cleanup(func() { closePipe(t, "client", client); closePipe(t, "engine", engine) })
			live, stop := context.WithTimeout(t.Context(), 60*time.Second)
			defer stop()
			passed := make(chan struct{})
			seen := make(chan byte, 4)
			go func() {
				peer := NewConn(engine, engine)
				for first := true; ; first = false {
					request, err := peer.ReadRequest(live)
					if err != nil {
						return // The test closed the pipe.
					}
					events, err := ParseBatchEvents(request.Params)
					if err != nil {
						t.Errorf("batch: %v", err)
						return
					}
					for _, event := range events {
						seen <- event[1]
					}
					if first {
						close(passed)
					}
					if err := peer.SendOK(live, request.ID); err != nil {
						return
					}
				}
			}()

			events := splitBatch()
			call := path.open(NewConn(client, client))
			_, err := call(cutContext{Context: live, passed: passed}, events)
			var cut *BatchCutError
			require.ErrorAs(t, err, &cut)
			require.Equal(t, 1, cut.Sent)
			require.ErrorIs(t, err, context.DeadlineExceeded)
			var unsent *NotSentError
			require.NotErrorAs(t, err, &unsent, "a part of the batch was sent")

			_, err = call(live, events[cut.Sent:])
			require.NoError(t, err, "the connection must carry the rest")
			require.Equal(t, byte('a'), <-seen)
			require.Equal(t, byte('b'), <-seen)
			require.Empty(t, seen)
		})
	}
}

// splitBatch returns two events, "a..." and "b...", that need a frame each.
func splitBatch() [][]byte {
	var events [][]byte
	for _, letter := range []byte("ab") {
		event := append([]byte{'"'}, bytes.Repeat([]byte{letter}, 9<<20)...)
		events = append(events, append(event, '"'))
	}
	return events
}

// endedContext is a context that ends, as at its deadline, once ended closes.
type endedContext struct {
	context.Context
	ended chan struct{}
}

func (c endedContext) Done() <-chan struct{} { return c.ended }

func (c endedContext) Err() error {
	select {
	case <-c.ended:
		return context.DeadlineExceeded
	default:
		return nil
	}
}

// TestSplitBatchNamesAFailedPart lets the first of the two frames of a batch over
// MaxMessageSize fail after it was written: its answer comes late, the peer refuses it,
// or the peer closes the connection.
//
// VALIDATES: the late and the refused answer give a BatchCutError that counts the first
// frame as sent and carries the failure. It is no NotSentError, and the connection
// carries the rest, so the peer sees each event once, in order. A connection that ended
// gives its own error, and nothing to go on with.
// PREVENTS: the events behind such an answer dropped by a caller that is not told that
// they were never written.
//
// MUTATION: drop the BatchCutError return for an open connection in
// MuxConn.CallBatchRPC: "late" and "refused" redden. Return true for open when the
// reader has stopped: "closed" reddens.
func TestSplitBatchNamesAFailedPart(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		// answer handles the first frame. It ends the caller's time with expire, and
		// failed closes once the call has returned.
		answer func(peer *Conn, live context.Context, id uint64, expire func(), failed <-chan struct{}) error
		want   error // nil when the peer refuses the frame
		cut    bool
	}{
		{"late", func(peer *Conn, live context.Context, id uint64, expire func(), failed <-chan struct{}) error {
			expire()
			<-failed
			return peer.SendOK(live, id)
		}, context.DeadlineExceeded, true},
		{"refused", func(peer *Conn, live context.Context, id uint64, _ func(), _ <-chan struct{}) error {
			return peer.SendError(live, id, "no")
		}, nil, true},
		{"closed", func(peer *Conn, _ context.Context, _ uint64, _ func(), _ <-chan struct{}) error {
			return peer.Close()
		}, io.EOF, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			client, engine := net.Pipe()
			t.Cleanup(func() { closePipe(t, "client", client); closePipe(t, "engine", engine) })
			live, stop := context.WithTimeout(t.Context(), 60*time.Second)
			defer stop()
			first := endedContext{Context: live, ended: make(chan struct{})}
			failed := make(chan struct{})
			seen := make(chan byte, 4)
			go func() {
				peer := NewConn(engine, engine)
				for answered := false; ; answered = true {
					request, err := peer.ReadRequest(live)
					if err != nil {
						return // One end closed the pipe.
					}
					events, err := ParseBatchEvents(request.Params)
					if err != nil {
						t.Errorf("batch: %v", err)
						return
					}
					for _, event := range events {
						seen <- event[1]
					}
					if answered {
						err = peer.SendOK(live, request.ID)
					} else {
						err = tc.answer(peer, live, request.ID, func() { close(first.ended) }, failed)
					}
					if err != nil {
						return
					}
				}
			}()

			events := splitBatch()
			mux := NewMuxConn(NewConn(client, client))
			_, err := mux.CallBatchRPC(first, events)
			close(failed)
			require.Error(t, err)
			var unsent *NotSentError
			require.NotErrorAs(t, err, &unsent, "a part of the batch was sent")
			if tc.want == nil {
				var refusal *RPCCallError
				require.ErrorAs(t, err, &refusal)
			} else {
				require.ErrorIs(t, err, tc.want)
			}
			var cut *BatchCutError
			if !tc.cut {
				require.NotErrorAs(t, err, &cut, "nothing can follow on a connection that ended")
				return
			}
			require.ErrorAs(t, err, &cut)
			require.Equal(t, 1, cut.Sent)
			require.Error(t, cut.Failure, "the caller must learn that the first part failed")

			_, err = mux.CallBatchRPC(live, events[cut.Sent:])
			require.NoError(t, err, "the connection must carry the rest")
			require.Equal(t, byte('a'), <-seen)
			require.Equal(t, byte('b'), <-seen)
			require.Empty(t, seen)
		})
	}
}

// deadlineWriter takes every write at once and keeps the first write deadline.
type deadlineWriter struct{ deadlines []time.Time }

func (*deadlineWriter) Write(frame []byte) (int, error) { return len(frame), nil }

func (*deadlineWriter) Close() error { return nil }

func (w *deadlineWriter) SetWriteDeadline(deadline time.Time) error {
	w.deadlines = append(w.deadlines, deadline)
	return nil
}

// TestNoWriteGetsMoreThanItsCap writes for a caller with ten minutes left, as a config
// callback can have, and for one with less than WriteTimeMax left.
//
// VALIDATES: the transport gets a write deadline of WriteTimeMax from the write for the
// first caller, and the caller's own deadline for the second. It holds for an ordinary
// write, a batch, and a cancellable write.
// METHOD: the value given to SetWriteDeadline, and no elapsed time.
// PREVENTS: a plugin that stopped reading and holds the connection, and with it every
// event, for as long as one caller is ready to wait.
//
// MUTATION: take the caller's deadline whenever it has one in armWriteCancellation: the
// ten minutes reach the transport.
func TestNoWriteGetsMoreThanItsCap(t *testing.T) {
	t.Parallel()
	for _, path := range writePaths {
		for _, kind := range []struct {
			name string
			mark func(context.Context) context.Context
		}{
			{"ordinary", func(ctx context.Context) context.Context { return ctx }},
			{"cancellable", func(ctx context.Context) context.Context {
				return context.WithValue(ctx, cancellableWriteKey{}, &cancellableWrite{})
			}},
		} {
			t.Run(path.name+"/"+kind.name, func(t *testing.T) {
				t.Parallel()
				long, cancelLong := context.WithTimeout(t.Context(), 10*time.Minute)
				defer cancelLong()
				writer := &deadlineWriter{}
				before := time.Now()
				require.NoError(t, path.write(kind.mark(long), NewConn(newBlockingReader(), writer), 1))
				after := time.Now()
				require.NotEmpty(t, writer.deadlines)
				require.False(t, writer.deadlines[0].Before(before.Add(WriteTimeMax)), "the write must get its whole time")
				require.False(t, writer.deadlines[0].After(after.Add(WriteTimeMax)), "the caller's ten minutes must not reach the transport")

				short, cancelShort := context.WithTimeout(t.Context(), WriteTimeMax-time.Second)
				defer cancelShort()
				own, _ := short.Deadline()
				writer = &deadlineWriter{}
				require.NoError(t, path.write(kind.mark(short), NewConn(newBlockingReader(), writer), 1))
				require.NotEmpty(t, writer.deadlines)
				require.True(t, writer.deadlines[0].Equal(own), "a caller with less time keeps its own deadline")
			})
		}
	}
}

// TestConnClosesAfterAPartialWrite proves that a line cut part-way ends the
// connection, whatever the cause of the cut.
//
// VALIDATES: the caller gets the write's own error, and the next call is told
// that the connection is closed. No timeout closed it, so CloseCause is nil.
// METHOD: the partialRequestConn of TestMuxCancellablePartialWriteEndsStream,
// which delivers one byte and fails, on the ordinary write paths and WriteRawFrame.
// PREVENTS: the next line appended to the first byte of another one.
//
// MUTATION: dropping the partial operand in finishWrite lets the second call
// write, and it answers io.ErrUnexpectedEOF again. "raw" also reddens when
// WriteRawFrame writes past writeFrame.
func TestConnClosesAfterAPartialWrite(t *testing.T) {
	t.Parallel()
	raw := writePath{"raw", func(_ context.Context, conn *Conn, id uint64) error {
		return conn.WriteRawFrame(append(AppendOK(nil, id), '\n'))
	}}
	for _, path := range append(slices.Clone(writePaths), raw) {
		t.Run(path.name, func(t *testing.T) {
			t.Parallel()
			client, engine := net.Pipe()
			t.Cleanup(func() { closePipe(t, "client", client); closePipe(t, "engine", engine) })
			conn := NewConn(client, partialRequestConn{client})
			live, stop := context.WithTimeout(t.Context(), 10*time.Second)
			defer stop()
			seen := peerIDs(live, NewConn(engine, engine))

			require.ErrorIs(t, path.write(live, conn, 1), io.ErrUnexpectedEOF)
			require.ErrorIs(t, path.write(live, conn, 2), io.ErrClosedPipe)
			require.NoError(t, conn.CloseCause())
			got := <-seen
			require.Error(t, got.err, "the peer must see the connection end")
			assert.Empty(t, got.ids, "a line cut part-way must not read as a message")
		})
	}
}
