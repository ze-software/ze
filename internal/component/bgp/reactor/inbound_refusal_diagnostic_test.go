// Design: docs/architecture/behavior/peer-lifecycle.md -- what a refused inbound connection tells the operator
// Related: inbound_refusal_diagnostic.go -- refuseInbound, reportInboundRefused, reportUnknownInbound
// Related: peer_replacement_test.go -- the connections that wait instead of being refused

package reactor

import (
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/test/sim"
)

// refusalTestPeer returns a reactor and an idle peer on one fake clock, the
// captured warnings, and an empty report bus.
func refusalTestPeer(t *testing.T) (*Reactor, *Peer, *syncBuffer, *sim.FakeClock) {
	t.Helper()
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	log := captureReactorLog(t)
	// The present, because net.Conn judges a write deadline by the real clock.
	fake := sim.NewFakeClock(time.Now())
	r, settings := coveredTestReactor(t)
	r.clock = fake
	peer := peerAt(t, r, replacementTestPeer)
	peer.SetClock(fake)
	require.Equal(t, replacementTestPeer, settings.Address.String())
	return r, peer, log, fake
}

// refusalLines returns the captured lines about refused connections.
func refusalLines(log *syncBuffer) []string {
	var lines []string
	for line := range strings.SplitSeq(log.String(), "\n") {
		if strings.Contains(line, codeInboundRefused) {
			lines = append(lines, line)
		}
	}
	return lines
}

// TestInboundRefusalReportsOncePerWindow checks what a neighbor that keeps
// connecting to a peer that refuses it costs the operator.
//
// VALIDATES: the first refusal writes one line and raises one event with the
// remote address and the reason; the rest of the minute is counted and shown by
// the next line.
// PREVENTS: the remote side deciding how often Ze logs, and a refusal nobody
// is told about.
func TestInboundRefusalReportsOncePerWindow(t *testing.T) {
	r, peer, log, fake := refusalTestPeer(t)
	refuse := func() {
		conn := newReplacementTestConn(t, replacementTestPeer+":50000")
		r.refuseInbound(conn, peer, inboundRefusedHeldDown, nil)
		require.True(t, conn.closed.Load(), "a refused connection was left open")
	}
	refuse()
	refuse()
	refuse()

	lines := refusalLines(log)
	require.Len(t, lines, 1)
	require.Contains(t, lines[0], "level=WARN")
	require.Contains(t, lines[0], "remote="+replacementTestPeer+":50000")
	require.Contains(t, lines[0], inboundRefusedHeldDown.why())
	require.Contains(t, lines[0], "suppressed=0")
	events := report.Errors(0)
	require.Len(t, events, 1)
	require.Equal(t, codeInboundRefused, events[0].Code)
	require.Equal(t, peer.peerAddrLabel(), events[0].Subject)
	require.Contains(t, events[0].Message, replacementTestPeer+":50000")
	require.Contains(t, events[0].Message, inboundRefusedHeldDown.why())
	require.Equal(t, peerShowFix(peer.peerAddrLabel()), events[0].Fix)

	fake.Add(inboundRefusalInterval)
	refuse()
	lines = refusalLines(log)
	require.Len(t, lines, 2)
	require.Contains(t, lines[1], "suppressed=2")
}

// TestInboundRefusalThatIsNoFaultRaisesNoEvent checks the refusals that get a
// line and stay out of `show errors`.
//
// VALIDATES: a peer configured not to accept, a peer the operator shut down, a
// connection its neighbor replaced by a later one, and an address no peer
// answers raise no event.
// PREVENTS: `show errors` naming a fault where the operator or the neighbor
// asked for the close, and a port scan filling it.
func TestInboundRefusalThatIsNoFaultRaisesNoEvent(t *testing.T) {
	tests := []struct {
		name    string
		outcome inboundOutcome
		known   bool
	}{
		{name: "accept false", outcome: inboundRefusedNotAccepted, known: true},
		{name: "shut down", outcome: inboundRefusedShutdown, known: true},
		{name: "superseded", outcome: inboundRefusedSuperseded, known: true},
		{name: "address absent", outcome: inboundRefusedAddressAbsent, known: true},
		{name: "unknown address", outcome: inboundRefusedNoPeer},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			r, peer, log, _ := refusalTestPeer(t)
			if !test.known {
				peer = nil
			}
			for range 2 {
				conn := newReplacementTestConn(t, replacementTestPeer+":50000")
				r.refuseInbound(conn, peer, test.outcome, nil)
				require.True(t, conn.closed.Load())
			}
			lines := refusalLines(log)
			require.Len(t, lines, 1)
			require.Contains(t, lines[0], test.outcome.why())
			require.Empty(t, report.Errors(0))
		})
	}
}

// TestInboundRefusalDiagnosticRegistration checks that the code is known to the
// daemon, so `show diagnostic` explains it and the recent-events doctor check
// reports it.
//
// VALIDATES: register_inbound_refusal.go registers the metadata and the event
// code, and every fix fits the report bus.
// PREVENTS: a refusal raised under a code that doctor does not read.
func TestInboundRefusalDiagnosticRegistration(t *testing.T) {
	metadata := diagnostic.Lookup(codeInboundRefused)
	require.NotNil(t, metadata)
	require.NotEmpty(t, metadata.Title)
	require.NotEmpty(t, metadata.Description)
	require.Contains(t, diagnostic.EventCodes(), codeInboundRefused)
	moved := inboundMovedFix(netip.MustParseAddr("fe80::1234:5678:9abc:def0%eth0"), 65535)
	require.Equal(t, "on the neighbor, connect to fe80::1234:5678:9abc:def0 port 65535, as this peer is configured now", moved)
	for _, fix := range []string{inboundRefusalShowFix, inboundPasswordSetFix, inboundPasswordRemovedFix, moved} {
		require.LessOrEqual(t, len(fix), report.FixMax)
	}
	for _, wildcard := range []string{"0.0.0.0", "::"} {
		require.Equal(t, "on the neighbor, connect to port 1790, as this peer is configured now", inboundMovedFix(netip.MustParseAddr(wildcard), 1790))
	}
}

