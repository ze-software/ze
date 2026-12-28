//go:build !linux

// Design: docs/research/vpp-deployment-reference.md -- non-Linux stubs for systemd unit membership and pidfd signal.

package vpp

import "errors"

func terminatePeerDescriptor(processDescriptor) error {
	return errors.New("vpp: pidfd_send_signal requires Linux")
}

func defaultPeerInSystemdUnit(int, string) (bool, error) {
	return false, errors.New("vpp: systemd unit membership check requires Linux")
}
