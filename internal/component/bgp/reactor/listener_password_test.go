// Design: docs/architecture/behavior/peer-lifecycle.md -- which connection a peer with a TCP-MD5 password gets
// RFC: standards/rfc/short/rfc2385.md -- Section 2.0, the key is known by both ends of the connection
// Related: reactor.go -- listenSettingsLocked, the peers a listening socket is opened for
// Related: peer_replacement_password.go -- settleListenersLocked, passwordCoversSource, passwordOnAnotherPort
// Related: reactor_connection.go -- serveListenerConnection, which attributes the connection
// Related: peer_replacement_password_test.go -- the connection that was accepted before the password changed

package reactor

import (
	"context"
	"net"
	"net/netip"
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/report"
)

// listenPasswords returns the password that a socket opened now on port would
// hold for each address, and fails when an address has two.
func listenPasswords(t *testing.T, r *Reactor, port int) map[string]string {
	t.Helper()
	r.mu.RLock()
	defer r.mu.RUnlock()
	passwords := make(map[string]string)
	for _, entry := range r.md5PeersForListener(port) {
		address := entry.Addr.String()
		require.NotContains(t, passwords, address, "the kernel would keep only one of the two")
		passwords[address] = entry.Key
	}
	return passwords
}

// TestListenerKeepsThePasswordsOfThePeersBeingReplaced checks what a listening
// socket is opened with while one commit replaces several peers.
//
// Method: two peers with a password and one with GTSM share a port, and the
// commit changes the hold time of all three. It also removes a fourth peer, for
// good. The probe runs after each removal. A socket opened there MUST hold the
// password of both replaced peers and the GTSM TTL, and it MUST hold the
// password of the fourth peer only while that peer is configured. The rollback
// replaces the same three peers again, so the same holds there.
//
// VALIDATES: listenSettingsLocked, read by md5PeersForListener and
// listenTTLForListener.
// PREVENTS: the addition of the first peer opening a socket that accepts the
// second one's neighbor unsigned, or that answers a GTSM neighbor with a TTL it
// drops; and a socket keeping the password of a peer that left.
func TestListenerKeepsThePasswordsOfThePeersBeingReplaced(t *testing.T) {
	const one, two, gtsm, gone = "10.0.0.1", "10.0.0.2", "10.0.0.3", "10.0.0.4"
	captureGTSMSet(t)
	r := New(&Config{})
	var next []*PeerSettings
	for _, address := range []string{one, two, gtsm, gone} {
		settings := NewPeerSettings(netip.MustParseAddr(address), 65001, 65002, 0x01020301)
		settings.Name = "peer-" + address
		if address == gtsm {
			settings.OutTTL = 255
		} else {
			settings.MD5Key = "password-" + address
		}
		require.NoError(t, r.AddPeer(settings))
		if address == gone {
			continue
		}
		changed := *settings
		changed.ReceiveHoldTime = 30 * time.Second
		next = append(next, &changed)
	}
	replaced := map[string]string{one: "password-" + one, two: "password-" + two}
	before := map[string]string{one: "password-" + one, two: "password-" + two, gone: "password-" + gone}

	removals := 0
	setRemovalProbe(r, func() {
		removals++
		r.mu.RLock()
		_, configured := r.findPeerByAddr(netip.MustParseAddr(gone))
		ttl := r.listenTTLForListener(DefaultBGPPort)
		r.mu.RUnlock()
		want := replaced
		if configured {
			want = before
		}
		require.Equal(t, want, listenPasswords(t, r, DefaultBGPPort))
		require.Equal(t, uint8(255), ttl, "the socket would lose the GTSM TTL of a peer being replaced")
	})

	journal := &testJournal{}
	adapter := &reactorAPIAdapter{r: r}
	require.NoError(t, adapter.reconcilePeersJournaled(next, Globals{}, dynamicGroupsNotRead, "test", journal))
	require.Equal(t, 4, removals, "the commit did not remove the four peers, so this test proves nothing")
	require.Equal(t, replaced, listenPasswords(t, r, DefaultBGPPort))

	require.Empty(t, journal.Rollback())
	require.Equal(t, 7, removals, "the rollback did not remove the three peers, so this test proves nothing")
	require.Equal(t, before, listenPasswords(t, r, DefaultBGPPort))
	require.Empty(t, r.replacements)
}

