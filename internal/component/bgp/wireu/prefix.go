// Design: docs/architecture/wire/messages.md — wire UPDATE lazy parsing
// RFC: standards/rfc/short/rfc4271.md — prefix length encoding (Section 4.3)

package wireu

import "net/netip"

// ParseIPv4Prefixes parses a sequence of IPv4 prefixes from wire bytes.
func ParseIPv4Prefixes(data []byte) []netip.Prefix {
	return ParsePrefixes(data, 4)
}

// parseIPv6Prefixes parses a sequence of IPv6 prefixes from wire bytes.
func parseIPv6Prefixes(data []byte) []netip.Prefix {
	return ParsePrefixes(data, 16)
}

// ParsePrefixes parses a sequence of IP prefixes with the given address size (4 or 16).
func ParsePrefixes(data []byte, addrSize int) []netip.Prefix {
	var prefixes []netip.Prefix
	var buf [16]byte
	for i := 0; i < len(data); {
		prefixLen := int(data[i])
		i++
		prefixBytes := (prefixLen + 7) / 8
		if i+prefixBytes > len(data) {
			break
		}
		clear(buf[:addrSize])
		copy(buf[:addrSize], data[i:i+prefixBytes])
		i += prefixBytes

		var addr netip.Addr
		if addrSize == 4 {
			addr = netip.AddrFrom4([4]byte(buf[:4]))
		} else {
			addr = netip.AddrFrom16(buf)
		}
		prefixes = append(prefixes, netip.PrefixFrom(addr, prefixLen))
	}
	return prefixes
}
