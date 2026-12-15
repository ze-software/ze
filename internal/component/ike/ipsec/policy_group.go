// Design: docs/architecture/ike/ipsec-3-data-model.md -- IPsec address-group expansion and bounds
// Related: config_auth_policy.go -- certificate-url-allow leaf-list expansion (M19)
// Related: spd_policy.go -- operator SPD entry expansion and ceiling (M21)
// Related: traffic_selector.go -- peer traffic-selector expansion and budget (M22)

package ipsec

import (
	"errors"
	"net"
	"net/netip"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// MaxPeerTrafficSelectorPairs bounds the total distinct traffic-selector pairs
	// one site-to-site peer can configure or negotiate (shared with ike/engine).
	MaxPeerTrafficSelectorPairs = 64

	// MaxSPDPolicyPairs bounds the total same-family local/remote prefix pairs
	// one operator-authored SPD entry can project into the kernel, independently
	// of MaxPeerTrafficSelectorPairs.
	MaxSPDPolicyPairs = 256
)

// ErrPolicyGroupResolve marks a failure returned by policygroup.ResolveStatic
// (unknown group, host bits set, empty-only reference, live source, or missing
// policy delivery) so scoped original-tree validators can defer shared member
// errors to referenceFailures while still surfacing consumer-specific refusals.
var ErrPolicyGroupResolve = errors.New("ipsec policy group resolution")

// policyGroupError wraps a policygroup.ResolveStatic failure while keeping its
// opererr.Error fix line intact on the final line and preserving ErrPolicyGroupResolve
// and any IPsec sentinel error for errors.Is/errors.As callers.
type policyGroupError struct {
	sentinel error
	prefix   string
	cause    error
}

func (e *policyGroupError) Error() string {
	if e.prefix == "" {
		return e.cause.Error()
	}
	var tb textbuf.Buffer
	return tb.Str(e.prefix).Str(": ").Err(e.cause).String()
}

func (e *policyGroupError) Unwrap() []error {
	if e.sentinel != nil {
		return []error{ErrPolicyGroupResolve, e.sentinel, e.cause}
	}
	return []error{ErrPolicyGroupResolve, e.cause}
}

// readAddressLeafList reads a leaf-list of address members from container t.
// Returns nil when t is nil, the leaf is absent, or every stored member is
// deactivated; returns a non-nil empty slice when written empty so ResolveStatic
// refuses it; returns active members in written order otherwise.
func readAddressLeafList(t *config.Tree, leaf string) []string {
	if t == nil {
		return nil
	}
	if t.IsLeafInactive(leaf) {
		return nil
	}
	if members := t.GetSlice(leaf); members != nil {
		return members
	}
	if len(t.GetMultiValuesState(leaf)) > 0 {
		return nil
	}
	if v, ok := t.Get(leaf); ok {
		return []string{v}
	}
	return nil
}

// resolutionIsNobody reports whether res represents a family-neutral explicit
// match for nobody (literal none or a group holding none).
func resolutionIsNobody(res policygroup.Resolution) bool {
	if res.LiteralNone {
		return true
	}
	return len(res.NobodyGroups) > 0
}

// resolutionRepresentedFamilies reports which address families were represented
// in res before inversion, including families whose complement left zero prefixes.
func resolutionRepresentedFamilies(res policygroup.Resolution) (has4, has6 bool) {
	for i := range res.Values {
		if res.Values[i].HasIPv4 {
			has4 = true
		}
		if res.Values[i].HasIPv6 {
			has6 = true
		}
	}
	return has4, has6
}

// dedupePrefixes returns the distinct canonical prefixes of in in written order.
func dedupePrefixes(in []netip.Prefix) []netip.Prefix {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[netip.Prefix]struct{}, len(in))
	out := make([]netip.Prefix, 0, len(in))
	for _, p := range in {
		m := p.Masked()
		if _, dup := seen[m]; dup {
			continue
		}
		seen[m] = struct{}{}
		out = append(out, m)
	}
	return out
}

// checkPairBudget reports whether localV4*remoteV4 + localV6*remoteV6 fits
// within budget, checking by division before multiplication across families so
// oversized products cannot overflow or allocate before refusal.
func checkPairBudget(budget, localV4, remoteV4, localV6, remoteV6 int) (int, bool) {
	rem := budget
	total := 0
	for _, dims := range [2][2]int{{localV4, remoteV4}, {localV6, remoteV6}} {
		l, r := dims[0], dims[1]
		if l == 0 {
			continue
		}
		if r == 0 {
			continue
		}
		if l > rem/r {
			return 0, false
		}
		prod := l * r
		rem -= prod
		total += prod
	}
	return total, true
}

// prefixToIPNet converts a canonical netip.Prefix into a fresh *net.IPNet whose
// IP slice length matches net.ParseCIDR (4 bytes for IPv4, 16 bytes for IPv6).
func prefixToIPNet(p netip.Prefix) *net.IPNet {
	p = p.Masked()
	addr := p.Addr()
	if addr.Is4() {
		b := addr.As4()
		return &net.IPNet{
			IP:   net.IP(b[:]),
			Mask: net.CIDRMask(p.Bits(), 32),
		}
	}
	b := addr.As16()
	return &net.IPNet{
		IP:   net.IP(b[:]),
		Mask: net.CIDRMask(p.Bits(), 128),
	}
}

// ipNetToPrefix converts a *net.IPNet into a canonical masked netip.Prefix.
func ipNetToPrefix(n *net.IPNet) (netip.Prefix, bool) {
	if n == nil {
		return netip.Prefix{}, false
	}
	addr, ok := netip.AddrFromSlice(n.IP)
	if !ok {
		return netip.Prefix{}, false
	}
	addr = addr.Unmap()
	ones, bits := n.Mask.Size()
	if bits == 0 {
		return netip.Prefix{}, false
	}
	return netip.PrefixFrom(addr, ones).Masked(), true
}

// contributingGroups returns the distinct @name group names (without @) among
// tokens in written order.
func contributingGroups(tokens ...string) []string {
	var groups []string
	for _, tok := range tokens {
		name, ok := strings.CutPrefix(tok, "@")
		if !ok {
			continue
		}
		if slices.Contains(groups, name) {
			continue
		}
		groups = append(groups, name)
	}
	return groups
}

// formatAtGroups renders unprefixed group names as "@a, @b".
func formatAtGroups(names []string) string {
	var tb textbuf.Buffer
	for i, name := range names {
		if i > 0 {
			tb.Str(", ")
		}
		tb.Byte('@').Str(name)
	}
	return tb.String()
}

const (
	familyNameIPv4 = "IPv4"
	familyNameIPv6 = "IPv6"
)

// familyDescription renders a side's represented address families for a mismatch refusal.
func familyDescription(has4, has6 bool) string {
	switch {
	case has4 && has6:
		return "IPv4 and IPv6"
	case has4:
		return familyNameIPv4
	case has6:
		return familyNameIPv6
	default:
		return "no address family"
	}
}
