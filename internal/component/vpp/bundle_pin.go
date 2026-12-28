// Design: docs/research/vpp-deployment-reference.md -- pinned VPP bundle identity compiled into Ze.
package vpp

const (
	// PinnedVPPVersion is the single VPP release Ze bundles and targets.
	PinnedVPPVersion = "26.06"
	// PinnedVPPSourceCommit is the upstream FD.io VPP git commit compiled into the bundle.
	PinnedVPPSourceCommit = "c3200b88dc46bd380f00a49ca3392a102cc1980b"
	// PinnedVPPPatchDigest is the SHA-256 digest of third_party/vpp-patches-v26.06/.
	PinnedVPPPatchDigest = "348543de7fd19e55c3d5f4ba62b5dce5e6b7d7086e647b3b63916b9dbb6b97b3"
)

// BundlePin identifies the exact VPP version, upstream commit, and Ze patch
// series a Ze build expects at runtime.
type BundlePin struct {
	Version      string
	SourceCommit string
	PatchDigest  string
}

// PinnedBundleIdentity returns the compiled VPP bundle identity for this build.
func PinnedBundleIdentity() BundlePin {
	return BundlePin{
		Version:      PinnedVPPVersion,
		SourceCommit: PinnedVPPSourceCommit,
		PatchDigest:  PinnedVPPPatchDigest,
	}
}
