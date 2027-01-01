// Design: docs/architecture/doctor-and-health-checks.md -- unit tests for bgp-bmp runtime doctor checks and transient events.
// Related: doctor_runtime.go -- Stage 1 runtime doctor check implementation.
// Related: error_report.go -- transient issuequeue reporting for BMP.

package bmp

import (
	"bytes"
	"encoding/binary"
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

func captureBMPLogs(t *testing.T) *bmpSyncWriter {
	t.Helper()
	logs := &bmpSyncWriter{}
	prev := logger()
	setLogger(slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { setLogger(prev) })
	return logs
}

// waitForCollectorDownLogged waits until the sender session has both recorded
// why its collector is down and written the coded warning for it. run() records
// the reason first and logs second, on its own goroutine, so a test that reads
// the captured log as soon as downReason answers can read it before the warning
// is written. The wait proves nothing by itself: the caller still asserts the
// code in the log and the doctor finding.
func waitForCollectorDownLogged(t *testing.T, ss *senderSession, logs *bmpSyncWriter) {
	t.Helper()
	waitFor(t, 3*time.Second, func() bool {
		if ss.downReason() == "" {
			return false
		}
		return strings.Contains(logs.String(), "code="+codeDoctorBMPCollectorDown)
	})
}

func startTestIssueQueue(t *testing.T) (*bmpTestPublisher, *issuequeue.Queue) {
	t.Helper()
	pub := &bmpTestPublisher{}
	q := issuequeue.Start(pub)
	t.Cleanup(q.Stop)
	return pub, q
}

func snapshotIssues(pub *bmpTestPublisher) []sdk.Issue {
	pub.mu.Lock()
	defer pub.mu.Unlock()
	return append([]sdk.Issue(nil), pub.raises...)
}

type failingAcceptListener struct {
	addr     net.Addr
	err      error
	closed   chan struct{}
	closeOne sync.Once
}

func (l *failingAcceptListener) Accept() (net.Conn, error) {
	return nil, l.err
}

func (l *failingAcceptListener) Close() error {
	l.closeOne.Do(func() { close(l.closed) })
	return nil
}

func (l *failingAcceptListener) Addr() net.Addr {
	return l.addr
}

type failingEmitBus struct {
	emitErr error
}

func (b *failingEmitBus) Emit(_, _ string, _ any) (int, error) {
	return 0, b.emitErr
}

func (b *failingEmitBus) Subscribe(_, _ string, _ func(any)) func() {
	return func() {}
}

// TestDoctorBMPCheckDispatch verifies that doctorCheck rejects unknown check
// names with an operator error and returns no findings for a healthy plugin.
func TestDoctorBMPCheckDispatch(t *testing.T) {
	bp := &bmpPlugin{state: newBMPState(), stopCh: make(chan struct{})}

	diags, err := bp.doctorCheck(bmpRuntimeDoctorName)
	require.NoError(t, err)
	assert.Empty(t, diags)

	_, err = bp.doctorCheck("unknown-check")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown-check")
}

// TestDoctorBMPReceiverNotListening verifies AC-25: bind failures and
// unexpected accept-loop exits report SeverityError under
// doctor-bmp-receiver-not-listening, clean reload closes do not report, and
// rebinding or removing the listener clears the finding.
//
// VALIDATES: AC-25 (doctor-bmp-receiver-not-listening runtime half).
// PREVENTS: a failed BMP receiver listener going unreported in ze doctor, or a
// deliberate reload close leaving a stale error.
func TestDoctorBMPReceiverNotListening(t *testing.T) {
	t.Run("bind_failure_and_recovery", func(t *testing.T) {
		logs := captureBMPLogs(t)
		bp := receiverBindPlugin(t)
		holder := receiverBindListen(t)
		addr := holder.Addr().String()

		err := bp.applyReceiverConfig(receiverBindConfig(t, "4", map[string]string{"main": addr}))
		require.Error(t, err)
		assert.Contains(t, logs.String(), "code="+codeDoctorBMPReceiverNotListening)

		diags, checkErr := bp.doctorCheck(bmpRuntimeDoctorName)
		require.NoError(t, checkErr)
		require.Len(t, diags, 1)
		assert.Equal(t, codeDoctorBMPReceiverNotListening, diags[0].Code)
		assert.Equal(t, doctorSeverityError, diags[0].Severity)
		assert.Contains(t, diags[0].Message, addr)
		assert.Equal(t, "delete environment bmp server main", diags[0].Fix)

		// Free the port and apply again -> clears the finding.
		require.NoError(t, holder.Close())
		require.NoError(t, bp.applyReceiverConfig(receiverBindConfig(t, "4", map[string]string{"main": addr})))
		diags, checkErr = bp.doctorCheck(bmpRuntimeDoctorName)
		require.NoError(t, checkErr)
		assert.Empty(t, diags)
	})

	t.Run("bind_failure_cleared_on_removal", func(t *testing.T) {
		bp := receiverBindPlugin(t)
		holder := receiverBindListen(t)
		addr := holder.Addr().String()

		require.Error(t, bp.applyReceiverConfig(receiverBindConfig(t, "4", map[string]string{"main": addr})))
		require.Len(t, bp.runtimeDoctorCheck(), 1)

		// Disable receiver -> clears the failed address from listenerErrors.
		require.NoError(t, bp.applyReceiverConfig(&receiverConfig{}))
		assert.Empty(t, bp.runtimeDoctorCheck())
	})

	t.Run("unexpected_accept_exit_vs_clean_reload_close", func(t *testing.T) {
		logs := captureBMPLogs(t)
		bp := receiverBindPlugin(t)

		// Clean reload close: listener removed from bp.listeners before accept error.
		staleLn := &failingAcceptListener{
			addr:   &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 11019},
			err:    errors.New("use of closed network connection"),
			closed: make(chan struct{}),
		}
		bp.acceptLoop("127.0.0.1:11019", staleLn)
		assert.Empty(t, bp.runtimeDoctorCheck(), "clean reload close must not report receiver-not-listening")

		// Unexpected accept exit while listener is still current.
		const failedAddr = "127.0.0.1:11020"
		boomLn := &failingAcceptListener{
			addr:   &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 11020},
			err:    errors.New("too many open files"),
			closed: make(chan struct{}),
		}
		bp.mu.Lock()
		bp.listeners = map[string]net.Listener{failedAddr: boomLn}
		bp.mu.Unlock()

		bp.acceptLoop(failedAddr, boomLn)
		assert.Contains(t, logs.String(), "code="+codeDoctorBMPReceiverNotListening)

		diags := bp.runtimeDoctorCheck()
		require.Len(t, diags, 1)
		assert.Equal(t, codeDoctorBMPReceiverNotListening, diags[0].Code)
		assert.Equal(t, doctorSeverityError, diags[0].Severity)
		assert.Contains(t, diags[0].Message, failedAddr)
		assert.Contains(t, diags[0].Message, "too many open files")
		assert.Equal(t, fixShowBMPSessions, diags[0].Fix)
	})
}

