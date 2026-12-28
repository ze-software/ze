// Design: docs/functional-tests.md -- VPP stub SRv6 policy, steering, and IP table readback.

package vppstub

import (
	"encoding/json"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/ip"
	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/memclnt"
	"go.fd.io/govpp/binapi/sr"
	"go.fd.io/govpp/binapi/sr_types"
)

const (
	testSRv6MsgPolicyAdd   = "sr_policy_add"
	testSRv6MsgPolicyDel   = "sr_policy_del"
	testSRv6MsgSteering    = "sr_steering_add_del"
	testSRv6MsgPingReply   = "control_ping_reply"
	testSRv6BSID1          = "2001:db8:96::1"
	testSRv6BSID2          = "2001:db8:96::2"
	testSRv6BSIDMissing    = "2001:db8:96::99"
	testSRv6SID1           = "2001:db8:95::a"
	testSRv6SID2           = "2001:db8:95::b"
	testSRv6PrefixV4       = "192.0.2.0/24"
	testSRv6PrefixV6       = "2001:db8:200::/48"
	testSRv6BSIDUnusedPool = "2001:db8:96::3"
)

type vppStubSRv6LogEntry struct {
	Msg    string         `json:"msg"`
	Fields map[string]any `json:"fields"`
}

func vppStubTestIP6(addr string) ip_types.IP6Address {
	return ip_types.IP6Address(netip.MustParseAddr(addr).As16())
}

func vppStubTestPolicyAdd(bsid, sid string, fibTable uint32) *sr.SrPolicyAdd {
	req := &sr.SrPolicyAdd{
		BsidAddr: vppStubTestIP6(bsid),
		Weight:   1,
		IsEncap:  true,
		FibTable: fibTable,
		Sids:     sr.Srv6SidList{NumSids: 1, Weight: 1},
	}
	req.Sids.Sids[0] = vppStubTestIP6(sid)
	return req
}

func vppStubTestSteer(
	bsid, prefix string,
	tableID uint32,
	trafficType sr_types.SrSteer,
	isDel bool,
) *sr.SrSteeringAddDel {
	req := &sr.SrSteeringAddDel{
		IsDel:       isDel,
		TableID:     tableID,
		Prefix:      vppStubPrefixToAPI(netip.MustParsePrefix(prefix)),
		TrafficType: trafficType,
	}
	if bsid != "" {
		req.BsidAddr = vppStubTestIP6(bsid)
	}
	return req
}

func vppStubExchangeReply[T any, PT interface {
	*T
	api.Message
	Unmarshal([]byte) error
}](t *testing.T, state *vppStubState, req api.Message, ctx uint32) T {
	t.Helper()
	frames, err := vppStubNativeExchange(t, state, vppStubNativeRequest{message: req, context: ctx})
	if err != nil {
		t.Fatalf("%s exchange failed: %v", req.GetMessageName(), err)
	}
	if len(frames) != 1 {
		t.Fatalf("%s frames = %d, want 1", req.GetMessageName(), len(frames))
	}
	wantName := req.GetMessageName() + "_reply"
	if frames[0].name != wantName {
		t.Fatalf("%s reply = %s, want %s", req.GetMessageName(), frames[0].name, wantName)
	}
	var out T
	if err := PT(&out).Unmarshal(frames[0].body); err != nil {
		t.Fatalf("unmarshal %s: %v", wantName, err)
	}
	return out
}

