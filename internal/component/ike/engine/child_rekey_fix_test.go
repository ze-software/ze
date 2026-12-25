// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- a rekey this node refuses
// RFC: standards/rfc/short/rfc7296.md -- closing the refused pair (Section 1.4.1)
// Related: inbound.go -- handleCreateChildSAOwned logs the lines and arms the hold
// Related: create_child.go -- childRekeyRefusedFix and ikeRekeyRefusedFix pick the fix
// Related: create_child_fix_test.go -- the same contract for a Child SA creation
// Related: rekey_hold_end_test.go -- what ends the hold

package engine

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/component/ike/wire"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// startRekeyWithPeer starts one Child SA rekey and returns the responder relayCreate needs:
// the peer's real respondChildRekey, with the SA payload of its answer passed to edit.
func (r *refusedRig) startRekeyWithPeer(t *testing.T, edit func(*wire.PayloadSA)) func([]wire.PayloadEntry, uint32) []byte {
	t.Helper()
	log := slogutil.DiscardLogger()
	peerDP := &rkyDP{}
	peerOld, err := createFirstChildSA(r.peer, testESPGroup(), "10.0.0.2", "10.0.0.1", 1, peerDP, log)
	if err != nil {
		t.Fatalf("createFirstChildSA for the peer: %v", err)
	}
	r.ps.startChildRekey(r.sa, r.myTr, log)
	if r.ps.pendingRekey == nil {
		t.Fatal("the rekey left no outstanding exchange")
	}
	return func(req []wire.PayloadEntry, msgID uint32) []byte {
		answer, _, err := respondChildRekey(r.peer, req, peerOld, msgID, peerDP, log)
		if err != nil {
			t.Fatalf("the peer refused the rekey: %v", err)
		}
		return apReseal(t, r.peer, r.sa, answer, edit)
	}
}

// VALIDATES: a Child SA rekey the peer accepts and this node has no UDP encapsulation port
// for deletes the new pair, holds the next rekey for the refusal wait and keeps the Child SA
// and the IKE SA. Nothing goes out during the hold, and the rekey goes out when it is over.
// PREVENTS: a rekey and a Delete every second until the hard lifetime, for a cause that no
// tick removes, and a log line saying no traffic is protected while the old Child SA is.
func TestChildRekeyWithoutAnEncapPortHoldsTheRetry(t *testing.T) {
	quiet := slogutil.DiscardLogger()
	r := newRefusedRig(t)
	r.old.UDPEncap = true
	r.sa.peerEndpoint = nil
	before := time.Now()
	respond := r.startRekeyWithPeer(t, func(*wire.PayloadSA) {})
	newSPI := r.ps.pendingRekey.newInboundSPI
	log, logged := cfxLogger()
	r.createLog = log

	_, out := r.relayCreate(t, respond)
	if out.newChild != nil {
		t.Fatal("a rekey with no encapsulation port installed a replacement Child SA")
	}
	if r.ps.getChildSA() != r.old {
		t.Error("the refused rekey replaced the Child SA in use")
	}
	if r.sa.State != StateEstablished {
		t.Errorf("the IKE SA is %v, want established", r.sa.State)
	}
	cfxExpectLine(t, logged, "child-sa: rekey response refused, no UDP encapsulation port", childRekeyFixEncapPort)
	expectRefusalHold(t, r.ps.childRekeyRefusedUntil, before, time.Now(), "a rekey with no encapsulation port")
	if !deleteListsSPI(t, r.peer, r.peerTr, newSPI) {
		t.Errorf("no ESP Delete listing ze's inbound SPI %#x reached the peer", newSPI)
	}

	// The Delete took the window. It is freed here, so only the hold can keep the next
	// rekey back.
	r.sa.releaseRequestWindow()
	r.ps.startChildRekey(r.sa, r.myTr, quiet)
	rtxExpectSilence(t, r.peerTr, r.myTr, r.sa.remoteUDPAddr(), "a Child SA rekey inside the refusal hold")

	r.ps.childRekeyRefusedUntil = time.Now().Add(-time.Second)
	r.ps.startChildRekey(r.sa, r.myTr, quiet)
	if rtxRecv(t, r.peerTr) == nil {
		t.Fatal("the rekey never went out after the hold")
	}
	if r.ps.pendingRekey == nil {
		t.Fatal("the rekey after the hold left no outstanding exchange")
	}
	r.ps.pendingRekey.clear()
}

