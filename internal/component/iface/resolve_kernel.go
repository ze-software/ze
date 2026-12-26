// Design: docs/architecture/iface/logical-name-resolution.md -- Linux control-plane device and index resolution
// Related: resolve.go -- atomic generation-stamped logical-name resolution
// Related: host_side.go -- the Linux device of an interface that lives outside Linux

package iface

import (
	"errors"
	"fmt"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// LinuxControlDevice identifies the Linux network device in Ze's network
// namespace that stands for a logical interface: both its Linux device name
// (for SO_BINDTODEVICE / net.InterfaceByName) and its Linux kernel ifindex
// (for socket multicast / AF_PACKET / kernel route programming).
type LinuxControlDevice struct {
	Name  string
	Index int
}

// LinuxControlBackend is an optional capability of an interface backend whose
// interfaces live outside Linux (such as VPP with LCP TAP pairs). A backend
// whose interfaces are native Linux devices ("kernel") does not implement it.
//
// LinuxControlDevice is safe for concurrent use and reads cached pair state
// without blocking on the data plane.
type LinuxControlBackend interface {
	// LinuxControlDevice answers the Linux control-plane device in Ze's
	// network namespace corresponding to the backend's interface index. It
	// MUST return an error (ideally an *opererr.Error naming the fix) when no
	// such Linux device exists in Ze's network namespace.
	LinuxControlDevice(index int) (LinuxControlDevice, error)
}

// LinuxIndexBackend is the legacy index-only capability kept temporarily until
// the VPP backend migrates to LinuxControlBackend in Phase 3 and callers finish
// migration in Phase 4.
type LinuxIndexBackend interface {
	// LinuxIndex answers the index of the Linux device that stands for the
	// interface at index, which is the backend's own. It MUST answer an error,
	// and never index, when there is none in the network namespace Ze runs in.
	LinuxIndex(index int) (int, error)
}

// ResolveLinuxControl resolves the logical interface name to the Linux
// control-plane device (name and kernel ifindex) in Ze's network namespace.
//
// On the "kernel" backend, it validates Binding.KernelIndex() (> 0) and
// non-empty OsName. On any other backend, it queries LinuxControlBackend; a
// non-kernel backend without LinuxControlBackend fails closed with an
// *opererr.Error.
func ResolveLinuxControl(name string) (LinuxControlDevice, error) {
	backend, backendName, binding, generation, err := globalResolver.resolveCaptured(name)
	if err != nil {
		return LinuxControlDevice{}, wrapInterfaceErr(name, err)
	}
	if backendName == kernelBackendName {
		idx, err := binding.KernelIndex()
		if err != nil {
			return LinuxControlDevice{}, err
		}
		if binding.OsName == "" {
			return LinuxControlDevice{}, fmt.Errorf("interface %q on backend %q resolved to an empty Linux device name", name, backendName)
		}
		return LinuxControlDevice{Name: binding.OsName, Index: idx}, nil
	}
	cb, ok := backend.(LinuxControlBackend)
	if !ok {
		var problem textbuf.Buffer
		problem.Str("interface \"").Str(name).Str("\" has no Linux control device on backend \"").Str(backendName).Byte('"')
		return LinuxControlDevice{}, opererr.New(
			problem.String(),
			"this interface backend does not expose Linux control-plane devices, so Linux sockets cannot bind to it",
			"set interface backend kernel",
		)
	}
	dev, err := cb.LinuxControlDevice(binding.Ifindex)
	if err != nil {
		return LinuxControlDevice{}, wrapInterfaceErr(name, err)
	}
	if backendGenerationChanged(generation) {
		return LinuxControlDevice{}, fmt.Errorf("iface: backend %q changed while resolving Linux control device for %q; retry after interface reload completes", backendName, name)
	}
	if dev.Name == "" {
		return LinuxControlDevice{}, fmt.Errorf("interface %q: backend %q returned an empty Linux control device name", name, backendName)
	}
	if dev.Index <= 0 {
		return LinuxControlDevice{}, fmt.Errorf("interface %q: backend %q returned invalid Linux control ifindex %d (must be > 0)", name, backendName, dev.Index)
	}
	return dev, nil
}

// ResolveLinuxIndex returns the Linux kernel ifindex of the logical interface
// name, for a caller that programs the Linux kernel (such as fib kernel or RA
// default-route inspection). It captures backend, name, and generation
// atomically, enforces ifindex > 0 on "kernel", delegates to
// LinuxControlBackend (or legacy LinuxIndexBackend during Phase 3 migration)
// on non-kernel backends, and fails closed otherwise.
func ResolveLinuxIndex(name string) (int, error) {
	backend, backendName, binding, generation, err := globalResolver.resolveCaptured(name)
	if err != nil {
		if errors.Is(err, ErrNoBackendLoaded) {
			return 0, fmt.Errorf("interface %q: no interface backend loaded; add an `interface { backend ... }` stanza so a route next-hop interface can be resolved: %w", name, err)
		}
		return 0, wrapInterfaceErr(name, err)
	}
	if backendName == kernelBackendName {
		return binding.KernelIndex()
	}
	if cb, ok := backend.(LinuxControlBackend); ok {
		dev, err := cb.LinuxControlDevice(binding.Ifindex)
		if err != nil {
			return 0, wrapInterfaceErr(name, err)
		}
		if backendGenerationChanged(generation) {
			return 0, fmt.Errorf("iface: backend %q changed while resolving Linux index for %q; retry after interface reload completes", backendName, name)
		}
		if dev.Index <= 0 {
			return 0, fmt.Errorf("interface %q: backend %q returned invalid Linux ifindex %d (must be > 0)", name, backendName, dev.Index)
		}
		return dev.Index, nil
	}
	if legacy, ok := backend.(LinuxIndexBackend); ok {
		linux, err := legacy.LinuxIndex(binding.Ifindex)
		if err != nil {
			return 0, wrapInterfaceErr(name, err)
		}
		if backendGenerationChanged(generation) {
			return 0, fmt.Errorf("iface: backend %q changed while resolving Linux index for %q; retry after interface reload completes", backendName, name)
		}
		if linux <= 0 {
			return 0, fmt.Errorf("interface %q: backend %q returned invalid Linux ifindex %d (must be > 0)", name, backendName, linux)
		}
		return linux, nil
	}
	var problem textbuf.Buffer
	problem.Str("interface \"").Str(name).Str("\" has no Linux interface index on backend \"").Str(backendName).Byte('"')
	return 0, opererr.New(
		problem.String(),
		"this interface backend does not expose Linux devices, so kernel routes cannot use its index",
		"set interface backend kernel",
	)
}

func wrapInterfaceErr(name string, err error) error {
	return fmt.Errorf("interface %q: %w", name, err)
}

// backendGenerationChanged reports whether activeBackendGeneration advanced
// since generation was captured.
func backendGenerationChanged(generation uint64) bool {
	backendsMu.Lock()
	changed := activeBackendGeneration != generation
	backendsMu.Unlock()
	return changed
}
