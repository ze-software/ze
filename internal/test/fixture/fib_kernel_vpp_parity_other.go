//go:build !linux

// Design: docs/architecture/fib/fib-vpp-route-ownership.md -- non-Linux stub for kernel/VPP FIB parity fixture
// Related: fib_kernel_vpp_parity_fixture.go -- shared parity scenario, VPP runner, and observer
// Related: fib_kernel_vpp_parity_linux.go -- Linux kernel netlink implementation

package fixture

import (
	"context"
	"errors"
)

func runKernelParityRun(_ context.Context) (map[string]parityEffectiveRoute, error) {
	return nil, errors.New("plugin/fib-kernel-vpp-parity requires Linux")
}
