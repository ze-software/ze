// Design: docs/architecture/ike/ipsec-14-responder.md -- what an answer takes from the accepted proposal
// RFC: standards/rfc/short/rfc7296.md -- the accepted suite (Sections 1.2, 2.7, 3.3.1 and 3.3.6)
// Related: rfc7296_none_answer_test.go -- the NONE transforms of an ESP answer
// Related: rfc4303_peer_spi_test.go -- the peer's SPI when the offer holds one proposal
// Related: accepted_proposal_refusal_test.go -- the proposals and answers ze refuses, and what follows

package engine

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/ike/crypto"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/component/ike/transport"
	"github.com/ze-software/ze/internal/component/ike/wire"
	"github.com/ze-software/ze/internal/core/slogutil"
)

const (
	apRefusedSPI  = 0x0a0a0a0a // the SPI of the proposal ze does not accept
	apAcceptedSPI = 0x0b0b0b0b // the SPI of the proposal ze accepts
)

// apReseal decrypts raw at receiver, edits its SA payload, and encrypts it again with
// sender's keys, so the receiver's whole handler parses the edited message.
func apReseal(t *testing.T, sender, receiver *SA, raw []byte, edit func(*wire.PayloadSA)) []byte {
	t.Helper()
	hdr := parseMsg(t, raw).Header
	inner := mbDecrypt(t, receiver, raw)
	edit(rkyFindSA(t, inner))
	out, err := buildEncryptedMessageEx(sender, inner, hdr.MessageID, hdr.ExchangeType, hdr.Flags)
	if err != nil {
		t.Fatalf("buildEncryptedMessageEx: %v", err)
	}
	return out
}

// apESPProposal is one ESP proposal of testESPGroup's suite under the given cipher, number
// and SPI, plus one Transform Type 4 for each group.
func apESPProposal(enc ipsec.EncryptionAlgo, number uint8, spi uint32, groups ...uint16) wire.Proposal {
	group := testESPGroup()
	group.Proposals[0].Encryption = enc
	p := buildWireESPProposals(group, spi, dhGroupNone)[0]
	p.Number = number
	for _, id := range groups {
		p.Transforms = append(p.Transforms, wire.Transform{Type: wire.TransformTypeDH, ID: id})
	}
	return p
}

// apSecondAcceptable is an offer whose first proposal names a cipher ze does not hold and
// whose second is testESPGroup's suite. The two carry different SPIs.
func apSecondAcceptable() []wire.Proposal {
	return []wire.Proposal{
		apESPProposal(ipsec.EncryptionAES128, 1, apRefusedSPI),
		apESPProposal(ipsec.EncryptionAES256, 2, apAcceptedSPI),
	}
}

func apTransformIDs(p wire.Proposal, transformType uint8) []uint16 {
	var ids []uint16
	for _, tr := range p.Transforms {
		if tr.Type == transformType {
			ids = append(ids, tr.ID)
		}
	}
	return ids
}

