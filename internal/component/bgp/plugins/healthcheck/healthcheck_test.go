// Design: docs/architecture/bgp/healthcheck-plugin.md -- the answer shape of the show command
// Related: lifecycle_test.go -- the per-probe show tests that share newTestManager
// Related: config_tx_test.go -- heldDispatch, the stub the reset test holds a withdraw with
package healthcheck

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// showRows dispatches "show bgp healthcheck" with optional pipes and decodes
// its {"probes": [...]} named envelope into a row slice. It fails the test if
// the answer is a bare array or omits the "probes" array key.
func showRows(t *testing.T, m *probeManager, pipes ...sdk.PipeOperation) []map[string]any {
	t.Helper()
	status, data, err := m.handleCommandWithPipes("show bgp healthcheck", nil, pipes)
	if err != nil {
		t.Fatalf("show bgp healthcheck %v: %v", pipes, err)
	}
	if status != statusDone {
		t.Fatalf("show bgp healthcheck %v: status = %q, want %q", pipes, status, statusDone)
	}
	encoded, err := json.Marshal(data)
	if err != nil {
		t.Fatalf("marshal answer for %v: %v", pipes, err)
	}
	var env struct {
		Probes []map[string]any `json:"probes"`
	}
	if err := json.Unmarshal(encoded, &env); err != nil {
		t.Fatalf("show bgp healthcheck %v answered %s, which is not a {probes: [...]} object: %v", pipes, encoded, err)
	}
	if env.Probes == nil {
		t.Fatalf("show bgp healthcheck %v answered %s without a probes array", pipes, encoded)
	}
	return env.Probes
}

// keysOf returns a map's keys in sorted order, so two answers can be compared on
// the names they use rather than on the order a range happens to produce.
func keysOf(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

// VALIDATES: "show bgp healthcheck | limit name <name>" answers a one-element
// probes[] row set in the exact same 10-field spelling as bare "show bgp
// healthcheck"; one word after the command runs as "| limit name <word>"
// (the dispatcher's default selector), and a name no probe holds is refused
// listing the configured probes.
// PREVENTS: the filtered branch drifting from the bare probes[] row shape, a
// handler reading a positional word, or an unknown name answering no rows.
//
// TestHealthcheckNamedProbeAnswersRows proves bare and | limit name views
// produce identical row schemas inside {"probes": [...]}.
func TestHealthcheckNamedProbeAnswersRows(t *testing.T) {
	mgr := newTestManager()
	mgr.applyConfig([]ProbeConfig{
		{Name: "dns", Command: "true", Group: "hc-dns", Interval: 1, Rise: 3, Fall: 3, Timeout: 5, UpMetric: 100, DownMetric: 200, DisabledMetric: 300},
		{Name: "web", Command: "true", Group: "hc-web", Interval: 2, Rise: 4, Fall: 5, Timeout: 5},
	})
	defer mgr.applyConfig(nil)

	listRows := showRows(t, mgr)
	if len(listRows) != 2 {
		t.Fatalf("no-argument rows = %d, want 2", len(listRows))
	}
	var listDNS map[string]any
	for _, row := range listRows {
		if row["name"] == "dns" {
			listDNS = row
		}
	}
	if listDNS == nil {
		t.Fatal("no-argument answer holds no row named dns")
	}

	namedRows := showRows(t, mgr, sdk.PipeOperation{Name: pipeOpLimit, Args: []string{limitKeyName, "dns"}})
	if len(namedRows) != 1 {
		t.Fatalf("named-probe rows = %d, want 1", len(namedRows))
	}
	named := namedRows[0]

	// Every field the no-argument branch writes is spelled the same way here and
	// carries the same value for the same probe.
	for _, key := range keysOf(listDNS) {
		got, present := named[key]
		if !present {
			t.Errorf("named-probe row has no %q field, which the no-argument row writes", key)
			continue
		}
		if got != listDNS[key] {
			t.Errorf("named-probe %s = %v, want %v from the no-argument row", key, got, listDNS[key])
		}
	}

	// Both bare and | limit name rows carry the identical 10 declared ShapeTab columns.
	want := []string{
		"command", "disabled-metric", "down-metric", "fall", "group",
		"interval", "name", "rise", "state", "up-metric",
	}
	got := keysOf(named)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("named-probe fields = %v, want %v", got, want)
	}
	if !reflect.DeepEqual(keysOf(listDNS), want) {
		t.Fatalf("bare list fields = %v, want %v", keysOf(listDNS), want)
	}
	if named["up-metric"] != float64(100) {
		t.Errorf("named-probe up-metric = %v, want 100", named["up-metric"])
	}

	// One word typed after the command is the value of its default selector:
	// the dispatcher rewrites `show bgp healthcheck dns` into the
	// `| limit name dns` that answered the named row above (AC-9), so the
	// handler never reads a positional word.
	registerHealthcheckPipesForTest(t)
	canonical, err := command.CanonicalLine("show bgp healthcheck dns")
	if err != nil {
		t.Fatalf("show bgp healthcheck dns: %v", err)
	}
	if canonical != "show bgp healthcheck | limit name dns" {
		t.Errorf("show bgp healthcheck dns runs as %q, want show bgp healthcheck | limit name dns", canonical)
	}

	// A name no probe holds is refused listing the probes, never answered
	// with no rows (the owner rule of a name-kind key, AC-13).
	st, _, err := mgr.handleCommandWithPipes("show bgp healthcheck", nil,
		[]sdk.PipeOperation{{Name: pipeOpLimit, Args: []string{limitKeyName, "nosuch"}}})
	if err == nil || st != statusError {
		t.Fatalf("unknown probe name: status=%q err=%v, want statusError and error", st, err)
	}
	if !strings.Contains(err.Error(), `no healthcheck probe named "nosuch"`) {
		t.Errorf("unknown-name refusal = %q, want the problem naming the name", err.Error())
	}
	if !strings.Contains(err.Error(), "Configured probes are ") || !strings.Contains(err.Error(), "dns") {
		t.Errorf("unknown-name refusal = %q, want the configured probes listed", err.Error())
	}
	if !strings.Contains(err.Error(), "show bgp healthcheck | limit name ") {
		t.Errorf("unknown-name refusal = %q, want a fix naming a held probe", err.Error())
	}
}

