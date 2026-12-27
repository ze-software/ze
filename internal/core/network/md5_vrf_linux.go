// Design: docs/architecture/core-design.md -- TCP MD5 authentication (RFC 2385) on Linux VRF sockets
// Overview: network.go -- network abstraction layer
// Related: md5_linux.go -- default-VRF TCP_MD5SIG option

//go:build linux

package network

import (
	"fmt"
	"net"

	"golang.org/x/sys/unix"
)

// setTCPMD5SigInDevice installs a TCP-MD5 signature key scoped to a Linux VRF
// device (TCP_MD5SIG_EXT with TCP_MD5SIG_FLAG_IFINDEX and the VRF master's
// ifindex). On Linux 5.6+ VRF sockets bound via SO_BINDTODEVICE, legacy
// TCP_MD5SIG installs keys under l3index 0 (the default table) and never
// matches VRF traffic; TCP_MD5SIG_EXT binds the key to the VRF master device so
// identical peer IPs in different VRFs carry distinct keys.
func setTCPMD5SigInDevice(fd int, addr net.IP, key, device string) error {
	if device == "" {
		return setTCPMD5Sig(fd, addr, key)
	}
	if len(key) > TCPMD5KeyMaxOctets {
		return fmt.Errorf("md5 key too long: %d bytes, max %d", len(key), TCPMD5KeyMaxOctets)
	}

	iface, err := net.InterfaceByName(device)
	if err != nil {
		return fmt.Errorf("md5 vrf device %q: %w", device, err)
	}
	sa, err := ipToSockaddrStorage(addr)
	if err != nil {
		return fmt.Errorf("md5 sockaddr: %w", err)
	}

	sig := unix.TCPMD5Sig{
		Addr:    sa,
		Flags:   unix.TCP_MD5SIG_FLAG_IFINDEX,
		Keylen:  uint16(len(key)),
		Ifindex: int32(iface.Index), //nolint:gosec // Linux kernel ifindex fits positive int32
	}
	copy(sig.Key[:], key)

	return unix.SetsockoptTCPMD5Sig(fd, unix.IPPROTO_TCP, unix.TCP_MD5SIG_EXT, &sig)
}