// TestReplacedPeerOnAnotherPortKeepsItsOldSocket checks a peer that moves to
// another listen port while the commit goes on.
//
// VALIDATES: listenSettingsLocked compares the port of a peer that holds the
// address. Until the replacement ends, the old port keeps the old password.
// PREVENTS: the new password standing in for the old one on a socket that the
// new peer does not use, and both on one socket.
func TestReplacedPeerOnAnotherPortKeepsItsOldSocket(t *testing.T) {
	r, settings := coveredTestReactorWithPassword(t, passwordTestOld)
	require.True(t, r.beginPeerReplacement(settings.PeerKey()))
	require.NoError(t, r.RemovePeer(settings.Address))
	next := *settings
	next.LocalPort = 1179
	next.MD5Key = passwordTestNew
	require.NoError(t, r.AddPeer(&next))
	require.Equal(t, map[string]string{replacementTestPeer: passwordTestOld}, listenPasswords(t, r, DefaultBGPPort))
	require.Equal(t, map[string]string{replacementTestPeer: passwordTestNew}, listenPasswords(t, r, 1179))

	r.endPeerReplacement(settings.PeerKey())
	require.Empty(t, listenPasswords(t, r, DefaultBGPPort))
	require.Equal(t, map[string]string{replacementTestPeer: passwordTestNew}, listenPasswords(t, r, 1179))
}

// TestEndedReplacementLeavesNoStalePassword checks the listening socket that
// was opened during a replacement and holds the password of the peer that left.
//
// Method: another peer keeps the listener open. The replaced neighbor names no
// local address, so no listener is its own and the addition opens none again.
// When it comes back without the password, or not at all, the listener MUST be
// another one, open, with no password, and a connection that the old socket
// accepted MUST NOT reach the new peer. When nothing changed, the listener MUST
// be the same one, because opening it again resets the neighbors in its queue.
//
// VALIDATES: settleListenersLocked, called by endPeerReplacement.
// PREVENTS: the kernel dropping each connection of a neighbor that the
// configuration asks no password of.
func TestEndedReplacementLeavesNoStalePassword(t *testing.T) {
	for _, test := range []struct {
		name   string
		back   bool
		change func(next *PeerSettings)
		reopen bool
	}{
		{name: "the peer is not added again", reopen: true},
		{name: "the password is removed", back: true, change: func(next *PeerSettings) { next.MD5Key = "" }, reopen: true},
		{name: "the password is the same", back: true, change: func(next *PeerSettings) { next.ReceiveHoldTime = 30 * time.Second }},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := newIfaceTestReactor(t)
			port := r.config.Port
			require.NoError(t, r.AddPeer(startWindowPeer("127.0.0.2", port)))
			settings := NewPeerSettings(netip.MustParseAddr(replacementTestPeer), 65000, 65001, 0x01020304)
			settings.MD5Key = passwordTestOld
			require.NoError(t, r.AddPeer(settings))

			// A system without TCP-MD5 cannot open this socket, so the listener
			// is stored as a commit leaves it and never started.
			endpoint := startWindowEndpoint(port)
			opened := NewListener(endpoint)
			r.mu.Lock()
			opened.SetListenerFactory(network.RealListenerFactory{MD5Peers: r.md5PeersForListener(port)})
			r.listeners[endpoint] = opened
			r.listenersStarted = true
			r.mu.Unlock()
			require.Len(t, opened.md5Peers(), 1)
			arrival := r.inboundArrivals.Add(1)

			require.True(t, r.beginPeerReplacement(settings.PeerKey()))
			require.NoError(t, r.RemovePeer(settings.Address))
			if test.back {
				next := *settings
				test.change(&next)
				require.NoError(t, r.AddPeer(&next))
			}
			r.endPeerReplacement(settings.PeerKey())

			after := reactorListener(r, endpoint)
			require.NotNil(t, after, "the other peer lost its listener")
			if !test.reopen {
				require.Same(t, opened, after)
				require.False(t, r.acceptedUnderAnotherPassword(peerAt(t, r, replacementTestPeer), arrival))
				return
			}
			require.NotSame(t, opened, after, "the listener still holds the password of the peer that left")
			require.True(t, after.Running())
			require.Empty(t, after.md5Peers())
			if test.back {
				require.True(t, r.acceptedUnderAnotherPassword(peerAt(t, r, replacementTestPeer), arrival))
			}
		})
	}
}

