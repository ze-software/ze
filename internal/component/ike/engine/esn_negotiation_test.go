// VALIDATES: per-proposal Extended Sequence Number (ESN, RFC 7296 Transform Type 5)
// wire emission, responder negotiation, initiator SAr2 verification, Child SA rekey
// propagation, dataplane SAParams.ESN plumbing, and PeerInfo.ChildESN readback.
// PREVENTS: ESN transforms leaking into IKE SA offers, responder echoing multiple ESN
// transforms for optional proposals, initiator installing a Child SA on an unoffered or
// malformed ESN answer, or inbound/outbound dataplane SAs disagreeing on the 64-bit
// sequence number flag across initial establishment, new Child SA, or Child SA rekey.
// RFC naming: untagged -- Phase 2 ESN unit tests; RFC-tagged refusal evidence lives in rfc7296_esn_test.go.

package engine

import (
	"errors"
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/ike/crypto"
	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/component/ike/wire"
	"github.com/ze-software/ze/internal/core/slogutil"
)

func esnTestESPGroup(mode ipsec.ESNMode) ipsec.ESPGroup {
	g := testESPGroup()
	g.Proposals[0].ESN = mode
	return g
}

func assertInstalledESNFlags(t *testing.T, sas []dataplane.SAParams, wantESN bool) {
	t.Helper()
	var sawIn, sawOut bool
	for i := range sas {
		sa := &sas[i]
		switch sa.Dir {
		case dataplane.SADirIn:
			sawIn = true
			if sa.ESN != wantESN {
				t.Errorf("inbound SAParams.ESN = %v, want %v", sa.ESN, wantESN)
			}
			if sa.ReplayWin != replayWindow {
				t.Errorf("inbound SAParams.ReplayWin = %d, want %d", sa.ReplayWin, replayWindow)
			}
		case dataplane.SADirOut:
			sawOut = true
			if sa.ESN != wantESN {
				t.Errorf("outbound SAParams.ESN = %v, want %v", sa.ESN, wantESN)
			}
			if sa.ReplayWin != 0 {
				t.Errorf("outbound SAParams.ReplayWin = %d, want 0", sa.ReplayWin)
			}
		case dataplane.SADirFwd:
			t.Errorf("unexpected SADirFwd install for ESP SA SPI %d", sa.SPI)
		}
	}
	if !sawIn {
		t.Fatalf("expected an inbound SAParams install, got %d installs", len(sas))
	}
	if !sawOut {
		t.Fatalf("expected an outbound SAParams install, got %d installs", len(sas))
	}
}

func establishPSKWithESPGroups(t *testing.T, iniESP, respESP ipsec.ESPGroup) (ini, resp *SA, ps *PeerSession) {
	t.Helper()
	log := slogutil.DiscardLogger()
	ikeGroup := testIKEGroup()
	iniPeer, respPeer := responderTestPeers(ipsec.AuthPreSharedSecret, "esn-psk")

	table := NewSATable()
	ini, err := newInitiatorSA("ze", iniPeer, ikeGroup, iniESP)
	if err != nil {
		t.Fatalf("newInitiatorSA: %v", err)
	}
	table.Insert(ini)
	saInitReq := buildSAInitRequest(ini, ikeGroup)
	ini.InitiatorSAInitMsg = saInitReq
	ini.State = StateSAInitSent

	resp, err = newResponderSA("ze", respPeer, ikeGroup, respESP, ini.InitiatorSPI)
	if err != nil {
		t.Fatalf("newResponderSA: %v", err)
	}
	handleSAInitRequest(resp, parseMsg(t, saInitReq), saInitReq, nil, nil, log)
	handleSAInitResponse(ini, parseMsg(t, resp.LastSentMsg), resp.LastSentMsg, table, nil, nil, log)
	ps = &PeerSession{peerName: "ze", peerCfg: respPeer, ikeGroup: ikeGroup, espGroup: respESP}
	ps.handleAuthRequest(resp, parseMsg(t, ini.LastSentMsg), ini.LastSentMsg, nil, nil, log)
	handleAuthResponse(ini, parseMsg(t, resp.LastSentMsg), resp.LastSentMsg, table, nil, log)
	if ini.State != StateEstablished || resp.State != StateEstablished {
		t.Fatalf("handshake failed: ini=%v resp=%v", ini.State, resp.State)
	}
	return ini, resp, ps
}

