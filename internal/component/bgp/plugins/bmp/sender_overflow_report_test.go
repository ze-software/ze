package bmp

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
)

// overflowReportHarness wires a session's drain reports into a BMPPlugin the
// way sender_config.go does, with the metrics and the WARN log captured.
type overflowReportHarness struct {
	bp           *BMPPlugin
	reg          *bmpTestMetrics
	logs         *bmpSyncWriter
	issues       *issuequeue.Queue
	drainReports atomic.Int32
	reported     chan struct{}
}

func newOverflowReportHarness(t *testing.T) *overflowReportHarness {
	t.Helper()
	h := &overflowReportHarness{reg: &bmpTestMetrics{}, logs: &bmpSyncWriter{}, reported: make(chan struct{}, 1)}
	SetMetricsRegistry(h.reg)
	t.Cleanup(func() { SetMetricsRegistry(nil) })
	prevLogger := logger()
	setLogger(slog.New(slog.NewTextHandler(h.logs, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { setLogger(prevLogger) })
	h.issues = issuequeue.Start(&bmpTestPublisher{})
	t.Cleanup(h.issues.Stop)
	h.bp = &BMPPlugin{issues: h.issues, stopCh: make(chan struct{})}
	return h
}

// wire makes ss report drain failures through the plugin, counting them.
func (h *overflowReportHarness) wire(ss *senderSession) {
	ss.reportWriteFailure = func(collector, message string, err error) {
		h.drainReports.Add(1)
		h.bp.reportSenderWriteFailure(collector, message, err)
		select {
		case h.reported <- struct{}{}:
		default:
		}
	}
}

func (h *overflowReportHarness) drops(labels ...string) float64 {
	vec := h.reg.vecs[metricBMPMessageDrops]
	if vec == nil {
		return 0
	}
	return vec.value(labels...)
}

// blockDrain queues one Route Monitoring on ss and waits until the drain is
// blocked inside its write to the wedged connection.
func blockDrain(t *testing.T, ss *senderSession, conn *wedgedConn) {
	t.Helper()
	body := bytes.Repeat([]byte{0xEE}, 500)
	require.NoError(t, ss.writeRouteMonitoring(testPeerHeader(), msgtype.TypeUPDATE, body))
	waitFor(t, 10*time.Second, func() bool { return conn.writeCount() > 0 })
}

func TestBMPOverflowDuringBlockedWriteReportsOnce(t *testing.T) {
	// VALIDATES: one transmit-queue overflow, which only happens while the
	// drain's write is blocked, produces exactly one WARN under
	// doctor-bmp-sender-delivery-failed and one drop (reason queue-overflow).
	// The drain's in-flight write, failed by the overflow's own close, is not
	// reported again as a write-error.
	// PREVENTS: every overflow counting twice in ze_bmp_message_drops_total and
	// raising a second, false "drain write-error" doctor event.
	h := newOverflowReportHarness(t)
	wedged := newWedgedConn()
	ss := newTestSession(t, "overflow-once", wedged)
	ss.txLimit = 4096 // set before the first enqueue creates the queue
	h.wire(ss)

	blockDrain(t, ss, wedged)
	body := bytes.Repeat([]byte{0xEE}, 500)
	var overflow error
	for range 200 {
		err := ss.writeRouteMonitoring(testPeerHeader(), msgtype.TypeUPDATE, body)
		if errors.Is(err, errQueueOverflow) {
			overflow = err
			break
		}
		require.NoError(t, err)
	}
	require.ErrorIs(t, overflow, errQueueOverflow, "the 4096-byte queue never overflowed")
	// The producer's own report, as handleSenderUpdate makes it.
	h.bp.reportSenderWriteFailure(ss.name, bmpMsgKindRouteMonitoring, overflow)

	// Barrier: publish a second connection and queue one message on it. The
	// one drain goroutine writes it only after it has finished handling the
	// failed write on the overflowed connection, so the counts below are final.
	next := newRecordingConn()
	frame := []byte{Version, 0, 0, 0, 6, MsgInitiation}
	ss.writeMu.Lock()
	ss.connMu.Lock()
	ss.conn = next
	ss.connMu.Unlock()
	err := ss.enqueueLocked(frame)
	ss.writeMu.Unlock()
	require.NoError(t, err)
	waitFor(t, 10*time.Second, func() bool { return bytes.Equal(next.written(), frame) })
	h.issues.Flush()

	assert.Equal(t, int32(0), h.drainReports.Load(), "the drain reported the write the overflow's close failed")
	assert.Equal(t, float64(1), h.drops(ss.name, bmpMsgKindRouteMonitoring, dropReasonQueueOverflow))
	assert.Equal(t, float64(0), h.drops(ss.name, bmpMsgKindDrain, dropReasonWriteError))
	assert.Equal(t, 1, strings.Count(h.logs.String(), "code="+codeDoctorBMPSenderDeliveryFailed),
		"one overflow must log one delivery-failed WARN:\n%s", h.logs.String())
}

func TestBMPWriteErrorOnUnresetConnectionStillReports(t *testing.T) {
	// VALIDATES: a drain write that fails on a connection the overflow path did
	// not close (here the collector side goes away mid-write) is still reported
	// once, as a drain write-error.
	// PREVENTS: the overflow de-duplication swallowing a real write failure.
	h := newOverflowReportHarness(t)
	wedged := newWedgedConn()
	ss := newTestSession(t, "write-error", wedged)
	h.wire(ss)

	blockDrain(t, ss, wedged)
	// The collector disconnects while the write is blocked: nobody reset this
	// connection, so its write failure is the drain's to report.
	require.NoError(t, wedged.Close())

	select {
	case <-h.reported:
	case <-time.After(10 * time.Second):
		t.Fatal("the drain never reported the write that failed on an un-reset connection")
	}
	h.issues.Flush()

	assert.Equal(t, int32(1), h.drainReports.Load())
	assert.Equal(t, float64(1), h.drops(ss.name, bmpMsgKindDrain, dropReasonWriteError))
}
