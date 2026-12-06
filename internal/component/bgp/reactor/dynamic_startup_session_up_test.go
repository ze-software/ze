// Design: docs/architecture/api/process-protocol.md -- BARRIER (all plugins ready) before BGP peers start
// Related: reactor_dynamic_startup_barrier_test.go -- TestDynamicPeerWaitsForPluginStartupBarrier
// Related: reactor_dynamic.go -- createDynamicPeer gates peer startup on Reactor.peersStarted

package reactor

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
)

type dynamicStartupCallback struct {
	established chan *plugin.PeerInfo
}

func (c *dynamicStartupCallback) OnPeerEstablished(peer any) {
	info, ok := peer.(*plugin.PeerInfo)
	if !ok {
		return
	}
	copied := *info
	select {
	case c.established <- &copied:
	default:
	}
}

func (c *dynamicStartupCallback) OnPeerClosed(any, string) {}

// readBGPFrame reads one framed BGP message (header + body) from conn and
// returns its message type.
func readBGPFrame(t *testing.T, conn net.Conn) msgtype.MessageType {
	t.Helper()
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(startWindowBound)))
	header := make([]byte, message.HeaderLen)
	_, err := io.ReadFull(conn, header)
	require.NoError(t, err, "failed to read BGP header")
	for i := range message.MarkerLen {
		require.Equal(t, byte(0xFF), header[i], "byte %d of BGP marker", i)
	}
	msgLen := int(binary.BigEndian.Uint16(header[message.MarkerLen : message.MarkerLen+2]))
	require.GreaterOrEqual(t, msgLen, message.HeaderLen, "invalid BGP length %d", msgLen)
	if bodyLen := msgLen - message.HeaderLen; bodyLen > 0 {
		body := make([]byte, bodyLen)
		_, err = io.ReadFull(conn, body)
		require.NoError(t, err, "failed to read BGP body")
	}
	return msgtype.MessageType(header[message.MarkerLen+2])
}

// TestDynamicMemberConnectedBeforeBarrierDeliversSessionUpAfterStartPeers checks
// the full TCP socket path for a dynamic-group member that connects while
// plugins are still starting (before StartPeers opens Reactor.peersStarted):
//
//  1. Its TCP connection is accepted and parked in the peer's inbound slot,
//     without starting the peer or establishing the BGP session.
//  2. A subscriber that attaches after the connection arrived (before
//     StartPeers) observes NO premature session-up event before StartPeers.
//  3. Once StartPeers opens the barrier, the peer adopts the parked socket,
//     completes the BGP OPEN/KEEPALIVE handshake, and delivers OnPeerEstablished
//     to the subscriber.
//
// VALIDATES: AC-13 (journal row 2026-08-15 in session-up-before-its-subscriber.md,
// fixed by 784c25a39c).
// PREVENTS: a dynamic group member reaching Established before plugin
// subscribers complete Stage 5 ready, causing session-up events to be dropped.
func TestDynamicMemberConnectedBeforeBarrierDeliversSessionUpAfterStartPeers(t *testing.T) {
	listenPort := freePort(t)
	r := New(&Config{ListenAddr: "127.0.0.1:0"}) // Standalone=false: borrow mode
	srv := newBorrowedPluginServer(t, r)
	r.SetPluginServer(srv)

	dg := newTestDynamicGroup("ix-peers", []string{"127.0.0.0/8"}, 10)
	dg.Settings.Connection = ConnectionPassive
	dg.Settings.LocalAddress = netip.MustParseAddr("127.0.0.1")
	dg.Settings.LocalPort = uint16(listenPort)
	r.SetDynamicGroups([]*DynamicGroupConfig{dg})

	require.NoError(t, r.StartWithContext(context.Background()))
	t.Cleanup(func() { stopAndWait(t, r) })

	// Dial the dynamic group listener BEFORE StartPeers (modeling a member
	// connecting while plugins are still completing Stage 5 ready).
	conn := dialStartWindow(t, startWindowEndpoint(listenPort))

	// Send the remote peer's OPEN and KEEPALIVE immediately on the connected socket.
	openBytes := message.PackTo(&message.Open{
		Version:       4,
		MyAS:          65001,
		HoldTime:      90,
		BGPIdentifier: 0x0A000001,
	}, nil)
	kaBytes := message.PackTo(&message.Keepalive{}, nil)
	_, err := conn.Write(append(openBytes, kaBytes...))
	require.NoError(t, err)

	// Wait for the reactor to accept the socket into the dynamic peer's inbound slot.
	var dynPeer *Peer
	require.Eventually(t, func() bool {
		r.mu.RLock()
		defer r.mu.RUnlock()
		for _, p := range r.peers {
			if p.Settings().IsDynamic && p.Settings().GroupName == "ix-peers" {
				dynPeer = p
				return peerHoldsInbound(p)
			}
		}
		return false
	}, startWindowBound, time.Millisecond, "dynamic member's socket never reached its parked inbound slot")

	// Before StartPeers, the dynamic peer must remain unstarted with no session.
	assert.False(t, peerStarted(dynPeer), "dynamic member started before StartPeers")
	assert.Nil(t, dynPeer.currentSession(), "dynamic member opened a session before StartPeers")

	// A late subscriber attaches after the TCP connect + OPEN arrived, before
	// StartPeers (modeling an external/tier-1+ plugin finishing Stage 5 ready).
	lateSub := &dynamicStartupCallback{established: make(chan *plugin.PeerInfo, 1)}
	r.AddPeerLifecycleCallback(lateSub)

	select {
	case got := <-lateSub.established:
		require.Failf(t, "unexpected premature session-up", "received session-up for %s before StartPeers", got.AddrStr())
	default:
	}

	// Open the plugin startup barrier via StartPeers.
	startBorrowedPeers(t, r, srv)

	// The peer adopts its parked socket and sends OPEN then KEEPALIVE.
	assert.Equal(t, msgtype.TypeOPEN, readBGPFrame(t, conn), "expected BGP OPEN after StartPeers")
	assert.Equal(t, msgtype.TypeKEEPALIVE, readBGPFrame(t, conn), "expected BGP KEEPALIVE after OPEN")

	// The late subscriber must now receive the session-up event.
	select {
	case got := <-lateSub.established:
		assert.Equal(t, "ix-peers", got.GroupName)
		assert.Equal(t, netip.MustParseAddr("127.0.0.1"), got.Address)
		peerAS, known := got.PeerAS.ASN()
		assert.True(t, known, "dynamic peer AS must be learned from OPEN before session-up")
		assert.Equal(t, uint32(65001), peerAS)
	case <-time.After(startWindowBound):
		require.FailNow(t, "late subscriber never received session-up for dynamic member after StartPeers")
	}
}
