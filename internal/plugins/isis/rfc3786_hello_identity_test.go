// Design: docs/architecture/isis/isis-5-adjacency.md -- circuit and LSP identity.
// Goal: the identity used to establish a neighbor is the identity advertising it.
// Method: use the live dispatcher, Hello transmitter, originator, and config reload.

package isis

import (
	"testing"

	"github.com/ze-software/ze/internal/plugins/isis/adjacency"
	"github.com/ze-software/ze/internal/plugins/isis/lsdb"
	"github.com/ze-software/ze/internal/plugins/isis/packet"
	"github.com/ze-software/ze/internal/plugins/isis/transport"
	"github.com/ze-software/ze/internal/plugins/isis/types"
)

// rfc3786LANConfig runs one broadcast circuit at the default DIS priority, 64.
const rfc3786LANConfig = `{"isis":{"net":"49.0001.0000.0000.0001.00","interfaces":{"interface":{
"eth0":{"level":"l1","hello-interval":"3600","circuit-type":"broadcast"}}}}}`

// rfc3786PeerLANHello is the Level 1 LAN IIH of a neighbor that has heard ours.
// Its priority is 0, so Ze wins the DIS election and originates the pseudonode
// LSP that holds the neighbor.
func rfc3786PeerLANHello(t *testing.T, sys types.SystemID, area types.AreaID, heard [transport.MACLen]byte) []byte {
	t.Helper()
	var areaScratch [13]byte
	an := area.WriteTo(areaScratch[:], 0)
	h := packet.LANHello{
		PDUType:     packet.PDUTypeL1LANHello,
		CircuitType: packet.CircuitL1,
		SystemID:    sys,
		HoldingTime: types.HoldingTime(30),
		TLVs: []packet.TLV{
			{Type: packet.TLVAreaAddresses, Value: append([]byte{byte(an)}, areaScratch[:an]...)},
			{Type: packet.TLVProtocolsSupported, Value: []byte{packet.NLPIDIPv4}},
			{Type: packet.TLVIPInterfaceAddress, Value: []byte{192, 0, 2, 2}},
			{Type: packet.TLVISNeighbors, Value: heard[:]},
		},
	}
	buf := make([]byte, h.EncodedLen())
	return buf[:h.WriteTo(buf, 0)]
}

// rfc3786ListsNeighbor reports whether the TLVs of one LSP hold peer.
func rfc3786ListsNeighbor(t *testing.T, tlvs []packet.TLV, peer types.SystemID) bool {
	t.Helper()
	for _, tlv := range tlvs {
		if tlv.Type != packet.TLVExtendedISReach {
			continue
		}
		reach, err := packet.DecodeExtendedISReachTLV(tlv.Value)
		if err != nil {
			t.Fatal(err)
		}
		for _, neighbor := range reach.Entries {
			if neighbor.Neighbor == types.NewSourceID(peer, 0) {
				return true
			}
		}
	}
	return false
}

// assertNormalHelloIdentity checks the Hellos of the point-to-point circuit eth0,
// starting at index from of its captured frames. A reload that keeps the circuit
// keeps its capture too, and its older frames prove nothing about the reload.
func assertNormalHelloIdentity(t *testing.T, eng *engine, backend *protocolBackend, want types.SystemID, from int) {
	t.Helper()
	c := protocolLiveCircuit(t, eng, "eth0")
	peer := types.SystemID{0, 0, 0, 0, 0, 2}
	eng.dispatch.dispatch(transport.RawFrame{IfIndex: c.IfIndex(), PDU: p2pHelloPDU(t, peer, eng.cfg.NETs[0].AreaID())})
	if err := c.SendHello(adjacency.Level1); err != nil {
		t.Fatal(err)
	}
	eng.originate()
	entry := eng.lsdb.Lookup(lsdb.Level1, types.NewLSPID(types.NewSourceID(want, 0), 0))
	if entry == nil {
		t.Fatalf("missing normal LSP for %s", want)
	}
	lsp, err := entry.Decode()
	if err != nil {
		t.Fatal(err)
	}
	defer packet.ReleaseTLVs(lsp.TLVs)
	if !rfc3786ListsNeighbor(t, lsp.TLVs, peer) {
		t.Fatal("normal LSP does not contain the neighbor whose Hello identity is being checked")
	}
	capture := protocolCaptureFor(t, backend, "eth0")
	capture.mu.Lock()
	defer capture.mu.Unlock()
	var sawISH, sawIIH bool
	for _, wire := range capture.sent[from:] {
		if len(wire) < 5 {
			continue
		}
		if wire[0] == packet.ESISProtocolDiscriminator {
			h, err := packet.DecodeISH(wire)
			if err != nil {
				t.Fatal(err)
			}
			packet.ReleaseTLVs(h.TLVs)
			if h.NET.SystemID() != lsp.LSPID.SystemID() || !h.NET.Equal(eng.cfg.NETs[0]) {
				t.Fatalf("ISH identity %s disagrees with containing LSP %s or current NET", h.NET, lsp.LSPID)
			}
			sawISH = true
			continue
		}
		if packet.PDUType(wire[4]&0x1f) != packet.PDUTypeP2PHello {
			continue
		}
		p, err := packet.DecodePDU(wire)
		if err != nil {
			t.Fatal(err)
		}
		packet.ReleaseTLVs(p.P2PHello.TLVs)
		if p.P2PHello.SystemID != lsp.LSPID.SystemID() {
			t.Fatalf("IIH identity %s disagrees with containing LSP %s", p.P2PHello.SystemID, lsp.LSPID)
		}
		sawIIH = true
	}
	if !sawISH || !sawIIH {
		t.Fatalf("missing adjacency-establishment output: ISH=%v IIH=%v", sawISH, sawIIH)
	}
}

