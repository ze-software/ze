// Design: docs/architecture/behavior/peer-lifecycle.md -- a connection accepted under another TCP-MD5 password
// RFC: standards/rfc/short/rfc2385.md -- Section 2.0, the key is known by both ends of the connection
// Related: peer_replacement_password.go -- recordPasswordChangeLocked, acceptedUnderAnotherPassword
// Related: peer_replacement_test.go -- the replacers, the connection and the reactor these tests use

package reactor

import (
	"net/netip"
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/report"
)

const (
	passwordTestOld = "old-test-password"
	passwordTestNew = "new-test-password"
)

// requirePasswordRefusal checks what the operator reads about the one
// connection refused for the password: one line and one event that name the
// reason and the next step, and neither password.
func requirePasswordRefusal(t *testing.T, log *syncBuffer, fix string) {
	t.Helper()
	lines := refusalLines(log)
	require.Len(t, lines, 1)
	require.Contains(t, lines[0], inboundRefusedPassword.why())
	require.Contains(t, lines[0], fix)
	events := report.Errors(0)
	require.Len(t, events, 1)
	require.Equal(t, codeInboundRefused, events[0].Code)
	require.Contains(t, events[0].Message, inboundRefusedPassword.why())
	require.Equal(t, fix, events[0].Fix)
	for _, password := range []string{passwordTestOld, passwordTestNew} {
		require.NotContains(t, log.String(), password)
		require.NotContains(t, events[0].Message, password)
		require.NotContains(t, events[0].Fix, password)
	}
}

// TestReplacedPeerPasswordDecidesTheWaitingConnection checks a commit that
// changes the TCP-MD5 password of a peer while a connection from its neighbor
// waits. The old listening socket accepted that connection, so the kernel
// checked it against the old password or against none.
//
// Method: both ways a commit replaces a peer. The connection arrives between
// the removal and the addition. When the password, or the address it is bound
// to, or the port the peer listens on, is another one, the neighbor MUST be told
// Cease, Connection Rejected, the connection MUST be closed and the new peer MUST hold nothing. When it is the
// same, the new peer MUST hold the connection. The neighbor's next connection
// reaches the new peer in every case. The fix tells a neighbor that has the
// right password where to connect, and any other one what to do about it.
//
// VALIDATES: recordPasswordChangeLocked and acceptedUnderAnotherPassword.
// PREVENTS: a neighbor that does not know the new password getting a session
// with no TCP-MD5, against the configuration.
func TestReplacedPeerPasswordDecidesTheWaitingConnection(t *testing.T) {
	changes := []struct {
		name   string
		before string
		change func(next *PeerSettings)
		fix    string // Empty when the connection is served.
	}{
		{name: "added", change: func(next *PeerSettings) { next.MD5Key = passwordTestNew }, fix: inboundPasswordSetFix},
		{name: "changed", before: passwordTestOld, change: func(next *PeerSettings) { next.MD5Key = passwordTestNew }, fix: inboundPasswordSetFix},
		{name: "removed", before: passwordTestOld, change: func(next *PeerSettings) { next.MD5Key = "" }, fix: inboundPasswordRemovedFix},
		{name: "bound to another address", before: passwordTestOld, change: func(next *PeerSettings) { next.MD5IP = netip.MustParseAddr("10.0.0.200") }, fix: inboundPasswordSetFix},
		{name: "listen port moved", before: passwordTestOld, change: func(next *PeerSettings) { next.LocalPort = 1790 }, fix: "on the neighbor, connect to port 1790, where this peer listens now"},
		{name: "local address moved", before: passwordTestOld, change: func(next *PeerSettings) { next.LocalAddress = netip.MustParseAddr("10.0.0.254") }, fix: "on the neighbor, connect to 10.0.0.254 port 179, where this peer listens now"},
		{name: "listen port moved and password changed", before: passwordTestOld, change: func(next *PeerSettings) {
			next.LocalPort = 1790
			next.MD5Key = passwordTestNew
		}, fix: inboundPasswordSetFix},
		{name: "unchanged", before: passwordTestOld, change: func(next *PeerSettings) { next.ReceiveHoldTime = 30 * time.Second }},
	}
	for _, replacer := range peerReplacers() {
		for _, change := range changes {
			t.Run(replacer.name+"/"+change.name, func(t *testing.T) {
				report.ResetForTest()
				t.Cleanup(report.ResetForTest)
				log := captureReactorLog(t)
				r, settings := coveredTestReactorWithPassword(t, change.before)
				conn := newReplacementTestConn(t, replacementTestPeer+":50000")
				var routed <-chan struct{}
				setRemovalProbe(r, func() {
					routed = routeTestConn(r, conn)
					requireHeldOrClosed(t, r, conn)
					require.False(t, conn.closed.Load(), "the connection was closed before the new password was known")
				})

				next := *settings
				change.change(&next)
				require.NoError(t, replacer.apply(r, &next, &testJournal{}))
				require.NotNil(t, routed, "nothing ran between the removal and the addition, so this test proves nothing")
				requireRouted(t, routed)
				peer := peerAt(t, r, replacementTestPeer)
				if change.fix == "" {
					requireHolds(t, peer, conn)
					require.Empty(t, refusalLines(log))
				} else {
					require.Nil(t, peer.takeInboundConnection(), "the new peer holds a connection accepted under another password")
					requireRejected(t, conn)
					requirePasswordRefusal(t, log, change.fix)
				}

				again := newReplacementTestConn(t, replacementTestPeer+":50001")
				r.handleConnection(again)
				requireHolds(t, peer, again)
			})
		}
	}
}