// TestPeerThatMovedPortLeavesNoPasswordBehind checks a peer that names its
// local address, moves to another listen port and drops its password in one
// commit, while another peer keeps the listener of the old port open.
//
// Method: once the replacement ended, the listener of the old port MUST be
// another one, open, with no password. A connection that the new port accepted
// between the addition and that end MUST reach the peer. The one that the old
// port accepted before the commit MUST NOT.
//
// VALIDATES: settleListenersLocked opens the sockets of the port that the peer
// left, and records no number for them.
// PREVENTS: the kernel dropping the neighbor on the old port, with no password
// left in the configuration; and a connection of the new port refused because
// the old one was opened again after it.
func TestPeerThatMovedPortLeavesNoPasswordBehind(t *testing.T) {
	r := newIfaceTestReactor(t)
	oldPort := r.config.Port
	require.NoError(t, r.AddPeer(startWindowPeer("127.0.0.2", oldPort)))
	settings := startWindowPeer(replacementTestPeer, oldPort)
	settings.MD5Key = passwordTestOld
	require.NoError(t, r.AddPeer(settings))

	// Stored and never started, as in TestEndedReplacementLeavesNoStalePassword.
	endpoint := startWindowEndpoint(oldPort)
	opened := NewListener(endpoint)
	r.mu.Lock()
	opened.SetListenerFactory(network.RealListenerFactory{MD5Peers: r.md5PeersForListener(oldPort)})
	r.listeners[endpoint] = opened
	r.listenersStarted = true
	r.mu.Unlock()
	require.Len(t, opened.md5Peers(), 1)
	before := r.inboundArrivals.Add(1)

	newPort := freePort(t)
	require.NotEqual(t, oldPort, newPort)
	require.True(t, r.beginPeerReplacement(settings.PeerKey()))
	require.NoError(t, r.RemovePeer(settings.Address))
	require.NoError(t, r.AddPeer(startWindowPeer(replacementTestPeer, newPort)))
	moved := reactorListener(r, startWindowEndpoint(newPort))
	require.NotNil(t, moved, "the addition opened no listener on the new port")
	between := r.inboundArrivals.Add(1)
	r.endPeerReplacement(settings.PeerKey())

	after := reactorListener(r, endpoint)
	require.NotNil(t, after, "the other peer lost its listener")
	require.NotSame(t, opened, after, "the old port still holds the password of the peer that left it")
	require.True(t, after.Running())
	require.Empty(t, after.md5Peers())
	require.Same(t, moved, reactorListener(r, startWindowEndpoint(newPort)), "the listener of the new port was opened twice")

	peer := peerAt(t, r, replacementTestPeer)
	require.True(t, r.acceptedUnderAnotherPassword(peer, before))
	require.False(t, r.acceptedUnderAnotherPassword(peer, between), "a connection of the new port is refused")
}

// TestAddedPeerMeetsNoStalePassword checks a peer with no password that is
// added on a listener another peer kept open.
//
// Method: the listener holds a password. When it is for the address of the
// added peer and no peer has it any more, the listener MUST be another one,
// open, with no password. When it is that of the other peer, the listener MUST
// be the same one, because opening it again resets the neighbors in its queue.
//
// VALIDATES: listenerPasswordStaleLocked, for a peer that replaces none.
// PREVENTS: the kernel dropping each connection of a neighbor that the
// configuration asks no password of.
func TestAddedPeerMeetsNoStalePassword(t *testing.T) {
	const other = "127.0.0.2"
	for _, test := range []struct {
		name   string
		holder string
		reopen bool
	}{
		{name: "left by an earlier commit", holder: replacementTestPeer, reopen: true},
		{name: "of the other peer", holder: other},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := newIfaceTestReactor(t)
			port := r.config.Port
			kept := startWindowPeer(other, port)
			if test.holder == other {
				kept.MD5Key = passwordTestOld
			}
			require.NoError(t, r.AddPeer(kept))

			// Stored and never started, as in TestEndedReplacementLeavesNoStalePassword.
			endpoint := startWindowEndpoint(port)
			opened := NewListener(endpoint)
			opened.SetListenerFactory(network.RealListenerFactory{MD5Peers: []network.MD5Peer{
				{Addr: netip.MustParseAddr(test.holder).AsSlice(), Key: passwordTestOld},
			}})
			r.mu.Lock()
			r.listeners[endpoint] = opened
			r.listenersStarted = true
			r.mu.Unlock()

			require.NoError(t, r.AddPeer(startWindowPeer(replacementTestPeer, port)))
			after := reactorListener(r, endpoint)
			require.NotNil(t, after, "the other peer lost its listener")
			if !test.reopen {
				require.Same(t, opened, after)
				return
			}
			require.NotSame(t, opened, after, "the listener still holds the password of a peer that left")
			require.True(t, after.Running())
			require.Empty(t, after.md5Peers())
		})
	}
}

