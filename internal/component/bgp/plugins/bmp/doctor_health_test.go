// Design: docs/architecture/doctor-and-health-checks.md -- when each BMP health row stands and what repairs it.
// Related: doctor_runtime.go -- the rows under test
// Related: receiver.go -- acceptLoop, recordReceiverRefused, bindReceiverListeners
// Related: sender.go -- holdConnection, recordLost
// Related: doctor_receiver.go -- receiverNotListening, the offline probe

package bmp

import (
	"net"
	"net/netip"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// startTestCollector runs a sender session against a collector that hands each
// accepted connection to serve once the Initiation arrived. The retry wait is a
// minute, so a lost session stays down for the whole test.
func startTestCollector(t *testing.T, name string, serve func(net.Conn)) (*bmpPlugin, *senderSession) {
	t.Helper()
	ln := receiverBindListen(t)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		if _, err := readBMPFromPipe(conn); err != nil {
			closeLog(conn, "test-collector-read")
			return
		}
		serve(conn)
	}()

	host, port, err := net.SplitHostPort(ln.Addr().String())
	require.NoError(t, err)
	ss := newSenderSession(name, collectorConfig{Address: host, Port: port, SourceAddress: "auto"})
	ss.retryWait = time.Minute
	bp := &bmpPlugin{senders: []*senderSession{ss}, stopCh: make(chan struct{})}
	t.Cleanup(func() {
		bp.stopSenders()
		bp.sessions.Wait()
	})
	bp.sessions.Go(ss.run)
	return bp, ss
}

// TestDoctorBMPCollectorLostAfterAccept ends an established collector session
// from each side.
//
// VALIDATES: AC-28: a collector that accepted the session and then closed it is
// reported and logged under doctor-bmp-collector-down while Ze waits to retry,
// and so is a session Ze itself reset.
// PREVENTS: a collector that accepts and closes at once reading as healthy,
// with only an uncoded Info line in the log.
func TestDoctorBMPCollectorLostAfterAccept(t *testing.T) {
	requireLostRow := func(t *testing.T, bp *bmpPlugin, ss *senderSession, logs *bmpSyncWriter, reason string) {
		t.Helper()
		waitFor(t, 5*time.Second, func() bool {
			return strings.Contains(ss.downReason(), "connection lost") &&
				strings.Contains(logs.String(), "sender connection lost")
		})
		assert.Contains(t, logs.String(), "code="+codeDoctorBMPCollectorDown)
		rows := bp.runtimeDoctorCheck()
		require.Len(t, rows, 1)
		assert.Equal(t, codeDoctorBMPCollectorDown, rows[0].Code)
		assert.Contains(t, rows[0].Message, ss.name)
		assert.Contains(t, rows[0].Message, reason)
		assert.Equal(t, fixShowBMPCollectors, rows[0].Fix)
	}

	t.Run("collector closes", func(t *testing.T) {
		logs := captureBMPLogs(t)
		bp, ss := startTestCollector(t, "col-closes", func(conn net.Conn) { closeLog(conn, "test-collector") })
		requireLostRow(t, bp, ss, logs, "the collector closed it")
	})

	t.Run("ze resets", func(t *testing.T) {
		logs := captureBMPLogs(t)
		bp, ss := startTestCollector(t, "col-reset", func(conn net.Conn) {
			t.Cleanup(func() { closeLog(conn, "test-collector") })
		})
		waitFor(t, 5*time.Second, func() bool { return ss.currentConn() != nil })
		assert.Empty(t, bp.runtimeDoctorCheck(), "a connected collector draws nothing")
		require.True(t, ss.resetSession(ss.currentConn(), "test-reset"))
		requireLostRow(t, bp, ss, logs, "Ze reset it")
	})
}

// TestDoctorBMPReceiverFullEndsWithAFreeSession fills the only session, refuses
// a router, frees the session, and fills it again.
//
// VALIDATES: AC-26: the row stands only while the active sessions are at
// max-sessions and a router was refused, and an accepted session forgets the
// refusals before it.
// PREVENTS: one refusal reported until the configuration changes, and a count
// that adds refusals of an earlier shortage.
func TestDoctorBMPReceiverFullEndsWithAFreeSession(t *testing.T) {
	bp := receiverBindPlugin(t)
	addr := receiverBindAvailableAddress(t)
	require.NoError(t, bp.applyReceiverConfig(receiverBindConfig(t, "1", map[string]string{"main": addr})))

	first := receiverBindDial(t, addr)
	receiverBindSendName(t, bp, first, "router-1")
	receiverBindDial(t, addr)
	waitFor(t, 5*time.Second, func() bool { return len(bp.runtimeDoctorCheck()) == 1 })
	receiverBindDial(t, addr)
	waitFor(t, 5*time.Second, func() bool {
		rows := bp.runtimeDoctorCheck()
		return len(rows) == 1 && strings.Contains(rows[0].Message, "refused 2")
	})

	require.NoError(t, first.Close())
	waitFor(t, 5*time.Second, func() bool { return len(bp.runtimeDoctorCheck()) == 0 })

	retried := receiverBindDial(t, addr)
	receiverBindSendName(t, bp, retried, "router-2")
	assert.Empty(t, bp.runtimeDoctorCheck(), "the receiver is at max-sessions and refused nobody since")

	receiverBindDial(t, addr)
	waitFor(t, 5*time.Second, func() bool { return len(bp.runtimeDoctorCheck()) == 1 })
	assert.Contains(t, bp.runtimeDoctorCheck()[0].Message, "refused 1 ")
}

