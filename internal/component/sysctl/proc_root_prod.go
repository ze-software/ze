//go:build linux && !zetest

// Design: docs/architecture/core-design.md -- shipped builds read and write /proc/sys directly
// Overview: backend_linux.go -- Linux /proc/sys backend
// Related: proc_root_zetest.go -- zetest sysctl root override

package sysctl

func forcedProcSysRoot() string {
	return ""
}
