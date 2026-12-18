// Design: docs/architecture/web-interface.md -- the named next-hop ranges of the looking glass
// Design: docs/architecture/config/yang-config-design.md -- Address group membership
// Related: loader_extract.go -- ExtractLGSettings and ExtractLGConfig, the other readers of the block

package config

import (
	"net/netip"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// LGNextHopRangesMax is how many named next-hop ranges the looking glass
// takes, enforced independently on both written entries and expanded ranges.
// It restates `max-elements 256` of the list `next-hop-range` in
// internal/component/lg/yang/ze-lg-conf.yang, because the schema walk does not
// reach the `environment` section (validate_sections.go, validatedSections),
// so this reader is where the bound is enforced. The looking glass scans the
// whole list for each next hop it shows, which is why the list has a bound.
const LGNextHopRangesMax = 256

const (
	lgNextHopRangeListKey      = "next-hop-range"
	lgNextHopRangeList         = "environment looking-glass next-hop-range"
	lgNextHopRangePath         = lgNextHopRangeList + " "
	lgNextHopRangeNone         = "none"
	lgNextHopRangeAddressGroup = "address-group"
	lgNextHopRangeCIDRSource   = "cidr"
)

// ExtractLGNextHopRanges reads environment.looking-glass.next-hop-range: the
// names an operator gave to ranges of next-hop addresses, including policy
// address-group references (`@name`). Every written prefix must have host bits
// clear; bare host addresses normalize to `/32` or `/128`.
//
// It reads the list whether or not the block says `enabled true`. The looking
// glass also starts from ze.looking-glass.enabled and ze.looking-glass.listen,
// with no `enabled` leaf in the block, and that looking glass shows these
// names too. The function takes no `enabled` answer at all, so no caller can
// gate the names on it (plan/learned/RECURRING-PATTERNS.md, "An `enabled` gate
// on config extraction discards the service's security settings").
//
// A nil or empty answer with a nil error means the config yields no labeled
// range (for example, when the list is absent or every entry expands to
// explicit nobody / an empty complement). An error means the list cannot be
// used as written, and each one is an operator error whose last line is the
// statement that repairs the config:
//
//   - more than LGNextHopRangesMax written entries or expanded ranges
//   - literal `none` as a key
//   - a key with host bits set, an unreadable address/prefix, or a zone
//   - an unknown, wrong-kind, broken, or live-source `@group`, or a list of
//     only empty groups
//   - two distinct entries whose expanded ranges share one canonical prefix
//   - an entry that has no name
//   - an entry whose literal or expanded range is an IPv4-mapped IPv6 prefix,
//     such as ::ffff:198.51.100.0/120, which is written 198.51.100.0/24
//
// The hub calls this function at start and on reload to hand the names to the
// server. The looking glass registers ValidateLGNextHopRanges as its scoped
// original-tree validator (internal/component/lg/register.go).
func ExtractLGNextHopRanges(tree *Tree) (map[netip.Prefix]string, error) {
	return extractLGNextHopRanges(tree, false)
}

// ValidateLGNextHopRanges validates the looking-glass-specific rules on
// environment.looking-glass.next-hop-range during original-tree validation.
// It leaves missing, wrong-kind, broken, and live-source `@group` references,
// literal syntax and host-bit errors, literal `none` keys, and all-empty-group
// lists to the whole-tree reference walk (`referenceFailures`), so startup
// exclusion preserves left-out definition causes and avoids duplicate refusals.
// It enforces written and expanded bounds, IPv4-mapped refusal, required names,
// and duplicate expanded ranges across distinct keys.
func ValidateLGNextHopRanges(tree *Tree) error {
	_, err := extractLGNextHopRanges(tree, true)
	return err
}

func extractLGNextHopRanges(tree *Tree, deferReferenceErrors bool) (map[netip.Prefix]string, error) {
	if tree == nil {
		return nil, nil //nolint:nilnil // no tree names no range, which is an answer
	}
	envBlock := tree.GetContainer("environment")
	if envBlock == nil {
		return nil, nil //nolint:nilnil // no environment block names no range
	}
	if envBlock.IsInactive() {
		return nil, nil //nolint:nilnil // inactive environment block names no range
	}
	lg := envBlock.GetContainer("looking-glass")
	if lg == nil {
		return nil, nil //nolint:nilnil // no looking-glass block names no range
	}
	if lg.IsInactive() {
		return nil, nil //nolint:nilnil // inactive looking-glass block names no range
	}
	rawEntries := lg.GetListOrdered(lgNextHopRangeListKey)
	if len(rawEntries) == 0 {
		return nil, nil //nolint:nilnil // a block with no entry names no range
	}

	keys := make([]string, 0, len(rawEntries))
	entryNames := make([]string, 0, len(rawEntries))
	for _, entry := range rawEntries {
		if entry.Value != nil {
			if entry.Value.IsInactive() {
				continue
			}
		}
		key := lg.ListEntryKey(lgNextHopRangeListKey, entry.Key)
		name := ""
		if entry.Value != nil {
			name, _ = entry.Value.Get("name")
		}
		keys = append(keys, key)
		entryNames = append(entryNames, name)
	}
	if len(keys) == 0 {
		return nil, nil //nolint:nilnil // all entries inactive names no range
	}

	if len(keys) > LGNextHopRangesMax {
		return nil, opererr.New(
			"environment looking-glass holds "+strconv.Itoa(len(keys))+" next-hop-range entries, and it takes "+
				strconv.Itoa(LGNextHopRangesMax)+" at most",
			"the looking glass reads the whole list for each next hop it shows, so the list has a fixed size",
			"delete "+lgNextHopRangePath+keys[LGNextHopRangesMax])
	}

	lookup := lgPolicyLookup(tree)
	deferred, err := checkLGNextHopRangeKeys(keys, lookup, deferReferenceErrors)
	if err != nil {
		return nil, err
	}
	if deferred {
		// refuse-by-default: guards ValidateLGNextHopRanges -- referenceFailures owns missing/broken/live-source @group, literal syntax/host-bits, literal none, and all-empty-group errors on the same walk.
		return nil, nil //nolint:nilnil // deferred to whole-tree referenceFailures on the same validation walk
	}

	resolved, err := policygroup.ResolveStatic(lgNextHopRangeList, keys, lookup)
	if err != nil {
		return nil, err
	}

	names := make(map[netip.Prefix]string, len(keys))
	// writtenKeys holds the originating key each canonical prefix was first
	// expanded from, so a duplicate across two distinct keys names both keys
	// as the operator wrote them while overlaps inside one @group deduplicate.
	writtenKeys := make(map[netip.Prefix]string, len(keys))
	for i, contribution := range resolved.Values {
		key := keys[i]
		name := entryNames[i]
		if name == "" {
			return nil, opererr.New(
				lgNextHopRangePath+key+" has no name",
				"an entry with no name labels nothing, and the looking glass reads an empty name as no name",
				"set "+lgNextHopRangePath+key+" name <name>")
		}
		if err := addLGNextHopRangePrefixes(names, writtenKeys, key, name, contribution.IPv4); err != nil {
			return nil, err
		}
		if err := addLGNextHopRangePrefixes(names, writtenKeys, key, name, contribution.IPv6); err != nil {
			return nil, err
		}
	}
	return names, nil
}

// checkLGNextHopRangeKeys enforces key-level rules before ResolveStatic:
// literal `none` refusal, literal IPv4-mapped refusal, and key-form host-bit
// refusal (which suggests `rename` rather than a leaf-list delete/set). When
// deferReferenceErrors is true, failures owned by the whole-tree reference walk
// report deferred=true so ValidateLGNextHopRanges yields to referenceFailures.
func checkLGNextHopRangeKeys(keys []string, lookup policygroup.Lookup, deferReferenceErrors bool) (bool, error) {
	emptyCount := 0
	for _, key := range keys {
		if key == lgNextHopRangeNone {
			if deferReferenceErrors {
				return true, nil
			}
			return false, policygroup.NoneKeyError(lgNextHopRangeList)
		}
		groupName, isRef := lgNextHopGroupRef(key)
		if !isRef {
			if mapped, isMapped := parseMappedIPv6Literal(key); isMapped {
				return false, lgMappedRangeError(key, mapped)
			}
			if deferReferenceErrors {
				if lgLiteralOwnedByReferenceWalk(key) {
					return true, nil
				}
				continue
			}
			if err := policygroup.CheckLiteral(lgNextHopRangeList, key, nil, true); err != nil {
				return false, err
			}
			continue
		}
		if !deferReferenceErrors {
			continue
		}
		deferred, empty := lgGroupOwnedByReferenceWalk(key, groupName, lookup)
		if deferred {
			return true, nil
		}
		if empty {
			emptyCount++
		}
	}
	if deferReferenceErrors {
		if emptyCount == len(keys) {
			return true, nil
		}
	}
	return false, nil
}

func lgLiteralOwnedByReferenceWalk(key string) bool {
	// refuse-by-default: guards ValidateLGNextHopRanges -- referenceFailures owns literal syntax, zone, and host-bit refusals on the same walk.
	return policygroup.CheckLiteral(lgNextHopRangeList, key, nil, true) != nil
}

// lgGroupOwnedByReferenceWalk reports whether @groupName has a reference or
// definition error owned by the whole-tree reference walk (missing/wrong-kind
// group, broken source/invert, a member source other than cidr, or an invalid
// cidr member on its own definition), or whether the group is an empty
// placeholder.
func lgGroupOwnedByReferenceWalk(key, groupName string, lookup policygroup.Lookup) (deferred, empty bool) {
	group, found := lookup.Group(lgNextHopRangeAddressGroup, groupName)
	// refuse-by-default: guards ValidateLGNextHopRanges -- referenceFailures reports unknown, wrong-kind, and left-out @group names on the same walk.
	if !found {
		return true, false
	}
	sourceNode, sourceErr := policygroup.Source(groupName, group)
	// refuse-by-default: guards ValidateLGNextHopRanges -- validateAddressGroup owns broken definition source errors so Pass 0 excludes the definition first.
	if sourceErr != nil {
		return true, false
	}
	if sourceNode == "" {
		return false, true
	}
	// refuse-by-default: guards ValidateLGNextHopRanges -- referenceFailures refuses a live-source group on this leaf, which does not declare ze:sourced-address-group-reader, and names the fix.
	if sourceNode != lgNextHopRangeCIDRSource {
		return true, false
	}
	// refuse-by-default: guards ValidateLGNextHopRanges -- referenceFailures owns invalid cidr members on policy/address-group so Pass 0 excludes the definition and Pass 1 propagates LeftOut.
	if _, defErr := policygroup.ResolveStatic(lgNextHopRangeList, []string{key}, lookup); defErr != nil {
		return true, false
	}
	return false, false
}

func lgNextHopGroupRef(key string) (string, bool) {
	name, isRef := strings.CutPrefix(key, "@")
	if !isRef {
		return "", false
	}
	if !policygroup.ValidName(name) {
		return "", false
	}
	return name, true
}

func addLGNextHopRangePrefixes(
	names, writtenKeys map[netip.Prefix]string,
	key, name string,
	prefixes []netip.Prefix,
) error {
	for _, prefix := range prefixes {
		// An IPv4-mapped IPv6 range names nothing: the looking glass reads a
		// mapped next hop as the IPv4 address it holds, so only an IPv4 range
		// contains it.
		if prefix.Addr().Is4In6() {
			return lgMappedRangeError(key, prefix)
		}
		if first, taken := writtenKeys[prefix]; taken {
			if first == key {
				continue
			}
			return opererr.New(
				lgNextHopRangePath+first+" and "+lgNextHopRangePath+key+
					" name the same range, "+prefix.String(),
				"a range has one name, so the looking glass cannot choose which of the two to show beside a next hop",
				"delete "+lgNextHopRangePath+key)
		}
		if len(names) >= LGNextHopRangesMax {
			var tb textbuf.Buffer
			problem := tb.Str(lgNextHopRangeList).Str(" expands to more than ").
				Int(LGNextHopRangesMax).Str(" ranges (exceeded by ").Str(lgNextHopRangePath).Str(key).Byte(')').String()
			why := tb.Reset().Str("the looking glass reads the whole expanded list for each next hop it shows, so it takes ").
				Int(LGNextHopRangesMax).Str(" ranges at most").String()
			return opererr.New(problem, why, "delete "+lgNextHopRangePath+key)
		}
		writtenKeys[prefix] = key
		names[prefix] = name
	}
	return nil
}

// lgPolicyLookup builds a policygroup.Lookup from tree's active policy
// container, returning an empty delivered section when policy is absent or
// inactive so unknown @name references report unknown-group errors.
func lgPolicyLookup(tree *Tree) policygroup.Lookup {
	if tree == nil {
		return policygroup.FromSection(map[string]any{})
	}
	policy := tree.GetContainer("policy")
	if policy == nil {
		return policygroup.FromSection(map[string]any{})
	}
	if policy.IsInactive() {
		return policygroup.FromSection(map[string]any{})
	}
	return PolicyLookup(tree)
}

func parseMappedIPv6Literal(key string) (netip.Prefix, bool) {
	if strings.Contains(key, "/") {
		prefix, err := netip.ParsePrefix(key)
		if err != nil {
			return netip.Prefix{}, false
		}
		if !prefix.Addr().Is4In6() {
			return netip.Prefix{}, false
		}
		return prefix, true
	}
	addr, err := netip.ParseAddr(key)
	if err != nil {
		return netip.Prefix{}, false
	}
	if addr.Zone() != "" {
		return netip.Prefix{}, false
	}
	if !addr.Is4In6() {
		return netip.Prefix{}, false
	}
	return netip.PrefixFrom(addr, addr.BitLen()), true
}

func lgMappedRangeError(key string, prefix netip.Prefix) error {
	problem := lgNextHopRangePath + key + " is an IPv4-mapped IPv6 range, which names no next hop"
	if strings.HasPrefix(key, "@") {
		problem = lgNextHopRangePath + key + " expands to IPv4-mapped IPv6 range " + prefix.String() + ", which names no next hop"
	}
	return opererr.New(
		problem,
		"the looking glass reads an IPv4-mapped next hop as its IPv4 address, so the range that names it "+
			"is the IPv4 one"+lgMappedRangeAsIPv4(prefix),
		"delete "+lgNextHopRangePath+key)
}

// lgMappedRangeAsIPv4 ends the reason an IPv4-mapped range is refused with the
// IPv4 range to write in its place, such as ", 198.51.100.0/24". mapped MUST
// be a prefix whose address is IPv4-mapped. It answers "" for a range shorter
// than the 96 bits every mapped address shares: that range is wider than the
// whole of IPv4, so no IPv4 range stands for it.
func lgMappedRangeAsIPv4(mapped netip.Prefix) string {
	const mappedBits = 96
	if mapped.Bits() < mappedBits {
		return ""
	}
	return ", " + netip.PrefixFrom(mapped.Addr().Unmap(), mapped.Bits()-mappedBits).Masked().String()
}
