// Design: docs/contributing/running-commands.md -- "When the disk is full", the store trim
package scratch

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestTrimReportKeepsNamesApartFromTheirPaths VALIDATES: each store that the trim
// reports stands on one row that begins with its name and a space, whether the row
// is measured, skipped or refused.
// PREVENTS: a name as long as the column that runs into its path, as
// "commit-artifacts/path/tmp" and "export-vendorSKIP" did.
//
// Method: every liveness store of a checkout is rendered in each of the three
// forms, and the longest name has to be longer than the column of the caches.
func TestTrimReportKeepsNamesApartFromTheirPaths(t *testing.T) {
	stores := livenessRows(filepath.Join(t.TempDir(), "checkout"))
	longest := 0
	for i := range stores {
		longest = max(longest, len(stores[i].Name))
	}
	if longest < cacheNameWidth {
		t.Fatalf("the longest store name has %d characters, so no row tests a name past the %d of the cache column",
			longest, cacheNameWidth)
	}

	forms := map[string]func(*StoreTrim){
		"measured": func(*StoreTrim) {},
		"skipped":  func(store *StoreTrim) { store.Skipped = "nothing to trim" },
		"refused":  func(store *StoreTrim) { store.Refused = "not a size" },
	}
	for form, apply := range forms {
		t.Run(form, func(t *testing.T) {
			rows := append([]StoreTrim(nil), stores...)
			for i := range rows {
				apply(&rows[i])
			}
			text := trimReport{Automatic: storeTrimOn, Stores: rows}.Text()
			for i := range rows {
				var found int
				for line := range strings.SplitSeq(text, "\n") {
					if strings.HasPrefix(line, rows[i].Name+" ") {
						found++
					}
				}
				if found != 1 {
					t.Errorf("the store %q begins %d rows, want 1:\n%s", rows[i].Name, found, text)
				}
			}
		})
	}
}
