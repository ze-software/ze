// Design: docs/architecture/iface/management.md -- VRF devices, their members and sockets
// Overview: vrfnet.go -- Listen, Dial, and bindControl for VRF-bound sockets

package vrfnet

import (
	"context"
	"errors"
	"fmt"
	"net"

	"github.com/ze-software/ze/internal/core/networkinstance"
)

const (
	protoUDP  = "udp"
	protoUDP4 = "udp4"
	protoUDP6 = "udp6"
)

func isUDPNetwork(nw string) bool {
	switch nw {
	case protoUDP, protoUDP4, protoUDP6:
		return true
	default:
		return false
	}
}

// ListenUDP opens an unconnected UDP socket inside the network instance with
// device. An empty device opens the socket in the default instance. When device
// is non-empty, ListenUDP never falls back to the default instance if binding to
// device fails.
func ListenUDP(ctx context.Context, device, nw string, laddr *net.UDPAddr) (*net.UDPConn, error) {
	if !isUDPNetwork(nw) {
		return nil, fmt.Errorf("vrfnet.ListenUDP: unsupported network %q", nw)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if device == "" {
		return net.ListenUDP(nw, laddr)
	}
	addrStr := ":0"
	if laddr != nil {
		addrStr = laddr.String()
	}
	lc := net.ListenConfig{Control: bindControl(device)}
	pkt, err := lc.ListenPacket(ctx, nw, addrStr)
	if err != nil {
		return nil, err
	}
	conn, ok := pkt.(*net.UDPConn)
	if !ok {
		_ = pkt.Close() //nolint:errcheck // best-effort cleanup of mismatched packet conn
		return nil, fmt.Errorf("vrfnet.ListenUDP: expected *net.UDPConn, got %T", pkt)
	}
	return conn, nil
}

// DialUDP opens a connected UDP socket from inside the network instance with
// device. An empty device dials in the default instance. DialUDP accepts
// numeric IP addresses only and refuses any hostname before invoking net.Dialer.
// When device is non-empty, DialUDP never falls back to the default instance if
// binding to device fails.
func DialUDP(ctx context.Context, device, nw string, laddr, raddr *net.UDPAddr) (*net.UDPConn, error) {
	if !isUDPNetwork(nw) {
		return nil, fmt.Errorf("vrfnet.DialUDP: unsupported network %q", nw)
	}
	if raddr == nil {
		return nil, errors.New("vrfnet.DialUDP: remote address is nil")
	}
	target := raddr.String()
	if err := requireDialIPAddress(nw, target); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if device == "" {
		return net.DialUDP(nw, laddr, raddr)
	}
	dialer := net.Dialer{Control: bindControl(device)}
	if laddr != nil {
		dialer.LocalAddr = laddr
	}
	conn, err := dialer.DialContext(ctx, nw, target)
	if err != nil {
		return nil, err
	}
	udpConn, ok := conn.(*net.UDPConn)
	if !ok {
		_ = conn.Close() //nolint:errcheck // best-effort cleanup of mismatched conn
		return nil, fmt.Errorf("vrfnet.DialUDP: expected *net.UDPConn, got %T", conn)
	}
	return udpConn, nil
}

// DeviceIndex returns the OS interface index for device, or 0 for the default
// network instance (empty or "default").
func DeviceIndex(device string) (int, error) {
	if device == "" {
		return 0, nil
	}
	if device == networkinstance.DefaultName {
		return 0, nil
	}
	iface, err := net.InterfaceByName(device)
	if err != nil {
		return 0, err
	}
	return iface.Index, nil
}