// TestDoctorBMPReceiverFull verifies AC-26: hitting max-sessions logs WARN with
// doctor-bmp-receiver-full, reports SeverityWarning naming address, cap, and
// refused count with Fix naming max-sessions, and clears when max-sessions is
// raised.
//
// VALIDATES: AC-26 (doctor-bmp-receiver-full).
// PREVENTS: refused BMP routers going unnoticed in ze doctor.
func TestDoctorBMPReceiverFull(t *testing.T) {
	logs := captureBMPLogs(t)
	bp := receiverBindPlugin(t)

	addr := receiverBindAvailableAddress(t)
	require.NoError(t, bp.applyReceiverConfig(receiverBindConfig(t, "1", map[string]string{"main": addr})))
	assert.Empty(t, bp.runtimeDoctorCheck())

	// First router fills the single slot; send Initiation so the session is definitely active.
	first := receiverBindDial(t, addr)
	receiverBindSendName(t, bp, first, "router-1")

	// Second router hits max-sessions and is rejected.
	second := receiverBindDial(t, addr)
	_ = second.SetReadDeadline(time.Now().Add(3 * time.Second))
	buf := make([]byte, 1)
	_, _ = second.Read(buf)

	waitFor(t, 3*time.Second, func() bool {
		return len(bp.runtimeDoctorCheck()) > 0
	})

	assert.Contains(t, logs.String(), "code="+codeDoctorBMPReceiverFull)
	diags := bp.runtimeDoctorCheck()
	require.Len(t, diags, 1)
	assert.Equal(t, codeDoctorBMPReceiverFull, diags[0].Code)
	assert.Equal(t, doctorSeverityWarning, diags[0].Severity)
	assert.Contains(t, diags[0].Message, addr)
	assert.Contains(t, diags[0].Message, "(1)")
	assert.Contains(t, diags[0].Message, "refused 1")
	assert.Contains(t, diags[0].Fix, "max-sessions")
	assert.Equal(t, fixSetBMPMaxSessions, diags[0].Fix)

	// Raising max-sessions clears the refusal finding.
	require.NoError(t, bp.applyReceiverConfig(receiverBindConfig(t, "2", map[string]string{"main": addr})))
	assert.Empty(t, bp.runtimeDoctorCheck())
}