func TestBuildWireESPProposalsESN(t *testing.T) {
	cases := []struct {
		name string
		mode ipsec.ESNMode
		want []uint16
	}{
		{name: "disabled", mode: ipsec.ESNDisabled, want: []uint16{espESNNotExtended}},
		{name: "required", mode: ipsec.ESNRequired, want: []uint16{espESNExtended}},
		{name: "optional", mode: ipsec.ESNOptional, want: []uint16{espESNNotExtended, espESNExtended}},
	}
	for _, tc := range cases {
		t.Run(tc.name+"/cbc", func(t *testing.T) {
			props, err := wireESPOffer(esnTestESPGroup(tc.mode), 0x11223344, dhGroupNone)
			if err != nil {
				t.Fatalf("wireESPOffer(%s): %v", tc.name, err)
			}
			if len(props) != 1 {
				t.Fatalf("got %d proposals, want 1", len(props))
			}
			if got := esnIDsOf(props[0]); !slices.Equal(got, tc.want) {
				t.Errorf("ESN transforms = %v, want %v", got, tc.want)
			}
		})
		t.Run(tc.name+"/aead", func(t *testing.T) {
			g := aeadESPGroup()
			g.Proposals[0].ESN = tc.mode
			props, err := wireESPOffer(g, 0x11223344, dhGroupNone)
			if err != nil {
				t.Fatalf("wireESPOffer(%s aead): %v", tc.name, err)
			}
			if got := esnIDsOf(props[0]); !slices.Equal(got, tc.want) {
				t.Errorf("AEAD ESN transforms = %v, want %v", got, tc.want)
			}
		})
	}

	t.Run("unknown-mode-refused", func(t *testing.T) {
		g := esnTestESPGroup(ipsec.ESNMode(99))
		if _, err := wireESPOffer(g, 0x11223344, dhGroupNone); err == nil {
			t.Fatal("wireESPOffer accepted unrecognized ESN mode 99")
		}
	})
}

func TestBuildWireIKEProposalsNoESN(t *testing.T) {
	modes := []struct {
		name string
		mode ipsec.ESNMode
	}{
		{name: "disabled", mode: ipsec.ESNDisabled},
		{name: "optional", mode: ipsec.ESNOptional},
		{name: "required", mode: ipsec.ESNRequired},
	}
	for _, tc := range modes {
		t.Run(tc.name, func(t *testing.T) {
			ikeGroup := testIKEGroup()
			ikeGroup.Proposals[0].ESN = tc.mode
			props, err := wireIKEOffer(ikeGroup)
			if err != nil {
				t.Fatalf("wireIKEOffer(%s): %v", tc.name, err)
			}
			if len(props) != 1 {
				t.Fatalf("got %d IKE proposals, want 1", len(props))
			}
			if got := esnIDsOf(props[0]); len(got) != 0 {
				t.Errorf("IKE proposal with ESN=%s emitted Transform Type 5 %v, want none (RFC 7296 Section 3.3.2)",
					tc.name, got)
			}
		})
	}
}

func TestESPAnswerWireESN(t *testing.T) {
	prop := aeadESPGroup().Proposals[0]
	prop.ESN = ipsec.ESNOptional

	for _, useESN := range []bool{false, true} {
		wantID := espESNNotExtended
		if useESN {
			wantID = espESNExtended
		}
		ans, err := espAnswerWire(prop, 0xdeadbeef, 3, dhGroupNone, espNoneOffer{integ: true, dh: true}, useESN)
		if err != nil {
			t.Fatalf("espAnswerWire(useESN=%v): %v", useESN, err)
		}
		if ans.Number != 3 {
			t.Errorf("proposal number = %d, want 3", ans.Number)
		}
		if got := esnIDsOf(ans); !slices.Equal(got, []uint16{wantID}) {
			t.Errorf("espAnswerWire(useESN=%v) ESN transforms = %v, want [%d]", useESN, got, wantID)
		}
	}
}