// TestLateConnectionUnderTheOldPasswordIsRefused checks the connection that the
// old listening socket accepted and whose goroutine runs only after the
// replacement is over. It never sees the mark, so it does not wait.
//
// VALIDATES: the order of acceptance decides, and not the wait.
// PREVENTS: the scheduler letting a connection past the new password, or past
// the socket of the new port, which is the one that holds the password.
func TestLateConnectionUnderTheOldPasswordIsRefused(t *testing.T) {
	changes := []struct {
		name   string
		before string
		change func(next *PeerSettings)
	}{
		{name: "added", change: func(next *PeerSettings) { next.MD5Key = passwordTestNew }},
		{name: "listen port moved", before: passwordTestOld, change: func(next *PeerSettings) { next.LocalPort = 1790 }},
	}
	for _, replacer := range peerReplacers() {
		for _, change := range changes {
			t.Run(replacer.name+"/"+change.name, func(t *testing.T) {
				r, settings := coveredTestReactorWithPassword(t, change.before)
				arrival := r.inboundArrivals.Add(1)

				next := *settings
				change.change(&next)
				require.NoError(t, replacer.apply(r, &next, &testJournal{}))

				conn := newReplacementTestConn(t, replacementTestPeer+":50000")
				r.serveConnection(conn, arrival)
				require.Nil(t, peerAt(t, r, replacementTestPeer).takeInboundConnection())
				requireRejected(t, conn)
			})
		}
	}
}

// TestRollbackRefusesAConnectionAcceptedUnderTheNewPassword checks a commit
// that changed the password and is rolled back because a later step failed. The
// password that is taken away is then the new one.
//
// VALIDATES: the undo steps compare the passwords in the other direction.
// PREVENTS: a rollback to a password that the neighbor never proved it knows
// serving a connection that the withdrawn configuration accepted.
func TestRollbackRefusesAConnectionAcceptedUnderTheNewPassword(t *testing.T) {
	for _, replacer := range peerReplacers() {
		t.Run(replacer.name, func(t *testing.T) {
			r, settings := coveredTestReactorWithPassword(t, passwordTestOld)
			journal := &testJournal{}
			next := *settings
			next.MD5Key = ""
			require.NoError(t, replacer.apply(r, &next, journal))

			conn := newReplacementTestConn(t, replacementTestPeer+":50000")
			var routed <-chan struct{}
			setRemovalProbe(r, func() {
				routed = routeTestConn(r, conn)
				requireHeldOrClosed(t, r, conn)
			})
			require.Empty(t, journal.Rollback())
			require.NotNil(t, routed, "the rollback removed nothing, so this test proves nothing")
			requireRouted(t, routed)
			peer := peerAt(t, r, replacementTestPeer)
			require.Equal(t, passwordTestOld, peer.Settings().MD5Key)
			require.Nil(t, peer.takeInboundConnection())
			requireRejected(t, conn)
		})
	}
}