// TestDoctorBMPMalformedMessage verifies AC-27: bad common header, invalid
// length, oversized length, malformed body decode, and too-short Route
// Monitoring UPDATE each log WARN with doctor-bmp-malformed-message and raise a
// transient event via issuequeue naming the router and what was malformed.
//
// VALIDATES: AC-27 (doctor-bmp-malformed-message, bmp half).
// PREVENTS: malformed BMP frames dropping silently or bypassing issuequeue.
func TestDoctorBMPMalformedMessage(t *testing.T) {
	logs := captureBMPLogs(t)
	pub, q := startTestIssueQueue(t)
	bp := &bmpPlugin{
		issues: q,
		state:  newBMPState(),
		stopCh: make(chan struct{}),
	}

	sendFrame := func(frame []byte) {
		sConn, rConn := net.Pipe()
		go func() {
			_, _ = rConn.Write(frame)
			_ = rConn.Close()
		}()
		bp.handleSession(sConn)
	}

	// 1. Bad common header (invalid BMP version 99).
	sendFrame([]byte{99, 0, 0, 0, 6, MsgInitiation})

	// 2. Invalid length (< CommonHeaderSize).
	sendFrame([]byte{Version, 0, 0, 0, 2, MsgInitiation})

	// 3. Message too large (> maxBMPMsgSize).
	var bigHdr [CommonHeaderSize]byte
	bigHdr[0] = Version
	binary.BigEndian.PutUint32(bigHdr[1:5], uint32(maxBMPMsgSize+10))
	bigHdr[5] = MsgInitiation
	sendFrame(bigHdr[:])

	// 4. Malformed body decode (Initiation TLV claims 100 bytes but body has 4).
	badInit := []byte{Version, 0, 0, 0, 10, MsgInitiation, 0, 1, 0, 100}
	sendFrame(badInit)

	// 5. Route Monitoring with too-short BGP UPDATE.
	bp.processRouteMonitoring("198.51.100.9:11019", &RouteMonitoring{
		Peer:      bmpEventPeerHeader(9),
		BGPUpdate: []byte{0x01, 0x02},
	})

	q.Flush()

	out := logs.String()
	assert.Contains(t, out, "code="+codeDoctorBMPMalformedMessage)

	raises := snapshotIssues(pub)
	require.Len(t, raises, 5, "expected one transient issue per malformed case")
	for _, issue := range raises {
		assert.Equal(t, codeDoctorBMPMalformedMessage, issue.Code)
		assert.Equal(t, rpc.ReportError, issue.Severity)
		assert.Equal(t, fixShowBMPSessions, issue.Fix)
	}
	assert.Contains(t, raises[0].Message, "bad BMP common header")
	assert.Contains(t, raises[1].Message, "invalid BMP message length")
	assert.Contains(t, raises[2].Message, "exceeds maximum")
	assert.Contains(t, raises[3].Message, "decode failed")
	assert.Equal(t, "198.51.100.9:11019", raises[4].Subject)
	assert.Contains(t, raises[4].Message, "198.51.100.9:11019")
	assert.Contains(t, raises[4].Message, "too short")
}

