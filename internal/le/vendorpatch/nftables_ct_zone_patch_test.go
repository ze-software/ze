// Design: docs/contributing/patching-the-standard-library.md -- vendored nftables ct zone direction fix

package vendorpatch

import "testing"

// VALIDATES: google-nftables-ct-zone-direction.patch is present and applied in
// vendor/github.com/google/nftables/expr/ct.go.
// PREVENTS: a re-vendor or deletion from dropping 1-byte NFTA_CT_DIRECTION
// marshaling for CtKeyZONE or NFTA_CT_SREG and 1-byte NFTA_CT_DIRECTION
// unmarshaling that ze_vrf_conntrack apply and readback depend on.
func TestGoogleNftablesCtZoneDirectionPatchApplied(t *testing.T) {
	assertVendorPatchApplied(t, Dir+"/google-nftables-ct-zone-direction.patch", vendorPatchRecovery)
}