// VALIDATES: a peer that offers an AEAD cipher for the IKE SA with no INTEG transform is
// answered with none, and one that names INTEG NONE is answered with NONE once, in the
// IKE_SA_INIT response and in the response to an IKE SA rekey.
// PREVENTS: an answer naming a Transform Type the peer never offered.
func TestIKEAnswerNamesIntegrityOnlyWhenOffered(t *testing.T) {
	log := slogutil.DiscardLogger()
	group := propmandAEADGroup()
	addNone := func(sa *wire.PayloadSA) {
		for i := range sa.Proposals {
			sa.Proposals[i].Transforms = append(sa.Proposals[i].Transforms,
				wire.Transform{Type: wire.TransformTypeINTG, ID: uint16(crypto.AUTH_NONE)})
		}
	}
	for _, tc := range []struct {
		name string
		none bool
		want []uint16
	}{
		{name: "omitted"},
		{name: "none", none: true, want: []uint16{uint16(crypto.AUTH_NONE)}},
	} {
		check := func(t *testing.T, answer *wire.PayloadSA) {
			t.Helper()
			if len(answer.Proposals) != 1 {
				t.Fatalf("the answer carries %d proposals, want 1", len(answer.Proposals))
			}
			if got := apTransformIDs(answer.Proposals[0], wire.TransformTypeINTG); !slices.Equal(got, tc.want) {
				t.Errorf("the answer carries INTEG transforms %v, want %v", got, tc.want)
			}
		}
		t.Run("sa-init/"+tc.name, func(t *testing.T) {
			iniPeer, respPeer := responderTestPeers(ipsec.AuthPreSharedSecret, "aead-integ")
			ini, err := newInitiatorSA("ze", iniPeer, group, testESPGroup())
			if err != nil {
				t.Fatalf("newInitiatorSA: %v", err)
			}
			msg := parseMsg(t, buildSAInitRequest(ini, group))
			if tc.none {
				addNone(rkyFindSA(t, msg.Payloads))
			}
			raw := make([]byte, msg.Len())
			raw = raw[:msg.WriteTo(raw, 0)]
			resp, err := newResponderSA("ze", respPeer, group, testESPGroup(), ini.InitiatorSPI)
			if err != nil {
				t.Fatalf("newResponderSA: %v", err)
			}
			handleSAInitRequest(resp, parseMsg(t, raw), raw, nil, nil, log)
			if resp.State != StateSAInitReceived {
				t.Fatalf("the responder state is %v, want the IKE_SA_INIT answered", resp.State)
			}
			check(t, rkyFindSA(t, parseMsg(t, resp.LastSentMsg).Payloads))
		})
		t.Run("ike-rekey/"+tc.name, func(t *testing.T) {
			ini, resp, _ := establishPSKGroup(t, group)
			raw, pending, err := initiateIKERekey(ini, group)
			if err != nil {
				t.Fatalf("initiateIKERekey: %v", err)
			}
			defer pending.clear()
			inner := mbDecrypt(t, resp, raw)
			if tc.none {
				addNone(rkyFindSA(t, inner))
			}
			answer, newSA, err := respondIKERekey(resp, inner, 2, log)
			if err != nil {
				t.Fatalf("respondIKERekey: %v", err)
			}
			if newSA == nil {
				t.Fatal("respondIKERekey built no new IKE SA")
			}
			check(t, rkyFindSA(t, mbDecrypt(t, ini, answer)))
		})
	}
}

// VALIDATES: an SAi2 proposal that names only a real Diffie-Hellman group is not selected.
// A later clean proposal is, and with none left the peer gets NO_PROPOSAL_CHOSEN and the
// IKE SA is established with no Child SA. NONE, and NONE beside a group, still work.
// PREVENTS: a Child SA built from a proposal whose group no IKE_AUTH answer can name.
func TestIKEAuthPassesOverAProposalWithOnlyARealGroup(t *testing.T) {
	log := slogutil.DiscardLogger()
	real14 := uint16(testDHGroup(t))
	aes := ipsec.EncryptionAES256
	for _, tc := range []struct {
		name    string
		offer   []wire.Proposal
		number  uint8 // the Proposal Num of the answer; zero expects the refusal
		answers []uint16
	}{
		{name: "group-only", offer: []wire.Proposal{apESPProposal(aes, 1, apRefusedSPI, real14)}},
		{name: "group-only-then-clean", number: 2, offer: []wire.Proposal{
			apESPProposal(aes, 1, apRefusedSPI, real14), apESPProposal(aes, 2, apAcceptedSPI),
		}},
		{name: "omitted", number: 1, offer: []wire.Proposal{apESPProposal(aes, 1, apAcceptedSPI)}},
		{
			name: "none", number: 1, answers: []uint16{wire.DHGroupNone},
			offer: []wire.Proposal{apESPProposal(aes, 1, apAcceptedSPI, wire.DHGroupNone)},
		},
		{
			name: "group-beside-none", number: 1, answers: []uint16{wire.DHGroupNone},
			offer: []wire.Proposal{apESPProposal(aes, 1, apAcceptedSPI, real14, wire.DHGroupNone)},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ini, resp, ps := peerSPIPreAuth(t)
			raw := apReseal(t, ini, resp, ini.LastSentMsg, func(sa *wire.PayloadSA) { sa.Proposals = tc.offer })
			ps.handleAuthRequest(resp, parseMsg(t, raw), raw, nil, nil, log)
			if resp.State != StateEstablished {
				t.Fatalf("the IKE SA is %v, want established", resp.State)
			}
			child := ps.getChildSA()
			if tc.number == 0 {
				if child != nil {
					t.Error("a Child SA was built from a proposal with only a real group")
				}
				types := errNotifyIn(t, ini, resp.LastSentMsg)
				if !slices.Contains(types, wire.NotifyNoProposalChosen) {
					t.Errorf("the answer carries notifies %v, want NO_PROPOSAL_CHOSEN", types)
				}
				return
			}
			if child == nil {
				t.Fatal("the responder built no Child SA")
			}
			if child.OutboundSPI != apAcceptedSPI {
				t.Errorf("ESP is sent on SPI %#x, want %#x", child.OutboundSPI, uint32(apAcceptedSPI))
			}
			answer := soleESPAnswer(t, mbDecrypt(t, ini, resp.LastSentMsg))
			if answer.Number != tc.number {
				t.Errorf("the answer names proposal %d, want %d", answer.Number, tc.number)
			}
			if got := apTransformIDs(answer, wire.TransformTypeDH); !slices.Equal(got, tc.answers) {
				t.Errorf("the answer names groups %v, want %v", got, tc.answers)
			}
		})
	}
}

