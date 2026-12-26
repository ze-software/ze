package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.fd.io/govpp/api"
	govppacl "go.fd.io/govpp/binapi/acl"
	"go.fd.io/govpp/binapi/ip"
	"go.fd.io/govpp/binapi/memclnt"
)

// VALIDATES: a request named by --inject gets no reply while its file exists,
// a ping of the same connection is answered, and the request is answered again
// once the file is gone.
// PREVENTS: a silent stub that also stops answering pings, which GoVPP reads as
// a lost connection and not as a missing answer.
func TestVPPStubInjectWithholdsOneReplyWhileItsFileExists(t *testing.T) {
	const message = "ip_route_add_del_v2"
	logPath := filepath.Join(t.TempDir(), "stub.jsonl")
	silentPath := filepath.Join(t.TempDir(), "silent")
	state, err := newVPPStubState(logPath, false)
	if err != nil {
		t.Fatalf("new stub state: %v", err)
	}
	defer state.log.Close() //nolint:errcheck // test cleanup
	state.silent = vppStubSilence{}
	if err := state.silent.add(message + ":no-reply:while=" + silentPath); err != nil {
		t.Fatalf("read the injection: %v", err)
	}
	if err := state.silent.check(state.messages); err != nil {
		t.Fatalf("check the injection: %v", err)
	}
	if err := os.WriteFile(silentPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	requests := []vppStubNativeRequest{
		{message: &ip.IPRouteAddDelV2{IsAdd: true}, context: 7},
		{message: &memclnt.ControlPing{}, context: 8},
	}

	frames, err := vppStubNativeExchange(t, state, requests...)
	if err != nil {
		t.Fatalf("exchange while silent: %v", err)
	}
	if len(frames) != 1 || frames[0].name != "control_ping_reply" || frames[0].context != 8 {
		t.Fatalf("replies while silent = %+v, want the ping reply alone", frames)
	}
	raw, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	first, _, _ := strings.Cut(string(raw), "\n")
	if !strings.Contains(first, message) || !strings.Contains(first, `"withheld":true`) {
		t.Fatalf("first log line = %s, want %s withheld", first, message)
	}

	if err := os.Remove(silentPath); err != nil {
		t.Fatal(err)
	}
	frames, err = vppStubNativeExchange(t, state, requests...)
	if err != nil {
		t.Fatalf("exchange after the file is gone: %v", err)
	}
	if len(frames) != 2 || frames[0].name != message+"_reply" || frames[0].context != 7 {
		t.Fatalf("replies after the file is gone = %+v, want the route reply, then the ping reply", frames)
	}
}

// VALIDATES: an injection the stub cannot make is refused, so no test runs
// against a stub that answers everything.
// PREVENTS: a misspelled message name that makes a wedge test pass on a healthy
// stub.
func TestVPPStubInjectRefusesWhatItCannotMake(t *testing.T) {
	for _, value := range []string{
		"",
		"ip_route_add_del",
		":no-reply:while=/x",
		"ip_route_add_del:no-reply",
		"ip_route_add_del:no-reply:while=",
		"ip_route_add_del:no-reply:after=2",
		"ip_route_add_del:retval=-1:while=/x",
	} {
		if err := (vppStubSilence{}).add(value); err == nil {
			t.Errorf("--inject %q was accepted", value)
		}
	}
	twice := vppStubSilence{}
	if err := twice.add("ip_route_add_del:no-reply:while=/x"); err != nil {
		t.Fatal(err)
	}
	if err := twice.add("ip_route_add_del:no-reply:while=/y"); err == nil {
		t.Error("a message named twice was accepted")
	}

	state, err := newVPPStubState(filepath.Join(t.TempDir(), "stub.jsonl"), false)
	if err != nil {
		t.Fatalf("new stub state: %v", err)
	}
	defer state.log.Close() //nolint:errcheck // test cleanup
	for _, name := range []string{"ip_route_add_dell", "sw_interface_dump"} {
		if err := (vppStubSilence{name: {kind: vppStubFaultNoReply, path: "/x"}}).check(state.messages); err == nil {
			t.Errorf("%s was accepted, and the stub has no reply of it to withhold", name)
		}
		if err := (vppStubSilence{name: {kind: vppStubFaultRefuse, path: "/x"}}).check(state.messages); err == nil {
			t.Errorf("%s was accepted for refuse, and the stub has no reply of it", name)
		}
	}
	if err := twice.check(state.messages); err != nil {
		t.Errorf("ip_route_add_del was refused: %v", err)
	}
}

// VALIDATES: a silence file the stub cannot look up ends the exchange with an
// error.
// PREVENTS: an unreadable path that reads as "answer everything".
func TestVPPStubInjectReportsAFileItCannotLookUp(t *testing.T) {
	plain := filepath.Join(t.TempDir(), "plain")
	if err := os.WriteFile(plain, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	silence := vppStubSilence{"ip_route_add_del": {kind: vppStubFaultNoReply, path: filepath.Join(plain, "below-a-file")}}
	if fault, err := silence.active("ip_route_add_del"); err == nil {
		t.Fatalf("active = %v with no error, want an error", fault)
	}
}

// VALIDATES: --inject <message>:refuse:while=<path> returns a wire-accurate
// non-zero retval without mutating state while the file exists (including for
// acl_add_replace_reply whose Retval sits at byte 4), logs "refused":true, and
// succeeds again once the file is removed.
// PREVENTS: a refusal fault writing retval to byte 0 of acl_add_replace_reply
// (which would be decoded as ACLIndex=-1 and Retval=0, falsely succeeding).
func TestVPPStubInjectRefusesOneReplyWhileItsFileExists(t *testing.T) {
	const message = "acl_add_replace"
	logPath := filepath.Join(t.TempDir(), "stub.jsonl")
	refusePath := filepath.Join(t.TempDir(), "refuse")
	state, err := newVPPStubState(logPath, false)
	if err != nil {
		t.Fatalf("new stub state: %v", err)
	}
	defer state.log.Close() //nolint:errcheck // test cleanup
	state.silent = vppStubSilence{}
	if err := state.silent.add(message + ":refuse:while=" + refusePath); err != nil {
		t.Fatalf("add refuse injection: %v", err)
	}
	if err := state.silent.check(state.messages); err != nil {
		t.Fatalf("check refuse injection: %v", err)
	}
	if err := os.WriteFile(refusePath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	req := &govppacl.ACLAddReplace{ACLIndex: ^uint32(0), Tag: "ze/ze_edge/in"}

	frames, err := vppStubNativeExchange(t, state, vppStubNativeRequest{message: req, context: 11})
	if err != nil {
		t.Fatalf("exchange while refused: %v", err)
	}
	if len(frames) != 1 || frames[0].name != "acl_add_replace_reply" || frames[0].context != 11 {
		t.Fatalf("replies while refused = %+v, want one acl_add_replace_reply", frames)
	}
	var reply govppacl.ACLAddReplaceReply
	if err := reply.Unmarshal(frames[0].body); err != nil {
		t.Fatalf("unmarshal refused acl_add_replace_reply: %v", err)
	}
	if reply.Retval != int32(api.UNSPECIFIED) {
		t.Fatalf("refused retval = %d, want %d", reply.Retval, api.UNSPECIFIED)
	}
	if len(state.acls.snapshotACLs(^uint32(0))) != 0 {
		t.Fatal("refused acl_add_replace mutated ACL table")
	}
	raw, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	first, _, _ := strings.Cut(string(raw), "\n")
	if !strings.Contains(first, message) || !strings.Contains(first, `"refused":true`) {
		t.Fatalf("first log line = %s, want %s refused", first, message)
	}

	if err := os.Remove(refusePath); err != nil {
		t.Fatal(err)
	}
	frames, err = vppStubNativeExchange(t, state, vppStubNativeRequest{message: req, context: 12})
	if err != nil {
		t.Fatalf("exchange after refuse file removed: %v", err)
	}
	if len(frames) != 1 {
		t.Fatalf("replies after recovery = %d, want 1", len(frames))
	}
	var okReply govppacl.ACLAddReplaceReply
	if err := okReply.Unmarshal(frames[0].body); err != nil {
		t.Fatalf("unmarshal recovered reply: %v", err)
	}
	if okReply.Retval != 0 {
		t.Fatalf("recovered retval = %d, want 0", okReply.Retval)
	}
	if len(state.acls.snapshotACLs(^uint32(0))) != 1 {
		t.Fatal("recovered acl_add_replace did not store the ACL")
	}

	// refuse-once refuses one request and consumes its trigger file so the very
	// next request succeeds automatically (used for late-refusal fallback).
	oncePath := filepath.Join(t.TempDir(), "refuse-once")
	if err := os.WriteFile(oncePath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	state.silent = make(vppStubSilence)
	if err := state.silent.add(message + vppStubInjectRefuseOnce + oncePath); err != nil {
		t.Fatalf("add refuse-once injection: %v", err)
	}
	if err := state.silent.check(state.messages); err != nil {
		t.Fatalf("check refuse-once injection: %v", err)
	}
	frames, err = vppStubNativeExchange(t, state,
		vppStubNativeRequest{message: req, context: 13},
		vppStubNativeRequest{message: req, context: 14},
	)
	if err != nil {
		t.Fatalf("refuse-once exchange: %v", err)
	}
	if len(frames) != 2 {
		t.Fatalf("refuse-once frames = %d, want 2", len(frames))
	}
	var firstReply, secondReply govppacl.ACLAddReplaceReply
	if err := firstReply.Unmarshal(frames[0].body); err != nil {
		t.Fatal(err)
	}
	if err := secondReply.Unmarshal(frames[1].body); err != nil {
		t.Fatal(err)
	}
	if firstReply.Retval != int32(api.UNSPECIFIED) {
		t.Fatalf("refuse-once first retval = %d, want %d", firstReply.Retval, api.UNSPECIFIED)
	}
	if secondReply.Retval != 0 {
		t.Fatalf("refuse-once second retval = %d, want 0", secondReply.Retval)
	}
}
