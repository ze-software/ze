// Design: docs/architecture/l2tp/subscriber-session-model.md -- accounting counts the original PPP unit, never a name.
// Related: acct_health.go -- recordCountersOmitted, clearCountersOmitted, checkAccountingHealth
// Related: acct_counter_source_test.go -- the counter-source fixtures these tests drive
package l2tpauthradius

import (
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/l2tp"
	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	subevents "github.com/ze-software/ze/internal/component/l2tp/subscriber/events"
	"github.com/ze-software/ze/internal/component/radius"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// counterFindings answers the accounting check's findings under the counters
// code that name one Acct-Session-Id, through the provider's runtime callback.
func counterFindings(t *testing.T, acctSessID string) []rpc.DoctorCheckDiagnostic {
	t.Helper()
	findings, err := checkRuntimeHealth(acctHealthCheckName)
	if err != nil {
		t.Fatal(err)
	}
	var named []rpc.DoctorCheckDiagnostic
	for _, finding := range findings {
		if finding.Code != codeRADIUSAccountingCounters {
			continue
		}
		if !strings.Contains(finding.Message, acctSessID) {
			continue
		}
		named = append(named, finding)
	}
	return named
}

// TestCounterOmissionIsADoctorFinding proves that a Stop sent without traffic
// counters reaches ze doctor under its own code, not only the log.
//
// VALIDATES: when PPP's final measurement does not arrive within
// acctTerminalBound, the runtime check l2tp-radius-accounting answers one
// finding under doctor-radius-accounting-counters that names the session's
// Acct-Session-Id, the cause, and the fix command; the check declares the code.
// PREVENTS: a billing record that lost its octets being visible only to an
// operator who reads the log, with nothing in ze doctor to find it by.
func TestCounterOmissionIsADoctorFinding(t *testing.T) {
	t.Cleanup(func() { report.ClearSource(Name) })
	saved := acctTerminalBound
	acctTerminalBound = 50 * time.Millisecond
	t.Cleanup(func() { acctTerminalBound = saved })
	unit := newAcctUnitCapture(fixedAcctUnit(unitCounters(0, 0, 0, 0), nil))
	useAcctCaptures(t, func(l2tp.SessionSelector) (l2tp.CapturedSession, error) { return unit, nil })
	acct, capture := newCounterAccounting(t, time.Hour)

	acct.onSessionIPAssigned(sourceAssignment("unmeasured-doctor", firstNetworkLifetime(t), measuredSample(100, 200, 1, 2)))
	start := waitSourceRecord(t, capture, radius.AcctStatusStart, "unmeasured-doctor")
	if found := counterFindings(t, start.sessionID); len(found) != 0 {
		t.Fatalf("a finding before any record omitted counters: %+v", found)
	}
	acct.onSessionDown(sourceDown())
	assertCounterAttrs(t, waitSourceRecord(t, capture, radius.AcctStatusStop, "unmeasured-doctor"), nil)

	// The finding is raised while the Stop is built, so it exists once the
	// Stop is on the wire.
	found := counterFindings(t, start.sessionID)
	if len(found) != 1 {
		t.Fatalf("findings for %s = %+v, want one under %s", start.sessionID, found, codeRADIUSAccountingCounters)
	}
	if !strings.Contains(found[0].Message, "final measurement") {
		t.Fatalf("finding %q does not name the cause", found[0].Message)
	}
	if found[0].Fix != acctCountersFix {
		t.Fatalf("finding fix = %q, want %q", found[0].Fix, acctCountersFix)
	}
	if !slices.Contains(acctHealthDeclaration().Codes, codeRADIUSAccountingCounters) {
		t.Fatalf("check %s does not declare %s", acctHealthCheckName, codeRADIUSAccountingCounters)
	}
}

// TestCounterOmissionClearsWhenALaterInterimCarriesCounters proves that an
// Interim omission is settled by the next record that carries counters.
//
// VALIDATES: an Interim whose live read of the PPP unit failed raises the
// session's finding; once reads succeed, the next Interim carries the
// cumulative counters and the finding is gone from the runtime check.
// PREVENTS: a stale finding that outlives its cause and sends an operator to
// investigate a session whose billing record is complete again, and an
// unbounded set of findings for sessions that recovered.
func TestCounterOmissionClearsWhenALaterInterimCarriesCounters(t *testing.T) {
	t.Cleanup(func() { report.ClearSource(Name) })
	var readable atomic.Bool
	unit := newAcctUnitCapture(func() (ppp.SessionCounters, error) {
		if readable.Load() {
			return unitCounters(1500, 2500, 15, 25), nil
		}
		return ppp.SessionCounters{}, errors.New("original unit counter read failed")
	})
	useAcctCaptures(t, func(l2tp.SessionSelector) (l2tp.CapturedSession, error) { return unit, nil })
	acct, capture := newCounterAccounting(t, 200*time.Millisecond)

	acct.onSessionIPAssigned(sourceAssignment("recovers", firstNetworkLifetime(t), measuredSample(100, 200, 1, 2)))
	start := waitSourceRecord(t, capture, radius.AcctStatusStart, "recovers")
	capture.waitForCounterRecord(t, "Interim without counters", func(p capturedAcct) bool {
		return p.statusType == radius.AcctStatusInterimUpdate && p.sessionID == start.sessionID && hasCounterAttrs(p, nil)
	})
	found := counterFindings(t, start.sessionID)
	if len(found) != 1 {
		t.Fatalf("findings after the failed read = %+v, want one under %s", found, codeRADIUSAccountingCounters)
	}
	if !strings.Contains(found[0].Message, "original unit counter read failed") {
		t.Fatalf("finding %q does not carry the read's cause", found[0].Message)
	}

	readable.Store(true)
	// The finding is cleared while the Interim is built, so it is gone once
	// that Interim is on the wire.
	recovered := counterAttrs(iface.InterfaceStats{RxBytes: 1400, TxBytes: 2300, RxPackets: 14, TxPackets: 23})
	capture.waitForCounterRecord(t, "Interim with counters", func(p capturedAcct) bool {
		return p.statusType == radius.AcctStatusInterimUpdate && p.sessionID == start.sessionID && hasCounterAttrs(p, recovered)
	})
	if found := counterFindings(t, start.sessionID); len(found) != 0 {
		t.Fatalf("finding survived an Interim that carried counters: %+v", found)
	}
}

// issuedAcctSessionID answers the Acct-Session-Id the accountant issued the
// session subscriberID names.
func issuedAcctSessionID(t *testing.T, acct *radiusAcct, subscriberID string) string {
	t.Helper()
	acct.mu.Lock()
	sess := acct.sessions[subscriberID]
	acct.mu.Unlock()
	if sess == nil {
		t.Fatalf("no accounting record for %s", subscriberID)
	}
	return sess.acctSessID
}

// wantAcctFinding fails unless ze doctor's accounting check answers a finding
// under code whose message opens with subject.
func wantAcctFinding(t *testing.T, code, subject string) {
	t.Helper()
	findings, err := checkRuntimeHealth(acctHealthCheckName)
	if err != nil {
		t.Fatal(err)
	}
	for _, finding := range findings {
		if finding.Code != code {
			continue
		}
		if strings.HasPrefix(finding.Message, subject+": ") {
			return
		}
	}
	t.Fatalf("no %s finding named %q: %+v", code, subject, findings)
}

// acctLogLines decodes every JSON line the package logger wrote to logs.
func acctLogLines(t *testing.T, logs *coaLockedLog) []map[string]any {
	t.Helper()
	var lines []map[string]any
	for raw := range strings.Lines(logs.text()) {
		var line map[string]any
		if err := json.Unmarshal([]byte(raw), &line); err != nil {
			t.Fatalf("decode log line %q: %v", raw, err)
		}
		lines = append(lines, line)
	}
	return lines
}

// wantAcctLogFields fails unless a line was logged under code for acctSessID,
// and every such line carries each field of want and none of absent.
func wantAcctLogFields(t *testing.T, lines []map[string]any, code, acctSessID string, want map[string]any, absent ...string) {
	t.Helper()
	matched := 0
	for _, line := range lines {
		if line["code"] != code {
			continue
		}
		if line["acct-session-id"] != acctSessID {
			continue
		}
		matched++
		for key, value := range want {
			if line[key] != value {
				t.Fatalf("%s line for %s: %s = %v, want %v: %v", code, acctSessID, key, line[key], value, line)
			}
		}
		for _, key := range absent {
			if _, found := line[key]; found {
				t.Fatalf("%s line for %s carries %s: %v", code, acctSessID, key, line)
			}
		}
	}
	if matched == 0 {
		t.Fatalf("no %s log line for %s among %v", code, acctSessID, lines)
	}
}

// TestAccountingFindingNamesPPPoESession names each accounting finding of a
// PPPoE session the way `show pppoe session | limit id <sid>` takes it (AC-28).
//
// VALIDATES: a PPPoE session (eth3, PPPoE session 7) whose counter baseline
// PPP could not read, accounted against a server that never answers, draws a
// doctor-radius-accounting-counters and a
// doctor-radius-accounting-unacknowledged finding, each named
// pppoe:eth3-7 <acct-session-id>, and each warning line of both codes
// carries interface eth3 and pppoe-session 7 and no tunnel or session field;
// an L2TP session (tunnel 8, session 9) under the same two faults keeps
// l2tp:8-9 <acct-session-id> and the tunnel and session fields.
// PREVENTS: a PPPoE finding named l2tp:0-0, which names no session the
// operator can show and reads alike for every PPPoE session.
// MUTATION: acctHealthSubject (acct_health.go) naming every session by its
// tunnel and session labels turns the PPPoE subjects red; logLabels doing
// the same turns the PPPoE log fields red.
func TestAccountingFindingNamesPPPoESession(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	logs := &coaLockedLog{}
	previous := loggerPtr.Load()
	loggerPtr.Store(slog.New(slog.NewJSONHandler(logs, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { loggerPtr.Store(previous) })
	unit := newAcctUnitCapture(fixedAcctUnit(unitCounters(0, 0, 0, 0), nil))
	var pppoeBinds, l2tpBinds atomic.Int32
	useCounterSource(t, subscriber.AccessPPPoE, fixedCounterSource(unit, &pppoeBinds))
	useCounterSource(t, subscriber.AccessL2TP, fixedCounterSource(unit, &l2tpBinds))
	acct := newDeadServerAcct(t)
	// The test stops the accountant itself before it reads the findings; the
	// cleanup stops it only when a fatal assertion ended the test first.
	stopAcct := sync.OnceFunc(acct.Stop)
	t.Cleanup(stopAcct)

	pppoeSess := pppoeAcctSession(3, "eth3", 7, "pppoe-findings")
	l2tpSess := l2tpAcctSession("l2tp-0f0e0d0c0b0a09080706050403020100", 8, 9, "l2tp-findings")
	// No BaselineCounters: PPP read no baseline, so the assignment raises
	// the counters finding, and every record omits its counters.
	for _, sess := range []subscriber.Session{pppoeSess, l2tpSess} {
		acct.onSessionIPAssigned(&subevents.SessionIPAssignedPayload{
			Session: sess, Address: acctFixtureAddress, NetworkLifetime: firstNetworkLifetime(t),
		})
	}
	pppoeID := issuedAcctSessionID(t, acct, pppoeSess.ID)
	l2tpID := issuedAcctSessionID(t, acct, l2tpSess.ID)
	// Stop returns once every task has sent its Stop, so each record no
	// server acknowledged has logged its line and raised its finding.
	stopAcct()

	wantAcctFinding(t, codeRADIUSAccountingCounters, "pppoe:eth3-7 "+pppoeID)
	wantAcctFinding(t, codeRADIUSAccountingUnacknowledged, "pppoe:eth3-7 "+pppoeID)
	wantAcctFinding(t, codeRADIUSAccountingCounters, "l2tp:8-9 "+l2tpID)
	wantAcctFinding(t, codeRADIUSAccountingUnacknowledged, "l2tp:8-9 "+l2tpID)
	lines := acctLogLines(t, logs)
	for _, code := range []string{codeRADIUSAccountingCounters, codeRADIUSAccountingUnacknowledged} {
		wantAcctLogFields(t, lines, code, pppoeID,
			map[string]any{"interface": "eth3", "pppoe-session": float64(7)}, "tunnel", "session")
		wantAcctLogFields(t, lines, code, l2tpID,
			map[string]any{"tunnel": float64(8), "session": float64(9)}, "interface", "pppoe-session")
	}
}
