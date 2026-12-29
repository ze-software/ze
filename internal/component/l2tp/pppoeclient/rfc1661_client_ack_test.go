// Design: docs/architecture/l2tp/cpe-1-pppoe-client.md -- one negotiator answers a peer.
// Related: session.go -- negotiateLCP and sendLCPAck, the producers these tests drive.
// Related: rfc1661_client_negotiation_test.go -- clientReplyTo.
// RFC 1661 Section 5.2 -- see standards/rfc/short/rfc1661.md.

package pppoeclient

import (
	"bytes"
	"testing"

	"github.com/ze-software/ze/internal/component/l2tp/ppp"
)

// VALIDATES: the PPPoE client answers an acceptable server Configure-Request
// with a Configure-Ack that repeats the Identifier and the option bytes.
// Method: the same four acceptable options go out in ascending and in mixed
// Type order, and the Ack is compared with the request's own bytes.
// PREVENTS: a client that sends no Ack, or that writes the options it
// acknowledges from a list in its own order.
//
// RFC requirement: RFC1661-5.2-1 positive -- the PPPoE client answers an LCP Configure-Request whose MRU, CHAP-MD5, Magic-Number and PFC options are all acceptable with a Configure-Ack of the same Identifier.
// RFC requirement: RFC1661-5.2-2 positive -- the PPPoE client's LCP Configure-Ack holds the request's four options byte for byte, in the order the server sent them, whether or not that order follows the option Types.
func TestRFC1661ClientAckRepeatsOptionsInReceivedOrder(t *testing.T) {
	const id = 0x24
	mru := []byte{ppp.LCPOptMRU, 4, 0x05, 0x78}
	chap := []byte{ppp.LCPOptAuthProto, 5, 0xc2, 0x23, 5}
	magic := []byte{ppp.LCPOptMagic, 6, 0xde, 0xad, 0xbe, 0xef}
	pfc := []byte{ppp.LCPOptPFC, 2}
	for _, tc := range []struct {
		name    string
		options []byte
	}{
		{"ascending Types", bytes.Join([][]byte{mru, chap, magic, pfc}, nil)},
		{"mixed Types", bytes.Join([][]byte{pfc, magic, mru, chap}, nil)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			log := runClientLCP(t, serverFrame(ppp.LCPConfigureRequest, id, tc.options))
			code, _, ok := clientReplyTo(t, log, id)
			if !ok {
				t.Fatalf("the client sent no reply with Identifier %#x to an acceptable Configure-Request", id)
			}
			if code != ppp.LCPConfigureAck {
				t.Fatalf("the client answered an acceptable Configure-Request with %s, want configure-ack", ppp.LCPCodeName(code))
			}
			for _, packet := range log.lcpPackets(t) {
				if packet.Identifier != id {
					continue
				}
				if !bytes.Equal(packet.Data, tc.options) {
					t.Fatalf("Configure-Ack options = % x, want the request's own % x", packet.Data, tc.options)
				}
			}
		})
	}
}

// VALIDATES: the PPPoE client sends no Configure-Ack, before or after its
// refusal, for a request that holds one option it cannot accept.
// Method: each request pairs an acceptable option with one unacceptable value
// or one unrecognized Type. Every packet with the request's Identifier is
// read, and the refusal the client owes instead must be there.
// PREVENTS: a client that acknowledges every request it can parse.
//
// RFC requirement: RFC1661-5.2-1 negative -- the PPPoE client sends no Configure-Ack for an LCP Configure-Request with an MRU above its limit, which draws a Configure-Nak, or with an unrecognized option, which draws a Configure-Reject.
func TestRFC1661ClientDoesNotAckUnacceptableRequest(t *testing.T) {
	const id = 0x25
	for _, tc := range []struct {
		name    string
		options []byte
		want    uint8
	}{
		{"MRU above the limit", []byte{
			ppp.LCPOptMagic, 6, 0xde, 0xad, 0xbe, 0xef,
			ppp.LCPOptMRU, 4, 0x07, 0xd0,
		}, ppp.LCPConfigureNak},
		{"unrecognized Type", []byte{
			99, 4, 0xaa, 0xbb,
			ppp.LCPOptMRU, 4, 0x05, 0x78,
		}, ppp.LCPConfigureReject},
	} {
		t.Run(tc.name, func(t *testing.T) {
			log := runClientLCP(t, serverFrame(ppp.LCPConfigureRequest, id, tc.options))
			for _, packet := range log.lcpPackets(t) {
				if packet.Identifier != id {
					continue
				}
				if packet.Code == ppp.LCPConfigureAck {
					t.Fatalf("the client acknowledged an unacceptable Configure-Request: % x", packet.Data)
				}
			}
			code, _, ok := clientReplyTo(t, log, id)
			if !ok {
				t.Fatalf("the client sent no reply with Identifier %#x to an unacceptable Configure-Request", id)
			}
			if code != tc.want {
				t.Fatalf("the client answered with %s, want %s", ppp.LCPCodeName(code), ppp.LCPCodeName(tc.want))
			}
		})
	}
}
