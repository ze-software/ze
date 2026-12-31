// Design: docs/architecture/api/ipc_protocol.md -- what an expired write costs a plugin.
// Related: sdk_current_selection.go -- sendIndependentWireReply
// Related: sdk_filter_worker.go -- filterWorker.answer
// Related: sdk_dispatch.go -- connectionEnd

package sdk

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"net"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	writeExpiryTestTimeout = 10 * time.Second
	probeMethod            = "ze-plugin-engine:probe"
)

// overdueContext is a context whose deadline has passed and which has not ended, so
// a message under it is refused before its write. It stands for an answer whose time
// ran out behind another writer.
type overdueContext struct {
	context.Context
	deadline time.Time
}

func (c overdueContext) Deadline() (time.Time, bool) { return c.deadline, true }

// requireLiveConnection sends one request of the plugin and answers it.
func requireLiveConnection(t *testing.T, ctx context.Context, p *Plugin, engine *engineSide) {
	t.Helper()
	answered := make(chan error, 1)
	go func() { answered <- p.callEngine(ctx, probeMethod, nil) }()
	request := readEngineRequest(t, ctx, engine.mux)
	require.NotNil(t, request, "the connection ended")
	require.Equal(t, probeMethod, request.Method)
	require.NoError(t, engine.mux.SendOK(ctx, request.ID))
	require.NoError(t, <-answered)
}

// sdkWarnings counts the SDK warnings about plugin that start with prefix.
func sdkWarnings(t *testing.T, plugin, prefix string) int {
	t.Helper()
	entries, err := slogutil.GlobalLogRing().Snapshot(0, testLogLevelWarn, "plugin.sdk")
	require.NoError(t, err)
	count := 0
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Message, prefix) {
			continue
		}
		attributes, err := entry.Attributes()
		require.NoError(t, err)
		if attributes["plugin"] == plugin {
			count++
		}
	}
	return count
}

// TestSnapshotRefusalOutlivesTheRequestDeadline asks each snapshot worker that shares
// sendIndependentWireReply a question whose work deadline has passed, twice.
//
// VALIDATES: the engine gets the refusal both times, so the first one left the
// connection open, and the worker reports no failure.
// PREVENTS: a late question that ends the plugin on a healthy connection.
//
// MUTATION: bound the reply by the deadline-ms of the request again: the first
// refusal is never written, so the first call does not end with it.
func TestSnapshotRefusalOutlivesTheRequestDeadline(t *testing.T) {
	past := time.Now().Add(-time.Second).UnixMilli()
	offer := sdkCurrentExportOfferInput()
	offer.DeadlineMS = past
	for _, tc := range []struct {
		name, method string
		input        any
		start        func(context.Context, *Plugin) (func() error, error)
	}{
		{"current-selection", rpc.MethodCurrentSelection, rpc.CurrentSelectionInput{
			Destination: "192.0.2.1", DestinationSession: 7, DeadlineMS: past,
			Keys: []rpc.CurrentSelectionKey{{Family: "ipv4 unicast", KeyNLRI: []byte{0}, Revision: 3}},
		}, func(ctx context.Context, p *Plugin) (func() error, error) {
			p.OnCurrentSelection(func(context.Context, rpc.CurrentSelectionInput) (*rpc.CurrentSelectionOutput, error) {
				panic("a question whose deadline passed reached the handler")
			})
			return p.startCurrentSelectionWorker(ctx)
		}},
		{"current-export-offer", rpc.MethodCurrentExportOffer, offer, func(ctx context.Context, p *Plugin) (func() error, error) {
			p.OnCurrentExportOffer(func(context.Context, rpc.CurrentExportOfferInput) (*rpc.CurrentExportOfferOutput, error) {
				panic("a question whose deadline passed reached the handler")
			})
			return p.startCurrentExportOfferWorker(ctx)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, engine := newTestPair(t)
			ctx, cancel := context.WithTimeout(t.Context(), writeExpiryTestTimeout)
			defer cancel()
			stop, err := tc.start(ctx, p)
			require.NoError(t, err)
			for range 2 {
				_, err = engine.mux.CallRPC(ctx, tc.method, tc.input)
				require.ErrorContains(t, err, "deadline expired")
			}
			require.NoError(t, stop())
		})
	}
}

