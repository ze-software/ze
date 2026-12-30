//go:build !linux

// Design: docs/research/vpp-deployment-reference.md -- non-Linux stub for VPP exec memlock check.

package vpp

func defaultCheckExecVPPMemlock() (hasCapIPCLock bool, limitBytes uint64, err error) {
	return true, 0, nil
}
