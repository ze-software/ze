// Design: docs/architecture/ike/ipsec-14-responder.md -- which proposals a responder passes over
// RFC: standards/rfc/short/rfc7296.md -- the accepted suite (Sections 2.7, 3.1, 3.3.1 and 3.3.6)
// Related: accepted_proposal_test.go -- the offers and answers ze accepts, and the shared helpers

package engine

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/ike/crypto"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/component/ike/transport"
	"github.com/ze-software/ze/internal/component/ike/wire"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// apLinkBeforeAuth gives a pair peerSPIPreAuth returned a UDP link, so a test can read what
// the initiator sends. Both ends move to 127.0.0.1 and the IKE_AUTH request is built again,
// so its traffic selectors name the addresses each end now checks them against.
func apLinkBeforeAuth(t *testing.T, ini, resp *SA, ps *PeerSession) (peerTr, myTr *transport.UDPTransport) {
	t.Helper()
	peerTr, myTr = rtxPeerLink(t)
	for _, cfg := range []*ipsec.SiteToSitePeer{&ini.PeerCfg, &resp.PeerCfg, &ps.peerCfg} {
		cfg.LocalAddress, cfg.RemoteAddress = "127.0.0.1", "127.0.0.1"
	}
	request, err := buildAuthRequest(ini)
	if err != nil {
		t.Fatalf("buildAuthRequest: %v", err)
	}
	ini.LastSentMsg = request
	return peerTr, myTr
}

