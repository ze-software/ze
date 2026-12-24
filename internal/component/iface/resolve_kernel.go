// Design: docs/architecture/iface/logical-name-resolution.md -- the index for a route of Linux
// Related: resolve.go -- ResolveIndex, whose index belongs to the active backend
// Related: host_side.go -- the Linux device of an interface that lives outside Linux

package iface

import "fmt"

// LinuxIndexBackend is an optional capability of an interface backend whose
// interfaces live outside Linux. A backend whose interfaces are Linux devices
// does not implement it.
//
// LinuxIndex is safe for concurrent use and asks the data plane nothing, so a
// writer of routes can call it for each route.
type LinuxIndexBackend interface {
	// LinuxIndex answers the index of the Linux device that stands for the
	// interface at index, which is the backend's own. It MUST answer an error,
	// and never index, when there is none in the network namespace Ze runs in.
	LinuxIndex(index int) (int, error)
}

// ResolveLinuxIndex returns the index of the Linux device of the logical
// interface name, for a caller that programs the Linux kernel. ResolveIndex
// answers an index of the active backend, which in Linux names another device
// when that backend is VPP.
func ResolveLinuxIndex(name string) (int, error) {
	index, err := ResolveIndex(name)
	if err != nil {
		return 0, err
	}
	backend, outside := GetBackend().(LinuxIndexBackend)
	// refuse-by-default: guards LinuxIndexBackend -- a backend without it has Linux devices, so its index is theirs
	if !outside {
		return index, nil
	}
	linux, err := backend.LinuxIndex(index)
	if err != nil {
		return 0, fmt.Errorf("interface %q: %w", name, err)
	}
	return linux, nil
}
