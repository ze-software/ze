//go:build linux

// Design: docs/architecture/iface/management.md -- what a host sees of a packet a network instance refuses
// Related: iface_packets_fixture.go -- the fixtures that ask who sent an ICMP error
// Related: iface_packets_source_other.go -- the same on a system with no error queue

package fixture

import (
	"errors"
	"fmt"
	"net"
	"net/netip"

	"golang.org/x/sys/unix"
)

const (
	// extendedErrorOctets is the size of struct sock_extended_err. The socket address of
	// the router that sent the ICMP error follows it.
	extendedErrorOctets = 16
	// packetErrorsRead bounds the errors read of one socket.
	packetErrorsRead = 16
)

// watchPacketErrors asks the kernel to queue the ICMP errors of conn with the address of
// the router that sent each of them.
func watchPacketErrors(conn *net.UDPConn) error {
	remote := conn.RemoteAddr()
	raw, err := conn.SyscallConn()
	if err != nil {
		return fmt.Errorf("reach the socket to %s: %w", remote, err)
	}
	level, option := unix.IPPROTO_IPV6, unix.IPV6_RECVERR
	if address, ok := remote.(*net.UDPAddr); ok && address.IP.To4() != nil {
		level, option = unix.IPPROTO_IP, unix.IP_RECVERR
	}
	var refused error
	if err := raw.Control(func(fd uintptr) {
		refused = unix.SetsockoptInt(int(fd), level, option, 1)
	}); err != nil {
		return fmt.Errorf("reach the socket to %s: %w", remote, err)
	}
	if refused != nil {
		return fmt.Errorf("ask for the ICMP errors of %s: %w", remote, refused)
	}
	return nil
}

// packetErrorSource answers the address of the router that sent the last ICMP error
// conn has queued, and "" when none is queued. The host queues its own errors too, with
// its own address: an address nobody answers for on the link is one.
func packetErrorSource(conn *net.UDPConn) (string, error) {
	raw, err := conn.SyscallConn()
	if err != nil {
		return "", fmt.Errorf("reach the socket to %s: %w", conn.RemoteAddr(), err)
	}
	var source string
	var refused error
	if err := raw.Control(func(fd uintptr) {
		payload, control := make([]byte, 512), make([]byte, 512)
		for range packetErrorsRead {
			_, size, _, _, err := unix.Recvmsg(int(fd), payload, control, unix.MSG_ERRQUEUE|unix.MSG_DONTWAIT)
			if errors.Is(err, unix.EINTR) {
				continue
			}
			if errors.Is(err, unix.EAGAIN) {
				return // The queue is empty.
			}
			if err != nil {
				refused = err
				return
			}
			if from := packetErrorRouter(control[:size]); from != "" {
				source = from
			}
		}
	}); err != nil {
		return "", fmt.Errorf("reach the socket to %s: %w", conn.RemoteAddr(), err)
	}
	if refused != nil {
		return "", fmt.Errorf("read the ICMP errors of %s: %w", conn.RemoteAddr(), refused)
	}
	return source, nil
}

// packetErrorRouter reads the address of the router from the control messages of one
// queued error.
func packetErrorRouter(control []byte) string {
	messages, err := unix.ParseSocketControlMessage(control)
	if err != nil {
		return ""
	}
	for _, message := range messages {
		var first, last int // The octets of the address in its struct sockaddr.
		switch {
		case message.Header.Level == unix.IPPROTO_IP && message.Header.Type == unix.IP_RECVERR:
			first, last = extendedErrorOctets+4, extendedErrorOctets+8
		case message.Header.Level == unix.IPPROTO_IPV6 && message.Header.Type == unix.IPV6_RECVERR:
			first, last = extendedErrorOctets+8, extendedErrorOctets+24
		default:
			continue
		}
		if len(message.Data) < last {
			continue
		}
		if router, ok := netip.AddrFromSlice(message.Data[first:last]); ok && !router.IsUnspecified() {
			return router.String()
		}
	}
	return ""
}
