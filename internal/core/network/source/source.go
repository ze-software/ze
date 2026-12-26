// Design: docs/architecture/config/yang-config-design.md -- explicit outbound source-address
// Related: internal/core/network/network.go -- RealDialer.SetSourceAddress consumes SourceAddress

// Package source holds the outbound SourceAddress value, parser, and UDP socket
// helpers without depending on vrfnet, so core loggers (slogutil, crashlog) can
// share them without forming an import cycle.
package source

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// SourceKind identifies how an outbound connection selects its local source address.
type SourceKind uint8

const (
	// SourceUnstated is the zero value: no source-address was stated, so no socket may open.
	SourceUnstated SourceKind = iota
	// SourceAuto asks the operating system to choose the local source address.
	SourceAuto
	// SourceListener asks the owning service to bind one of its own non-wildcard listener addresses.
	SourceListener
	// SourceAddr pins outbound packets to a concrete local IP address.
	SourceAddr
)

const (
	protoUDP4 = "udp4"
	protoUDP6 = "udp6"
)

var (
	// ErrUnstatedSource is returned when a caller tries to open a socket with an unstated SourceAddress.
	ErrUnstatedSource = errors.New("source-address is not set")
	// ErrUnspecifiedSource is returned when a source-address is an unspecified address (0.0.0.0, ::, ::0, ::ffff:0:0).
	ErrUnspecifiedSource = errors.New("source-address must not be an unspecified address")
	// ErrListenerSourceUnresolved is returned when SourceListener reaches a socket before resolution.
	ErrListenerSourceUnresolved = errors.New("source-address listener was not resolved to a binding address")
	// ErrSourceFamilyMismatch is returned when a concrete source address and target address have different IP families.
	ErrSourceFamilyMismatch = errors.New("source-address family does not match target address")
)

// SourceAddress holds a parsed outbound source-address setting.
// Its zero value is SourceUnstated, which refuses to open any socket.
type SourceAddress struct {
	kind SourceKind
	addr netip.Addr
}

// SourceAddressAuto returns a SourceAddress letting the operating system choose.
func SourceAddressAuto() SourceAddress {
	return SourceAddress{kind: SourceAuto}
}

// SourceAddressListener returns a SourceAddress asking the owning service to
// resolve one of its non-wildcard listener binding addresses.
func SourceAddressListener() SourceAddress {
	return SourceAddress{kind: SourceListener}
}

// SourceAddressFromAddr constructs a concrete SourceAddress from addr.
// It rejects invalid addresses, scoped IPv6 addresses, and unspecified
// addresses including IPv4-mapped ::ffff:0:0.
func SourceAddressFromAddr(addr netip.Addr) (SourceAddress, error) {
	if !addr.IsValid() {
		return SourceAddress{}, errors.New("invalid source-address")
	}
	if addr.Zone() != "" {
		return SourceAddress{}, fmt.Errorf("source-address %s must not include an interface zone", addr)
	}
	unmapped := addr.Unmap()
	if unmapped.IsUnspecified() {
		return SourceAddress{}, unspecifiedSourceErr(addr.String())
	}
	return SourceAddress{kind: SourceAddr, addr: unmapped}, nil
}

// ParseSourceAddress parses a configured source-address value.
// It accepts "auto", "listener", or a non-unspecified IPv4/IPv6 literal
// without an interface zone. Empty text and unspecified addresses such as
// 0.0.0.0, ::, ::0, 0:0:0:0:0:0:0:0, and ::ffff:0:0 return an error.
func ParseSourceAddress(text string) (SourceAddress, error) {
	switch text {
	case "":
		return SourceAddress{}, ErrUnstatedSource
	case "auto":
		return SourceAddressAuto(), nil
	case "listener":
		return SourceAddressListener(), nil
	}
	addr, err := netip.ParseAddr(text)
	if err != nil {
		return SourceAddress{}, fmt.Errorf("invalid source-address %q: expected an IP address, auto, or listener", text)
	}
	if addr.Zone() != "" {
		return SourceAddress{}, fmt.Errorf("source-address %q must not include an interface zone", text)
	}
	unmapped := addr.Unmap()
	if unmapped.IsUnspecified() {
		return SourceAddress{}, unspecifiedSourceErr(text)
	}
	return SourceAddress{kind: SourceAddr, addr: unmapped}, nil
}

func unspecifiedSourceErr(text string) error {
	var tb textbuf.Buffer
	tb.Str("source-address ").Str(text).Str(" means any address; use auto or an explicit address of this router")
	return fmt.Errorf("%w: %s", ErrUnspecifiedSource, tb.String())
}

// Kind returns the selection mode carried by s.
func (s SourceAddress) Kind() SourceKind { return s.kind }

// Addr returns the concrete address when s.IsAddr() is true, or the zero Addr otherwise.
func (s SourceAddress) Addr() netip.Addr { return s.addr }