// VALIDATES: a proposal ze would accept but for its ESP SPI of 0 is passed over on
// IKE_AUTH, IKE_AUTH with EAP, a new Child SA and a Child SA rekey. A later proposal with a
// usable SPI is accepted, and with none left the peer gets NO_PROPOSAL_CHOSEN and no Child SA
// is built. An offer that holds a proposal numbered zero is refused the same way on all four,
// although its other proposal is good. The IKE SA stays established on the three exchanges
// whose handler runs here; the rekey row calls respondChildRekey, which decides no state.
// PREVENTS: ESP sent on SPI 0, the SPI of a refused proposal used in its place,
// INVALID_SYNTAX, which ends the IKE SA, sent for one bad proposal of several, and one
// exchange accepting an offer another refuses for its numbering.
func TestResponderPassesOverAProposalWithoutAUsableSPI(t *testing.T) {
	log := slogutil.DiscardLogger()
	aes := ipsec.EncryptionAES256

	// Each exchange answers one request carrying offer. It returns the Child SA the
	// responder built, the error notifies the peer reads, and the responder's IKE SA, nil
	// where no handler that could change its state ran.
	exchanges := []struct {
		name string
		// records is set where the selection writes the accepted number on the IKE SA. With
		// SPI 0 those exchanges build no Child SA for a later reason too, so only that
		// number shows that the proposal was never selected.
		records bool
		run     func(t *testing.T, setOffer func(*wire.PayloadSA)) (*ChildSA, []uint16, *SA)
	}{
		{name: "ike-auth", records: true, run: func(t *testing.T, setOffer func(*wire.PayloadSA)) (*ChildSA, []uint16, *SA) {
			t.Helper()
			ini, resp, ps := peerSPIPreAuth(t)
			raw := apReseal(t, ini, resp, ini.LastSentMsg, setOffer)
			ps.handleAuthRequest(resp, parseMsg(t, raw), raw, nil, nil, log)
			return ps.getChildSA(), errNotifyIn(t, ini, resp.LastSentMsg), resp
		}},
		{name: "ike-auth-eap", records: true, run: func(t *testing.T, setOffer func(*wire.PayloadSA)) (*ChildSA, []uint16, *SA) {
			t.Helper()
			ini, resp, ps := apEAPExchange(t, setOffer)
			return ps.getChildSA(), errNotifyIn(t, ini, resp.LastSentMsg), resp
		}},
		{name: "new-child", run: func(t *testing.T, setOffer func(*wire.PayloadSA)) (*ChildSA, []uint16, *SA) {
			t.Helper()
			link := errLink(t)
			ps := link.ps
			ps.peerName = "unusable-spi"
			ps.espGroup = testESPGroup()
			ps.setChildSA(nil)
			inner := peerNewChildRequest(t, ps.espGroup, apRefusedSPI, testNonce(63), nil, false, "0.0.0.0/0", "0.0.0.0/0")
			setOffer(rkyFindSA(t, inner))
			msg := &wire.Message{Header: wire.Header{MessageID: link.resp.ExpectedMsgID}}
			ps.handleCreateChildSAOwned(link.resp, msg, inner, false, link.myTr, nil, log)
			raw := rtxRecv(t, link.peerTr)
			if raw == nil {
				t.Fatal("the new Child SA request drew no answer")
			}
			return ps.getChildSA(), errNotifyIn(t, link.ini, raw), link.resp
		}},
		{name: "child-rekey", run: func(t *testing.T, setOffer func(*wire.PayloadSA)) (*ChildSA, []uint16, *SA) {
			t.Helper()
			x := peerSPIRekey(t)
			setOffer(rkyFindSA(t, x.request))
			dp := &mockDP{}
			_, child, err := respondChildRekey(x.resp, x.request, x.respOld, x.msgID, dp, log)
			if err == nil {
				return child, nil, nil
			}
			if len(dp.sas) != 0 {
				t.Errorf("the refused rekey installed %d ESP states", len(dp.sas))
			}
			return child, []uint16{notifyForRefusal(err)}, nil
		}},
	}
	offers := []struct {
		name   string
		offer  []wire.Proposal
		accept bool
	}{
		// The first proposal names a cipher ze does not hold and carries a good SPI, so the
		// offer as a whole is not malformed.
		{name: "none-left", offer: []wire.Proposal{
			apESPProposal(ipsec.EncryptionAES128, 1, apRefusedSPI), apESPProposal(aes, 2, 0),
		}},
		{name: "next-one-is-good", accept: true, offer: []wire.Proposal{
			apESPProposal(aes, 1, 0), apESPProposal(aes, 2, apAcceptedSPI),
		}},
		// RFC 7296 Section 3.3.1: no proposal of an offer is numbered zero.
		{name: "number-zero-before-a-good-one", offer: []wire.Proposal{
			apESPProposal(ipsec.EncryptionAES128, 0, apRefusedSPI), apESPProposal(aes, 2, apAcceptedSPI),
		}},
		{name: "number-zero-after-a-good-one", offer: []wire.Proposal{
			apESPProposal(aes, 1, apAcceptedSPI), apESPProposal(ipsec.EncryptionAES128, 0, apRefusedSPI),
		}},
	}
	for _, ex := range exchanges {
		for _, tc := range offers {
			t.Run(ex.name+"/"+tc.name, func(t *testing.T) {
				child, notifies, resp := ex.run(t, func(sa *wire.PayloadSA) { sa.Proposals = tc.offer })
				if resp != nil && resp.State != StateEstablished {
					t.Errorf("the IKE SA is %v, want established", resp.State)
				}
				refused := slices.Contains(notifies, wire.NotifyNoProposalChosen)
				if !tc.accept {
					if ex.records && resp.ChildProposalNum != 0 {
						t.Errorf("proposal %d was selected, want none", resp.ChildProposalNum)
					}
					if child != nil {
						t.Errorf("a Child SA was built, sending on SPI %#x", child.OutboundSPI)
					}
					if !refused {
						t.Errorf("the answer carries notifies %v, want NO_PROPOSAL_CHOSEN", notifies)
					}
					return
				}
				if refused {
					t.Error("the offer was refused, although its second proposal is good")
				}
				if child == nil {
					t.Fatal("the responder built no Child SA")
				}
				if child.OutboundSPI != apAcceptedSPI {
					t.Errorf("ESP is sent on SPI %#x, want %#x", child.OutboundSPI, uint32(apAcceptedSPI))
				}
			})
		}
	}
}

