//go:build !ze_vpp

// Design: docs/architecture/plugin/plugin-system.md -- non-VPP stub for reload conformance

package all

import "testing"

func registerVPPConformanceEmulator(t *testing.T) {
	t.Helper()
}
