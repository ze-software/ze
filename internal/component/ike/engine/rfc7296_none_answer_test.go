// Design: docs/architecture/ike/ipsec-14-responder.md -- a Transform Type offered as NONE is answered as NONE
// RFC: standards/rfc/short/rfc7296.md -- the accepted suite (Section 2.7)
// Related: rfc5282_responder_esp_test.go -- the AEAD offer that names no integrity transform

package engine

import (
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/ike/crypto"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/component/ike/wire"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// noneTransform is one transform of an answer, by type and value.
type noneTransform struct {
	typ uint8
	id  uint16
}

func noneTransformsOf(p wire.Proposal) []noneTransform {
	out := make([]noneTransform, 0, len(p.Transforms))
	for _, tr := range p.Transforms {
		out = append(out, noneTransform{typ: tr.Type, id: tr.ID})
	}
	return out
}

// soleESPAnswer returns the one proposal of an answer's SA payload.
func soleESPAnswer(t *testing.T, inner []wire.PayloadEntry) wire.Proposal {
	t.Helper()
	for _, pe := range inner {
		if p, ok := pe.Payload.(*wire.PayloadSA); ok {
			if len(p.Proposals) != 1 {
				t.Fatalf("the answer carries %d proposals, want 1", len(p.Proposals))
			}
			return p.Proposals[0]
		}
	}
	t.Fatal("the answer carries no SA payload")
	return wire.Proposal{}
}

// noneAuthAnswer answers offer as the IKE_AUTH responder does and returns the SAr2
// proposal read back from its octets. The second selection call is the one the final EAP
// IKE_AUTH makes: that message carries no SAi2, so the first call's record must survive.
func noneAuthAnswer(t *testing.T, group ipsec.ESPGroup, offer *wire.PayloadSA) wire.Proposal {
	t.Helper()
	sa := esnResponderSA(t)
	sa.ESPGroup = group
	if err := selectResponderESP(sa, offer); err != nil {
		t.Fatalf("selectResponderESP: %v", err)
	}
	if err := selectResponderESP(sa, nil); err != nil {
		t.Fatalf("selectResponderESP without SAi2: %v", err)
	}
	_, answer, _, _, err := buildChildSAResponsePayloads(sa)
	if err != nil {
		t.Fatalf("buildChildSAResponsePayloads: %v", err)
	}
	buf := make([]byte, answer.Len())
	n := answer.WriteTo(buf, 0)
	var read wire.PayloadSA
	if err := read.ReadFrom(buf[:n]); err != nil {
		t.Fatalf("read SAr2 back: %v", err)
	}
	return soleESPAnswer(t, []wire.PayloadEntry{{Payload: &read}})
}

// noneCreateAnswer answers offer as the responder of a new Child SA and returns the
// proposal the peer decrypts. A non-nil dh sends KEi in its group.
func noneCreateAnswer(t *testing.T, group ipsec.ESPGroup, offer *wire.PayloadSA, dh *crypto.DHExchange) wire.Proposal {
	t.Helper()
	ini, resp, _ := establishPSK(t)
	inner := peerNewChildRequest(t, group, 0x0a0b0c0d, testNonce(5), dh, false, "0.0.0.0/0", "0.0.0.0/0")
	inner[0].Payload = offer
	raw, child, err := respondNewChild(resp, inner, group, resp.ExpectedMsgID, nil, slogutil.DiscardLogger())
	if err != nil {
		t.Fatalf("respondNewChild: %v", err)
	}
	if child == nil {
		t.Fatal("respondNewChild installed no Child SA")
	}
	answer, err := decryptAndParse(ini, parseMsg(t, raw), raw)
	if err != nil {
		t.Fatalf("the peer could not decrypt the answer: %v", err)
	}
	return soleESPAnswer(t, answer)
}

// noneRekeyAnswer answers offer as the responder of a Child SA rekey and returns the
// proposal the peer decrypts.
func noneRekeyAnswer(t *testing.T, group ipsec.ESPGroup, offer *wire.PayloadSA) wire.Proposal {
	t.Helper()
	sa := testSAWithGCMKeys(t)
	sa.ESPGroup = group
	dp := &mockDP{}
	log := slogutil.DiscardLogger()
	old, err := createFirstChildSA(sa, group, "10.0.0.1", "10.0.0.2", 1, dp, log)
	if err != nil {
		t.Fatalf("createFirstChildSA: %v", err)
	}
	raw, child, err := respondChildRekey(sa, []wire.PayloadEntry{
		{Payload: offer},
		{Payload: &wire.PayloadNonce{NonceData: testNonce(3)}},
		{Payload: tsPayload(t, wire.PayloadTypeTSi, "10.0.0.2/32")},
		{Payload: tsPayload(t, wire.PayloadTypeTSr, "10.0.0.1/32")},
	}, old, 5, dp, log)
	if err != nil {
		t.Fatalf("respondChildRekey: %v", err)
	}
	if child == nil {
		t.Fatal("respondChildRekey installed no replacement Child SA")
	}
	reader := *sa
	reader.IsInitiator = !sa.IsInitiator
	answer, err := decryptAndParse(&reader, parseMsg(t, raw), raw)
	if err != nil {
		t.Fatalf("decrypt the rekey answer: %v", err)
	}
	return soleESPAnswer(t, answer)
}

// VALIDATES: the ESP answer of all three responder exchanges carries exactly one
// transform of each type the peer's proposal included, NONE for a type offered as NONE,
// and no transform of a type the proposal left out. The final EAP IKE_AUTH, which carries
// no offer of its own, answers from the same record.
// PREVENTS: an accepted AEAD offer with INTEG NONE answered one transform short, which a
// strict initiator refuses as inconsistent with what it proposed; the same for a
// Diffie-Hellman group offered as NONE; and the opposite fault, NONE sent to a peer that
// never named the type.
// RFC requirement: RFC7296-2.7-1 positive -- an accepted ESP proposal that offers INTEG
// NONE, Diffie-Hellman group NONE, or both, is answered with exactly one transform of
// each offered type, on IKE_AUTH, on a new Child SA and on a Child SA rekey.
// RFC requirement: RFC7296-2.7-1 negative -- an accepted ESP proposal that omits INTEG and
// Diffie-Hellman is answered with neither type on the same three exchanges.
func TestRFC7296AnswerCarriesEachTypeOfferedAsNone(t *testing.T) {
	cbcEnc, _, cbcInteg := espOurs(t)
	gcm := noneTransform{typ: wire.TransformTypeENCR, id: uint16(crypto.ENCR_AES_GCM_16)}
	cbc := noneTransform{typ: wire.TransformTypeENCR, id: cbcEnc}
	sha := noneTransform{typ: wire.TransformTypeINTG, id: cbcInteg}
	integNone := noneTransform{typ: wire.TransformTypeINTG}
	dhNone := noneTransform{typ: wire.TransformTypeDH}
	esn := noneTransform{typ: wire.TransformTypeESN}

	offerINTEG := wire.Transform{Type: wire.TransformTypeINTG}
	offerDH := wire.Transform{Type: wire.TransformTypeDH}
	cbcOffer := func(extra ...wire.Transform) *wire.PayloadSA {
		offer := esnSAPayload(t, 3, espESNNotExtended)
		offer.Proposals[0].Transforms = append(offer.Proposals[0].Transforms, extra...)
		return offer
	}

	// The zero PFSMode enables Perfect Forward Secrecy, and these offers name no
	// Diffie-Hellman group: a new Child SA and a rekey would rightly refuse them.
	aead := aeadESPGroup()
	aead.PFS = ipsec.PFSDisable

	cases := []struct {
		name  string
		group ipsec.ESPGroup
		offer *wire.PayloadSA
		want  []noneTransform
	}{
		{name: "aead-omits-both", group: aead, offer: aeadSAi2(), want: []noneTransform{gcm, esn}},
		{name: "aead-integ-none", group: aead, offer: aeadSAi2(offerINTEG), want: []noneTransform{gcm, integNone, esn}},
		{name: "aead-dh-none", group: aead, offer: aeadSAi2(offerDH), want: []noneTransform{gcm, dhNone, esn}},
		{name: "aead-both-none", group: aead, offer: aeadSAi2(offerDH, offerINTEG), want: []noneTransform{gcm, integNone, dhNone, esn}},
		{name: "cbc-omits-dh", group: testESPGroup(), offer: cbcOffer(), want: []noneTransform{cbc, sha, esn}},
		{name: "cbc-dh-none", group: testESPGroup(), offer: cbcOffer(offerDH), want: []noneTransform{cbc, sha, dhNone, esn}},
		// NONE beside the configured algorithm is an alternative ze does not select.
		{name: "cbc-integ-or-none", group: testESPGroup(), offer: cbcOffer(offerINTEG), want: []noneTransform{cbc, sha, esn}},
	}
	exchanges := []struct {
		name   string
		answer func(*testing.T, ipsec.ESPGroup, *wire.PayloadSA) wire.Proposal
	}{
		{name: "ike-auth", answer: noneAuthAnswer},
		{name: "create-child", answer: func(t *testing.T, group ipsec.ESPGroup, offer *wire.PayloadSA) wire.Proposal {
			t.Helper()
			return noneCreateAnswer(t, group, offer, nil)
		}},
		{name: "child-rekey", answer: noneRekeyAnswer},
	}
	for _, tc := range cases {
		for _, ex := range exchanges {
			t.Run(tc.name+"/"+ex.name, func(t *testing.T) {
				got := ex.answer(t, tc.group, tc.offer)
				if got.Number != tc.offer.Proposals[0].Number {
					t.Errorf("the answer names proposal %d, want the peer's %d", got.Number, tc.offer.Proposals[0].Number)
				}
				if have := noneTransformsOf(got); !slices.Equal(have, tc.want) {
					t.Errorf("the answer carries transforms %v, want %v (type, value)", have, tc.want)
				}
			})
		}
	}
}

// VALIDATES: an exchange that runs a Diffie-Hellman group answers that group alone when
// the peer offered NONE beside it.
// PREVENTS: an answer with two transforms of Type 4, which selects two values where RFC
// 7296 Section 2.7 allows one.
func TestRFC7296AnswerNamesTheGroupAloneBesideNone(t *testing.T) {
	dh, err := crypto.NewDHExchange(testDHGroup(t))
	if err != nil {
		t.Fatalf("NewDHExchange: %v", err)
	}
	defer dh.Clear()
	group := aeadESPGroup()
	group.PFS = ipsec.PFSEnable
	offer := aeadSAi2(
		wire.Transform{Type: wire.TransformTypeDH, ID: uint16(dh.GroupID)},
		wire.Transform{Type: wire.TransformTypeDH},
	)
	want := []noneTransform{
		{typ: wire.TransformTypeENCR, id: uint16(crypto.ENCR_AES_GCM_16)},
		{typ: wire.TransformTypeDH, id: uint16(dh.GroupID)},
		{typ: wire.TransformTypeESN},
	}
	if have := noneTransformsOf(noneCreateAnswer(t, group, offer, dh)); !slices.Equal(have, want) {
		t.Errorf("the answer carries transforms %v, want %v (type, value)", have, want)
	}
}

// testDHGroup is the group the test IKE SA negotiates, which a Child SA with PFS runs.
func testDHGroup(t *testing.T) crypto.DHGroupID {
	t.Helper()
	return buildIKEProposals(testIKEGroup())[0].DHGroup.ID
}

// VALIDATES: a peer that offers a real integrity algorithm beside NONE for an AEAD cipher
// is answered with NONE, once, and the Child SA runs no separate integrity algorithm.
// PREVENTS: the real algorithm selected for an AEAD Child SA, or both answered.
func TestAEADOfferWithIntegrityBesideNoneSelectsNone(t *testing.T) {
	offer := aeadSAi2(
		wire.Transform{Type: wire.TransformTypeINTG, ID: uint16(crypto.AUTH_HMAC_SHA2_256_128)},
		wire.Transform{Type: wire.TransformTypeINTG},
	)
	want := []noneTransform{
		{typ: wire.TransformTypeENCR, id: uint16(crypto.ENCR_AES_GCM_16)},
		{typ: wire.TransformTypeINTG},
		{typ: wire.TransformTypeESN},
	}
	if have := noneTransformsOf(noneAuthAnswer(t, aeadESPGroup(), offer)); !slices.Equal(have, want) {
		t.Errorf("SAr2 carries transforms %v, want %v (type, value)", have, want)
	}
}

// VALIDATES: the IKE SA answer to an AEAD offer with INTEG NONE carries INTEG NONE once.
// PREVENTS: the IKE SA answer losing the type the Child SA answer used to lose.
func TestIKEAnswerCarriesOfferedIntegrityNone(t *testing.T) {
	group := propmandAEADGroup()
	offered := slices.Concat(buildWireIKEProposals(group)[0].Transforms, []wire.Transform{{Type: wire.TransformTypeINTG}})
	chosen, err := propmandNegotiate(offered, group)
	if err != nil {
		t.Fatalf("an AEAD IKE proposal with INTEG NONE was refused: %v", err)
	}
	answer := chosenIKEProposalToWire(chosen)
	if len(answer) != 1 {
		t.Fatalf("the answer carries %d proposals, want 1", len(answer))
	}
	var integ []uint16
	for _, tr := range answer[0].Transforms {
		if tr.Type == wire.TransformTypeINTG {
			integ = append(integ, tr.ID)
		}
	}
	if !slices.Equal(integ, []uint16{uint16(crypto.AUTH_NONE)}) {
		t.Errorf("the IKE answer carries integrity transforms %v, want NONE once", integ)
	}
}