// IP returns a net.IP slice for concrete addresses and nil otherwise.
func (s SourceAddress) IP() net.IP {
	if s.kind != SourceAddr {
		return nil
	}
	return s.addr.AsSlice()
}

// IsStated reports whether s is something other than the zero SourceUnstated value.
func (s SourceAddress) IsStated() bool { return s.kind != SourceUnstated }

// IsAuto reports whether s delegates source selection to the operating system.
func (s SourceAddress) IsAuto() bool { return s.kind == SourceAuto }

// IsListener reports whether s asks the owning service to reuse its listener address.
func (s SourceAddress) IsListener() bool { return s.kind == SourceListener }

// IsAddr reports whether s holds a concrete local IP address.
func (s SourceAddress) IsAddr() bool { return s.kind == SourceAddr && s.addr.IsValid() }

// String formats s for human-readable output and logs. Never compare with String().
func (s SourceAddress) String() string {
	switch s.kind {
	case SourceUnstated:
		return ""
	case SourceAuto:
		return "auto"
	case SourceListener:
		return "listener"
	case SourceAddr:
		return s.addr.String()
	default:
		return ""
	}
}

// LocalTCPAddr converts s to a *net.TCPAddr for net.Dialer.LocalAddr.
// SourceAuto returns (nil, nil) so the operating system chooses.
// SourceUnstated, SourceListener, invalid, and unspecified addresses return an error.
func (s SourceAddress) LocalTCPAddr() (*net.TCPAddr, error) {
	switch s.kind {
	case SourceUnstated:
		return nil, ErrUnstatedSource
	case SourceAuto:
		return nil, nil //nolint:nilnil // SourceAuto leaves LocalAddr nil so the operating system chooses
	case SourceListener:
		return nil, ErrListenerSourceUnresolved
	case SourceAddr:
		if !s.addr.IsValid() {
			return nil, errors.New("invalid source-address")
		}
		if s.addr.Unmap().IsUnspecified() {
			return nil, unspecifiedSourceErr(s.addr.String())
		}
		return &net.TCPAddr{IP: s.addr.Unmap().AsSlice()}, nil
	default:
		return nil, fmt.Errorf("unknown source-address kind %d", s.kind)
	}
}

// CheckSourceFamily checks that a concrete SourceAddress and target share the
// same IP address family when target is an IP address (or IP:port). Hostnames
// and non-address SourceAddress values are accepted here; hostname targets are
// constrained to the source's address family when dialed.
func CheckSourceFamily(src SourceAddress, target string) error {
	if !src.IsAddr() {
		return nil
	}
	if target == "" {
		return nil
	}
	host := target
	if h, _, err := net.SplitHostPort(target); err == nil {
		host = h
	}
	dst, err := netip.ParseAddr(host)
	// refuse-by-default: guards DialUDP -- non-IP targets are hostnames, whose family is checked when dialing.
	if err != nil {
		return nil //nolint:nilerr // hostname targets defer family matching to dial time
	}
	srcUnmapped := src.addr.Unmap()
	dstUnmapped := dst.Unmap()
	if srcUnmapped.Is4() == dstUnmapped.Is4() {
		return nil
	}
	return fmt.Errorf("%w: source-address %s and target %s have different address families",
		ErrSourceFamilyMismatch, srcUnmapped, dstUnmapped)
}

func resolveUDPLocalAddr(nw string, src SourceAddress) (*net.UDPAddr, error) {
	switch src.kind {
	case SourceUnstated:
		return nil, ErrUnstatedSource
	case SourceAuto:
		return &net.UDPAddr{}, nil
	case SourceListener:
		return nil, ErrListenerSourceUnresolved
	case SourceAddr:
		if !src.addr.IsValid() {
			return nil, errors.New("invalid source-address")
		}
		if src.addr.Unmap().IsUnspecified() {
			return nil, unspecifiedSourceErr(src.addr.String())
		}
		unmapped := src.addr.Unmap()
		if nw == protoUDP4 && !unmapped.Is4() {
			return nil, fmt.Errorf("%w: source-address %s is not an IPv4 address for %s",
				ErrSourceFamilyMismatch, unmapped, nw)
		}
		if nw == protoUDP6 && !unmapped.Is6() {
			return nil, fmt.Errorf("%w: source-address %s is not an IPv6 address for %s",
				ErrSourceFamilyMismatch, unmapped, nw)
		}
		return &net.UDPAddr{IP: unmapped.AsSlice()}, nil
	default:
		return nil, fmt.Errorf("unknown source-address kind %d", src.kind)
	}
}