// VALIDATES: the log line of a refused Child SA rekey answer names the end that failed. An
// answer ze cannot accept gets the peer's fix. A good answer this node could not install or
// key gets a fix for this node, which is the operator error's own fix where there is one.
// Each cause arms the refusal hold.
// PREVENTS: an operator sent to change the peer for a refusal his own dataplane made.
func TestChildRekeyRefusedAnswerNamesTheEndThatFailed(t *testing.T) {
	unedited := func(*wire.PayloadSA) {}
	for _, tc := range []struct {
		name   string
		edit   func(*wire.PayloadSA)
		breakZ func(*refusedRig) // Runs after the request left, so only ze's answer handling fails.
		fix    string
	}{
		// The control: a fault of the peer takes the default fix.
		{name: "peer-answers-spi-zero",
			edit:   func(sa *wire.PayloadSA) { sa.Proposals[0].SPI = make([]byte, 4) },
			breakZ: func(*refusedRig) {},
			fix:    childRekeyFixAnswer},
		{name: "own-group-does-not-resolve", edit: unedited,
			breakZ: func(r *refusedRig) { r.old.ESPGroup = unresolvableESPGroup() },
			fix:    childRekeyFixProposal},
		{name: "dataplane-refuses", edit: unedited,
			breakZ: func(r *refusedRig) { r.dp.installErr = errors.New("test: install refused") },
			fix:    childRekeyFixInstall},
		{name: "dataplane-refuses-with-its-own-fix", edit: unedited,
			breakZ: func(r *refusedRig) { r.dp.installErr = cirTUNRefusal() },
			fix:    childRekeyInstallRefused + cirTUNFix},
		{name: "key-derivation-fails", edit: unedited,
			breakZ: func(r *refusedRig) { r.sa.Proposal.PRF.ID = 0 },
			fix:    childRekeyFixKeying},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRefusedRig(t)
			before := time.Now()
			respond := r.startRekeyWithPeer(t, tc.edit)
			tc.breakZ(r)
			log, logged := cfxLogger()
			r.createLog = log
			_, out := r.relayCreate(t, respond)
			if out.newChild != nil {
				t.Fatal("the refused rekey returned a replacement Child SA")
			}
			if r.ps.getChildSA() != r.old {
				t.Error("the refused rekey replaced the Child SA in use")
			}
			cfxExpectLine(t, logged, "child-sa: rekey response refused, deleting the new pair", tc.fix)
			expectRefusalHold(t, r.ps.childRekeyRefusedUntil, before, time.Now(), tc.name)
		})
	}
}

// VALIDATES: an answer of several traffic-selector pairs to a transport-mode rekey gets the
// fix that names both ends, holds the next rekey and keeps the Child SA.
// PREVENTS: an operator told the peer's answer is defective, when it is a legal one that a
// transport-mode SA of ze cannot hold.
func TestChildRekeySeveralTransportPairsNamesFix(t *testing.T) {
	r := newRefusedRig(t)
	before := time.Now()
	respond := r.startRekeyWithPeer(t, func(*wire.PayloadSA) {})
	// The Child SA changes mode after the request left, so the peer's real answer needs only
	// the notify and the selectors of a transport-mode one.
	r.old.Mode = modeTransport
	log, logged := cfxLogger()
	r.createLog = log
	_, out := r.relayCreate(t, func(req []wire.PayloadEntry, msgID uint32) []byte {
		inner := replaceTS(mbDecrypt(t, r.sa, respond(req, msgID)),
			&wire.PayloadTS{TSPayloadType: wire.PayloadTypeTSi, TrafficSelectors: []wire.TrafficSelector{
				wireSel(t, "10.0.0.1/32", 80, 80, 6),
				wireSel(t, "10.0.0.1/32", 443, 443, 6),
			}},
			&wire.PayloadTS{TSPayloadType: wire.PayloadTypeTSr, TrafficSelectors: []wire.TrafficSelector{
				wireSel(t, "10.0.0.2/32", 0, 65535, 6),
			}})
		inner = append([]wire.PayloadEntry{{Payload: transportModeNotify()}}, inner...)
		return r.peerScripted(t, inner)(req, msgID)
	})
	if out.newChild != nil {
		t.Fatal("the refused rekey returned a replacement Child SA")
	}
	if r.ps.getChildSA() != r.old {
		t.Error("the refused rekey replaced the Child SA in use")
	}
	cfxExpectLine(t, logged, "child-sa: rekey response refused, deleting the new pair", childRekeyFixTransportPairs)
	expectRefusalHold(t, r.ps.childRekeyRefusedUntil, before, time.Now(), "several transport-mode pairs")
}