// TestDoctorBMPCollectorDown verifies AC-28: a collector is not reported during
// its first connect attempt, is reported as SeverityWarning after connect or
// Initiation failure, and clears once connected or removed from config.
//
// VALIDATES: AC-28 (doctor-bmp-collector-down).
// PREVENTS: false warnings during initial startup or missed down collectors.
func TestDoctorBMPCollectorDown(t *testing.T) {
	t.Run("first_attempt_not_reported_then_connect_failure_and_removal", func(t *testing.T) {
		logs := captureBMPLogs(t)
		closedAddr := receiverBindAvailableAddress(t)
		host, port, err := net.SplitHostPort(closedAddr)
		require.NoError(t, err)

		ss := newSenderSession("col-down", collectorConfig{Address: host, Port: port, SourceAddress: "auto"})
		ss.retryWait = 20 * time.Millisecond
		bp := &bmpPlugin{
			senders: []*senderSession{ss},
			stopCh:  make(chan struct{}),
		}
		t.Cleanup(func() {
			bp.stopSenders()
			bp.sessions.Wait()
		})

		// Before the first connect attempt fails, collector-down must not fire.
		assert.Empty(t, bp.runtimeDoctorCheck())

		bp.sessions.Go(ss.run)
		waitForCollectorDownLogged(t, ss, logs)

		assert.Contains(t, logs.String(), "code="+codeDoctorBMPCollectorDown)
		diags := bp.runtimeDoctorCheck()
		require.Len(t, diags, 1)
		assert.Equal(t, codeDoctorBMPCollectorDown, diags[0].Code)
		assert.Equal(t, doctorSeverityWarning, diags[0].Severity)
		assert.Contains(t, diags[0].Message, "col-down")
		assert.Contains(t, diags[0].Message, closedAddr)
		assert.Equal(t, fixShowBMPCollectors, diags[0].Fix)

		// Removing the collector clears the finding.
		bp.syncSenders(defaultSenderConfig())
		assert.Empty(t, bp.runtimeDoctorCheck())
	})

	t.Run("initiation_failure_then_recovery", func(t *testing.T) {
		logs := captureBMPLogs(t)
		ln := receiverBindListen(t)
		go func() {
			for {
				c, err := ln.Accept()
				if err != nil {
					return
				}
				go func(conn net.Conn) {
					defer closeLog(conn, "test-collector-accept")
					buf := make([]byte, 512)
					for {
						if _, err := conn.Read(buf); err != nil {
							return
						}
					}
				}(c)
			}
		}()

		host, port, err := net.SplitHostPort(ln.Addr().String())
		require.NoError(t, err)

		var failInit sync.Mutex
		shouldFail := true
		ss := newSenderSession("col-init", collectorConfig{Address: host, Port: port, SourceAddress: "auto"})
		ss.retryWait = 20 * time.Millisecond
		ss.identity = func() (systemIdentity, error) {
			failInit.Lock()
			f := shouldFail
			failInit.Unlock()
			if f {
				return systemIdentity{}, errors.New("identity lookup failed")
			}
			return systemIdentity{name: "ze-test", description: "ze"}, nil
		}
		bp := &bmpPlugin{
			senders: []*senderSession{ss},
			stopCh:  make(chan struct{}),
		}
		t.Cleanup(func() {
			bp.stopSenders()
			bp.sessions.Wait()
		})

		bp.sessions.Go(ss.run)
		waitForCollectorDownLogged(t, ss, logs)

		assert.Contains(t, logs.String(), "code="+codeDoctorBMPCollectorDown)
		diags := bp.runtimeDoctorCheck()
		require.Len(t, diags, 1)
		assert.Equal(t, codeDoctorBMPCollectorDown, diags[0].Code)
		assert.Contains(t, diags[0].Message, "initiation failed")

		// Allow Initiation to succeed -> reconnect clears down state.
		failInit.Lock()
		shouldFail = false
		failInit.Unlock()

		waitFor(t, 3*time.Second, func() bool { return ss.currentConn() != nil && ss.downReason() == "" })
		assert.Empty(t, bp.runtimeDoctorCheck())
	})
}

// TestDoctorBMPCollectorSlow verifies AC-29: a collector transmit-queue
// overflow logs with doctor-bmp-collector-slow and raises a transient event via
// issuequeue naming collector and queued bytes against the limit.
//
// VALIDATES: AC-29 (doctor-bmp-collector-slow).
// PREVENTS: slow-collector session resets escaping ze doctor recent events.
func TestDoctorBMPCollectorSlow(t *testing.T) {
	logs := captureBMPLogs(t)
	pub, q := startTestIssueQueue(t)
	bp := &bmpPlugin{
		issues: q,
		stopCh: make(chan struct{}),
	}

	wedged := newWedgedConn()
	ss := newTestSession(t, "slow-col", wedged)
	ss.txLimit = 4096
	ss.reportCollectorSlow = bp.reportCollectorSlow

	blockDrain(t, ss, wedged)
	body := bytes.Repeat([]byte{0xAA}, 500)
	var overflow error
	for range 200 {
		err := ss.writeRouteMonitoring(testPeerHeader(), msgtype.TypeUPDATE, body)
		if errors.Is(err, errQueueOverflow) {
			overflow = err
			break
		}
		require.NoError(t, err)
	}
	require.ErrorIs(t, overflow, errQueueOverflow)
	q.Flush()

	assert.Contains(t, logs.String(), "code="+codeDoctorBMPCollectorSlow)

	raises := snapshotIssues(pub)
	require.Len(t, raises, 1)
	assert.Equal(t, codeDoctorBMPCollectorSlow, raises[0].Code)
	assert.Equal(t, rpc.ReportError, raises[0].Severity)
	assert.Equal(t, "slow-col", raises[0].Subject)
	assert.Contains(t, raises[0].Message, "slow-col")
	assert.Contains(t, raises[0].Message, strconv.Itoa(ss.txLimit))
	assert.Equal(t, fixShowBMPCollectors, raises[0].Fix)
}

