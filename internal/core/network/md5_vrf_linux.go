// Design: docs/architecture/core-design.md -- TCP MD5 authentication (RFC 2385) on Linux VRF sockets
// Overview: network.go -- network abstraction layer
// Related: md5_linux.go -- default-VRF TCP_MD5SIG option

//go:build linux

package network

import "net"

// setTCPMD5SigInDevice installs a TCP-MD5 signature key on a socket bound to a
// Linux VRF device via SO_BINDTODEVICE.
//
// Because Ze opens a dedicated SO_BINDTODEVICE-bound socket per VRF (never an
// unbound l3mdev_accept socket shared across VRFs), each VRF already owns its
// own kernel sk_md5sig_info table, so identical peer IPs in different VRFs carry
// independent keys without collision. Installing the key with TCP_MD5SIG
// (l3index = 0) matches both external peers arriving over enslaved VRF links
// (inet_sdif == vrf.ifindex, via Linux's l3index == 0 wildcard) and IPv4
// local-to-local loopback traffic inside the VRF (where inet_sdif == 0, which
// TCP_MD5SIG_EXT with TCP_MD5SIG_FLAG_IFINDEX rejects).
func setTCPMD5SigInDevice(fd int, addr net.IP, key, _ string) error {
	return setTCPMD5Sig(fd, addr, key)
}
