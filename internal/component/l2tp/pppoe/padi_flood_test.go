package pppoe

import (
	"encoding/binary"
	"slices"
	"testing"
)

// buildTR101VendorTag builds a PPPoE Vendor-Specific (0x0105) tag carrying the
// Broadband Forum (3561 / 0x00000de9) TR-101 Agent-Circuit-Id (0x01) and/or
// Agent-Remote-Id (0x02) sub-tags.
func buildTR101VendorTag(circuitID, remoteID string) Tag {
	var val []byte
	val = binary.BigEndian.AppendUint32(val, 3561)
	if circuitID != "" {
		val = append(val, 0x01, byte(len(circuitID)))
		val = append(val, circuitID...)
	}
	if remoteID != "" {
		val = append(val, 0x02, byte(len(remoteID)))
		val = append(val, remoteID...)
	}
	return Tag{Type: TagVendorSpecific, Value: val}
}

func floodMAC(n int) [EthALen]byte {
	return [EthALen]byte{0x02, byte(n >> 24), byte(n >> 16), byte(n >> 8), byte(n), 0x01}
}

func sendPADRFromLastPADO(t *testing.T, s *InterfaceServer, sent *[][]byte, mac [EthALen]byte, vendorTag *Tag, relayID []byte) {
	t.Helper()
	var pado *Packet
	for _, raw := range slices.Backward(*sent) {
		pkt := parseSent(t, raw)
		if pkt.Code == CodePADO && pkt.DstMAC == mac {
			pado = pkt
			break
		}
	}
	if pado == nil {
		t.Fatalf("customer %x did not receive a PADO during concurrent flood", mac)
	}
	cookie := pado.FindTag(TagACCookie)
	if cookie == nil {
		t.Fatalf("PADO for %x missing AC-Cookie", mac)
	}
	padr := &Packet{
		Code:   CodePADR,
		DstMAC: s.hwAddr,
		SrcMAC: mac,
		Tags: []Tag{
			{Type: TagServiceName, Value: []byte("internet")},
			{Type: TagACCookie, Value: cookie.Value},
		},
	}
	if vendorTag != nil {
		padr.Tags = append(padr.Tags, *vendorTag)
	}
	if relayID != nil {
		padr.Tags = append(padr.Tags, Tag{Type: TagRelaySessionID, Value: relayID})
	}
	before := len(*sent)
	s.HandleDiscovery(padr)
	if len(*sent) != before+1 {
		t.Fatalf("customer %x PADR drew %d frames, want 1 PADS", mac, len(*sent)-before)
	}
	pads := parseSent(t, (*sent)[before])
	if pads.Code != CodePADS || pads.SID == 0 {
		t.Fatalf("customer %x got code=0x%02x sid=0x%04x, want PADS with non-zero SID", mac, pads.Code, pads.SID)
	}
}

