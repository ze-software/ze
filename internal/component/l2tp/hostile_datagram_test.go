// Design: docs/architecture/wire/l2tp.md -- control datagrams from a sender that is not the peer
// Related: reactor.go -- handle, which finds the tunnel a control datagram names
// Related: reliable.go -- OnReceive, which reads its Ns and Nr

package l2tp

import (
	"encoding/binary"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// stranger is a host that is no peer of any tunnel these tests hold.
var stranger = netip.MustParseAddrPort("198.51.100.66:1701")

// receive hands r one datagram from from.
func receive(r *l2tpReactor, from netip.AddrPort, wire []byte) {
	r.handle(rxPacket{from: from, bytes: wire, release: func() {}})
}

// VALIDATES: RFC 2661 Section 8.1: "Once the source and destination ports and
// addresses are established, they MUST remain static for the life of the
// tunnel." A control message from another address changes nothing.
// PREVENTS: one datagram with a guessed Tunnel ID ending a tunnel and every
// session in it, or taking the peer's control traffic.
func TestAStrangerCannotTouchATunnel(t *testing.T) {
	stopCCN := func() []byte { return buildStopCCN(t, orderTestTID, 0, 0, 99, 1) }
	cases := map[string][]byte{
		"an acknowledgement": buildZLBAck(orderTestTID, 0, 0),
		"a hello":            buildHello(t, orderTestTID, 0, 0),
		"a StopCCN":          stopCCN(),
	}
	for name, wire := range cases {
		t.Run(name, func(t *testing.T) {
			r, tunnel := newReactorForTicketPaths(t, newSessionOrderBus())
			peer := tunnel.peerAddr

			receive(r, stranger, wire)

			require.Equal(t, peer, tunnel.peerAddr, "the tunnel now answers the stranger")
			require.Equal(t, L2TPTunnelEstablished, tunnel.state, "the stranger ended the tunnel")
			require.Len(t, tunnel.sessions, 1, "the stranger ended a session")
			require.Zero(t, tunnel.engine.nextRecvSeq, "the stranger's message took the peer's sequence number")
		})
	}

	r, tunnel := newReactorForTicketPaths(t, newSessionOrderBus())
	receive(r, tunnel.peerAddr, stopCCN())
	require.Equal(t, L2TPTunnelClosed, tunnel.state, "the peer's own StopCCN is ignored")
}

// VALIDATES: the peer's address is followed to another port only on the message
// the tunnel expects next.
// PREVENTS: an old or an empty message from another port of the peer's address
// taking its control traffic.
func TestAPeerMovesPortOnlyWithItsNextMessage(t *testing.T) {
	r, tunnel := newReactorForTicketPaths(t, newSessionOrderBus())
	peer := tunnel.peerAddr
	moved := netip.AddrPortFrom(peer.Addr(), peer.Port()+1)

	receive(r, moved, buildZLBAck(orderTestTID, 0, 0))
	require.Equal(t, peer, tunnel.peerAddr, "an empty message moved the peer")
	receive(r, moved, buildHello(t, orderTestTID, 5, 0))
	require.Equal(t, peer, tunnel.peerAddr, "a message out of sequence moved the peer")
	receive(r, moved, buildHello(t, orderTestTID, 0, 0))
	require.Equal(t, moved, tunnel.peerAddr, "the peer's next message did not move it")
	receive(r, peer, buildHello(t, orderTestTID, 0, 0))
	require.Equal(t, moved, tunnel.peerAddr, "a message the tunnel already had moved the peer")
}

// VALIDATES: RFC 2661 Section 5.8: a duplicate "MUST be acknowledged", to the port
// it came from.
// PREVENTS: a peer whose NAT port changed sending one message again until it
// gives the tunnel up.
func TestADuplicateIsAcknowledgedToItsSender(t *testing.T) {
	peer := netip.MustParseAddrPort("192.0.2.10:1701")
	moved := netip.MustParseAddrPort("192.0.2.10:1702")
	outbound := []sendRequest{
		{to: peer, bytes: make([]byte, ControlHeaderLen)},
		{to: peer, bytes: make([]byte, ControlHeaderLen+8)},
	}
	acknowledgeTo(moved, outbound)
	require.Equal(t, moved, outbound[0].to, "the acknowledgement went to the old port")
	require.Equal(t, peer, outbound[1].to, "a message of Ze's own followed an unproven port")
}

// VALIDATES: an SCCRQ that is not its sender's first message opens no tunnel.
// PREVENTS: one datagram for each slot leaving tunnels that nothing ends.
func TestAnSCCRQOutOfSequenceOpensNoTunnel(t *testing.T) {
	for _, numbers := range [][2]uint16{{5, 0}, {0, 5}} {
		r, _ := newReactorForTicketPaths(t, newSessionOrderBus())
		wire := buildSCCRQ(t, 99, "peer")
		binary.BigEndian.PutUint16(wire[8:], numbers[0])
		binary.BigEndian.PutUint16(wire[10:], numbers[1])
		receive(r, stranger, wire)
		require.Equal(t, 1, r.TunnelCount(), "Ns %d, Nr %d opened a tunnel", numbers[0], numbers[1])
	}
}

// VALIDATES: RFC 2661 Section 5.8: Nr is "the sequence number expected in the
// next control message to be received", so it never passes the next Ns Ze sends.
// PREVENTS: one false Nr acknowledging every message that is not delivered, and
// making each later acknowledgement of the peer read as old.
func TestAnNrOfAMessageNeverSentIsIgnored(t *testing.T) {
	now := time.Unix(1000, 0)
	engine := NewReliableEngine(ReliableConfig{PeerTunnelID: 7})
	_, err := engine.Enqueue(0, buildHello(t, 0, 0, 0)[ControlHeaderLen:], now, false)
	require.NoError(t, err)

	result := engine.OnReceive(MessageHeader{IsControl: true, Nr: 30000}, nil, now)
	require.Zero(t, result.Acked)
	require.Equal(t, ClassDiscarded, result.Class)

	result = engine.OnReceive(MessageHeader{IsControl: true, Nr: 2}, nil, now)
	require.Equal(t, ClassDiscarded, result.Class, "one past the next Ns is taken")

	result = engine.OnReceive(MessageHeader{IsControl: true, Nr: 1}, nil, now)
	require.Equal(t, 1, result.Acked, "the peer's true acknowledgement is ignored")

	// The numbers wrap from 65535 to 0.
	engine.nextSendSeq, engine.peerNr = 0, 65535
	require.False(t, engine.acknowledgesUnsent(MessageHeader{Nr: 65535}), "an old Nr reads as one not sent")
	require.False(t, engine.acknowledgesUnsent(MessageHeader{Nr: 0}), "the Nr after the wrap reads as one not sent")
	require.True(t, engine.acknowledgesUnsent(MessageHeader{Nr: 1}), "one past the wrap is taken")
}

// VALIDATES: RFC 2661 Section 4.4.3: the Tie Breaker chooses a tunnel "where both
// LAC and LNS request a tunnel concurrently".
// PREVENTS: an SCCRQ with a low Tie Breaker discarding a tunnel that is up.
func TestATieBreakerDoesNotDiscardAnEstablishedTunnel(t *testing.T) {
	r, tunnel := newReactorForTicketPaths(t, newSessionOrderBus())
	tunnel.tieBreaker = []byte{9, 9, 9, 9, 9, 9, 9, 9}

	receive(r, tunnel.peerAddr, buildSCCRQWithTieBreaker(t, 99, "peer", make([]byte, 8)))

	require.Equal(t, L2TPTunnelEstablished, tunnel.state)
	require.Same(t, tunnel, r.tunnelsByLocalID[tunnel.localTID])
	require.Equal(t, 2, r.TunnelCount(), "the SCCRQ of a peer that can have restarted was refused")
}
