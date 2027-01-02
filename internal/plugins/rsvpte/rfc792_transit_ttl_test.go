// Design: docs/architecture/rsvpte/mpls-rsvp-te.md -- which received IP TTL ends a message in transit
// Related: rfc2205_router_alert_ttl_integration_linux_test.go -- the same datagram through Linux's Router Alert hand-over
//
// VALIDATES: a transit discards a PATH, PathTear or ResvConf whose IP TTL runs out on
// this node, and still receives a message addressed to it whatever its TTL.
// PREVENTS: relaying a datagram Linux handed over before it judged the TTL, while the
// Send_TTL inside the RSVP header still reads as alive.
package rsvpte

import (
	"bytes"
	"errors"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"
)

// expiryMessages are the message types a sender addresses past a transit (RFC 2205
// Section 3.11.5), each one the transit relays. Send_TTL is 64 in all of them, so only
// the IP TTL of the Packet can end one.
var expiryMessages = []struct {
	name  string
	kind  uint8
	build func(psb *pathStateBlock) []byte
}{
	{"PATH", MsgTypePath, func(psb *pathStateBlock) []byte {
		return buildPath(psb, rfc2205Ingress, defaultIPTTL)
	}},
	{"PathTear", MsgTypePathTear, func(psb *pathStateBlock) []byte {
		return buildPathTear(psb, rfc2205Ingress)
	}},
	{"ResvConf", MsgTypeResvConf, func(psb *pathStateBlock) []byte {
		confirmation := &ParsedMessage{Session: psb.Session, ResvConfirm: rfc2205Egress, Style: StyleSharedExplicit}
		descriptor := flowDescriptor{FlowSpec: psb.SenderTSpec, Filters: []reservationFilter{{Filter: psb.SenderTemplate}}}
		return buildResvConf(confirmation, &descriptor, rfc2205Ingress)
	}},
}

// sentTypesSince returns the type of each message ft sent after the first before ones.
func sentTypesSince(t *testing.T, ft *fakeTransport, before int) []uint8 {
	t.Helper()
	ft.mu.Lock()
	defer ft.mu.Unlock()
	var types []uint8
	for i := range ft.sent[before:] {
		header, err := DecodeHeader(ft.sent[before+i].payload)
		require.NoError(t, err)
		types = append(types, header.MsgType)
	}
	return types
}

// RFC requirement: RFC792-TimeExceeded-1 positive -- a transit that receives a PATH, PathTear or ResvConf addressed to the egress with IP TTL zero or one sends nothing for it, although its RSVP Send_TTL is 64.
// RFC requirement: RFC792-TimeExceeded-1 negative -- the same PATH, PathTear and ResvConf received with IP TTL two are each relayed once.
func TestRFC792TransitDiscardsExpiredRSVPDatagram(t *testing.T) {
	for _, message := range expiryMessages {
		for _, tc := range []struct {
			name string
			ttl  uint8
			want []uint8
		}{
			{"ttl-zero", 0, nil},
			{"ttl-one", 1, nil},
			{"ttl-two", 2, []uint8{message.kind}},
		} {
			t.Run(message.name+"/"+tc.name, func(t *testing.T) {
				e, ft, psb := rfc2205TransitWithPath(t)
				before := sentCount(ft)
				e.handlePacket(Packet{Src: rfc2205Ingress, Dst: rfc2205Egress, TTL: tc.ttl, Payload: message.build(psb)})
				require.Equal(t, tc.want, sentTypesSince(t, ft, before), "messages the transit sent")
				// Only a PathTear that is alive may change the state it names.
				_, held := e.table.Get(keyFromPSB(psb))
				tornDown := message.kind == MsgTypePathTear && tc.want != nil
				require.Equal(t, !tornDown, held, "the LSP stays in the table")
			})
		}
	}
}

