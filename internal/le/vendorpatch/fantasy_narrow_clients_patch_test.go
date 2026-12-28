// Design: docs/contributing/patching-the-standard-library.md -- vendored Fantasy SDK narrowing

package vendorpatch

import "testing"

// VALIDATES: fantasy-narrow-sdk-clients.patch is present and applied in
// vendor/charm.land/fantasy/providers/openai and providers/anthropic.
// PREVENTS: a re-vendor or deletion from pulling in all 25 OpenAI services,
// unused Anthropic services, AWS Bedrock/Google Vertex SDKs, or go-brrr.
func TestFantasyNarrowSDKClientsPatchApplied(t *testing.T) {
	assertVendorPatchApplied(t, Dir+"/fantasy-narrow-sdk-clients.patch", vendorPatchRecovery)
}