// RFC requirement: RFC3786-6-1 positive -- on a point-to-point circuit, the
// outgoing IS Hello and IS-IS Hello use the normal System ID of the production
// LSP containing their neighbor.
func TestRFC3786NormalHelloMatchesContainingLSP(t *testing.T) {
	eng, backend := protocolEngine(t, protocolP2PConfig)
	assertNormalHelloIdentity(t, eng, backend, types.SystemID{0, 0, 0, 0, 0, 1}, 0)
}

// RFC requirement: RFC3786-6-1 positive -- on a broadcast circuit, the outgoing
// LAN IS-IS Hello uses the System ID of the production pseudonode LSP containing
// its neighbor.
func TestRFC3786LANHelloMatchesContainingLSP(t *testing.T) {
	eng, backend := protocolEngine(t, rfc3786LANConfig)
	c := protocolLiveCircuit(t, eng, "eth0")
	capture := protocolCaptureFor(t, backend, "eth0")
	peer := types.SystemID{0, 0, 0, 0, 0, 2}
	eng.dispatch.dispatch(transport.RawFrame{
		IfIndex: c.IfIndex(),
		SrcMAC:  [transport.MACLen]byte{0x02, 0, 0, 0, 0, 2},
		PDU:     rfc3786PeerLANHello(t, peer, eng.cfg.NETs[0].AreaID(), capture.HWAddr()),
	})
	if err := c.SendHello(adjacency.Level1); err != nil {
		t.Fatal(err)
	}
	source := c.LANID(adjacency.Level1)
	if !source.IsPseudonode() {
		t.Fatalf("LAN ID %s names no pseudonode, so no LSP holds the neighbor", source)
	}
	entry := eng.lsdb.Lookup(lsdb.Level1, types.NewLSPID(source, 0))
	if entry == nil {
		t.Fatalf("missing pseudonode LSP for %s", source)
	}
	lsp, err := entry.Decode()
	if err != nil {
		t.Fatal(err)
	}
	defer packet.ReleaseTLVs(lsp.TLVs)
	if !rfc3786ListsNeighbor(t, lsp.TLVs, peer) {
		t.Fatal("pseudonode LSP does not contain the neighbor whose Hello identity is being checked")
	}
	capture.mu.Lock()
	defer capture.mu.Unlock()
	sawHello := false
	for _, wire := range capture.sent {
		if len(wire) < 5 {
			continue
		}
		if packet.PDUType(wire[4]&0x1f) != packet.PDUTypeL1LANHello {
			continue
		}
		p, err := packet.DecodePDU(wire)
		if err != nil {
			t.Fatal(err)
		}
		packet.ReleaseTLVs(p.LANHello.TLVs)
		if p.LANHello.SystemID != lsp.LSPID.SystemID() {
			t.Fatalf("LAN IIH identity %s disagrees with containing LSP %s", p.LANHello.SystemID, lsp.LSPID)
		}
		sawHello = true
	}
	if !sawHello {
		t.Fatal("no LAN IIH was sent")
	}
}

// RFC requirement: RFC3786-6-1 negative -- reloading the node's System ID or NET
// cannot leave a retained circuit sending its old identity beside the newly
// originated normal LSP. Both the IIH System ID and ISH NET follow the reload.
func TestRFC3786NormalHelloIdentityReload(t *testing.T) {
	eng, backend := protocolEngine(t, protocolP2PConfig)
	assertNormalHelloIdentity(t, eng, backend, types.SystemID{0, 0, 0, 0, 0, 1}, 0)
	for _, net := range []string{"49.0001.0000.0000.0009.00", "49.0002.0000.0000.0009.00"} {
		before := protocolCaptureFor(t, backend, "eth0")
		sentBefore := before.frameCount()
		reconcileTo(t, eng, `{"isis":{"net":"`+net+`","interfaces":{"interface":{
"eth0":{"level":"l1","hello-interval":"3600","circuit-type":"point-to-point"}}}}}`)
		from := 0
		if protocolCaptureFor(t, backend, "eth0") == before {
			from = sentBefore
		}
		assertNormalHelloIdentity(t, eng, backend, types.SystemID{0, 0, 0, 0, 0, 9}, from)
	}
}
