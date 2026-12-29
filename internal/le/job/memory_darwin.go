// Design: docs/architecture/le-tooling.md -- the memory charged to a Mac job

package job

import (
	"errors"
	"fmt"
	"os"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

// A compressed page disappears from ps RSS but still counts against the
// process footprint. Query only this process group, without reading argv.
func sampleMemory(pgid int) (uint64, error) {
	group := pgid
	if pgid == 0 {
		group = syscall.Getpgrp()
	}
	// SysctlKinfoProcSlice repeats the size query on ENOMEM when the
	// group grows between the kernel's size and data replies.
	procs, err := unix.SysctlKinfoProcSlice("kern.proc.pgrp", group)
	if err != nil {
		return 0, fmt.Errorf("read process group %d: %w", group, err)
	}
	var total uint64
	for i := range procs {
		pid := int(procs[i].Proc.P_pid)
		if pgid == 0 {
			if pid != os.Getpid() {
				continue
			}
		}
		size, err := processFootprint(pid)
		if errors.Is(err, syscall.ESRCH) {
			continue // A short-lived compiler can exit between the two calls.
		}
		// The kernel hides a set-user-ID helper such as ps. It holds little
		// memory, and the host reserve still counts it.
		if errors.Is(err, syscall.EPERM) && procs[i].Eproc.Ucred.Uid != uint32(os.Geteuid()) { //nolint:gosec // A user id fits the kernel's uid_t.
			continue
		}
		if err != nil {
			return 0, fmt.Errorf("read footprint of pid %d: %w", pid, err)
		}
		total += size
	}
	return total, nil
}

// Darwin's proc_pid_rusage has no x/sys wrapper. XNU sys/proc_info_private.h
// assigns PROC_INFO_CALL_PIDRUSAGE 9. The SDK's sys/resource.h defines the
// RUSAGE_INFO_V0 layout for both Mac architectures.
func processFootprint(pid int) (uint64, error) {
	const (
		procInfoCallPIDRusage = 9
		rusageInfoV0          = 0
	)
	var usage struct {
		uuid      [16]byte
		_         [7]uint64 // user, system, idle wakes, interrupt wakes, pageins, wired, resident.
		footprint uint64
		_         [2]uint64 // process start and exit times.
	}
	_, _, errno := syscall.Syscall6(unix.SYS_PROC_INFO, procInfoCallPIDRusage, uintptr(pid), //nolint:staticcheck // x/sys has no proc_pid_rusage wrapper.
		rusageInfoV0, 0, uintptr(unsafe.Pointer(&usage)), unsafe.Sizeof(usage)) //nolint:gosec // The kernel writes only the aligned rusage_info_v0 buffer.
	if errno != 0 {
		return 0, errno
	}
	return usage.footprint, nil
}
