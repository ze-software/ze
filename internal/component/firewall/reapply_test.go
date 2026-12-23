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