// TestDoctorBMPSnapshotAborted verifies AC-30: abortAdjReplay logs with
// doctor-bmp-snapshot-aborted, reports SeverityWarning naming collector and
// affected BGP peers, and clears on successful snapshot, peer disconnect, or
// collector removal.
//
// VALIDATES: AC-30 (doctor-bmp-snapshot-aborted).
// PREVENTS: aborted Adj-RIB snapshots leaving collectors missing routes unseen.
func TestDoctorBMPSnapshotAborted(t *testing.T) {
	logs := captureBMPLogs(t)
	bp := &bmpPlugin{
		peerUps: map[string]*peerUpState{
			"192.0.2.1": {
				peer:      bmpEventPeerHeader(1),
				replayErr: errAdjReplayLimit,
			},
		},
		stopCh: make(chan struct{}),
	}

	ss := newTestSession(t, "col-snap", newRecordingConn())
	bp.senders = []*senderSession{ss}

	// primeSender fails on replayErr -> records aborted snapshot for 192.0.2.1.
	bp.eventMu.Lock()
	ss.writeMu.Lock()
	bp.primeSender(ss)
	ss.writeMu.Unlock()
	bp.eventMu.Unlock()

	assert.Contains(t, logs.String(), "code="+codeDoctorBMPSnapshotAborted)
	diags := bp.runtimeDoctorCheck()
	require.Len(t, diags, 1)
	assert.Equal(t, codeDoctorBMPSnapshotAborted, diags[0].Code)
	assert.Equal(t, doctorSeverityWarning, diags[0].Severity)
	assert.Contains(t, diags[0].Message, "col-snap")
	assert.Contains(t, diags[0].Message, "192.0.2.1")
	assert.Equal(t, fixShowBMPCollectors, diags[0].Fix)

	// Peer restarts / clears replayErr and collector primes cleanly -> clears finding.
	bp.mu.Lock()
	bp.peerUps["192.0.2.1"].replayErr = nil
	bp.mu.Unlock()
	ss.connMu.Lock()
	ss.conn = newRecordingConn()
	ss.connMu.Unlock()
	bp.eventMu.Lock()
	ss.writeMu.Lock()
	bp.primeSender(ss)
	ss.writeMu.Unlock()
	bp.eventMu.Unlock()
	assert.Empty(t, bp.runtimeDoctorCheck())

	// replayFailure records aborted peer; peer disconnect clears it.
	bp.replayFailure(&rpc.StructuredEvent{PeerAddress: "192.0.2.2"}, errAdjReplayLimit, []*senderSession{ss})
	require.Len(t, bp.runtimeDoctorCheck(), 1)
	assert.Contains(t, bp.runtimeDoctorCheck()[0].Message, "192.0.2.2")

	bp.clearPeerState(&rpc.StructuredEvent{PeerAddress: "192.0.2.2", State: rpc.SessionStateDown})
	assert.Empty(t, bp.runtimeDoctorCheck())
}