// VALIDATES: VPP stub SRv6 policy, steering, and IP table handlers preserve
// state, enforce VPP error codes (-2, -12, -13), stream deterministic sorted
// dump replies before control_ping_reply, and log ordered JSONL request fields.
// PREVENTS: fib-vpp functional tests encountering missing ip_table_dump tables,
// unsorted dumps, broken policy-refcount checks, or missing SRv6 audit fields.
func TestVPPStubSRv6PolicySteeringAndDump(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "stub.jsonl")
	state, err := newVPPStubState(logPath, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { state.log.Close() }) //nolint:errcheck // test owns the log

	// Default ip_table_dump returns IPv4 table 0 and IPv6 table 0 before ping.
	frames, err := vppStubNativeExchange(t, state,
		vppStubNativeRequest{message: &ip.IPTableDump{}, context: 1},
		vppStubNativeRequest{message: &memclnt.ControlPing{}, context: 2},
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 3 {
		t.Fatalf("default ip_table_dump frames = %d, want 3", len(frames))
	}
	if frames[2].name != testSRv6MsgPingReply {
		t.Fatalf("trailing frame = %s, want %s", frames[2].name, testSRv6MsgPingReply)
	}
	var table0V4, table0V6 ip.IPTableDetails
	if err := table0V4.Unmarshal(frames[0].body); err != nil {
		t.Fatal(err)
	}
	if err := table0V6.Unmarshal(frames[1].body); err != nil {
		t.Fatal(err)
	}
	if table0V4.Table.TableID != 0 || table0V4.Table.IsIP6 {
		t.Fatalf("first default table = %+v, want IPv4 table 0", table0V4.Table)
	}
	if table0V6.Table.TableID != 0 || !table0V6.Table.IsIP6 {
		t.Fatalf("second default table = %+v, want IPv6 table 0", table0V6.Table)
	}

	// Add IPv4 table 1000 via ip_table_add_del and verify ip_table_dump includes it.
	addTableReply := vppStubExchangeReply[ip.IPTableAddDelReply](t, state, &ip.IPTableAddDel{
		IsAdd: true,
		Table: ip.IPTable{TableID: 1000, IsIP6: false, Name: "tenant-1000"},
	}, 3)
	if addTableReply.Retval != 0 {
		t.Fatalf("ip_table_add_del retval = %d, want 0", addTableReply.Retval)
	}
	frames, err = vppStubNativeExchange(t, state,
		vppStubNativeRequest{message: &ip.IPTableDump{}, context: 4},
		vppStubNativeRequest{message: &memclnt.ControlPing{}, context: 5},
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 4 {
		t.Fatalf("ip_table_dump after add frames = %d, want 4", len(frames))
	}
	var addedTable ip.IPTableDetails
	if err := addedTable.Unmarshal(frames[1].body); err != nil {
		t.Fatal(err)
	}
	if addedTable.Table.TableID != 1000 || addedTable.Table.IsIP6 {
		t.Fatalf("sorted second table = %+v, want IPv4 table 1000", addedTable.Table)
	}

	// sr_policy_add: add ::2 before ::1 to verify deterministic sorted dump.
	polReply := vppStubExchangeReply[sr.SrPolicyAddReply](t, state, vppStubTestPolicyAdd(testSRv6BSID2, testSRv6SID2, 0), 10)
	if polReply.Retval != 0 {
		t.Fatalf("sr_policy_add(%s) retval = %d, want 0", testSRv6BSID2, polReply.Retval)
	}
	polReply = vppStubExchangeReply[sr.SrPolicyAddReply](t, state, vppStubTestPolicyAdd(testSRv6BSID1, testSRv6SID1, 0), 11)
	if polReply.Retval != 0 {
		t.Fatalf("sr_policy_add(%s) retval = %d, want 0", testSRv6BSID1, polReply.Retval)
	}
	// Duplicate BSID returns -12.
	polReply = vppStubExchangeReply[sr.SrPolicyAddReply](t, state, vppStubTestPolicyAdd(testSRv6BSID1, testSRv6SID1, 0), 12)
	if polReply.Retval != -12 {
		t.Fatalf("duplicate sr_policy_add retval = %d, want -12", polReply.Retval)
	}
	// Missing IPv6 FibTable returns -13.
	polReply = vppStubExchangeReply[sr.SrPolicyAddReply](t, state, vppStubTestPolicyAdd(testSRv6BSIDUnusedPool, testSRv6SID1, 2000), 13)
	if polReply.Retval != -13 {
		t.Fatalf("missing-table sr_policy_add retval = %d, want -13", polReply.Retval)
	}

	// sr_steering_add_del: missing policy -> -2, missing table -> -13, success, replace.
	steerReply := vppStubExchangeReply[sr.SrSteeringAddDelReply](t, state,
		vppStubTestSteer(testSRv6BSIDMissing, testSRv6PrefixV4, 0, sr_types.SR_STEER_API_IPV4, false), 20)
	if steerReply.Retval != -2 {
		t.Fatalf("missing-policy steer retval = %d, want -2", steerReply.Retval)
	}
	steerReply = vppStubExchangeReply[sr.SrSteeringAddDelReply](t, state,
		vppStubTestSteer(testSRv6BSID1, testSRv6PrefixV4, 2000, sr_types.SR_STEER_API_IPV4, false), 21)
	if steerReply.Retval != -13 {
		t.Fatalf("missing-table steer retval = %d, want -13", steerReply.Retval)
	}
	steerReply = vppStubExchangeReply[sr.SrSteeringAddDelReply](t, state,
		vppStubTestSteer(testSRv6BSID1, testSRv6PrefixV4, 0, sr_types.SR_STEER_API_IPV4, false), 22)
	if steerReply.Retval != 0 {
		t.Fatalf("ipv4 steer add retval = %d, want 0", steerReply.Retval)
	}
	steerReply = vppStubExchangeReply[sr.SrSteeringAddDelReply](t, state,
		vppStubTestSteer(testSRv6BSID2, testSRv6PrefixV6, 0, sr_types.SR_STEER_API_IPV6, false), 23)
	if steerReply.Retval != 0 {
		t.Fatalf("ipv6 steer add retval = %d, want 0", steerReply.Retval)
	}
	// Replace IPv4 steering in place from bsid1 to bsid2.
	steerReply = vppStubExchangeReply[sr.SrSteeringAddDelReply](t, state,
		vppStubTestSteer(testSRv6BSID2, testSRv6PrefixV4, 0, sr_types.SR_STEER_API_IPV4, false), 24)
	if steerReply.Retval != 0 {
		t.Fatalf("ipv4 steer replace retval = %d, want 0", steerReply.Retval)
	}

	// sr_policies_dump returns sorted policies before control_ping_reply.
	frames, err = vppStubNativeExchange(t, state,
		vppStubNativeRequest{message: &sr.SrPoliciesDump{}, context: 30},
		vppStubNativeRequest{message: &memclnt.ControlPing{}, context: 31},
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 3 || frames[0].name != "sr_policies_details" || frames[1].name != "sr_policies_details" || frames[2].name != testSRv6MsgPingReply {
		t.Fatalf("sr_policies_dump frames = %+v", frames)
	}
	var polA, polB sr.SrPoliciesDetails
	if err := polA.Unmarshal(frames[0].body); err != nil {
		t.Fatal(err)
	}
	if err := polB.Unmarshal(frames[1].body); err != nil {
		t.Fatal(err)
	}
	if polA.Bsid != vppStubTestIP6(testSRv6BSID1) || !polA.IsEncap || polA.FibTable != 0 || len(polA.SidLists) != 1 || polA.SidLists[0].Sids[0] != vppStubTestIP6(testSRv6SID1) {
		t.Fatalf("first policy detail = %+v, want bsid=%s sid=%s encap table=0", polA, testSRv6BSID1, testSRv6SID1)
	}
	if polB.Bsid != vppStubTestIP6(testSRv6BSID2) || !polB.IsEncap || polB.FibTable != 0 || len(polB.SidLists) != 1 || polB.SidLists[0].Sids[0] != vppStubTestIP6(testSRv6SID2) {
		t.Fatalf("second policy detail = %+v, want bsid=%s sid=%s encap table=0", polB, testSRv6BSID2, testSRv6SID2)
	}

	// sr_steering_pol_dump returns sorted steering entries reflecting the replacement.
	frames, err = vppStubNativeExchange(t, state,
		vppStubNativeRequest{message: &sr.SrSteeringPolDump{}, context: 32},
		vppStubNativeRequest{message: &memclnt.ControlPing{}, context: 33},
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 3 || frames[0].name != "sr_steering_pol_details" || frames[1].name != "sr_steering_pol_details" || frames[2].name != testSRv6MsgPingReply {
		t.Fatalf("sr_steering_pol_dump frames = %+v", frames)
	}
	var steerA, steerB sr.SrSteeringPolDetails
	if err := steerA.Unmarshal(frames[0].body); err != nil {
		t.Fatal(err)
	}
	if err := steerB.Unmarshal(frames[1].body); err != nil {
		t.Fatal(err)
	}
	if steerA.TrafficType != sr_types.SR_STEER_API_IPV4 || steerA.FibTable != 0 || steerA.Bsid != vppStubTestIP6(testSRv6BSID2) {
		t.Fatalf("first steering detail = %+v, want ipv4 table=0 bsid=%s", steerA, testSRv6BSID2)
	}
	if steerB.TrafficType != sr_types.SR_STEER_API_IPV6 || steerB.FibTable != 0 || steerB.Bsid != vppStubTestIP6(testSRv6BSID2) {
		t.Fatalf("second steering detail = %+v, want ipv6 table=0 bsid=%s", steerB, testSRv6BSID2)
	}

	// sr_policy_del: absent -> -2, busy while steered -> -12, unsteered -> 0.
	delPolReply := vppStubExchangeReply[sr.SrPolicyDelReply](t, state, &sr.SrPolicyDel{BsidAddr: vppStubTestIP6(testSRv6BSIDMissing)}, 40)
	if delPolReply.Retval != -2 {
		t.Fatalf("absent sr_policy_del retval = %d, want -2", delPolReply.Retval)
	}
	delPolReply = vppStubExchangeReply[sr.SrPolicyDelReply](t, state, &sr.SrPolicyDel{BsidAddr: vppStubTestIP6(testSRv6BSID2)}, 41)
	if delPolReply.Retval != -12 {
		t.Fatalf("steered sr_policy_del retval = %d, want -12", delPolReply.Retval)
	}
	delPolReply = vppStubExchangeReply[sr.SrPolicyDelReply](t, state, &sr.SrPolicyDel{BsidAddr: vppStubTestIP6(testSRv6BSID1)}, 42)
	if delPolReply.Retval != 0 {
		t.Fatalf("unsteered sr_policy_del(%s) retval = %d, want 0", testSRv6BSID1, delPolReply.Retval)
	}

	// Delete steering entries, then delete bsid2.
	steerReply = vppStubExchangeReply[sr.SrSteeringAddDelReply](t, state,
		vppStubTestSteer("", testSRv6PrefixV4, 0, sr_types.SR_STEER_API_IPV4, true), 50)
	if steerReply.Retval != 0 {
		t.Fatalf("ipv4 steer del retval = %d, want 0", steerReply.Retval)
	}
	steerReply = vppStubExchangeReply[sr.SrSteeringAddDelReply](t, state,
		vppStubTestSteer("", testSRv6PrefixV4, 0, sr_types.SR_STEER_API_IPV4, true), 51)
	if steerReply.Retval != -2 {
		t.Fatalf("missing ipv4 steer del retval = %d, want -2", steerReply.Retval)
	}
	steerReply = vppStubExchangeReply[sr.SrSteeringAddDelReply](t, state,
		vppStubTestSteer("", testSRv6PrefixV6, 0, sr_types.SR_STEER_API_IPV6, true), 52)
	if steerReply.Retval != 0 {
		t.Fatalf("ipv6 steer del retval = %d, want 0", steerReply.Retval)
	}
	delPolReply = vppStubExchangeReply[sr.SrPolicyDelReply](t, state, &sr.SrPolicyDel{BsidAddr: vppStubTestIP6(testSRv6BSID2)}, 53)
	if delPolReply.Retval != 0 {
		t.Fatalf("sr_policy_del(%s) after unsteer retval = %d, want 0", testSRv6BSID2, delPolReply.Retval)
	}

	// Both dumps are now empty (only control_ping_reply).
	for _, dumpReq := range []api.Message{&sr.SrPoliciesDump{}, &sr.SrSteeringPolDump{}} {
		frames, err = vppStubNativeExchange(t, state,
			vppStubNativeRequest{message: dumpReq, context: 60},
			vppStubNativeRequest{message: &memclnt.ControlPing{}, context: 61},
		)
		if err != nil {
			t.Fatal(err)
		}
		if len(frames) != 1 || frames[0].name != testSRv6MsgPingReply {
			t.Fatalf("empty %s frames = %+v, want [%s]", dumpReq.GetMessageName(), frames, testSRv6MsgPingReply)
		}
	}

	// Verify JSONL log records exact ordered SRv6 mutation entries and fields.
	entries := readVPPStubSRv6MutationLog(t, logPath)
	wantSequence := []struct {
		msg    string
		bsid   string
		retval float64
		isDel  *bool
		prefix string
		sids   []any
	}{
		{msg: testSRv6MsgPolicyAdd, bsid: testSRv6BSID2, retval: 0, sids: []any{testSRv6SID2}},
		{msg: testSRv6MsgPolicyAdd, bsid: testSRv6BSID1, retval: 0, sids: []any{testSRv6SID1}},
		{msg: testSRv6MsgPolicyAdd, bsid: testSRv6BSID1, retval: -12, sids: []any{testSRv6SID1}},
		{msg: testSRv6MsgPolicyAdd, bsid: testSRv6BSIDUnusedPool, retval: -13, sids: []any{testSRv6SID1}},
		{msg: testSRv6MsgSteering, bsid: testSRv6BSIDMissing, retval: -2, isDel: new(false), prefix: testSRv6PrefixV4},
		{msg: testSRv6MsgSteering, bsid: testSRv6BSID1, retval: -13, isDel: new(false), prefix: testSRv6PrefixV4},
		{msg: testSRv6MsgSteering, bsid: testSRv6BSID1, retval: 0, isDel: new(false), prefix: testSRv6PrefixV4},
		{msg: testSRv6MsgSteering, bsid: testSRv6BSID2, retval: 0, isDel: new(false), prefix: testSRv6PrefixV6},
		{msg: testSRv6MsgSteering, bsid: testSRv6BSID2, retval: 0, isDel: new(false), prefix: testSRv6PrefixV4},
		{msg: testSRv6MsgPolicyDel, bsid: testSRv6BSIDMissing, retval: -2},
		{msg: testSRv6MsgPolicyDel, bsid: testSRv6BSID2, retval: -12},
		{msg: testSRv6MsgPolicyDel, bsid: testSRv6BSID1, retval: 0},
		{msg: testSRv6MsgSteering, bsid: "::", retval: 0, isDel: new(true), prefix: testSRv6PrefixV4},
		{msg: testSRv6MsgSteering, bsid: "::", retval: -2, isDel: new(true), prefix: testSRv6PrefixV4},
		{msg: testSRv6MsgSteering, bsid: "::", retval: 0, isDel: new(true), prefix: testSRv6PrefixV6},
		{msg: testSRv6MsgPolicyDel, bsid: testSRv6BSID2, retval: 0},
	}
	if len(entries) != len(wantSequence) {
		t.Fatalf("SRv6 mutation log entries = %d, want %d: %+v", len(entries), len(wantSequence), entries)
	}
	for i, want := range wantSequence {
		got := entries[i]
		if got.Msg != want.msg {
			t.Fatalf("entry[%d].msg = %q, want %q", i, got.Msg, want.msg)
		}
		if got.Fields[vppStubFieldBSID] != want.bsid {
			t.Fatalf("entry[%d].bsid = %v, want %q", i, got.Fields[vppStubFieldBSID], want.bsid)
		}
		if got.Fields[vppStubFieldRetval] != want.retval {
			t.Fatalf("entry[%d].retval = %v, want %v", i, got.Fields[vppStubFieldRetval], want.retval)
		}
		if want.msg == testSRv6MsgPolicyAdd {
			if got.Fields["is_encap"] != true || got.Fields["weight"] != float64(1) {
				t.Fatalf("entry[%d] policy fields = %+v", i, got.Fields)
			}
			gotSIDs, ok := got.Fields["sids"].([]any)
			if !ok || !slices.Equal(gotSIDs, want.sids) {
				t.Fatalf("entry[%d].sids = %v, want %v", i, got.Fields["sids"], want.sids)
			}
		}
		if want.isDel != nil {
			if got.Fields["is_del"] != *want.isDel {
				t.Fatalf("entry[%d].is_del = %v, want %v", i, got.Fields["is_del"], *want.isDel)
			}
			if got.Fields[vppStubFieldPrefix] != want.prefix {
				t.Fatalf("entry[%d].prefix = %v, want %q", i, got.Fields[vppStubFieldPrefix], want.prefix)
			}
		}
	}
}

func readVPPStubSRv6MutationLog(t *testing.T, logPath string) []vppStubSRv6LogEntry {
	t.Helper()
	raw, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	var entries []vppStubSRv6LogEntry
	for line := range strings.SplitSeq(strings.TrimSpace(string(raw)), "\n") {
		var entry vppStubSRv6LogEntry
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("unmarshal log line %q: %v", line, err)
		}
		switch entry.Msg {
		case testSRv6MsgPolicyAdd, testSRv6MsgPolicyDel, testSRv6MsgSteering:
			entries = append(entries, entry)
		}
	}
	return entries
}

// VALIDATES: --inject fault hooks apply cleanly to SRv6 mutation messages
// without mutating stub state, and truncated SRv6 bodies return errors instead
// of panicking.
// PREVENTS: fault-injection tests for sr_policy_add / sr_steering_add_del
// failing silently or malformed frames crashing the stub.
func TestVPPStubSRv6FaultInjectionAndMalformedBodies(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "stub.jsonl")
	refusePath := filepath.Join(dir, "refuse-policy")
	silentPath := filepath.Join(dir, "silent-steer")

	state, err := newVPPStubState(logPath, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { state.log.Close() }) //nolint:errcheck // test owns the log
	state.silent = vppStubSilence{}
	if err := state.silent.add(testSRv6MsgPolicyAdd + ":refuse:while=" + refusePath); err != nil {
		t.Fatal(err)
	}
	if err := state.silent.add(testSRv6MsgSteering + ":no-reply:while=" + silentPath); err != nil {
		t.Fatal(err)
	}
	if err := state.silent.check(state.messages); err != nil {
		t.Fatalf("inject check failed for sr_* messages: %v", err)
	}

	if err := os.WriteFile(refusePath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	refused := vppStubExchangeReply[sr.SrPolicyAddReply](t, state,
		vppStubTestPolicyAdd(testSRv6BSID1, testSRv6SID1, 0), 1)
	if refused.Retval != int32(api.UNSPECIFIED) {
		t.Fatalf("injected sr_policy_add retval = %d, want %d", refused.Retval, api.UNSPECIFIED)
	}
	if got := len(state.srv6.snapshotPolicies()); got != 0 {
		t.Fatalf("refused sr_policy_add mutated policies: %d", got)
	}
	if err := os.Remove(refusePath); err != nil {
		t.Fatal(err)
	}
	added := vppStubExchangeReply[sr.SrPolicyAddReply](t, state,
		vppStubTestPolicyAdd(testSRv6BSID1, testSRv6SID1, 0), 2)
	if added.Retval != 0 {
		t.Fatalf("recovered sr_policy_add retval = %d, want 0", added.Retval)
	}

	if err := os.WriteFile(silentPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	frames, err := vppStubNativeExchange(t, state,
		vppStubNativeRequest{
			message: vppStubTestSteer(testSRv6BSID1, testSRv6PrefixV4, 0, sr_types.SR_STEER_API_IPV4, false),
			context: 3,
		},
		vppStubNativeRequest{message: &memclnt.ControlPing{}, context: 4},
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 1 || frames[0].name != testSRv6MsgPingReply || frames[0].context != 4 {
		t.Fatalf("silent sr_steering_add_del frames = %+v, want [%s]", frames, testSRv6MsgPingReply)
	}
	if got := len(state.srv6.snapshotSteerings()); got != 0 {
		t.Fatalf("silent sr_steering_add_del mutated steerings: %d", got)
	}
	if err := os.Remove(silentPath); err != nil {
		t.Fatal(err)
	}
	steered := vppStubExchangeReply[sr.SrSteeringAddDelReply](t, state,
		vppStubTestSteer(testSRv6BSID1, testSRv6PrefixV4, 0, sr_types.SR_STEER_API_IPV4, false), 5)
	if steered.Retval != 0 {
		t.Fatalf("recovered sr_steering_add_del retval = %d, want 0", steered.Retval)
	}
	if got := len(state.srv6.snapshotSteerings()); got != 1 {
		t.Fatalf("recovered sr_steering_add_del steerings = %d, want 1", got)
	}

	// Truncated bodies return errors without panicking.
	for _, tc := range []struct {
		name string
		msg  api.Message
	}{
		{testSRv6MsgPolicyAdd, &sr.SrPolicyAdd{}},
		{testSRv6MsgPolicyDel, &sr.SrPolicyDel{}},
		{testSRv6MsgSteering, &sr.SrSteeringAddDel{}},
		{"ip_table_add_del", &ip.IPTableAddDel{}},
	} {
		if _, err := vppStubNativeExchange(t, state, vppStubNativeRequest{
			message: tc.msg,
			context: 9,
			body:    []byte{1, 2, 3},
		}); err == nil {
			t.Errorf("truncated %s body was accepted", tc.name)
		}
	}
}
