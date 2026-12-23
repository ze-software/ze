// Design: docs/architecture/cli/command-namespacing.md -- show network instance reads named instances from the kernel
// Related: kernel.go -- kernelReader, which readKernelLinks is
// Related: kernel_linux.go -- the read on Linux

//go:build !linux

package networkinstance

import "runtime"

// readKernelLinks refuses: a named instance exists on Linux only.
func readKernelLinks(instance string) ([]kernelLink, error) {
	return nil, systemRefusal(runtime.GOOS, instance)
}