// TestDoctorBMPLocRIBInertAndReplayEmit verifies AC-32 (inert Loc-RIB when event
// bus is missing or Loc-RIB OPEN cannot be built, plus transient event on best
// change encode failure) and AC-10 (replay-request emit failure under
// doctor-bgp-rib-event-not-emitted).
//
// VALIDATES: AC-32 (doctor-bmp-loc-rib-inert), AC-10 (doctor-bgp-rib-event-not-emitted).
// PREVENTS: inert or lossy Loc-RIB monitoring going undetected by ze doctor.
func TestDoctorBMPLocRIBInertAndReplayEmit(t *testing.T) {
	t.Run("no_event_bus_and_recovery", func(t *testing.T) {
		logs := captureBMPLogs(t)
		eventBusPtr.Store(nil)
		t.Cleanup(func() { eventBusPtr.Store(nil) })

		bp := &bmpPlugin{stopCh: make(chan struct{})}
		bp.startLocRIB()

		assert.Contains(t, logs.String(), "code="+codeDoctorBMPLocRIBInert)
		diags := bp.runtimeDoctorCheck()
		require.Len(t, diags, 1)
		assert.Equal(t, codeDoctorBMPLocRIBInert, diags[0].Code)
		assert.Equal(t, doctorSeverityError, diags[0].Severity)
		assert.Contains(t, diags[0].Message, "event bus")
		assert.Equal(t, fixShowBMPCollectors, diags[0].Fix)

		// Installing an event bus and starting Loc-RIB clears the inert state.
		setEventBus(newLocRIBTestBus())
		bp.startLocRIB()
		t.Cleanup(bp.stopLocRIB)
		assert.Empty(t, bp.runtimeDoctorCheck())
	})

	t.Run("loc_rib_open_build_failure_and_recovery", func(t *testing.T) {
		logs := captureBMPLogs(t)
		prevBuilder := locRIBOpenBuilder
		locRIBOpenBuilder = func(localIdentity) ([]byte, error) {
			return nil, errors.New("optional params overflow")
		}
		t.Cleanup(func() { locRIBOpenBuilder = prevBuilder })

		ss := newTestSession(t, "locrib-col", newRecordingConn())
		bp := &bmpPlugin{
			senders:  []*senderSession{ss},
			identity: &localIdentity{asn: 65000, routerID: 0x01020304},
			stopCh:   make(chan struct{}),
		}

		bp.ensureLocRIBPeerUp(bp.senders)
		assert.Contains(t, logs.String(), "code="+codeDoctorBMPLocRIBInert)
		diags := bp.runtimeDoctorCheck()
		require.Len(t, diags, 1)
		assert.Equal(t, codeDoctorBMPLocRIBInert, diags[0].Code)
		assert.Equal(t, doctorSeverityError, diags[0].Severity)
		assert.Contains(t, diags[0].Message, "optional params overflow")

		// Restore builder and succeed -> clears inert state.
		locRIBOpenBuilder = prevBuilder
		bp.ensureLocRIBPeerUp(bp.senders)
		assert.Empty(t, bp.runtimeDoctorCheck())
	})

	t.Run("best_change_encode_failure_raises_transient_event", func(t *testing.T) {
		logs := captureBMPLogs(t)
		pub, q := startTestIssueQueue(t)
		ss := newTestSession(t, "locrib-col", newRecordingConn())
		ss.locRIBUpSent.Store(true)
		bp := &bmpPlugin{
			issues:   q,
			senders:  []*senderSession{ss},
			identity: &localIdentity{asn: 65000, routerID: 0x01020304},
			stopCh:   make(chan struct{}),
		}

		// Announce with missing attributes triggers buildLocRIBUpdateBody error.
		bp.handleBestChange(&ribevents.BestChangeBatch{
			Protocol: "bgp",
			Family:   family.IPv4Unicast,
			Changes: []ribevents.BestChangeEntry{{
				Action:  ribevents.BestChangeAdd,
				Prefix:  netip.MustParsePrefix("198.51.100.0/24"),
				NextHop: netip.MustParseAddr("192.0.2.1"),
			}},
		})
		q.Flush()

		assert.Contains(t, logs.String(), "code="+codeDoctorBMPLocRIBInert)
		raises := snapshotIssues(pub)
		require.Len(t, raises, 1)
		assert.Equal(t, codeDoctorBMPLocRIBInert, raises[0].Code)
		assert.Equal(t, rpc.ReportError, raises[0].Severity)
		assert.Contains(t, raises[0].Message, "198.51.100.0/24")
		assert.Equal(t, fixShowBGPRIBBest, raises[0].Fix)
	})

	t.Run("replay_request_emit_failure_ac10", func(t *testing.T) {
		logs := captureBMPLogs(t)
		pub, q := startTestIssueQueue(t)
		setEventBus(&failingEmitBus{emitErr: errors.New("bus closed")})
		t.Cleanup(func() { eventBusPtr.Store(nil) })

		ss := newTestSession(t, "emit-fail-col", newRecordingConn())
		bp := &bmpPlugin{
			issues:  q,
			senders: []*senderSession{ss},
			stopCh:  make(chan struct{}),
		}

		bp.startLocRIB()
		t.Cleanup(bp.stopLocRIB)
		bp.requestLocRIBDump(ss)
		q.Flush()

		assert.Contains(t, logs.String(), "code="+codeDoctorBGPRIBEventNotEmitted)
		raises := snapshotIssues(pub)
		require.Len(t, raises, 2)
		for _, issue := range raises {
			assert.Equal(t, codeDoctorBGPRIBEventNotEmitted, issue.Code)
			assert.Equal(t, rpc.ReportError, issue.Severity)
			assert.Contains(t, issue.Message, "replay-request")
			assert.Contains(t, issue.Message, "bus closed")
			assert.Equal(t, fixShowBMPCollectors, issue.Fix)
		}
	})
}

