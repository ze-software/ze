package firewall

import (
	"errors"
	"testing"

	"github.com/ze-software/ze/internal/core/report"
)

func reapplyWarned() bool {
	warnings := report.Warnings()
	for i := range warnings {
		if warnings[i].Source == reportSourceFirewall && warnings[i].Code == codeDoctorFirewallReapply {
			return true
		}
	}
	return false
}

// TestReapplyBackendGivesALostDataplaneItsTablesBack clears what the fake
// dataplane holds, as a restart does, and asks for the tables again.
// ReapplyBackend is new: nothing applied them before.
//
// VALIDATES: spec-vpp-failure-lifecycle D-8 -- every owner's tables come back, and only for the active backend.
// PREVENTS: a restarted dataplane that filters nothing until the next firewall commit.
func TestReapplyBackendGivesALostDataplaneItsTablesBack(t *testing.T) {
	resetBackends()
	resetTables()
	t.Cleanup(func() {
		_ = CloseBackend()
		resetBackends()
		resetTables()
		clearReapplyFailure()
	})

	var held []Table
	applies := 0
	dataplane := &countingBackend{onApply: func(d []Table) { applies++; held = d }}
	if err := RegisterBackend("dp", func() (Backend, error) { return dataplane, nil }); err != nil {
		t.Fatalf("RegisterBackend: %v", err)
	}
	if err := LoadBackend("dp"); err != nil {
		t.Fatalf("LoadBackend: %v", err)
	}
	for owner, name := range map[string]string{"firewall": "ze_fw", "test-owner": "ze_other"} {
		if err := RegisterTables(owner, []Table{{Name: name, Family: FamilyInet}}); err != nil {
			t.Fatalf("RegisterTables: %v", err)
		}
	}
	if err := ApplyAll(); err != nil {
		t.Fatalf("ApplyAll: %v", err)
	}

	held = nil
	if err := ReapplyBackend("dp"); err != nil {
		t.Fatalf("ReapplyBackend: %v", err)
	}
	if len(held) != 2 {
		t.Fatalf("the dataplane holds %d tables, want 2", len(held))
	}

	before := applies
	if err := ReapplyBackend("other"); err != nil {
		t.Fatalf("ReapplyBackend of an inactive backend: %v", err)
	}
	if applies != before {
		t.Error("a backend that is not active caused an apply")
	}

	dataplane.applyErr = errors.New("interface tun0 not found")
	if err := ReapplyBackend("dp"); !errors.Is(err, dataplane.applyErr) {
		t.Fatalf("ReapplyBackend = %v, want the dataplane's answer", err)
	}
	if !reapplyWarned() {
		t.Error("a failed reapply is not visible to ze doctor")
	}
	dataplane.applyErr = nil
	if err := ApplyAll(); err != nil {
		t.Fatalf("ApplyAll: %v", err)
	}
	if reapplyWarned() {
		t.Error("the finding stays after an apply that succeeded")
	}
}

func warningsByCode(code string) []report.Issue {
	var out []report.Issue
	warnings := report.Warnings()
	for i := range warnings {
		if warnings[i].Source == reportSourceFirewall && warnings[i].Code == code {
			out = append(out, warnings[i])
		}
	}
	return out
}

// VALIDATES: spec-vpp-nat44-pool-ownership AC-26 -- ReapplyBackendWithCause
// lets callers report a distinct doctor code, message, and fix without raising
// doctor-firewall-reapply, and clearReapplyFailure clears both causes on any
// subsequent successful apply (including an operator commit).
// PREVENTS: an interface-event reapply failure raising the VPP-restart finding
// or leaving its custom finding behind after a succeeding commit.
func TestReapplyBackendWithCauseReportsAndClearsDistinctFinding(t *testing.T) {
	const customCode = "doctor-firewall-test-custom-reapply"
	const customFix = "vppctl nat44 add address 203.0.113.5 del"

	resetBackends()
	resetTables()
	t.Cleanup(func() {
		_ = CloseBackend()
		resetBackends()
		resetTables()
		clearReapplyFailure()
	})

	dataplane := &countingBackend{}
	if err := RegisterBackend("dp", func() (Backend, error) { return dataplane, nil }); err != nil {
		t.Fatalf("RegisterBackend: %v", err)
	}
	if err := LoadBackend("dp"); err != nil {
		t.Fatalf("LoadBackend: %v", err)
	}
	if err := RegisterTables("firewall", []Table{{Name: "ze_fw", Family: FamilyIP}}); err != nil {
		t.Fatalf("RegisterTables: %v", err)
	}
	if err := ApplyAll(); err != nil {
		t.Fatalf("ApplyAll: %v", err)
	}

	dataplane.applyErr = errors.New("foreign pool address 203.0.113.5")
	causeFor := func(subject string) ReapplyCause {
		return ReapplyCause{
			ReportFailure: func(err error) ReapplyFinding {
				msg := "NAT reapply after interface " + subject + " failed: " + err.Error()
				report.RaiseWarningFix(reportSourceFirewall, customCode, subject, report.FitMessage(msg), customFix)
				return ReapplyFinding{Source: reportSourceFirewall, Code: customCode, Subject: subject}
			},
		}
	}

	// Custom cause raises only its own code, never doctor-firewall-reapply.
	if err := ReapplyBackendWithCause("dp", causeFor("wan0")); !errors.Is(err, dataplane.applyErr) {
		t.Fatalf("ReapplyBackendWithCause = %v, want %v", err, dataplane.applyErr)
	}
	if reapplyWarned() {
		t.Fatal("ReapplyBackendWithCause unexpectedly raised doctor-firewall-reapply")
	}
	got := warningsByCode(customCode)
	if len(got) != 1 || got[0].Subject != "wan0" || got[0].Fix != customFix {
		t.Fatalf("custom warnings = %+v, want one warning for wan0 with fix %q", got, customFix)
	}

	// Replacing subject under the same code clears the prior subject so warnings stay bounded.
	if err := ReapplyBackendWithCause("dp", causeFor("wan1")); !errors.Is(err, dataplane.applyErr) {
		t.Fatalf("second ReapplyBackendWithCause = %v, want %v", err, dataplane.applyErr)
	}
	got = warningsByCode(customCode)
	if len(got) != 1 || got[0].Subject != "wan1" {
		t.Fatalf("custom warnings after subject change = %+v, want single wan1 warning", got)
	}

	// Default VPP-restart ReapplyBackend still raises doctor-firewall-reapply alongside it.
	if err := ReapplyBackend("dp"); !errors.Is(err, dataplane.applyErr) {
		t.Fatalf("ReapplyBackend = %v, want %v", err, dataplane.applyErr)
	}
	if !reapplyWarned() {
		t.Fatal("ReapplyBackend did not raise doctor-firewall-reapply")
	}

	// A single successful ApplyAll clears BOTH doctor-firewall-reapply and the custom finding.
	dataplane.applyErr = nil
	if err := ApplyAll(); err != nil {
		t.Fatalf("ApplyAll after repair: %v", err)
	}
	if reapplyWarned() {
		t.Error("doctor-firewall-reapply remained after successful ApplyAll")
	}
	if left := warningsByCode(customCode); len(left) != 0 {
		t.Errorf("custom reapply warnings remained after successful ApplyAll: %+v", left)
	}
}
