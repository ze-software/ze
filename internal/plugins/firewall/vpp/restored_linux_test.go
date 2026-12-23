// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- the firewall after a VPP restart
// Related: restored_linux.go -- followRestoredInterfaces, which starts this apply

//go:build linux

package firewallvpp

import (
	"testing"

	"go.fd.io/govpp/binapi/interface_types"
)

// VALIDATES: R-5 "Ze puts back everything it had configured": the apply that
// follows a VPP restart creates the ACL again and binds it to the interface
// under its new index.
// PREVENTS: a replace sent for an ACL index of the old process, which the new
// one refuses, and an interface that forwards unfiltered.
func TestApplyAfterAVPPRestartCreatesAndBindsAgain(t *testing.T) {
	const ifaceAfter = interface_types.InterfaceIndex(9)

	b := newOpsBackend()
	before := newFakeOps(map[string]interface_types.InterfaceIndex{"eth0": 5})
	before.nextIdx = 40
	if err := applyWithOpsLocked(b, before, oneChainTable()); err != nil {
		t.Fatalf("apply before the restart: %v", err)
	}
	oldIndex, ok := b.aclIndexes["ze/wan/input"]
	if !ok {
		t.Fatal("the first apply recorded no ACL index")
	}

	after := newFakeOps(map[string]interface_types.InterfaceIndex{"eth0": ifaceAfter})
	if err := applyWithOpsLocked(b, after, oneChainTable()); err != nil {
		t.Fatalf("apply after the restart: %v", err)
	}
	if len(after.existingACL) != 1 {
		t.Fatalf("the restarted VPP holds %d ACL(s), want 1, calls: %v", len(after.existingACL), after.calls)
	}
	newIndex := after.existingACL[0].Index
	if newIndex == oldIndex {
		t.Fatalf("the test gave both processes ACL index %d, so it proves nothing", oldIndex)
	}
	if got := b.aclIndexes["ze/wan/input"]; got != newIndex {
		t.Errorf("the backend remembers ACL index %d, want %d", got, newIndex)
	}
	assertACLBinding(t, after, ifaceAfter, 1, []uint32{newIndex})
}