// TestDoctorBMPPeerNotReported verifies AC-33: OPEN cache miss and peer header
// build failures log WARN with doctor-bmp-peer-not-reported, raise transient
// events via issuequeue, track unreported Established peers in runtime doctor,
// and clear when Peer Up succeeds or the peer disconnects.
//
// VALIDATES: AC-33 (doctor-bmp-peer-not-reported).
// PREVENTS: Established BGP peers silently missing from BMP collector streams.
func TestDoctorBMPPeerNotReported(t *testing.T) {
	logs := captureBMPLogs(t)
	pub, q := startTestIssueQueue(t)

	ss := newTestSession(t, "peer-col", newRecordingConn())
	bp := &bmpPlugin{
		issues:      q,
		state:       newBMPState(),
		senders:     []*senderSession{ss},
		openCache:   make(map[string]*openPair),
		notifyCache: make(map[string]*notifyPDU),
		peerUps:     make(map[string]*peerUpState),
		stopCh:      make(chan struct{}),
	}

	// 1. Established peer with OPEN cache miss.
	bp.handleStructuredEvent(&rpc.StructuredEvent{
		PeerAddress: "192.0.2.50",
		PeerAS:      rpc.RemoteASOf(65050),
		EventType:   rpc.EventKindState,
		State:       rpc.SessionStateUp,
	})
	q.Flush()

	assert.Contains(t, logs.String(), "code="+codeDoctorBMPPeerNotReported)
	diags := bp.runtimeDoctorCheck()
	require.Len(t, diags, 1)
	assert.Equal(t, codeDoctorBMPPeerNotReported, diags[0].Code)
	assert.Equal(t, doctorSeverityWarning, diags[0].Severity)
	assert.Contains(t, diags[0].Message, "192.0.2.50")
	assert.Equal(t, fixShowBMPPeers, diags[0].Fix)

	raises := snapshotIssues(pub)
	require.Len(t, raises, 1)
	assert.Equal(t, codeDoctorBMPPeerNotReported, raises[0].Code)
	assert.Equal(t, "192.0.2.50", raises[0].Subject)
	assert.Equal(t, fixShowBMPPeers, raises[0].Fix)

	// Peer disconnect clears the runtime finding.
	bp.handleStructuredEvent(&rpc.StructuredEvent{
		PeerAddress: "192.0.2.50",
		EventType:   rpc.EventKindState,
		State:       rpc.SessionStateDown,
	})
	assert.Empty(t, bp.runtimeDoctorCheck())

	// 2. Established peer with OPENs cached but missing PeerAS (header build failure).
	openPDU := bgpPDU(msgtype.TypeOPEN, []byte{4, 0, 1, 0, 90, 1, 2, 3, 4, 0})
	bp.mu.Lock()
	bp.openCache["192.0.2.51"] = &openPair{sent: openPDU, received: openPDU}
	bp.mu.Unlock()
	bp.handleStructuredEvent(&rpc.StructuredEvent{
		PeerAddress: "192.0.2.51",
		EventType:   rpc.EventKindState,
		State:       rpc.SessionStateUp,
	})
	q.Flush()

	diags = bp.runtimeDoctorCheck()
	require.Len(t, diags, 1)
	assert.Equal(t, codeDoctorBMPPeerNotReported, diags[0].Code)
	assert.Contains(t, diags[0].Message, "192.0.2.51")

	// Succeeding Peer Up for 192.0.2.51 clears the runtime finding.
	bp.recordPeerUp(&rpc.StructuredEvent{
		PeerAddress: "192.0.2.51",
		PeerAS:      rpc.RemoteASOf(65051),
		EventType:   rpc.EventKindState,
		State:       rpc.SessionStateUp,
	})
	assert.Empty(t, bp.runtimeDoctorCheck())

	// 3. Route Monitoring UPDATE with missing PeerAS raises transient event.
	before := len(snapshotIssues(pub))
	bp.handleSenderUpdate(&rpc.StructuredEvent{
		PeerAddress: "192.0.2.52",
		EventType:   rpc.EventKindUpdate,
		Direction:   rpc.DirectionReceived,
		RawMessage:  &bgptypes.RawMessage{Type: msgtype.TypeUPDATE, RawBytes: []byte{0, 0, 0, 0}},
	}, []*senderSession{ss}, true, false)
	q.Flush()

	raises = snapshotIssues(pub)
	require.Len(t, raises, before+1)
	last := raises[len(raises)-1]
	assert.Equal(t, codeDoctorBMPPeerNotReported, last.Code)
	assert.Equal(t, "192.0.2.52", last.Subject)
	assert.Contains(t, last.Message, "Route Monitoring")
}