// VALIDATES: an IKE SA rekey passes over a matching proposal whose SPI is 0 and accepts the
// next one, answering its number and keying the new IKE SA with its SPI.
// PREVENTS: a rekey refused for a proposal ze only had to pass over.
func TestIKERekeyPassesOverAProposalWithSPIZero(t *testing.T) {
	log := slogutil.DiscardLogger()
	ini, resp, _ := establishPSK(t)
	raw, pending, err := initiateIKERekey(ini, testIKEGroup())
	if err != nil {
		t.Fatalf("initiateIKERekey: %v", err)
	}
	defer pending.clear()
	inner := mbDecrypt(t, resp, raw)
	offer := rkyFindSA(t, inner)
	bad, good := offer.Proposals[0], offer.Proposals[0]
	bad.SPI = make([]byte, 8)
	good.Number = 2
	offer.Proposals = []wire.Proposal{bad, good}

	answer, newSA, err := respondIKERekey(resp, inner, 2, log)
	if err != nil {
		t.Fatalf("respondIKERekey: %v", err)
	}
	if newSA == nil {
		t.Fatal("respondIKERekey built no new IKE SA")
	}
	if newSA.InitiatorSPI != pending.newInitiatorSPI {
		t.Errorf("the new IKE SA names peer SPI %x, want %x", newSA.InitiatorSPI, pending.newInitiatorSPI)
	}
	got := rkyFindSA(t, mbDecrypt(t, ini, answer))
	if len(got.Proposals) != 1 {
		t.Fatalf("the answer carries %d proposals, want 1", len(got.Proposals))
	}
	if got.Proposals[0].Number != 2 {
		t.Errorf("the answer names proposal %d, want 2", got.Proposals[0].Number)
	}
}

// apRepeatTransform names the first transform of one type twice.
func apRepeatTransform(p *wire.Proposal, transformType uint8) {
	at := slices.IndexFunc(p.Transforms, func(tr wire.Transform) bool { return tr.Type == transformType })
	p.Transforms = append(slices.Clone(p.Transforms), p.Transforms[at])
}

// VALIDATES: an IKE SA rekey answer that carries no error notify and that ze refuses holds
// the next rekey for the refusal wait, keeps the IKE SA, and lets the rekey out again when
// the wait is over. The Child SA rekey is not held.
// PREVENTS: a rekey every second until the hard lifetime against a peer that always answers
// wrongly, and a new IKE SA under responder SPI 0.
func TestIKERekeyRefusedAnswerHoldsTheRetry(t *testing.T) {
	log := slogutil.DiscardLogger()
	for _, tc := range []struct {
		name string
		edit func(*wire.PayloadSA)
	}{
		{name: "two-proposals", edit: func(sa *wire.PayloadSA) {
			second := sa.Proposals[0]
			second.Number++
			sa.Proposals = append(sa.Proposals, second)
		}},
		{name: "spi-zero", edit: func(sa *wire.PayloadSA) { sa.Proposals[0].SPI = make([]byte, 8) }},
		{name: "repeated-cipher", edit: func(sa *wire.PayloadSA) {
			apRepeatTransform(&sa.Proposals[0], wire.TransformTypeENCR)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRefusedRig(t)
			before := time.Now()
			r.ps.startIKERekey(r.sa, r.sa.IKEGroup, r.myTr, log)
			_, out := r.relayToPeer(t, func(req []wire.PayloadEntry, msgID uint32) []byte {
				answer, _, err := respondIKERekey(r.peer, req, msgID, log)
				if err != nil {
					t.Fatalf("the peer refused the rekey: %v", err)
				}
				return apReseal(t, r.peer, r.sa, answer, tc.edit)
			})
			if out.newSA != nil {
				t.Fatal("the refused answer built a new IKE SA")
			}
			if r.sa.State != StateEstablished {
				t.Errorf("the IKE SA is %v, want established", r.sa.State)
			}
			expectRefusalHold(t, r.ps.ikeRekeyRefusedUntil, before, time.Now(), "a refused IKE SA rekey answer")
			if !r.ps.childRekeyRefusedUntil.IsZero() {
				t.Error("the refused IKE SA rekey answer held the Child SA rekey")
			}

			r.ps.startIKERekey(r.sa, r.sa.IKEGroup, r.myTr, log)
			rtxExpectSilence(t, r.peerTr, r.myTr, r.sa.remoteUDPAddr(), "an IKE SA rekey inside the refusal hold")

			r.ps.ikeRekeyRefusedUntil = time.Now().Add(-time.Second)
			r.ps.startIKERekey(r.sa, r.sa.IKEGroup, r.myTr, log)
			if rtxRecv(t, r.peerTr) == nil {
				t.Fatal("the rekey never went out after the hold")
			}
			r.ps.pendingRekey.clear()
		})
	}
}