// VALIDATES: when ze accepts the second of two proposals it sends ESP on that proposal's
// SPI, on IKE_AUTH, IKE_AUTH with EAP, a new Child SA and a Child SA rekey.
// PREVENTS: ESP sent on the first proposal's SPI, which the peer drops.
func TestResponderSendsOnTheAcceptedProposalSPI(t *testing.T) {
	log := slogutil.DiscardLogger()
	setOffer := func(sa *wire.PayloadSA) { sa.Proposals = apSecondAcceptable() }
	check := func(t *testing.T, child *ChildSA) {
		t.Helper()
		if child == nil {
			t.Fatal("the responder built no Child SA")
		}
		if child.OutboundSPI != apAcceptedSPI {
			t.Errorf("ESP is sent on SPI %#x, want the accepted proposal's %#x",
				child.OutboundSPI, uint32(apAcceptedSPI))
		}
	}

	t.Run("ike-auth", func(t *testing.T) {
		ini, resp, ps := peerSPIPreAuth(t)
		raw := apReseal(t, ini, resp, ini.LastSentMsg, setOffer)
		ps.handleAuthRequest(resp, parseMsg(t, raw), raw, nil, nil, log)
		check(t, ps.getChildSA())
	})
	t.Run("ike-auth-eap", func(t *testing.T) {
		check(t, apEAPChild(t, setOffer))
	})
	t.Run("new-child", func(t *testing.T) {
		link := errLink(t)
		ps := link.ps
		ps.peerName = "accepted-spi"
		ps.espGroup = testESPGroup()
		ps.setChildSA(nil)
		inner := peerNewChildRequest(t, ps.espGroup, apRefusedSPI, testNonce(61), nil, false, "0.0.0.0/0", "0.0.0.0/0")
		setOffer(rkyFindSA(t, inner))
		msg := &wire.Message{Header: wire.Header{MessageID: link.resp.ExpectedMsgID}}
		ps.handleCreateChildSAOwned(link.resp, msg, inner, false, link.myTr, nil, log)
		check(t, ps.getChildSA())
	})
	t.Run("child-rekey", func(t *testing.T) {
		x := peerSPIRekey(t)
		setOffer(rkyFindSA(t, x.request))
		_, child, err := respondChildRekey(x.resp, x.request, x.respOld, x.msgID, &mockDP{}, log)
		if err != nil {
			t.Fatalf("respondChildRekey: %v", err)
		}
		check(t, child)
	})
}

