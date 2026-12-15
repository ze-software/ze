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
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/configorder"
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	ribpolicy "github.com/ze-software/ze/internal/core/rib/policy"
	"github.com/ze-software/ze/internal/core/textbuf"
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
// ParsePrefixBounds or CheckPrefixBounds.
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

// LookupFromResolver adapts a policy InstanceResolver (name, kind) into a
// policygroup.Lookup (kind, name). A nil resolver yields an undelivered lookup.
func LookupFromResolver(resolve InstanceResolver) policygroup.Lookup {
	if resolve == nil {
		return policygroup.Lookup{}
	}
	return policygroup.FromLookupData(func(kind, name string) (map[string]any, bool) {
		cfg, err := resolve(name, kind)
		if err != nil {
			return nil, false
		}
		if cfg == nil {
			return map[string]any{}, true
		}
		return cfg, true
	})
}

// LookupFromPolicyTree builds a policygroup.Lookup over the active entries of a
// parsed policy config.Tree. A nil or inactive tree holds no definitions.
func LookupFromPolicyTree(policyTree *config.Tree) policygroup.Lookup {
	return policygroup.FromLookupData(func(kind, name string) (map[string]any, bool) {
		if policyTree == nil {
			return nil, false
		}
		if policyTree.IsInactive() {
			return nil, false
		}
		entry := policyTree.GetList(kind)[name]
		if entry == nil {
			return nil, false
		}
		if entry.IsInactive() {
			return nil, false
		}
		return entry.ToPluginMap(), true
	})
}

// ParsePrefixBounds parses a canonical CIDR prefix or bare host address and
// optional ge/le length bounds using exact-match-by-default semantics:
//   - neither ge nor le set: ge = bits, le = bits (exact match);
//   - ge set, le unset: ge = N, le = familyMax (32 for IPv4, 128 for IPv6);
//   - ge unset, le set: ge = bits, le = M;
//   - both set: ge = N, le = M.
//
// Bare host addresses normalize to /32 or /128. It refuses prefixes with host
// bits set, zone identifiers, invalid CIDRs, non-integer bounds, bounds below
// the prefix length, bounds above the address family maximum, and ge > le.
func ParsePrefixBounds(prefixStr string, rawGe, rawLe any) (PrefixEntry, error) {
	if prefixStr == "" {
		return PrefixEntry{}, errPrefixEmpty
	}
	network, err := parseCanonicalPrefixLiteral(prefixStr)
	if err != nil {
		return PrefixEntry{}, err
	}
	return CheckPrefixBounds(network, rawGe, rawLe)
}

// parseCanonicalPrefixLiteral parses a canonical CIDR prefix or bare host
// address, refusing host bits and zone identifiers with operator errors.
func parseCanonicalPrefixLiteral(prefixStr string) (netip.Prefix, error) {
	if strings.Contains(prefixStr, "/") {
		written, err := netip.ParsePrefix(prefixStr)
		if err != nil {
			var tb textbuf.Buffer
			return netip.Prefix{}, opererr.New(
				tb.Str("invalid prefix ").Quoted(prefixStr).Str(": ").Str(err.Error()).String(),
				"Write a canonical IPv4 or IPv6 CIDR prefix or bare host address.",
				"use a canonical CIDR prefix such as 192.0.2.0/24 or 2001:db8::/32",
			)
		}
		network := written.Masked()
		if written != network {
			return netip.Prefix{}, policygroup.HostBitsError("prefix", prefixStr, network, false)
		}
		return network, nil
	}
	addr, err := netip.ParseAddr(prefixStr)
	if err != nil {
		var tb textbuf.Buffer
		return netip.Prefix{}, opererr.New(
			tb.Str("invalid prefix ").Quoted(prefixStr).Str(": ").Str(err.Error()).String(),
			"Write a canonical IPv4 or IPv6 CIDR prefix or bare host address.",
			"use a canonical CIDR prefix such as 192.0.2.0/24 or 2001:db8::/32",
		)
	}
	if addr.Zone() != "" {
		return netip.Prefix{}, policygroup.CheckLiteral("prefix", prefixStr, nil, false)
	}
	return netip.PrefixFrom(addr, addr.BitLen()), nil
}