// ListenUDP opens an unconnected UDP socket bound according to src.
// SourceUnstated and SourceListener return an error without opening a socket.
// SourceAuto binds no local address. SourceAddr binds its concrete IP address.
func ListenUDP(nw string, src SourceAddress) (*net.UDPConn, error) {
	if src.IsAuto() {
		conn, err := net.ListenUDP(nw, nil)
		if err != nil {
			return nil, err
		}
		return conn, nil
	}
	laddr, err := resolveUDPLocalAddr(nw, src)
	if err != nil {
		return nil, err
	}
	conn, err := net.ListenUDP(nw, laddr)
	if err != nil {
		if laddr != nil {
			return nil, fmt.Errorf("bind source-address %s: %w", src.addr, err)
		}
		return nil, err
	}
	return conn, nil
}

// DialUDP opens a connected UDP socket to raddr bound according to src.
// SourceUnstated and SourceListener return an error without opening a socket.
// SourceAuto binds no local address. SourceAddr binds its concrete IP address
// and refuses a mismatched destination family.
func DialUDP(nw string, src SourceAddress, raddr *net.UDPAddr) (*net.UDPConn, error) {
	if raddr != nil && raddr.IP != nil {
		if dst, ok := netip.AddrFromSlice(raddr.IP); ok {
			if err := CheckSourceFamily(src, dst.Unmap().String()); err != nil {
				return nil, err
			}
		}
	}
	var laddr *net.UDPAddr
	if !src.IsAuto() {
		var err error
		laddr, err = resolveUDPLocalAddr(nw, src)
		if err != nil {
			return nil, err
		}
	}
	conn, err := net.DialUDP(nw, laddr, raddr)
	if err != nil {
		if laddr != nil {
			return nil, fmt.Errorf("bind source-address %s: %w", src.addr, err)
		}
		return nil, err
	}
	return conn, nil
}

// FilterAddrsForSource filters resolved addresses for host against the IP
// family implied by nw (trailing "4" or "6") and, when srcAddr is valid,
// against srcAddr's own IP family. When no address remains for a concrete
// srcAddr, the returned error wraps ErrSourceFamilyMismatch and names both
// srcAddr and its IP family.
func FilterAddrsForSource(host, nw string, srcAddr netip.Addr, addrs []netip.Addr) ([]netip.Addr, error) {
	nwFamily := networkIPFamily(nw)
	if srcAddr.IsValid() {
		src := srcAddr.Unmap()
		srcFamily := addrIPFamily(src)
		srcLabel := ipFamilyLabel(srcFamily)
		if nwFamily != 0 {
			if nwFamily != srcFamily {
				return nil, fmt.Errorf("%w: source-address %s (%s) does not match network %s",
					ErrSourceFamilyMismatch, src, srcLabel, nw)
			}
		}
		filtered := filterAddrsByFamily(addrs, srcFamily)
		if len(filtered) == 0 {
			return nil, fmt.Errorf("%w: %s has no %s address matching source-address %s (%s)",
				ErrSourceFamilyMismatch, host, srcLabel, src, srcLabel)
		}
		return filtered, nil
	}
	if nwFamily == 0 {
		return addrs, nil
	}
	filtered := filterAddrsByFamily(addrs, nwFamily)
	if len(filtered) == 0 {
		return nil, fmt.Errorf("lookup %s: no %s address for %s", host, ipFamilyLabel(nwFamily), nw)
	}
	return filtered, nil
}

func networkIPFamily(nw string) uint8 {
	if nw == "" {
		return 0
	}
	switch nw[len(nw)-1] {
	case '4':
		return 4
	case '6':
		return 6
	default:
		return 0
	}
}

func addrIPFamily(addr netip.Addr) uint8 {
	if addr.Unmap().Is4() {
		return 4
	}
	return 6
}

func ipFamilyLabel(family uint8) string {
	if family == 4 {
		return "IPv4"
	}
	return "IPv6"
}

func filterAddrsByFamily(addrs []netip.Addr, family uint8) []netip.Addr {
	wantV4 := family == 4
	out := make([]netip.Addr, 0, len(addrs))
	for _, addr := range addrs {
		unmapped := addr.Unmap()
		if unmapped.Is4() == wantV4 {
			out = append(out, unmapped)
		}
	}
	return out
}

// DialUDPContext resolves address through Ze's single LookupHost seam and opens
// a connected UDP socket to the first matching address bound according to src.
// SourceUnstated and SourceListener are refused before any lookup or socket
// creation. Concrete source addresses constrain resolved targets to the same IP
// family; auto/unspecified sources dial the first address (IPv4 before IPv6).
func DialUDPContext(ctx context.Context, nw string, src SourceAddress, address string) (*net.UDPConn, error) {
	switch nw {
	case "udp", protoUDP4, protoUDP6:
	default:
		return nil, fmt.Errorf("dial udp: unsupported network %q", nw)
	}
	if _, err := resolveUDPLocalAddr(nw, src); err != nil {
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
	return DialUDP(dialNW, src, raddr)
}
