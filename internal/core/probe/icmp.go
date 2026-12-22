// Design: docs/architecture/api/commands.md — shared ICMP probe primitives
// Related: zone.go -- the interface an IPv6 zone selects
//
// Package probe holds the low-level ICMP echo and target-resolution helpers
// shared by the active-probe commands (ping, traceroute, probe-round, and the
// tcp-check resolver). It lives in core so the ping and traceroute feature
// modules can each own their command surface without depending on one another
// or on the central show package for these primitives.
package probe

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// Destination is the common argument name in the probe command schemas.
const Destination = "destination"

var errTargetEmpty = errors.New("target must not be empty")

// SocketAddress preserves the outgoing interface of a link-local address.
func SocketAddress(dest netip.Addr) *net.IPAddr {
	return &net.IPAddr{IP: dest.AsSlice(), Zone: dest.Zone()}
}

// ValidateTarget checks the input before a command asks the resolver. A host
// name can hold an underscore: RFC 2181 Section 11 restricts the length of a DNS
// label and not its octets, and container and service names in /etc/hosts carry
// one. The probe-destination grouping of ze-types.yang accepts it too.
func ValidateTarget(s string) error {
	if s == "" {
		return errTargetEmpty
	}
	if len(s) > 253 {
		return fmt.Errorf("target %q: exceeds 253-character hostname limit", s)
	}
	if _, err := netip.ParseAddr(s); err == nil {
		return nil
	}
	for _, c := range s {
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '-' && c != '.' && c != '_' {
			return fmt.Errorf("target %q: invalid character %q", s, c)
		}
	}
	return nil
}

// ICMP raw-socket network identifiers for net.ListenConfig.ListenPacket.
const (
	NetworkICMPv4 = "ip4:icmp"
	NetworkICMPv6 = "ip6:ipv6-icmp"
)

// EchoTypes answers the ICMP Type of an Echo Request and of an Echo Reply
// for the family of dest. It is the one place the ping and traceroute
// commands learn the two values, so a request is built and a reply is
// matched on the same pair.
func EchoTypes(dest netip.Addr) (request, reply byte) {
	if dest.Is6() {
		// RFC 4443 Section 4.1: Echo Request "Type 128"; Section 4.2: Echo Reply "Type 129".
		return 128, 129
	}
	// RFC 792 Echo: "Type 8 for echo message; 0 for echo reply message."
	return 8, 0
}

// BuildICMPEcho builds an ICMP echo packet of the given type (8 for ICMPv4
// echo request, 128 for ICMPv6, as EchoTypes answers) with the given
// identifier, sequence number, and payload, and fills in the checksum.
func BuildICMPEcho(typ byte, id, seq uint16, data []byte) []byte {
	b := make([]byte, 8+len(data))
	b[0] = typ
	b[1] = 0
	binary.BigEndian.PutUint16(b[4:], id)
	binary.BigEndian.PutUint16(b[6:], seq)
	copy(b[8:], data)
	binary.BigEndian.PutUint16(b[2:], icmpChecksum(b))
	return b
}

// ParseEchoReply reads the header of one datagram a probe socket delivered
// and answers the identifier and sequence it carries when the datagram is
// an echo reply of replyType (0 for ICMPv4, 129 for ICMPv6). It is the
// parser half of BuildICMPEcho, so a reply is matched on the same two
// fields the request was built with; ok is false for a datagram too short
// to carry the header or of any other type, and the caller then reads the
// next one.
func ParseEchoReply(b []byte, replyType byte) (id, seq uint16, ok bool) {
	if len(b) < 8 {
		return 0, 0, false
	}
	if b[0] != replyType {
		return 0, 0, false
	}
	return binary.BigEndian.Uint16(b[4:6]), binary.BigEndian.Uint16(b[6:8]), true
}

// icmpChecksum computes the standard 16-bit one's-complement ICMP checksum.
func icmpChecksum(b []byte) uint16 {
	var sum uint32
	for i := 0; i+1 < len(b); i += 2 {
		sum += uint32(binary.BigEndian.Uint16(b[i:]))
	}
	if len(b)%2 == 1 {
		sum += uint32(b[len(b)-1]) << 8
	}
	sum = (sum >> 16) + (sum & 0xffff)
	sum += sum >> 16
	return ^uint16(sum)
}

// nameUnspecified is what every enum in this package answers String for
// its zero value: a DF mode, an error-queue outcome or a socket kind that
// nobody set.
const nameUnspecified = "unspecified"

// Family is the IP address family a target resolution is held to. A probe
// command derives it from the source address the operator gave, because a
// source can only be bound on a socket of its own family. The zero value holds
// the resolution to no family at all, which is what a command with no source
// address needs.
type Family uint8

const (
	// FamilyAny places no constraint: the first address of either family answers.
	FamilyAny Family = iota
	FamilyIPv4
	FamilyIPv6
)