func TestESNNegotiate(t *testing.T) {
	cases := []struct {
		name    string
		local   ipsec.ESNMode
		offered []uint16
		wantESN bool
		wantOK  bool
	}{
		{name: "disabled_vs_0", local: ipsec.ESNDisabled, offered: []uint16{0}, wantESN: false, wantOK: true},
		{name: "disabled_vs_1", local: ipsec.ESNDisabled, offered: []uint16{1}, wantESN: false, wantOK: false},
		{name: "disabled_vs_0_1", local: ipsec.ESNDisabled, offered: []uint16{0, 1}, wantESN: false, wantOK: true},
		{name: "disabled_vs_1_0", local: ipsec.ESNDisabled, offered: []uint16{1, 0}, wantESN: false, wantOK: true},
		{name: "disabled_vs_2", local: ipsec.ESNDisabled, offered: []uint16{2}, wantESN: false, wantOK: false},
		{name: "disabled_vs_0_2", local: ipsec.ESNDisabled, offered: []uint16{0, 2}, wantESN: false, wantOK: true},
		{name: "disabled_vs_empty", local: ipsec.ESNDisabled, offered: nil, wantESN: false, wantOK: false},

		{name: "required_vs_0", local: ipsec.ESNRequired, offered: []uint16{0}, wantESN: false, wantOK: false},
		{name: "required_vs_1", local: ipsec.ESNRequired, offered: []uint16{1}, wantESN: true, wantOK: true},
		{name: "required_vs_0_1", local: ipsec.ESNRequired, offered: []uint16{0, 1}, wantESN: true, wantOK: true},
		{name: "required_vs_1_0", local: ipsec.ESNRequired, offered: []uint16{1, 0}, wantESN: true, wantOK: true},
		{name: "required_vs_2", local: ipsec.ESNRequired, offered: []uint16{2}, wantESN: false, wantOK: false},
		{name: "required_vs_1_2", local: ipsec.ESNRequired, offered: []uint16{1, 2}, wantESN: true, wantOK: true},
		{name: "required_vs_empty", local: ipsec.ESNRequired, offered: nil, wantESN: false, wantOK: false},

		{name: "optional_vs_0", local: ipsec.ESNOptional, offered: []uint16{0}, wantESN: false, wantOK: true},
		{name: "optional_vs_1", local: ipsec.ESNOptional, offered: []uint16{1}, wantESN: true, wantOK: true},
		{name: "optional_vs_0_1", local: ipsec.ESNOptional, offered: []uint16{0, 1}, wantESN: true, wantOK: true},
		{name: "optional_vs_1_0", local: ipsec.ESNOptional, offered: []uint16{1, 0}, wantESN: true, wantOK: true},
		{name: "optional_vs_2", local: ipsec.ESNOptional, offered: []uint16{2}, wantESN: false, wantOK: false},
		{name: "optional_vs_0_2", local: ipsec.ESNOptional, offered: []uint16{0, 2}, wantESN: false, wantOK: true},
		{name: "optional_vs_1_2", local: ipsec.ESNOptional, offered: []uint16{1, 2}, wantESN: true, wantOK: true},
		{name: "optional_vs_empty", local: ipsec.ESNOptional, offered: nil, wantESN: false, wantOK: false},

		{name: "unknown_mode", local: ipsec.ESNMode(99), offered: []uint16{0, 1}, wantESN: false, wantOK: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotESN, gotOK := esnNegotiate(tc.local, tc.offered)
			if gotESN != tc.wantESN || gotOK != tc.wantOK {
				t.Errorf("esnNegotiate(%v, %v) = (%v, %v), want (%v, %v)",
					tc.local, tc.offered, gotESN, gotOK, tc.wantESN, tc.wantOK)
			}
		})
	}
}

