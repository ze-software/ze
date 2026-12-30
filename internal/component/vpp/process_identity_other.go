//go:build !linux

// Design: docs/research/vpp-deployment-reference.md -- non-Linux stubs for systemd unit membership and pidfd signal.

package vpp

import "errors"

func terminatePeerDescriptor(d processDescriptor) error {
	if sig, ok := d.(signalableProcessDescriptor); ok {
		return sig.Kill()
	}
	return errors.New("vpp: pidfd_send_signal requires Linux")
}

func bestEffortPeerCgroup(*processWitness) (string, error) {
	return "", errors.New("vpp: systemd cgroup lookup requires Linux")
}

func defaultPeerInSystemdUnit(*processWitness, string) (bool, string, error) {
	return false, "", errors.New("vpp: systemd unit membership check requires Linux")
}

func defaultPeerInOtherReleaseUnit(*processWitness, StartRecord, string) (string, bool, error) {
	return "", false, nil
}