// apEAPChild runs an EAP-MSCHAPv2 IKE_AUTH whose first request carries the SAi2 edit
// leaves, and returns the Child SA the responder installs in the final one.
func apEAPChild(t *testing.T, edit func(*wire.PayloadSA)) *ChildSA {
	t.Helper()
	_, _, ps := apEAPExchange(t, edit)
	return ps.getChildSA()
}

// apEAPExchange is apEAPChild with both ends of the IKE SA returned. The responder's
// LastSentMsg is its final IKE_AUTH response, which the initiator has not handled yet.
func apEAPExchange(t *testing.T, edit func(*wire.PayloadSA)) (ini, resp *SA, ps *PeerSession) {
	t.Helper()
	log := slogutil.DiscardLogger()
	ikeGroup, espGroup := testIKEGroup(), testESPGroup()
	eapTLSResponderPKI(t, "spi-eap-ca", "spi-eap-cert")
	iniPeer, respPeer := responderTestPeers(ipsec.AuthEAPMSCHAPv2, "s3cr3t-pass")
	for _, peer := range []*ipsec.SiteToSitePeer{&iniPeer, &respPeer} {
		peer.Auth.Certificate = "spi-eap-cert"
		peer.Auth.CACertificate = "spi-eap-ca"
	}
	table := NewSATable()
	ini, err := newInitiatorSA("ze", iniPeer, ikeGroup, espGroup)
	if err != nil {
		t.Fatalf("newInitiatorSA: %v", err)
	}
	table.Insert(ini)
	saInit := buildSAInitRequest(ini, ikeGroup)
	ini.InitiatorSAInitMsg = saInit
	ini.State = StateSAInitSent
	resp, err = newResponderSA("ze", respPeer, ikeGroup, espGroup, ini.InitiatorSPI)
	if err != nil {
		t.Fatalf("newResponderSA: %v", err)
	}
	ps = &PeerSession{peerName: "ze", peerCfg: respPeer, ikeGroup: ikeGroup, espGroup: espGroup}
	ps.setSA(resp)
	setActivePeers(map[string]*PeerSession{"ze": ps})
	t.Cleanup(func() { setActivePeers(nil) })
	handleSAInitRequest(resp, parseMsg(t, saInit), saInit, nil, nil, log)
	handleSAInitResponse(ini, parseMsg(t, resp.LastSentMsg), resp.LastSentMsg, table, nil, nil, log)

	request := apReseal(t, ini, resp, ini.LastSentMsg, edit)
	for range 12 {
		handleInbound(resp, transport.Packet{Data: request}, table, nil, log)
		if resp.State == StateEstablished {
			return ini, resp, ps
		}
		handleInbound(ini, transport.Packet{Data: resp.LastSentMsg}, table, nil, log)
		if ini.State == StateDead {
			t.Fatal("the initiator ended the EAP exchange")
		}
		request = ini.LastSentMsg
	}
	t.Fatalf("the EAP exchange did not establish (responder %v)", resp.State)
	return nil, nil, nil
}

// apPrependForeignIKE puts a proposal ze does not accept, with an SPI of its own, before
// the one an IKE SA rekey offer carries, which becomes proposal 2.
func apPrependForeignIKE(offer *wire.PayloadSA) {
	foreign := testIKEGroup()
	foreign.Proposals[0].Encryption = ipsec.EncryptionAES128
	foreign.Proposals[0].DHGroup = 19
	first := buildWireIKEProposals(foreign)[0]
	first.SPISize = 8
	first.SPI = []byte{9, 9, 9, 9, 9, 9, 9, 9}
	second := offer.Proposals[0]
	second.Number = 2
	offer.Proposals = []wire.Proposal{first, second}
}

