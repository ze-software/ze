// Design: docs/functional-tests.md -- unit tests for VPP firewall link-hold stub log assertions
// Related: vpp_fixture_firewall_wait.go -- vppFWReadIfaceEvents and vppFWCountDownEvents
// Related: vpp_fixture_firewall_wait_log.go -- stub log parsers and ordering assertions

package fixture

import (
	"os"
	"path/filepath"
	"testing"
)

func vppFWTestEntry(msg string, fields map[string]any) plugin16VPPEntry {
	return plugin16VPPEntry{Message: msg, Fields: fields}
}

func vppFWTestCreateLoop(idx float64) plugin16VPPEntry {
	return vppFWTestEntry(vppMsgCreateLoopback, map[string]any{vppFieldSwIfIndex: idx})
}

func vppFWTestCreateVLAN(idx, parent float64) plugin16VPPEntry {
	return vppFWTestEntry(vppMsgCreateVLANSubif, map[string]any{
		vppFieldSwIfIndex:       idx,
		vppFieldParentSwIfIndex: parent,
	})
}

func vppFWTestCreateIPIP(idx float64) plugin16VPPEntry {
	return vppFWTestEntry(vppMsgIPIPAddTunnel, map[string]any{vppFieldSwIfIndex: idx})
}

func vppFWTestACLAdd(aclIdx, rules float64) plugin16VPPEntry {
	return vppFWTestEntry(vppMsgACLAddReplace, map[string]any{
		vppFieldACLIndex:  aclIdx,
		vppFieldRuleCount: rules,
	})
}

func vppFWTestACLBind(swIdx float64, acls ...any) plugin16VPPEntry {
	if acls == nil {
		acls = []any{}
	}
	return vppFWTestEntry(vppMsgACLSetList, map[string]any{
		vppFieldSwIfIndex: swIdx,
		vppFieldACLs:      acls,
	})
}

func vppFWTestSetFlags(swIdx float64) plugin16VPPEntry {
	return vppFWTestEntry(vppMsgSetFlags, map[string]any{
		vppFieldSwIfIndex: swIdx,
		vppFieldFlags:     float64(1),
	})
}

