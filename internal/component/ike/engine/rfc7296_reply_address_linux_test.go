// Design: docs/architecture/ike/ipsec-9-ikev2-eap-nat.md -- NAT traversal, reply to the observed endpoint
// Related: rfc7296_reply_port_test.go -- the same rule where the two endpoints differ by port
// Related: rfc7296_natt_test.go -- nttNATTLink, the loopback link this test uses
//
// This is a Linux file because Linux answers on the whole of 127.0.0.0/8 with no
// configuration. macOS answers on 127.0.0.1 alone.

//go:build linux

package engine

import (
	"bytes"
	"net"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/ike/transport"
	"github.com/ze-software/ze/internal/component/ike/wire"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// VALIDATES: the response to a request goes to the ADDRESS the request came from when
// the configured peer has another address and the same port.
// PREVENTS: a responder that takes the observed port and keeps the configured address. A
// test whose two endpoints share one address stays green for it.
//
// RFC requirement: RFC7296-2.11-2 negative -- RFC 7296 Section 2.11: an implementation "MUST
// respond to the address and port from which the request was received." The peer is
// configured at 127.0.0.2 and its request comes from 127.0.0.1, with one port for both. The
// socket bound at the configured address and port receives no response: the first datagram it
// reads is the one the test sends there after Ze has handled the request. A response to the
// request is read at its source.
func TestRFC7296ReplyGoesToTheRequestAddressNotTheConfiguredOne(t *testing.T) {
	log := slogutil.DiscardLogger()
	ini, resp, ps := establishPSK(t)
	// requester is bound on 127.0.0.1, and the link makes its port the configured one.
	requester, ikeTr, _ := nttNATTLink(t, resp)
	source := nttPeerAddr(t, requester)

	configured := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 2), Port: source.Port}
	configuredConn, err := net.ListenUDP("udp4", configured)
	if err != nil {
		t.Fatalf("listen at the configured address %v: %v", configured, err)
	}
	t.Cleanup(func() { _ = configuredConn.Close() }) //nolint:errcheck // the socket dies with the test

	resp.PeerCfg.RemoteAddress = configured.IP.String()
	if got := resp.remoteUDPAddr(); got == nil || !sameUDPEndpoint(got, configured) {
		t.Fatalf("setup: the SA would send to %v before the request, want the configured %v", got, configured)
	}
	resp.bindSockets(ikeTr, nil)

	msgID := resp.ExpectedMsgID
	req := rtxIKEDelete(t, ini, msgID)
	ps.handleOwnedInbound(resp, transport.Packet{Data: req, RemoteAddr: source}, ikeTr, nil, log)

	// The response left before handleOwnedInbound returned. The sentinel leaves from the
	// same socket after it, so a response sent to this address is read first.
	if err := ikeTr.Send(rtxSentinel, configured); err != nil {
		t.Fatalf("send the sentinel to the configured address: %v", err)
	}
	if err := configuredConn.SetReadDeadline(time.Now().Add(rtxArrive)); err != nil {
		t.Fatalf("set read deadline: %v", err)
	}
	buf := make([]byte, 65535)
	n, _, err := configuredConn.ReadFromUDP(buf)
	if err != nil {
		t.Fatalf("the sentinel never arrived at the configured address: %v", err)
	}
	if !bytes.Equal(buf[:n], rtxSentinel) {
		t.Fatalf("a %d-octet datagram went to the configured address %v, and the request came from %v",
			n, configured, source)
	}

	// Control: Ze did answer this request, so the silence above is not an absent response.
	raw := rtxRecv(t, requester)
	if raw == nil {
		t.Fatalf("no response reached %v, the address the request came from", source)
	}
	msg := parseMsg(t, raw)
	if msg.Header.Flags&wire.FlagResponse == 0 {
		t.Errorf("the datagram at the request's source is not a response (flags %#x)", msg.Header.Flags)
	}
	if msg.Header.MessageID != msgID {
		t.Errorf("the response carries Message ID %d, want the request's %d", msg.Header.MessageID, msgID)
	}
}
