package reactor

// VALIDATES: sessionHealth raises/clears session-stuck, session-flap, and
// eor-timeout warnings driven by its injected clock.Clock timers (stuck timer,
// EOR/GR restart timer) and by state transitions.
// PREVENTS: Regression where timer-driven warnings fail to fire, fire early,
// fire after cancellation, or fail to clear on Established/Stop/EOR. Driven by a
// sim.FakeClock so AfterFunc callbacks fire on Add() instead of via wall-clock
// sleeps, keeping the suite deterministic and race-clean.

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/health"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/test/sim"
)

const testStuckTimeout = 50 * time.Millisecond

// newTestClock returns a sim.FakeClock: an Add-driven clock whose AfterFunc
// callbacks fire synchronously in the caller's goroutine when fake time is
// advanced past their deadline. This lets the session-health timers fire
// deterministically and instantly, with no wall-clock sleeping.
func newTestClock() *sim.FakeClock {
	return sim.NewFakeClock(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
}

func newTestSessionHealth(addr string, clk *sim.FakeClock) *sessionHealth {
	sh := newSessionHealth(addr, clk)
	sh.stuckTimeout = testStuckTimeout
	return sh
}

func TestSessionStuckWarning(t *testing.T) {
	report.ResetForTest()

	clk := newTestClock()
	sh := newTestSessionHealth("192.0.2.1", clk)

	sh.onStateChange(PeerStateStopped, PeerStateConnecting)

	// Before timeout: no warning.
	warnings := report.Warnings()
	for _, w := range warnings {
		if w.Code == codeDoctorBGPSessionStuck {
			t.Fatal("session-stuck warning raised before timeout")
		}
	}

	clk.Add(testStuckTimeout + 20*time.Millisecond)

	warnings = report.Warnings()
	found := false
	for _, w := range warnings {
		if w.Code == codeDoctorBGPSessionStuck && w.Subject == "192.0.2.1" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("session-stuck warning not raised after timeout")
	}

	// Reaching Established should clear it.
	sh.onStateChange(PeerStateConnecting, PeerStateEstablished)
	warnings = report.Warnings()
	for _, w := range warnings {
		if w.Code == codeDoctorBGPSessionStuck && w.Subject == "192.0.2.1" {
			t.Fatal("session-stuck warning not cleared after Established")
		}
	}

	sh.stop()
}

func TestSessionStuckClearedOnStop(t *testing.T) {
	report.ResetForTest()

	clk := newTestClock()
	sh := newTestSessionHealth("192.0.2.2", clk)

	sh.onStateChange(PeerStateStopped, PeerStatePassive)

	clk.Add(testStuckTimeout + 20*time.Millisecond)

	warnings := report.Warnings()
	found := false
	for _, w := range warnings {
		if w.Code == codeDoctorBGPSessionStuck && w.Subject == "192.0.2.2" {
			found = true
		}
	}
	if !found {
		t.Fatal("session-stuck warning not raised")
	}

	sh.stop()

	warnings = report.Warnings()
	for _, w := range warnings {
		if w.Code == codeDoctorBGPSessionStuck && w.Subject == "192.0.2.2" {
			t.Fatal("session-stuck warning not cleared after stop")
		}
	}
}

func TestSessionFlapDetection(t *testing.T) {
	report.ResetForTest()

	clk := newTestClock()
	sh := newTestSessionHealth("192.0.2.3", clk)

	for range flapThreshold {
		clk.Add(10 * time.Second)
		sh.onStateChange(PeerStateEstablished, PeerStatePassive)
		sh.onStateChange(PeerStatePassive, PeerStateEstablished)
	}

	warnings := report.Warnings()
	found := false
	for _, w := range warnings {
		if w.Code == codeDoctorBGPSessionFlap && w.Subject == "192.0.2.3" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("session-flap warning not raised after rapid transitions")
	}

	sh.stop()

	warnings = report.Warnings()
	for _, w := range warnings {
		if w.Code == codeDoctorBGPSessionFlap && w.Subject == "192.0.2.3" {
			t.Fatal("session-flap warning not cleared after stop")
		}
	}
}

func TestEORTimeoutWarning(t *testing.T) {
	report.ResetForTest()

	clk := newTestClock()
	sh := newTestSessionHealth("192.0.2.10", clk)

	// Start EOR timer: 1 second timeout, 2 families expected.
	sh.startEORTimer(1, 2)

	// Before timeout: no warning.
	warnings := report.Warnings()
	for _, w := range warnings {
		if w.Code == codeDoctorBGPEORTimeout {
			t.Fatal("eor-timeout warning raised before timeout")
		}
	}

	clk.Add(1200 * time.Millisecond)

	warnings = report.Warnings()
	found := false
	for _, w := range warnings {
		if w.Code == codeDoctorBGPEORTimeout && w.Subject == "192.0.2.10" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("eor-timeout warning not raised after timeout")
	}

	sh.stop()
}

func TestEORTimeoutClearedOnAllFamilies(t *testing.T) {
	report.ResetForTest()

	clk := newTestClock()
	sh := newTestSessionHealth("192.0.2.11", clk)

	// 2 families expected, 1 second timeout.
	sh.startEORTimer(1, 2)

	clk.Add(1200 * time.Millisecond)

	// Verify warning is raised.
	warnings := report.Warnings()
	found := false
	for _, w := range warnings {
		if w.Code == codeDoctorBGPEORTimeout && w.Subject == "192.0.2.11" {
			found = true
		}
	}
	if !found {
		t.Fatal("eor-timeout warning not raised")
	}

	// First EOR: one family still pending, warning stays.
	sh.onEORReceived()
	warnings = report.Warnings()
	stillActive := false
	for _, w := range warnings {
		if w.Code == codeDoctorBGPEORTimeout && w.Subject == "192.0.2.11" {
			stillActive = true
		}
	}
	if !stillActive {
		t.Fatal("eor-timeout warning cleared after only 1 of 2 family EORs")
	}

	// Second EOR: all families done, warning clears.
	sh.onEORReceived()
	warnings = report.Warnings()
	for _, w := range warnings {
		if w.Code == codeDoctorBGPEORTimeout && w.Subject == "192.0.2.11" {
			t.Fatal("eor-timeout warning not cleared after all family EORs received")
		}
	}

	sh.stop()
}

func TestEORTimeoutCancelledBeforeFiring(t *testing.T) {
	report.ResetForTest()

	clk := newTestClock()
	sh := newTestSessionHealth("192.0.2.12", clk)

	// 1 family, 2 second timeout.
	sh.startEORTimer(2, 1)

	// EOR received before timeout.
	sh.onEORReceived()

	clk.Add(2200 * time.Millisecond)

	// Warning should never have fired.
	warnings := report.Warnings()
	for _, w := range warnings {
		if w.Code == codeDoctorBGPEORTimeout && w.Subject == "192.0.2.12" {
			t.Fatal("eor-timeout warning raised despite EOR received before timeout")
		}
	}

	sh.stop()
}

func TestEORTimeoutZeroRestartTime(t *testing.T) {
	report.ResetForTest()

	clk := newTestClock()
	sh := newTestSessionHealth("192.0.2.13", clk)

	// Zero restart-time means GR timer is disabled.
	sh.startEORTimer(0, 2)

	clk.Add(100 * time.Millisecond)

	warnings := report.Warnings()
	for _, w := range warnings {
		if w.Code == codeDoctorBGPEORTimeout {
			t.Fatal("eor-timeout should not fire with restart-time=0")
		}
	}

	sh.stop()
}

// TestSessionHealthFlapLifetime verifies the lifetime flap counter increments
// on every Established->non-Established transition.
func TestSessionHealthFlapLifetime(t *testing.T) {
	report.ResetForTest()

	clk := newTestClock()
	sh := newTestSessionHealth("192.0.2.20", clk)

	if sh.FlapCount() != 0 {
		t.Fatal("expected zero flap count initially")
	}

	sh.onStateChange(PeerStateEstablished, PeerStatePassive)
	if sh.FlapCount() != 1 {
		t.Fatalf("expected 1 flap, got %d", sh.FlapCount())
	}

	clk.Add(10 * time.Minute)
	sh.onStateChange(PeerStatePassive, PeerStateEstablished)
	sh.onStateChange(PeerStateEstablished, PeerStateConnecting)
	if sh.FlapCount() != 2 {
		t.Fatalf("expected 2 flaps, got %d", sh.FlapCount())
	}

	sh.stop()
}

func TestSessionFlapNotTriggeredWithSlowTransitions(t *testing.T) {
	report.ResetForTest()

	clk := newTestClock()
	sh := newTestSessionHealth("192.0.2.4", clk)

	for range flapThreshold + 1 {
		clk.Add(flapWindow + time.Minute)
		sh.onStateChange(PeerStateEstablished, PeerStatePassive)
		sh.onStateChange(PeerStatePassive, PeerStateEstablished)
	}

	warnings := report.Warnings()
	for _, w := range warnings {
		if w.Code == codeDoctorBGPSessionFlap && w.Subject == "192.0.2.4" {
			t.Fatal("session-flap warning raised for slow transitions")
		}
	}

	sh.stop()
}

// VALIDATES: AC-1 -- every report-bus code a BGP session raises is a doctor
// code spelled once, described by `ze show diagnostic`, and registered as an
// event code, so recent-events declares it.
// PREVENTS: a bus code that `show doctor` renders under doctor-recent-events
// because nothing describes it, or an old spelling surviving the rename.
func TestBGPReportCodesAreDoctorCodes(t *testing.T) {
	want := map[string]string{
		codeDoctorBGPTombstoneIncomplete:  "doctor-bgp-tombstone-incomplete",
		codeDoctorBGPLinkLocalOmitted:     "doctor-bgp-link-local-omitted",
		codeDoctorBGPAcceptFailed:         "doctor-bgp-accept-failed",
		codeDoctorBGPReadinessUncredited:  "doctor-bgp-readiness-uncredited",
		codeDoctorBGPRecoveryReset:        "doctor-bgp-recovery-reset",
		codeDoctorBGPPathsLimitIncident:   "doctor-bgp-paths-limit-incident",
		codeDoctorBGPBFDStartTimeout:      "doctor-bgp-bfd-start-timeout",
		codeDoctorBGPCacheAckTracking:     "doctor-bgp-cache-ack-tracking",
		codeDoctorBGPSessionStuck:         "doctor-bgp-session-stuck",
		codeDoctorBGPSessionFlap:          "doctor-bgp-session-flap",
		codeDoctorBGPEORTimeout:           "doctor-bgp-eor-timeout",
		codeDoctorBGPOpQueueFull:          "doctor-bgp-op-queue-full",
		CodeDoctorBGPPrefixThreshold:      "doctor-bgp-prefix-threshold",
		codeDoctorBGPPrefixHold:           "doctor-bgp-prefix-hold",
		CodeDoctorBGPPrefixStale:          "doctor-bgp-prefix-stale",
		codeDoctorBGPNotificationSent:     "doctor-bgp-notification-sent",
		codeDoctorBGPNotificationReceived: "doctor-bgp-notification-received",
		codeDoctorBGPSessionDropped:       "doctor-bgp-session-dropped",
		codeDoctorBGPRouteCountAnomaly:    "doctor-bgp-route-count-anomaly",
		codeDoctorBGPSendHoldExpired:      "doctor-bgp-send-hold-expired",
		codeDoctorBGPRouterIDShared:       "doctor-bgp-router-id-shared",
	}
	events := diagnostic.EventCodes()
	for code, spelling := range want {
		if code != spelling {
			t.Errorf("code %q, want %q", code, spelling)
		}
		if diagnostic.Lookup(code) == nil {
			t.Errorf("%s has no diagnostic metadata: ze show diagnostic cannot describe it", code)
		}
		if !slices.Contains(events, code) {
			t.Errorf("%s is not a registered event code: recent-events does not declare it", code)
		}
	}
	if len(sessionEventCodes) != len(want) {
		t.Errorf("sessionEventCodes holds %d codes, want %d", len(sessionEventCodes), len(want))
	}
}

// VALIDATES: AC-2 -- the `bgp` health row the reactor registers degrades while
// a session is stuck, read over the reactor's own constant.
// PREVENTS: a health row filtering on a spelling the reactor no longer raises,
// which would read healthy while a peer never establishes.
func TestBGPHealthRowDegradesOnSessionStuck(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	if status := bgpHealthStatus(t); status != health.StatusHealthy {
		t.Fatalf("bgp health row before any warning = %s, want healthy", status)
	}

	clk := newTestClock()
	sh := newTestSessionHealth("192.0.2.1", clk)
	sh.onStateChange(PeerStateStopped, PeerStateConnecting)
	clk.Add(testStuckTimeout + 20*time.Millisecond)

	if status := bgpHealthStatus(t); status != health.StatusDegraded {
		t.Fatalf("bgp health row with a stuck session = %s, want degraded", status)
	}

	sh.onStateChange(PeerStateConnecting, PeerStateEstablished)
	if status := bgpHealthStatus(t); status != health.StatusHealthy {
		t.Fatalf("bgp health row after Established = %s, want healthy", status)
	}
	sh.stop()
}

// bgpHealthStatus answers the status of the `bgp` row of the default health
// registry, failing the test when no such row is registered.
func bgpHealthStatus(t *testing.T) health.Status {
	t.Helper()
	for _, component := range health.Check().Components {
		if component.Name == reportSourceBGP {
			return component.Status
		}
	}
	t.Fatal("no bgp row in the health registry")
	return ""
}

// VALIDATES: AC-3 with AC-7 to AC-10, AC-13, AC-14 and AC-17 -- every BGP
// session raise carries the command that fixes its subject on the bus issue
// (report.Issue.Fix), which recentEventsDiagnostic draws as the row's fix
// (TestRecentEventsRendersRaiseFix proves the drawing).
// PREVENTS: a BGP row whose fix falls back to `show warnings` or `show errors`.
func TestBGPRaiseCarriesFix(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	const addr = "192.0.2.1"
	const peerFix = "ze show bgp peer | limit ip " + addr
	const maximumFix = "set bgp peer peer1 session family ipv4/unicast prefix maximum <n>"

	clk := newTestClock()
	sh := newTestSessionHealth(addr, clk)
	sh.onStateChange(PeerStateStopped, PeerStateConnecting)
	clk.Add(testStuckTimeout + 20*time.Millisecond)
	raisePrefixThreshold(addr, "bgp peer peer1", "ipv4/unicast", 80, 80, 100)
	raisePrefixHold(addr, "bgp peer peer1", "ipv4/unicast")
	raisePrefixStale(addr, "2020-01-01", clk.Now())

	warnings := map[string]string{
		codeDoctorBGPSessionStuck:    peerFix,
		CodeDoctorBGPPrefixThreshold: maximumFix,
		codeDoctorBGPPrefixHold:      maximumFix,
		CodeDoctorBGPPrefixStale:     "update bgp peer " + addr + " prefix",
	}
	for code, fix := range warnings {
		found := false
		for _, w := range report.Warnings() {
			if w.Code != code {
				continue
			}
			found = true
			if w.Fix != fix {
				t.Errorf("%s warning fix = %q, want %q", code, w.Fix, fix)
			}
		}
		if !found {
			t.Errorf("no %s warning raised", code)
		}
	}
	stuckNamesState := false
	for _, w := range report.Warnings() {
		if w.Code == codeDoctorBGPSessionStuck && strings.Contains(w.Message, PeerStateConnecting.String()) {
			stuckNamesState = true
		}
	}
	if !stuckNamesState {
		t.Errorf("the stuck warning does not name the FSM state %s: %v", PeerStateConnecting, report.Warnings())
	}

	raiseNotificationError("sent", addr, 6, 4)
	raiseNotificationError("received", addr, 6, 2)
	raiseSessionDropped(addr, "tcp-failure")
	raiseRouteCountAnomaly(addr, 200, 50)
	raiseSendHoldExpired(addr, 8*time.Minute)
	errorCodes := []string{
		codeDoctorBGPNotificationSent, codeDoctorBGPNotificationReceived,
		codeDoctorBGPSessionDropped, codeDoctorBGPRouteCountAnomaly, codeDoctorBGPSendHoldExpired,
	}
	for _, code := range errorCodes {
		found := false
		for _, e := range report.Errors(0) {
			if e.Code != code {
				continue
			}
			found = true
			if e.Fix != peerFix {
				t.Errorf("%s error fix = %q, want %q", code, e.Fix, peerFix)
			}
		}
		if !found {
			t.Errorf("no %s error raised", code)
		}
	}
	sh.stop()
}
