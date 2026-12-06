// Design: docs/architecture/forward-congestion-pool.md -- panic teardown and AIGP batch receipt integrity
// RFC: standards/rfc/short/rfc4271.md -- Section 6.7 Cease NOTIFICATION on fatal internal failure
// RFC: standards/rfc/short/rfc7311.md -- Section 3.4.3 AIGP re-advertisement on distance change
// Related: forward_pool.go -- safeBatchHandle, teardownPeerAfterForwardPanic, fwdBatchHandler

package reactor

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"log/slog"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// TestSafeBatchHandlePanicTearsDownPeerSessionAndLogsStack proves that a panic
// recovered inside fwdPool.safeBatchHandle logs an Error carrying the declared
// internal-defect doctor code AND stack trace, and tears down the affected
// peer's session with NOTIFICATION Cease / Unspecific instead of leaving the
// peer Established with a silent hole in what it was sent.
//
// VALIDATES: AC-23 (silent-fall-through 2026-11-14).
func TestSafeBatchHandlePanicTearsDownPeerSessionAndLogsStack(t *testing.T) {
	settings := NewPeerSettings(netip.MustParseAddr("192.0.2.44"), 65001, 65002, 0x0102032c)
	peer := NewPeer(settings)
	session := NewSession(settings)
	establishUpdateReadFixture(t, session)
	peer.mu.Lock()
	peer.session = session
	peer.mu.Unlock()
	peer.setState(PeerStateEstablished)

	client, wireCh, drainErr := pipeSession(t, session)
	defer func() { _ = client.Close() }()

	// Capture fwdLogger output to assert doctor code and stack trace.
	var logBuf bytes.Buffer
	var logMu sync.Mutex
	prevLogger := fwdLogger
	fwdLogger = func() *slog.Logger {
		return slog.New(slog.NewTextHandler(&lockedBuffer{mu: &logMu, buf: &logBuf}, &slog.HandlerOptions{Level: slog.LevelError}))
	}
	t.Cleanup(func() { fwdLogger = prevLogger })

	doneCalled := make(chan struct{})
	pool := newFwdPool(func(_ fwdKey, _ []fwdItem) {
		panic("injected forward batch panic")
	}, fwdPoolConfig{chanSize: 8, idleTimeout: time.Second})
	t.Cleanup(pool.Stop)

	key := fwdKey{peerAddr: settings.PeerKey()}
	require.True(t, pool.Dispatch(key, &fwdItem{
		peer:    peer,
		session: session,
		done:    func() { close(doneCalled) },
	}))

	select {
	case <-doneCalled:
	case <-time.After(5 * time.Second):
		t.Fatal("done callback did not run after recovered forward panic")
	}

	// Peer must leave Established and receive NOTIFICATION Cease / Unspecific
	// followed by TCP close.
	require.NotEqual(t, PeerStateEstablished, peer.State(),
		"recovered forward panic must not leave the peer Established with a silent route hole")
	require.Equal(t, fsm.StateIdle, session.State(),
		"recovered forward panic must tear down the session FSM")

	select {
	case err := <-drainErr:
		if err != nil && !errors.Is(err, io.EOF) {
			t.Fatalf("unexpected pipe drain error: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("peer connection did not close after recovered forward panic")
	}

	wire := <-wireCh
	require.GreaterOrEqual(t, len(wire), message.HeaderLen+2, "peer must receive a NOTIFICATION before close")
	msgLen := int(binary.BigEndian.Uint16(wire[16:18]))
	require.Equal(t, byte(msgtype.TypeNOTIFICATION), wire[18], "teardown message must be NOTIFICATION")
	require.LessOrEqual(t, msgLen, len(wire))
	assert.Equal(t, byte(message.NotifyCease), wire[message.HeaderLen], "NOTIFICATION code must be Cease")
	assert.Equal(t, message.NotifyCeaseUnspecific, wire[message.HeaderLen+1], "NOTIFICATION subcode must be Unspecific")

	logMu.Lock()
	logged := logBuf.String()
	logMu.Unlock()
	assert.Contains(t, logged, diagnostic.CodeDoctorInternalDefect, "panic log must carry declared doctor code")
	assert.Contains(t, logged, "stack=", "panic log must include a stack trace")
	assert.Contains(t, logged, "injected forward batch panic")
}

type lockedBuffer struct {
	mu  *sync.Mutex
	buf *bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

// TestFwdBatchHandlerPreservesEarlierAIGPReceiptOnNonRetiringError proves that
// when a later item in a forward batch returns an error that does NOT retire
// the session (e.g., a framing/filter error), earlier items whose bytes were
// already buffered are flushed and their AIGP write receipts are committed so
// a subsequent IGP distance change still re-advertises them (RFC 7311 §3.4.3).
//
// VALIDATES: AC-23 (error-path-discards-data-already-received 2026-10-24).
func TestFwdBatchHandlerPreservesEarlierAIGPReceiptOnNonRetiringError(t *testing.T) {
	f := newAIGPReplayFixture(t, nil)
	key := fwdKey{peerAddr: f.destination.Settings().PeerKey()}
	// Replace fwdPool so the first real AIGP item runs inside fwdBatchHandler
	// alongside a trailing non-retiring failing item while its cache retain and
	// pool handles are live.
	f.r.fwdPool.Stop()
	batchRan := make(chan struct{}, 1)
	reAdvDone := make(chan struct{}, 1)
	var injectedFailure sync.Once
	pool := newFwdPool(func(k fwdKey, items []fwdItem) {
		hasReal := false
		for i := range items {
			if items[i].peer != nil {
				hasReal = true
				break
			}
		}
		if !hasReal {
			return
		}
		first := false
		injectedFailure.Do(func() {
			first = true
			// Truncated body (withdrawn length 16 in 2 bytes) fails
			// writeRawUpdateBody WITHOUT retiring the session.
			failingItem := fwdItem{
				peer:      f.destination,
				session:   f.destination.currentSession(),
				rawBodies: [][]byte{{0x00, 0x10}},
			}
			batch := append(append([]fwdItem(nil), items...), failingItem)
			fwdBatchHandler(k, batch)
			batchRan <- struct{}{}
		})
		if !first {
			fwdBatchHandler(k, items)
			select {
			case reAdvDone <- struct{}{}:
			default:
			}
		}
	}, fwdPoolConfig{chanSize: 8, idleTimeout: time.Second})
	t.Cleanup(pool.Stop)
	pool.registerOutgoingPool(key, 4096)
	f.r.fwdPool = pool

	f.metric(7)
	id := f.receive(t, f.body(t, 100))
	f.forward(t, id)

	select {
	case <-batchRan:
	case <-time.After(5 * time.Second):
		t.Fatal("initial AIGP batch did not execute")
	}

	// Session must NOT be retired, item 0 must have flushed onto the socket,
	// and item 0's AIGP receipt must be committed in f.r.aigp.advertised.
	require.Nil(t, f.destination.currentSession().writeFailed,
		"a non-retiring item error must leave the session alive")
	initial := aigpSocketBodies(t, f.conn)
	require.Len(t, initial, 1, "item 0's accepted UPDATE must flush onto the wire")
	metric, present := aigpReceivedMetric(t, initial[0])
	require.True(t, present)
	require.Equal(t, uint64(107), metric)

	f.r.aigp.mu.Lock()
	advertisedCount := len(f.r.aigp.advertised)
	f.r.aigp.mu.Unlock()
	require.Equal(t, 1, advertisedCount,
		"item 0's AIGP write receipt must be committed rather than discarded by the deferred cleanup")

	// Prove end-to-end RFC 7311 §3.4.3 re-advertisement on a later distance change.
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() { defer close(stopped); f.r.runAIGPAdvertisements(ctx) }()
	t.Cleanup(func() { cancel(); <-stopped })

	f.metric(11)
	select {
	case <-reAdvDone:
	case <-time.After(5 * time.Second):
		t.Fatal("AIGP distance change did not re-advertise item 0 after earlier batch error")
	}

	bodies := aigpSocketBodies(t, f.conn)
	require.Len(t, bodies, 2, "item 0 must be re-advertised with the new AIGP metric")
	metric, present = aigpReceivedMetric(t, bodies[1])
	require.True(t, present)
	assert.Equal(t, uint64(111), metric)
}