// TestDoctorBMPReceiverBindFixIsTheRepair refuses the bind of one server.
//
// VALIDATES: AC-25: the row of a refused bind carries the repair the refusal
// itself gave the operator.
// PREVENTS: a fix that shows the sessions of a listener that does not exist.
func TestDoctorBMPReceiverBindFixIsTheRepair(t *testing.T) {
	bp := receiverBindPlugin(t)
	holder := receiverBindListen(t)
	err := bp.applyReceiverConfig(receiverBindConfig(t, "4", map[string]string{"main": holder.Addr().String()}))
	require.Error(t, err)

	rows := bp.runtimeDoctorCheck()
	require.Len(t, rows, 1)
	assert.Equal(t, "delete environment bmp server main", rows[0].Fix)
	assert.Contains(t, err.Error(), rows[0].Fix)
}

// TestDoctorBMPReceiverProbeSeverity judges the refusals the offline probe can
// draw.
//
// VALIDATES: AC-25 (local half): only an address in use is a warning, because a
// running Ze may hold it. Every other bind refusal is an error.
// PREVENTS: the warning hiding an address the host does not have.
func TestDoctorBMPReceiverProbeSeverity(t *testing.T) {
	site := netip.MustParseAddrPort("192.0.2.1:11019")
	refused := func(errno syscall.Errno) error {
		return &net.OpError{Op: "listen", Net: "tcp", Addr: net.TCPAddrFromAddrPort(site), Err: os.NewSyscallError("bind", errno)}
	}

	busy := receiverNotListening("main", site, refused(syscall.EADDRINUSE))
	assert.Equal(t, string(diagnostic.SeverityWarning), busy.Severity)
	assert.Contains(t, busy.Message, "A running Ze may hold it")

	for _, errno := range []syscall.Errno{syscall.EADDRNOTAVAIL, syscall.EACCES} {
		finding := receiverNotListening("main", site, refused(errno))
		assert.Equal(t, string(diagnostic.SeverityError), finding.Severity, errno.Error())
		assert.NotContains(t, finding.Message, "running Ze", errno.Error())
	}
}

// TestDoctorBMPPeerNotReportedNeedsACollector brings up two peers whose Peer Up
// cannot be built, with no collector, then adds one.
//
// VALIDATES: AC-33: with no collector configured, no row and no event says that
// a peer is not reported to collectors. A collector added later draws the row
// of each peer that is still missing.
// PREVENTS: a router with only the BMP receiver configured warning about
// collectors it does not have.
func TestDoctorBMPPeerNotReportedNeedsACollector(t *testing.T) {
	pub, q := startTestIssueQueue(t)
	openPDU := bgpPDU(msgtype.TypeOPEN, []byte{4, 0, 1, 0, 90, 1, 2, 3, 4, 0})
	bp := &bmpPlugin{
		issues:      q,
		state:       newBMPState(),
		openCache:   map[string]*openPair{"192.0.2.51": {sent: openPDU, received: openPDU}},
		notifyCache: make(map[string]*notifyPDU),
		peerUps:     make(map[string]*peerUpState),
		stopCh:      make(chan struct{}),
	}

	// .50 has no cached OPEN. .51 has both, and no AS to build a header with.
	for _, peer := range []string{"192.0.2.50", "192.0.2.51"} {
		bp.handleStructuredEvent(&rpc.StructuredEvent{
			PeerAddress: peer,
			EventType:   rpc.EventKindState,
			State:       rpc.SessionStateUp,
		})
	}
	q.Flush()
	assert.Empty(t, snapshotIssues(pub))
	assert.Empty(t, bp.runtimeDoctorCheck())

	bp.mu.Lock()
	bp.senders = []*senderSession{newTestSession(t, "added", newRecordingConn())}
	bp.mu.Unlock()
	rows := bp.runtimeDoctorCheck()
	require.Len(t, rows, 2)
	assert.Contains(t, rows[0].Message, "192.0.2.50")
	assert.Contains(t, rows[1].Message, "192.0.2.51")
}