// TestFailedPasswordChangeServesTheWaitingConnection checks a commit that would
// change the password and whose addition fails. The rollback puts the old peer
// back, so the connection was accepted under the password that peer has.
//
// VALIDATES: only a peer that joined records a change of password.
// PREVENTS: a commit that changed nothing resetting the neighbor.
func TestFailedPasswordChangeServesTheWaitingConnection(t *testing.T) {
	for _, replacer := range peerReplacers() {
		t.Run(replacer.name, func(t *testing.T) {
			r, settings := coveredTestReactorWithPassword(t, passwordTestOld)
			conn := newReplacementTestConn(t, replacementTestPeer+":50000")
			journal := &addRefusingJournal{}
			var routed <-chan struct{}
			setRemovalProbe(r, func() {
				journal.refuse = true
				routed = routeTestConn(r, conn)
				requireHeldOrClosed(t, r, conn)
			})

			next := *settings
			next.MD5Key = passwordTestNew
			require.ErrorIs(t, replacer.apply(r, &next, journal), errTestAddRefused)
			require.Empty(t, journal.Rollback())
			requireRouted(t, routed)
			requireHolds(t, peerAt(t, r, replacementTestPeer), conn)
		})
	}
}

// TestHeldInboundIsRejectedWhenThePasswordChanged checks the connection that a
// peer held before the start barrier opened, when the rebuild gives the peer
// another password. TestHeldInboundMovesToTheReplacedPeer is the control: under
// the same password the new peer takes it.
//
// VALIDATES: handHeldInbound compares the passwords.
// PREVENTS: a connection accepted with no password getting a session once the
// start barrier opens.
func TestHeldInboundIsRejectedWhenThePasswordChanged(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	log := captureReactorLog(t)
	r, settings := coveredTestReactor(t)
	conn := newReplacementTestConn(t, replacementTestPeer+":50000")
	require.Equal(t, inboundKept, peerAt(t, r, replacementTestPeer).setInboundConnection(conn))

	next := *settings
	next.MD5Key = passwordTestNew
	require.NoError(t, peerReplacers()[0].apply(r, &next, &testJournal{}))
	require.Nil(t, peerAt(t, r, replacementTestPeer).takeInboundConnection())
	requireRejected(t, conn)
	requirePasswordRefusal(t, log, inboundPasswordSetFix)
}

// TestDynamicMemberPasswordProvesNothing checks a configured peer that takes
// the address of a dynamic member under the password of that member's group.
//
// VALIDATES: leftPasswordLocked answers no password for a dynamic member.
// PREVENTS: an unsigned connection, which the kernel accepts for a group's
// neighbor, counting as one that was checked against the group's password.
func TestDynamicMemberPasswordProvesNothing(t *testing.T) {
	r := New(&Config{})
	group := newTestDynamicGroup("ix", []string{"10.0.0.0/24"}, 100)
	group.Settings.MD5Key = passwordTestOld
	r.SetDynamicGroups([]*DynamicGroupConfig{group})
	address := netip.MustParseAddr(replacementTestPeer)
	member := r.tryCreateDynamicPeer(address)
	require.NotNil(t, member)
	require.Equal(t, passwordTestOld, member.Settings().MD5Key, "the member must carry the password of its group, or this test proves nothing")
	arrival := r.inboundArrivals.Add(1)

	settings := NewPeerSettings(address, 65001, 65002, 0x01020301)
	settings.MD5Key = passwordTestOld
	require.True(t, r.beginPeerReplacement(settings.PeerKey()))
	require.NoError(t, r.RemovePeer(address))
	require.NoError(t, r.AddPeer(settings))
	r.endPeerReplacement(settings.PeerKey())

	peer := peerAt(t, r, replacementTestPeer)
	require.True(t, r.acceptedUnderAnotherPassword(peer, arrival))
	require.False(t, r.acceptedUnderAnotherPassword(peer, arrival+1))
}

