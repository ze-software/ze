// Design: docs/architecture/ospf/ospf-7-lsdb-flooding.md -- link-scope origination and flush.
// Related: link_scope.go -- nextLinkOwnSequence and RenewLinkSelf, the code these tests drive.
// Related: opaque_as.go -- flushSelfLinkOpaque, the flush of both address families.
//
// VALIDATES: the flush of a link-scope LSA is newer than the copy it flushes, whoever sent this
// router that copy, and leaves at once. A renewal sends the same contents as a newer instance.
// PREVENTS: a Grace-LSA flush that the neighbors discard as older, so that they go on helping a
// router whose restart is over.
package lsdb

import (
	"bytes"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

// originateGrace originates a Type-9 Grace-LSA with body on eth0.
func originateGrace(db *LSDB, body []byte) (packet.LSAHeader, bool) {
	return db.OriginateOpaque(OpaqueOriginateInput{
		Router: rid("1.1.1.1"), OpaqueType: packet.GraceOpaqueType, Scope: types.LSTypeOpaqueLink,
		Interface: "eth0", Area: area("0.0.0.0"), Options: types.OptionO, Body: body,
	})
}

// TestLinkFlushIsNewerThanAReturnedCopy flushes the copy a neighbor returned after this router
// restarted. Method: the database before the restart sends two instances, as two preparations
// with different reasons do, and the one after it holds the second as received, with no record
// of having originated it. A flush counted from InitialSequenceNumber is older than that copy.
func TestLinkFlushIsNewerThanAReturnedCopy(t *testing.T) {
	before, _, clock := opaqueOriginateDB(t)
	if _, ok := originateGrace(before, []byte{0, 0, 0, 2}); !ok {
		t.Fatal("precondition: the first instance was not originated")
	}
	clock.Add(5 * time.Second)
	second, ok := originateGrace(before, []byte{0, 0, 0, 1})
	if !ok {
		t.Fatal("precondition: the second instance was not originated")
	}
	returned, ok := before.LookupLinkLSA("eth0", second.Key())
	if !ok {
		t.Fatal("precondition: the second instance is not stored")
	}
	after, _, _ := opaqueOriginateDB(t)
	if _, ok := after.installLink("eth0", area("0.0.0.0"), returned, false, true); !ok {
		t.Fatal("precondition: the returned copy was not stored")
	}

	flushed, ok := after.WithdrawLinkSelf("eth0", second.Key())

	if !ok {
		t.Fatal("WithdrawLinkSelf reported no flush")
	}
	if !flushed.Age.IsMaxAge() {
		t.Fatalf("flushed LSA age = %v, want MaxAge: the returned copy was sent again", flushed.Age)
	}
	if flushed.Sequence != second.Sequence.Next() {
		t.Fatalf("flushed LSA sequence = %v, want the one after the returned %v", flushed.Sequence, second.Sequence)
	}
}

// TestLinkFlushIsNotRateLimited flushes an LSA within MinLSInterval of its origination. The
// interval is between two originations, and a flush is none, so it also leaves the next
// origination where the first one put it.
func TestLinkFlushIsNotRateLimited(t *testing.T) {
	db, _, clock := opaqueOriginateDB(t)
	first, ok := originateGrace(db, []byte{0, 0, 0, 2})
	if !ok {
		t.Fatal("precondition: no LSA originated")
	}
	clock.Add(4 * time.Second)

	flushed, ok := db.WithdrawLinkSelf("eth0", first.Key())
	if !ok {
		t.Fatal("the flush was refused within MinLSInterval of the origination")
	}
	if !flushed.Age.IsMaxAge() {
		t.Fatalf("flushed LSA age = %v, want MaxAge", flushed.Age)
	}
	clock.Add(time.Second)
	if _, ok := originateGrace(db, []byte{0, 0, 0, 1}); !ok {
		t.Fatal("the flush delayed an origination that MinLSInterval allows")
	}
}

// TestRenewLinkSelf renews an LSA whose contents did not change: refused within MinLSInterval,
// then sent as the next instance, with LS age 0 and the same body.
func TestRenewLinkSelf(t *testing.T) {
	db, _, clock := opaqueOriginateDB(t)
	body := []byte{0, 0, 0, 2}
	first, ok := originateGrace(db, body)
	if !ok {
		t.Fatal("precondition: no LSA originated")
	}
	clock.Add(4 * time.Second)
	if h, renewed := db.RenewLinkSelf("eth0", first.Key()); renewed {
		t.Fatalf("renewed as %+v within MinLSInterval", h)
	}
	clock.Add(time.Second)

	h, renewed := db.RenewLinkSelf("eth0", first.Key())

	if !renewed {
		t.Fatal("not renewed after MinLSInterval")
	}
	if h.Sequence != first.Sequence.Next() {
		t.Fatalf("renewed LSA sequence = %v, want the one after %v", h.Sequence, first.Sequence)
	}
	if h.Age.Age() != 0 {
		t.Fatalf("renewed LSA age = %v, want 0", h.Age)
	}
	stored, ok := db.LookupLinkLSA("eth0", first.Key())
	if !ok {
		t.Fatal("the renewed LSA is not stored")
	}
	if !bytes.Equal(stored.Body, body) {
		t.Fatalf("renewed LSA body = %x, want %x", stored.Body, body)
	}
}
