// Design: docs/architecture/traffic/cp-survival-2-copp-port179.md -- the neighbor set CoPP derives from the bgp section
// Related: validate_mandatory_bgp.go -- IsDynamicBGPGroup and listEntries, the other readers of the bgp section's shape
// Related: bgp_peer_in_range.go -- the refusal of a single peer inside a dynamic group's range
//
// The addresses a BGP neighbor may connect from are declared once, in the
// `connection > remote` container of a peer or a dynamic group. This file is
// the one reader of that container. The BGP config resolve
// (bgpconfig.ResolveBGPTree), the reactor's peer parse and the CoPP plugin all
// read it here, so they cannot disagree about which sources are neighbors.
// It lives in the config component because CoPP (gate ze_copp) does not
// depend on BGP (gate ze_bgp): a build with ze_copp and without ze_bgp must
// still compile, so CoPP may import this always-on package and never a BGP one.

package config

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"

	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// bgpRemoteIPDynamic is the `connection > remote > ip` value that makes a group
// a dynamic group: its sessions come from any address in its ranges.
const bgpRemoteIPDynamic = "dynamic"

// BGPRemote answers the `connection > remote` container of one BGP session
// source (a peer, a group, or a resolved peer tree), in the shape Tree.ToMap
// and Tree.ToPluginMap write. It answers false when either container is absent.
func BGPRemote(source map[string]any) (map[string]any, bool) {
	connection, ok := source["connection"].(map[string]any)
	if !ok {
		return nil, false
	}
	remote, ok := connection["remote"].(map[string]any)
	if !ok {
		return nil, false
	}
	return remote, true
}

// BGPRemoteIP answers the `connection > remote > ip` value of one BGP session
// source. It answers false when the leaf is absent or empty. The value is the
// text the operator wrote: an address, or "dynamic" on a dynamic group.
func BGPRemoteIP(source map[string]any) (string, bool) {
	remote, ok := BGPRemote(source)
	if !ok {
		return "", false
	}
	ip, ok := remote["ip"].(string)
	if !ok {
		return "", false
	}
	if ip == "" {
		return "", false
	}
	return ip, true
}

// BGPRemoteRangeResult holds the resolved `connection > remote > range` state
// of one dynamic BGP group. Present distinguishes a missing leaf from a valid
// dormant template (LiteralNone, NobodyGroups, or EmptyComplements).
type BGPRemoteRangeResult struct {
	Present    bool
	Ranges     []netip.Prefix
	Resolution policygroup.Resolution
}

// Dormant reports whether a present range list explicitly admits zero addresses
// (literal none, a group holding none, or an inverted group whose complement is
// empty) while holding no eligible prefix.
func (r BGPRemoteRangeResult) Dormant() bool {
	if !r.Present {
		return false
	}
	if len(r.Ranges) > 0 {
		return false
	}
	if r.Resolution.LiteralNone {
		return true
	}
	if len(r.Resolution.NobodyGroups) > 0 {
		return true
	}
	return len(r.Resolution.EmptyComplements) > 0
}

// BGPRemoteRanges resolves the `range` leaf-list of a dynamic group's
// `connection > remote` container through policygroup.ResolveStatic. A
// leaf-list arrives as one string, a []string or a []any of strings, depending
// on the lowering; any malformed type or non-string element is refused rather
// than skipped.
//
// Present is false when the container holds no `range` leaf, so the caller can
// refuse a dynamic group with no range. Resolved prefixes keep both IPv4 and
// IPv6 families and distinct prefix lengths (deduplicating identical prefixes
// only, so longest-match selection and per-prefix GTSM publication remain
// intact). Explicit nobody (none, a group holding none, or EmptyComplements)
// returns Present=true with zero Ranges and Dormant()=true.
func BGPRemoteRanges(groupName string, remote map[string]any, groups policygroup.Lookup) (BGPRemoteRangeResult, error) {
	return BGPRemoteRangesInInstance("", groupName, remote, groups)
}