// TestListenerForgetsARemovedPassword checks the next step that a refusal names
// after a commit removed the password: the neighbor removes it too, and its next
// connection MUST NOT meet a socket that still demands it.
//
// Method: two peers share a listener, so no removal closes it. One has a
// password and comes back without it. The listener MUST be another one, built
// with no password.
//
// VALIDATES: listenerPasswordStaleLocked, on the addition of a peer with no
// password.
// PREVENTS: the kernel dropping every connection of a neighbor that did what
// Ze told its operator.
func TestListenerForgetsARemovedPassword(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "freebsd" {
		t.Skip("setTCPMD5Sig (internal/core/network) sets TCP_MD5SIG only on Linux and FreeBSD; elsewhere the first listener cannot open")
	}
	r := New(&Config{ListenAddr: "127.0.0.1:0", Standalone: true})
	listenPort := freePort(t)
	keyed := startWindowPeer("127.0.0.3", listenPort)
	keyed.MD5Key = passwordTestOld
	require.NoError(t, r.AddPeer(startWindowPeer("127.0.0.2", listenPort)))
	require.NoError(t, r.AddPeer(keyed))
	w := openStartWindow(t, r)
	before := reactorListener(r, startWindowEndpoint(listenPort))
	require.NotNil(t, before)

	require.True(t, r.beginPeerReplacement(keyed.PeerKey()))
	require.NoError(t, r.RemovePeer(keyed.Address))
	require.NoError(t, r.AddPeer(startWindowPeer("127.0.0.3", listenPort)))
	r.endPeerReplacement(keyed.PeerKey())

	after := reactorListener(r, startWindowEndpoint(listenPort))
	require.NotNil(t, after)
	require.NotSame(t, before, after, "the listener still holds the removed password")
	factory, isReal := after.listenerFactory.(network.RealListenerFactory)
	require.True(t, isReal)
	require.Empty(t, factory.MD5Peers)
	w.release(t)
}

// TestPasswordRefusalIsReportedAfterAnotherRefusal checks that the minute that
// bounds the lines about one peer does not swallow a refusal for the password.
//
// VALIDATES: reportInboundRefused keeps that refusal outside the window.
// PREVENTS: the one sign of a wrong password being lost, because the neighbor
// opened two connections during the commit.
func TestPasswordRefusalIsReportedAfterAnotherRefusal(t *testing.T) {
	r, peer, log, _ := refusalTestPeer(t)
	earlier := newReplacementTestConn(t, replacementTestPeer+":50000")
	r.refuseInbound(earlier, peer, inboundRefusedSuperseded, nil)
	requireRejected(t, earlier)
	conn := newReplacementTestConn(t, replacementTestPeer+":50001")
	r.refuseInbound(conn, peer, inboundRefusedPassword, nil)
	requireRejected(t, conn)

	lines := refusalLines(log)
	require.Len(t, lines, 2)
	require.Contains(t, lines[1], inboundRefusedPassword.why())
	require.Len(t, report.Errors(0), 1)
}

// TestPasswordChangesForgetALeftAddress checks the bound on what the reactor
// keeps about changed passwords.
//
// VALIDATES: recordPasswordChangeLocked drops the entry of an address that no
// peer holds.
// PREVENTS: the map growing with every address a configuration ever named.
func TestPasswordChangesForgetALeftAddress(t *testing.T) {
	r := New(&Config{})
	for _, address := range []string{"10.0.0.1", "10.0.0.2"} {
		settings := NewPeerSettings(netip.MustParseAddr(address), 65001, 65002, 0x01020301)
		settings.MD5Key = passwordTestNew
		require.NoError(t, r.AddPeer(settings))
		require.Len(t, r.passwordChanges, 1)
		require.Contains(t, r.passwordChanges, settings.Address)
		require.NoError(t, r.RemovePeer(settings.Address))
	}
}
