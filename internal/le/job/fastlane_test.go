// Design: docs/architecture/core-design.md -- dedicated fast lane for lightweight single-package unit tests
package job

import "testing"

// VALIDATES: a FastLane job is admitted immediately even while general Slots
// are fully occupied by heavy jobs, a second concurrent FastLane job queues
// behind the first (fastLaneSlots == 1), a FastLane holder never consumes a
// general slot, and Overview reports the fast-lane holder without falsely
// reducing general Free slots.
// PREVENTS: short single-package unit tests waiting minutes behind multi-minute
// lint or heavy test jobs occupying the general slots.
func TestFastLaneAdmitsBesideFullGeneralSlotsAndCapsItsOwnConcurrency(t *testing.T) {
	detach(t)
	root := fixtureRepo(t)

	// Fill the single general slot with a live heavy job (lint).
	general := admission(t, root)
	general.Slots = 1
	generalTicket, err := general.Admit("lint", []string{"golangci-lint", "run"})
	if err != nil {
		t.Fatalf("admit general job: %v", err)
	}
	defer generalTicket.Release(0)

	// Another general job must see the general lane busy.
	generalBusy := admission(t, root)
	generalBusy.Slots = 1
	busyOut := generalBusy.claim(t.Context(), &pending{label: "lint-2", argv: []string{"golangci-lint", "run", "./b"}, tree: Unknown, key: "k2", unshared: true})
	if busyOut.state != stateBusy {
		t.Fatalf("second general job state = %v, want stateBusy", busyOut.state)
	}

	// A FastLane job must be admitted immediately despite the full general slot.
	fast1 := admission(t, root)
	fast1.Slots = 1
	fast1.FastLane = true
	fastTicket, err := fast1.Admit("unit-pkg", []string{"go", "test", "./internal/le/job/"})
	if err != nil {
		t.Fatalf("admit fast-lane job while general slots full: %v", err)
	}
	defer fastTicket.Release(0)

	// A second concurrent FastLane job must see the 1-slot fast lane busy.
	fast2 := admission(t, root)
	fast2.Slots = 1
	fast2.FastLane = true
	fastBusy := fast2.claim(t.Context(), &pending{label: "unit-pkg", argv: []string{"go", "test", "./internal/le/rfc/"}, tree: Unknown, key: "kf2", unshared: true, fastLane: true})
	if fastBusy.state != stateBusy {
		t.Fatalf("second fast-lane job state = %v, want stateBusy", fastBusy.state)
	}

	// Overview must list both holders and count only the general holder against
	// general Slots.
	view, err := general.Overview()
	if err != nil {
		t.Fatalf("Overview: %v", err)
	}
	if view.Occupied != 1 || view.Free != 0 {
		t.Errorf("Overview Occupied=%d Free=%d, want 1 and 0 (fast-lane holder must not double-count general slots)", view.Occupied, view.Free)
	}
	if len(view.Holders) != 2 {
		t.Fatalf("Overview Holders = %d, want 2 (1 general + 1 fast-lane)", len(view.Holders))
	}

	// Release the general slot while the fast-lane job is still running: a new
	// general job must immediately claim the freed general slot.
	generalTicket.Release(0)
	generalNext := admission(t, root)
	generalNext.Slots = 1
	nextTicket, err := generalNext.Admit("test-managed", []string{"go", "test", "./..."})
	if err != nil {
		t.Fatalf("admit general job while fast-lane job still holds fast lane: %v", err)
	}
	defer nextTicket.Release(0)

	view2, err := generalNext.Overview()
	if err != nil {
		t.Fatalf("Overview after general swap: %v", err)
	}
	foundFast := false
	for _, h := range view2.Holders {
		if h.FastLane {
			foundFast = true
		}
	}
	if !foundFast {
		t.Errorf("Overview did not mark fast-lane holder with FastLane=true: %+v", view2.Holders)
	}
}
