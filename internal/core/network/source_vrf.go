// Design: docs/architecture/config/yang-config-design.md -- explicit outbound source-address
// Related: source.go -- SourceAddress, ListenUDP, DialUDP, DialUDPContext
// Related: network.go -- RealDialer and NormalizeDevice

package network

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"strconv"

	"github.com/ze-software/ze/internal/core/network/source"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

// NormalizeDevice returns the VRF device name for instance, or "" for the
// default network instance ("" or "default").
func NormalizeDevice(instance string) string {
	if isDefaultInstance(instance) {
		return ""
	}
	return instance
}

func resolveSourceForDevice(nw string, src SourceAddress) (*net.UDPAddr, error) {
	tcpAddr, err := src.LocalTCPAddr()
	if err != nil {
		return nil, err
	}
	if tcpAddr == nil {
		// refuse-by-default: guards vrfnet.ListenUDP and vrfnet.DialUDP -- SourceAuto leaves laddr nil so the OS chooses.
		return nil, nil //nolint:nilnil // SourceAuto leaves laddr nil so the operating system chooses
	}
	unmapped := src.Addr().Unmap()
	if nw == protoUDP4 && !unmapped.Is4() {
		return nil, fmt.Errorf("%w: source-address %s is not an IPv4 address for %s",
			ErrSourceFamilyMismatch, unmapped, nw)
	}
	if nw == protoUDP6 && !unmapped.Is6() {
		return nil, fmt.Errorf("%w: source-address %s is not an IPv6 address for %s",
			ErrSourceFamilyMismatch, unmapped, nw)
	}
	return &net.UDPAddr{IP: tcpAddr.IP}, nil
}

// ListenUDPInDevice opens an unconnected UDP socket bound according to src
// inside the named network instance device. When device is empty or "default",
// it delegates to ListenUDP. Named devices never fall back to the default
// instance if binding fails.
func ListenUDPInDevice(nw string, src SourceAddress, device string) (*net.UDPConn, error) {
	dev := NormalizeDevice(device)
	if dev == "" {
		return source.ListenUDP(nw, src)
	}
	laddr, err := resolveSourceForDevice(nw, src)
	if err != nil {
		return nil, err
	}
	conn, err := vrfnet.ListenUDP(context.Background(), dev, nw, laddr)
	if err != nil {
		if laddr != nil {
			return nil, fmt.Errorf("bind source-address %s: %w", src.Addr(), err)
		}
		return nil, err
	}
	return conn, nil
}

// DialUDPInDevice opens a connected UDP socket to raddr bound according to src
// inside the named network instance device. When device is empty or "default",
// it delegates to DialUDP. Named devices never fall back to the default instance
// if binding fails.
func DialUDPInDevice(nw string, src SourceAddress, raddr *net.UDPAddr, device string) (*net.UDPConn, error) {
	return dialUDPInDevice(context.Background(), nw, src, raddr, device)
}

func dialUDPInDevice(ctx context.Context, nw string, src SourceAddress, raddr *net.UDPAddr, device string) (*net.UDPConn, error) {
	dev := NormalizeDevice(device)
	if dev == "" {
		return source.DialUDP(nw, src, raddr)
	}
	if raddr != nil && raddr.IP != nil {
		if dst, ok := netip.AddrFromSlice(raddr.IP); ok {
			if err := CheckSourceFamily(src, dst.Unmap().String()); err != nil {
				return nil, err
			}
		}
	}
	laddr, err := resolveSourceForDevice(nw, src)
	if err != nil {
		return nil, err
	}
	conn, err := vrfnet.DialUDP(ctx, dev, nw, laddr, raddr)
	if err != nil {
		if laddr != nil {
			return nil, fmt.Errorf("bind source-address %s: %w", src.Addr(), err)
		}
		return nil, err
	}
	return conn, nil
}

// DialUDPContextInDevice resolves address through Ze's LookupHost seam and
// opens a connected UDP socket to the first matching address bound according to
// src inside the named network instance device. When device is empty or
// "default", it delegates to DialUDPContext. Named devices never fall back to
// the default instance if binding fails.
func DialUDPContextInDevice(ctx context.Context, nw string, src SourceAddress, address, device string) (*net.UDPConn, error) {
	dev := NormalizeDevice(device)
	if dev == "" {
		return source.DialUDPContext(ctx, nw, src, address)
	}
	switch nw {
	case protoUDP, protoUDP4, protoUDP6:
	default:
		return nil, fmt.Errorf("dial udp: unsupported network %q", nw)
	}
	if _, err := resolveSourceForDevice(nw, src); err != nil {
		return nil, err
	}
	host, portText, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	port, err := strconv.ParseUint(portText, 10, 16)
	if err != nil {
		return nil, fmt.Errorf("dial udp: invalid port %q: %w", portText, err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	addrs, err := LookupHost(ctx, host)
	if err != nil {
		return nil, err
	}
	candidates, err := FilterAddrsForSource(host, nw, src.Addr(), addrs)
	if err != nil {
		return nil, err
	}
	target := candidates[0].Unmap()
	dialNW := protoUDP6
	if target.Is4() {
		dialNW = protoUDP4
	}
	raddr := &net.UDPAddr{
		IP:   target.AsSlice(),
		Port: int(port),
		Zone: target.Zone(),
	}
	return dialUDPInDevice(ctx, dialNW, src, raddr, dev)
}