// VALIDATES: a Child SA rekey answer that carries no error notify and that ze refuses
// deletes the new pair, holds the next rekey for the refusal wait and keeps the Child SA and
// the IKE SA. Nothing goes out during the hold, and the rekey goes out when it is over. The
// IKE SA rekey is not held, and neither is the path probe.
// PREVENTS: a rekey and a Delete every second until the hard lifetime against a peer that
// always answers wrongly.
func TestChildRekeyRefusedAnswerHoldsTheRetry(t *testing.T) {
	log := slogutil.DiscardLogger()
	for _, tc := range []struct {
		name string
		edit func(*wire.PayloadSA)
	}{
		{name: "two-proposals", edit: func(sa *wire.PayloadSA) {
			second := sa.Proposals[0]
			second.Number++
			sa.Proposals = append(sa.Proposals, second)
		}},
		{name: "spi-zero", edit: func(sa *wire.PayloadSA) { sa.Proposals[0].SPI = make([]byte, 4) }},
		{name: "repeated-cipher", edit: func(sa *wire.PayloadSA) {
			apRepeatTransform(&sa.Proposals[0], wire.TransformTypeENCR)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRefusedRig(t)
			peerDP := &rkyDP{}
			peerOld, err := createFirstChildSA(r.peer, testESPGroup(), "10.0.0.2", "10.0.0.1", 1, peerDP, log)
			if err != nil {
				t.Fatalf("createFirstChildSA for the peer: %v", err)
			}
			before := time.Now()
			r.ps.startChildRekey(r.sa, r.myTr, log)
			if r.ps.pendingRekey == nil {
				t.Fatal("the rekey left no outstanding exchange")
			}
			newSPI := r.ps.pendingRekey.newInboundSPI

			// relayCreate frees the request window before the handler runs, as the owner
			// loop does, so the Delete can leave.
			_, out := r.relayCreate(t, func(req []wire.PayloadEntry, msgID uint32) []byte {
				answer, _, err := respondChildRekey(r.peer, req, peerOld, msgID, peerDP, log)
				if err != nil {
					t.Fatalf("the peer refused the rekey: %v", err)
				}
				return apReseal(t, r.peer, r.sa, answer, tc.edit)
			})
			if out.newChild != nil {
				t.Fatal("the refused answer installed a replacement Child SA")
			}
			if out.reestablish {
				t.Error("the refused answer asked for re-establishment")
			}
			if r.ps.getChildSA() != r.old {
				t.Error("the refused answer replaced the Child SA in use")
			}
			if r.sa.State != StateEstablished {
				t.Errorf("the IKE SA is %v, want established", r.sa.State)
			}
			expectRefusalHold(t, r.ps.childRekeyRefusedUntil, before, time.Now(), "a refused Child SA rekey answer")
			if !r.ps.ikeRekeyRefusedUntil.IsZero() {
				t.Error("the refused Child SA rekey answer held the IKE SA rekey")
			}
			if r.ps.rekeyHoldInForce(time.Now()) {
				t.Error("the refused answer armed the TEMPORARY_FAILURE hold the path probe reads")
			}
			if !deleteListsSPI(t, r.peer, r.peerTr, newSPI) {
				t.Errorf("no ESP Delete listing ze's inbound SPI %#x reached the peer", newSPI)
			}

			// The Delete took the window. It is freed here, so only the hold can keep the
			// next rekey back.
			r.sa.releaseRequestWindow()
			r.ps.startChildRekey(r.sa, r.myTr, log)
			rtxExpectSilence(t, r.peerTr, r.myTr, r.sa.remoteUDPAddr(), "a Child SA rekey inside the refusal hold")

			r.ps.childRekeyRefusedUntil = time.Now().Add(-time.Second)
			r.ps.startChildRekey(r.sa, r.myTr, log)
			if rtxRecv(t, r.peerTr) == nil {
				t.Fatal("the rekey never went out after the hold")
			}
			if r.ps.pendingRekey == nil {
				t.Fatal("the rekey after the hold left no outstanding exchange")
			}
			r.ps.pendingRekey.clear()
		})
	}
}

