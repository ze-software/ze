// Design: docs/architecture/appliance/kernel-profiles.md -- TCP MD5 authentication on VRF sockets (non-Linux stub)
// Overview: network.go -- network abstraction layer

//go:build !linux

package network

import "net"

// setTCPMD5SigInDevice delegates to setTCPMD5Sig on non-Linux platforms where
// Linux VRF-scoped TCP_MD5SIG_EXT does not exist.
func setTCPMD5SigInDevice(fd int, addr net.IP, key, _ string) error {
	return setTCPMD5Sig(fd, addr, key)
}
