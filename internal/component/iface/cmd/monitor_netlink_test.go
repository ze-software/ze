// Design: docs/architecture/iface/netlink-monitor.md -- wiring tests for netlink monitor

package cmd

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
)

func TestNetlinkMonitor_Wiring(t *testing.T) {
	h, args := streamingLookup(t, "monitor system netlink route")
	if h == nil {
		t.Fatal("monitor system netlink not registered as streaming handler")
	}
	if len(args) != 1 || args[0] != "route" {
		t.Errorf("expected args [route], got %v", args)
	}
}

func TestNetlinkMonitorLink_Wiring(t *testing.T) {
	h, args := streamingLookup(t, "monitor system netlink link")
	if h == nil {
		t.Fatal("monitor system netlink not registered as streaming handler")
	}
	if len(args) != 1 || args[0] != "link" {
		t.Errorf("expected args [link], got %v", args)
	}
}

func TestNetlinkMonitorAll_Wiring(t *testing.T) {
	h, _ := streamingLookup(t, "monitor system netlink")
	if h == nil {
		t.Fatal("monitor system netlink not registered as streaming handler")
	}
}

func TestNetlinkMonitorDetectedAsStreaming(t *testing.T) {
	if !plugindispatch.IsStreamingCommand("monitor system netlink route") {
		t.Error("monitor system netlink route should be detected as streaming command")
	}
	if !plugindispatch.IsStreamingCommand("monitor system netlink") {
		t.Error("monitor system netlink should be detected as streaming command")
	}
}

func TestNetlinkMonitorRPCRegistered(t *testing.T) {
	found := false
	for _, r := range plugindispatch.AllBuiltinRPCs() {
		if r.WireMethod == "ze-iface:monitor-system-netlink" {
			if r.Handler == nil {
				t.Error("ze-iface:monitor-system-netlink handler must not be nil")
			}
			found = true
			break
		}
	}
	if !found {
		t.Fatal("ze-iface:monitor-system-netlink not registered via pluginserver.RegisterRPCs")
	}
}

func TestNetlinkMonitorInvalidGroup(t *testing.T) {
	// On a stream route the tail judgment refuses a word outside the group
	// choice first (TestNetlinkMonitorGroupWordJudgedByDispatcher). The
	// handler's own check refuses one handed to it unjudged, so a word
	// outside the set never subscribes to nothing in silence.
	args, err := command.ValidateArgs([]string{"bogus"}, nil, nil)
	if err != nil {
		t.Fatalf("ValidateArgs with no definitions: %v", err)
	}
	err = streamNetlinkMonitor(context.TODO(), nil, nil, "", args)
	if err == nil {
		t.Fatal("expected error for invalid group")
	}
	if err.Error() != "unknown netlink group (valid: route, link, address, all)" {
		t.Errorf("unexpected error: %v", err)
	}
}

// VALIDATES: the group word of `monitor system netlink` is judged against the
// command's real YANG, whose `group` choice declares route, link, address and
// all: a word outside the choice is refused on the stream route before any
// handler is answered, with an operator error naming the problem, why and fix.
// PREVENTS: an undeclared group word reaching the stream, or the choice
// missing from the model so that every group word is refused.
func TestNetlinkMonitorGroupWordJudgedByDispatcher(t *testing.T) {
	for _, line := range []string{
		"monitor system netlink bogus",
		"monitor system netlink route bogus",
	} {
		handler, _, err := lookupStreamingLine(line)
		if err == nil {
			t.Errorf("%q: accepted, want the tail judgment's refusal", line)
			continue
		}
		if handler != nil {
			t.Errorf("%q: refused and still answered a handler", line)
		}
		refusal, ok := errors.AsType[*opererr.Error](err)
		if !ok {
			t.Errorf("%q: refusal is not an operator error: %v", line, err)
			continue
		}
		if refusal.Problem() == "" || refusal.Why() == "" || refusal.Fix() == "" {
			t.Errorf("%q: refusal lacks a problem, why or fix: %v", line, err)
		}
		if strings.Contains(refusal.Fix(), "bogus") {
			t.Errorf("%q: fix %q carries the refused word", line, refusal.Fix())
		}
	}
}