// TestHealthcheckListAnswersSortedOrder proves that the no-argument branch
// answers one deterministic order, and that the order is the sorted one.
//
// Goal: `show bgp healthcheck` declares a row shape, and a declared row shape
// publishes "first", "last" and "display" as supported, so each of them must
// select the same probe on every run. Method: register eight probes in an order
// that is not the sorted one, read the answer many times, and require ascending
// probe-name order on every read.
//
// The probes are written straight into the map rather than through applyConfig,
// because handleShow only reads them: eight probe goroutines would launch eight
// shell commands without changing what is under test.
//
// VALIDATES: the summary branch of handleShow answers in ascending name order.
// PREVENTS: Go map iteration randomization reaching the CLI, where `| first 1`
// answers a different probe on each call and nothing in the answer says so.
func TestHealthcheckListAnswersSortedOrder(t *testing.T) {
	mgr := newTestManager()

	inserted := []string{"web", "dns", "ntp", "api", "tftp", "bgp", "radius", "syslog"}
	expected := []string{"api", "bgp", "dns", "ntp", "radius", "syslog", "tftp", "web"}
	for _, name := range inserted {
		mgr.probes[name] = &runningProbe{config: ProbeConfig{Name: name, Group: "hc"}}
	}
	if len(mgr.probes) != len(inserted) {
		t.Fatalf("probes = %d, want %d distinct names", len(mgr.probes), len(inserted))
	}

	// Go randomizes where a map range starts, so with eight probes a single read
	// answers the sorted order by luck with probability at most 1/8. Thirty-two
	// reads put that ceiling at 8^-32, near 5e-29, so a map-ranging
	// implementation fails this test rather than flaking it. Asserting the whole
	// sequence rather than its stability is what makes insertion order fail too.
	const readCount = 32

	for read := range readCount {
		rows := showRows(t, mgr)
		names := make([]string, 0, len(rows))
		for _, row := range rows {
			name, isText := row["name"].(string)
			if !isText {
				t.Fatalf("read %d: row %v carries no name", read, row)
			}
			names = append(names, name)
		}
		if !reflect.DeepEqual(names, expected) {
			t.Fatalf("read %d answers %v, want ascending name order %v", read, names, expected)
		}
	}
}

