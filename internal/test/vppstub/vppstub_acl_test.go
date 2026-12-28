// Design: docs/functional-tests.md -- VPP stub ACL, VLAN subif, and IPIP tunnel readback.

package vppstub

import (
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.fd.io/govpp/api"
	govppacl "go.fd.io/govpp/binapi/acl"
	"go.fd.io/govpp/binapi/acl_types"
	"go.fd.io/govpp/binapi/classify"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/ipip"
	"go.fd.io/govpp/binapi/memclnt"
	"go.fd.io/govpp/binapi/nat44_ed"
)

// VALIDATES: all five VPP stub ACL messages (acl_add_replace, acl_del,
// acl_dump, acl_interface_set_acl_list, acl_interface_list_dump) preserve
// state, terminate dumps with control_ping_reply, and write structured JSONL
// log fields.
// PREVENTS: a VPP firewall functional test reading empty or inconsistent ACL
// state or missing log fields used to assert link-up ordering.
func TestVPPStubACLRoundTripAndLogging(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "stub.jsonl")
	state, err := newVPPStubState(logPath, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { state.log.Close() }) //nolint:errcheck // test owns the log

	swIdx := vppStubNativeCreate(t, state)
	rule := acl_types.ACLRule{
		IsPermit:               acl_types.ACL_ACTION_API_PERMIT,
		Proto:                  ip_types.IP_API_PROTO_TCP,
		DstportOrIcmpcodeFirst: 22,
		DstportOrIcmpcodeLast:  22,
	}

	// Add a new ACL (~0 allocates index 0).
	frames, err := vppStubNativeExchange(t, state, vppStubNativeRequest{
		message: &govppacl.ACLAddReplace{ACLIndex: ^uint32(0), Tag: "ze/ze_edge/in", R: []acl_types.ACLRule{rule}},
		context: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	var addReply govppacl.ACLAddReplaceReply
	if err := addReply.Unmarshal(frames[0].body); err != nil {
		t.Fatal(err)
	}
	if addReply.Retval != 0 || addReply.ACLIndex != 0 {
		t.Fatalf("add reply = %+v, want index=0 retval=0", addReply)
	}

	// Replace ACL 0 in place with 2 rules.
	frames, err = vppStubNativeExchange(t, state, vppStubNativeRequest{
		message: &govppacl.ACLAddReplace{ACLIndex: 0, Tag: "ze/ze_edge/in", R: []acl_types.ACLRule{rule, rule}},
		context: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := addReply.Unmarshal(frames[0].body); err != nil {
		t.Fatal(err)
	}
	if addReply.Retval != 0 || addReply.ACLIndex != 0 {
		t.Fatalf("replace reply = %+v, want index=0 retval=0", addReply)
	}

	// Dump all ACLs followed by control_ping.
	frames, err = vppStubNativeExchange(t, state,
		vppStubNativeRequest{message: &govppacl.ACLDump{ACLIndex: ^uint32(0)}, context: 3},
		vppStubNativeRequest{message: &memclnt.ControlPing{}, context: 4},
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 2 || frames[0].name != "acl_details" || frames[1].name != "control_ping_reply" {
		t.Fatalf("acl_dump frames = %+v, want [acl_details, control_ping_reply]", frames)
	}
	var details govppacl.ACLDetails
	if err := details.Unmarshal(frames[0].body); err != nil {
		t.Fatal(err)
	}
	if details.ACLIndex != 0 || strings.TrimRight(details.Tag, "\x00") != "ze/ze_edge/in" || len(details.R) != 2 {
		t.Fatalf("acl_details = %+v, want index=0 tag=ze/ze_edge/in len(R)=2", details)
	}

	// Bind ACL 0 to the interface and read it back via acl_interface_list_dump.
	frames, err = vppStubNativeExchange(t, state, vppStubNativeRequest{
		message: &govppacl.ACLInterfaceSetACLList{SwIfIndex: swIdx, Count: 1, NInput: 1, Acls: []uint32{0}},
		context: 5,
	})
	if err != nil {
		t.Fatal(err)
	}
	var setReply govppacl.ACLInterfaceSetACLListReply
	if err := setReply.Unmarshal(frames[0].body); err != nil {
		t.Fatal(err)
	}
	if setReply.Retval != 0 {
		t.Fatalf("set list retval = %d, want 0", setReply.Retval)
	}

	frames, err = vppStubNativeExchange(t, state,
		vppStubNativeRequest{message: &govppacl.ACLInterfaceListDump{SwIfIndex: swIdx}, context: 6},
		vppStubNativeRequest{message: &memclnt.ControlPing{}, context: 7},
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 2 || frames[0].name != "acl_interface_list_details" || frames[1].name != "control_ping_reply" {
		t.Fatalf("acl_interface_list_dump frames = %+v", frames)
	}
	var listDetails govppacl.ACLInterfaceListDetails
	if err := listDetails.Unmarshal(frames[0].body); err != nil {
		t.Fatal(err)
	}
	if listDetails.SwIfIndex != swIdx || listDetails.NInput != 1 || !slices.Equal(listDetails.Acls, []uint32{0}) {
		t.Fatalf("acl_interface_list_details = %+v, want sw_if_index=%d n_input=1 acls=[0]", listDetails, swIdx)
	}

	// Unbind and delete ACL 0.
	frames, err = vppStubNativeExchange(t, state,
		vppStubNativeRequest{message: &govppacl.ACLInterfaceSetACLList{SwIfIndex: swIdx, Count: 0, NInput: 0}, context: 8},
		vppStubNativeRequest{message: &govppacl.ACLDel{ACLIndex: 0}, context: 9},
	)
	if err != nil {
		t.Fatal(err)
	}
	var delReply govppacl.ACLDelReply
	if err := delReply.Unmarshal(frames[1].body); err != nil {
		t.Fatal(err)
	}
	if delReply.Retval != 0 {
		t.Fatalf("acl_del retval = %d, want 0", delReply.Retval)
	}
	if got := len(state.acls.snapshotACLs(^uint32(0))); got != 0 {
		t.Fatalf("remaining ACLs = %d, want 0", got)
	}

	// Verify structured JSONL fields logged for acl_add_replace and acl_interface_set_acl_list.
	raw, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	var sawAdd, sawSet bool
	for line := range strings.SplitSeq(strings.TrimSpace(string(raw)), "\n") {
		var entry struct {
			Msg    string         `json:"msg"`
			Fields map[string]any `json:"fields"`
		}
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("unmarshal log line %q: %v", line, err)
		}
		if entry.Msg == "acl_add_replace" && entry.Fields["tag"] == "ze/ze_edge/in" && entry.Fields["rule_count"] == float64(2) {
			sawAdd = true
		}
		if entry.Msg == "acl_interface_set_acl_list" && entry.Fields["n_input"] == float64(1) {
			sawSet = true
		}
	}
	if !sawAdd || !sawSet {
		t.Fatalf("missing expected ACL log fields (sawAdd=%v sawSet=%v):\n%s", sawAdd, sawSet, string(raw))
	}
}

// VALIDATES: deleting an interface clears its ACL bindings, and malformed ACL
// bodies or invalid indexes are rejected cleanly without mutating state.
// PREVENTS: a reused sw_if_index inheriting stale ACL bindings or a truncated
// ACL request panicking the stub.
func TestVPPStubACLEdgeCasesAndInterfaceDeleteCleanup(t *testing.T) {
	state := vppStubReadbackState(t)
	swIdx := vppStubNativeCreate(t, state)

	// Add ACL 0 and bind it to swIdx.
	frames, err := vppStubNativeExchange(t, state,
		vppStubNativeRequest{message: &govppacl.ACLAddReplace{ACLIndex: ^uint32(0), Tag: "ze/ze_edge/in"}, context: 1},
		vppStubNativeRequest{message: &govppacl.ACLInterfaceSetACLList{SwIfIndex: swIdx, Count: 1, NInput: 1, Acls: []uint32{0}}, context: 2},
	)
	if err != nil || len(frames) != 2 {
		t.Fatalf("setup failed: frames=%d err=%v", len(frames), err)
	}

	// Delete the loopback; ACL binding on swIdx must disappear.
	vppStubReadbackCall(t, state, &interfaces.DeleteLoopback{SwIfIndex: swIdx})
	if got := len(state.acls.snapshotBindings(swIdx)); got != 0 {
		t.Fatalf("bindings after DeleteLoopback = %d, want 0", got)
	}

	// Binding on absent interface returns INVALID_SW_IF_INDEX.
	frames, err = vppStubNativeExchange(t, state, vppStubNativeRequest{
		message: &govppacl.ACLInterfaceSetACLList{SwIfIndex: swIdx + 99, Count: 1, NInput: 1, Acls: []uint32{0}},
		context: 3,
	})
	if err != nil {
		t.Fatal(err)
	}
	var setReply govppacl.ACLInterfaceSetACLListReply
	if err := setReply.Unmarshal(frames[0].body); err != nil {
		t.Fatal(err)
	}
	if setReply.Retval != int32(api.INVALID_SW_IF_INDEX) {
		t.Fatalf("absent interface retval = %d, want %d", setReply.Retval, api.INVALID_SW_IF_INDEX)
	}

	// Truncated acl_add_replace (advertises 2 rules with 0 rule bytes) returns error.
	shortAdd := make([]byte, vppStubACLAddReplaceHeaderSize)
	binary.BigEndian.PutUint32(shortAdd[0:4], ^uint32(0))
	binary.BigEndian.PutUint32(shortAdd[68:72], 2)
	if _, err := vppStubNativeExchange(t, state, vppStubNativeRequest{
		message: &govppacl.ACLAddReplace{},
		context: 4,
		body:    shortAdd,
	}); err == nil {
		t.Fatal("truncated acl_add_replace body was accepted")
	}
}

// VALIDATES: the VPP stub supports VLAN sub-interfaces (including refusing
// admin-up while the parent is down), IPIP tunnels (add, dump, delete), and
// classify_table_ids replies used by firewallvpp.
// PREVENTS: Phase 1b/3 VPP firewall tests failing on missing VLAN, IPIP, or
// classify_table_ids wire handling.
func TestVPPStubVLANSubifIPIPAndClassifyTableIDs(t *testing.T) {
	state := vppStubReadbackState(t)
	parentIdx := vppStubNativeCreate(t, state)

	// Create VLAN 100 on parent.
	var vlanReply interfaces.CreateVlanSubifReply
	vppStubReadbackDecode(t, vppStubReadbackCall(t, state, &interfaces.CreateVlanSubif{SwIfIndex: parentIdx, VlanID: 100}), &vlanReply)
	if vlanReply.SwIfIndex == 0 {
		t.Fatal("CreateVlanSubif returned index 0")
	}

	// Raising VLAN while parent is down must be refused.
	frames, err := vppStubNativeExchange(t, state, vppStubNativeRequest{
		message: &interfaces.SwInterfaceSetFlags{SwIfIndex: vlanReply.SwIfIndex, Flags: interface_types.IF_STATUS_API_FLAG_ADMIN_UP},
		context: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	var flagsReply interfaces.SwInterfaceSetFlagsReply
	if err := flagsReply.Unmarshal(frames[0].body); err != nil {
		t.Fatal(err)
	}
	if flagsReply.Retval == 0 {
		t.Fatal("VLAN went up while parent was down")
	}

	// Raise parent, then VLAN succeeds.
	vppStubReadbackCall(t, state, &interfaces.SwInterfaceSetFlags{SwIfIndex: parentIdx, Flags: interface_types.IF_STATUS_API_FLAG_ADMIN_UP})
	vppStubReadbackCall(t, state, &interfaces.SwInterfaceSetFlags{SwIfIndex: vlanReply.SwIfIndex, Flags: interface_types.IF_STATUS_API_FLAG_ADMIN_UP})
	vppStubReadbackCall(t, state, &interfaces.DeleteSubif{SwIfIndex: vlanReply.SwIfIndex})

	// IPIP tunnel add, dump, delete.
	var src, dst ip_types.Address
	src.Af = ip_types.ADDRESS_IP4
	src.Un.SetIP4(ip_types.IP4Address{192, 0, 2, 1})
	dst.Af = ip_types.ADDRESS_IP4
	dst.Un.SetIP4(ip_types.IP4Address{198, 51, 100, 1})
	var tunReply ipip.IpipAddTunnelReply
	vppStubReadbackDecode(t, vppStubReadbackCall(t, state, &ipip.IpipAddTunnel{
		Tunnel: ipip.IpipTunnel{Instance: ^uint32(0), Src: src, Dst: dst},
	}), &tunReply)
	frames, err = vppStubNativeExchange(t, state,
		vppStubNativeRequest{message: &ipip.IpipTunnelDump{SwIfIndex: tunReply.SwIfIndex}, context: 11},
		vppStubNativeRequest{message: &memclnt.ControlPing{}, context: 12},
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 2 || frames[0].name != "ipip_tunnel_details" {
		t.Fatalf("ipip_tunnel_dump frames = %+v, want [ipip_tunnel_details, control_ping_reply]", frames)
	}
	vppStubReadbackCall(t, state, &ipip.IpipDelTunnel{SwIfIndex: tunReply.SwIfIndex})

	// classify_table_ids returns a valid 8-byte ClassifyTableIdsReply.
	frames, err = vppStubNativeExchange(t, state, vppStubNativeRequest{
		message: &classify.ClassifyTableIds{},
		context: 13,
	})
	if err != nil {
		t.Fatal(err)
	}
	var idsReply classify.ClassifyTableIdsReply
	if err := idsReply.Unmarshal(frames[0].body); err != nil {
		t.Fatalf("unmarshal ClassifyTableIdsReply: %v", err)
	}
	if idsReply.Retval != 0 || idsReply.Count != 0 {
		t.Fatalf("ClassifyTableIdsReply = %+v, want retval=0 count=0", idsReply)
	}
}

// VALIDATES: unhandled requests whose GoVPP reply is wider than 4 bytes (such
// as nat44_show_running_config_reply) return a full zero-valued reply that
// GoVPP decodes without panicking.
// PREVENTS: firewall-vpp startup crashing inside Nat44ShowRunningConfig against
// the VPP stub.
func TestVPPStubUnhandledWideReplyDecodesCleanly(t *testing.T) {
	state := vppStubReadbackState(t)
	frames, err := vppStubNativeExchange(t, state, vppStubNativeRequest{
		message: &nat44_ed.Nat44ShowRunningConfig{},
		context: 21,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 1 || frames[0].name != "nat44_show_running_config_reply" {
		t.Fatalf("frames = %+v, want single nat44_show_running_config_reply", frames)
	}
	var reply nat44_ed.Nat44ShowRunningConfigReply
	if err := reply.Unmarshal(frames[0].body); err != nil {
		t.Fatalf("unmarshal Nat44ShowRunningConfigReply: %v", err)
	}
	if reply.Retval != 0 {
		t.Fatalf("Nat44ShowRunningConfigReply.Retval = %d, want 0", reply.Retval)
	}
}