// TestUnsentAnswerKeepsTheConnection gives each worker an answer whose time ran out
// before its write.
//
// VALIDATES: the answer is dropped with one warning, no failure is kept, and the
// connection carries the next request.
// PREVENTS: a plugin that ends because other messages held a healthy connection.
//
// MUTATION: drop the rpc.NotSentError branch of filterWorker.answer, or the one of
// sendIndependentWireReply: the worker closes the connection.
func TestUnsentAnswerKeepsTheConnection(t *testing.T) {
	for _, tc := range []struct {
		name, warning string
		answer        func(context.Context, *Plugin, *atomic.Pointer[error])
	}{
		{"unsent-snapshot", "answer to the engine dropped", func(ctx context.Context, p *Plugin, failure *atomic.Pointer[error]) {
			sendIndependentWireReply(ctx, p, failure, &rpc.Request{ID: 7, Method: rpc.MethodCurrentSelection}, nil, nil)
		}},
		{"unsent-filter", "filter answer dropped", func(ctx context.Context, p *Plugin, failure *atomic.Pointer[error]) {
			worker := &filterWorker{plugin: p}
			verdicts := json.RawMessage(`{}`)
			worker.answer(ctx, &rpc.Request{ID: 7, Method: callbackFilterUpdate}, &verdicts, nil)
			failure.Store(worker.failure.Load())
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, engine := newTestPair(t)
			p.name = tc.name
			ctx, cancel := context.WithTimeout(t.Context(), writeExpiryTestTimeout)
			defer cancel()
			late := overdueContext{Context: ctx, deadline: time.Now().Add(-time.Millisecond)}
			var failure atomic.Pointer[error]
			warned := sdkWarnings(t, tc.name, tc.warning) // The log ring outlives one run of the test.
			tc.answer(late, p, &failure)
			require.Nil(t, failure.Load(), "an answer that was never sent is no failure of the connection")
			require.Equal(t, warned+1, sdkWarnings(t, tc.name, tc.warning))
			requireLiveConnection(t, ctx, p, engine)
		})
	}
}

// timedOutConn fails every write with the transport's own timeout once stalled is
// set, as a socket does whose peer reads nothing.
type timedOutConn struct {
	net.Conn
	stalled atomic.Bool
}

func (c *timedOutConn) Write(frame []byte) (int, error) {
	if c.stalled.Load() {
		return 0, os.ErrDeadlineExceeded
	}
	return c.Conn.Write(frame)
}