// TestPADIFloodRandomizedMACDoesNotBlockOtherSubscribers reproduces the bug
// where a randomized-MAC PADI flood from one subscriber line exhausts the
// single per-interface counter and blocks legitimate subscribers on other lines
// (TR-101 Agent-Circuit-Id / Agent-Remote-Id, Relay-Session-Id, or separate VLAN).
func TestPADIFloodRandomizedMACDoesNotBlockOtherSubscribers(t *testing.T) {
	restore := SetNowUnix(func() int64 { return 1_700_000_000 })
	defer restore()

	t.Run("TR101_circuit_isolation", func(t *testing.T) {
		var sent [][]byte
		var bound []boundTransport
		s := newAdmittingServer(t, &sent, &bound, []string{"internet"})
		s.limiter = NewPADILimiter(5)

		attackerLine := buildTR101VendorTag("dslam1/1/1", "cust-a")
		for i := range 500 {
			s.HandleDiscovery(&Packet{
				Code:   CodePADI,
				DstMAC: [EthALen]byte(BroadcastMAC),
				SrcMAC: floodMAC(i + 1),
				Tags: []Tag{
					{Type: TagServiceName, Value: []byte("internet")},
					attackerLine,
				},
			})
		}
		if len(sent) > 5 {
			t.Fatalf("attacker received %d PADOs, want <= 5", len(sent))
		}
		if s.sessions.Count() != 0 {
			t.Fatalf("stateless PADI flood allocated %d sessions, want 0", s.sessions.Count())
		}

		custMAC := [EthALen]byte{0x02, 0xca, 0xfe, 0x00, 0x00, 0x02}
		custLine := buildTR101VendorTag("dslam1/1/2", "cust-b")
		s.HandleDiscovery(&Packet{
			Code:   CodePADI,
			DstMAC: [EthALen]byte(BroadcastMAC),
			SrcMAC: custMAC,
			Tags: []Tag{
				{Type: TagServiceName, Value: []byte("internet")},
				custLine,
			},
		})
		sendPADRFromLastPADO(t, s, &sent, custMAC, &custLine, nil)
		if s.sessions.Count() != 1 {
			t.Fatalf("sessions count = %d, want 1", s.sessions.Count())
		}
	})

	t.Run("RelaySessionID_isolation", func(t *testing.T) {
		var sent [][]byte
		var bound []boundTransport
		s := newAdmittingServer(t, &sent, &bound, []string{"internet"})
		s.limiter = NewPADILimiter(5)

		attackerRelay := []byte{0xaa, 0x01, 0x00, 0x01}
		for i := range 500 {
			s.HandleDiscovery(&Packet{
				Code:   CodePADI,
				DstMAC: [EthALen]byte(BroadcastMAC),
				SrcMAC: floodMAC(i + 1000),
				Tags: []Tag{
					{Type: TagServiceName, Value: []byte("internet")},
					{Type: TagRelaySessionID, Value: attackerRelay},
				},
			})
		}

		custMAC := [EthALen]byte{0x02, 0xca, 0xfe, 0x00, 0x00, 0x03}
		custRelay := []byte{0xbb, 0x02, 0x00, 0x01}
		s.HandleDiscovery(&Packet{
			Code:   CodePADI,
			DstMAC: [EthALen]byte(BroadcastMAC),
			SrcMAC: custMAC,
			Tags: []Tag{
				{Type: TagServiceName, Value: []byte("internet")},
				{Type: TagRelaySessionID, Value: custRelay},
			},
		})
		sendPADRFromLastPADO(t, s, &sent, custMAC, nil, custRelay)
	})

	t.Run("Untagged_flood_vs_TR101_customer", func(t *testing.T) {
		var sent [][]byte
		var bound []boundTransport
		s := newAdmittingServer(t, &sent, &bound, []string{"internet"})
		s.limiter = NewPADILimiter(5)

		for i := range 500 {
			s.HandleDiscovery(&Packet{
				Code:   CodePADI,
				DstMAC: [EthALen]byte(BroadcastMAC),
				SrcMAC: floodMAC(i + 2000),
				Tags:   []Tag{{Type: TagServiceName, Value: []byte("internet")}},
			})
		}

		custMAC := [EthALen]byte{0x02, 0xca, 0xfe, 0x00, 0x00, 0x04}
		custLine := buildTR101VendorTag("dslam1/1/4", "")
		s.HandleDiscovery(&Packet{
			Code:   CodePADI,
			DstMAC: [EthALen]byte(BroadcastMAC),
			SrcMAC: custMAC,
			Tags: []Tag{
				{Type: TagServiceName, Value: []byte("internet")},
				custLine,
			},
		})
		sendPADRFromLastPADO(t, s, &sent, custMAC, &custLine, nil)
	})

	t.Run("VLAN_subinterface_isolation", func(t *testing.T) {
		var sent100, sent101 [][]byte
		var bound100, bound101 []boundTransport
		s100 := newAdmittingServer(t, &sent100, &bound100, []string{"internet"})
		s100.ifName = "eth0.100"
		s100.limiter = NewPADILimiter(5)

		s101 := newAdmittingServer(t, &sent101, &bound101, []string{"internet"})
		s101.ifName = "eth0.101"
		s101.limiter = NewPADILimiter(5)

		for i := range 500 {
			s100.HandleDiscovery(&Packet{
				Code:   CodePADI,
				DstMAC: [EthALen]byte(BroadcastMAC),
				SrcMAC: floodMAC(i + 3000),
				Tags:   []Tag{{Type: TagServiceName, Value: []byte("internet")}},
			})
		}

		custMAC := [EthALen]byte{0x02, 0xca, 0xfe, 0x00, 0x00, 0x05}
		s101.HandleDiscovery(&Packet{
			Code:   CodePADI,
			DstMAC: [EthALen]byte(BroadcastMAC),
			SrcMAC: custMAC,
			Tags:   []Tag{{Type: TagServiceName, Value: []byte("internet")}},
		})
		sendPADRFromLastPADO(t, s101, &sent101, custMAC, nil, nil)
	})
}

