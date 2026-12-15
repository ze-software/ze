// Design: docs/architecture/plugin/rib-storage-design.md -- the honoring path that consumes a Rule
// RFC: standards/rfc/short/rfc7999.md -- Sections 3.1 and 3.3, the agreement this container records

// Package blackholecfg reads the per-peer `blackhole` container of a BGP config
// subtree.
//
// It holds what the container MEANS and nothing about who acts on it. Three
// deciders need the same answer about one session and each acts on a different
// side of it: the honoring path installs a discard route, origin validation
// keeps a route RFC 6811 would drop, and the origination path decides whether
// BLACKHOLE may go on that peer's wire. A second copy of this walk is what would
// let those three answers drift, the failure one shared community parse
// (attribute.CommunityKind) prevents for the community filter plugins.
//
// Delivery is the caller's problem and differs by caller: a plugin that declares
// WantsConfig is handed the subtree, and a command handler pulls it from the
// running tree. Neither shape appears here.
package blackholecfg

import (
	"cmp"
	"encoding/binary"
	"fmt"
	"net/netip"
	"slices"

	"github.com/ze-software/ze/internal/component/bgp/configjson"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// Rule is one peer's resolved `blackhole` container, after the bgp, group and
// peer levels are accumulated.
//
// Communities are the values this session agreed to. A listed community IS the
// agreement RFC 7999 asks for, which is why no separate boolean records it: a
// peer that named no community agreed to nothing. RFC 7999 Section 3.3 requires
// that agreement "on that particular BGP session" before an announcement is
// honored, and Section 3.1 requires it of "the two networks" before the
// community is advertised. One list answers both, because one session is what
// both sentences are about.
//
// Authorized is the set of prefixes the neighbor may advertise, which Section
// 3.3's other condition uses. Neither list alone lets a route be honored.
type Rule struct {
	Communities []attribute.Community
	Authorized  []netip.Prefix
}

// applyDefaultCommunity fills in the well-known value for a session that stated
// which prefixes its neighbor may blackhole within and named no community.
//
// RFC 7999 Section 4 states that "without an explicit configuration directive
// set by the operator, network elements SHOULD NOT discard traffic" toward a
// tagged prefix. The prefixes list IS that directive: an operator who writes the
// blocks a neighbor may blackhole within has configured blackhole handling for
// that session, and the same act is Section 3.3's agreement "on that particular
// BGP session". Section 4's default survives untouched, because a container with
// neither list still reaches nothing here.
//
// A STATED set is taken exactly and the well-known value is NOT unioned into it.
// An operator who names 65001:666 alone means it, and RFC 7999 Section 3.1 makes
// turning the well-known value off their choice to make.
//
// It runs on the RESOLVED rule, after bgp, group and peer are accumulated, so a
// community stated at any level suppresses the default for every level.
func (r Rule) applyDefaultCommunity() Rule {
	if len(r.Communities) > 0 || len(r.Authorized) == 0 {
		return r
	}
	r.Communities = []attribute.Community{attribute.CommunityBlackhole}
	return r
}

// Stated reports whether this peer stated anything at all. A peer that stated
// nothing is left out of the map Parse returns, so a deployment that does not
// use the feature pays one map miss and no wire scan.
func (r Rule) Stated() bool {
	return len(r.Communities) > 0 || len(r.Authorized) > 0
}

// Agreed reports whether this session agreed to one community value.
//
// RFC 7999 Section 3.1: "In a bilateral peering relationship, use of the
// BLACKHOLE community MUST be agreed upon by the two networks before advertising
// it." A peer that named 65001:666 and not the well-known value agreed to
// 65001:666, so this answers per value rather than per session.
func (r Rule) Agreed(c attribute.Community) bool {
	return slices.Contains(r.Communities, c)
}

// Carries reports whether a COMMUNITIES attribute value carries any of want.
//
// value is the attribute's value bytes, a sequence of 4-octet communities. The
// scan steps 4 octets at a time rather than searching for a byte pattern,
// because a match that straddles two adjacent communities is not the value.
// 0x0000FFFF followed by 0x029A0000 contains the four bytes of BLACKHOLE and
// carries no BLACKHOLE.
//
// A trailing partial community is ignored. RFC 7606 governs a malformed
// attribute, and this function is not where that is decided. An empty want set
// matches nothing, which is the closed state.
func Carries(value []byte, want []attribute.Community) bool {
	for i := 0; i+4 <= len(value); i += 4 {
		v := attribute.Community(binary.BigEndian.Uint32(value[i : i+4]))
		if slices.Contains(want, v) {
			return true
		}
	}
	return false
}

// level is one config level's resolved statement, before inheritance merges it.
// Both leaves are lists and both ACCUMULATE down the levels, so a group that
// agreed a community keeps it for every peer under it.
type level struct {
	communities []attribute.Community
	authorized  []netip.Prefix
}

// Raw retains the blackhole-relevant subset of a BGP config subtree so a
// policy-only reload can re-resolve @group authorizations without retaining
// unrelated peer fields (such as description) that would defeat unchanged-config
// comparisons. Entries are kept in canonical sorted order.
type Raw struct {
	bgp   rawBlock
	peers []rawPeer
}

type rawBlock struct {
	present     bool
	communities []attribute.Community
	hasPrefixes bool
	prefixes    []string
}

type rawPeer struct {
	name     string
	group    string
	template bool
	remoteIP string
	groupBlk rawBlock
	peerBlk  rawBlock
}

// Config level names and config keys used to locate and report blackhole values.
const (
	levelBGP           = "bgp"
	levelGroup         = "group of peer"
	levelPeer          = "peer"
	containerBlackhole = "blackhole"
	leafCommunities    = "communities"
	leafPrefixes       = "prefixes"
	bgpPrefixesLeaf    = "bgp blackhole prefixes"
	prefixesLeafSuffix = " blackhole prefixes"
)

// Extract captures the blackhole configuration structure from bgpCfg without
// resolving @group prefix references yet. Callers that participate in
// policy-only reloads retain the returned Raw and call Resolve whenever the
// policy section changes.
//
// Communities are validated here because they do not depend on policy groups.
// Unrelated BGP fields (such as peer descriptions) are omitted and peer entries
// are sorted deterministically so identical blackhole configurations compare
// equal with reflect.DeepEqual.
func Extract(bgpCfg map[string]any) (*Raw, error) {
	base, basePresent, err := extractBlock(bgpCfg, levelBGP, "")
	if err != nil {
		return nil, err
	}

	raw := &Raw{bgp: base}
	var walkErr error
	configjson.ForEachPeer(bgpCfg, func(peerName string, peerMap, groupMap map[string]any, origin configjson.PeerOrigin) {
		if walkErr != nil {
			return
		}
		var groupBlk rawBlock
		groupPresent := false
		if groupMap != nil {
			var groupErr error
			groupBlk, groupPresent, groupErr = extractBlock(groupMap, levelGroup, peerName)
			if groupErr != nil {
				walkErr = groupErr
				return
			}
		}
		var peerBlk rawBlock
		peerPresent := false
		if peerMap != nil {
			var peerErr error
			peerBlk, peerPresent, peerErr = extractBlock(peerMap, levelPeer, peerName)
			if peerErr != nil {
				walkErr = peerErr
				return
			}
		}
		if !basePresent && !groupPresent && !peerPresent {
			return
		}
		raw.peers = append(raw.peers, rawPeer{
			name:     peerName,
			group:    origin.Group,
			template: origin.Template,
			remoteIP: configjson.PeerRemoteIP(peerMap, groupMap),
			groupBlk: groupBlk,
			peerBlk:  peerBlk,
		})
	})
	if walkErr != nil {
		return nil, walkErr
	}
	slices.SortFunc(raw.peers, compareRawPeer)
	return raw, nil
}

// Resolve resolves every configured level's prefixes against groups before
// merging bgp -> group -> peer, then applies the well-known default community
// only when actual authorized prefixes exist and no community was stated.
func (r *Raw) Resolve(groups policygroup.Lookup) (map[configjson.PeerConfigKey]Rule, error) {
	if r == nil {
		return map[configjson.PeerConfigKey]Rule{}, nil
	}
	base, err := resolveBlock(r.bgp, bgpPrefixesLeaf, groups)
	if err != nil {
		return nil, err
	}

	out := make(map[configjson.PeerConfigKey]Rule)
	for i := range r.peers {
		p := &r.peers[i]
		lvl := base
		if p.groupBlk.present {
			groupLevel, groupErr := resolveBlock(p.groupBlk, groupPrefixesLeaf(p.group), groups)
			if groupErr != nil {
				return nil, groupErr
			}
			lvl = merge(lvl, groupLevel)
		}
		if p.peerBlk.present {
			peerLevel, peerErr := resolveBlock(p.peerBlk, peerPrefixesLeaf(p.group, p.name), groups)
			if peerErr != nil {
				return nil, peerErr
			}
			lvl = merge(lvl, peerLevel)
		}

		rule := Rule{Communities: lvl.communities, Authorized: lvl.authorized}
		if !rule.Stated() {
			continue
		}
		rule = rule.applyDefaultCommunity()

		if p.template {
			// A dynamic group states the agreement its members inherit. Its
			// connection > remote > ip is the "dynamic" placeholder, so the address
			// parse below would refuse the whole configuration -- and refusing is
			// wrong twice over: the operator wrote the block on the only object
			// that exists for a listen-range group, and the block loaded silently
			// doing nothing before the template was visited at all.
			out[configjson.GroupKey(p.group)] = rule
			continue
		}

		addr, addrErr := netip.ParseAddr(p.remoteIP)
		if addrErr != nil {
			// Refused rather than skipped. Every lookup keys on the address, so a
			// peer kept under a name nothing queries is a blackhole agreement that
			// reads as in force and does nothing. A peer inside a dynamic group
			// that states no address of its own lands here, and that is correct:
			// it is a NAMED peer, so the reactor never builds it from the template
			// and it has no address any consumer can produce.
			return nil, fmt.Errorf("blackhole: peer %q states a blackhole block and has no usable remote IP (%q)", p.name, p.remoteIP)
		}
		out[configjson.PeerConfigKey{ID: addr.String()}] = rule
	}
	return out, nil
}

// ResolveGlobal resolves only the bgp-level blackhole container against groups.
// The second return value is false when no bgp-level blackhole block is present.
func (r *Raw) ResolveGlobal(groups policygroup.Lookup) (Rule, bool, error) {
	if r == nil {
		return Rule{}, false, nil
	}
	if !r.bgp.present {
		return Rule{}, false, nil
	}
	base, err := resolveBlock(r.bgp, bgpPrefixesLeaf, groups)
	if err != nil {
		return Rule{}, false, err
	}
	return Rule{Communities: base.communities, Authorized: base.authorized}, true, nil
}

// Parse resolves the `blackhole` container for every configured peer and for
// every dynamic group's template, expanding any @group references in `prefixes`
// through policygroup.ResolveStatic against groups before cumulative merging.
//
// A configured peer is keyed by its remote IP, because every consumer identifies
// a session by address at runtime. configjson.PeerRemoteIP is the single correct
// reader for that value, and the plugins that identify peers by IP (RPKI,
// watchdog, role) all key on it.
//
// A dynamic group's members have no address in the config document: they are
// created from the group's template when a connection arrives, so the address
// the consumer holds at runtime exists nowhere here. The template is therefore
// keyed by the GROUP, under configjson.GroupKey, which is the one identity the
// template shares with the peers built from it. That is why the key is
// configjson.PeerConfigKey rather than a netip.Addr: the two namespaces are
// separated by the type, and a group named like a peer cannot answer that peer's
// lookup (configjson.PeerConfigKey).
//
// Inheritance is bgp, then group, then peer, the same order every other BGP
// plugin leaf uses. Both lists ACCUMULATE, matching their ze:cumulative
// declaration. Each level resolves its `prefixes` before merging, so an explicit
// `none`, nobody group, or empty complement at a narrower level adds zero
// authorization without erasing inherited prefixes from an outer level, and
// alone creates no default agreement.
//
// A malformed value is REFUSED rather than dropped. The container decides
// whether a peer can make Ze discard traffic, and whether Ze may ask a peer to
// discard it, so a dropped entry is an agreement the operator reads as in force
// in the running config and which does nothing.
func Parse(bgpCfg map[string]any, groups policygroup.Lookup) (map[configjson.PeerConfigKey]Rule, error) {
	raw, err := Extract(bgpCfg)
	if err != nil {
		return nil, err
	}
	return raw.Resolve(groups)
}

// extractBlock reads one level's blackhole container into rawBlock. lvl and
// peerName name the source of a rejected value; peerName is empty at the bgp
// level. The second return value reports whether a blackhole container is present.
func extractBlock(m map[string]any, lvl, peerName string) (rawBlock, bool, error) {
	if m == nil {
		return rawBlock{}, false, nil
	}
	rawVal, present := m[containerBlackhole]
	if !present {
		return rawBlock{}, false, nil
	}
	if rawVal == nil {
		return rawBlock{}, false, nil
	}
	block, ok := rawVal.(map[string]any)
	if !ok {
		return rawBlock{}, false, fmt.Errorf("blackhole: %s %q: blackhole block is not an object", lvl, peerName)
	}
	out := rawBlock{present: true}
	for _, s := range anyToStrings(block[leafCommunities]) {
		// Parsed here rather than compared as text later, because the wire scan
		// compares 4-octet values. attribute.ParseCommunity reads both the
		// well-known name and ASN:VAL, so "blackhole" and "65535:666" resolve to
		// the one value RFC 7999 registers.
		v, err := attribute.ParseCommunity(s)
		if err != nil {
			return rawBlock{}, false, fmt.Errorf(
				"blackhole: %s %q: communities %q is not a community value: %w", lvl, peerName, s, err)
		}
		out.communities = append(out.communities, attribute.Community(v))
	}

	rawPrefixes, hasPrefixes := block[leafPrefixes]
	if hasPrefixes && rawPrefixes != nil {
		members, err := extractPrefixMembers(rawPrefixes, lvl, peerName)
		if err != nil {
			return rawBlock{}, false, err
		}
		out.hasPrefixes = true
		out.prefixes = members
	}
	return out, true, nil
}

// resolveBlock expands one configured level's prefixes through
// policygroup.ResolveStatic before merging across inheritance levels.
func resolveBlock(blk rawBlock, leaf string, groups policygroup.Lookup) (level, error) {
	if !blk.present {
		return level{}, nil
	}
	out := level{communities: slices.Clone(blk.communities)}
	if !blk.hasPrefixes {
		return out, nil
	}
	// RFC 7999 Section 3.3: "The announced prefix is covered by an equal or
	// shorter prefix that the neighboring network is authorized to advertise."
	// ResolveStatic rejects host bits, unknown or live-source groups, empty
	// lists and sole empty placeholders, while normalizing bare hosts to
	// /32 or /128 and expanding static @group definitions (including invert yes)
	// into canonical prefixes. Literal none, nobody groups and empty
	// complements yield zero authorized prefixes without failing open.
	res, err := policygroup.ResolveStatic(leaf, blk.prefixes, groups)
	if err != nil {
		return level{}, err
	}
	for _, contrib := range res.Values {
		for _, pfx := range contrib.IPv4 {
			out.authorized = appendUniquePrefix(out.authorized, pfx)
		}
		for _, pfx := range contrib.IPv6 {
			out.authorized = appendUniquePrefix(out.authorized, pfx)
		}
	}
	return out, nil
}

// merge applies a more specific level over a less specific one. Both lists
// accumulate: a narrower level adds to what the wider one stated and never
// replaces it.
func merge(base, overlay level) level {
	out := level{
		communities: append(append([]attribute.Community(nil), base.communities...), overlay.communities...),
		authorized:  append([]netip.Prefix(nil), base.authorized...),
	}
	for _, pfx := range overlay.authorized {
		out.authorized = appendUniquePrefix(out.authorized, pfx)
	}
	return out
}

func appendUniquePrefix(dst []netip.Prefix, pfx netip.Prefix) []netip.Prefix {
	if slices.Contains(dst, pfx) {
		return dst
	}
	return append(dst, pfx)
}

func compareRawPeer(a, b rawPeer) int {
	if a.template != b.template {
		if a.template {
			return -1
		}
		return 1
	}
	if c := cmp.Compare(a.group, b.group); c != 0 {
		return c
	}
	return cmp.Compare(a.name, b.name)
}

func groupPrefixesLeaf(group string) string {
	var tb textbuf.Buffer
	return tb.Str("bgp group ").Str(configtext.QuoteCommandWord(group)).Str(prefixesLeafSuffix).String()
}

func peerPrefixesLeaf(group, peer string) string {
	var tb textbuf.Buffer
	if group != "" {
		return tb.Str("bgp group ").Str(configtext.QuoteCommandWord(group)).Str(" peer ").Str(configtext.QuoteCommandWord(peer)).Str(prefixesLeafSuffix).String()
	}
	return tb.Str("bgp peer ").Str(configtext.QuoteCommandWord(peer)).Str(prefixesLeafSuffix).String()
}

// extractPrefixMembers converts a present prefixes leaf-list value into a
// slice of member tokens, preserving empty slices and empty strings so
// policygroup.ResolveStatic refuses them with canonical operator diagnostics.
func extractPrefixMembers(v any, lvl, peerName string) ([]string, error) {
	switch s := v.(type) {
	case []any:
		out := make([]string, 0, len(s))
		for _, item := range s {
			str, ok := item.(string)
			if !ok {
				return nil, fmt.Errorf("blackhole: %s %q: prefixes member %v is not a string", lvl, peerName, item)
			}
			out = append(out, str)
		}
		return out, nil
	case []string:
		return slices.Clone(s), nil
	case string:
		return []string{s}, nil
	default:
		return nil, fmt.Errorf("blackhole: %s %q: prefixes is not a list of strings", lvl, peerName)
	}
}

// anyToStrings normalizes a leaf-list across the shapes the config framework and
// a JSON round-trip both produce: []any, []string, and a bare string for a
// single value.
func anyToStrings(v any) []string {
	switch s := v.(type) {
	case []any:
		out := make([]string, 0, len(s))
		for _, item := range s {
			if str, ok := item.(string); ok && str != "" {
				out = append(out, str)
			}
		}
		return out
	case []string:
		return s
	case string:
		if s == "" {
			return nil
		}
		return []string{s}
	}
	return nil
}