// VALIDATES: an IKE_SA_INIT response that names two proposals ends the handshake, and the
// same response with one continues to IKE_AUTH. The refusal is logged as a rejected offer
// whose error names the proposal count.
// PREVENTS: an IKE SA keyed from the first proposal that matches, when the responder may
// have meant the other, and an operator not told why the handshake ended.
func TestInitiatorRefusesTwoProposalsInTheSAInitAnswer(t *testing.T) {
	for _, twice := range []bool{false, true} {
		log, logged := cfxLogger()
		ini, table, raw := negSAInitPair(t)
		msg := parseMsg(t, raw)
		want := StateAuthSent
		if twice {
			want = StateDead
			sa := rkyFindSA(t, msg.Payloads)
			second := sa.Proposals[0]
			second.Number++
			sa.Proposals = append(sa.Proposals, second)
		}
		buf := make([]byte, 4096)
		n, err := msg.CheckedWriteTo(buf, 0)
		if err != nil {
			t.Fatalf("write the IKE_SA_INIT response: %v", err)
		}
		handleSAInitResponse(ini, parseMsg(t, buf[:n]), buf[:n], table, nil, nil, log)
		if ini.State != want {
			t.Errorf("two proposals = %v: the initiator state is %v, want %v", twice, ini.State, want)
		}
		rejected := strings.Contains(logged.String(), "ike: IKE_SA_INIT accepted offer rejected")
		if rejected != twice {
			t.Errorf("two proposals = %v: the rejected offer was logged = %v", twice, rejected)
		}
		if twice && !strings.Contains(logged.String(), errAnswerProposalCount.Error()+": it carries 2") {
			t.Errorf("the log does not name the proposal count:\n%s", logged.String())
		}
	}
}

// VALIDATES: an answer that names one transform of a type twice is refused, for each type of
// an IKE SA and for the cipher and integrity algorithm of a Child SA. The same answer with
// one of each is accepted.
// PREVENTS: an SA keyed from an answer that made no single selection.
func TestInitiatorRefusesARepeatedTransformInAnAnswer(t *testing.T) {
	answers := []struct {
		name  string
		build func() wire.Proposal
		types []uint8
	}{
		{name: "ike", build: func() wire.Proposal { return buildWireIKEProposals(testIKEGroup())[0] }, types: []uint8{
			wire.TransformTypeENCR, wire.TransformTypePRF, wire.TransformTypeINTG, wire.TransformTypeDH,
		}},
		{name: "esp", build: func() wire.Proposal {
			return apESPProposal(ipsec.EncryptionAES256, 1, apAcceptedSPI)
		}, types: []uint8{wire.TransformTypeENCR, wire.TransformTypeINTG}},
	}
	for _, tc := range answers {
		t.Run(tc.name, func(t *testing.T) {
			clean := &wire.PayloadSA{Proposals: []wire.Proposal{tc.build()}}
			if _, err := verifyAcceptedOffer(clean, testIKEGroup(), testESPGroup()); err != nil {
				t.Fatalf("an answer with one transform of each type was refused: %v", err)
			}
			for _, transformType := range tc.types {
				p := tc.build()
				apRepeatTransform(&p, transformType)
				_, err := verifyAcceptedOffer(&wire.PayloadSA{Proposals: []wire.Proposal{p}}, testIKEGroup(), testESPGroup())
				if !errors.Is(err, errAcceptedOfferRepeated) {
					t.Errorf("transform type %d twice returned %v, want errAcceptedOfferRepeated", transformType, err)
				}
			}
		})
	}
}

// VALIDATES: an IKE_SA_INIT offer whose matching suite sits in a proposal for another
// protocol is refused, and the same suite in a later proposal for IKE is accepted.
// PREVENTS: an IKE SA built from a proposal that did not ask for one.
func TestIKEOfferPassesOverAnotherProtocol(t *testing.T) {
	foreign := buildWireIKEProposals(testIKEGroup())[0]
	foreign.ProtocolID = 200 // no protocol RFC 7296 assigns
	local := buildIKEProposals(testIKEGroup())
	if _, err := crypto.NegotiateIKE(wireProposalsToIKE([]wire.Proposal{foreign}), local); !errors.Is(err, crypto.ErrNoProposalChosen) {
		t.Errorf("a proposal for protocol 200 returned %v, want ErrNoProposalChosen", err)
	}
	ike := buildWireIKEProposals(testIKEGroup())[0]
	ike.Number = 2
	chosen, err := crypto.NegotiateIKE(wireProposalsToIKE([]wire.Proposal{foreign, ike}), local)
	if err != nil {
		t.Fatalf("the proposal for IKE was refused: %v", err)
	}
	if chosen.Number != 2 {
		t.Errorf("proposal %d was accepted, want the one for IKE, 2", chosen.Number)
	}
}

