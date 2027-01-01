// Design: docs/contributing/patching-the-standard-library.md -- vendored GoVPP v26.06 binapi bindings

package vendorpatch

import "testing"

// VALIDATES: govpp-z-binapi-v26.patch is present and applied in
// vendor/go.fd.io/govpp/binapi.
// PREVENTS: a re-vendor or deletion from dropping VPP v26.06 binapi bindings
// regenerated in da9f32740c.
func TestGovppBinapiV26PatchApplied(t *testing.T) {
	assertVendorPatchApplied(t, Dir+"/govpp-z-binapi-v26.patch", vendorPatchRecovery)
}
