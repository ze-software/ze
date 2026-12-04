// Design: docs/guide/route-policy.md -- inline prefix condition and shared prefix-bounds matching
// Related: statement.go -- PrefixCondition declaration
// Related: register_match.go -- registers compileRoutePrefixCondition on RouteConditions
// Related: match_route.go -- RouteConditions registry

package policy

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"

	"github.com/ze-software/ze/internal/core/configorder"
	"github.com/ze-software/ze/internal/core/configvalue"
	ribpolicy "github.com/ze-software/ze/internal/core/rib/policy"
)

const (
	prefixBitsMaxIPv4 = 32
	prefixBitsMaxIPv6 = 128
)

var (
	errPrefixConditionEmpty = errors.New("names no prefix; list at least one CIDR prefix or remove the condition")
	errPrefixEmpty          = errors.New("prefix is empty; specify an IPv4 or IPv6 CIDR prefix such as 192.0.2.0/24")
)

// PrefixEntry is one parsed CIDR prefix with validated inclusive length bounds.
// Ge and Le always satisfy Prefix.Bits() <= Ge <= Le <= familyMax when built by
// ParsePrefixBounds.
type PrefixEntry struct {
	Prefix netip.Prefix
	Ge     uint8
	Le     uint8
}

// Matches reports whether candidate lies within e.Prefix and has a prefix
// length within [e.Ge, e.Le]. Invalid and cross-family prefixes never match.
// It allocates nothing.
func (e PrefixEntry) Matches(candidate netip.Prefix) bool {
	if !candidate.IsValid() {
		return false
	}
	if !e.Prefix.IsValid() {
		return false
	}
	if candidate.Addr().Is4() != e.Prefix.Addr().Is4() {
		return false
	}
	bits := uint8(candidate.Bits()) //nolint:gosec // G115: valid netip.Prefix bits are 0..128
	if bits < e.Ge {
		return false
	}
	if bits > e.Le {
		return false
	}
	if bits < uint8(e.Prefix.Bits()) { //nolint:gosec // G115: valid netip.Prefix bits are 0..128
		return false
	}
	return e.Prefix.Contains(candidate.Addr())
}

// MatchesAnyPrefix reports whether candidate matches any entry in entries.
// It allocates nothing.
func MatchesAnyPrefix(entries []PrefixEntry, candidate netip.Prefix) bool {
	for i := range entries {
		if entries[i].Matches(candidate) {
			return true
		}
	}
	return false
}

// ParsePrefixBounds parses a CIDR prefix string and optional ge/le length
// bounds using exact-match-by-default semantics:
//   - neither ge nor le set: ge = bits, le = bits (exact match);
//   - ge set, le unset: ge = N, le = familyMax (32 for IPv4, 128 for IPv6);
//   - ge unset, le set: ge = bits, le = M;
//   - both set: ge = N, le = M.
//
// It refuses invalid CIDRs, non-integer bounds, bounds below the prefix length,
// bounds above the address family maximum, and ge > le.
func ParsePrefixBounds(prefixStr string, rawGe, rawLe any) (PrefixEntry, error) {
	if prefixStr == "" {
		return PrefixEntry{}, errPrefixEmpty
	}
	p, err := netip.ParsePrefix(prefixStr)
	if err != nil {
		return PrefixEntry{}, fmt.Errorf("invalid prefix %q: %w; use CIDR notation such as 192.0.2.0/24 or 2001:db8::/32", prefixStr, err)
	}
	p = p.Masked()

	familyMax := uint8(prefixBitsMaxIPv6)
	if p.Addr().Is4() {
		familyMax = prefixBitsMaxIPv4
	}
	bits := uint8(p.Bits()) //nolint:gosec // G115: valid netip.Prefix bits are 0..128

	geVal, hasGe, err := parsePrefixBound("ge", rawGe, bits, familyMax)
	if err != nil {
		return PrefixEntry{}, err
	}
	leVal, hasLe, err := parsePrefixBound("le", rawLe, bits, familyMax)
	if err != nil {
		return PrefixEntry{}, err
	}

	var ge, le uint8
	switch {
	case !hasGe && !hasLe:
		ge = bits
		le = bits
	case hasGe && !hasLe:
		ge = geVal
		le = familyMax
	case !hasGe && hasLe:
		ge = bits
		le = leVal
	default:
		ge = geVal
		le = leVal
	}

	if ge > le {
		return PrefixEntry{}, fmt.Errorf("ge %d > le %d; set ge less than or equal to le", ge, le)
	}

	return PrefixEntry{
		Prefix: p,
		Ge:     ge,
		Le:     le,
	}, nil
}

