// Design: docs/architecture/testing/interop.md -- fail-closed ESN interop checker and parser tests.
// Related: esn.go -- strongSwan 6.1.0 ESN scenario checkers and XFRM/CLI readback validators.
package ipsec

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	esnXFRMStateBothFlagged = "" +
		"src 172.28.0.2 dst 172.28.0.3\n" +
		"\tproto esp spi 0x11111111 reqid 1 mode tunnel\n" +
		"\treplay-window 0 flag esn\n" +
		"\taead rfc4106(gcm(aes)) 0x00 128\n" +
		"src 172.28.0.3 dst 172.28.0.2\n" +
		"\tproto esp spi 0x22222222 reqid 1 mode tunnel\n" +
		"\treplay-window 64 flag esn\n" +
		"\taead rfc4106(gcm(aes)) 0x00 128\n"

	esnXFRMStateBothUnflagged = "" +
		"src 172.28.0.2 dst 172.28.0.3\n" +
		"\tproto esp spi 0x11111111 reqid 1 mode tunnel\n" +
		"\treplay-window 0 \n" +
		"\taead rfc4106(gcm(aes)) 0x00 128\n" +
		"src 172.28.0.3 dst 172.28.0.2\n" +
		"\tproto esp spi 0x22222222 reqid 1 mode tunnel\n" +
		"\treplay-window 64 \n" +
		"\taead rfc4106(gcm(aes)) 0x00 128\n"

	esnSwanListWithESN = "" +
		"ze: #1, ESTABLISHED, IKEv2, 1111111111111111_i 2222222222222222_r*\n" +
		"  local  '172.28.0.3' @ 172.28.0.3[500]\n" +
		"  remote '172.28.0.2' @ 172.28.0.2[500]\n" +
		"  ze-child: #1, reqid 1, INSTALLED, TUNNEL, ESP:AES_GCM_16-256/ESN\n"

	esnSwanListNoESN = "" +
		"ze: #1, ESTABLISHED, IKEv2, 1111111111111111_i 2222222222222222_r*\n" +
		"  local  '172.28.0.3' @ 172.28.0.3[500]\n" +
		"  remote '172.28.0.2' @ 172.28.0.2[500]\n" +
		"  ze-child: #1, reqid 1, INSTALLED, TUNNEL, ESP:AES_GCM_16-256\n"

	esnZeShowTrue = `[{"peer-name":"swan","state":"established","child-sa":{"esn":true,"esp-encryption":"aes256gcm"}}]`

	esnZeShowFalse = `[{"peer-name":"swan","state":"established","child-sa":{"esn":false,"esp-encryption":"aes256gcm"}}]`

	esnZeDataplaneTrue = `[` +
		`{"spi":286331153,"src":"172.28.0.2","dst":"172.28.0.3","mode":"tunnel","esn":true},` +
		`{"spi":572662306,"src":"172.28.0.3","dst":"172.28.0.2","mode":"tunnel","esn":true}` +
		`]`

	esnZeDataplaneFalse = `[` +
		`{"spi":286331153,"src":"172.28.0.2","dst":"172.28.0.3","mode":"tunnel","esn":false},` +
		`{"spi":572662306,"src":"172.28.0.3","dst":"172.28.0.2","mode":"tunnel","esn":false}` +
		`]`
)

func esnScriptedLab(zeXFRM, swanXFRM, swanList, zeShow, zeDataplane string) *fakeCheckerLab {
	fake := scriptedLab()
	fake.answer(swanPeer, []string{cmdSwanctl, "--list-sas"}, swanList)
	fake.answer(zePeer, []string{"ip", xfrmCommand, ipWordState}, zeXFRM)
	fake.answer(swanPeer, []string{"ip", xfrmCommand, ipWordState}, swanXFRM)
	fake.answer(zePeer, []string{"ip", "-s", xfrmCommand, ipWordState}, espDump(10, 500), espDump(20, 600))
	fake.answer(swanPeer, []string{"ip", "-s", xfrmCommand, ipWordState}, espDump(10, 500), espDump(20, 600))
	fake.answer(zePeer, []string{cmdPing, "-c", "4", "-W", "2", swanIP}, losslessPing(4))
	fake.answer(zePeer, interoplab.ZeCLICommand("show vpn ipsec | json"), zeShow)
	fake.answer(zePeer, interoplab.ZeCLICommand("show vpn ipsec dataplane sa | json"), zeDataplane)
	return fake
}

