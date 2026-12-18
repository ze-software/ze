// Design: docs/contributing/patching-the-standard-library.md -- vendored nftables tproxy unmarshal fix

package vendorpatch

import "testing"

// VALIDATES: google-nftables-tproxy-unmarshal.patch is present and applied in
// vendor/github.com/google/nftables/expr/expr.go and tproxy.go.
// PREVENTS: a re-vendor or deletion from dropping the exprFromName socket/tproxy
// registration or NFTA_TPROXY_FAMILY u32 decode fix that rule readback depends on.
func TestGoogleNftablesTProxyUnmarshalPatchApplied(t *testing.T) {
	assertVendorPatchApplied(t, Dir+"/google-nftables-tproxy-unmarshal.patch", vendorPatchRecovery)
}
