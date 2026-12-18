// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- which request takes the window in one owner tick
// Related: established.go -- maintainSA, the tick that orders the rekeys and the probe

package engine

import (
	"errors"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/ike/wire"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// dpoLoopWait bounds the wait for an owner loop that must end on its own. The loop
// ticks once a second, so a passing run ends in the first seconds of it.
const dpoLoopWait = 10 * time.Second

// dpoStart runs the owner loop of r on its own goroutine, and returns the channel that
// carries the error the loop ends with.
func dpoStart(r *refusedRig, dpd *dpdState, childLT, ikeLT *lifetimeState) chan error {
	r.ps.stopCh = make(chan struct{})
	r.ps.supersede = make(chan struct{}, 1)
	done := make(chan error, 1)
	go func() {
		done <- r.ps.maintainSA(r.sa, dpd, childLT, ikeLT,
			testIKEGroup(), NewSATable(), r.dp, r.myTr, nil, slogutil.DiscardLogger())
	}()
	return done
}

// dpoFirstRequest runs one owner loop until the peer reads its first request, stops the
// loop, and returns the exchange type of that request. It fails the test when the same
// tick wrote a second one.
func dpoFirstRequest(t *testing.T, r *refusedRig, dpd *dpdState, childLT, ikeLT *lifetimeState) uint8 {
	t.Helper()
	done := dpoStart(r, dpd, childLT, ikeLT)
	first := rtxRecv(t, r.peerTr)
	close(r.ps.stopCh)
	if err := <-done; err != nil {
		t.Fatalf("owner loop after stop: %v", err)
	}
	if first == nil {
		t.Fatal("the owner loop wrote no request")
	}
	rtxExpectSilence(t, r.peerTr, r.myTr, r.sa.remoteUDPAddr(), "a second request in the same tick")
	return parseMsg(t, first).Header.ExchangeType
}

// VALIDATES: in a tick that owes a rekey and a new liveness probe, the rekey takes the
// one request window and the probe waits, for a Child SA rekey and an IKE SA rekey.
// PREVENTS: the tunnel loss seen in the delete-while-window-held interop scenario. The
// link came back with a Child SA rekey overdue, the next tick gave the window to a
// probe, the rekey waited one more tick, and the hard lifetime ended the SA in it.
func TestDueRekeyTakesTheWindowBeforeANewProbe(t *testing.T) {
	cases := []struct {
		name           string
		childLT, ikeLT *lifetimeState
		kind           rekeyKind
	}{
		{name: "Child SA rekey", childLT: winSoftExpired(), kind: rekeyChild},
		{name: "IKE SA rekey", ikeLT: winSoftExpired(), kind: rekeyIKE},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newRefusedRig(t)
			dpd := winDueDPD()
			if got := dpoFirstRequest(t, r, dpd, c.childLT, c.ikeLT); got != wire.ExchangeCreateChildSA {
				t.Errorf("the first request exchange = %d, want CREATE_CHILD_SA (the due rekey)", got)
			}
			if dpd.awaitingReply() {
				t.Error("the probe was raised while the rekey held the window")
			}
			if r.ps.pendingRekey == nil {
				t.Fatal("the due rekey is not outstanding")
			}
			defer r.ps.pendingRekey.clear()
			if r.ps.pendingRekey.kind != c.kind {
				t.Errorf("the outstanding rekey kind = %d, want %d", r.ps.pendingRekey.kind, c.kind)
			}
		})
	}
}

// VALIDATES: a rekey that is due but held back by the peer's TEMPORARY_FAILURE does not
// take the window, so the probe still goes out in that tick.
// PREVENTS: a rekey that cannot be sent silencing dead peer detection for as long as its
// soft lifetime, a level trigger, stands.
func TestHeldRekeyLeavesTheWindowToTheProbe(t *testing.T) {
	r := newRefusedRig(t)
	r.ps.childRekeyHoldUntil = time.Now().Add(time.Hour)
	dpd := winDueDPD()
	if got := dpoFirstRequest(t, r, dpd, winSoftExpired(), nil); got != wire.ExchangeInformational {
		t.Errorf("the first request exchange = %d, want INFORMATIONAL (the DPD probe)", got)
	}
	if !dpd.awaitingReply() {
		t.Error("the probe that went out is not awaited")
	}
}

// VALIDATES: a peer that answers nothing is found dead while a rekey holds the window
// and no probe can go out: the rekey's own retransmit budget ends the SA.
// PREVENTS: the probe's wait behind a rekey turning into a tunnel that never dies.
// The method lets the loop send the rekey, spends its budget by hand, and runs the loop
// again with the probe still due.
func TestUnansweredRekeyFindsTheDeadPeerWithoutAProbe(t *testing.T) {
	r := newRefusedRig(t)
	dpd := winDueDPD()
	if got := dpoFirstRequest(t, r, dpd, winSoftExpired(), nil); got != wire.ExchangeCreateChildSA {
		t.Fatalf("the first request exchange = %d, want CREATE_CHILD_SA (the due rekey)", got)
	}
	if r.ps.pendingRekey == nil {
		t.Fatal("the due rekey is not outstanding")
	}
	r.ps.pendingRekey.retransmits = maxRetransmissions
	r.ps.pendingRekey.sentAt = time.Now().Add(-rekeyRetransmitTimeout)
	r.ps.setChildSA(r.old)

	done := dpoStart(r, dpd, winSoftExpired(), nil)
	select {
	case err := <-done:
		if !errors.Is(err, errTimeout) {
			t.Fatalf("the silent peer ended the loop with %v, want a liveness timeout", err)
		}
	case <-time.After(dpoLoopWait):
		close(r.ps.stopCh)
		<-done //nolint:errcheck // Join after forced shutdown; the failure below already reports this case.
		t.Fatal("the silent peer never ended the owner loop")
	}
	if dpd.awaitingReply() {
		t.Error("a probe went out beside the unanswered rekey")
	}
	if r.ps.getChildSA() != nil {
		t.Error("the Child SA outlived the dead peer")
	}
	rtxExpectSilence(t, r.peerTr, r.myTr, r.sa.remoteUDPAddr(), "the tick that ended the SA")
}