// VALIDATES: All five ESN scenarios (two existing refusal/default scenarios and
// three new required/optional scenarios) are registered with non-nil checkers.
// PREVENTS: A scenario directory without a checker or an accidental drop of an
// existing RFC7296-2.7-1 ESN scenario.
func TestESNScenariosRegistered(t *testing.T) {
	for _, name := range []string{
		"esn-both-offered",
		"esn-extended-only-refused",
		"esn-optional-fallback",
		"esn-optional-prefer-strongswan",
		"esn-required-strongswan",
	} {
		entry, ok := scenarioCheckers[name]
		if !ok {
			t.Errorf("scenarioCheckers missing %s", name)
			continue
		}
		if entry.run == nil {
			t.Errorf("scenarioCheckers[%s].run is nil", name)
		}
	}
}

// VALIDATES: All three new ESN checkers accept a complete negotiated handshake
// with matching bidirectional XFRM ESN flags, strongSwan list-sas output,
// bidirectional ESP traffic, and Ze CLI readback.
// PREVENTS: False negatives on compliant ESN and No-ESN interop runs.
func TestESNCheckersAcceptMatchingFixtures(t *testing.T) {
	for _, test := range []struct {
		name        string
		run         scenarioChecker
		xfrm        string
		swanList    string
		zeShow      string
		zeDataplane string
	}{
		{
			name:        "esn-required-strongswan",
			run:         checkESNRequiredStrongSwan,
			xfrm:        esnXFRMStateBothFlagged,
			swanList:    esnSwanListWithESN,
			zeShow:      esnZeShowTrue,
			zeDataplane: esnZeDataplaneTrue,
		},
		{
			name:        "esn-optional-fallback",
			run:         checkESNOptionalFallback,
			xfrm:        esnXFRMStateBothUnflagged,
			swanList:    esnSwanListNoESN,
			zeShow:      esnZeShowFalse,
			zeDataplane: esnZeDataplaneFalse,
		},
		{
			name:        "esn-optional-prefer-strongswan",
			run:         checkESNOptionalPreferStrongSwan,
			xfrm:        esnXFRMStateBothFlagged,
			swanList:    esnSwanListWithESN,
			zeShow:      esnZeShowTrue,
			zeDataplane: esnZeDataplaneTrue,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := esnScriptedLab(test.xfrm, test.xfrm, test.swanList, test.zeShow, test.zeDataplane)
			if err := test.run(t.Context(), checkerFixture(fake)); err != nil {
				t.Fatalf("%s rejected valid fixture: %v", test.name, err)
			}
		})
	}
}

// VALIDATES: requireXFRMESN verifies both directions independently and refuses
// missing directions or single-direction flag mismatches for both wantESN modes.
// PREVENTS: A broken outbound XFRM ESN install passing because inbound carried
// `flag esn`, or an empty dump passing wantESN=false.
func TestRequireXFRMESN(t *testing.T) {
	outboundOnlyFlagged := strings.Replace(esnXFRMStateBothFlagged, "replay-window 64 flag esn", "replay-window 64 ", 1)
	inboundOnlyFlagged := strings.Replace(esnXFRMStateBothFlagged, "replay-window 0 flag esn", "replay-window 0 ", 1)
	multiFlag := strings.ReplaceAll(esnXFRMStateBothFlagged, "flag esn", "flag af-unspec esn")
	missingInbound := "" +
		"src 172.28.0.2 dst 172.28.0.3\n" +
		"\tproto esp spi 0x11111111 reqid 1 mode tunnel\n" +
		"\treplay-window 0 \n"
	missingOutbound := "" +
		"src 172.28.0.3 dst 172.28.0.2\n" +
		"\tproto esp spi 0x22222222 reqid 1 mode tunnel\n" +
		"\treplay-window 64 \n"

	for _, test := range []struct {
		name    string
		state   string
		wantESN bool
		wantErr string
	}{
		{name: "both flagged want true", state: esnXFRMStateBothFlagged, wantESN: true},
		{name: "multi flag list want true", state: multiFlag, wantESN: true},
		{name: "both unflagged want false", state: esnXFRMStateBothUnflagged, wantESN: false},
		{name: "inbound missing flag want true", state: outboundOnlyFlagged, wantESN: true, wantErr: "lacks flag esn"},
		{name: "outbound missing flag want true", state: inboundOnlyFlagged, wantESN: true, wantErr: "lacks flag esn"},
		{name: "outbound unexpected flag want false", state: outboundOnlyFlagged, wantESN: false, wantErr: "unexpectedly carries flag esn"},
		{name: "inbound unexpected flag want false", state: inboundOnlyFlagged, wantESN: false, wantErr: "unexpectedly carries flag esn"},
		{name: "missing inbound want false", state: missingInbound, wantESN: false, wantErr: "no ESP XFRM state for 172.28.0.3 -> 172.28.0.2"},
		{name: "missing outbound want false", state: missingOutbound, wantESN: false, wantErr: "no ESP XFRM state for 172.28.0.2 -> 172.28.0.3"},
		{name: "empty state want false", state: "", wantESN: false, wantErr: "no ESP XFRM state"},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := requireXFRMESN(zePeer, test.state, test.wantESN)
			if test.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), test.wantErr) {
				t.Fatalf("err = %v, want substring %q", err, test.wantErr)
			}
		})
	}
}