// VALIDATES: a creation answer this node cannot compare with its own esp-group gets the fix
// for that esp-group.
// PREVENTS: an operator told the peer's answer is defective when his own esp-group is.
func TestChildCreateOwnGroupUnresolvedNamesFix(t *testing.T) {
	r := createRig(t, ipsec.PFSDisable)
	r.ps.serviceChildCreate(r.sa, r.myTr, time.Now(), slogutil.DiscardLogger())
	if r.ps.pendingRekey == nil {
		t.Fatal("a due creation sent no creation request")
	}
	r.ps.pendingRekey.offered = unresolvableESPGroup()
	var peerChild *ChildSA
	log, logged := cfxLogger()
	r.createLog = log
	r.relayCreate(t, r.peerAnswersCreate(t, &peerChild))
	if r.ps.getChildSA() != nil {
		t.Fatal("a refused creation holds a Child SA")
	}
	cfxExpectLine(t, logged, "child-sa: creation response refused", childResponseFixProposal)
}

// VALIDATES: the log line of a refused IKE SA rekey answer names the end that failed. An
// answer ze cannot accept gets the peer's fix. A good answer this node cannot compare with
// its own ike-group, or cannot derive keys from, gets a fix for this node. Each cause arms
// the refusal hold and builds no new IKE SA.
// PREVENTS: an operator sent to change the peer for a failure of his own node.
func TestIKERekeyRefusedAnswerNamesTheEndThatFailed(t *testing.T) {
	quiet := slogutil.DiscardLogger()
	unedited := func(*wire.PayloadSA) {}
	for _, tc := range []struct {
		name   string
		edit   func(*wire.PayloadSA)
		breakZ func(*refusedRig) // Runs after the request left, so only ze's answer handling fails.
		fix    string
	}{
		{name: "peer-answers-spi-zero",
			edit:   func(sa *wire.PayloadSA) { sa.Proposals[0].SPI = make([]byte, 8) },
			breakZ: func(*refusedRig) {},
			fix:    ikeRekeyFixAnswer},
		{name: "own-group-does-not-resolve", edit: unedited,
			breakZ: func(r *refusedRig) { r.sa.IKEGroup = unresolvableIKEGroup() },
			fix:    ikeRekeyFixProposal},
		{name: "key-derivation-fails", edit: unedited,
			breakZ: func(r *refusedRig) { r.sa.Proposal.PRF.ID = 0 },
			fix:    ikeRekeyFixKeying},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRefusedRig(t)
			before := time.Now()
			r.ps.startIKERekey(r.sa, r.sa.IKEGroup, r.myTr, quiet)
			if r.ps.pendingRekey == nil {
				t.Fatal("the rekey left no outstanding exchange")
			}
			tc.breakZ(r)
			log, logged := cfxLogger()
			r.createLog = log
			_, out := r.relayCreate(t, func(req []wire.PayloadEntry, msgID uint32) []byte {
				answer, _, err := respondIKERekey(r.peer, req, msgID, quiet)
				if err != nil {
					t.Fatalf("the peer refused the rekey: %v", err)
				}
				return apReseal(t, r.peer, r.sa, answer, tc.edit)
			})
			if out.newSA != nil {
				t.Fatal("the refused answer built a new IKE SA")
			}
			cfxExpectLine(t, logged, "ike: IKE rekey response failed", tc.fix)
			expectRefusalHold(t, r.ps.ikeRekeyRefusedUntil, before, time.Now(), tc.name)
		})
	}
}

// VALIDATES: childRekeyRefusedFix maps an overlap with another peer's tunnel to the
// overlap's fix, and a policy ze could not remove to the removal's fix. Both causes also wrap
// errChildInstall, so the order of the checks decides. It proves the mapping alone: no
// install runs here.
// PREVENTS: an operator told to change an algorithm when two peers' prefixes overlap.
func TestChildRekeyRefusedFixTellsAnOverlapFromAnInstall(t *testing.T) {
	for _, tc := range []struct {
		name  string
		cause error
		fix   string
	}{
		{name: "stranded", cause: errInnerSelectorStranded, fix: childRekeyFixStranded},
		{name: "conflict", cause: errInnerSelectorConflict, fix: childRekeyFixInnerSelector},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := childRekeyRefusedFix(fmt.Errorf("%w: %w", errChildInstall, tc.cause)); got != tc.fix {
				t.Errorf("the fix is %q, want %q", got, tc.fix)
			}
		})
	}
}
