// Design: docs/architecture/resolve.md -- parsing and validating --system-name-server entries
// Related: lookup.go -- single name lookup and DNS client registration
// Related: internal/core/network/lookup.go -- package network re-exports

package source

import (
	"net"
	"net/netip"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	nameServerFlagExample = `--system-name-server "192.0.2.53 source-address auto"`
	nameServerSourceKey   = "source-address"
)

var nameServerBroadcastIP4 = netip.AddrFrom4([4]byte{255, 255, 255, 255})

// NameServerSpec is one validated DNS server entry parsed from
// --system-name-server, ze.system.name-server, or zefs.KeyManagedFirstStartDNS.
// Address is a validated IP literal or IP:port (never a hostname); Source is a
// validated concrete IP address or auto SourceAddress.
type NameServerSpec struct {
	Address string
	Source  SourceAddress
}

// HostRequiresDNS reports whether host is a hostname that requires DNS
// resolution (as opposed to an empty string, an IP address literal, or
// localhost).
func HostRequiresDNS(host string) bool {
	trimmed := strings.TrimSpace(host)
	if trimmed == "" {
		return false
	}
	if _, err := netip.ParseAddr(trimmed); err == nil {
		return false
	}
	return !isLocalhostName(trimmed)
}

// ParseNameServerSpecs parses comma-separated DNS server entries accepted by
// --system-name-server, ze.system.name-server / ZE_SYSTEM_NAME_SERVER, and
// zefs.KeyManagedFirstStartDNS.
//
// Each entry carries an IP address (with optional port, e.g. 192.0.2.53 or
// 127.0.0.1:5353 or [::1]:5353) and an optional "source-address <ip|auto>"
// (inline or braced; defaults to auto when omitted). Hostnames are refused
// because a DNS server cannot be looked up by name.
func ParseNameServerSpecs(raw string) ([]NameServerSpec, error) {
	entries, err := splitNameServerList(raw)
	if err != nil {
		return nil, err
	}
	if len(entries) == 0 {
		return nil, opererr.New(
			"DNS server list is empty",
			"at least one DNS server IP address is required when --system-name-server is set",
			nameServerFlagExample,
		)
	}
	specs := make([]NameServerSpec, 0, len(entries))
	for _, entry := range entries {
		spec, parseErr := parseOneNameServerSpec(entry)
		if parseErr != nil {
			return nil, parseErr
		}
		specs = append(specs, spec)
	}
	return specs, nil
}

// FormatNameServerSpecs renders validated DNS server specs in the canonical
// comma-separated "<address> source-address <source>" form.
func FormatNameServerSpecs(specs []NameServerSpec) string {
	if len(specs) == 0 {
		return ""
	}
	var tb textbuf.Buffer
	for i, spec := range specs {
		if i > 0 {
			tb.Str(", ")
		}
		src := spec.Source
		if !src.IsStated() {
			src = SourceAddressAuto()
		}
		tb.Str(spec.Address).Byte(' ').Str(nameServerSourceKey).Byte(' ').Str(src.String())
	}
	return tb.String()
}

func splitNameServerList(raw string) ([]string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	var parts []string
	var cur textbuf.Buffer
	inQuotes := false
	escaped := false

	for i := range len(trimmed) {
		ch := trimmed[i]
		if escaped {
			cur.Byte(ch)
			escaped = false
			continue
		}
		if ch == '\\' && inQuotes {
			cur.Byte(ch)
			escaped = true
			continue
		}
		if ch == '"' {
			inQuotes = !inQuotes
			continue
		}
		if ch == ',' && !inQuotes {
			entry := strings.TrimSpace(cur.String())
			if entry == "" {
				return nil, opererr.New(
					"DNS server list "+strconv.Quote(raw)+" contains an empty entry",
					"separate multiple DNS servers with a single comma and no trailing comma",
					nameServerFlagExample,
				)
			}
			parts = append(parts, entry)
			cur.Reset()
			continue
		}
		cur.Byte(ch)
	}
	if inQuotes {
		return nil, opererr.New(
			"DNS server list "+strconv.Quote(raw)+" has an unterminated quote",
			"close every double quote in the DNS server list",
			nameServerFlagExample,
		)
	}
	last := strings.TrimSpace(cur.String())
	if last == "" {
		return nil, opererr.New(
			"DNS server list "+strconv.Quote(raw)+" has a trailing comma",
			"separate multiple DNS servers with a single comma and no trailing comma",
			nameServerFlagExample,
		)
	}
	parts = append(parts, last)
	return parts, nil
}