// VALIDATES: requireSwanESN matches the exact ESN token on INSTALLED Child SA
// lines and refuses NO_EXT_SEQ, absent ESN, unexpected ESN, or missing Child SA.
// PREVENTS: Substring false positives or vacuous passes on empty swanctl output.
func TestRequireSwanESN(t *testing.T) {
	noExtSeq := strings.Replace(esnSwanListNoESN, "ESP:AES_GCM_16-256", "ESP:AES_GCM_16-256/NO_EXT_SEQ", 1)
	for _, test := range []struct {
		name    string
		sas     string
		wantESN bool
		wantErr string
	}{
		{name: "with ESN want true", sas: esnSwanListWithESN, wantESN: true},
		{name: "without ESN want false", sas: esnSwanListNoESN, wantESN: false},
		{name: "NO_EXT_SEQ want false", sas: noExtSeq, wantESN: false},
		{name: "NO_EXT_SEQ want true", sas: noExtSeq, wantESN: true, wantErr: "does not report ESN"},
		{name: "without ESN want true", sas: esnSwanListNoESN, wantESN: true, wantErr: "does not report ESN"},
		{name: "with ESN want false", sas: esnSwanListWithESN, wantESN: false, wantErr: "unexpectedly reports ESN"},
		{name: "no installed child want false", sas: "ze: #1, ESTABLISHED, IKEv2\n", wantESN: false, wantErr: "no INSTALLED Child SA"},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := requireSwanESN(test.sas, test.wantESN)
			if test.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), test.wantErr) {
				t.Fatalf("err = %v, want substring %q", err, test.wantErr)
			}
		})
	}
}

// VALIDATES: requireZeChildESN refuses missing or non-boolean `esn` keys as
// well as mismatched values on `show vpn ipsec | json`.
// PREVENTS: A missing `esn` field on child-sa silently passing wantESN=false.
func TestRequireZeChildESN(t *testing.T) {
	for _, test := range []struct {
		name    string
		answer  string
		wantESN bool
		wantErr string
	}{
		{name: "true matches true", answer: esnZeShowTrue, wantESN: true},
		{name: "false matches false", answer: esnZeShowFalse, wantESN: false},
		{name: "false rejected for true", answer: esnZeShowFalse, wantESN: true, wantErr: "esn=false, want true"},
		{name: "true rejected for false", answer: esnZeShowTrue, wantESN: false, wantErr: "esn=true, want false"},
		{name: "missing esn key rejected for false", answer: `[{"peer-name":"swan","child-sa":{"esp-encryption":"aes256gcm"}}]`, wantESN: false, wantErr: "no boolean esn key"},
		{name: "missing child-sa rejected", answer: `[{"peer-name":"swan"}]`, wantESN: false, wantErr: "no child-sa"},
		{name: "missing peer rejected", answer: `[{"peer-name":"other","child-sa":{"esn":false}}]`, wantESN: false, wantErr: "no SA for peer swan"},
	} {
		t.Run(test.name, func(t *testing.T) {
			records, err := decodeIKESAs(test.answer)
			if err != nil {
				t.Fatalf("decodeIKESAs: %v", err)
			}
			err = requireZeChildESN(records, test.answer, test.wantESN)
			if test.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), test.wantErr) {
				t.Fatalf("err = %v, want substring %q", err, test.wantErr)
			}
		})
	}
}