func TestInitiatorParseAgreedESNModes(t *testing.T) {
	cases := []struct {
		name     string
		mode     ipsec.ESNMode
		answered []uint16
		wantOK   bool
		wantESN  bool
	}{
		{name: "optional_accepts_0", mode: ipsec.ESNOptional, answered: []uint16{0}, wantOK: true, wantESN: false},
		{name: "optional_accepts_1", mode: ipsec.ESNOptional, answered: []uint16{1}, wantOK: true, wantESN: true},
		{name: "optional_rejects_missing", mode: ipsec.ESNOptional, answered: nil, wantOK: false},
		{name: "optional_rejects_both", mode: ipsec.ESNOptional, answered: []uint16{0, 1}, wantOK: false},
		{name: "optional_rejects_dup_1", mode: ipsec.ESNOptional, answered: []uint16{1, 1}, wantOK: false},
		{name: "optional_rejects_unknown", mode: ipsec.ESNOptional, answered: []uint16{2}, wantOK: false},

		{name: "required_accepts_1", mode: ipsec.ESNRequired, answered: []uint16{1}, wantOK: true, wantESN: true},
		{name: "required_rejects_0", mode: ipsec.ESNRequired, answered: []uint16{0}, wantOK: false},
		{name: "required_rejects_missing", mode: ipsec.ESNRequired, answered: nil, wantOK: false},
		{name: "required_rejects_both", mode: ipsec.ESNRequired, answered: []uint16{0, 1}, wantOK: false},
		{name: "required_rejects_unknown", mode: ipsec.ESNRequired, answered: []uint16{2}, wantOK: false},

		{name: "disabled_accepts_0", mode: ipsec.ESNDisabled, answered: []uint16{0}, wantOK: true, wantESN: false},
		{name: "disabled_rejects_1", mode: ipsec.ESNDisabled, answered: []uint16{1}, wantOK: false},
		{name: "disabled_rejects_missing", mode: ipsec.ESNDisabled, answered: nil, wantOK: false},
		{name: "disabled_rejects_both", mode: ipsec.ESNDisabled, answered: []uint16{0, 1}, wantOK: false},
		{name: "disabled_rejects_unknown", mode: ipsec.ESNDisabled, answered: []uint16{2}, wantOK: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			offer, err := verifyAcceptedOffer(esnSAPayload(t, 1, tc.answered...), ipsec.IKEGroup{}, esnTestESPGroup(tc.mode))
			if !tc.wantOK {
				if !errors.Is(err, errAcceptedOfferESN) {
					t.Fatalf("verifyAcceptedOffer(%s, %v) err = %v, want errAcceptedOfferESN",
						tc.mode, tc.answered, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("verifyAcceptedOffer(%s, %v) failed: %v", tc.mode, tc.answered, err)
			}
			if offer.ESPESN != tc.wantESN {
				t.Errorf("offer.ESPESN = %v, want %v", offer.ESPESN, tc.wantESN)
			}
		})
	}

	t.Run("multi-proposal-no-cross-mix", func(t *testing.T) {
		group := ipsec.ESPGroup{
			Name: "esp-multi",
			PFS:  ipsec.PFSDisable,
			Proposals: []ipsec.ESPProposal{
				{Number: 1, Encryption: ipsec.EncryptionAES256GCM, ESN: ipsec.ESNRequired},
				{Number: 2, Encryption: ipsec.EncryptionAES128GCM, ESN: ipsec.ESNDisabled},
			},
		}
		// Responder mixes proposal 1 cipher (AES256GCM) with proposal 2 ESN (0).
		mixed := &wire.PayloadSA{Proposals: []wire.Proposal{{
			Number:     1,
			ProtocolID: wire.ProtocolESP,
			SPISize:    4,
			SPI:        []byte{0x11, 0x22, 0x33, 0x44},
			Transforms: []wire.Transform{
				{
					Type:  wire.TransformTypeENCR,
					ID:    uint16(crypto.ENCR_AES_GCM_16),
					Attrs: []wire.TransformAttr{{Type: wire.AttrTypeKeyLength, Value: 256}},
				},
				{Type: wire.TransformTypeESN, ID: espESNNotExtended},
			},
		}}}
		if _, err := verifyAcceptedOffer(mixed, ipsec.IKEGroup{}, group); !errors.Is(err, errAcceptedOfferESN) {
			t.Fatalf("cross-proposal ESN mix returned %v, want errAcceptedOfferESN", err)
		}
	})

	t.Run("multi-proposal-same-cipher-distinct-esn", func(t *testing.T) {
		group := ipsec.ESPGroup{
			Name: "esp-same-cipher",
			PFS:  ipsec.PFSDisable,
			Proposals: []ipsec.ESPProposal{
				{Number: 1, Encryption: ipsec.EncryptionAES256GCM, ESN: ipsec.ESNRequired},
				{Number: 2, Encryption: ipsec.EncryptionAES256GCM, ESN: ipsec.ESNDisabled},
			},
		}
		ans := func(esnID uint16) *wire.PayloadSA {
			return &wire.PayloadSA{Proposals: []wire.Proposal{{
				Number:     2,
				ProtocolID: wire.ProtocolESP,
				SPISize:    4,
				SPI:        []byte{0x11, 0x22, 0x33, 0x44},
				Transforms: []wire.Transform{
					{
						Type:  wire.TransformTypeENCR,
						ID:    uint16(crypto.ENCR_AES_GCM_16),
						Attrs: []wire.TransformAttr{{Type: wire.AttrTypeKeyLength, Value: 256}},
					},
					{Type: wire.TransformTypeESN, ID: esnID},
				},
			}}}
		}
		got0, err := verifyAcceptedOffer(ans(espESNNotExtended), ipsec.IKEGroup{}, group)
		if err != nil {
			t.Fatalf("expected proposal 2 (disabled) to accept ESN=0: %v", err)
		}
		if got0.ESPESN || got0.ESPConfig.Number != 2 {
			t.Errorf("got (ESPESN=%v, num=%d), want (false, 2)", got0.ESPESN, got0.ESPConfig.Number)
		}
		got1, err := verifyAcceptedOffer(ans(espESNExtended), ipsec.IKEGroup{}, group)
		if err != nil {
			t.Fatalf("expected proposal 1 (required) to accept ESN=1: %v", err)
		}
		if !got1.ESPESN || got1.ESPConfig.Number != 1 {
			t.Errorf("got (ESPESN=%v, num=%d), want (true, 1)", got1.ESPESN, got1.ESPConfig.Number)
		}
	})

	t.Run("create-child-refuses-unoffered-esn-before-install", func(t *testing.T) {
		ini, _, _ := establishPSK(t)
		reqGroup := esnTestESPGroup(ipsec.ESNRequired)
		_, pending, err := initiateChildCreate(ini, reqGroup, dhGroupNone)
		if err != nil {
			t.Fatalf("initiateChildCreate: %v", err)
		}
		dp := &mockDP{}
		inner := []wire.PayloadEntry{
			{Payload: esnSAPayload(t, 1, espESNNotExtended)},
			{Payload: &wire.PayloadNonce{NonceData: testNonce(9)}},
			{Payload: tsPayload(t, wire.PayloadTypeTSi, "0.0.0.0/0")},
			{Payload: tsPayload(t, wire.PayloadTypeTSr, "0.0.0.0/0")},
		}
		child, err := applyChildCreateResponse(ini, pending, inner, dp, slogutil.DiscardLogger())
		if !errors.Is(err, errAcceptedOfferESN) {
			t.Fatalf("applyChildCreateResponse returned %v, want errAcceptedOfferESN", err)
		}
		if child != nil || len(dp.sas) != 0 {
			t.Fatalf("refused create-child installed child=%v sas=%d", child, len(dp.sas))
		}
	})

	t.Run("child-rekey-refuses-unoffered-esn-before-install", func(t *testing.T) {
		sa, old, _, log := peerRekeyFixture(t)
		old.ESPGroup = esnTestESPGroup(ipsec.ESNRequired)
		old.ESN = true
		_, pending, err := initiateChildRekey(sa, old)
		if err != nil {
			t.Fatalf("initiateChildRekey: %v", err)
		}
		dp := &mockDP{}
		inner := []wire.PayloadEntry{
			{Payload: esnSAPayload(t, 1, espESNNotExtended)},
			{Payload: &wire.PayloadNonce{NonceData: testNonce(11)}},
			{Payload: tsPayload(t, wire.PayloadTypeTSi, "10.1.0.0/24")},
			{Payload: tsPayload(t, wire.PayloadTypeTSr, "10.2.0.0/24")},
		}
		child, err := applyChildRekeyResponse(sa, pending, inner, dp, log)
		if !errors.Is(err, errAcceptedOfferESN) {
			t.Fatalf("applyChildRekeyResponse returned %v, want errAcceptedOfferESN", err)
		}
		if child != nil || len(dp.sas) != 0 {
			t.Fatalf("refused child-rekey installed child=%v sas=%d", child, len(dp.sas))
		}
	})
}

func TestResponderNegotiatesESN(t *testing.T) {
	cases := []struct {
		name     string
		local    ipsec.ESNMode
		offered  []uint16
		wantOK   bool
		wantESN  bool
		wantWire uint16
	}{
		{name: "optional_prefers_1_over_0", local: ipsec.ESNOptional, offered: []uint16{0, 1}, wantOK: true, wantESN: true, wantWire: 1},
		{name: "optional_prefers_1_reversed", local: ipsec.ESNOptional, offered: []uint16{1, 0}, wantOK: true, wantESN: true, wantWire: 1},
		{name: "optional_falls_back_to_0", local: ipsec.ESNOptional, offered: []uint16{0}, wantOK: true, wantESN: false, wantWire: 0},
		{name: "optional_accepts_1_only", local: ipsec.ESNOptional, offered: []uint16{1}, wantOK: true, wantESN: true, wantWire: 1},
		{name: "required_selects_1_from_both", local: ipsec.ESNRequired, offered: []uint16{0, 1}, wantOK: true, wantESN: true, wantWire: 1},
		{name: "required_accepts_1_only", local: ipsec.ESNRequired, offered: []uint16{1}, wantOK: true, wantESN: true, wantWire: 1},
		{name: "required_rejects_0_only", local: ipsec.ESNRequired, offered: []uint16{0}, wantOK: false},
		{name: "disabled_rejects_1_only", local: ipsec.ESNDisabled, offered: []uint16{1}, wantOK: false},
		{name: "disabled_selects_0_from_both", local: ipsec.ESNDisabled, offered: []uint16{0, 1}, wantOK: true, wantESN: false, wantWire: 0},
	}

	for _, tc := range cases {
		t.Run(tc.name+"/ike-auth", func(t *testing.T) {
			sa := esnResponderSA(t)
			sa.ESPGroup = esnTestESPGroup(tc.local)
			err := selectResponderESP(sa, esnSAPayload(t, 2, tc.offered...))
			if !tc.wantOK {
				if !errors.Is(err, crypto.ErrNoProposalChosen) {
					t.Fatalf("selectResponderESP(%s, %v) = %v, want ErrNoProposalChosen",
						tc.local, tc.offered, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("selectResponderESP(%s, %v) failed: %v", tc.local, tc.offered, err)
			}
			// Simulate EAP final IKE_AUTH (nil remoteSAi2) preserving stashed ChildESN.
			if err := selectResponderESP(sa, nil); err != nil {
				t.Fatalf("selectResponderESP(nil): %v", err)
			}
			if sa.ChildESN != tc.wantESN {
				t.Errorf("sa.ChildESN = %v, want %v", sa.ChildESN, tc.wantESN)
			}
			_, saPayload, _, _, err := buildChildSAResponsePayloads(sa)
			if err != nil {
				t.Fatalf("buildChildSAResponsePayloads: %v", err)
			}
			if got := esnIDsOf(saPayload.Proposals[0]); !slices.Equal(got, []uint16{tc.wantWire}) {
				t.Errorf("SAr2 ESN transforms = %v, want [%d]", got, tc.wantWire)
			}
		})

		t.Run(tc.name+"/new-child", func(t *testing.T) {
			ini, resp, _ := establishPSK(t)
			group := esnTestESPGroup(tc.local)
			offer := esnSAPayload(t, 4, tc.offered...)
			inner := peerNewChildRequest(t, group, 0x0a0b0c0d, testNonce(5), nil, false, "0.0.0.0/0", "0.0.0.0/0")
			inner[0].Payload = offer
			dp := &mockDP{}
			raw, child, err := respondNewChild(resp, inner, group, resp.ExpectedMsgID, dp, slogutil.DiscardLogger())
			if !tc.wantOK {
				if !errors.Is(err, crypto.ErrNoProposalChosen) {
					t.Fatalf("respondNewChild(%s, %v) = %v, want ErrNoProposalChosen",
						tc.local, tc.offered, err)
				}
				if child != nil || len(dp.sas) != 0 {
					t.Fatalf("refused respondNewChild installed child=%v sas=%d", child, len(dp.sas))
				}
				return
			}
			if err != nil {
				t.Fatalf("respondNewChild(%s, %v) failed: %v", tc.local, tc.offered, err)
			}
			if child.ESN != tc.wantESN {
				t.Errorf("child.ESN = %v, want %v", child.ESN, tc.wantESN)
			}
			assertInstalledESNFlags(t, dp.sas, tc.wantESN)
			answerInner, err := decryptAndParse(ini, parseMsg(t, raw), raw)
			if err != nil {
				t.Fatalf("decryptAndParse: %v", err)
			}
			ansProp := soleESPAnswer(t, answerInner)
			if got := esnIDsOf(ansProp); !slices.Equal(got, []uint16{tc.wantWire}) {
				t.Errorf("new-child SAr2 ESN transforms = %v, want [%d]", got, tc.wantWire)
			}
		})

		t.Run(tc.name+"/child-rekey", func(t *testing.T) {
			sa, old, _, log := peerRekeyFixture(t)
			old.ESPGroup = esnTestESPGroup(tc.local)
			dp := &mockDP{}
			raw, child, err := respondChildRekey(sa, esnRekeyRequest(t, esnSAPayload(t, 1, tc.offered...)), old, 5, dp, log)
			if !tc.wantOK {
				if !errors.Is(err, crypto.ErrNoProposalChosen) {
					t.Fatalf("respondChildRekey(%s, %v) = %v, want ErrNoProposalChosen",
						tc.local, tc.offered, err)
				}
				if child != nil || len(dp.sas) != 0 {
					t.Fatalf("refused respondChildRekey installed child=%v sas=%d", child, len(dp.sas))
				}
				return
			}
			if err != nil {
				t.Fatalf("respondChildRekey(%s, %v) failed: %v", tc.local, tc.offered, err)
			}
			if child.ESN != tc.wantESN {
				t.Errorf("rekeyed child.ESN = %v, want %v", child.ESN, tc.wantESN)
			}
			assertInstalledESNFlags(t, dp.sas, tc.wantESN)
			reader := *sa
			reader.IsInitiator = !sa.IsInitiator
			answerInner, err := decryptAndParse(&reader, parseMsg(t, raw), raw)
			if err != nil {
				t.Fatalf("decryptAndParse: %v", err)
			}
			ansProp := soleESPAnswer(t, answerInner)
			if got := esnIDsOf(ansProp); !slices.Equal(got, []uint16{tc.wantWire}) {
				t.Errorf("rekey SAr2 ESN transforms = %v, want [%d]", got, tc.wantWire)
			}
		})
	}
}

func TestInstallChildSAESNFlag(t *testing.T) {
	cases := []struct {
		name    string
		iniMode ipsec.ESNMode
		rspMode ipsec.ESNMode
		wantESN bool
	}{
		{name: "required_both", iniMode: ipsec.ESNRequired, rspMode: ipsec.ESNRequired, wantESN: true},
		{name: "optional_prefers_esn", iniMode: ipsec.ESNOptional, rspMode: ipsec.ESNOptional, wantESN: true},
		{name: "optional_fallback_no_esn", iniMode: ipsec.ESNOptional, rspMode: ipsec.ESNDisabled, wantESN: false},
		{name: "disabled_both", iniMode: ipsec.ESNDisabled, rspMode: ipsec.ESNDisabled, wantESN: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			log := slogutil.DiscardLogger()
			iniESP := esnTestESPGroup(tc.iniMode)
			rspESP := esnTestESPGroup(tc.rspMode)
			ini, resp, respPS := establishPSKWithESPGroups(t, iniESP, rspESP)

			if ini.ChildESN != tc.wantESN {
				t.Fatalf("initiator SA.ChildESN = %v, want %v", ini.ChildESN, tc.wantESN)
			}
			if resp.ChildESN != tc.wantESN {
				t.Fatalf("responder SA.ChildESN = %v, want %v", resp.ChildESN, tc.wantESN)
			}

			// Initial Child SA install on initiator captures SAParams.ESN on both directions.
			iniDP := &mockDP{}
			iniChild, err := initiatorFirstChildSA(ini, 7, iniDP, log)
			if err != nil {
				t.Fatalf("initiatorFirstChildSA: %v", err)
			}
			if iniChild.ESN != tc.wantESN {
				t.Errorf("initial initiator ChildSA.ESN = %v, want %v", iniChild.ESN, tc.wantESN)
			}
			assertInstalledESNFlags(t, iniDP.sas, tc.wantESN)

			// PeerSession.Info() exposes ChildESN for CLI readback.
			iniPS := &PeerSession{peerName: "ze", peerCfg: ini.PeerCfg, espGroup: iniESP}
			iniPS.setChildSA(iniChild)
			if got := iniPS.Info().ChildESN; got != tc.wantESN {
				t.Errorf("PeerSession.Info().ChildESN = %v, want %v", got, tc.wantESN)
			}
			if respChild := respPS.getChildSA(); respChild != nil {
				if respChild.ESN != tc.wantESN {
					t.Errorf("responder initial ChildSA.ESN = %v, want %v", respChild.ESN, tc.wantESN)
				}
				if got := respPS.Info().ChildESN; got != tc.wantESN {
					t.Errorf("responder PeerSession.Info().ChildESN = %v, want %v", got, tc.wantESN)
				}
			}

			// Rekey Child SA end-to-end: initiator -> responder -> initiator.
			respDP := &mockDP{}
			respOld, err := createFirstChildSA(resp, resp.ESPGroup, "10.0.0.2", "10.0.0.1", 7, respDP, log)
			if err != nil {
				t.Fatalf("responder createFirstChildSA: %v", err)
			}
			assertInstalledESNFlags(t, respDP.sas, tc.wantESN)

			reqBytes, pending, err := initiateChildRekey(ini, iniChild)
			if err != nil {
				t.Fatalf("initiateChildRekey: %v", err)
			}
			reqInner, err := decryptAndParse(resp, parseMsg(t, reqBytes), reqBytes)
			if err != nil {
				t.Fatalf("responder decrypt rekey request: %v", err)
			}

			respRekeyDP := &mockDP{}
			respBytes, respNew, err := respondChildRekey(resp, reqInner, respOld, pending.messageID, respRekeyDP, log)
			if err != nil {
				t.Fatalf("respondChildRekey: %v", err)
			}
			if respNew.ESN != tc.wantESN {
				t.Errorf("responder rekeyed ChildSA.ESN = %v, want %v", respNew.ESN, tc.wantESN)
			}
			assertInstalledESNFlags(t, respRekeyDP.sas, tc.wantESN)

			respInner, err := decryptAndParse(ini, parseMsg(t, respBytes), respBytes)
			if err != nil {
				t.Fatalf("initiator decrypt rekey response: %v", err)
			}
			iniRekeyDP := &mockDP{}
			iniNew, err := applyChildRekeyResponse(ini, pending, respInner, iniRekeyDP, log)
			if err != nil {
				t.Fatalf("applyChildRekeyResponse: %v", err)
			}
			if iniNew.ESN != tc.wantESN {
				t.Errorf("initiator rekeyed ChildSA.ESN = %v, want %v", iniNew.ESN, tc.wantESN)
			}
			assertInstalledESNFlags(t, iniRekeyDP.sas, tc.wantESN)
		})
	}
}
