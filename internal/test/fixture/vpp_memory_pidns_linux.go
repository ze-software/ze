// Design: docs/architecture/vpp-direct-start.md -- vm.memfd_noexec belongs to the pid namespace.
// Overview: register_vpp_memory.go -- the fixture that needs a namespace of its own.

//go:build linux

package fixture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"syscall"
)

const vppMemoryPIDNamespaceEnv = "ZE_VPP_MEMORY_IN_PIDNS"

// enterVPPMemoryPIDNamespace runs this fixture again as the first process of a
// new pid namespace, and answers false when that copy passed. In the copy it
// answers true, with a /proc of the namespace. The setting that the test changes
// then ends with the test, and no other process of the host sees it.
func enterVPPMemoryPIDNamespace(ctx context.Context) (bool, error) {
	if os.Getenv(vppMemoryPIDNamespaceEnv) == "1" {
		if err := syscall.Mount("", "/", "", syscall.MS_REC|syscall.MS_PRIVATE, ""); err != nil {
			return false, fmt.Errorf("test setup: make the mounts private: %w", err)
		}
		if err := syscall.Mount("proc", "/proc", "proc", 0, ""); err != nil {
			return false, fmt.Errorf("test setup: mount /proc of the pid namespace: %w", err)
		}
		return true, nil
	}
	if os.Getuid() != 0 {
		return false, errors.New("test setup: only root may set vm.memfd_noexec; the test declares caps=sys-admin and daemon=root")
	}
	command := exec.CommandContext(ctx, os.Args[0], os.Args[1:]...) //nolint:gosec // this same fixture, in a namespace of its own
	command.Stdin = os.Stdin
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	command.Env = append(os.Environ(), vppMemoryPIDNamespaceEnv+"=1")
	command.SysProcAttr = &syscall.SysProcAttr{Cloneflags: syscall.CLONE_NEWPID | syscall.CLONE_NEWNS}
	if err := command.Run(); err != nil {
		return false, fmt.Errorf("the fixture in its own pid namespace: %w", err)
	}
	return false, nil
}