func TestPADILimiterMemoryBoundedUnderFloods(t *testing.T) {
	nowSec := int64(1_700_000_000)
	restore := SetNowUnix(func() int64 { return nowSec })
	defer restore()

	t.Run("randomized_macs_on_single_line", func(t *testing.T) {
		l := newPADILimiterWithBounds(5, 64, 32)
		lineTag := buildTR101VendorTag("dslam1/1/1", "cust-a")
		allowed := 0
		for i := range 10000 {
			pkt := &Packet{
				Code:   CodePADI,
				SrcMAC: floodMAC(i + 1),
				Tags:   []Tag{lineTag},
			}
			if l.CheckPacket(pkt) {
				allowed++
			}
		}
		if allowed != 5 {
			t.Fatalf("allowed = %d, want 5", allowed)
		}
		macs, lines := l.entries()
		if macs > 64 {
			t.Fatalf("mac entries = %d, exceeds bound 64", macs)
		}
		if lines != 1 {
			t.Fatalf("line entries = %d, want 1", lines)
		}
	})

	t.Run("forged_lines_bounded_and_active_flooder_not_evicted", func(t *testing.T) {
		l := newPADILimiterWithBounds(2, 64, 16)
		floodLine := buildTR101VendorTag("dslam-attacker/1/1", "")
		for i := range 10 {
			ok := l.CheckPacket(&Packet{Code: CodePADI, SrcMAC: floodMAC(i + 1), Tags: []Tag{floodLine}})
			if i < 2 && !ok {
				t.Fatalf("initial flooder packet %d should be allowed", i)
			}
			if i >= 2 && ok {
				t.Fatalf("flooder packet %d beyond limit should be blocked", i)
			}
		}

		// Saturate remaining 15 line slots plus 1000 excess forged lines.
		for lineIdx := range 1000 {
			for k := range 3 {
				pkt := &Packet{
					Code:   CodePADI,
					SrcMAC: floodMAC(1000 + lineIdx*4 + k),
					Tags:   []Tag{buildTR101VendorTag("forged-"+string(rune('A'+lineIdx%26))+"-"+string(rune('0'+lineIdx%10))+"-"+string([]byte{byte('a' + lineIdx/260), byte('a' + (lineIdx/10)%26)}), "")},
				}
				l.CheckPacket(pkt)
			}
		}

		macs, lines := l.entries()
		if macs > 64 {
			t.Fatalf("mac entries = %d, exceeds maxMACs 64", macs)
		}
		if lines > 16 {
			t.Fatalf("line entries = %d, exceeds maxLines 16", lines)
		}

		// Attacker's already-exhausted line MUST remain tracked (not evicted).
		if l.CheckPacket(&Packet{Code: CodePADI, SrcMAC: floodMAC(99999), Tags: []Tag{floodLine}}) {
			t.Fatal("active flooding line was evicted and allowed again inside same 1s window")
		}

		// Overflow bucket itself must cap excess unknown lines at limit (2).
		extraTag := buildTR101VendorTag("extra-overflow-line", "")
		if l.CheckPacket(&Packet{Code: CodePADI, SrcMAC: floodMAC(99998), Tags: []Tag{extraTag}}) {
			t.Fatal("overflow bucket allowed beyond its per-second cap")
		}

		// Advance clock past 1s window: stale lines sweep cleanly and fresh customer proceeds.
		nowSec += 2
		freshTag := buildTR101VendorTag("dslam2/1/9", "cust-fresh")
		if !l.CheckPacket(&Packet{Code: CodePADI, SrcMAC: floodMAC(88888), Tags: []Tag{freshTag}}) {
			t.Fatal("fresh customer blocked after window expiry")
		}
	})

	t.Run("mac_ring_caps_under_high_limit", func(t *testing.T) {
		l := newPADILimiterWithBounds(10000, 64, 32)
		lineTag := buildTR101VendorTag("dslam1/2/1", "")
		for i := range 500 {
			l.CheckPacket(&Packet{Code: CodePADI, SrcMAC: floodMAC(i + 1), Tags: []Tag{lineTag}})
		}
		macs, _ := l.entries()
		if macs != 64 {
			t.Fatalf("mac ring len = %d, want capped 64", macs)
		}
	})

	t.Run("malformed_and_split_tr101_tags", func(t *testing.T) {
		l := newPADILimiterWithBounds(1, 32, 32)
		otherVendor := []byte{0x00, 0x00, 0x00, 0x09, 0x01, 0x03, 'a', 'b', 'c'}
		truncatedSubTag := []byte{0x00, 0x00, 0x0d, 0xe9, 0x01, 0x20, 'x'}
		shortTag := []byte{0x00, 0x00, 0x0d}
		emptySubTag := []byte{0x00, 0x00, 0x0d, 0xe9, 0x01, 0x00}
		// Malformed tags fall back without panic and do not collide with valid TR-101 lines.
		for idx, raw := range [][]byte{shortTag, otherVendor, truncatedSubTag, emptySubTag} {
			l.CheckPacket(&Packet{
				Code:   CodePADI,
				SrcMAC: floodMAC(50000 + idx),
				Tags:   []Tag{{Type: TagVendorSpecific, Value: raw}},
			})
		}

		// Split sub-tags across two 0x0105 tags share the combined Circuit+Remote identity.
		bbfCircuit := Tag{Type: TagVendorSpecific, Value: []byte{0x00, 0x00, 0x0d, 0xe9, 0x01, 0x03, 'c', '1', 'a'}}
		bbfRemote := Tag{Type: TagVendorSpecific, Value: []byte{0x00, 0x00, 0x0d, 0xe9, 0x02, 0x03, 'r', '1', 'a'}}
		if !l.CheckPacket(&Packet{Code: CodePADI, SrcMAC: floodMAC(60001), Tags: []Tag{bbfCircuit, bbfRemote}}) {
			t.Fatal("first split TR-101 packet should pass")
		}
		if l.CheckPacket(&Packet{Code: CodePADI, SrcMAC: floodMAC(60002), Tags: []Tag{buildTR101VendorTag("c1a", "r1a")}}) {
			t.Fatal("combined TR-101 packet should share bucket with equivalent split-tag line")
		}
	})
}