// VALIDATES: an IKE SA rekey takes the new peer SPI from the proposal ze accepts, so the
// two ends derive one key hierarchy when that proposal is the second.
// PREVENTS: a rekeyed IKE SA whose ends hold different keys.
func TestIKERekeyUsesTheAcceptedProposalSPI(t *testing.T) {
	log := slogutil.DiscardLogger()
	ini, resp, _ := establishPSK(t)
	raw, pending, err := initiateIKERekey(ini, testIKEGroup())
	if err != nil {
		t.Fatalf("initiateIKERekey: %v", err)
	}
	inner := mbDecrypt(t, resp, raw)
	apPrependForeignIKE(rkyFindSA(t, inner))

	answer, respNew, err := respondIKERekey(resp, inner, 2, log)
	if err != nil {
		t.Fatalf("respondIKERekey: %v", err)
	}
	if respNew == nil {
		t.Fatal("respondIKERekey built no new IKE SA")
	}
	if respNew.InitiatorSPI != pending.newInitiatorSPI {
		t.Errorf("the new IKE SA names peer SPI %x, want the accepted proposal's %x",
			respNew.InitiatorSPI, pending.newInitiatorSPI)
	}
	iniNew, err := applyIKERekeyResponse(ini, pending, mbDecrypt(t, ini, answer), log)
	if err != nil {
		t.Fatalf("applyIKERekeyResponse: %v", err)
	}
	if !slices.Equal(iniNew.SKKeys.SK_ei, respNew.SKKeys.SK_ei) {
		t.Error("the two ends of the rekeyed IKE SA derived different keys")
	}
}

// VALIDATES: an answer that carries two proposals, and an answer that names a
// Diffie-Hellman group ze did not offer, are refused on all three exchanges ze starts: no
// Child SA is built. The same answer unedited is accepted, and NONE is accepted where ze
// offered no group.
// PREVENTS: ESP sent on the SPI of a proposal ze did not check, and a Child SA keyed with
// no exchange against a peer that selected a group.
func TestInitiatorRefusesAnInconsistentESPAnswer(t *testing.T) {
	log := slogutil.DiscardLogger()
	group := uint16(testDHGroup(t))
	addGroup := func(id uint16) func(*wire.PayloadSA) {
		return func(sa *wire.PayloadSA) {
			sa.Proposals[0].Transforms = append(sa.Proposals[0].Transforms,
				wire.Transform{Type: wire.TransformTypeDH, ID: id})
		}
	}
	for _, tc := range []struct {
		name   string
		edit   func(*wire.PayloadSA)
		refuse error // nil accepts the answer
		// notify is what the peer is told when the answer is refused in IKE_AUTH.
		notify uint16
	}{
		{name: "unedited", edit: func(*wire.PayloadSA) {}},
		{name: "group-none", edit: addGroup(wire.DHGroupNone)},
		{name: "uninvited-group", edit: addGroup(group), refuse: errAnswerDHGroup, notify: wire.NotifyNoProposalChosen},
		{name: "two-proposals", refuse: errAnswerProposalCount, notify: wire.NotifyInvalidSyntax, edit: func(sa *wire.PayloadSA) {
			sa.Proposals = append(sa.Proposals, apESPProposal(ipsec.EncryptionAES256, 2, apRefusedSPI))
		}},
	} {
		t.Run("ike-auth/"+tc.name, func(t *testing.T) {
			ini, resp, ps := peerSPIPreAuth(t)
			peerTr, myTr := apLinkBeforeAuth(t, ini, resp, ps)
			ps.handleAuthRequest(resp, parseMsg(t, ini.LastSentMsg), ini.LastSentMsg, nil, nil, log)
			raw := apReseal(t, resp, ini, resp.LastSentMsg, tc.edit)
			handleAuthResponse(ini, parseMsg(t, raw), raw, nil, myTr, log)
			if tc.refuse == nil {
				if ini.State != StateEstablished {
					t.Errorf("the initiator state is %v, want established", ini.State)
				}
				return
			}
			if ini.State != StateDead {
				t.Errorf("the initiator state is %v, want dead", ini.State)
			}
			teardown := rtxRecv(t, peerTr)
			if teardown == nil {
				t.Fatal("the refused answer sent the peer nothing")
			}
			if types := errNotifyIn(t, resp, teardown); !slices.Equal(types, []uint16{tc.notify}) {
				t.Errorf("the teardown carries notifies %v, want exactly %d", types, tc.notify)
			}
		})
		t.Run("child-rekey/"+tc.name, func(t *testing.T) {
			x := peerSPIRekey(t)
			raw, _, err := respondChildRekey(x.resp, x.request, x.respOld, x.msgID, &mockDP{}, log)
			if err != nil {
				t.Fatalf("respondChildRekey: %v", err)
			}
			inner := mbDecrypt(t, x.ini, raw)
			tc.edit(rkyFindSA(t, inner))
			dp := &mockDP{}
			child, err := applyChildRekeyResponse(x.ini, x.pending, inner, dp, log)
			if !errors.Is(err, tc.refuse) {
				t.Fatalf("applyChildRekeyResponse error = %v, want %v", err, tc.refuse)
			}
			if tc.refuse == nil {
				if child == nil {
					t.Error("a consistent answer built no Child SA")
				}
				return
			}
			if len(dp.sas) != 0 {
				t.Errorf("the refused answer installed %d ESP states", len(dp.sas))
			}
		})
		t.Run("new-child/"+tc.name, func(t *testing.T) {
			r := createRig(t, ipsec.PFSDisable)
			r.ps.serviceChildCreate(r.sa, r.myTr, time.Now(), log)
			if r.ps.pendingRekey == nil {
				t.Fatal("the creation left no outstanding exchange")
			}
			inSPI := r.ps.pendingRekey.newInboundSPI
			var peerChild *ChildSA
			answer := r.peerAnswersCreate(t, &peerChild)
			_, out := r.relayCreate(t, func(req []wire.PayloadEntry, msgID uint32) []byte {
				return apReseal(t, r.peer, r.sa, answer(req, msgID), tc.edit)
			})
			if tc.refuse == nil {
				if out.createdChild == nil {
					t.Error("a consistent answer built no Child SA")
				}
				return
			}
			if out.createdChild != nil {
				t.Error("a refused answer built a Child SA")
			}
			expectDeleteOf(t, r, inSPI)
		})
	}
}