// TestHealthcheckResetDoesNotHoldLockAcrossExit proves R-8 (round 3, NOTE-1):
// a reset swaps the probe under m.mu and returns without waiting on the old
// probe's exit, so an applyConfig that runs while the old withdraw is held
// returns too, and the restarted probe announces only after that withdraw.
// Method: a held dispatch stub; reset, then a concurrent applyConfig that adds
// a probe, both bounded at 2 s, then release and read the recorded order.
// VALIDATES: handleReset no longer blocks on the old probe's done under m.mu.
// PREVENTS: a reset stalling every apply for the old probe's whole exit bound.
func TestHealthcheckResetDoesNotHoldLockAcrossExit(t *testing.T) {
	h := newHeldDispatch()
	mgr := newHeldManager(h, &mockIPManager{})
	defer stopAll(t, mgr, h)

	dns := ProbeConfig{Name: "dns", Command: "true", Group: "hc-dns", Interval: 1, Rise: 1, Fall: 1, Timeout: 5, Debounce: true, UpMetric: 100}
	mgr.applyConfig([]ProbeConfig{dns})
	waitFor(t, "the first announce", func() bool { return len(h.snapshot()) == 1 })

	returnsWithin(t, "reset", func() {
		if _, _, err := mgr.handleReset([]string{"dns"}); err != nil {
			t.Errorf("reset: %v", err)
		}
	})
	<-h.entered
	web := ProbeConfig{Name: "web", Command: "false", Group: "hc-web", Interval: 1, Rise: 1, Fall: 1, Timeout: 5, Debounce: true}
	returnsWithin(t, "applyConfig", func() { mgr.applyConfig([]ProbeConfig{dns, web}) })

	time.Sleep(200 * time.Millisecond)
	// A restarted probe that did not wait would announce at once (rise 1).
	if got := h.snapshot(); slices.Index(got[1:], cmdAnnounce+" med 100 name hc-dns") >= 0 {
		t.Fatalf("dispatches while the withdraw is held = %q, want no second hc-dns announce", got)
	}
	close(h.released)
	waitFor(t, "the restarted probe's announce", func() bool {
		return slices.Index(h.snapshot()[1:], cmdAnnounce+" med 100 name hc-dns") >= 0
	})
	got := h.snapshot()
	withdraw := slices.Index(got, cmdWithdraw+" if-exists name hc-dns")
	again := slices.Index(got[1:], cmdAnnounce+" med 100 name hc-dns") + 1
	if withdraw < 0 || again <= withdraw {
		t.Fatalf("dispatches = %q, want the old withdraw before the restarted probe's announce", got)
	}
}

// TestClearHealthcheckNoProbeNamesTheFix proves a reset that names no probe is
// refused with a message an operator can act on. Method: dispatch `clear bgp
// healthcheck` with no argument to a manager holding no probe, and read the
// refusal.
//
// VALIDATES: the refusal says nothing was reset and names both the form that
// picks a probe and the command that lists the probe names.
// PREVENTS: the bare "missing probe name", which named neither.
func TestClearHealthcheckNoProbeNamesTheFix(t *testing.T) {
	m := &probeManager{}
	status, _, err := m.handleCommand("clear bgp healthcheck", nil)
	if status != statusError {
		t.Fatalf("status = %q, want %q", status, statusError)
	}
	if err == nil {
		t.Fatal("a reset with no probe name was not refused")
	}
	for _, want := range []string{"no probe was reset", "clear bgp healthcheck <probe>", "show bgp healthcheck"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("refusal %q does not name %q", err.Error(), want)
		}
	}
}
