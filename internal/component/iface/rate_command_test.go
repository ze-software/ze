package iface

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// limitName is the declared operation the dispatcher hands RateCommand for
// `show interface rate | limit name <name>`, and for the word typed after it.
func limitName(name string) []sdk.PipeOperation {
	return []sdk.PipeOperation{{Name: rateLimitOperation, Args: []string{rateLimitKey, name}}}
}

// TestRateCommandAnswersFromThePluginTracker checks the plugin side of the
// rate command: it answers from the tracker of the process it runs in, every
// interface sorted by name, or the one `| limit name` narrows to, in a
// document that decodes to the type the daemon handlers read. Method: a stub
// backend feeds one collect.
func TestRateCommandAnswersFromThePluginTracker(t *testing.T) {
	_, cleanup := withStubBackend(t, []InterfaceInfo{
		{Name: "eth1", Stats: &InterfaceStats{RxBytes: 200}},
		{Name: "eth0", Stats: &InterfaceStats{RxBytes: 100}},
	})
	defer cleanup()

	tracker := newRateTracker()
	globalTracker.Store(tracker)
	defer globalTracker.Store(nil)
	tracker.collect()

	status, data, err := executeCommand(RateCommand, nil, nil)
	if err != nil || status != "done" {
		t.Fatalf("status %q err %v", status, err)
	}
	b, err := json.Marshal(data)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var rates []InterfaceRate
	if err := json.Unmarshal(b, &rates); err != nil {
		t.Fatalf("decode %s: %v", b, err)
	}
	if len(rates) != 2 || rates[0].Name != "eth0" || rates[1].Name != "eth1" {
		t.Fatalf("rates %+v, want eth0 then eth1", rates)
	}

	_, one, err := executeCommand(RateCommand, nil, limitName("eth1"))
	if err != nil {
		t.Fatalf("one: %v", err)
	}
	if rate, ok := one.(InterfaceRate); !ok || rate.Name != "eth1" {
		t.Fatalf("one answered %+v", one)
	}

	// An unknown interface is refused naming it and listing the interfaces
	// the tracker holds, with a pasteable fix naming one of them, so an
	// unknown name never answers no rows.
	_, _, err = executeCommand(RateCommand, nil, limitName("eth9"))
	if err == nil {
		t.Fatal("unknown interface eth9 was answered")
	}
	if !strings.HasPrefix(err.Error(), "interface not found: eth9\n") {
		t.Fatalf("unknown interface: the refusal does not name eth9 first: %q", err)
	}
	if !strings.Contains(err.Error(), "the interfaces with a rate are ") {
		t.Errorf("unknown interface: the refusal does not list the held interfaces: %q", err)
	}
	if !strings.Contains(err.Error(), "eth1") {
		t.Errorf("unknown interface: the refusal does not name the held eth1: %q", err)
	}
	if !strings.Contains(err.Error(), "fix: show interface rate | limit name ") {
		t.Errorf("unknown interface: the refusal names no pasteable fix: %q", err)
	}
	if _, _, err := executeCommand("show interface brief", nil, nil); err == nil {
		t.Fatal("a command the plugin does not serve was answered")
	}
}

// TestRateAnswerNarrowsByThePipe asks rateAnswer, over a tracker holding two
// interfaces, for the answer each declared list the dispatcher can send
// yields.
//
// VALIDATES: `| limit name eth1` answers eth1 alone, as the one InterfaceRate
// the daemon's oneRate decodes; no operation answers the whole list.
// PREVENTS: the plugin ignoring the pipe and answering every interface to a
// call that named one, which the daemon could not decode as one rate, so
// `show interface rate eth1` and `monitor interface rate eth1` failed.
func TestRateAnswerNarrowsByThePipe(t *testing.T) {
	_, cleanup := withStubBackend(t, []InterfaceInfo{
		{Name: "eth1", Stats: &InterfaceStats{RxBytes: 200}},
		{Name: "eth0", Stats: &InterfaceStats{RxBytes: 100}},
	})
	defer cleanup()
	tracker := newRateTracker()
	tracker.collect()

	one, err := rateAnswer(tracker, limitName("eth1"))
	if err != nil {
		t.Fatalf("| limit name eth1: %v", err)
	}
	encoded, err := json.Marshal(one)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var rate InterfaceRate
	if err := json.Unmarshal(encoded, &rate); err != nil {
		t.Fatalf("| limit name eth1 answered %s, which does not decode as one rate: %v", encoded, err)
	}
	if rate.Name != "eth1" {
		t.Fatalf("| limit name eth1 answered %+v", rate)
	}

	all, err := rateAnswer(tracker, nil)
	if err != nil {
		t.Fatalf("no operation: %v", err)
	}
	if list, ok := all.([]InterfaceRate); !ok || len(list) != 2 {
		t.Fatalf("no operation answered %+v, want both interfaces", all)
	}
}

// TestRateCommandRefusesWhatItCannotNarrowBy proves the plugin refuses every
// request it cannot answer exactly, rather than answering every interface.
//
// VALIDATES: a word sent as an argument, a second `| limit name`, another
// key, a malformed `| limit`, an empty name and an operation the command does
// not compute with are each refused with the command's pipe form as the fix.
// PREVENTS: a narrowing the plugin cannot read being dropped unseen, so a
// request for one interface answered every one.
func TestRateCommandRefusesWhatItCannotNarrowBy(t *testing.T) {
	_, cleanup := withStubBackend(t, []InterfaceInfo{{Name: "eth0", Stats: &InterfaceStats{RxBytes: 100}}})
	defer cleanup()
	tracker := newRateTracker()
	globalTracker.Store(tracker)
	defer globalTracker.Store(nil)
	tracker.collect()

	if _, _, err := executeCommand(RateCommand, []string{"eth0"}, nil); err == nil {
		t.Error("a word sent as an argument was answered")
	} else if !strings.Contains(err.Error(), "fix: show interface rate | limit name eth0") {
		t.Errorf("the word's refusal names no pipe form: %q", err)
	}
	for label, pipe := range map[string][]sdk.PipeOperation{
		"two names":   append(limitName("eth0"), limitName("eth1")...),
		"another key": {{Name: rateLimitOperation, Args: []string{"type", "ethernet"}}},
		"no value":    {{Name: rateLimitOperation, Args: []string{rateLimitKey}}},
		"empty name":  limitName(""),
		"a view":      {{Name: "errors"}},
	} {
		_, err := rateAnswer(tracker, pipe)
		if err == nil {
			t.Errorf("%s: answered, want a refusal", label)
			continue
		}
		if !strings.Contains(err.Error(), "\nfix: ") {
			t.Errorf("%s: the refusal names no fix: %q", label, err)
		}
	}
}

// TestRateCommandRefusesWithoutTracker checks that a process with no tracker
// refuses instead of answering an empty list.
func TestRateCommandRefusesWithoutTracker(t *testing.T) {
	globalTracker.Store(nil)
	if _, _, err := executeCommand(RateCommand, nil, nil); !errors.Is(err, errRateTrackerNotRunning) {
		t.Fatalf("err %v, want errRateTrackerNotRunning", err)
	}
}