func TestPADILimiterStatelessPADISeparateFromStatefulPADR(t *testing.T) {
	nowSec := int64(1_700_000_000)
	restore := SetNowUnix(func() int64 { return nowSec })
	defer restore()

	var sent [][]byte
	var bound []boundTransport
	s := newAdmittingServer(t, &sent, &bound, []string{"internet"})
	s.limiter = NewPADILimiter(5)

	custMAC := [EthALen]byte{0x02, 0xde, 0xad, 0xbe, 0xef, 0x01}
	lineTag := buildTR101VendorTag("dslam1/3/1", "sub-1")
	padi := &Packet{
		Code:   CodePADI,
		DstMAC: [EthALen]byte(BroadcastMAC),
		SrcMAC: custMAC,
		Tags:   []Tag{{Type: TagServiceName, Value: []byte("internet")}, lineTag},
	}

	s.HandleDiscovery(padi)
	if len(sent) != 1 {
		t.Fatalf("first PADI sent %d frames, want 1 PADO", len(sent))
	}
	// Duplicate PADI from the same MAC inside 1s is deduped by PADILimiter.
	s.HandleDiscovery(padi)
	if len(sent) != 1 {
		t.Fatalf("duplicate PADI sent %d frames, want 1 total", len(sent))
	}
	// Stateless PADI must not block stateful PADR in the same second.
	sendPADRFromLastPADO(t, s, &sent, custMAC, &lineTag, nil)
	if s.sessions.Count() != 1 {
		t.Fatalf("sessions count = %d, want 1", s.sessions.Count())
	}
}

func TestPADILimiterFlatUntaggedFloodHonestBounds(t *testing.T) {
	nowSec := int64(1_700_000_000)
	restore := SetNowUnix(func() int64 { return nowSec })
	defer restore()

	l := newPADILimiterWithBounds(3, 32, 16)
	sameMAC := floodMAC(1)
	// Single-MAC flood is deduped at 1 without exhausting quota for other untagged MACs.
	for range 100 {
		l.CheckPacket(&Packet{Code: CodePADI, SrcMAC: sameMAC})
	}
	if !l.CheckPacket(&Packet{Code: CodePADI, SrcMAC: floodMAC(2)}) {
		t.Fatal("second untagged MAC should still pass after single-MAC deduped flood")
	}
	if !l.CheckPacket(&Packet{Code: CodePADI, SrcMAC: floodMAC(3)}) {
		t.Fatal("third untagged MAC should still pass within limit 3")
	}
	if l.CheckPacket(&Packet{Code: CodePADI, SrcMAC: floodMAC(4)}) {
		t.Fatal("untagged fallback bucket should cap randomized spoofed MACs at limit 3")
	}
	macs, lines := l.entries()
	if macs > 32 || lines != 0 {
		t.Fatalf("unexpected entries macs=%d lines=%d", macs, lines)
	}
}
