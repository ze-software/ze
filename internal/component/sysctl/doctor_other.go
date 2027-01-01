// Design: docs/features/ai-first.md -- the writability probe the readiness check runs
// Overview: doctor.go -- checkSysctlProcfs, the one caller

//go:build !linux

package sysctl

import "os"

// statProcSysRoot stays silent off Linux because there is no /proc/sys tree.
// It is a variable for the same reason as its Linux twin: a test stands in an
// unavailable procfs root.
var statProcSysRoot = func(string) (os.FileInfo, error) {
	return nil, nil //nolint:nilnil // off Linux, procfs is absent and the check stays silent
}

// probeProcSysPath is the probe checkSysctlProcfs runs. Off Linux there is no
// /proc/sys to write, and the doctor runner's stub for this platform reported
// nothing, so the probe answers writable and the check stays silent. It is a
// variable for the same reason as its Linux twin: a test stands in a refusal.
var probeProcSysPath = func(string) (procSysVerdict, error) { return procSysWritable, nil }
