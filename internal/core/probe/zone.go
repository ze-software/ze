// Design: docs/architecture/diagnostics/active-probes.md -- the IPv6 zone of a probe address
// Related: icmp.go -- ResolveTarget, which names the zone of every target

package probe

import (
	"net"
	"net/netip"
	"strconv"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// listInterfaces reads the interfaces of this host, in a variable so a test
// can stand a fixed table in its place.
var listInterfaces = net.Interfaces

// interfaceZone answers addr with its IPv6 zone spelled as the name of the
// interface it selects. An operator can type the zone as a name or as an
// index (fe80::1%2), but the net package reports the zone of a received
// datagram by name (its ipv6ZoneCache), so a reply is comparable with the
// probe's destination only once both carry the name. An address with no zone
// comes back unchanged.
//
// A name wins over an index, as it does when the net package sends. A zone
// that selects no interface is refused here, because the net package would
// send it with scope 0 and the operator would read only a socket error or a
// timeout.
func interfaceZone(addr netip.Addr) (netip.Addr, error) {
	zone := addr.Zone()
	if zone == "" {
		return addr, nil
	}
	interfaces, err := listInterfaces()
	if err != nil {
		var tb textbuf.Buffer
		return netip.Addr{}, opererr.Wrap(err,
			tb.Str("the zone of ").Str(addr.String()).Str(" could not be checked").String(),
			"Ze could not read the interfaces of this host, and the part after % must select one of them",
			"show interface")
	}
	for i := range interfaces {
		if interfaces[i].Name == zone {
			return addr, nil
		}
	}
	index, err := strconv.ParseUint(zone, 10, 31)
	if err == nil {
		for i := range interfaces {
			if interfaces[i].Index == int(index) {
				return addr.WithZone(interfaces[i].Name), nil
			}
		}
	}
	var tb textbuf.Buffer
	return netip.Addr{}, opererr.New(
		tb.Str("no interface has the name or index ").Str(strconv.Quote(zone)).Str(", the zone of ").Str(addr.String()).String(),
		"The part after % selects the interface the probe uses, so Ze sent nothing",
		"show interface")
}

// ParseSource parses the source address a probe socket will bind. One parse
// both validates the argument and produces the value, so a rejected address can
// never reach the engine as an unset one. An IPv4-mapped IPv6 source is
// unmapped, because it binds an IPv4 socket. A zone is answered as the
// interface name, and one that selects no interface is refused.
func ParseSource(s string) (netip.Addr, error) {
	addr, err := netip.ParseAddr(s)
	if err != nil {
		var tb textbuf.Buffer
		return netip.Addr{}, opererr.Wrap(err,
			tb.Str("source ").Str(strconv.Quote(s)).Str(": not a valid IP address").String(),
			"The probe socket binds to this address, so it must be an IP address of this host",
			"show interface")
	}
	return interfaceZone(addr.Unmap())
}