// afterStepJournal runs after once each recorded step was applied.
type afterStepJournal struct {
	testJournal
	after func()
}

func (j *afterStepJournal) Record(apply, undo func() error) error {
	if err := j.testJournal.Record(apply, undo); err != nil {
		return err
	}
	j.after()
	return nil
}

// TestUnsignedConnectionIsDroppedWhileTwoPeersAreReplaced is the end of the
// same defect on a real socket.
//
// Method: two peers with a password share a listener with a third that has
// none, and a commit replaces the two. After the first addition, which opens
// the listener again, an unsigned connection from the other replaced neighbor
// MUST NOT be accepted. The control is the third neighbor: its unsigned
// connection is accepted at that same moment, so the listener is open.
//
// VALIDATES: the kernel holds the password of a peer that is being replaced.
// PREVENTS: a neighbor with no password getting a session because it dialed
// between two additions.
func TestUnsignedConnectionIsDroppedWhileTwoPeersAreReplaced(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the test needs TCP_MD5SIG and every address of 127.0.0.0/8 on the loopback interface")
	}
	r := New(&Config{ListenAddr: "127.0.0.1:0", Standalone: true})
	listenPort := freePort(t)
	plain := startWindowPeer("127.0.0.2", listenPort)
	require.NoError(t, r.AddPeer(plain))
	next := []*PeerSettings{plain}
	replaced := []string{"127.0.0.3", "127.0.0.4"}
	for _, address := range replaced {
		settings := startWindowPeer(address, listenPort)
		settings.MD5Key = passwordTestOld
		require.NoError(t, r.AddPeer(settings))
		changed := *settings
		changed.ReceiveHoldTime = 30 * time.Second
		next = append(next, &changed)
	}
	w := openStartWindow(t, r)
	dial := func(source string) error {
		// The kernel answers an unsigned SYN with nothing, so the dial ends
		// with this bound. An accepted one ends at once.
		dialer := net.Dialer{Timeout: 500 * time.Millisecond, LocalAddr: &net.TCPAddr{IP: net.ParseIP(source)}}
		conn, err := dialer.DialContext(context.Background(), "tcp4", startWindowEndpoint(listenPort))
		if err != nil {
			return err
		}
		return conn.Close()
	}

	bothLeft := false
	checked := 0
	journal := &afterStepJournal{after: func() {
		var missing []string
		for _, address := range replaced {
			r.mu.RLock()
			_, held := r.findPeerByAddr(netip.MustParseAddr(address))
			r.mu.RUnlock()
			if !held {
				missing = append(missing, address)
			}
		}
		if len(missing) == len(replaced) {
			bothLeft = true
			return
		}
		if !bothLeft {
			return
		}
		for _, address := range missing {
			checked++
			require.NoError(t, dial("127.0.0.2"), "control: the listener must be open")
			require.Error(t, dial(address), "the kernel accepted an unsigned connection from a neighbor with a password")
		}
	}}
	adapter := &reactorAPIAdapter{r: r}
	require.NoError(t, adapter.reconcilePeersJournaled(next, Globals{}, dynamicGroupsNotRead, "test", journal))
	require.Equal(t, 1, checked, "nothing ran between the two additions, so this test proves nothing")
	w.release(t)
}

// passwordSocketConn gives r one connection from remote that a socket on
// 192.0.2.1:port accepted, and reports whether a peer took it. The connection
// MUST be open exactly when one did.
func passwordSocketConn(t *testing.T, r *Reactor, remote string, port int) bool {
	t.Helper()
	conn := dynamicInboundConnection(t, "192.0.2.1", remote)
	conn.local.Port = port
	taken := false
	r.connCallback = func(net.Conn, *PeerSettings) { taken = true }
	r.handleListenerConnection(conn, netip.MustParseAddr("192.0.2.1"), port)
	require.Equal(t, taken, !conn.closed, "the connection was taken and closed, or neither")
	return taken
}