// BGPRemoteRangesInInstance resolves `connection > remote > range` for a
// dynamic group in the given network instance (empty for the default instance),
// naming the instance in operator-facing error messages and fixes.
func BGPRemoteRangesInInstance(instance, groupName string, remote map[string]any, groups policygroup.Lookup) (BGPRemoteRangeResult, error) {
	value, present := remote["range"]
	// refuse-by-default: guards BGPNeighborSources -- absent range leaf returns Present=false so callers refuse a dynamic group with no range.
	if !present {
		return BGPRemoteRangeResult{}, nil
	}
	leaf := bgpRemoteRangeLeafInInstance(instance, groupName)
	members, err := extractAddressMembers(leaf, value)
	if err != nil {
		return BGPRemoteRangeResult{}, err
	}
	resolved, err := policygroup.ResolveStatic(leaf, members, groups)
	if err != nil {
		return BGPRemoteRangeResult{}, err
	}
	ranges := make([]netip.Prefix, 0, len(resolved.IPv4)+len(resolved.IPv6))
	ranges = append(ranges, resolved.IPv4...)
	ranges = append(ranges, resolved.IPv6...)
	slices.SortFunc(ranges, comparePrefix)
	ranges = slices.Compact(ranges)
	return BGPRemoteRangeResult{
		Present:    true,
		Ranges:     ranges,
		Resolution: resolved,
	}, nil
}

// bgpRemoteRangeLeafInInstance returns the operator-facing config path for
// groupName's remote range leaf-list in instance, matching editor repair commands.
func bgpRemoteRangeLeafInInstance(instance, groupName string) string {
	base := BGPOperatorPath(instance)
	if groupName == "" {
		return base + " group connection remote range"
	}
	var tb textbuf.Buffer
	return tb.Str(base).Str(" group ").Str(configtext.QuoteCommandWord(groupName)).Str(" connection remote range").String()
}

// extractAddressMembers converts a lowered leaf-list value into its raw member
// tokens without dropping malformed items. A scalar empty string yields a
// single empty token so policygroup.ResolveStatic reports the invalid member.
func extractAddressMembers(leaf string, value any) ([]string, error) {
	switch v := value.(type) {
	case string:
		return []string{v}, nil
	case []string:
		return v, nil
	case []any:
		members := make([]string, len(v))
		for i, item := range v {
			text, ok := item.(string)
			if !ok {
				return nil, invalidAddressMemberTypeError(leaf)
			}
			members[i] = text
		}
		return members, nil
	default:
		return nil, invalidAddressMemberTypeError(leaf)
	}
}

func invalidAddressMemberTypeError(leaf string) error {
	var tb textbuf.Buffer
	problem := tb.Str(leaf).Str(" has invalid address members").String()
	return opererr.New(
		problem,
		"Every member must be an IPv4 or IPv6 address or prefix, @group, or none.",
		tb.Reset().Str("delete ").Str(leaf).Str(", then set ").Str(leaf).Str(" <prefix>").String(),
	)
}

// BGPNeighborSources answers every source address a configured BGP neighbor
// may connect from, read from the bgp section in the shape Tree.ToMap and
// Tree.ToPluginMap write (the body under the `bgp` key, not the wrapper):
//
//   - each static peer, standalone or in a group, as a host prefix of its
//     `connection > remote > ip`, resolved with the precedence ResolveBGPTree
//     applies: the peer's own value, then its group's, then the bgp level's;
//   - each dynamic group's resolved `range` entries, expanding @group
//     references through groups (dormant templates holding none, a nobody group,
//     or an empty complement contribute zero sources without error).
//
// The answer is sorted and holds no duplicate. A section with no peer and no
// group answers an empty list and no error.
//
// It refuses what the BGP config parse refuses (a static peer with no remote
// address, with `ip dynamic`, or with an address that does not parse; a
// dynamic group with no valid range), so it never omits a neighbor the parse
// would accept, and never answers a set for a section the parse rejects.
//
// RFC 7454 Section 4: "This protection SHOULD be achieved by an Access Control
// List (ACL) that would discard all packets directed to TCP port 179 on the
// local device and sourced from an address not known or permitted to become a
// BGP neighbor."
func BGPNeighborSources(bgp map[string]any, groups policygroup.Lookup) ([]netip.Prefix, error) {
	return BGPNeighborSourcesInInstance("", bgp, groups)
}

