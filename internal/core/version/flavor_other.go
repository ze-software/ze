//go:build !ze_distro && !ze_appliance

// Design: docs/architecture/appliance/self-update.md -- build flavor metadata for signed binary update checks.
// Related: version.go, flavor_distro.go, flavor_appliance.go -- build-tag flavor selection.

package version

const buildFlavor = "dev"