// String names the family for an operator reading an error message.
func (f Family) String() string {
	switch f {
	case FamilyIPv4:
		return "IPv4"
	case FamilyIPv6:
		return "IPv6"
	case FamilyAny:
		return "any"
	default:
		panic("BUG: probe: invalid address family")
	}
}

// network is the net.Resolver network name that holds a lookup to f.
func (f Family) network() string {
	switch f {
	case FamilyIPv4:
		return "ip4"
	case FamilyIPv6:
		return "ip6"
	case FamilyAny:
		return "ip"
	default:
		panic("BUG: probe: invalid address family")
	}
}

// holds reports whether addr belongs to f. FamilyAny holds every valid address.
func (f Family) holds(addr netip.Addr) bool {
	if !addr.IsValid() {
		return false
	}
	if f == FamilyAny {
		return true
	}
	return FamilyOf(addr) == f
}

// FamilyOf is the family of addr, and FamilyAny for the zero address. An
// IPv4-mapped IPv6 address is IPv4, because that is the socket family it
// reaches the wire on.
func FamilyOf(addr netip.Addr) Family {
	if !addr.IsValid() {
		return FamilyAny
	}
	if addr.Unmap().Is4() {
		return FamilyIPv4
	}
	return FamilyIPv6
}

// ErrFamilyMismatch reports that the target carries no address in the family
// the caller asked for. A caller that named a family (because the operator gave
// a source address) tells the operator the two arguments conflict, rather than
// letting the conflict surface later as a socket bind failure naming neither.
var ErrFamilyMismatch = errors.New("no address in the requested family")

// ResolveTarget parses s as an IP address, or resolves it as a hostname and
// returns the first address found. family holds both routes to one address
// family; a target with no address in it returns ErrFamilyMismatch. An
// IPv4-mapped IPv6 literal is unmapped, so the address that comes back always
// names the socket family the probe opens. An IPv6 zone comes back as the name
// of its interface, the form a reply's source carries, and a zone that selects
// no interface is refused with an *opererr.Error.
func ResolveTarget(s string, family Family) (netip.Addr, error) {
	if addr, err := netip.ParseAddr(s); err == nil {
		addr = addr.Unmap()
		if !family.holds(addr) {
			return netip.Addr{}, familyMismatch(s)
		}
		return interfaceZone(addr)
	}
	ips, err := net.DefaultResolver.LookupNetIP(context.Background(), family.network(), s)
	if err != nil {
		if family != FamilyAny && familyAbsent(err) {
			return netip.Addr{}, familyMismatch(s)
		}
		return netip.Addr{}, err
	}
	if len(ips) == 0 {
		if family != FamilyAny {
			return netip.Addr{}, familyMismatch(s)
		}
		return netip.Addr{}, fmt.Errorf("no addresses for %q", s)
	}
	return interfaceZone(ips[0].Unmap())
}

// ResolveTargetFrom resolves target in the family of source, the address the
// probe socket will bind, or in any family when source is unset. A socket
// carries one family, so a target resolved in the other one would fail at the
// bind naming neither argument. A target with no address in the family of
// source is refused with an *opererr.Error naming both, and it wraps
// ErrFamilyMismatch.
func ResolveTargetFrom(target string, source netip.Addr) (netip.Addr, error) {
	family := FamilyOf(source)
	addr, err := ResolveTarget(target, family)
	if !errors.Is(err, ErrFamilyMismatch) {
		return addr, err
	}
	var tb textbuf.Buffer
	tb.Str("source ").Str(source.String()).Str(" is ").Str(family.String())
	tb.Str(" but target ").Str(strconv.Quote(target)).Str(" has no ").Str(family.String()).Str(" address")
	return netip.Addr{}, opererr.Wrap(err, tb.String(),
		"Ze sent nothing, because a probe socket sends only in the address family of its source",
		"show interface")
}

// familyAbsent reports whether a family-constrained lookup failed because the
// target carries no address in that family. LookupNetIP answers that in two
// shapes: a name whose records are all of the other family gives *net.AddrError
// ("no suitable address found"), and a name with no record at all in the asked
// family gives *net.DNSError with IsNotFound. Every other failure (SERVFAIL, a
// timeout, a refused query) says nothing about the family, so the caller
// reports it as itself rather than blaming the source address for it.
func familyAbsent(err error) bool {
	if _, ok := errors.AsType[*net.AddrError](err); ok {
		return true
	}
	dnsErr, ok := errors.AsType[*net.DNSError](err)
	return ok && dnsErr.IsNotFound
}

// familyMismatch is the one error every family conflict answers with, so a
// literal target and a resolved hostname are classified the same way.
// ResolveTargetFrom names the family it asked for, and the source address
// behind it, in the message it writes for the operator.
func familyMismatch(s string) error {
	return fmt.Errorf("%q: %w", s, ErrFamilyMismatch)
}