// TestExpiredTTLAddressedToThisNodeIsReceived holds the other side of the check: the TTL
// ends a datagram in transit, never one that has arrived.
func TestExpiredTTLAddressedToThisNodeIsReceived(t *testing.T) {
	for _, ttl := range []uint8{0, 1} {
		egress, ft, _ := testEngine(t, rfc2205Egress.String(), nil)
		psb := rfc2205PSB()
		psb.ERO = psb.ERO[1:]
		egress.handlePacket(Packet{Src: rfc2205Ingress, Dst: rfc2205Egress, TTL: ttl,
			Payload: buildPath(psb, rfc2205Transit, defaultIPTTL)})
		require.Equal(t, []uint8{MsgTypeResv}, sentTypesSince(t, ft, 0), "the egress answers a PATH that arrived with IP TTL %d", ttl)

		transit, ft, psb := rfc2205TransitWithPath(t)
		before := sentCount(ft)
		transit.handlePacket(Packet{Src: rfc2205Egress, Dst: rfc2205Transit, TTL: ttl,
			Payload: resvFrom(psb, StyleSharedExplicit, resvErrFlowSpec)})
		require.Equal(t, []uint8{MsgTypeResv}, sentTypesSince(t, ft, before), "the transit accepts a RESV that arrived with IP TTL %d", ttl)
	}
}

// addressLookupFails is a transport that cannot list this node's addresses.
type addressLookupFails struct{ *fakeTransport }

func (addressLookupFails) LocalAddresses() ([]InterfaceAddress, error) {
	return nil, errors.New("no address answer")
}

// TestExpiredTTLWithoutAddressAnswerIsDropped covers a node that cannot tell whether the
// datagram is its own: it drops both kinds, and the warning names the message it dropped.
func TestExpiredTTLWithoutAddressAnswerIsDropped(t *testing.T) {
	for _, tc := range []struct {
		name    string
		packet  func(psb *pathStateBlock) Packet
		relayed []uint8
		dest    string
	}{
		{"in transit", func(psb *pathStateBlock) Packet {
			return Packet{Src: rfc2205Ingress, Dst: rfc2205Egress, Payload: buildPathTear(psb, rfc2205Ingress)}
		}, []uint8{MsgTypePathTear}, rfc2205Egress.String()},
		{"for this node", func(psb *pathStateBlock) Packet {
			failed := errorSpec{ErrorNode: rfc2205Egress, ErrorCode: ErrCodeRoutingProblem, ErrorValue: ErrValueNoRouteAvailable}
			return Packet{Src: rfc2205Egress, Dst: rfc2205Transit,
				Payload: buildPathErr(psb.Session, psb.SenderTemplate, psb.SenderTSpec, nil, failed)}
		}, []uint8{MsgTypePathErr}, rfc2205Transit.String()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, ft, psb := rfc2205TransitWithPath(t)
			e.transport = addressLookupFails{ft}
			var log bytes.Buffer
			e.log = slog.New(slog.NewTextHandler(&log, nil))
			reports := recordReports(t, e)
			before := sentCount(ft)
			packet := tc.packet(psb)

			packet.TTL = 1
			e.handlePacket(packet)
			require.Empty(t, sentTypesSince(t, ft, before), "nothing is sent for the dropped message")
			_, held := e.table.Get(keyFromPSB(psb))
			require.True(t, held, "the dropped message changes no state")
			require.Contains(t, log.String(), "message dropped")
			require.Contains(t, log.String(), "src="+packet.Src.String()+" dest="+tc.dest+" ttl=1")
			require.Contains(t, log.String(), "code=doctor-rsvpte-address-lookup-failed")
			raised := reports.events()
			require.Len(t, raised, 1)
			require.Equal(t, "doctor-rsvpte-address-lookup-failed", raised[0].Code)
			require.Contains(t, raised[0].Message, "no address answer")

			// The same message with TTL two needs no address answer, so the
			// lookup is what dropped it.
			packet.TTL = 2
			e.handlePacket(packet)
			require.Equal(t, tc.relayed, sentTypesSince(t, ft, before))
		})
	}
}
