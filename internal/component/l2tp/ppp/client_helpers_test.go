// Design: docs/architecture/l2tp/cpe-1-pppoe-client.md -- the judgments both PPP roles share
// Related: session_run.go -- TransmitMRU and LCPFatalReject

package ppp

import (
	"strings"
	"testing"
)

// TestTransmitMRU gives the helper each side's limit, stated and not stated.
//
// VALIDATES: the smaller limit wins, and a zero of either side means 1500.
// PREVENTS: a zero read as a limit of no octets, or one side left out.
func TestTransmitMRU(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		peerMRU, localMax, want uint16
	}{
		{"neither stated", 0, 0, 1500},
		{"peer not stated", 0, 1492, 1492},
		{"local not stated", 1400, 0, 1400},
		{"peer below local", 1400, 1492, 1400},
		{"peer equal to local", 1492, 1492, 1492},
		{"peer above local", 1500, 1492, 1492},
		{"both above 1500", 9000, 8000, 8000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := TransmitMRU(tc.peerMRU, tc.localMax); got != tc.want {
				t.Fatalf("TransmitMRU(%d, %d) = %d, want %d", tc.peerMRU, tc.localMax, got, tc.want)
			}
		})
	}
}

// TestLCPFatalReject judges a Code-Reject of each Code from 0 to 12, a
// Protocol-Reject, and packets that are neither.
//
// VALIDATES: RFC 1661 Section 4.3: a reject of Codes 1 to 8 or of LCP is
// fatal, and its reason names what was rejected. Everything else is not.
// PREVENTS: a session ended by a reject of an Echo Code or of an NCP, or by a
// packet too short to name anything.
func TestLCPFatalReject(t *testing.T) {
	type reject struct {
		name  string
		pkt   LCPPacket
		names string // Empty when the reject is not fatal.
	}
	cases := []reject{
		{name: "code-reject empty", pkt: LCPPacket{Code: LCPCodeReject}},
		{name: "protocol-reject of LCP", pkt: LCPPacket{Code: LCPProtocolReject, Data: []byte{0xc0, 0x21}}, names: "Protocol-Rejected LCP"},
		{name: "protocol-reject of IPCP", pkt: LCPPacket{Code: LCPProtocolReject, Data: []byte{0x80, 0x21}}},
		{name: "protocol-reject of one octet", pkt: LCPPacket{Code: LCPProtocolReject, Data: []byte{0xc0}}},
		{name: "protocol-reject empty", pkt: LCPPacket{Code: LCPProtocolReject}},
		{name: "echo-request", pkt: LCPPacket{Code: LCPEchoRequest, Data: []byte{1, 1, 0, 4}}},
		{name: "configure-reject", pkt: LCPPacket{Code: LCPConfigureReject, Data: []byte{1, 4, 5, 220}}},
	}
	for code := range uint8(13) {
		tc := reject{name: "code-reject of " + LCPCodeName(code), pkt: LCPPacket{Code: LCPCodeReject, Data: []byte{code, 1, 0, 4}}}
		if code >= 1 && code <= 8 {
			tc.names = LCPCodeName(code)
		}
		cases = append(cases, tc)
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reason, fatal := LCPFatalReject(tc.pkt)
			if fatal != (tc.names != "") {
				t.Fatalf("fatal = %v with reason %q", fatal, reason)
			}
			if !fatal {
				if reason != "" {
					t.Fatalf("reason %q for a reject that is not fatal", reason)
				}
				return
			}
			if !strings.Contains(reason, tc.names) {
				t.Fatalf("reason %q does not name %q", reason, tc.names)
			}
		})
	}
}