// TestRunNamesTheWriteTimeout ends the connection of a running plugin by a write that
// times out, and by a close of the engine.
//
// VALIDATES: Run returns the write timeout, so the plugin exits as a failure that
// names it. The close of the engine stays a clean stop.
// PREVENTS: a plugin that stopped because the engine read nothing and exits 0.
//
// MUTATION: return rpc.ErrMuxConnClosed from connectionEnd in every case: Run
// returns nil after the timeout.
func TestRunNamesTheWriteTimeout(t *testing.T) {
	for _, tc := range []struct {
		name string
		end  func(*testing.T, context.Context, *Plugin, *timedOutConn, *engineSide)
		want error
	}{
		{"write timeout", func(t *testing.T, ctx context.Context, p *Plugin, conn *timedOutConn, _ *engineSide) {
			t.Helper()
			conn.stalled.Store(true)
			require.ErrorIs(t, p.callEngine(ctx, probeMethod, nil), context.DeadlineExceeded)
		}, os.ErrDeadlineExceeded},
		{"engine closes", func(t *testing.T, _ context.Context, _ *Plugin, _ *timedOutConn, engine *engineSide) {
			t.Helper()
			require.NoError(t, engine.mux.Close())
		}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pluginEnd, engineEnd := net.Pipe()
			conn := &timedOutConn{Conn: pluginEnd}
			p := NewWithConn("write-timeout", conn)
			engine := &engineSide{mux: rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd))}
			t.Cleanup(func() {
				p.Close()          //nolint:errcheck // test cleanup
				engine.mux.Close() //nolint:errcheck // test cleanup
			})
			ctx, cancel := context.WithTimeout(t.Context(), writeExpiryTestTimeout)
			defer cancel()
			ended := make(chan error, 1)
			go func() { ended <- p.Run(ctx, &Registration{}) }()
			completeStartup(t, ctx, engine)
			// Only the event loop answers an unknown callback, so Run has reached it.
			require.ErrorContains(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:probe", nil), "unknown method")

			tc.end(t, ctx, p, conn, engine)
			select {
			case err := <-ended:
				if tc.want == nil {
					require.NoError(t, err)
					return
				}
				require.ErrorIs(t, err, tc.want)
				require.ErrorContains(t, err, "a write did not end in time")
			case <-ctx.Done():
				t.Fatal("Run did not return")
			}
		})
	}
}

// nearContext is a context whose deadline is always half a second away. A write under it
// begins however long the machine stalled before, and ends after the one second that
// every write gets.
type nearContext struct{ context.Context }

func (nearContext) Deadline() (time.Time, bool) { return time.Now().Add(time.Second / 2), true }

// orderConn records the order of the writes and closes of a transport.
type orderConn struct {
	net.Conn
	mu        sync.Mutex
	recording bool
	order     []string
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

// TestMeasuredPluginClosesTheTransportFirst sends one request over TLS to a peer that
// never reads, on the connection a forked plugin's runner hands over with a publisher.
//
// VALIDATES: after the write timed out, the transport under TLS is closed before
// anything else is written to it.
// METHOD: the order of the writes and closes on that transport, and no time.
// PREVENTS: a close alert that waits five more seconds for such a peer.
//
// MUTATION: return conn from transportOf: the metricsConn hides the transport, so the
// close alert is the second write.
func TestMeasuredPluginClosesTheTransportFirst(t *testing.T) {
	// The server is here for its certificate only.
	issuer := httptest.NewTLSServer(nil)
	issuer.Close()
	roots := x509.NewCertPool()
	roots.AddCert(issuer.Certificate())

	pluginEnd, engineEnd := net.Pipe()
	transport := &orderConn{Conn: pluginEnd}
	client := tls.Client(transport, &tls.Config{RootCAs: roots, ServerName: "example.com", MinVersion: tls.VersionTLS13})
	// A session ticket would wait on the pipe for a client that has no reason to read.
	server := tls.Server(engineEnd, &tls.Config{
		Certificates: issuer.TLS.Certificates, MinVersion: tls.VersionTLS13, SessionTicketsDisabled: true,
	})
	t.Cleanup(func() {
		pluginEnd.Close() //nolint:errcheck // test cleanup
		engineEnd.Close() //nolint:errcheck // test cleanup
	})
	ctx, cancel := context.WithTimeout(t.Context(), writeExpiryTestTimeout)
	defer cancel()
	accepted := make(chan error, 1)
	go func() { accepted <- server.HandshakeContext(ctx) }()
	require.NoError(t, client.HandshakeContext(ctx))
	require.NoError(t, <-accepted)
	transport.mu.Lock()
	transport.recording = true
	transport.mu.Unlock()

	p := NewWithConn("measured", ConnWithMetrics(client, nil))
	require.ErrorIs(t, p.callEngine(nearContext{t.Context()}, probeMethod, nil), context.DeadlineExceeded)

	transport.mu.Lock()
	defer transport.mu.Unlock()
	require.GreaterOrEqual(t, len(transport.order), 2)
	require.Equal(t, []string{"write", "close"}, transport.order[:2])
}
