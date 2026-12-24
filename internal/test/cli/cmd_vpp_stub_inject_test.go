package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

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
		if err := (vppStubSilence{name: "/x"}).check(state.messages); err == nil {
			t.Errorf("%s was accepted, and the stub has no reply of it to withhold", name)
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
	silence := vppStubSilence{"ip_route_add_del": filepath.Join(plain, "below-a-file")}
	if withheld, err := silence.withholds("ip_route_add_del"); err == nil {
		t.Fatalf("withholds = %v with no error, want an error", withheld)
	}
}
