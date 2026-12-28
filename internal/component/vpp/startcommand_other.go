//go:build !linux

// Design: docs/research/vpp-deployment-reference.md -- non-Linux pidfd stub for host unit tests.
package vpp

func currentPidfdInode() (uint64, error) {
	return 0, nil
}
