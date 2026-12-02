//go:build ze_distro

// Design: docs/architecture/appliance/self-update.md -- build flavor metadata for signed binary update checks.
// Related: version.go, flavor_appliance.go, flavor_other.go -- build-tag flavor selection.

package version

const buildFlavor = "distro"
