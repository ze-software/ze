// Design: docs/architecture/testing/interop.md -- vti-unmatched-discard-interface-spd, the pure judgements its checker uses.
// Related: vtispd.go -- requireInterfaceSPDCatchAll, requireForwardDefaultBlock
// Related: vtiipv6_test.go -- vtiInterfaceCatchAllDump
package ipsec

import (
	"strings"
	"testing"
)

// vtiForwardDefaultDump is `ip xfrm policy getdefault` in the shape iproute2 prints it
// (xfrm_policy_default_print, ip/xfrm_policy.c) once Ze set the namespace FWD default
// under `unmatched discard`, leaving IN and OUT as the namespace had them.
const vtiForwardDefaultDump = "Default policies:\n in:  accept\n fwd: block\n out: accept\n"

// VALIDATES: the interface SPD's final entry is accepted only as one BLOCK at the last
// priority per family for each of in and out at the if_id, and refused when an entry is
// missing, doubled, not a BLOCK, or not one wildcard.
// Method: vtiInterfaceCatchAllDump, then each near miss built from it.
// PREVENTS: vti-unmatched-discard-interface-spd passing an interface SPD whose in or
// out lookup has no final discard.
func TestRequireInterfaceSPDCatchAllRequiresEachInAndOutOnce(t *testing.T) {
	if err := requireInterfaceSPDCatchAll(parseXFRMBlocks(vtiInterfaceCatchAllDump), vtiIPv6IfID); err != nil {
		t.Fatalf("the final entry Ze installs was refused: %v", err)
	}

	otherIfID := vtiInterfaceCatchAllDump + "src ::/0 dst ::/0\n\tdir fwd action block priority 4294967295\n\tif_id 0x8\n"
	if err := requireInterfaceSPDCatchAll(parseXFRMBlocks(otherIfID), vtiIPv6IfID); err != nil {
		t.Errorf("an entry of another if_id's SPD was judged as this one's: %v", err)
	}

	lastOut := "src ::/0 dst ::/0\n\tdir out action block priority 4294967295\n\tif_id 0x7\n"
	if !strings.HasSuffix(vtiInterfaceCatchAllDump, lastOut) {
		t.Fatal("the fixture no longer ends with the IPv6 out entry this test removes")
	}
	cases := map[string]string{
		"missing IPv6 out": strings.TrimSuffix(vtiInterfaceCatchAllDump, lastOut),
		"doubled IPv6 out": vtiInterfaceCatchAllDump + lastOut,
		"allow at the last priority": vtiInterfaceCatchAllDump +
			"src 0.0.0.0/0 dst 0.0.0.0/0\n\tdir in action allow priority 4294967295\n\tif_id 0x7\n",
		"not one wildcard": vtiInterfaceCatchAllDump +
			"src 10.0.0.0/8 dst 0.0.0.0/0\n\tdir in action block priority 4294967295\n\tif_id 0x7\n",
	}
	for name, dump := range cases {
		if err := requireInterfaceSPDCatchAll(parseXFRMBlocks(dump), vtiIPv6IfID); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// VALIDATES: a final fwd entry at the interface's if_id is refused, in either family.
// Method: vtiInterfaceCatchAllDump plus one fwd BLOCK at the last priority on if_id 0x7.
// PREVENTS: an interface fwd final entry coming back, which would decide a forwarded
// ICMP error before xfrm_in_fwd_icmp reads its payload (interfaceForwardDefault).
func TestRequireInterfaceSPDCatchAllRefusesAnInterfaceForwardEntry(t *testing.T) {
	for _, wildcard := range []string{"0.0.0.0/0", vtiIPv6Wildcard} {
		dump := vtiInterfaceCatchAllDump +
			"src " + wildcard + " dst " + wildcard + "\n\tdir fwd action block priority 4294967295\n\tif_id 0x7\n"
		err := requireInterfaceSPDCatchAll(parseXFRMBlocks(dump), vtiIPv6IfID)
		if err == nil {
			t.Errorf("a %s fwd final entry at if_id 0x7 was accepted", wildcard)
			continue
		}
		if !strings.Contains(err.Error(), "final fwd entry") {
			t.Errorf("a %s fwd final entry was refused for another reason: %v", wildcard, err)
		}
	}
}

// VALIDATES: the namespace FWD default is accepted only when getdefault prints exactly
// one fwd line reading block, and refused when it reads accept, is absent, is doubled,
// or prints no single action.
// Method: vtiForwardDefaultDump, then each near miss built from it.
// PREVENTS: vti-unmatched-discard-interface-spd passing while the fwd lookup of the
// interface SPD has no final discard.
func TestRequireForwardDefaultBlock(t *testing.T) {
	if err := requireForwardDefaultBlock(vtiForwardDefaultDump); err != nil {
		t.Fatalf("the default Ze sets was refused: %v", err)
	}
	cases := map[string]string{
		"accept":        strings.Replace(vtiForwardDefaultDump, "fwd: block", "fwd: accept", 1),
		"unspec":        strings.Replace(vtiForwardDefaultDump, "fwd: block", "fwd: unspec", 1),
		"no fwd line":   strings.Replace(vtiForwardDefaultDump, " fwd: block\n", "", 1),
		"two fwd lines": vtiForwardDefaultDump + " fwd: block\n",
		"no action":     strings.Replace(vtiForwardDefaultDump, "fwd: block", "fwd:", 1),
		"empty":         "",
	}
	for name, dump := range cases {
		if err := requireForwardDefaultBlock(dump); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
