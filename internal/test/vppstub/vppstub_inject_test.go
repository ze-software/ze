package vppstub

import (
	"bufio"
	"encoding/binary"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.fd.io/govpp/api"
	govppacl "go.fd.io/govpp/binapi/acl"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/ip"
	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/memclnt"
	"go.fd.io/govpp/binapi/vlib"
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
	if fault, _, err := silence.active("ip_route_add_del"); err == nil {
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

// VALIDATES: spec-finish-vpp-stub AC-8, AC-10 -- --strict exits nonzero when
// any request hits the fallback and nil when all requests hit explicit
// handlers, and --inject <msg>:retval=N:after=K succeeds for K calls before
// failing with retval N while rejecting out-of-range parameters.
func TestVPPStubStrictAndRetvalAfterInjection(t *testing.T) {
	// Boundary rejections for :retval=N:after=K and unknown modes.
	invalidSpecs := []string{
		"ip_route_add_del_v2:retval=-2147483649:after=0",
		"ip_route_add_del_v2:retval=2147483648:after=0",
		"ip_route_add_del_v2:retval=-1:after=-1",
		"ip_route_add_del_v2:retval=-1:after=99999999999999999999",
		"ip_route_add_del_v2:retval=:after=1",
		"ip_route_add_del_v2:bogus:while=/tmp/x",
		"",
	}
	for _, spec := range invalidSpecs {
		s := make(vppStubSilence)
		if err := s.add(spec); err == nil {
			t.Errorf("silence.add(%q) succeeded, want validation error", spec)
		}
	}

	// :retval=-1:after=1 allows 1 normal call and refuses call 2+ with -1.
	logPath := filepath.Join(t.TempDir(), "retval-after.jsonl")
	state, err := newVPPStubState(logPath, false)
	if err != nil {
		t.Fatalf("new stub state: %v", err)
	}
	defer state.log.Close() //nolint:errcheck // test cleanup
	state.silent = make(vppStubSilence)
	if err := state.silent.add("ip_route_add_del_v2:retval=-1:after=1"); err != nil {
		t.Fatalf("add retval-after rule: %v", err)
	}
	if err := state.silent.check(state.messages); err != nil {
		t.Fatalf("check retval-after rule: %v", err)
	}

	pfx1 := ip_types.Prefix{Address: ip_types.Address{Af: ip_types.ADDRESS_IP4}, Len: 24}
	pfx1.Address.Un.SetIP4(ip_types.IP4Address{10, 1, 0, 0})
	pfx2 := ip_types.Prefix{Address: ip_types.Address{Af: ip_types.ADDRESS_IP4}, Len: 24}
	pfx2.Address.Un.SetIP4(ip_types.IP4Address{10, 2, 0, 0})

	frames, err := vppStubNativeExchange(t, state,
		vppStubNativeRequest{message: &ip.IPRouteAddDelV2{IsAdd: true, Route: ip.IPRouteV2{Prefix: pfx1}}, context: 1},
		vppStubNativeRequest{message: &ip.IPRouteAddDelV2{IsAdd: true, Route: ip.IPRouteV2{Prefix: pfx2}}, context: 2},
		vppStubNativeRequest{message: &ip.IPRouteAddDelV2{IsAdd: true, Route: ip.IPRouteV2{Prefix: pfx2}}, context: 3},
	)
	if err != nil {
		t.Fatalf("retval-after exchange: %v", err)
	}
	if len(frames) != 3 {
		t.Fatalf("retval-after frames = %d, want 3", len(frames))
	}
	wantRetvals := []int32{0, -1, -1}
	for i, want := range wantRetvals {
		var reply ip.IPRouteAddDelV2Reply
		if err := reply.Unmarshal(frames[i].body); err != nil {
			t.Fatalf("unmarshal reply %d: %v", i, err)
		}
		if reply.Retval != want {
			t.Fatalf("reply %d retval = %d, want %d", i, reply.Retval, want)
		}
	}
	if got := len(state.routes.snapshotV2(ip.IPTable{}, 0)); got != 1 {
		t.Fatalf("stored routes = %d, want 1 (second and third were refused)", got)
	}

	// :no-reply:while=<path> leaves memclnt keepalive control_ping unaffected.
	whilePath := filepath.Join(t.TempDir(), "silence")
	if err := os.WriteFile(whilePath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	pingState, err := newVPPStubState(filepath.Join(t.TempDir(), "keepalive.jsonl"), false)
	if err != nil {
		t.Fatal(err)
	}
	defer pingState.log.Close() //nolint:errcheck // test cleanup
	pingState.silent = make(vppStubSilence)
	if err := pingState.silent.add("ip_route_add_del_v2:no-reply:while=" + whilePath); err != nil {
		t.Fatal(err)
	}
	pingFrames, err := vppStubNativeExchange(t, pingState,
		vppStubNativeRequest{message: &ip.IPRouteAddDelV2{IsAdd: true, Route: ip.IPRouteV2{Prefix: pfx1}}, context: 10},
		vppStubNativeRequest{message: &memclnt.ControlPing{}, context: 11},
	)
	if err != nil {
		t.Fatalf("keepalive exchange: %v", err)
	}
	if len(pingFrames) != 1 || pingFrames[0].name != "control_ping_reply" || pingFrames[0].context != 11 {
		t.Fatalf("keepalive frames = %+v, want single control_ping_reply", pingFrames)
	}

	// --strict fails when any request hits fallback and passes when all hit handlers.
	runStrictCase := func(msgName string, req interface {
		api.Message
		Marshal([]byte) ([]byte, error)
	}) error {
		sockDir, sErr := os.MkdirTemp("/tmp", "vs*")
		if sErr != nil {
			t.Fatal(sErr)
		}
		t.Cleanup(func() { _ = os.RemoveAll(sockDir) })
		sock := filepath.Join(sockDir, "s.sock")
		stubLog := filepath.Join(t.TempDir(), "strict.jsonl")
		errCh := make(chan error, 1)
		go func() {
			errCh <- runVPPStub(sock, stubLog, 1500*time.Millisecond, false, true, make(vppStubSilence), nil)
		}()
		var conn net.Conn
		for range 120 {
			select {
			case earlyErr := <-errCh:
				t.Fatalf("runVPPStub exited before socket dial: %v", earlyErr)
			default:
			}
			conn, err = (&net.Dialer{}).DialContext(t.Context(), "unix", sock)
			if err == nil {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if err != nil {
			t.Fatalf("dial %s: %v", sock, err)
		}
		stateInfo, infoErr := newVPPStubState(filepath.Join(t.TempDir(), "ref.jsonl"), false)
		if infoErr != nil {
			_ = conn.Close()
			t.Fatal(infoErr)
		}
		_ = stateInfo.log.Close()
		meta := stateInfo.messages[msgName]
		body, mErr := req.Marshal(nil)
		if mErr != nil {
			_ = conn.Close()
			t.Fatal(mErr)
		}
		frame := make([]byte, 10+len(body))
		binary.BigEndian.PutUint16(frame, meta.id)
		binary.BigEndian.PutUint32(frame[6:10], 99)
		copy(frame[10:], body)
		if wErr := writeVPPFrame(conn, frame); wErr != nil {
			_ = conn.Close()
			t.Fatal(wErr)
		}
		if _, rErr := readVPPFrame(bufio.NewReader(conn)); rErr != nil {
			_ = conn.Close()
			t.Fatal(rErr)
		}
		_ = conn.Close()
		return <-errCh
	}

	if err := runStrictCase("create_loopback", &interfaces.CreateLoopback{}); err != nil {
		t.Fatalf("--strict with explicit handler returned error %v, want nil", err)
	}
	if err := runStrictCase("cli_inband", &vlib.CliInband{Cmd: "show version"}); err == nil {
		t.Fatal("--strict with unhandled cli_inband returned nil, want nonzero error")
	}
}
