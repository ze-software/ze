// Design: docs/functional-tests.md -- unit tests for the log readers of the mac match drivers
// Related: vpp_fixture_firewall_mac_match.go -- the readers
// Related: vpp_fixture_firewall_wait_test.go -- vppFWTestEntry and its siblings

package fixture

import (
	"slices"
	"testing"
)

func vppFWTestNAT(msg, field string, port uint32, add bool) plugin16VPPEntry {
	return vppFWTestEntry(msg, map[string]any{field: float64(port), vppFieldNatIsAdd: add})
}

// VALIDATES: vppFWNATPorts finds the port of each NAT request that names one, and passes over a
// removal, a mapping on no interface, and every other message.
// PREVENTS: a mac match test that passes while NAT is also on the port of another card.
func TestVPPFWNATPorts(t *testing.T) {
	entries := []plugin16VPPEntry{
		vppFWTestNAT(vppMsgNat44OutputIface, vppFieldSwIfIndex, 4, true),
		vppFWTestNAT(vppMsgNat44IfaceAddr, vppFieldSwIfIndex, 1, true),
		vppFWTestNAT(vppMsgNat44IfaceFeature, vppFieldSwIfIndex, 2, true),
		vppFWTestNAT(vppMsgNat44StaticMapping, vppFieldExternalSwIfIndex, 3, true),
		vppFWTestNAT(vppMsgNat44StaticMapping, vppFieldExternalSwIfIndex, 3, true),
		vppFWTestNAT(vppMsgNat44StaticMapping, vppFieldExternalSwIfIndex, vppNoSwIfIndex, true),
		vppFWTestNAT(vppMsgNat44OutputIface, vppFieldSwIfIndex, 8, false),
		vppFWTestNAT(vppMsgSetFlags, vppFieldSwIfIndex, 9, true),
	}
	if got := vppFWNATPorts(entries); !slices.Equal(got, []uint32{1, 2, 3, 4}) {
		t.Errorf("ports = %v, want 1, 2, 3 and 4", got)
	}
}

// VALIDATES: vppFWPortIndex answers the index of a port by its name, and refuses a port with
// another MAC address and one that the stub did not offer.
// PREVENTS: a verdict about another port than the one that the configuration selects.
func TestVPPFWPortIndex(t *testing.T) {
	entries := []plugin16VPPEntry{
		vppFWTestEntry(vppMsgIfaceDump, map[string]any{}),
		vppFWTestEntry(vppMsgIfaceDump, map[string]any{vppFieldRevealed: []any{
			map[string]any{vppFieldPortName: vppFWNameUplink, vppFieldSwIfIndex: float64(1), vppFieldPortMAC: vppFWFirstPortMAC},
			map[string]any{vppFieldPortName: vppFWPortUplink, vppFieldSwIfIndex: float64(2), vppFieldPortMAC: vppFWSecondPortMAC},
		}}),
	}
	got, err := vppFWPortIndex(entries, vppFWPortUplink, vppFWSecondPortMAC)
	if err != nil {
		t.Fatal(err)
	}
	if got != 2 {
		t.Errorf("index = %d, want 2", got)
	}
	if _, err := vppFWPortIndex(entries, vppFWPortUplink, vppFWFirstPortMAC); err == nil {
		t.Error("a port with another MAC address was taken")
	}
	if _, err := vppFWPortIndex(entries, vppFWPortPrinter, vppFWThirdPortMAC); err == nil {
		t.Error("a port that the stub did not offer was found")
	}
}

// VALIDATES: vppFWPortsWithLobbyACL answers every port that got the ACL of a tag, and no port of
// another ACL.
// PREVENTS: a filter of an instance that is also on the port of another card, unseen.
func TestVPPFWPortsWithLobbyACL(t *testing.T) {
	entries := []plugin16VPPEntry{
		vppFWTestEntry(vppMsgACLAddReplace, map[string]any{vppFieldTag: vppFWTagLobby, vppFieldACLIndex: float64(5)}),
		vppFWTestEntry(vppMsgACLAddReplace, map[string]any{vppFieldTag: "ze/ze_other/in", vppFieldACLIndex: float64(6)}),
		vppFWTestEntry(vppMsgACLSetList, map[string]any{vppFieldSwIfIndex: float64(3), vppFieldNInput: float64(1), vppFieldACLs: []any{float64(5)}}),
		vppFWTestEntry(vppMsgACLSetList, map[string]any{vppFieldSwIfIndex: float64(1), vppFieldNInput: float64(2), vppFieldACLs: []any{float64(6), float64(5)}}),
		vppFWTestEntry(vppMsgACLSetList, map[string]any{vppFieldSwIfIndex: float64(2), vppFieldNInput: float64(1), vppFieldACLs: []any{float64(6)}}),
	}
	if got := vppFWPortsWithLobbyACL(entries); !slices.Equal(got, []uint32{1, 3}) {
		t.Errorf("ports = %v, want 1 and 3", got)
	}
	if got := vppFWPortsWithLobbyACL(entries[1:]); got != nil {
		t.Errorf("ports = %v for an ACL that was never made, want none", got)
	}
}
