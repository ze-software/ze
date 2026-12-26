// Design: docs/contributing/running-commands.md -- export-vendor liveness trim
package scratch

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/le/procscan"
)

// VALIDATES: the export-vendor liveness row keeps the newest cached vendor tree
// even when all trees are older than exportVendorIdleAge, keeps young trees and
// argv-named trees, removes older stale trees and aged .tmp-* staging dirs, and
// leaves .lock untouched.
// PREVENTS: stale vendor tree caches or crashed launcher staging directories
// accumulating indefinitely under cache/export-vendor/.
func TestTrimExportVendor(t *testing.T) {
	now := time.Now()
	root := t.TempDir()
	vendorRoot := filepath.Join(root, "cache", "export-vendor")

	newest := strings.Repeat("a", 40)
	stale := strings.Repeat("b", 40)
	inUse := strings.Repeat("d", 40)
	staleTmp := ".tmp-" + strings.Repeat("e", 40) + "-123"
	youngTmp := ".tmp-" + strings.Repeat("f", 40) + "-456"

	// All trees are older than exportVendorIdleAge; newest must still stay warm.
	agedDir(t, filepath.Join(vendorRoot, newest), now, exportVendorIdleAge+time.Hour)
	agedDir(t, filepath.Join(vendorRoot, stale), now, exportVendorIdleAge+5*time.Hour)
	agedDir(t, filepath.Join(vendorRoot, inUse), now, exportVendorIdleAge+6*time.Hour)
	agedDir(t, filepath.Join(vendorRoot, staleTmp), now, buildStagingIdleAge+time.Hour)
	agedDir(t, filepath.Join(vendorRoot, youngTmp), now, 10*time.Minute)
	agedFile(t, filepath.Join(vendorRoot, ".lock"), now, exportVendorIdleAge+10*time.Hour)

	running := procscan.Process{
		PID:   99,
		Start: "b",
		Argv:  []string{"go", filepath.Join("export-vendor", inUse)},
	}
	row, removed := trimRowIn(t, root, exportVendorStore, now, running)
	want := []string{staleTmp, stale}
	slices.Sort(want)
	if !slices.Equal(removed, want) {
		t.Errorf("removed %v, want %v", removed, want)
	}
	if row.EntriesRemoved != len(want) || row.Error != "" || row.Skipped != "" {
		t.Errorf("export-vendor row = %+v, want %d removed and no error/skip", row, len(want))
	}
	for _, kept := range []string{newest, inUse, youngTmp, ".lock"} {
		if !exists(t, filepath.Join(vendorRoot, kept)) {
			t.Errorf("cache/export-vendor/%s was unexpectedly removed", kept)
		}
	}
	if _, err := os.Stat(filepath.Join(vendorRoot, stale)); !os.IsNotExist(err) {
		t.Errorf("stale vendor tree %s survived trim", stale)
	}
}