// CheckPrefixBounds validates optional ge/le length bounds against a canonical
// netip.Prefix and returns the validated PrefixEntry.
func CheckPrefixBounds(p netip.Prefix, rawGe, rawLe any) (PrefixEntry, error) {
	if !p.IsValid() {
		return PrefixEntry{}, errPrefixEmpty
	}
	if p != p.Masked() {
		return PrefixEntry{}, policygroup.HostBitsError("prefix", p.String(), p.Masked(), false)
	}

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

// validateRawPrefixBounds checks ge and le independently of any concrete prefix
// so reversed bounds (ge > le), non-integer bounds, or bounds outside [0, 128]
// are refused even when none, NobodyGroups, EmptyComplements, or an empty group
// contributes zero concrete prefixes.
func validateRawPrefixBounds(rawGe, rawLe any) error {
	geVal, hasGe, err := parseRawBound("ge", rawGe)
	if err != nil {
		return err
	}
	leVal, hasLe, err := parseRawBound("le", rawLe)
	if err != nil {
		return err
	}
	if hasGe && hasLe && geVal > leVal {
		var tb textbuf.Buffer
		return opererr.New(
			tb.Str("ge ").Int(int64(geVal)).Str(" > le ").Int(int64(leVal)).String(),
			"The minimum prefix length ge cannot exceed the maximum prefix length le.",
			"set ge less than or equal to le, or remove both bounds for exact matches",
		)
	}
	return nil
}

func parseRawBound(name string, raw any) (uint8, bool, error) {
	if raw == nil {
		return 0, false, nil
	}
	val, ok := coerceBoundInt(raw)
	if !ok {
		return 0, false, fmt.Errorf("%s %v is not an integer; set %s between 0 and %d", name, raw, name, prefixBitsMaxIPv6)
	}
	if val < 0 {
		return 0, false, fmt.Errorf("%s %d is negative; set %s between 0 and %d", name, val, name, prefixBitsMaxIPv6)
	}
	if val > prefixBitsMaxIPv6 {
		return 0, false, fmt.Errorf("%s %d exceeds family max %d; set %s to at most %d", name, val, prefixBitsMaxIPv6, name, prefixBitsMaxIPv6)
	}
	return uint8(val), true, nil //nolint:gosec // G115: val checked in [0, 128]
}

// ExpandPrefixBounds validates rawGe/rawLe against every resolved prefix in
// contrib (both IPv4 and IPv6, including complement prefixes from invert yes)
// and returns the expanded PrefixEntry values. Reversed or malformed bounds are
// refused even when contrib holds zero prefixes (none, NobodyGroups,
// EmptyComplements, or an empty placeholder group).
func ExpandPrefixBounds(entryPath string, contrib policygroup.Contribution, rawGe, rawLe any) ([]PrefixEntry, error) {
	if err := validateRawPrefixBounds(rawGe, rawLe); err != nil {
		return nil, wrapEntryBoundError(entryPath, contrib.Token, err)
	}
	total := len(contrib.IPv4) + len(contrib.IPv6)
	if total == 0 {
		return nil, nil
	}
	out := make([]PrefixEntry, 0, total)
	isGroup := strings.HasPrefix(contrib.Token, "@")
	for _, p := range contrib.IPv4 {
		entry, err := CheckPrefixBounds(p, rawGe, rawLe)
		if err != nil {
			if isGroup {
				return nil, groupPrefixBoundError(entryPath, contrib.Token, contrib.Inverted, p, rawGe, rawLe, err)
			}
			return nil, wrapEntryBoundError(entryPath, contrib.Token, err)
		}
		out = append(out, entry)
	}
	for _, p := range contrib.IPv6 {
		entry, err := CheckPrefixBounds(p, rawGe, rawLe)
		if err != nil {
			if isGroup {
				return nil, groupPrefixBoundError(entryPath, contrib.Token, contrib.Inverted, p, rawGe, rawLe, err)
			}
			return nil, wrapEntryBoundError(entryPath, contrib.Token, err)
		}
		out = append(out, entry)
	}
	return out, nil
}

func wrapEntryBoundError(entryPath, token string, cause error) error {
	var tb textbuf.Buffer
	if opErr, ok := errors.AsType[*opererr.Error](cause); ok {
		what := tb.Str(entryPath).Str(" (").Str(token).Str("): ").Str(opErr.Problem()).String()
		return opererr.New(what, opErr.Why(), opErr.Fix())
	}
	what := tb.Str(entryPath).Str(" (").Str(token).Str("): ").Str(cause.Error()).String()
	return opererr.New(
		what,
		"Prefix length bounds must satisfy prefix-length <= ge <= le <= family-max.",
		tb.Reset().Str("delete ").Str(entryPath).Str(" ge and le, for exact matches, or set valid bounds").String(),
	)
}

func groupPrefixBoundError(entryPath, groupToken string, inverted bool, member netip.Prefix, rawGe, rawLe any, cause error) error {
	var what, why, fix textbuf.Buffer
	what.Str(entryPath).Str(": group ").Str(groupToken)
	if inverted {
		what.Str(" complement prefix ")
	} else {
		what.Str(" member ")
	}
	what.Prefix(member).Str(" fails bound: ").Str(cause.Error())

	if inverted {
		why.Str("Every complement prefix of inverted group ").Str(groupToken).
			Str(" must satisfy the entry's ge/le bounds; Ze never discards a family or clamps a bound.")
	} else {
		why.Str("Every member of ").Str(groupToken).
			Str(" must satisfy the entry's ge/le bounds; Ze never discards a family or clamps a bound.")
	}

	familyMax := int64(prefixBitsMaxIPv6)
	if member.Addr().Is4() {
		familyMax = prefixBitsMaxIPv4
	}
	bits := int64(member.Bits())

	boundName, tooHigh, tooLow := offendingGroupBound(rawGe, rawLe, bits, familyMax)
	switch {
	case tooHigh:
		fix.Str("delete ").Str(entryPath).Byte(' ').Str(boundName).
			Str(", for exact matches, or split ").Str(groupToken).
			Str(" into separate IPv4 and IPv6 groups with their own entries")
	case tooLow:
		fix.Str("delete ").Str(entryPath).Byte(' ').Str(boundName).
			Str(", for exact matches, raise ").Str(boundName).Str(" to at least ").Int(bits).
			Str(", or split ").Str(groupToken).Str(" into separate groups with their own entries")
	default:
		fix.Str("delete ").Str(entryPath).Str(" ge and le, for exact matches, or split ").
			Str(groupToken).Str(" into separate groups with their own entries")
	}
	return opererr.New(what.String(), why.String(), fix.String())
}

func offendingGroupBound(rawGe, rawLe any, bits, familyMax int64) (boundName string, tooHigh, tooLow bool) {
	if rawGe != nil {
		if v, ok := coerceBoundInt(rawGe); ok {
			if v > familyMax {
				return "ge", true, false
			}
			if v < bits {
				return "ge", false, true
			}
		}
	}
	if rawLe != nil {
		if v, ok := coerceBoundInt(rawLe); ok {
			if v > familyMax {
				return "le", true, false
			}
			if v < bits {
				return "le", false, true
			}
		}
	}
	return "", false, false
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

// CompilePrefixEntries compiles the inline `when { prefix <member> { ge; le; } }`
// condition value into validated PrefixEntry values, resolving @group keys
// through resolve. A valid condition whose keys resolve to nobody or an empty
// complement returns an empty slice with nil error so the positive condition
// remains present and matches nothing.
func CompilePrefixEntries(value any, resolve InstanceResolver) ([]PrefixEntry, error) {
	return compilePrefixEntriesAt("when prefix", value, LookupFromResolver(resolve))
}

// compilePrefixEntriesAt compiles the inline prefix condition at leaf using
// lookup. It accepts both the map shape produced by Tree.ToPluginMap and the
// RFC 7951 slice-of-maps shape, resolves all keys together so an empty group
// beside a populated key contributes nothing while an all-empty list fails, and
// preserves each key's own ge/le bounds across its expanded members.
func compilePrefixEntriesAt(leaf string, value any, lookup policygroup.Lookup) ([]PrefixEntry, error) {
	if value == nil {
		return nil, errPrefixConditionEmpty
	}
	keys, bodies, err := extractPrefixKeyBodies(value)
	if err != nil {
		return nil, err
	}
	if len(keys) == 0 {
		return nil, errPrefixConditionEmpty
	}
	for _, key := range keys {
		if key == "" {
			return nil, errPrefixEmpty
		}
		if key == nobody {
			return nil, policygroup.NoneKeyError(leaf)
		}
		name, isRef := strings.CutPrefix(key, "@")
		if isRef && policygroup.ValidName(name) {
			continue
		}
		if err := policygroup.CheckLiteral(leaf, key, keys, true); err != nil {
			return nil, err
		}
	}

	res, err := policygroup.ResolveStatic(leaf, keys, lookup)
	if err != nil {
		return nil, err
	}

	out := make([]PrefixEntry, 0, len(res.IPv4)+len(res.IPv6))
	for i := range res.Values {
		var pathBuf textbuf.Buffer
		entryPath := pathBuf.Str(leaf).Byte(' ').Str(configtext.QuoteCommandWord(keys[i])).String()
		expanded, err := ExpandPrefixBounds(entryPath, res.Values[i], bodies[i]["ge"], bodies[i]["le"])
		if err != nil {
			return nil, err
		}
		out = append(out, expanded...)
	}
	return out, nil
}

func extractPrefixKeyBodies(value any) ([]string, []map[string]any, error) {
	if slice, ok := value.([]any); ok {
		entries, err := configorder.Entries(map[string]any{"prefix": slice}, "prefix", "prefix")
		if err != nil {
			return nil, nil, err
		}
		keys := make([]string, len(entries))
		bodies := make([]map[string]any, len(entries))
		for i, e := range entries {
			keys[i] = e.Key
			bodies[i] = e.Map
		}
		return keys, bodies, nil
	}

	byKey, ok := value.(map[string]any)
	if !ok {
		return nil, nil, fmt.Errorf("prefix condition is %T; list at least one CIDR prefix", value)
	}
	if len(byKey) == 0 {
		return nil, nil, errPrefixConditionEmpty
	}
	keys := make([]string, 0, len(byKey))
	for k := range byKey {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	bodies := make([]map[string]any, len(keys))
	for i, key := range keys {
		rawBody := byKey[key]
		if rawBody == nil {
			continue
		}
		m, ok := rawBody.(map[string]any)
		if !ok {
			return nil, nil, fmt.Errorf("prefix %q: entry body is %T, want a container", key, rawBody)
		}
		bodies[i] = m
	}
	return keys, bodies, nil
}

// compileRoutePrefixCondition compiles the inline prefix condition over a
// ribpolicy.Route. The compiled check allocates nothing.
func compileRoutePrefixCondition(value any, resolve InstanceResolver) (RouteCheck, error) {
	entries, err := CompilePrefixEntries(value, resolve)
	if err != nil {
		return nil, err
	}
	return func(r *ribpolicy.Route) (bool, error) {
		return MatchesAnyPrefix(entries, r.Prefix), nil
	}, nil
}