// VALIDATES: a pfs rekey answer that names the offered group and a second one beside it is
// refused, although its KE payload is in the offered group.
// PREVENTS: an answer that made no single selection being keyed as if it had.
func TestInitiatorRefusesASecondGroupInAPFSAnswer(t *testing.T) {
	log := slogutil.DiscardLogger()
	for _, second := range []bool{false, true} {
		ini, _, child, pending, _ := pfsRekeyRequest(t, ipsec.PFSEnable)
		answer := negESPRekeyAccepted(t, ini, child, pfsESPGroup(ipsec.PFSEnable), 1)
		if second {
			p := &rkyFindSA(t, answer).Proposals[0]
			p.Transforms = append(p.Transforms, wire.Transform{
				Type: wire.TransformTypeDH, ID: uint16(crypto.DH_ECP_384),
			})
		}
		_, err := applyChildRekeyResponse(ini, pending, answer, &mockDP{}, log)
		if !second && err != nil {
			t.Fatalf("an answer in the offered group was refused: %v", err)
		}
		if second && !errors.Is(err, errAnswerDHGroup) {
			t.Errorf("an answer naming two groups returned %v, want errAnswerDHGroup", err)
		}
	}
}

// VALIDATES: an IKE SA rekey answer that carries two proposals is refused, and the same
// answer with one is accepted.
// PREVENTS: the new IKE SA keyed with the SPI of a proposal the responder did not select.
func TestInitiatorRefusesTwoProposalsInAnIKERekeyAnswer(t *testing.T) {
	log := slogutil.DiscardLogger()
	for _, twice := range []bool{false, true} {
		ini, resp, _ := establishPSK(t)
		raw, pending, err := initiateIKERekey(ini, testIKEGroup())
		if err != nil {
			t.Fatalf("initiateIKERekey: %v", err)
		}
		answer, _, err := respondIKERekey(resp, mbDecrypt(t, resp, raw), 2, log)
		if err != nil {
			t.Fatalf("respondIKERekey: %v", err)
		}
		inner := mbDecrypt(t, ini, answer)
		if twice {
			sa := rkyFindSA(t, inner)
			sa.Proposals = append(sa.Proposals, sa.Proposals[0])
		}
		_, err = applyIKERekeyResponse(ini, pending, inner, log)
		if !twice && err != nil {
			t.Fatalf("a one-proposal answer was refused: %v", err)
		}
		if twice && !errors.Is(err, errAnswerProposalCount) {
			t.Errorf("a two-proposal answer returned %v, want errAnswerProposalCount", err)
		}
	}
}

