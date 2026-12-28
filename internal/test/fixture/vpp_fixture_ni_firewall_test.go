// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- unit tests for VPP network-instance ACL stub log parser

package fixture

import (
	"slices"
	"testing"
)

// VALIDATES: vppNIFWExtractState tracks per-instance ACL creation, selective
// interface binding, and acl_del cleanup while ignoring faulted entries.
// PREVENTS: stale ACL index or binding verdicts in the VPP NI firewall fixture.
func TestVPPNIFWExtractState(t *testing.T) {
	entries := []plugin16VPPEntry{
		{Message: vppMsgACLAddReplace, Fields: map[string]any{vppFieldTag: vppNIFWTagEdgeDefault, vppFieldACLIndex: float64(0)}},
		{Message: vppMsgACLAddReplace, Fields: map[string]any{vppFieldTag: vppNIFWTagEdgeRed, vppFieldACLIndex: float64(1)}},
		{Message: vppMsgACLAddReplace, Fields: map[string]any{vppFieldTag: vppNIFWTagOutRed, vppFieldACLIndex: float64(2)}},
		{Message: vppMsgACLAddReplace, Fields: map[string]any{vppFieldTag: vppNIFWTagEdgeBlue, vppFieldACLIndex: float64(3)}},
		{Message: vppMsgACLAddReplace, Fields: map[string]any{vppFieldTag: "ignored/fault", vppFieldACLIndex: float64(4), vppFieldRefused: true}},
		{Message: vppMsgACLSetList, Fields: map[string]any{vppFieldSwIfIndex: float64(1), vppFieldNInput: float64(1), vppFieldACLs: []any{float64(0)}}},
		{Message: vppMsgACLSetList, Fields: map[string]any{vppFieldSwIfIndex: float64(2), vppFieldNInput: float64(1), vppFieldACLs: []any{float64(1), float64(2)}}},
		{Message: vppMsgACLSetList, Fields: map[string]any{vppFieldSwIfIndex: float64(3), vppFieldNInput: float64(1), vppFieldACLs: []any{float64(3)}}},
	}

	state := vppNIFWExtractState(entries)
	if !vppNIFWHasInitialBindings(state, 1, 2, 3) {
		t.Fatalf("vppNIFWHasInitialBindings = false for valid initial state: %+v", state)
	}
	if _, ok := state.byTag["ignored/fault"]; ok {
		t.Fatalf("faulted ACL entry must be ignored")
	}

	after := slices.Concat(entries, []plugin16VPPEntry{
		{Message: vppMsgACLSetList, Fields: map[string]any{vppFieldSwIfIndex: float64(2), vppFieldNInput: float64(1), vppFieldACLs: []any{float64(1)}}},
		{Message: vppMsgACLDel, Fields: map[string]any{vppFieldACLIndex: float64(2)}},
	})
	afterState := vppNIFWExtractState(after)
	if _, ok := afterState.byTag[vppNIFWTagOutRed]; ok {
		t.Fatalf("deleted ACL %q still present in extracted state", vppNIFWTagOutRed)
	}
	if vppNIFWHasInitialBindings(afterState, 1, 2, 3) {
		t.Fatalf("vppNIFWHasInitialBindings must report false after out_red removal")
	}
}
