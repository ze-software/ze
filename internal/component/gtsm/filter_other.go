//go:build !linux

// Design: docs/architecture/gtsm.md -- the ze_gtsm table an earlier process left
// Overview: filter_linux.go -- the implementation this stands in for

package gtsm

// kernelFilterHeld answers that the kernel holds no ze_gtsm table: only the
// nftables of Linux can hold one.
func kernelFilterHeld() (bool, error) { return false, nil }