// VALIDATES: an IKE SA rekey whose one matching proposal has no SPI, SPI 0 or protocol ESP
// is refused with NO_PROPOSAL_CHOSEN, although the other proposal of the offer names an IKE
// SPI. So is one in which either proposal is numbered zero, a good match beside it included.
// With no usable SPI in any proposal it is malformed.
// PREVENTS: a new IKE SA keyed with the SPI of a proposal ze did not accept or with SPI 0,
// and INVALID_SYNTAX, which ends the IKE SA, sent for a proposal ze only had to pass over.
func TestIKERekeyRefusesAnOfferWithNoUsableProposal(t *testing.T) {
	log := slogutil.DiscardLogger()
	dropSPI := func(p *wire.Proposal) {
		p.SPISize = 0
		p.SPI = nil
	}
	zeroSPI := func(p *wire.Proposal) { p.SPI = make([]byte, 8) }
	for _, tc := range []struct {
		name   string
		all    bool                 // edit both proposals, not only the matching one
		other  bool                 // edit the proposal that does not match, in place of the matching one
		edit   func(*wire.Proposal) // the matching proposal is the second
		notify uint16
	}{
		{name: "matching-proposal-has-no-spi", notify: wire.NotifyNoProposalChosen, edit: dropSPI},
		{name: "matching-proposal-has-spi-zero", notify: wire.NotifyNoProposalChosen, edit: zeroSPI},
		{name: "matching-proposal-is-number-zero", notify: wire.NotifyNoProposalChosen, edit: func(p *wire.Proposal) {
			p.Number = 0
		}},
		{name: "other-proposal-is-number-zero", other: true, notify: wire.NotifyNoProposalChosen, edit: func(p *wire.Proposal) {
			p.Number = 0
		}},
		{name: "match-is-for-esp", notify: wire.NotifyNoProposalChosen, edit: func(p *wire.Proposal) {
			p.ProtocolID = wire.ProtocolESP
		}},
		{name: "no-proposal-has-an-spi", all: true, notify: wire.NotifyInvalidSyntax, edit: dropSPI},
		{name: "every-spi-is-zero", all: true, notify: wire.NotifyInvalidSyntax, edit: zeroSPI},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ini, resp, _ := establishPSK(t)
			raw, pending, err := initiateIKERekey(ini, testIKEGroup())
			if err != nil {
				t.Fatalf("initiateIKERekey: %v", err)
			}
			defer pending.clear()
			inner := mbDecrypt(t, resp, raw)
			offer := rkyFindSA(t, inner)
			apPrependForeignIKE(offer)
			if !tc.other {
				tc.edit(&offer.Proposals[1])
			}
			if tc.all || tc.other {
				tc.edit(&offer.Proposals[0])
			}

			answer, newSA, err := respondIKERekey(resp, inner, 2, log)
			if err == nil {
				t.Fatal("respondIKERekey accepted the offer")
			}
			if got := notifyForRefusal(err); got != tc.notify {
				t.Errorf("the refusal %v maps to notify %d, want %d", err, got, tc.notify)
			}
			if newSA != nil {
				t.Error("the refused offer built a new IKE SA")
			}
			if answer != nil {
				t.Error("the refused offer drew an answer beside the error")
			}
		})
	}
}