// parsePrefixBound coerces an optional ge/le config value and checks it against
// [bits, familyMax]. Nil reports (0, false, nil) so the caller applies the
// exact-match-by-default rule.
func parsePrefixBound(name string, raw any, bits, familyMax uint8) (uint8, bool, error) {
	if raw == nil {
		return 0, false, nil
	}
	val, ok := coerceBoundInt(raw)
	if !ok {
		return 0, false, fmt.Errorf("%s %v is not an integer; set %s between %d and %d", name, raw, name, bits, familyMax)
	}
	if val < int64(bits) {
		return 0, false, fmt.Errorf("%s %d is less than prefix length /%d; set %s to at least %d", name, val, bits, name, bits)
	}
	if val > int64(familyMax) {
		return 0, false, fmt.Errorf("%s %d exceeds family max %d; set %s to at most %d", name, val, familyMax, name, familyMax)
	}
	return uint8(val), true, nil //nolint:gosec // G115: val is checked within [bits, familyMax] where familyMax <= 128
}

// coerceBoundInt reads a prefix-length bound delivered as a YANG string,
// JSON float64, or Go integer type.
func coerceBoundInt(raw any) (int64, bool) {
	if v, ok := configvalue.Int(raw); ok {
		return v, true
	}
	switch n := raw.(type) {
	case int:
		return int64(n), true
	case int64:
		return n, true
	case uint8:
		return int64(n), true
	case uint64:
		if n > prefixBitsMaxIPv6 {
			return prefixBitsMaxIPv6 + 1, true
		}
		return int64(n), true //nolint:gosec // G115: n <= 128
	default:
		return 0, false
	}
}

// CompilePrefixEntries compiles the inline `when { prefix <cidr> { ge; le; } }`
// condition value into a non-empty slice of validated PrefixEntry values.
// It accepts both the map shape produced by Tree.ToPluginMap (where each key
// is a CIDR string and its value is an empty or {ge, le} map) and the RFC 7951
// slice-of-maps shape.
func CompilePrefixEntries(value any) ([]PrefixEntry, error) {
	if value == nil {
		return nil, errPrefixConditionEmpty
	}

	if slice, ok := value.([]any); ok {
		return compilePrefixEntriesSlice(slice)
	}

	byKey, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("prefix condition is %T; list at least one CIDR prefix", value)
	}
	if len(byKey) == 0 {
		return nil, errPrefixConditionEmpty
	}

	keys := make([]string, 0, len(byKey))
	for k := range byKey {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	out := make([]PrefixEntry, 0, len(keys))
	for _, key := range keys {
		rawBody := byKey[key]
		var entryMap map[string]any
		if rawBody != nil {
			m, ok := rawBody.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("prefix %q: entry body is %T, want a container", key, rawBody)
			}
			entryMap = m
		}
		entry, err := ParsePrefixBounds(key, entryMap["ge"], entryMap["le"])
		if err != nil {
			return nil, fmt.Errorf("prefix %q: %w", key, err)
		}
		out = append(out, entry)
	}
	return out, nil
}

func compilePrefixEntriesSlice(slice []any) ([]PrefixEntry, error) {
	entries, err := configorder.Entries(map[string]any{"prefix": slice}, "prefix", "prefix")
	if err != nil {
		return nil, err
	}
	if len(entries) == 0 {
		return nil, errPrefixConditionEmpty
	}
	out := make([]PrefixEntry, 0, len(entries))
	for _, e := range entries {
		entry, err := ParsePrefixBounds(e.Key, e.Map["ge"], e.Map["le"])
		if err != nil {
			return nil, fmt.Errorf("prefix %q: %w", e.Key, err)
		}
		out = append(out, entry)
	}
	return out, nil
}

// compileRoutePrefixCondition compiles the inline prefix condition over a
// ribpolicy.Route. The compiled check allocates nothing.
func compileRoutePrefixCondition(value any, _ InstanceResolver) (RouteCheck, error) {
	entries, err := CompilePrefixEntries(value)
	if err != nil {
		return nil, err
	}
	return func(r *ribpolicy.Route) (bool, error) {
		return MatchesAnyPrefix(entries, r.Prefix), nil
	}, nil
}