// VALIDATES: requireZeDataplaneESN refuses absent/null `esn`, directional
// mismatches, or missing inbound/outbound rows in `show vpn ipsec dataplane sa | json`.
// PREVENTS: Zero-value boolean decoding hiding a missing `esn` field when
// verifying `esn-optional-fallback`, or a single-direction row passing.
func TestRequireZeDataplaneESN(t *testing.T) {
	for _, test := range []struct {
		name    string
		answer  string
		wantESN bool
		wantErr string
	}{
		{name: "both true matches true", answer: esnZeDataplaneTrue, wantESN: true},
		{name: "both false matches false", answer: esnZeDataplaneFalse, wantESN: false},
		{
			name:    "outbound missing esn key rejected for false",
			answer:  `[{"spi":1,"src":"172.28.0.2","dst":"172.28.0.3"},{"spi":2,"src":"172.28.0.3","dst":"172.28.0.2","esn":false}]`,
			wantESN: false,
			wantErr: "outbound SA (172.28.0.2 -> 172.28.0.3) carries no boolean esn key",
		},
		{
			name:    "inbound mismatch rejected",
			answer:  `[{"spi":1,"src":"172.28.0.2","dst":"172.28.0.3","esn":true},{"spi":2,"src":"172.28.0.3","dst":"172.28.0.2","esn":false}]`,
			wantESN: true,
			wantErr: "inbound SA (172.28.0.3 -> 172.28.0.2) reports esn=false, want true",
		},
		{
			name:    "missing inbound row rejected for false",
			answer:  `[{"spi":1,"src":"172.28.0.2","dst":"172.28.0.3","esn":false}]`,
			wantESN: false,
			wantErr: "no inbound SA (172.28.0.3 -> 172.28.0.2)",
		},
		{
			name:    "missing outbound row rejected for true",
			answer:  `[{"spi":2,"src":"172.28.0.3","dst":"172.28.0.2","esn":true}]`,
			wantESN: true,
			wantErr: "no outbound SA (172.28.0.2 -> 172.28.0.3)",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			records, err := decodeZeDataplaneSAs(test.answer)
			if err != nil {
				t.Fatalf("decodeZeDataplaneSAs: %v", err)
			}
			err = requireZeDataplaneESN(records, test.answer, test.wantESN)
			if test.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), test.wantErr) {
				t.Fatalf("err = %v, want substring %q", err, test.wantErr)
			}
		})
	}
}

// VALIDATES: End-to-end ESN checkers fail closed when any layer disagrees
// (Ze XFRM outbound flag, strongSwan list-sas ESN, or Ze CLI readback).
// PREVENTS: A partial ESN bug slipping past a checker that only tested one layer.
func TestESNCheckersRejectLayerDisagreements(t *testing.T) {
	outboundMissing := strings.Replace(esnXFRMStateBothFlagged, "replay-window 0 flag esn", "replay-window 0 ", 1)
	t.Run("required rejects Ze outbound missing flag esn", func(t *testing.T) {
		fake := esnScriptedLab(outboundMissing, esnXFRMStateBothFlagged, esnSwanListWithESN, esnZeShowTrue, esnZeDataplaneTrue)
		err := checkESNRequiredStrongSwan(t.Context(), checkerFixture(fake))
		if err == nil || !strings.Contains(err.Error(), "lacks flag esn") {
			t.Fatalf("err = %v, want lacks flag esn", err)
		}
	})

	t.Run("optional fallback rejects strongSwan ESN", func(t *testing.T) {
		fake := esnScriptedLab(esnXFRMStateBothUnflagged, esnXFRMStateBothUnflagged, esnSwanListWithESN, esnZeShowFalse, esnZeDataplaneFalse)
		err := checkESNOptionalFallback(t.Context(), checkerFixture(fake))
		if err == nil || !strings.Contains(err.Error(), "unexpectedly reports ESN") {
			t.Fatalf("err = %v, want unexpectedly reports ESN", err)
		}
	})

	t.Run("optional prefer rejects missing CLI esn", func(t *testing.T) {
		fake := esnScriptedLab(
			esnXFRMStateBothFlagged,
			esnXFRMStateBothFlagged,
			esnSwanListWithESN,
			`[{"peer-name":"swan","child-sa":{"esp-encryption":"aes256gcm"}}]`,
			esnZeDataplaneTrue,
		)
		err := checkESNOptionalPreferStrongSwan(t.Context(), checkerFixture(fake))
		if err == nil || !strings.Contains(err.Error(), "no boolean esn key") {
			t.Fatalf("err = %v, want no boolean esn key", err)
		}
	})
}
