// Design: docs/architecture/fib/fib-vpp-route-ownership.md -- Kernel vs VPP FIB parity functional fixture registration
// Related: fib_kernel_vpp_parity_fixture.go -- shared parity scenario, VPP runner, and observer
// Related: fib_kernel_vpp_parity_linux.go -- Linux netlink kernel parity runner and inspector
// Related: fib_kernel_vpp_parity_other.go -- non-Linux stub

package fixture

func init() {
	Register("plugin/fib-kernel-vpp-parity", fibKernelVPPParityDriver)
	Register("plugin/fib-kernel-vpp-parity-observer", fibKernelVPPParityObserverDriver, StopsDaemon)
}