// TestPasswordRefusalOfAPeerThatAcceptsNothing checks the next step after a
// refusal for the password by a peer that has `accept false` now. One commit
// can move the peer and set that too.
//
// VALIDATES: inboundRefusalFix sends the operator to the peer.
// PREVENTS: a fix on the neighbor, whose next connection is refused as well.
func TestPasswordRefusalOfAPeerThatAcceptsNothing(t *testing.T) {
	settings := NewPeerSettings(netip.MustParseAddr(replacementTestPeer), 65001, 65002, 0x01020301)
	settings.MD5Key = passwordTestOld
	settings.Connection = ConnectionBoth
	peer := NewPeer(settings)
	peer.passwordMoveFix = inboundMovedFix(netip.Addr{}, 1790)
	require.Equal(t, peer.passwordMoveFix, peer.inboundRefusalFix(inboundRefusedPassword), "control: a peer that accepts names the new port")

	only := *settings
	only.Connection = ConnectionActive
	peer = NewPeer(&only)
	peer.passwordMoveFix = inboundMovedFix(netip.Addr{}, 1790)
	require.Equal(t, peerShowFix(peer.peerAddrLabel()), peer.inboundRefusalFix(inboundRefusedPassword))
}

// TestShutDownPeerRefusalRaisesNoEvent drives the run loop of a peer that the
// operator shut down.
//
// VALIDATES: holdAdminDown refuses the connection as inboundRefusedShutdown.
// PREVENTS: `show errors` and doctor naming a fault each minute because the
// neighbor of a peer under maintenance keeps dialing.
func TestShutDownPeerRefusalRaisesNoEvent(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	log := captureReactorLog(t)
	settings := NewPeerSettings(netip.MustParseAddr(replacementTestPeer), 65001, 65002, 0x01020301)
	settings.AdminShutdown.Held = true
	peer := NewPeer(settings)
	stopPeer := startAndStop(t, peer)
	defer stopPeer()

	conn := newReplacementTestConn(t, replacementTestPeer+":50000")
	require.Equal(t, inboundKept, peer.setInboundConnection(conn))
	require.Eventually(t, conn.closed.Load, replacementTestWait, time.Millisecond,
		"the held peer kept the connection")
	requireRejected(t, conn)
	lines := refusalLines(log)
	require.Len(t, lines, 1)
	require.Contains(t, lines[0], inboundRefusedShutdown.why())
	require.Empty(t, report.Errors(0))
}

// TestAcceptFalseRefusalNamesTheSetting drives the accept path of a peer that
// only connects.
//
// VALIDATES: acceptOrReject refuses with the setting as the reason.
func TestAcceptFalseRefusalNamesTheSetting(t *testing.T) {
	r, _, log, _ := refusalTestPeer(t)
	settings := NewPeerSettings(netip.MustParseAddr("10.0.1.1"), 65001, 65002, 0x01020301)
	settings.Connection = ConnectionActive
	require.NoError(t, r.AddPeer(settings))
	conn := newReplacementTestConn(t, "10.0.1.1:50000")
	r.handleConnection(conn)

	require.True(t, conn.closed.Load())
	lines := refusalLines(log)
	require.Len(t, lines, 1)
	require.Contains(t, lines[0], inboundRefusedNotAccepted.why())
	require.Empty(t, report.Errors(0))
}

// TestStoppingReactorReportsNoRefusal checks that a stop closes what it still
// holds without a line for each connection.
//
// VALIDATES: refuseInbound closes the connection and says nothing.
func TestStoppingReactorReportsNoRefusal(t *testing.T) {
	r, peer, log, _ := refusalTestPeer(t)
	r.mu.Lock()
	r.stopping = true
	r.mu.Unlock()
	for _, owner := range []*Peer{peer, nil} {
		conn := newReplacementTestConn(t, replacementTestPeer+":50000")
		r.refuseInbound(conn, owner, inboundRefusedHeldDown, nil)
		require.True(t, conn.closed.Load())
	}
	require.Empty(t, refusalLines(log))
	require.Empty(t, report.Errors(0))
}

// TestThirdConnectionRefusalNamesTheOneInProgress checks a connection that
// arrives while another one beside the session is still exchanging OPENs.
//
// Method: the peer's one pending place is taken. The next connection MUST be
// told Cease, Connection Rejected, and the operator MUST NOT read that a
// connection was selected, because nothing is selected before its OPEN.
//
// VALIDATES: trackSecondConnection reports inboundRefusedComparing.
// PREVENTS: a message that states a decision Ze has not made.
func TestThirdConnectionRefusalNamesTheOneInProgress(t *testing.T) {
	r, peer, log, _ := refusalTestPeer(t)
	pending := newReplacementTestConn(t, replacementTestPeer+":50000")
	require.NoError(t, peer.setPendingConnection(pending))
	t.Cleanup(func() { require.NoError(t, pending.Close()) })

	conn := newReplacementTestConn(t, replacementTestPeer+":50001")
	require.True(t, r.trackSecondConnection(conn, peer, peer.Settings()))
	requireRejected(t, conn)
	lines := refusalLines(log)
	require.Len(t, lines, 1)
	require.Contains(t, lines[0], inboundRefusedComparing.why())
	require.NotContains(t, lines[0], inboundRefusedHandoff.why())
}
