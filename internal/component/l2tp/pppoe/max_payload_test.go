// Design: docs/architecture/l2tp/bng-5-pppoe.md -- the server claims no MRU above 1492
// Related: discovery.go -- BuildPADO and BuildPADS

package pppoe_test

import (
	"testing"

	"github.com/ze-software/ze/internal/component/l2tp/pppoe"
)

// TestServerDoesNotClaimALargerPayload sends the PPP-Max-Payload tag of a
// client that wants 1500 octets in its PADI and PADR.
//
// RFC 4638 Section 4 makes the echo of that tag a statement that the server
// supports an MRU above 1492 octets, which this server does not.
//
// VALIDATES: neither the PADO nor the PADS carries the tag, and both still
// echo the Host-Uniq tag that stood beside it.
// PREVENTS: a client reporting a 1500-octet payload as agreed on a session
// whose LCP caps the MRU at 1492.
func TestServerDoesNotClaimALargerPayload(t *testing.T) {
	acMAC := [pppoe.EthALen]byte{0x02, 0x11, 0x22, 0x33, 0x44, 0x55}
	client := [pppoe.EthALen]byte{0x02, 0xaa, 0xbb, 0xcc, 0xdd, 0xee}
	tags := []pppoe.Tag{
		{Type: pppoe.TagServiceName},
		{Type: pppoe.TagHostUniq, Value: []byte{1, 2, 3, 4}},
		{Type: pppoe.TagPPPMaxPayload, Value: []byte{0x05, 0xdc}}, // 1500.
	}
	padi := pppoe.Packet{Code: pppoe.CodePADI, SrcMAC: client, Tags: tags}
	padr := pppoe.Packet{Code: pppoe.CodePADR, SrcMAC: client, Tags: tags}
	var padoBuf, padsBuf [pppoe.EthMaxLen]byte
	for name, frame := range map[string][]byte{
		"PADO": pppoe.BuildPADO(padoBuf[:], acMAC, &padi, "ac", nil, nil),
		"PADS": pppoe.BuildPADS(padsBuf[:], acMAC, &padr, "ac", 7),
	} {
		t.Run(name, func(t *testing.T) {
			reply, err := pppoe.ParseDiscovery(frame)
			if err != nil {
				t.Fatalf("parse % x: %v", frame, err)
			}
			if reply.FindTag(pppoe.TagHostUniq) == nil {
				t.Fatal("the reply lost the Host-Uniq tag")
			}
			if tag := reply.FindTag(pppoe.TagPPPMaxPayload); tag != nil {
				t.Fatalf("the reply claims a PPP payload of % x", tag.Value)
			}
		})
	}
}
