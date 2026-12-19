package vpls

import (
	"encoding/hex"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/plugin/registry"
)

// TestVPLSConfigRouteParserRegistered verifies the VPLS plugin registers a config
// route parser for the l2vpn/vpls family.
//
// VALIDATES: registry.ConfigRouteParserByFamily returns the VPLS parser.
// PREVENTS: VPLS config routes silently failing after the migration off the
// hardcoded central switch.
func TestVPLSConfigRouteParserRegistered(t *testing.T) {
	if registry.ConfigRouteParserByFamily(familyVPLS) == nil {
		t.Fatalf("no config route parser registered for %s", familyVPLS)
	}
}

// TestParseConfigRoute_VPLS verifies the VPLS config parser builds the RFC 4761
// NLRI from "rd RD add ve-id ... ve-block-offset ... ve-block-size ... label-base ..."
// and emits its extended communities, leaving every generic attribute to the
// config dispatcher.
//
// VALIDATES: NLRI byte layout (length 0x11, RD, ve-id, offset, size, label-base)
// and EXT_COMMUNITIES as the only attribute the plugin emits.
// PREVENTS: VPLS wire regression vs the old BuildVPLS path, and a second copy
// of a generic attribute beside the dispatcher's.
func TestParseConfigRoute_VPLS(t *testing.T) {
	req := registry.ConfigRouteRequest{
		Content:      strings.Fields("rd 192.168.201.1:123 add ve-id 5 ve-block-offset 1 ve-block-size 8 label-base 10702"),
		NextHop:      "192.168.201.1",
		ExtCommunity: []byte{0x00, 0x02, 0xD5, 0x3F, 0x00, 0x00, 0x00, 0x06},
	}
	pr, err := parseConfigRoute(req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// NLRI: 0011 0001C0A8C901007B 0005 0001 0008 029CE1
	wantNLRI := "00110001c0a8c901007b0005000100080" + "29ce1"
	if got := hex.EncodeToString(pr.NLRI); got != strings.ReplaceAll(wantNLRI, " ", "") {
		t.Errorf("NLRI = %s, want %s", got, wantNLRI)
	}

	got := map[uint8]bool{}
	for _, a := range pr.Attrs {
		got[a.Code] = true
	}
	if !got[attrCodeExtComm] || len(got) != 1 {
		t.Errorf("attributes = %v, want ext-community (16) alone", got)
	}
}

// TestEncodeVPLSRejectsUnknownAndDanglingToken verifies the in-process VPLS NLRI
// encoder rejects unrecognized keys and keys missing a value.
//
// VALIDATES: VPLS encode-nlri input is exact-or-reject for unknown and dangling
// family tokens.
// PREVENTS: RPC/update-text VPLS NLRI encoding silently dropping operator typos.
func TestEncodeVPLSRejectsUnknownAndDanglingToken(t *testing.T) {
	cases := map[string]struct {
		args []string
		want string
	}{
		"unknown": {
			args: strings.Fields("rd 1:1 ve-id 1 ve-block-offset 0 ve-block-size 10 label 100 bogus value"),
			want: "bogus",
		},
		"dangling": {
			args: strings.Fields("rd 1:1 ve-id 1 ve-block-offset 0 ve-block-size 10 label"),
			want: "label",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := EncodeNLRIHex(familyVPLS, tc.args)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("EncodeNLRIHex error = %v, want token %q", err, tc.want)
			}
		})
	}
}

// TestVPLSRouteParserRejectsDanglingToken verifies the owner route-command parser
// does not ignore a final key without a value.
//
// VALIDATES: VPLS canonical route encoding parser rejects dangling route tokens.
// PREVENTS: `ze bgp encode -f l2vpn/vpls` silently dropping a final typo.
func TestVPLSRouteParserRejectsDanglingToken(t *testing.T) {
	_, err := parseVPLSArgs(strings.Fields("rd 1:1 ve-block-offset 0 ve-block-size 10 label"))
	if err == nil || !strings.Contains(err.Error(), "label") {
		t.Fatalf("parseVPLSArgs error = %v, want label", err)
	}
}

// TestParseConfigRoute_VPLSMissingRD verifies that a VPLS config route without
// rd reports missing RD rather than a stale missing-operation error.
//
// VALIDATES: vplsArgsFromContent reports errRdRequiredForVpls when rd is absent.
// PREVENTS: `l2vpn/vpls add ve-id 5 ...` failing with "missing operation keyword".
func TestParseConfigRoute_VPLSMissingRD(t *testing.T) {
	_, err := parseConfigRoute(registry.ConfigRouteRequest{
		Content: strings.Fields("ve-id 5 ve-block-offset 1 ve-block-size 8 label-base 10702"),
	})
	if err == nil || !strings.Contains(err.Error(), errRdRequiredForVpls.Error()) {
		t.Fatalf("parseConfigRoute missing rd error = %v, want %q", err, errRdRequiredForVpls.Error())
	}
}

// TestVPLSEncodeRejectsLabelOver20Bits verifies that VPLS encoders reject
// label-base values larger than the 20-bit MPLS label ceiling (1048575).
//
// VALIDATES: EncodeNLRIHex and parseVPLSArgs enforce 0..1048575 on label-base.
// PREVENTS: Silent 20-bit label truncation on the wire.
func TestVPLSEncodeRejectsLabelOver20Bits(t *testing.T) {
	_, err := EncodeNLRIHex(familyVPLS, strings.Fields("rd 1:1 ve-id 1 ve-block-offset 0 ve-block-size 10 label-base 1048576"))
	if err == nil || !strings.Contains(err.Error(), "20 bits") {
		t.Fatalf("EncodeNLRIHex label-base 1048576 error = %v, want 20-bit bounds error", err)
	}
	_, err = parseVPLSArgs(strings.Fields("rd 1:1 ve-block-offset 0 ve-block-size 10 label-base 1048576"))
	if err == nil || !strings.Contains(err.Error(), "20 bits") {
		t.Fatalf("parseVPLSArgs label-base 1048576 error = %v, want 20-bit bounds error", err)
	}
}
