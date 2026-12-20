// Design: docs/architecture/container/runtime.md -- cgroup v2 eBPF device allowlist registration
// Related: devices_linux.go -- setDevicesV2 implementation

package container

import "github.com/opencontainers/cgroups"

//nolint:gochecknoinits // registration: fills the cgroups v2 device hook without importing cgroups/systemd or cgroups/fs
func init() {
	cgroups.DevicesSetV2 = setDevicesV2
}
