//go:build !linux

// Design: docs/architecture/container/runtime.md -- non-Linux stub for host doctor fix exports

package container

import "github.com/ze-software/ze/internal/component/config"

// HostDoctorFixesForTest returns nil on non-Linux hosts where Linux host doctor
// checks are not built.
func HostDoctorFixesForTest(*config.Tree) []DoctorFixEntry {
	return nil
}