// VALIDATES: two group words are refused rather than the second dropped. The
// group is a choice the model declares given once, so the validator the
// streaming route runs refuses the second word, with the line without it as
// the fix (command.ValidateModelArgs, which binds the command's modifier
// groups); the parser the stream runs refuses two words too, for a caller
// that hands it tokens no validator judged.
// PREVENTS: `monitor system netlink route link` streaming routes alone while
// the operator believes links are streamed too.
func TestNetlinkMonitorRefusesSecondGroup(t *testing.T) {
	handler, _, err := lookupStreamingLine("monitor system netlink route link")
	if err == nil {
		t.Fatal("monitor system netlink route link: accepted two groups")
	}
	if handler != nil {
		t.Error("monitor system netlink route link: refused and still answered a handler")
	}
	judged, ok := errors.AsType[*opererr.Error](err)
	if !ok {
		t.Fatalf("refusal is not an operator error: %v", err)
	}
	if judged.Problem() == "" || judged.Why() == "" {
		t.Errorf("refusal lacks a problem or why: %v", err)
	}
	if judged.Fix() != cmdMonitorSystemNetlink+" route" {
		t.Errorf("fix %q, want %q", judged.Fix(), cmdMonitorSystemNetlink+" route")
	}

	args := []string{"route", "link"}
	_, err = netlinkGroupFromArgs(args)
	if err == nil {
		t.Fatalf("netlinkGroupFromArgs(%v): accepted two groups", args)
	}
	refusal, ok := errors.AsType[*opererr.Error](err)
	if !ok {
		t.Fatalf("refusal is not an operator error: %v", err)
	}
	if refusal.Fix() != cmdMonitorSystemNetlink+" "+netlinkGroupAll {
		t.Errorf("fix %q, want %q", refusal.Fix(), cmdMonitorSystemNetlink+" "+netlinkGroupAll)
	}
}

// streamingLookup is lookupStreamingLine for a test that expects the
// arguments to be accepted: it fails the test on a refusal and answers the
// judged tokens.
func streamingLookup(t *testing.T, input string) (plugindispatch.StreamingHandler, []string) {
	t.Helper()
	handler, validated, err := lookupStreamingLine(input)
	if err != nil {
		t.Fatalf("lookupStreamingLine(%q): %v", input, err)
	}
	return handler, validated.Tokens()
}

// TestNetlinkMonitorStreamGroup proves the group word of `monitor system
// netlink` reaches the group the streaming handler subscribes to. The plugin
// fixture monitor-system-netlink proved this through the one-shot echo
// (`{"status":"monitor-configured","group":"route"}`); a streaming-only
// command is refused on a one-shot route, so the proof lives here. Method:
// take the arguments the streaming executor extracts from the full command
// line (streamingLookup), and parse them with netlinkGroupFromArgs, the parser
// streamNetlinkMonitor runs on them.
func TestNetlinkMonitorStreamGroup(t *testing.T) {
	tests := []struct {
		line  string
		group string
	}{
		{"monitor system netlink", netlinkGroupAll},
		{"monitor system netlink route", netlinkGroupRoute},
		{"monitor system netlink LINK", netlinkGroupLink},
		{"monitor system netlink address", netlinkGroupAddress},
	}
	for _, tt := range tests {
		_, args := streamingLookup(t, tt.line)
		group, err := netlinkGroupFromArgs(args)
		if err != nil {
			t.Errorf("%q: %v", tt.line, err)
			continue
		}
		if group != tt.group {
			t.Errorf("%q: group %q, want %q", tt.line, group, tt.group)
		}
	}
}

// lookupStreamingLine reads a typed streaming line as a stream the engine
// renders reads it (command.ReadStreamLine, command.StreamRenderingEngine) and
// looks its handler up from that line (pluginserver.GetStreamingHandlerRendered):
// the read a stream route makes, then the one lookup, a refused read answered
// first.
func lookupStreamingLine(input string) (plugindispatch.StreamingHandler, command.ValidatedArgs, error) {
	line, err := command.ReadStreamLine(input, command.StreamRenderingEngine)
	if err != nil {
		return nil, command.ValidatedArgs{}, err
	}
	return plugindispatch.GetStreamingHandlerRendered(&line)
}
