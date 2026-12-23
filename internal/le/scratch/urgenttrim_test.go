package scratch

import (
	"testing"
	"time"

	gotoolchain "github.com/ze-software/ze/internal/le/go/toolchain"
)

// TestUrgentTrimRemovesTheOldestEntriesItNeeds proves the last step of a
// relief on an almost full disk.
//
// VALIDATES: asked for one byte it removes the oldest entry alone; asked for
// more than the cache holds it removes every entry past 30 minutes, keeps a
// younger one, and says what it kept.
// PREVENTS: a disk that fills while builds run and nothing may be removed, and
// an emergency emptying the whole cache when a part of it is enough.
func TestUrgentTrimRemovesTheOldestEntriesItNeeds(t *testing.T) {
	for _, tc := range []struct {
		name       string
		need       int64
		secondKept bool
	}{
		{name: "a little", need: 1, secondKept: true},
		{name: "everything", need: 1 << 40},
	} {
		t.Run(tc.name, func(t *testing.T) {
			manager, _ := isolatedManager(t)
			cache := gotoolchain.GoCache(manager.Root)
			oldest := seedEntry(t, cache, "a0old-a", 50*time.Minute)
			second := seedEntry(t, cache, "b0old-a", 40*time.Minute)
			young := seedEntry(t, cache, "c0new-a", 20*time.Minute)

			urgent := urgentTrimWith(manager.Root, tc.need, testPass(urgentEntryAge))

			if urgent.Error != "" {
				t.Fatalf("error = %q", urgent.Error)
			}
			if exists(t, oldest) {
				t.Error("the oldest entry was kept")
			}
			if exists(t, second) != tc.secondKept {
				t.Errorf("the second entry kept = %v, want %v", !tc.secondKept, tc.secondKept)
			}
			if !exists(t, young) {
				t.Error("an entry 20 minutes old was removed")
			}
			if (urgent.Unmet == "") != tc.secondKept {
				t.Errorf("unmet = %q", urgent.Unmet)
			}
		})
	}
}
