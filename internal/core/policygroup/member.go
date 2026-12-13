// Design: docs/architecture/core-design.md -- Firewall literal-prefix input contract
// Design: docs/architecture/config/yang-config-design.md -- Address group membership
// Related: resolve.go -- address groups use the same member diagnostics

// Package policygroup checks address literals and resolves references to policy groups.
package policygroup

import (
	"net/netip"
	"strings"

	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// Classify returns the network and whether the spelling had host bits set.
// Callers MUST reject host bits after checking any higher priority list errors.
func Classify(leaf, text string) (netip.Prefix, bool, error) {
	if strings.Contains(text, "/") {
		written, err := netip.ParsePrefix(text)
		if err != nil {
			return netip.Prefix{}, false, refuseInvalidAddressEntry(leaf, text, err)
		}
		network := written.Masked()
		return network, written != network, nil
	}
	addr, err := netip.ParseAddr(text)
	if err != nil {
		return netip.Prefix{}, false, refuseInvalidAddressEntry(leaf, text, err)
	}
	if addr.Zone() != "" {
		host := netip.PrefixFrom(addr.WithZone(""), addr.BitLen())
		var tb textbuf.Buffer
		problem := tb.Str(leaf).Str(" member ").Quoted(text).Str(" has a zone identifier, which is not allowed").String()
		fix := tb.Reset().Str("delete ").Str(leaf).Byte(' ').Str(configtext.QuoteCommandWord(text)).
			Str(", then set ").Str(leaf).Byte(' ').Prefix(host).String()
		return netip.Prefix{}, false, opererr.New(
			problem,
			"The match reads the address in the packet header, and a packet header carries no zone.",
			fix,
		)
	}
	return netip.PrefixFrom(addr, addr.BitLen()), false, nil
}

// refuseInvalidAddressEntry names a member that is neither an address nor a
// prefix. Deleting it is the fix; the explanation shows the accepted spelling.
func refuseInvalidAddressEntry(leaf, text string, cause error) error {
	var tb textbuf.Buffer
	problem := tb.Str(leaf).Str(" member ").Quoted(text).Str(" is not an IPv4 or IPv6 address or prefix").String()
	why := tb.Reset().Str("Write a prefix or a bare address. Use @group or none only where permitted (").
		Str(cause.Error()).Str(").").String()
	return opererr.New(problem, why, tb.Reset().Str("delete ").Str(leaf).Byte(' ').Str(configtext.QuoteCommandWord(text)).String())
}

// HostBitsError suggests setting the masked network unless already covered.
func HostBitsError(leaf, text string, network netip.Prefix, covered bool) error {
	var tb textbuf.Buffer
	tb.Str("delete ").Str(leaf).Byte(' ').Str(text)
	if !covered {
		tb.Str(", then set ").Str(leaf).Byte(' ').Prefix(network)
	}
	return hostBitsError(leaf, text, network, tb.String())
}

func hostBitsError(leaf, text string, network netip.Prefix, fix string) error {
	var tb textbuf.Buffer
	problem := tb.Str(leaf).Byte(' ').Quoted(text).Str(" has host bits set").String()
	why := tb.Reset().Str("This prefix matches network ").Prefix(network).
		Str("; write its network address explicitly.").String()
	return opererr.New(problem, why, fix)
}

// Covered reports whether another member already covers the network at index i.
func Covered(prefixes []netip.Prefix, i int) bool {
	_, found := covering(prefixes, i, true)
	return found
}

// Redundant reports a covering prefix, keeping the first of any duplicates.
// Only the firewall refuses redundant addresses. Its list length is capped.
func Redundant(prefixes []netip.Prefix, i int) (int, bool) {
	return covering(prefixes, i, false)
}

func covering(prefixes []netip.Prefix, i int, includeLaterEqual bool) (int, bool) {
	inner := prefixes[i]
	for j, outer := range prefixes {
		if j == i {
			continue
		}
		if outer.Bits() > inner.Bits() {
			continue
		}
		if !includeLaterEqual && j > i && outer == inner {
			continue
		}
		if outer.Contains(inner.Addr()) {
			return j, true
		}
	}
	return 0, false
}