// BGPNeighborSourcesInInstance extracts every BGP neighbor source prefix from
// one bgp block (default when instance is empty, or a named network instance).
func BGPNeighborSourcesInInstance(instance string, bgp map[string]any, groups policygroup.Lookup) ([]netip.Prefix, error) {
	var sources []netip.Prefix
	prefix := "bgp/"
	if instance != "" {
		prefix = BGPOperatorPath(instance) + "/"
	}

	for name, peer := range listEntriesByKey(bgp, "peer") {
		srcPrefix, err := bgpStaticPeerSource(peer, nil, bgp)
		if err != nil {
			return nil, fmt.Errorf("%speer %s: %w", prefix, name, err)
		}
		sources = append(sources, srcPrefix)
	}

	for groupName, group := range listEntriesByKey(bgp, "group") {
		if IsDynamicBGPGroup(group) {
			remote, _ := BGPRemote(group) // IsDynamicBGPGroup answered true, so the container exists.
			rangeRes, err := BGPRemoteRangesInInstance(instance, groupName, remote, groups)
			if err != nil {
				return nil, fmt.Errorf("%sgroup %s: %w", prefix, groupName, err)
			}
			if !rangeRes.Present {
				return nil, fmt.Errorf("%sgroup %s: ip dynamic requires at least one range", prefix, groupName)
			}
			if len(rangeRes.Ranges) == 0 && !rangeRes.Dormant() {
				return nil, fmt.Errorf("%sgroup %s: ip dynamic requires at least one valid range", prefix, groupName)
			}
			sources = append(sources, rangeRes.Ranges...)
		}
		for peerName, peer := range listEntriesByKey(group, "peer") {
			srcPrefix, err := bgpStaticPeerSource(peer, group, bgp)
			if err != nil {
				return nil, fmt.Errorf("%sgroup %s peer %s: %w", prefix, groupName, peerName, err)
			}
			sources = append(sources, srcPrefix)
		}
	}

	slices.SortFunc(sources, comparePrefix)
	return slices.Compact(sources), nil
}

// BGPNeighborSourcesByInstance extracts BGP neighbor sources for every BGP
// block in tree, keyed by network instance name ("" for the default instance,
// or the VRF name for each named instance).
func BGPNeighborSourcesByInstance(tree *Tree, groups policygroup.Lookup) (map[string][]netip.Prefix, error) {
	blocks := BGPBlocks(tree)
	if len(blocks) == 0 {
		return map[string][]netip.Prefix{}, nil
	}
	byInstance := make(map[string][]netip.Prefix, len(blocks))
	for _, block := range blocks {
		sources, err := BGPNeighborSourcesInInstance(block.Instance, block.Tree.ToMap(), groups)
		if err != nil {
			return nil, err
		}
		byInstance[block.Instance] = sources
	}
	return byInstance, nil
}

// bgpStaticPeerSource answers one static peer's source as a host prefix.
func bgpStaticPeerSource(peer, group, bgp map[string]any) (netip.Prefix, error) {
	addr, err := bgpStaticPeerAddress(peer, group, bgp)
	if err != nil {
		return netip.Prefix{}, err
	}
	// A link-local peer carries its zone; a prefix holds no zone, and the
	// filter that consumes this set matches the address alone.
	addr = addr.WithZone("")
	return netip.PrefixFrom(addr, addr.BitLen()), nil
}

// bgpStaticPeerAddress answers one static peer's `connection > remote > ip` as
// written, zone included. The layers are read in ResolveBGPTree's precedence:
// peer, then group (nil for a standalone peer), then the bgp level.
func bgpStaticPeerAddress(peer, group, bgp map[string]any) (netip.Addr, error) {
	text, ok := BGPRemoteIP(peer)
	if !ok && group != nil {
		text, ok = BGPRemoteIP(group)
	}
	if !ok {
		text, ok = BGPRemoteIP(bgp)
	}
	if !ok {
		return netip.Addr{}, errors.New("missing required connection > remote > ip")
	}
	if text == bgpRemoteIPDynamic {
		return netip.Addr{}, errors.New("ip dynamic is only valid at group level, not on individual peers")
	}
	addr, err := netip.ParseAddr(text)
	if err != nil {
		return netip.Addr{}, fmt.Errorf("invalid remote ip %q: %w", text, err)
	}
	return addr, nil
}

// comparePrefix orders prefixes by address, then by length, so a sorted list
// is stable across reloads.
func comparePrefix(a, b netip.Prefix) int {
	if c := a.Addr().Compare(b.Addr()); c != 0 {
		return c
	}
	return a.Bits() - b.Bits()
}

// listEntriesByKey returns the entries of the list named name in data, keyed
// by the list key, in the shape Tree.ToMap writes. A value that is not an
// entry map (a lowered list order beside the entries) is skipped.
func listEntriesByKey(data map[string]any, name string) map[string]map[string]any {
	list, ok := data[name].(map[string]any)
	if !ok {
		return nil
	}
	entries := make(map[string]map[string]any, len(list))
	for key, v := range list {
		if entry, ok := v.(map[string]any); ok {
			entries[key] = entry
		}
	}
	return entries
}