// TestPeerWithAPasswordTakesNoConnectionOfAnotherPort checks two peers on one
// local address with two listen ports. The password of the second is on the
// socket of its own port alone.
//
// Method: the second neighbor connects to each port. On the port of the other
// peer the connection MUST be closed when the second peer has a password. The
// control without a password is taken on both.
//
// VALIDATES: passwordOnAnotherPort, read by serveListenerConnection.
// PREVENTS: a neighbor getting a session with no TCP-MD5 because it dialed
// another port of Ze.
func TestPeerWithAPasswordTakesNoConnectionOfAnotherPort(t *testing.T) {
	const neighbor, ownPort = "198.51.100.2", 1179
	for _, test := range []struct {
		name     string
		password string
		port     int
		taken    bool
	}{
		{name: "password, port of another peer", password: passwordTestOld, port: DefaultBGPPort},
		{name: "password, its own port", password: passwordTestOld, port: ownPort, taken: true},
		{name: "no password, port of another peer", port: DefaultBGPPort, taken: true},
		{name: "no password, its own port", port: ownPort, taken: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			report.ResetForTest()
			t.Cleanup(report.ResetForTest)
			r := newTestReactor(t)
			for _, address := range []string{"198.51.100.1", neighbor} {
				settings := NewPeerSettings(netip.MustParseAddr(address), 65000, 65001, 0x01020304)
				settings.LocalAddress = netip.MustParseAddr("192.0.2.1")
				if address == neighbor {
					settings.LocalPort = ownPort
					settings.MD5Key = test.password
				}
				r.peers[settings.PeerKey()] = NewPeer(settings)
			}
			require.Equal(t, test.taken, passwordSocketConn(t, r, neighbor, test.port))
		})
	}
}

// TestSolePeerWithAPasswordTakesOnlyItsNeighbor checks a peer that is the only
// one on its listen port, so that its listener gives it each connection. The
// kernel asks the password of the neighbor's address alone.
//
// VALIDATES: passwordCoversSource, read by serveListenerConnection.
// PREVENTS: any host getting the session of a peer with a password, by
// connecting from an address that the kernel holds no password for.
func TestSolePeerWithAPasswordTakesOnlyItsNeighbor(t *testing.T) {
	const neighbor, other = "198.51.100.2", "198.51.100.99"
	for _, test := range []struct {
		name     string
		password string
		remote   string
		taken    bool
	}{
		{name: "password, another address", password: passwordTestOld, remote: other},
		{name: "password, the neighbor", password: passwordTestOld, remote: neighbor, taken: true},
		{name: "no password, another address", remote: other, taken: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := newTestReactor(t)
			settings := NewPeerSettings(netip.MustParseAddr(neighbor), 65000, 65001, 0x01020304)
			settings.LocalAddress = netip.MustParseAddr("192.0.2.1")
			settings.LocalPort = 1179
			settings.MD5Key = test.password
			r.peers[settings.PeerKey()] = NewPeer(settings)
			require.Equal(t, test.taken, passwordSocketConn(t, r, test.remote, 1179))
		})
	}
}

// TestCreatedPeerLeavesAReplacedAddressAlone checks `create bgp peer` for the
// address of a configured peer that a commit removed and is about to add again.
//
// VALIDATES: AddDynamicPeerWithGrant reads the replacement mark.
// PREVENTS: the created peer taking the address, so that the addition, or the
// rollback, is refused with ErrPeerExists and the configured peer is lost.
func TestCreatedPeerLeavesAReplacedAddressAlone(t *testing.T) {
	r := newDynamicPeerReactor(t, 65001, 0x01020304)
	address := netip.MustParseAddr("192.0.2.7")
	key := netip.AddrPortFrom(address, DefaultBGPPort)
	create := func() error {
		return r.AddDynamicPeer(address, map[string]any{
			"connection": map[string]any{"local": map[string]any{"ip": "auto"}},
			"session":    map[string]any{"asn": map[string]any{"remote": "65002"}},
		})
	}
	require.True(t, r.beginPeerReplacement(key))
	require.ErrorIs(t, create(), ErrPeerExists)
	require.Empty(t, r.peers)
	require.Empty(t, r.createdPeers, "a refused creation left its mark")

	r.endPeerReplacement(key)
	require.NoError(t, create(), "control: the address is free once the replacement ended")
}