// VALIDATES: vppFWAssertACLBeforeAdminUp accepts strict bind-before-up ordering
// across loopback, VLAN, and IPIP tunnel interfaces, and rejects every early
// admin-up violation (unfiltered raise, empty bind, detach before raise,
// faulted bind, index reuse after delete, or missing bind/raise).
// PREVENTS: a VPP firewall wiring test passing vacuously when a link goes
// admin-up before its ACL is bound.
func TestVPPFWAssertACLBeforeAdminUp(t *testing.T) {
	valid := []plugin16VPPEntry{
		vppFWTestCreateLoop(1),
		vppFWTestCreateVLAN(2, 1),
		vppFWTestCreateIPIP(3),
		vppFWTestACLAdd(0, 2),
		vppFWTestACLBind(1, float64(0)),
		vppFWTestACLBind(2, float64(0)),
		vppFWTestACLBind(3, float64(0)),
		vppFWTestSetFlags(1),
		vppFWTestSetFlags(2),
		vppFWTestSetFlags(3),
	}
	if err := vppFWAssertACLBeforeAdminUp(valid); err != nil {
		t.Fatalf("expected valid ordering to pass, got: %v", err)
	}
	if err := vppFWAssertACLBeforeAdminUp(valid, 1, 2, 3); err != nil {
		t.Fatalf("expected valid ordering with explicit targets to pass, got: %v", err)
	}

	cases := []struct {
		name     string
		entries  []plugin16VPPEntry
		required []uint32
	}{
		{
			name:    "empty log",
			entries: nil,
		},
		{
			name: "admin-up before ACL bind",
			entries: []plugin16VPPEntry{
				vppFWTestCreateLoop(1),
				vppFWTestSetFlags(1),
				vppFWTestACLBind(1, float64(0)),
			},
		},
		{
			name: "empty ACL bind does not satisfy guard",
			entries: []plugin16VPPEntry{
				vppFWTestCreateLoop(1),
				vppFWTestACLBind(1),
				vppFWTestSetFlags(1),
			},
		},
		{
			name: "detached ACL before admin-up fails",
			entries: []plugin16VPPEntry{
				vppFWTestCreateLoop(1),
				vppFWTestACLBind(1, float64(0)),
				vppFWTestACLBind(1),
				vppFWTestSetFlags(1),
			},
		},
		{
			name: "faulted ACL bind ignored",
			entries: []plugin16VPPEntry{
				vppFWTestCreateLoop(1),
				vppFWTestEntry(vppMsgACLSetList, map[string]any{
					vppFieldSwIfIndex: float64(1),
					vppFieldACLs:      []any{float64(0)},
					vppFieldRefused:   true,
				}),
				vppFWTestSetFlags(1),
			},
		},
		{
			name: "reused sw_if_index after delete loses prior mark",
			entries: []plugin16VPPEntry{
				vppFWTestCreateLoop(1),
				vppFWTestACLBind(1, float64(0)),
				vppFWTestSetFlags(1),
				vppFWTestEntry(vppMsgDeleteLoopback, map[string]any{vppFieldSwIfIndex: float64(1)}),
				vppFWTestCreateLoop(1),
				vppFWTestSetFlags(1),
			},
		},
		{
			name: "bound but never raised",
			entries: []plugin16VPPEntry{
				vppFWTestCreateLoop(1),
				vppFWTestACLBind(1, float64(0)),
			},
		},
		{
			name: "required target missing",
			entries: []plugin16VPPEntry{
				vppFWTestCreateLoop(1),
				vppFWTestACLBind(1, float64(0)),
				vppFWTestSetFlags(1),
			},
			required: []uint32{1, 2},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := vppFWAssertACLBeforeAdminUp(tc.entries, tc.required...); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}
}

// VALIDATES: vppFWAssertParentUpBeforeVLAN enforces that every VLAN
// sub-interface goes admin-up strictly after its parent interface.
// PREVENTS: AC-17 ordering regressions passing unnoticed in the stub suite.
func TestVPPFWAssertParentUpBeforeVLAN(t *testing.T) {
	good := []plugin16VPPEntry{
		vppFWTestCreateLoop(1),
		vppFWTestCreateVLAN(2, 1),
		vppFWTestSetFlags(1),
		vppFWTestSetFlags(2),
	}
	if err := vppFWAssertParentUpBeforeVLAN(good); err != nil {
		t.Fatalf("expected parent-before-VLAN to pass, got: %v", err)
	}

	reversed := []plugin16VPPEntry{
		vppFWTestCreateLoop(1),
		vppFWTestCreateVLAN(2, 1),
		vppFWTestSetFlags(2),
		vppFWTestSetFlags(1),
	}
	if err := vppFWAssertParentUpBeforeVLAN(reversed); err == nil {
		t.Fatal("expected VLAN-before-parent to fail, got nil")
	}

	noVLAN := []plugin16VPPEntry{
		vppFWTestCreateLoop(1),
		vppFWTestSetFlags(1),
	}
	if err := vppFWAssertParentUpBeforeVLAN(noVLAN); err == nil {
		t.Fatal("expected log without VLAN to fail, got nil")
	}
}

// VALIDATES: vppFWAssertNoACLBind accepts immediate admin-up with zero ACL
// messages and fails if any ACL mutation appears or an interface stays down.
// PREVENTS: vpp-firewall-none-no-wait passing when ACL calls leak or links stay
// down without a VPP firewall.
func TestVPPFWAssertNoACLBind(t *testing.T) {
	good := []plugin16VPPEntry{
		vppFWTestCreateLoop(1),
		vppFWTestSetFlags(1),
	}
	if err := vppFWAssertNoACLBind(good); err != nil {
		t.Fatalf("expected no-firewall log to pass, got: %v", err)
	}

	withACL := []plugin16VPPEntry{
		vppFWTestCreateLoop(1),
		vppFWTestACLAdd(0, 1),
		vppFWTestSetFlags(1),
	}
	if err := vppFWAssertNoACLBind(withACL); err == nil {
		t.Fatal("expected unexpected acl_add_replace to fail, got nil")
	}

	neverUp := []plugin16VPPEntry{
		vppFWTestCreateLoop(1),
	}
	if err := vppFWAssertNoACLBind(neverUp); err == nil {
		t.Fatal("expected interface left down to fail, got nil")
	}
}

// VALIDATES: vppFWAssertDenyACLRemovedBeforeUp requires the waiting tunnel's
// deny ACL to be detached before admin-up and deleted via acl_del.
// PREVENTS: AC-9(b) leaving a deny ACL attached or orphaned on an external VPP
// after firewall removal.
func TestVPPFWAssertDenyACLRemovedBeforeUp(t *testing.T) {
	good := []plugin16VPPEntry{
		vppFWTestCreateIPIP(3),
		vppFWTestACLBind(3, float64(0)),
		vppFWTestACLBind(3),
		vppFWTestEntry(vppMsgACLDel, map[string]any{vppFieldACLIndex: float64(0)}),
		vppFWTestSetFlags(3),
	}
	if err := vppFWAssertDenyACLRemovedBeforeUp(good, 2, 3); err != nil {
		t.Fatalf("expected deny-ACL removal before up to pass, got: %v", err)
	}

	upBeforeDetach := []plugin16VPPEntry{
		vppFWTestSetFlags(3),
		vppFWTestACLBind(3),
		vppFWTestEntry(vppMsgACLDel, map[string]any{vppFieldACLIndex: float64(0)}),
	}
	if err := vppFWAssertDenyACLRemovedBeforeUp(upBeforeDetach, 0, 3); err == nil {
		t.Fatal("expected admin-up before deny-ACL detach to fail, got nil")
	}

	missingDel := []plugin16VPPEntry{
		vppFWTestACLBind(3),
		vppFWTestSetFlags(3),
	}
	if err := vppFWAssertDenyACLRemovedBeforeUp(missingDel, 0, 3); err == nil {
		t.Fatal("expected missing acl_del to fail, got nil")
	}

	malformedDetach := []plugin16VPPEntry{
		vppFWTestEntry(vppMsgACLSetList, map[string]any{vppFieldSwIfIndex: float64(3)}),
		vppFWTestEntry(vppMsgACLDel, map[string]any{vppFieldACLIndex: float64(0)}),
		vppFWTestSetFlags(3),
	}
	if err := vppFWAssertDenyACLRemovedBeforeUp(malformedDetach, 0, 3); err == nil {
		t.Fatal("expected malformed acl_interface_set_acl_list without acls field to fail, got nil")
	}
}

// VALIDATES: vppFWAssertNewACLBoundBeforeUp checks that the newly added rule
// set (higher rule_count) is bound to the new interface before admin-up.
// PREVENTS: AC-4 passing when the new link went up under the pre-commit ACL.
func TestVPPFWAssertNewACLBoundBeforeUp(t *testing.T) {
	good := []plugin16VPPEntry{
		vppFWTestCreateLoop(3),
		vppFWTestACLAdd(1, 3),
		vppFWTestACLBind(3, float64(1)),
		vppFWTestSetFlags(3),
	}
	if err := vppFWAssertNewACLBoundBeforeUp(good, 3, 2); err != nil {
		t.Fatalf("expected new ACL bound before up to pass, got: %v", err)
	}

	oldACLOnly := []plugin16VPPEntry{
		vppFWTestCreateLoop(3),
		vppFWTestACLBind(3, float64(0)),
		vppFWTestSetFlags(3),
		vppFWTestACLAdd(1, 3),
		vppFWTestACLBind(3, float64(1)),
	}
	if err := vppFWAssertNewACLBoundBeforeUp(oldACLOnly, 3, 2); err == nil {
		t.Fatal("expected admin-up under old ACL to fail AC-4 assertion, got nil")
	}
}

// VALIDATES: vppFWReadIfaceEvents and vppFWCountDownEvents decode observer
// JSONL records, handle missing files and trailing partial lines, and filter
// interface/down counts by interface name.
// PREVENTS: AC-20/AC-21 event assertions failing on polling races or miscounting
// unrelated interface events.
func TestVPPFWReadAndCountIfaceEvents(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "absent.jsonl")
	events, err := vppFWReadIfaceEvents(missing)
	if err != nil {
		t.Fatalf("missing event log should not error: %v", err)
	}
	if len(events) != 0 {
		t.Fatalf("missing event log returned %v, want empty", events)
	}

	logPath := filepath.Join(dir, "events.jsonl")
	content := "{\"event\":\"up\",\"name\":\"lo0\",\"index\":1}\n" +
		"{\"event\":\"down\",\"name\":\"lo0\",\"index\":1}\n" +
		"{\"event\":\"down\",\"name\":\"lo1\",\"index\":2}\n" +
		"{\"event\":\"half-written"
	if err := os.WriteFile(logPath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	events, err = vppFWReadIfaceEvents(logPath)
	if err != nil {
		t.Fatalf("read event log: %v", err)
	}
	if len(events) != 3 {
		t.Fatalf("got %d events, want 3: %v", len(events), events)
	}
	if got := vppFWCountDownEvents(events, "lo0"); got != 1 {
		t.Fatalf("down count for lo0 = %d, want 1", got)
	}
	if got := vppFWCountDownEvents(events, ""); got != 2 {
		t.Fatalf("total down count = %d, want 2", got)
	}
}

// TestVPPFWRigStopStubNilSafe proves stopStub handles nil receivers and nil
// stub handles cleanly without panicking during error-path cleanup.
func TestVPPFWRigStopStubNilSafe(t *testing.T) {
	var nilRig *vppFWRig
	nilRig.stopStub()
	(&vppFWRig{}).stopStub()
}