// TestDoctorBMPConfigParseLogsVerifyCode verifies AC-76: invalid receiver or
// sender JSON refused in OnConfigure and OnConfigVerify logs with
// config-plugin-verify.
//
// VALIDATES: AC-76 (bmp/bmp.go config refusal code).
// PREVENTS: config parse refusals in bmp missing config-plugin-verify.
func TestDoctorBMPConfigParseLogsVerifyCode(t *testing.T) {
	logs := captureBMPLogs(t)

	_, _, err := receiverBindRuntimeConfig(t, []sdk.ConfigSection{
		{Root: configRootEnvironment, Data: `{bad json`},
	})
	require.Error(t, err)

	_, _, err = receiverBindRuntimeConfig(t, []sdk.ConfigSection{
		{Root: configRootBGP, Data: `{bad json`},
	})
	require.Error(t, err)

	_, engine, err := receiverBindRuntimeConfig(t, []sdk.ConfigSection{
		{Root: configRootBGP, Data: senderJSON(t, map[string]any{"route-mirroring": "false"})},
	})
	require.NoError(t, err)

	err = engine.reloadSections([]rpc.ConfigSection{
		{Root: configRootEnvironment, Data: `{bad json`},
	})
	require.Error(t, err)

	err = engine.reloadSections([]rpc.ConfigSection{
		{Root: configRootBGP, Data: `{bad json`},
	})
	require.Error(t, err)

	assert.Equal(t, 4, strings.Count(logs.String(), "code="+diagnostic.CodeConfigPluginVerify),
		"all four config parse refusals must log code=%s:\n%s", diagnostic.CodeConfigPluginVerify, logs.String())
}

// shortListener fails its first accepts for want of a descriptor, then says it
// recovered, and then waits for its close.
type shortListener struct {
	failingAcceptListener
	failures  int
	recovered chan struct{}
}

func (l *shortListener) Accept() (net.Conn, error) {
	if l.failures > 0 {
		l.failures--
		return nil, &net.OpError{Op: "accept", Err: syscall.EMFILE}
	}
	close(l.recovered)
	<-l.closed
	return nil, net.ErrClosed
}

// VALIDATES: a receiver that could not accept for want of a descriptor goes on
// accepting, and reports no dead listener.
// PREVENTS: one shortage ending the BMP receiver until somebody reloads.
func TestReceiverOutlivesAShortageOfDescriptors(t *testing.T) {
	const addr = "127.0.0.1:11021"
	bp := receiverBindPlugin(t)
	ln := &shortListener{failures: 3, recovered: make(chan struct{})}
	ln.addr = &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 11021}
	ln.closed = make(chan struct{})
	bp.mu.Lock()
	bp.listeners = map[string]net.Listener{addr: ln}
	bp.mu.Unlock()

	ended := make(chan struct{})
	go func() {
		bp.acceptLoop(addr, ln)
		close(ended)
	}()
	select {
	case <-ln.recovered:
	case <-ended:
		t.Fatal("the shortage ended the receiver")
	case <-time.After(5 * time.Second):
		t.Fatal("the receiver did not accept again")
	}
	assert.Empty(t, bp.runtimeDoctorCheck())
	assert.True(t, bp.listenerIsCurrent(addr, ln))

	bp.mu.Lock()
	bp.listeners = nil
	bp.mu.Unlock()
	close(ln.closed)
	<-ended
}