// VALIDATES: a Child SA rekey with PFS releases its Diffie-Hellman private value when it
// completes, when the peer answers NO_ADDITIONAL_SAS, and when it loses a simultaneous rekey.
// PREVENTS: a private value left in memory after the exchange it served has ended.
func TestChildRekeyReleasesItsDiffieHellmanValue(t *testing.T) {
	log := slogutil.DiscardLogger()
	// start sends one PFS rekey and returns the exchange it left outstanding.
	start := func(t *testing.T, r *refusedRig) *pendingRekey {
		t.Helper()
		r.old.ESPGroup.PFS = ipsec.PFSEnable
		r.ps.startChildRekey(r.sa, r.myTr, log)
		p := r.ps.pendingRekey
		if p == nil {
			t.Fatal("the rekey left no outstanding exchange")
		}
		if p.dh == nil {
			t.Fatal("precondition: a PFS rekey holds no Diffie-Hellman value")
		}
		return p
	}
	check := func(t *testing.T, r *refusedRig, p *pendingRekey) {
		t.Helper()
		if r.ps.pendingRekey != nil {
			t.Error("the rekey is still outstanding")
		}
		if p.dh != nil {
			t.Error("the ended rekey still holds its Diffie-Hellman value")
		}
	}

	t.Run("completed", func(t *testing.T) {
		r := newRefusedRig(t)
		peerESP := testESPGroup()
		peerESP.PFS = ipsec.PFSEnable
		peerDP := &rkyDP{}
		peerOld, err := createFirstChildSA(r.peer, peerESP, "10.0.0.2", "10.0.0.1", 1, peerDP, log)
		if err != nil {
			t.Fatalf("createFirstChildSA for the peer: %v", err)
		}
		p := start(t, r)
		_, out := r.relayToPeer(t, func(req []wire.PayloadEntry, msgID uint32) []byte {
			answer, _, err := respondChildRekey(r.peer, req, peerOld, msgID, peerDP, log)
			if err != nil {
				t.Fatalf("the peer refused the rekey: %v", err)
			}
			return answer
		})
		if out.newChild == nil {
			t.Fatal("the rekey did not complete")
		}
		check(t, r, p)
	})
	t.Run("no-additional-sas", func(t *testing.T) {
		r := newRefusedRig(t)
		p := start(t, r)
		msg := &wire.Message{Header: wire.Header{MessageID: p.messageID}}
		out := r.ps.handleCreateChildSAOwned(r.sa, msg, refusedNotify(wire.NotifyNoAdditionalSAs, nil), true, r.myTr, r.dp, log)
		if !out.reestablish {
			t.Error("NO_ADDITIONAL_SAS did not re-establish")
		}
		check(t, r, p)
	})
	t.Run("lost-collision", func(t *testing.T) {
		r := newRefusedRig(t)
		p := start(t, r)
		p.localNonce = bytes.Repeat([]byte{0x10}, nonceLen)
		inner := []wire.PayloadEntry{
			{Payload: &wire.PayloadNotify{
				ProtocolID: wire.ProtocolESP, SPISize: 4,
				NotifyMsgType: wire.NotifyRekeySA, SPI: []byte{0, 0, 0, 1},
			}},
			{Payload: &wire.PayloadNonce{NonceData: bytes.Repeat([]byte{0xf0}, nonceLen)}},
		}
		msg := &wire.Message{Header: wire.Header{MessageID: r.sa.ExpectedMsgID}}
		r.ps.handleCreateChildSAOwned(r.sa, msg, inner, false, r.myTr, r.dp, log)
		check(t, r, p)
	})
}
