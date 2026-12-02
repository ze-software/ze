// VALIDATES: spec-daemon-drain-before-stop AC-25 (a) LSDB flooding primitives --
// LSDB.RetransmitPending tracks per-neighbor retransmit-list membership across
// queueing and LSAck receipt, and LSDB.GraceQueued records only self-originated
// Grace-LSAs that actually entered a neighbor's retransmit list, survives LSAck
// and ReleaseLink teardown, ignores non-Grace link LSAs and peer Grace-LSAs aged
// to MaxAge by Tick, and replaces its record when a later instance is queued.
// PREVENTS: restart-kind drain treating an unqueued Grace-LSA as acknowledged,
// mistaking a peer's aged Grace-LSA for our own, or losing queue evidence when an
// LSAck or interface teardown races ahead of the wait-set build.
package lsdb

import (
	"testing"
	"time"

	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

func graceBody(period uint32, reason uint8) []byte {
	return packet.EncodeGraceLSA(packet.GraceLSA{GracePeriod: period, Reason: reason})
}

func TestLSDBRetransmitPending(t *testing.T) {
	clock := &fakeClock{now: time.Unix(100, 0)}
	db := newTestDB(clock)
	tx := &txRecorder{}
	db.SetTx(tx.Send)

	self := rid("1.1.1.1")
	n1 := rid("2.2.2.2")
	n2 := rid("3.3.3.3")
	area0 := area("0.0.0.0")
	db.SetSelfRouterID(self)
	db.SetTopology(func() []InterfaceInfo {
		return []InterfaceInfo{{
			Name:               "eth0",
			AreaID:             area0,
			AreaType:           types.AreaTypeNormal,
			NetworkType:        types.NetworkBroadcast,
			State:              InterfaceStateDR,
			Address:            ip4("10.0.0.1"),
			NetworkMask:        ip4("255.255.255.0"),
			Cost:               10,
			RouterID:           self,
			DR:                 self,
			Options:            types.OptionE | types.OptionO,
			RetransmitInterval: 5,
			TransmitDelay:      1,
			Neighbors: []NeighborInfo{
				{RouterID: n1, Address: naddr4("10.0.0.2"), State: NeighborStateFull, OpaqueCapable: true},
				{RouterID: n2, Address: naddr4("10.0.0.3"), State: NeighborStateFull, OpaqueCapable: true},
			},
		}}
	})

	hdr, ok := db.OriginateOpaque(OpaqueOriginateInput{
		Router:     self,
		OpaqueType: packet.GraceOpaqueType,
		OpaqueID:   0,
		Scope:      types.LSTypeOpaqueLink,
		Area:       area0,
		Interface:  "eth0",
		Options:    types.OptionO,
		Body:       graceBody(120, 1),
	})
	if !ok {
		t.Fatalf("OriginateOpaque returned ok=false")
	}

	k1 := NeighborKey{Interface: "eth0", RouterID: n1}
	k2 := NeighborKey{Interface: "eth0", RouterID: n2}
	key := hdr.Key()

	if !db.RetransmitPending(k1, key) {
		t.Fatalf("expected RetransmitPending true for %v after flood", k1)
	}
	if !db.RetransmitPending(k2, key) {
		t.Fatalf("expected RetransmitPending true for %v after flood", k2)
	}

	// LSAck from n1 clears n1 only, leaving n2 pending.
	if reason := db.ReceiveAck(AckInput{
		Interface: "eth0",
		AreaID:    area0,
		RouterID:  n1,
		Ack:       packet.LSAck{Headers: []packet.LSAHeader{hdr}},
	}); reason != "" {
		t.Fatalf("ReceiveAck(n1) reason = %q", reason)
	}
	if db.RetransmitPending(k1, key) {
		t.Errorf("RetransmitPending(%v) still true after matching LSAck", k1)
	}
	if !db.RetransmitPending(k2, key) {
		t.Errorf("RetransmitPending(%v) cleared by n1's LSAck", k2)
	}
}

func TestLSDBGraceQueued(t *testing.T) {
	clock := &fakeClock{now: time.Unix(100, 0)}
	db := newTestDB(clock)
	tx := &txRecorder{}
	db.SetTx(tx.Send)

	self := rid("1.1.1.1")
	opaqueNbr := rid("2.2.2.2")
	nonOpaqueNbr := rid("3.3.3.3")
	fullListNbr := rid("4.4.4.4")
	area0 := area("0.0.0.0")
	db.SetSelfRouterID(self)
	db.SetTopology(func() []InterfaceInfo {
		return []InterfaceInfo{{
			Name:               "eth0",
			AreaID:             area0,
			AreaType:           types.AreaTypeNormal,
			NetworkType:        types.NetworkBroadcast,
			State:              InterfaceStateDR,
			Address:            ip4("10.0.0.1"),
			NetworkMask:        ip4("255.255.255.0"),
			Cost:               10,
			RouterID:           self,
			DR:                 self,
			Options:            types.OptionE | types.OptionO,
			RetransmitInterval: 5,
			TransmitDelay:      1,
			Neighbors: []NeighborInfo{
				{RouterID: opaqueNbr, Address: naddr4("10.0.0.2"), State: NeighborStateFull, OpaqueCapable: true},
				{RouterID: nonOpaqueNbr, Address: naddr4("10.0.0.3"), State: NeighborStateFull, OpaqueCapable: false},
				{RouterID: fullListNbr, Address: naddr4("10.0.0.4"), State: NeighborStateFull, OpaqueCapable: true},
			},
		}}
	})

	kOpaque := NeighborKey{Interface: "eth0", RouterID: opaqueNbr}
	kNonOpaque := NeighborKey{Interface: "eth0", RouterID: nonOpaqueNbr}
	kFullList := NeighborKey{Interface: "eth0", RouterID: fullListNbr}

	// Fill fullListNbr's retransmit list to MaxRetransmitPerNeighbor so queueRetransmit
	// refuses the upcoming Grace-LSA for fullListNbr.
	for i := range MaxRetransmitPerNeighbor {
		dummy := packet.LSAHeader{
			Type:              types.LSTypeRouter,
			LinkStateID:       types.LinkStateID{10, byte(i >> 16), byte(i >> 8), byte(i)},
			AdvertisingRouter: rid("9.9.9.9"),
			Sequence:          types.InitialSequenceNumber,
			Length:            types.LSAHeaderLen,
		}
		if !db.queueRetransmit(area0, kFullList, dummy, make([]byte, types.LSAHeaderLen)) {
			t.Fatalf("failed to seed retransmit list entry %d", i)
		}
	}

	// 1. Non-Grace link-scope opaque LSA (opaque type 1) records nothing in graceQueued.
	nonGraceHdr, ok := db.OriginateOpaque(OpaqueOriginateInput{
		Router:     self,
		OpaqueType: 1,
		OpaqueID:   0,
		Scope:      types.LSTypeOpaqueLink,
		Area:       area0,
		Interface:  "eth0",
		Options:    types.OptionO,
		Body:       []byte{0, 1, 0, 4, 1, 2, 3, 4},
	})
	if !ok {
		t.Fatalf("non-Grace OriginateOpaque returned ok=false")
	}
	if _, recorded := db.GraceQueued(kOpaque, nonGraceHdr.Key()); recorded {
		t.Fatalf("non-Grace link-scope opaque LSA must not be recorded in GraceQueued")
	}

	// 2. Peer-originated Grace-LSA received, aged to MaxAge by Tick, and flooded via
	// floodLink must NOT be recorded in graceQueued.
	peerBody := graceBody(120, 1)
	peerKey := types.LSAKey{
		Type:              types.LSTypeOpaqueLink,
		LinkStateID:       packet.OpaqueLinkStateID(packet.GraceOpaqueType, 0),
		AdvertisingRouter: opaqueNbr,
	}
	peerLSA := encodeDecodeLSA(t, opaqueEncoder(peerKey, types.OptionO, peerBody)(types.InitialSequenceNumber, false))
	if reason := db.ReceiveUpdate(ReceiveInput{
		Interface: "eth0",
		AreaID:    area0,
		RouterID:  opaqueNbr,
		Src:       naddr4("10.0.0.2"),
		Update:    packet.LSUpdate{LSAs: []packet.LSA{peerLSA}},
	}); reason != "" {
		t.Fatalf("ReceiveUpdate(peer Grace-LSA) reason = %q", reason)
	}
	clock.Add(time.Duration(types.MaxAge) * time.Second)
	db.Tick(clock.Now())
	if _, recorded := db.GraceQueued(kOpaque, peerKey); recorded {
		t.Fatalf("peer Grace-LSA aged to MaxAge by Tick must not be recorded in GraceQueued")
	}

	// 3. Self-originated Grace-LSA: queued for opaqueNbr only, skipped for nonOpaqueNbr
	// (no O-bit) and fullListNbr (retransmit list at capacity).
	hdr1, ok := db.OriginateOpaque(OpaqueOriginateInput{
		Router:     self,
		OpaqueType: packet.GraceOpaqueType,
		OpaqueID:   0,
		Scope:      types.LSTypeOpaqueLink,
		Area:       area0,
		Interface:  "eth0",
		Options:    types.OptionO,
		Body:       graceBody(120, 1),
	})
	if !ok {
		t.Fatalf("first Grace OriginateOpaque returned ok=false")
	}
	graceKey := hdr1.Key()
	got1, ok := db.GraceQueued(kOpaque, graceKey)
	if !ok || !SameInstance(got1, hdr1) {
		t.Fatalf("GraceQueued(opaqueNbr) = (%+v, %v), want same instance as %+v", got1, ok, hdr1)
	}
	if _, ok := db.GraceQueued(kNonOpaque, graceKey); ok {
		t.Errorf("non-opaque neighbor unexpectedly recorded in GraceQueued")
	}
	if _, ok := db.GraceQueued(kFullList, graceKey); ok {
		t.Errorf("full-retransmit-list neighbor unexpectedly recorded in GraceQueued")
	}

	// 4. GraceQueued survives ReceiveAck.
	if reason := db.ReceiveAck(AckInput{
		Interface: "eth0",
		AreaID:    area0,
		RouterID:  opaqueNbr,
		Ack:       packet.LSAck{Headers: []packet.LSAHeader{hdr1}},
	}); reason != "" {
		t.Fatalf("ReceiveAck(hdr1) reason = %q", reason)
	}
	if db.RetransmitPending(kOpaque, graceKey) {
		t.Fatalf("RetransmitPending should be false after ReceiveAck")
	}
	gotAfterAck, ok := db.GraceQueued(kOpaque, graceKey)
	if !ok || !SameInstance(gotAfterAck, hdr1) {
		t.Fatalf("GraceQueued did not survive ReceiveAck: got (%+v, %v)", gotAfterAck, ok)
	}

	// 5. A later flood of a newer self-originated Grace-LSA instance replaces the stored header.
	clock.Add(10 * time.Second)
	hdr2, ok := db.OriginateOpaque(OpaqueOriginateInput{
		Router:     self,
		OpaqueType: packet.GraceOpaqueType,
		OpaqueID:   0,
		Scope:      types.LSTypeOpaqueLink,
		Area:       area0,
		Interface:  "eth0",
		Options:    types.OptionO,
		Body:       graceBody(180, 2),
	})
	if !ok {
		t.Fatalf("second Grace OriginateOpaque returned ok=false")
	}
	if SameInstance(hdr1, hdr2) {
		t.Fatalf("second Grace origination unexpectedly matched first instance")
	}
	got2, ok := db.GraceQueued(kOpaque, graceKey)
	if !ok || !SameInstance(got2, hdr2) {
		t.Fatalf("GraceQueued after second flood = (%+v, %v), want %+v", got2, ok, hdr2)
	}

	// 6. FlushStaleLinkSelfLSAs (driven by v6OriginateSelf) must preserve self-originated
	// Grace-LSAs because their lifecycle belongs to the GR restarter, not Link-LSA refresh.
	db.FlushStaleLinkSelfLSAs(self, map[LinkLSARef]struct{}{})
	gotAfterFlush, stillThere := db.LookupLink("eth0", graceKey)
	if !stillThere || !SameInstance(gotAfterFlush, hdr2) {
		t.Fatalf("FlushStaleLinkSelfLSAs deleted or altered active self-originated Grace-LSA: got (%+v, %v)", gotAfterFlush, stillThere)
	}

	// 7. GraceQueued survives ReleaseLink teardown even though ReleaseLink clears the
	// retransmit list for eth0.
	db.ReleaseLink("eth0")
	if db.RetransmitPending(kOpaque, graceKey) {
		t.Fatalf("ReleaseLink did not clear retransmit list")
	}
	gotAfterRelease, ok := db.GraceQueued(kOpaque, graceKey)
	if !ok || !SameInstance(gotAfterRelease, hdr2) {
		t.Fatalf("GraceQueued did not survive ReleaseLink: got (%+v, %v)", gotAfterRelease, ok)
	}
}
