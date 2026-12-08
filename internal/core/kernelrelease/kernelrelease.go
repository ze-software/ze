// Design: docs/architecture/doctor-and-health-checks.md -- Ze kernel identity from release suffix
//
// Every runtime kernel Ze builds declares CONFIG_LOCALVERSION="-ze" in
// deploy/kernel/runtime/runtime.config so its release string ends in "-ze". Both ze
// and le import this leaf package to classify a running or staged kernel
// release without duplicating the suffix or crossing the ze/le boundary.

// Package kernelrelease classifies Linux kernel release strings to distinguish
// Ze's own runtime kernel from a vendor distribution kernel.
package kernelrelease

import "strings"

// Suffix is the release suffix carried by every runtime kernel Ze builds. Its
// source is CONFIG_LOCALVERSION in deploy/kernel/runtime/runtime.config, pinned by
// TestZeKernelReleaseSuffixIsTheRuntimeConfigs.
const Suffix = "-ze"

// Identity classifies a Linux kernel release string.
//
// Zero is IdentityUnspecified so an uninitialized value can never pass as
// either Ze's kernel or a vendor kernel. An unreadable or empty release is
// IdentityUnknown, never IdentityVendor.
type Identity uint8

const (
	// IdentityUnspecified is the zero value. No classification ran.
	IdentityUnspecified Identity = iota
	// IdentityZe means the release ends with Suffix and is Ze's own kernel.
	IdentityZe
	// IdentityVendor means the release is a non-empty non-Ze kernel release.
	IdentityVendor
	// IdentityUnknown means the release was empty or unreadable, so kernel
	// identity could not be determined.
	IdentityUnknown
)

// String returns the human-readable name of id.
func (id Identity) String() string {
	switch id {
	case IdentityUnspecified:
		return "unspecified"
	case IdentityZe:
		return "ze"
	case IdentityVendor:
		return "vendor"
	case IdentityUnknown:
		return "unknown"
	default:
		panic("BUG: invalid kernel release identity")
	}
}

// Classify classifies release after trimming surrounding whitespace. An empty
// string returns IdentityUnknown, never IdentityVendor.
func Classify(release string) Identity {
	trimmed := strings.TrimSpace(release)
	if trimmed == "" {
		return IdentityUnknown
	}
	if strings.HasSuffix(trimmed, Suffix) {
		return IdentityZe
	}
	return IdentityVendor
}

// IsZe reports whether release identifies Ze's own runtime kernel.
func IsZe(release string) bool {
	return Classify(release) == IdentityZe
}
