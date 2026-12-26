// Design: docs/contributing/patching-the-standard-library.md -- vendored GoVPP v26.06 statseg fix

package vendorpatch

import "testing"

// VALIDATES: govpp-z-stats-v26.patch is present and applied in
// vendor/go.fd.io/govpp/adapter/statsclient and vendor/go.fd.io/govpp/core.
// PREVENTS: a re-vendor or deletion from dropping VPP v26.06 STAT_DIR_TYPE_GAUGE
// mapping, UpdateDir symlink resolution, or [1][n_threads] worker vector-rate
// decoding.
func TestGovppStatsV26PatchApplied(t *testing.T) {
	assertVendorPatchApplied(t, Dir+"/govpp-z-stats-v26.patch", vendorPatchRecovery)
}
