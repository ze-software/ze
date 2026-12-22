// Design: docs/contributing/running-commands.md -- when the disk is full: the store trim
// Related: storetrim_test.go -- the trim tests whose seeds and helpers this one uses

package scratch

import (
	"testing"
	"time"
)

// TestTheCacheFloorIsNinetyMinutes holds the store trim to the owner's ruling
// of 2026-12-07 (plan/records/ruling-go-cache-floor-ninety-minutes.md): no
// cache entry younger than 90 minutes is removed, whatever the budget, and an
// older one is removed when the budget asks for it.
//
// VALIDATES: an entry 89 minutes old stays and one 91 minutes old goes, under
// a Go budget of zero and the production floor, on either side of the
// boundary, so the floor is 90 minutes and not three hours or less than 90.
// PREVENTS: the floor drifting back to three hours, where a busy machine
// wrote more than that day's 20G budget in the window no trim may touch, or shrinking
// below the 30 minutes an entry stays safe after Go last looked it up.
func TestTheCacheFloorIsNinetyMinutes(t *testing.T) {
	_, targets := checkoutOnly(t)
	cache := targets[0].path
	kept := seedEntry(t, cache, "a0kept-a", 89*time.Minute)
	removed := seedEntry(t, cache, "b0gone-a", 91*time.Minute)

	trimCaches(t.Context(), targets, budgetsOf(0, 1<<40, 1<<40), testPass(cacheEntryAgeFloor))

	if !exists(t, kept) {
		t.Errorf("an entry 89 minutes old was removed under the %v floor", cacheEntryAgeFloor)
	}
	if exists(t, removed) {
		t.Errorf("an entry 91 minutes old was kept under the %v floor and a budget of zero", cacheEntryAgeFloor)
	}
}
