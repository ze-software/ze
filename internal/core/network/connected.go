// Design: docs/architecture/core-design.md — locally connected subnets, read from the host interface table
// Overview: network.go — package doc and the injectable dialer/listener abstractions
// Detail: connected_linux.go — the address read that leaves out the members of network instances
// Detail: connected_other.go — the address read on other systems

package network

import (
	"net"
	"net/netip"

	"github.com/ze-software/ze/internal/core/networkinstance"
)

func isDefaultInstance(instance string) bool {
	if instance == "" {
		return true
	}
	return instance == networkinstance.DefaultName
}

// ConnectedPrefixes returns the masked prefix of every address assigned to a
// local interface of the default network instance, both families, in the order the
// host reports them (InterfacePrefixes says which interfaces those are).
//
// The result names the subnets this host is directly attached to, which is what
// "the BGP speaker shares a common subnet with X" resolves to (RFC 2545 Section
// 3). No address is filtered out: loopback and link-local prefixes are subnets
// the host is attached to, and a caller that wants a narrower set applies its
// own test to the result.
//
// A read error returns nil. A caller MUST read nil as "no shared subnet" rather
// than as "every subnet", because the alternative turns a failed read into a
// permissive answer.
//
// The call reads the kernel interface table, so it belongs at a session or
// configuration boundary, never on a per-message path.
func ConnectedPrefixes() []netip.Prefix {
	prefixes, err := InterfacePrefixes()
	if err != nil {
		return nil
	}
	for i := range prefixes {
		prefixes[i] = prefixes[i].Masked()
	}
	return prefixes
}

// InterfacePrefixes returns each address of the default network instance with its
// prefix length. An interface of a named network instance is left out, and so is the
// instance's own device: their subnets are not connected to the default instance, and
// their addresses are not local to it. An interface in a VRF device that Ze did not
// make counts as one of the default instance.
//
// The host bits identify the local address; callers MUST preserve them when
// checking whether a next hop belongs to this host. Read at lifecycle boundaries.
func InterfacePrefixes() ([]netip.Prefix, error) {
	return InterfacePrefixesInInstance("")
}

// InterfacePrefixesInInstance returns each address of instance with its prefix
// length. An empty instance or networkinstance.DefaultName reads the default
// network instance; a named instance reads only that VRF device and its
// enslaved member interfaces. An unknown or absent named instance returns an
// empty slice without falling back to the default instance.
//
// The host bits identify the local address; callers MUST preserve them when
// checking whether a next hop belongs to this host. Read at lifecycle boundaries.
func InterfacePrefixesInInstance(instance string) ([]netip.Prefix, error) {
	addrs, err := InterfaceAddrsInInstance(instance)
	if err != nil {
		return nil, err
	}
	out := make([]netip.Prefix, 0, len(addrs))
	for _, a := range addrs {
		ipNet, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		prefix, ok := prefixOfNet(ipNet)
		if !ok {
			continue
		}
		out = append(out, prefix)
	}
	return out, nil
}

// InterfaceAddress is one address of a network instance, with its prefix length
// and the name of the interface that has it.
type InterfaceAddress struct {
	Interface string
	Prefix    netip.Prefix
	// Unusable marks an IPv6 address that no socket can use now: duplicate address
	// detection still runs on it, or found another host with it.
	Unusable bool
}

// prefixOfNet answers ipNet as a prefix that keeps its host bits. It answers
// false for one that names no subnet.
func prefixOfNet(ipNet *net.IPNet) (netip.Prefix, bool) {
	addr, ok := netip.AddrFromSlice(ipNet.IP)
	if !ok {
		return netip.Prefix{}, false
	}
	ones, bits := ipNet.Mask.Size()
	if ones == 0 {
		if bits == 0 {
			// Size reports 0,0 for a non-canonical mask it cannot describe as a
			// prefix length. Such an address names no subnet.
			return netip.Prefix{}, false
		}
	}
	addr = addr.Unmap()
	if addr.Is4() {
		if bits == 128 {
			// A 4-byte address carrying a 16-byte mask: the length counts bits
			// of the IPv4-mapped form, so rebase it on the 4-byte address.
			ones -= 96
		}
	}
	prefix := netip.PrefixFrom(addr, ones)
	return prefix, prefix.IsValid()
}

// SharesSubnet reports whether addr lies inside one of prefixes.
//
// An invalid addr and an empty prefix list both report false, so a caller that
// could not read the interface table denies rather than permits.
// Comparison ignores a transport zone because prefixes contain only address
// bits; the caller's address retains its zone for socket use.
func SharesSubnet(prefixes []netip.Prefix, addr netip.Addr) bool {
	if !addr.IsValid() {
		return false
	}
	addr = addr.Unmap().WithZone("")
	for _, p := range prefixes {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}
