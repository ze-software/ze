// VALIDATES: the per-interface link-store helpers in link_scope.go: LinkLSAs returns
// every link-local-scope LSA stored for an interface in stable key order; and the
// self-Link-LSA stale sweep FlushStaleLinkSelfLSAs floods a self Link-LSA absent from the
// regenerated keep set at MaxAge, and the last acknowledgment removes it (RFC 2328
// Sections 14 and 14.1).
// PREVENTS: a link view that omits stored LSAs or returns them unordered, a stale
// sweep that leaves a withdrawn self Link-LSA in the per-interface store, and one that
// drops it without a word to the neighbors, which then keep it for up to an hour.
package lsdb

import (
	"testing"
	"time"

	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

func TestLinkLSAsReturnsSortedForInterface(t *testing.T) {
	clock := &fakeClock{now: time.Unix(0, 0)}
	db := newTestDB(clock)
	a0 := area("0.0.0.0")
	lsaA := opaqueLSA(t, types.LSTypeOpaqueLink, 1, 0x10, rid("2.2.2.2"), types.InitialSequenceNumber, []byte{1, 2, 3, 4})
	lsaB := opaqueLSA(t, types.LSTypeOpaqueLink, 1, 0x20, rid("2.2.2.2"), types.InitialSequenceNumber, []byte{5, 6, 7, 8})
	if _, ok := db.installLink("eth0", a0, lsaA, false, true); !ok {
		t.Fatalf("installLink A rejected")
	}
	if _, ok := db.installLink("eth0", a0, lsaB, false, true); !ok {
		t.Fatalf("installLink B rejected")
	}

	got := db.LinkLSAs("eth0")
	if len(got) != 2 {
		t.Fatalf("LinkLSAs(eth0) len = %d, want 2", len(got))
	}
	if !got[0].Header.Key().Less(got[1].Header.Key()) {
		t.Fatalf("LinkLSAs not in ascending key order: %v then %v", got[0].Header.Key(), got[1].Header.Key())
	}
	keys := map[types.LSAKey]bool{got[0].Header.Key(): true, got[1].Header.Key(): true}
	if !keys[lsaA.Header.Key()] || !keys[lsaB.Header.Key()] {
		t.Fatalf("LinkLSAs missing an installed key: %+v", keys)
	}
	// An interface with no link store returns nil.
	if got := db.LinkLSAs("eth9"); got != nil {
		t.Fatalf("LinkLSAs(unknown) = %+v, want nil", got)
	}
}

func TestFlushStaleLinkSelfLSAsRemovesDropped(t *testing.T) {
	db, tx, _ := opaqueOriginateDB(t)
	a0 := area("0.0.0.0")
	h, ok := db.OriginateOpaque(OpaqueOriginateInput{
		Router: rid("1.1.1.1"), OpaqueType: 1, OpaqueID: 0x03, Scope: types.LSTypeOpaqueLink,
		Interface: "eth0", Area: a0, Options: types.OptionO, Body: []byte{1, 2, 3, 4},
	})
	if !ok {
		t.Fatalf("originate self link opaque failed")
	}
	if _, ok := db.LookupLinkLSA("eth0", h.Key()); !ok {
		t.Fatalf("self link opaque not installed")
	}

	// Regenerate with an empty keep set: the self Link-LSA is stale, and its flush is flooded
	// to the Full neighbor of eth0.
	tx.sends = nil
	if n := db.FlushStaleLinkSelfLSAs(rid("1.1.1.1"), map[LinkLSARef]struct{}{}); n != 1 {
		t.Fatalf("FlushStaleLinkSelfLSAs flushed %d, want 1", n)
	}
	if len(tx.sends) != 1 || tx.sends[0].iface != "eth0" || tx.sends[0].pkt.LSUpdate == nil {
		t.Fatalf("the flush sent %+v, want one LS Update on eth0", tx.sends)
	}
	flushed := tx.sends[0].pkt.LSUpdate.LSAs[0].Header
	if flushed.Key() != h.Key() || !flushed.Age.IsMaxAge() || !flushed.Sequence.NewerThan(h.Sequence) {
		t.Fatalf("flooded %+v, want %v at MaxAge past sequence %v", flushed, h.Key(), h.Sequence)
	}
	// The neighbor has not acknowledged it, so it stays, and the next pass flushes nothing.
	if held, ok := db.LookupLinkLSA("eth0", h.Key()); !ok || !held.Header.Age.IsMaxAge() {
		t.Fatalf("before the acknowledgment the store holds %+v (%v), want the LSA at MaxAge", held.Header, ok)
	}
	if n := db.FlushStaleLinkSelfLSAs(rid("1.1.1.1"), map[LinkLSARef]struct{}{}); n != 0 {
		t.Fatalf("a second pass flushed %d, want 0", n)
	}
	db.ReceiveAck(AckInput{Interface: "eth0", AreaID: a0, RouterID: rid("2.2.2.2"), Ack: packet.LSAck{Headers: []packet.LSAHeader{flushed}}})
	if got := db.LinkLSAs("eth0"); len(got) != 0 {
		t.Fatalf("eth0 link store not empty after the last acknowledgment: %+v", got)
	}
	// A flush on an unknown interface reports nothing flushed.
	if _, ok := db.WithdrawLinkSelf("eth9", h.Key()); ok {
		t.Fatalf("WithdrawLinkSelf(unknown) reported a flush")
	}
}