func parseOneNameServerSpec(entry string) (NameServerSpec, error) {
	// Normalize braced syntax ("192.0.2.53 { source-address auto; }") into
	// whitespace-separated tokens while keeping IPv4/IPv6/port intact.
	cleaned := strings.NewReplacer("{", " ", "}", " ", ";", " ").Replace(entry)
	tokens := strings.Fields(cleaned)
	if len(tokens) == 0 {
		return NameServerSpec{}, opererr.New(
			"DNS server entry is empty",
			"specify a DNS server IP address",
			nameServerFlagExample,
		)
	}

	addrText, addrHost, err := parseDNSServerAddress(tokens[0])
	if err != nil {
		return NameServerSpec{}, err
	}

	src := SourceAddressAuto()
	rest := tokens[1:]
	if len(rest) > 0 {
		parsedSrc, srcErr := parseNameServerSourceTokens(addrText, addrHost, rest)
		if srcErr != nil {
			return NameServerSpec{}, srcErr
		}
		src = parsedSrc
	}
	return NameServerSpec{Address: addrText, Source: src}, nil
}

func parseNameServerSourceTokens(addrText, addrHost string, tokens []string) (SourceAddress, error) {
	if len(tokens) != 2 {
		return SourceAddress{}, opererr.New(
			"DNS server "+strconv.Quote(addrText)+" has invalid options "+strconv.Quote(strings.Join(tokens, " ")),
			"only 'source-address <ip|auto>' may follow a DNS server address",
			nameServerFlagExample,
		)
	}
	if tokens[0] != nameServerSourceKey {
		return SourceAddress{}, opererr.New(
			"DNS server "+strconv.Quote(addrText)+" has unknown option "+strconv.Quote(tokens[0]),
			"only 'source-address <ip|auto>' may follow a DNS server address",
			nameServerFlagExample,
		)
	}
	src, err := ParseSourceAddress(tokens[1])
	if err != nil {
		return SourceAddress{}, opererr.Wrap(
			err,
			"DNS server "+strconv.Quote(addrText)+" has invalid source-address "+strconv.Quote(tokens[1]),
			"source-address must be 'auto' or a concrete unicast IP address",
			nameServerFlagExample,
		)
	}
	if src.IsListener() {
		return SourceAddress{}, opererr.New(
			"DNS server "+strconv.Quote(addrText)+" cannot use source-address listener",
			"system name-server supports only 'auto' or a concrete IP address",
			nameServerFlagExample,
		)
	}
	if err := CheckSourceFamily(src, addrHost); err != nil {
		return SourceAddress{}, opererr.Wrap(
			err,
			"DNS server "+strconv.Quote(addrText)+" has mismatched source-address "+strconv.Quote(src.String()),
			"the source address and DNS server must share the same IP address family",
			nameServerFlagExample,
		)
	}
	return src, nil
}

func parseDNSServerAddress(token string) (canonical, hostIP string, err error) {
	if addr, parseErr := netip.ParseAddr(token); parseErr == nil {
		unmapped := addr.Unmap()
		if err := validateDNSServerIP(token, unmapped); err != nil {
			return "", "", err
		}
		s := unmapped.String()
		return s, s, nil
	}

	host, portStr, splitErr := net.SplitHostPort(token)
	if splitErr != nil {
		return "", "", opererr.New(
			"DNS server "+strconv.Quote(token)+" is not an IP address",
			"a DNS server cannot be looked up by name, so only IP addresses (with optional port) are accepted",
			nameServerFlagExample,
		)
	}
	addr, parseErr := netip.ParseAddr(host)
	if parseErr != nil {
		return "", "", opererr.New(
			"DNS server "+strconv.Quote(token)+" is not an IP address",
			"a DNS server cannot be looked up by name, so only IP addresses (with optional port) are accepted",
			nameServerFlagExample,
		)
	}
	unmapped := addr.Unmap()
	if err := validateDNSServerIP(token, unmapped); err != nil {
		return "", "", err
	}
	port, portErr := strconv.ParseUint(portStr, 10, 16)
	if portErr != nil {
		return "", "", opererr.New(
			"DNS server "+strconv.Quote(token)+" has invalid port "+strconv.Quote(portStr),
			"the DNS server port must be a number from 1 through 65535",
			nameServerFlagExample,
		)
	}
	if port == 0 {
		return "", "", opererr.New(
			"DNS server "+strconv.Quote(token)+" has port 0",
			"the DNS server port must be a number from 1 through 65535",
			nameServerFlagExample,
		)
	}
	hostStr := unmapped.String()
	var portBuf textbuf.Buffer
	portBuf.Uint(port)
	return net.JoinHostPort(hostStr, portBuf.String()), hostStr, nil
}

func validateDNSServerIP(raw string, addr netip.Addr) error {
	if addr.IsUnspecified() {
		return opererr.New(
			"DNS server "+strconv.Quote(raw)+" is an unspecified IP address",
			"Ze cannot send DNS queries to an unspecified address",
			nameServerFlagExample,
		)
	}
	if addr.IsMulticast() {
		return opererr.New(
			"DNS server "+strconv.Quote(raw)+" is a multicast IP address",
			"Ze cannot send DNS queries to a multicast address",
			nameServerFlagExample,
		)
	}
	if addr == nameServerBroadcastIP4 {
		return opererr.New(
			"DNS server "+strconv.Quote(raw)+" is the IPv4 broadcast address",
			"Ze cannot send DNS queries to the broadcast address",
			nameServerFlagExample,
		)
	}
	return nil
}
