// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- a rekey the peer refuses, and what ends the wait
// RFC: standards/rfc/short/rfc7296.md -- TEMPORARY_FAILURE (Section 2.25)
// Related: reconcile.go -- setChildSA and setSA end the refusal hold of the SA they replace
// Related: child_rekey_fix_test.go -- the refusals that arm the hold

package engine

import (
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/ike/transport"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// rheArm sets all four rekey holds of ps an hour ahead and returns the check for them. The
// check takes which of the two refusal holds the step under test must have ended. The
// TEMPORARY_FAILURE holds must always be left.
func rheArm(ps *PeerSession) func(t *testing.T, childEnded, ikeEnded bool) {
	until := time.Now().Add(time.Hour)
	ps.childRekeyHoldUntil, ps.ikeRekeyHoldUntil = until, until
	ps.childRekeyRefusedUntil, ps.ikeRekeyRefusedUntil = until, until
	return func(t *testing.T, childEnded, ikeEnded bool) {
		t.Helper()
		if got := ps.childRekeyRefusedUntil.IsZero(); got != childEnded {
			t.Errorf("the Child SA refusal hold ended = %v, want %v", got, childEnded)
		}
		if got := ps.ikeRekeyRefusedUntil.IsZero(); got != ikeEnded {
			t.Errorf("the IKE SA refusal hold ended = %v, want %v", got, ikeEnded)
		}
		// RFC 7296 Section 2.25: the wait is for the peer to finish what it is doing.
		if !ps.childRekeyHoldUntil.Equal(until) {
			t.Error("the Child SA TEMPORARY_FAILURE hold changed")
		}
		if !ps.ikeRekeyHoldUntil.Equal(until) {
			t.Error("the IKE SA TEMPORARY_FAILURE hold changed")
		}
	}
}

// VALIDATES: the wait after a refused rekey ends with the SA it was for. A Child SA the
// peer's own rekey installs ends the Child SA wait alone, an IKE SA rekey ends the IKE SA
// wait alone, and a promoted successor with its Child SA ends both. Clearing the Child SA
// ends neither, and no step ends a TEMPORARY_FAILURE hold.
// PREVENTS: the first rekey of a new SA held back by an answer to another SA's rekey, and an
// immediate retry against a peer that asked ze to wait.
func TestRefusalHoldEndsWithItsSA(t *testing.T) {
	log := slogutil.DiscardLogger()
	t.Run("peer-rekeys-the-child-sa", func(t *testing.T) {
		f := rbOwner(t, rbOptions{})
		check := rheArm(f.ps)
		f.peer.NextMsgID = f.local.ExpectedMsgID
		req, pending, err := initiateChildRekey(f.peer, f.peerChild)
		if err != nil {
			t.Fatalf("the peer starts a Child SA rekey: %v", err)
		}
		defer pending.clear()
		f.ps.handleOwnedInbound(f.local, transport.Packet{
			Data: req, RemoteAddr: nttPeerAddr(t, f.peerTr), LocalAddr: nttPeerAddr(t, f.myTr), NATT: true,
		}, f.myTr, f.dp, f.log)
		if f.ps.getChildSA() == f.child {
			t.Fatal("ze installed no replacement for the peer's rekey")
		}
		check(t, true, false)
	})
	t.Run("ike-sa-rekeyed", func(t *testing.T) {
		ini, resp, ps := establishPSK(t)
		check := rheArm(ps)
		_, successor := rekeyIKEPair(t, ini, resp)
		ps.adoptRekeyedIKESA(resp, successor, NewSATable(), log)
		if ps.getSA() != successor {
			t.Fatal("the rekeyed IKE SA was not adopted")
		}
		check(t, false, true)
	})
	t.Run("successor-promoted", func(t *testing.T) {
		ps := &PeerSession{peerName: "hold-end"}
		check := rheArm(ps)
		ps.setPendingChild(&ChildSA{InboundSPI: 0xA1, OutboundSPI: 0xB1})
		check(t, false, false)
		ps.promotePendingSA(&SA{PeerName: "hold-end", State: StateEstablished})
		if ps.getChildSA() == nil {
			t.Fatal("the pending Child SA was not promoted")
		}
		check(t, true, true)
	})
	t.Run("sa-cleared", func(t *testing.T) {
		ps := &PeerSession{peerName: "hold-end"}
		check := rheArm(ps)
		ps.setChildSA(nil)
		ps.setSA(nil)
		check(t, false, false)
	})
}
