// Design: docs/architecture/plugin/rib-storage-design.md -- RFC 4271 Section 9.2.2.2 and RFC 9774 Section 5.2 route aggregation
// RFC: standards/rfc/short/rfc4271.md -- Section 5.1.7 AGGREGATOR and Section 9.2.2.2 route aggregation
// RFC: standards/rfc/short/rfc9774.md -- Section 5.2 consistent brief BGP aggregation
// RFC: standards/rfc/short/rfc9774.md -- Section 6.2 peers an aggregate is withheld from, Section 6.3 local discard
// Related: aggregate_peers.go -- decides which peers hold an aggregate and sends it to them
// Related: config_tx.go -- parses bgp.aggregate configuration and speaker identity
// Related: rib_bestchange.go -- triggers aggregate recomputation when contributing CIDR prefixes change

package rib

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/textparse"
	"github.com/ze-software/ze/internal/core/bgp/asn"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/rib/igpcost"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/rib/routetype"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// aggregateWithdrawBudget is how long the discard of a withdrawn aggregate waits
// for the peers to be told. No new command starts under the discard after it.
// The command in progress has its own limit (updateRouteRequest), so the
// discard always goes.
const aggregateWithdrawBudget = 10 * time.Second

var (
	errAggregateDifferentMED     = errors.New("bgp rib: cannot aggregate routes with different MULTI_EXIT_DISC attributes")
	errAggregateNonLocalNextHop  = errors.New("bgp rib: aggregate next-hop must identify a local interface on this BGP speaker")
	errAggregateNoLocalNextHop   = errors.New("bgp rib: no local interface address available for aggregate NEXT_HOP")
	errAggregateMissingSpeakerID = errors.New("bgp rib: AGGREGATOR requires valid local AS number and IPv4 router-id")
	errAggregateOriginASMissing  = errors.New("bgp rib: brief-origin-as not present in common leading AS_PATH")
	errAggregateNoOriginAS       = errors.New("bgp rib: no origin AS for the aggregate, because this router's local AS is not configured: set bgp session asn local, or name the origin with brief-origin-as")
)

// aggregateSpeaker identifies the local BGP speaker performing route
// aggregation (bgp.session.asn.local and bgp.router-id).
type aggregateSpeaker struct {
	LocalAS  uint32
	RouterID netip.Addr
}

// aggregateRule describes one configured `bgp aggregate <prefix>` entry.
type aggregateRule struct {
	Prefix            netip.Prefix
	Family            family.Family
	NextHop           netip.Addr
	IncludeAggregator bool
	BriefOriginAS     uint32
	HasBriefOriginAS  bool
}

// aggregateConfig holds all configured aggregate rules and the local speaker's
// own AS number and BGP Identifier.
type aggregateConfig struct {
	Speaker aggregateSpeaker
	Rules   []aggregateRule
}

// aggregateContributor captures the path attributes of one selected
// more-specific route contributing to a configured aggregate prefix.
type aggregateContributor struct {
	Prefix                netip.Prefix
	Origin                attribute.Origin
	ASPath                []uint32
	HadNonSequenceAS      bool
	NextHop               netip.Addr
	HasMED                bool
	MED                   uint32
	HasAtomicAggregate    bool
	ContributorAggregator [][]byte
	// ContributingASes holds every AS this route came through: all the ASes of
	// its AS_PATH, whichever segment names them, and the AS of the external
	// neighbor it was learned from. ASPath above is only the leading sequence.
	ContributingASes []uint32
}

// synthesizedAggregate is the resulting aggregate route produced by
// synthesizeAggregate from the current contributing Loc-RIB routes.
type synthesizedAggregate struct {
	Prefix          netip.Prefix
	Family          family.Family
	Origin          attribute.Origin
	ASPath          []uint32
	NextHop         netip.Addr
	HasMED          bool
	MED             uint32
	AtomicAggregate bool
	HasAggregator   bool
	AggregatorAS    uint32
	AggregatorIP    netip.Addr
	Attributes      []byte
	// ContributingASes is the sorted set of ASes the aggregate was formed from.
	// It never reaches the wire: it says which peers the aggregate is withheld
	// from (RFC 9774 Section 6.2, aggregateWithheldFrom).
	ContributingASes []uint32
}

// equal reports whether two synthesized aggregates produce identical forwarding
// and wire attribute output.
func (a *synthesizedAggregate) equal(b *synthesizedAggregate) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil {
		return false
	}
	if b == nil {
		return false
	}
	if a.Prefix != b.Prefix {
		return false
	}
	if a.Family != b.Family {
		return false
	}
	if a.NextHop != b.NextHop {
		return false
	}
	return bytes.Equal(a.Attributes, b.Attributes)
}

// parseAggregateConfig reads `bgp.router-id`, `bgp.session.asn.local`, and
// `bgp.aggregate` from the delivered BGP configuration subtree. Returns an
// empty aggregateConfig (len(Rules) == 0) when no aggregate entries are configured.
func parseAggregateConfig(bgpCfg map[string]any) (aggregateConfig, error) {
	var cfg aggregateConfig
	aggRaw, present := bgpCfg["aggregate"]
	if present && aggRaw != nil {
		aggMap, ok := aggRaw.(map[string]any)
		if !ok {
			return aggregateConfig{}, fmt.Errorf("bgp rib: aggregate must be a map, got %T", aggRaw)
		}
		if len(aggMap) > 0 {
			speaker, err := parseAggregateSpeaker(bgpCfg)
			if err != nil {
				return aggregateConfig{}, err
			}
			keys := make([]string, 0, len(aggMap))
			for key := range aggMap {
				keys = append(keys, key)
			}
			slices.Sort(keys)

			rules := make([]aggregateRule, 0, len(keys))
			// Two keys can name one prefix, because the host bits of a key are
			// dropped. Two rules for one aggregate would replace each other at
			// every recomputation.
			keyOf := make(map[netip.Prefix]string, len(keys))
			for _, key := range keys {
				entryMap, ok := aggMap[key].(map[string]any)
				if !ok {
					return aggregateConfig{}, fmt.Errorf("bgp rib: aggregate %q must be an object, got %T", key, aggMap[key])
				}
				rule, err := parseAggregateRule(key, entryMap)
				if err != nil {
					return aggregateConfig{}, err
				}
				if err := refuseUnformableAggregate(rule, speaker); err != nil {
					return aggregateConfig{}, err
				}
				if first, taken := keyOf[rule.Prefix]; taken {
					return aggregateConfig{}, fmt.Errorf("bgp aggregate %s and bgp aggregate %s are both the prefix %s, and one prefix has one aggregate: keep the entry you want and remove the other, with `delete bgp aggregate %s` or `delete bgp aggregate %s`",
						first, key, rule.Prefix, first, key)
				}
				keyOf[rule.Prefix] = key
				rules = append(rules, rule)
			}
			cfg.Speaker = speaker
			cfg.Rules = rules
		}
	}
	return cfg, nil
}

// refuseUnformableAggregate refuses a rule that this router can never form a
// route for, whatever contributes to it, and names what to set. Accepting it
// would leave the operator with an aggregate that is suppressed for ever.
//
// RFC 9774 Section 5.2: "The desired origin AS could be the aggregating AS itself."
// RFC 4271 Section 5.1.7: "A BGP speaker that performs route aggregation MAY
// add the AGGREGATOR attribute, which SHALL contain its own AS number and IP
// address."
func refuseUnformableAggregate(rule aggregateRule, speaker aggregateSpeaker) error {
	// RFC 9774 Section 5.2, Section 6.1
	if _, err := aggregateOriginAS(rule, speaker); err != nil {
		return fmt.Errorf("bgp aggregate %s: %w", rule.Prefix, err)
	}
	// RFC 4271 Section 5.1.7
	if _, _, _, err := aggregateOwnAggregator(rule, speaker); err != nil {
		return fmt.Errorf("bgp aggregate %s: %w: set bgp session asn local and bgp router-id, or set aggregator false on this aggregate", rule.Prefix, err)
	}
	return nil
}

func parseAggregateSpeaker(bgpCfg map[string]any) (aggregateSpeaker, error) {
	var speaker aggregateSpeaker
	if ridStr, ok := bgpCfg["router-id"].(string); ok && ridStr != "" {
		addr, err := netip.ParseAddr(ridStr)
		if err != nil {
			return aggregateSpeaker{}, fmt.Errorf("bgp rib: invalid bgp router-id %q: %w", ridStr, err)
		}
		if !addr.Is4() {
			return aggregateSpeaker{}, fmt.Errorf("bgp rib: bgp router-id %q must be IPv4", ridStr)
		}
		speaker.RouterID = addr
	}
	if sessMap, ok := bgpCfg["session"].(map[string]any); ok {
		if asnMap, ok := sessMap["asn"].(map[string]any); ok {
			if rawLocal, present := asnMap["local"]; present {
				localAS, err := parseAggregateASN(rawLocal)
				if err != nil {
					return aggregateSpeaker{}, fmt.Errorf("bgp rib: invalid session.asn.local: %w", err)
				}
				speaker.LocalAS = localAS
			}
		}
	}
	return speaker, nil
}

func parseAggregateRule(key string, entry map[string]any) (aggregateRule, error) {
	pfxStr := key
	if rawPfx, ok := entry["prefix"].(string); ok && rawPfx != "" {
		pfxStr = rawPfx
	}
	pfx, err := netip.ParsePrefix(pfxStr)
	if err != nil {
		return aggregateRule{}, fmt.Errorf("bgp rib: invalid aggregate prefix %q: %w", pfxStr, err)
	}
	pfx = pfx.Masked()
	fam := family.IPv4Unicast
	if pfx.Addr().Is6() {
		fam = family.IPv6Unicast
	}

	rule := aggregateRule{
		Prefix:            pfx,
		Family:            fam,
		IncludeAggregator: true,
	}

	if rawNH, present := entry["next-hop"]; present && rawNH != nil {
		nhStr, ok := rawNH.(string)
		if !ok {
			return aggregateRule{}, fmt.Errorf("bgp rib: aggregate %s next-hop must be a string", pfx)
		}
		if nhStr != "" {
			nh, err := netip.ParseAddr(nhStr)
			if err != nil {
				return aggregateRule{}, fmt.Errorf("bgp rib: aggregate %s invalid next-hop %q: %w", pfx, nhStr, err)
			}
			if nh.Is4() != pfx.Addr().Is4() {
				return aggregateRule{}, fmt.Errorf("bgp rib: aggregate %s next-hop %s address family mismatch", pfx, nh)
			}
			rule.NextHop = nh
		}
	}

	if rawAgg, present := entry["aggregator"]; present && rawAgg != nil {
		include, err := parseAggregateBool(rawAgg)
		if err != nil {
			return aggregateRule{}, fmt.Errorf("bgp rib: aggregate %s aggregator: %w", pfx, err)
		}
		rule.IncludeAggregator = include
	}

	if rawOrigin, present := entry["brief-origin-as"]; present && rawOrigin != nil {
		originAS, err := parseAggregateASN(rawOrigin)
		if err != nil {
			return aggregateRule{}, fmt.Errorf("bgp rib: aggregate %s brief-origin-as: %w", pfx, err)
		}
		if originAS == 0 {
			return aggregateRule{}, fmt.Errorf("bgp rib: aggregate %s brief-origin-as must be non-zero", pfx)
		}
		rule.BriefOriginAS = originAS
		rule.HasBriefOriginAS = true
	}

	return rule, nil
}

func parseAggregateBool(raw any) (bool, error) {
	switch v := raw.(type) {
	case bool:
		return v, nil
	case string:
		b, err := strconv.ParseBool(v)
		if err != nil {
			return false, fmt.Errorf("invalid boolean %q: %w", v, err)
		}
		return b, nil
	default:
		return false, fmt.Errorf("unsupported boolean type %T", raw)
	}
}

func parseAggregateASN(raw any) (uint32, error) {
	switch v := raw.(type) {
	case float64:
		if v < 0 {
			return 0, fmt.Errorf("ASN %v out of range", v)
		}
		if v > float64(^uint32(0)) {
			return 0, fmt.Errorf("ASN %v out of range", v)
		}
		if float64(uint32(v)) != v {
			return 0, fmt.Errorf("ASN %v out of range", v)
		}
		return uint32(v), nil
	case string:
		// asn.Parse reads every RFC 5396 spelling (asplain and asdot) and
		// its error already names the value and the accepted forms.
		return asn.Parse(v)
	default:
		return 0, fmt.Errorf("unsupported ASN type %T", raw)
	}
}

// synthesizeAggregate builds an aggregated BGP route from contributing selected
// routes according to RFC 4271 Sections 5.1.7 and 9.2.2.2 and RFC 9774 Section 5.2.
//
// RFC 4271 Section 9.2.2.2: "Routes that have different MULTI_EXIT_DISC
// attributes SHALL NOT be aggregated."
//
// RFC 4271 Section 9.2.2.2: "ORIGIN attribute: If at least one route among
// routes that are aggregated has ORIGIN with the value INCOMPLETE, then the
// aggregated route MUST have the ORIGIN attribute with the value INCOMPLETE.
// Otherwise, if at least one route among routes that are aggregated has ORIGIN
// with the value EGP, then the aggregated route MUST have the ORIGIN attribute
// with the value EGP."
//
// RFC 4271 Section 9.2.2.2: "NEXT_HOP: When aggregating routes that have
// different NEXT_HOP attributes, the NEXT_HOP attribute of the aggregated route
// SHALL identify an interface on the BGP speaker that performs the aggregation."
//
// RFC 4271 Section 9.2.2.2: "ATOMIC_AGGREGATE: If at least one of the routes to
// be aggregated has ATOMIC_AGGREGATE path attribute, then the aggregated route
// SHALL have this attribute as well."
//
// RFC 4271 Section 9.2.2.2: "AGGREGATOR: Any AGGREGATOR attributes from the
// routes to be aggregated MUST NOT be included in the aggregated route."
//
// RFC 4271 Section 5.1.7: "A BGP speaker that performs route aggregation MAY
// add the AGGREGATOR attribute, which SHALL contain its own AS number and IP
// address."
//
// RFC 9774 Section 5.2: "To ensure a consistent BGP origin AS is announced for
// aggregate BGP routes for implementations of \"brief\" BGP aggregation, the
// implementation MUST be configured to truncate the AS_PATH after the
// right-most instance of the desired origin AS for the aggregate."
func synthesizeAggregate(rule aggregateRule, speaker aggregateSpeaker, localAddrs []netip.Addr, contributors []aggregateContributor) (*synthesizedAggregate, error) {
	if len(contributors) == 0 {
		return nil, nil //nolint:nilnil // no contributors means no aggregate; the caller branches on nil
	}

	// RFC 4271 Section 9.2.2.2: refuse aggregation if MED differs.
	hasMED, commonMED, err := aggregateCheckMED(contributors)
	if err != nil {
		return nil, err
	}

	// RFC 4271 Section 9.2.2.2: compute ORIGIN (INCOMPLETE > EGP > IGP).
	origin := aggregateOrigin(contributors)

	// RFC 4271 Section 9.2.2.2: resolve NEXT_HOP.
	nextHop, err := aggregateNextHop(rule, localAddrs, contributors)
	if err != nil {
		return nil, err
	}

	// RFC 9774 Section 5.2 and RFC 4271 Section 9.2.2.2: compute the
	// consistent-brief AS_PATH without AS_SET.
	asPath, asExcluded, err := aggregateBriefASPath(rule, speaker, contributors)
	if err != nil {
		return nil, err
	}

	// RFC 4271 Section 9.2.2.2 and Section 5.1.6: inherit ATOMIC_AGGREGATE or
	// attach when AS numbers were excluded by brief aggregation.
	atomicAgg := aggregateAtomic(contributors, asExcluded)

	// RFC 4271 Section 5.1.7: attach only this speaker's own AS and IP when enabled.
	hasAggregator, aggAS, aggIP, err := aggregateOwnAggregator(rule, speaker)
	if err != nil {
		return nil, err
	}

	agg := &synthesizedAggregate{
		Prefix:          rule.Prefix,
		Family:          rule.Family,
		Origin:          origin,
		ASPath:          asPath,
		NextHop:         nextHop,
		HasMED:          hasMED,
		MED:             commonMED,
		AtomicAggregate: atomicAgg,
		HasAggregator:   hasAggregator,
		AggregatorAS:    aggAS,
		AggregatorIP:    aggIP,

		ContributingASes: aggregateContributingASes(contributors),
	}
	agg.Attributes = encodeAggregateAttributes(agg, contributors)
	return agg, nil
}

// aggregateCheckMED enforces RFC 4271 Section 9.2.2.2: "Routes that have
// different MULTI_EXIT_DISC attributes SHALL NOT be aggregated."
func aggregateCheckMED(contributors []aggregateContributor) (bool, uint32, error) {
	firstHas := contributors[0].HasMED
	firstMED := contributors[0].MED
	for i := 1; i < len(contributors); i++ {
		if contributors[i].HasMED != firstHas {
			return false, 0, errAggregateDifferentMED
		}
		if firstHas && contributors[i].MED != firstMED {
			return false, 0, errAggregateDifferentMED
		}
	}
	return firstHas, firstMED, nil
}

// aggregateOrigin enforces RFC 4271 Section 9.2.2.2: "ORIGIN attribute: If at
// least one route among routes that are aggregated has ORIGIN with the value
// INCOMPLETE, then the aggregated route MUST have the ORIGIN attribute with the
// value INCOMPLETE. Otherwise, if at least one route among routes that are
// aggregated has ORIGIN with the value EGP, then the aggregated route MUST have
// the ORIGIN attribute with the value EGP."
func aggregateOrigin(contributors []aggregateContributor) attribute.Origin {
	hasEGP := false
	for i := range contributors {
		if contributors[i].Origin == attribute.OriginIncomplete {
			return attribute.OriginIncomplete
		}
		if contributors[i].Origin == attribute.OriginEGP {
			hasEGP = true
		}
	}
	if hasEGP {
		return attribute.OriginEGP
	}
	return attribute.OriginIGP
}

// aggregateNextHop enforces RFC 4271 Section 9.2.2.2: "NEXT_HOP: When
// aggregating routes that have different NEXT_HOP attributes, the NEXT_HOP
// attribute of the aggregated route SHALL identify an interface on the BGP
// speaker that performs the aggregation."
//
// Only addresses belonging to localAddrs (the speaker's configured interface
// addresses and session local addresses) qualify. A BGP Identifier (router-id)
// is not assumed to be an interface IP unless it also appears in localAddrs.
func aggregateNextHop(rule aggregateRule, localAddrs []netip.Addr, contributors []aggregateContributor) (netip.Addr, error) {
	firstNH := contributors[0].NextHop
	allSame := firstNH.IsValid()
	for i := 1; i < len(contributors); i++ {
		if contributors[i].NextHop != firstNH {
			allSame = false
			break
		}
	}
	if allSame {
		return firstNH, nil
	}

	wantV4 := rule.Family == family.IPv4Unicast
	if rule.NextHop.IsValid() {
		if !isLocalSpeakerAddress(rule.NextHop, localAddrs) {
			return netip.Addr{}, fmt.Errorf("%w: %s", errAggregateNonLocalNextHop, rule.NextHop)
		}
		return rule.NextHop, nil
	}

	for _, addr := range localAddrs {
		if !addr.IsValid() {
			continue
		}
		if addr.Is4() != wantV4 {
			continue
		}
		if addr.IsLoopback() {
			continue
		}
		if addr.IsUnspecified() {
			continue
		}
		if addr.IsLinkLocalUnicast() {
			continue
		}
		return addr, nil
	}
	return netip.Addr{}, errAggregateNoLocalNextHop
}

func isLocalSpeakerAddress(candidate netip.Addr, localAddrs []netip.Addr) bool {
	if !candidate.IsValid() {
		return false
	}
	return slices.Contains(localAddrs, candidate.Unmap())
}

// aggregateOriginAS answers the AS the aggregate is originated from: the one the
// operator named with brief-origin-as, or this router's own AS. An aggregate
// always has one. Keeping the contributors' whole common AS_PATH instead would
// let its origin AS change as contributors come and go (Section 5.1), so a
// router whose local AS is not known makes no aggregate.
//
// RFC 9774 Section 6.1: "When aggregating prefixes, network operators MUST use consistent brief aggregation as described in Section 5.2."
// RFC 9774 Section 5.2: "The desired origin AS could be the aggregating AS itself."
func aggregateOriginAS(rule aggregateRule, speaker aggregateSpeaker) (uint32, error) {
	if rule.HasBriefOriginAS {
		return rule.BriefOriginAS, nil
	}
	if speaker.LocalAS == 0 {
		return 0, errAggregateNoOriginAS
	}
	return speaker.LocalAS, nil
}

// aggregateBriefASPath computes the longest common leading AS_SEQUENCE across
// contributors without emitting any AS_SET (RFC 9774 Section 3), and truncates
// it after the right-most instance of the aggregate's origin AS. A local AS the
// sequence does not hold gives an empty AS_PATH, which is how this router's own
// routes look here: the reactor adds the local AS toward an external peer.
//
// RFC 9774 Section 5.2: "To ensure a consistent BGP origin AS is announced for
// aggregate BGP routes for implementations of \"brief\" BGP aggregation, the
// implementation MUST be configured to truncate the AS_PATH after the
// right-most instance of the desired origin AS for the aggregate."
func aggregateBriefASPath(rule aggregateRule, speaker aggregateSpeaker, contributors []aggregateContributor) ([]uint32, bool, error) {
	// RFC 9774 Section 5.2, Section 6.1
	originAS, err := aggregateOriginAS(rule, speaker)
	if err != nil {
		return nil, false, err
	}

	common := slices.Clone(contributors[0].ASPath)
	excluded := contributors[0].HadNonSequenceAS
	for i := 1; i < len(contributors); i++ {
		if contributors[i].HadNonSequenceAS {
			excluded = true
		}
		other := contributors[i].ASPath
		limit := min(len(common), len(other))
		match := 0
		for match < limit && common[match] == other[match] {
			match++
		}
		if match < len(common) || match < len(other) {
			excluded = true
		}
		common = common[:match]
	}

	rightMost := -1
	for i, asnVal := range common {
		if asnVal == originAS {
			rightMost = i
		}
	}
	if rightMost >= 0 {
		if rightMost+1 < len(common) {
			excluded = true
		}
		return slices.Clone(common[:rightMost+1]), excluded, nil
	}
	// RFC 9774 Section 5.2: "The desired origin AS could be the aggregating AS itself."
	// originAS is never 0, so an unknown local AS matches nothing here.
	if originAS == speaker.LocalAS {
		if len(common) > 0 {
			excluded = true
		}
		return nil, excluded, nil
	}
	return nil, false, fmt.Errorf("%w: %d", errAggregateOriginASMissing, originAS)
}

// aggregateAtomic enforces RFC 4271 Section 9.2.2.2: "ATOMIC_AGGREGATE: If at
// least one of the routes to be aggregated has ATOMIC_AGGREGATE path attribute,
// then the aggregated route SHALL have this attribute as well."
func aggregateAtomic(contributors []aggregateContributor, asExcluded bool) bool {
	if asExcluded {
		return true
	}
	for i := range contributors {
		if contributors[i].HasAtomicAggregate {
			return true
		}
	}
	return false
}

// aggregateOwnAggregator enforces RFC 4271 Section 5.1.7: "A BGP speaker that
// performs route aggregation MAY add the AGGREGATOR attribute, which SHALL
// contain its own AS number and IP address."
func aggregateOwnAggregator(rule aggregateRule, speaker aggregateSpeaker) (bool, uint32, netip.Addr, error) {
	if !rule.IncludeAggregator {
		return false, 0, netip.Addr{}, nil
	}
	if speaker.LocalAS == 0 {
		return false, 0, netip.Addr{}, errAggregateMissingSpeakerID
	}
	if !speaker.RouterID.IsValid() {
		return false, 0, netip.Addr{}, errAggregateMissingSpeakerID
	}
	if !speaker.RouterID.Is4() {
		return false, 0, netip.Addr{}, errAggregateMissingSpeakerID
	}
	return true, speaker.LocalAS, speaker.RouterID, nil
}

// aggregateAggregatorAttributes enforces RFC 4271 Section 9.2.2.2: "AGGREGATOR:
// Any AGGREGATOR attributes from the routes to be aggregated MUST NOT be
// included in the aggregated route." It explicitly discards all contributor
// AGGREGATOR and AS4_AGGREGATOR attributes and appends only this speaker's own
// AGGREGATOR when agg.HasAggregator is set.
func aggregateAggregatorAttributes(dst []byte, agg *synthesizedAggregate, contributors []aggregateContributor) []byte {
	// Discard every contributor AGGREGATOR / AS4_AGGREGATOR: none may be copied
	// into the aggregated route regardless of whether the speaker adds its own.
	_ = contributors
	if !agg.HasAggregator {
		return dst
	}
	var buf [8]byte
	binary.BigEndian.PutUint32(buf[0:4], agg.AggregatorAS)
	ip4 := agg.AggregatorIP.As4()
	copy(buf[4:8], ip4[:])
	return appendAggregateAttr(dst, byte(attribute.FlagOptional|attribute.FlagTransitive), byte(attribute.AttrAggregator), buf[:])
}

// encodeAggregateAttributes encodes the synthesized aggregate's BGP path
// attributes in canonical ascending type-code order (RFC 4271 Sections 4.3, 5,
// 5.1.7, and 9.2.2.2), using 4-byte ASNs to match bgp-rib's internal wire format.
func encodeAggregateAttributes(agg *synthesizedAggregate, contributors []aggregateContributor) []byte {
	var out []byte

	// Type 1: ORIGIN (well-known mandatory, flags 0x40, length 1).
	out = append(out, byte(attribute.FlagTransitive), byte(attribute.AttrOrigin), 1, byte(agg.Origin))

	// Type 2: AS_PATH (well-known mandatory, flags 0x40/0x50, 4-byte AS_SEQUENCE).
	asVal := encodeASPath4(agg.ASPath)
	out = appendAggregateAttr(out, byte(attribute.FlagTransitive), byte(attribute.AttrASPath), asVal)

	// Type 3: NEXT_HOP (well-known mandatory for IPv4 unicast, flags 0x40, length 4).
	if agg.Family == family.IPv4Unicast && agg.NextHop.Is4() {
		nh4 := agg.NextHop.As4()
		out = appendAggregateAttr(out, byte(attribute.FlagTransitive), byte(attribute.AttrNextHop), nh4[:])
	}

	// Type 4: MULTI_EXIT_DISC (optional non-transitive, flags 0x80, length 4).
	if agg.HasMED {
		var med [4]byte
		binary.BigEndian.PutUint32(med[:], agg.MED)
		out = appendAggregateAttr(out, byte(attribute.FlagOptional), byte(attribute.AttrMED), med[:])
	}

	// Type 5: LOCAL_PREF (well-known discretionary, flags 0x40, length 4, default 100).
	var lp [4]byte
	binary.BigEndian.PutUint32(lp[:], 100)
	out = appendAggregateAttr(out, byte(attribute.FlagTransitive), byte(attribute.AttrLocalPref), lp[:])

	// Type 6: ATOMIC_AGGREGATE (well-known discretionary, flags 0x40, length 0).
	if agg.AtomicAggregate {
		out = appendAggregateAttr(out, byte(attribute.FlagTransitive), byte(attribute.AttrAtomicAggregate), nil)
	}

	// Type 7: AGGREGATOR (optional transitive, flags 0xC0, speaker's own only;
	// contributor AGGREGATOR / AS4_AGGREGATOR attributes are never included).
	out = aggregateAggregatorAttributes(out, agg, contributors)

	return out
}

// formatAggregateAnnounceCommand builds the engine `update text` announce
// command that advertises agg to BGP peers (Adj-RIB-Out -> wire UPDATE).
// Using `update text` passes the aggregate through the reactor's Builder path
// (planBatchAttrs), which handles per-peer eBGP AS_PATH prepending, LOCAL_PREF
// stripping on eBGP, RFC 6793 2-byte/4-byte AGGREGATOR transcoding, IPv4
// NEXT_HOP, and IPv6 MP_REACH_NLRI next-hop encoding.
func formatAggregateAnnounceCommand(agg *synthesizedAggregate) string {
	var sb textbuf.Buffer
	sb.Str("update text origin ").Str(agg.Origin.LowerString())
	if len(agg.ASPath) > 0 {
		p := &attribute.ASPath{Segments: []attribute.ASPathSegment{{Type: attribute.ASSequence, ASNs: agg.ASPath}}}
		var scratch [128]byte
		sb.Byte(' ')
		sb.Write(p.AppendText(scratch[:0]))
	}
	if agg.HasMED {
		sb.Str(" med ").Uint32(agg.MED)
	}
	sb.Str(" local-preference 100")
	if agg.AtomicAggregate {
		sb.Str(" atomic-aggregate")
	}
	if agg.HasAggregator {
		sb.Str(" aggregator ").Uint32(agg.AggregatorAS).Byte(':').Str(agg.AggregatorIP.String())
	}
	sb.Str(" nhop ").Str(agg.NextHop.String())
	if textparse.LegacyNLRISection(agg.Family.String(), textparse.IPv6NextHopText(agg.NextHop.String())) {
		sb.Str(" nlri add ")
	} else {
		sb.Str(" mp ").Str(agg.Family.String()).Str(" add ")
	}
	sb.Str(agg.Prefix.String())
	return sb.String()
}

// formatAggregateWithdrawCommand builds the engine `update text` withdrawal
// command that withdraws agg from BGP peers when its contributors disappear or
// become ineligible (e.g., differing MED).
func formatAggregateWithdrawCommand(agg *synthesizedAggregate) string {
	var sb textbuf.Buffer
	sb.Str("update text")
	if textparse.LegacyNLRISection(agg.Family.String(), false) {
		sb.Str(" nlri del ")
	} else {
		sb.Str(" mp ").Str(agg.Family.String()).Str(" del ")
	}
	sb.Str(agg.Prefix.String())
	return sb.String()
}

func encodeASPath4(asns []uint32) []byte {
	if len(asns) == 0 {
		return nil
	}
	var out []byte
	for start := 0; start < len(asns); start += 255 {
		end := min(start+255, len(asns))
		seg := asns[start:end]
		out = append(out, byte(attribute.ASSequence), byte(len(seg)))
		for _, a := range seg {
			var b [4]byte
			binary.BigEndian.PutUint32(b[:], a)
			out = append(out, b[:]...)
		}
	}
	return out
}

func appendAggregateAttr(dst []byte, flags, code byte, val []byte) []byte {
	if len(val) > 255 {
		flags |= 0x10 // Extended Length bit (RFC 4271 Section 4.3)
		dst = append(dst, flags, code, byte(len(val)>>8), byte(len(val)))
	} else {
		dst = append(dst, flags, code, byte(len(val)))
	}
	return append(dst, val...)
}

// parseContributorAttrs extracts RFC 4271 Section 9.2.2.2 aggregation inputs
// from a selected route's canonical 4-byte wire attribute block.
func parseContributorAttrs(pfx netip.Prefix, attrs []byte, fallbackNH netip.Addr) aggregateContributor {
	c := aggregateContributor{
		Prefix:  pfx,
		Origin:  attribute.OriginIGP,
		NextHop: fallbackNH,
	}
	iter := attribute.NewAttrIterator(attrs)
	for code, _, val, ok := iter.Next(); ok; code, _, val, ok = iter.Next() {
		// Only attributes participating in RFC 4271 Section 9.2.2.2 aggregation are read.
		//exhaustive:ignore
		switch code {
		case attribute.AttrOrigin:
			if len(val) == 1 {
				c.Origin = attribute.Origin(val[0])
			}
		case attribute.AttrASPath:
			c.ASPath, c.HadNonSequenceAS = parseASPath4ForAggregate(val)
			c.ContributingASes = appendASPath4ContributingASes(c.ContributingASes, val)
		case attribute.AttrNextHop:
			if len(val) == 4 {
				c.NextHop = parseNextHopAddr(val)
			}
		case attribute.AttrMED:
			if len(val) == 4 {
				c.HasMED = true
				c.MED = binary.BigEndian.Uint32(val)
			}
		case attribute.AttrAtomicAggregate:
			c.HasAtomicAggregate = true
		case attribute.AttrAggregator, attribute.AttrAS4Aggregator:
			c.ContributorAggregator = append(c.ContributorAggregator, slices.Clone(val))
		}
	}
	return c
}

// parseASPath4ForAggregate reads the leading contiguous AS_SEQUENCE ASNs from a
// 4-byte wire AS_PATH. On encountering any non-AS_SEQUENCE segment (AS_SET,
// AS_CONFED_SEQUENCE, AS_CONFED_SET), it sets hadNonSeq and stops immediately
// so trailing AS_SEQUENCE segments after a non-sequence boundary are never
// concatenated onto the leading sequence.
func parseASPath4ForAggregate(data []byte) ([]uint32, bool) {
	var seq []uint32
	hadNonSeq := false
	off := 0
	for off+2 <= len(data) {
		segType := attribute.ASPathSegmentType(data[off])
		count := int(data[off+1])
		off += 2
		need := count * 4
		if off+need > len(data) {
			break
		}
		if segType != attribute.ASSequence {
			hadNonSeq = true
			break
		}
		for i := range count {
			seq = append(seq, binary.BigEndian.Uint32(data[off+i*4:off+i*4+4]))
		}
		off += need
	}
	return seq, hadNonSeq
}

// ActiveAggregate returns a snapshot copy of the currently synthesized
// aggregate route for prefix, and reports whether one is active.
func (r *RIBManager) ActiveAggregate(prefix netip.Prefix) (*synthesizedAggregate, bool) {
	r.aggregateMu.Lock()
	defer r.aggregateMu.Unlock()
	agg, found := r.activeAggregates[prefix.Masked()]
	if !found {
		return nil, false
	}
	cp := *agg
	cp.ASPath = slices.Clone(agg.ASPath)
	cp.Attributes = slices.Clone(agg.Attributes)
	cp.ContributingASes = slices.Clone(agg.ContributingASes)
	return &cp, true
}

// originIsOwnAggregate reports whether an admitted origin is the aggregate this
// RIB makes for key. The engine names the process that sent the command, and
// the aggregate is stored before its command is sent, so a command of this
// process for the prefix of an active aggregate is that aggregate.
// Caller MUST NOT hold aggregateMu.
func (r *RIBManager) originIsOwnAggregate(producer rpc.OriginProducer, key advertiseKey) bool {
	if producer.Kind != rpc.OriginProducerProcess {
		return false
	}
	if producer.Name != r.plugin.InstanceName() {
		return false
	}
	r.aggregateMu.Lock()
	defer r.aggregateMu.Unlock()
	agg := r.activeAggregates[key.prefix]
	if agg == nil {
		return false
	}
	return agg.Family == key.family
}

func (r *RIBManager) snapshotActiveAggregates() []*synthesizedAggregate {
	r.aggregateMu.Lock()
	defer r.aggregateMu.Unlock()
	if len(r.activeAggregates) == 0 {
		return nil
	}
	out := make([]*synthesizedAggregate, 0, len(r.activeAggregates))
	for _, agg := range r.activeAggregates {
		cp := *agg
		cp.ASPath = slices.Clone(agg.ASPath)
		cp.Attributes = slices.Clone(agg.Attributes)
		cp.ContributingASes = slices.Clone(agg.ContributingASes)
		out = append(out, &cp)
	}
	slices.SortFunc(out, func(a, b *synthesizedAggregate) int {
		if a.Prefix.Bits() != b.Prefix.Bits() {
			if a.Prefix.Bits() < b.Prefix.Bits() {
				return -1
			}
			return 1
		}
		return a.Prefix.Addr().Compare(b.Prefix.Addr())
	})
	return out
}

// appendActiveAggregateReplayEntries appends BestChangeAdd entries for every
// currently active aggregate route into changesByFamily for replayBestPaths
// and replayRedistribute.
func (r *RIBManager) appendActiveAggregateReplayEntries(changesByFamily map[family.Family][]bestChangeEntry) {
	for _, agg := range r.snapshotActiveAggregates() {
		entry := aggregateBestChange(agg, ribevents.BestChangeAdd)
		changesByFamily[agg.Family] = append(changesByFamily[agg.Family], entry)
	}
}

// recomputeAllAggregates recomputes every configured aggregate rule and
// withdraws any previously active aggregate whose rule was removed.
func (r *RIBManager) recomputeAllAggregates() {
	if cfg := r.aggregateCfg.Load(); cfg != nil {
		for i := range cfg.Rules {
			r.recomputeAggregateRule(cfg.Rules[i].Prefix)
		}
	}

	r.aggregatePublishMu.Lock()
	defer r.aggregatePublishMu.Unlock()

	// Read again under the mutex: a reload that ran meanwhile may have added a
	// rule, and its aggregate must not be withdrawn here.
	configured := make(map[netip.Prefix]struct{})
	if cfg := r.aggregateCfg.Load(); cfg != nil {
		for i := range cfg.Rules {
			configured[cfg.Rules[i].Prefix] = struct{}{}
		}
	}

	r.aggregateMu.Lock()
	var removed []*synthesizedAggregate
	for pfx, prev := range r.activeAggregates {
		if _, exists := configured[pfx]; !exists {
			delete(r.activeAggregates, pfx)
			removed = append(removed, prev)
		}
	}
	for pfx := range r.aggregateReasons {
		if _, exists := configured[pfx]; !exists {
			delete(r.aggregateReasons, pfx)
			r.wakeAggregateReportsLocked()
		}
	}
	r.aggregateMu.Unlock()

	for _, prev := range removed {
		r.withdrawAggregateRoute(prev)
	}
}

// noteAggregateReason records why the aggregate for prefix is not formed, and
// logs the reason only when it differs from the recorded one: every election of
// a contributor recomputes the aggregate. A nil err clears the record, so the
// same reason is logged again when it comes back. A changed record wakes
// runAggregateReports, which keeps the warning on the report bus.
// Caller MUST NOT hold aggregateMu.
func (r *RIBManager) noteAggregateReason(prefix netip.Prefix, err error) {
	r.aggregateMu.Lock()
	if err == nil {
		if _, recorded := r.aggregateReasons[prefix]; recorded {
			delete(r.aggregateReasons, prefix)
			r.wakeAggregateReportsLocked()
		}
		r.aggregateMu.Unlock()
		return
	}
	reason := err.Error()
	if r.aggregateReasons[prefix] == reason {
		r.aggregateMu.Unlock()
		return
	}
	if r.aggregateReasons == nil {
		r.aggregateReasons = make(map[netip.Prefix]string)
	}
	r.aggregateReasons[prefix] = reason
	r.wakeAggregateReportsLocked()
	r.aggregateMu.Unlock()

	logger().Warn("bgp-rib: aggregate route suppressed",
		"code", codeDoctorBGPAggregateSuppressed,
		"prefix", prefix,
		"error", err)
}

// covers reports whether a route of fam for prefix is more specific than the
// aggregate, so that it can contribute to it.
func (rule *aggregateRule) covers(fam family.Family, prefix netip.Prefix) bool {
	if rule.Family != fam {
		return false
	}
	if !rule.Prefix.Contains(prefix.Addr()) {
		return false
	}
	return prefix.Bits() > rule.Prefix.Bits()
}

// recomputeAggregatesForPrefix recomputes every configured aggregate rule whose
// prefix strictly covers changedPfx (i.e. changedPfx is a more-specific route).
func (r *RIBManager) recomputeAggregatesForPrefix(fam family.Family, changedPfx netip.Prefix) {
	cfg := r.aggregateCfg.Load()
	if cfg == nil {
		return
	}
	for i := range cfg.Rules {
		if cfg.Rules[i].covers(fam, changedPfx) {
			r.recomputeAggregateRule(cfg.Rules[i].Prefix)
		}
	}
}

// aggregateRuleFor answers the rule configured now for prefix and the speaker
// that goes with it, and false when the configuration has none.
func (r *RIBManager) aggregateRuleFor(prefix netip.Prefix) (aggregateRule, aggregateSpeaker, bool) {
	cfg := r.aggregateCfg.Load()
	if cfg == nil {
		return aggregateRule{}, aggregateSpeaker{}, false
	}
	for i := range cfg.Rules {
		if cfg.Rules[i].Prefix == prefix {
			return cfg.Rules[i], cfg.Speaker, true
		}
	}
	return aggregateRule{}, aggregateSpeaker{}, false
}

// commonNextHop answers the next hop every contributor carries, and false when
// they differ, when it names no address, or when there is no contributor.
func commonNextHop(contributors []aggregateContributor) (netip.Addr, bool) {
	if len(contributors) == 0 {
		return netip.Addr{}, false
	}
	first := contributors[0].NextHop
	for i := range contributors {
		if contributors[i].NextHop != first {
			return netip.Addr{}, false
		}
	}
	return first, first.IsValid()
}

// formAggregate makes the aggregate of the routes selected now, nil when
// nothing contributes. The addresses of this router are read only when the
// contributors have no common next hop, the one case that needs them: reading
// them asks the kernel.
func (r *RIBManager) formAggregate(rule aggregateRule, speaker aggregateSpeaker) (*synthesizedAggregate, error) {
	contributors := r.contributorsBesideDiscard(rule, r.gatherAggregateContributors(rule.Family, rule.Prefix))
	var localAddrs []netip.Addr
	if _, common := commonNextHop(contributors); len(contributors) > 0 && !common {
		localAddrs = r.aggregateLocalAddresses()
	}
	// RFC 4271 Section 9.2.2.2, Section 5.1.7; RFC 9774 Section 5.2
	return synthesizeAggregate(rule, speaker, localAddrs, contributors)
}

// recomputeAggregateRule brings the aggregate for prefix up to date with the
// selected routes and the configuration. A rule that is no longer configured is
// left to recomputeAllAggregates, which withdraws its aggregate.
//
// While a purge runs it only marks the prefix, and the end of the purge calls it
// again (aggregateMarks). A purge that begins while the contributors are read
// can have taken some of them away, so that result is not used.
// Caller MUST NOT hold a bestPrev shard lock, peerMu or aggregateMu.
func (r *RIBManager) recomputeAggregateRule(prefix netip.Prefix) {
	r.aggregatePublishMu.Lock()
	defer r.aggregatePublishMu.Unlock()

	var rule aggregateRule
	var nextAgg *synthesizedAggregate
	for {
		begun, purging := r.aggregateMarks.markIfPurging(prefix)
		if purging {
			return
		}
		current, speaker, configured := r.aggregateRuleFor(prefix)
		if !configured {
			return
		}
		formed, err := r.formAggregate(current, speaker)
		if r.aggregateMarks.purgeBeganSince(begun) {
			continue
		}
		if err != nil {
			formed = nil
		}
		r.noteAggregateReason(prefix, err)
		rule, nextAgg = current, formed
		break
	}

	r.aggregateMu.Lock()
	if r.activeAggregates == nil {
		r.activeAggregates = make(map[netip.Prefix]*synthesizedAggregate)
	}
	prev := r.activeAggregates[rule.Prefix]
	sameRoute := prev.equal(nextAgg)
	if sameRoute && prev.sameContributingASes(nextAgg) {
		r.aggregateMu.Unlock()
		return
	}
	if nextAgg == nil {
		delete(r.activeAggregates, rule.Prefix)
	} else {
		r.activeAggregates[rule.Prefix] = nextAgg
	}
	r.aggregateMu.Unlock()

	if nextAgg == nil {
		r.withdrawAggregateRoute(prev)
		return
	}
	if sameRoute {
		// Only the set of contributing ASes changed. The route itself did not,
		// so the Loc-RIB and the best-change consumers have nothing to hear.
		// RFC 9774 Section 6.2: the peers that hold it may differ now.
		r.settleAggregatePeers(rule.Prefix, nextAgg, false)
		return
	}
	action := ribevents.BestChangeAdd
	if prev != nil {
		action = ribevents.BestChangeUpdate
	}
	r.publishAggregateRoute(nextAgg, action)
}

// gatherAggregateContributors walks selected CIDR routes strictly more specific
// than aggPrefix. It calls r.replayPath under each shard's read lock, obeying
// replayPath's shard-before-peerMu lock contract so peerIdx cannot race with
// concurrent peer-down removal. externalNeighborAS takes peerMu under the same
// order.
func (r *RIBManager) gatherAggregateContributors(fam family.Family, aggPrefix netip.Prefix) []aggregateContributor {
	fs := r.bestPrev.familyShards(fam, false)
	if fs == nil {
		return nil
	}

	var contributors []aggregateContributor
	for i := range fs.shards {
		sh := &fs.shards[i]
		sh.mu.RLock()
		if sh.store.cidr {
			sh.store.direct.Iterate(func(pfx netip.Prefix, prev bestPrevRecord) bool {
				if !aggPrefix.Contains(pfx.Addr()) {
					return true
				}
				if pfx.Bits() <= aggPrefix.Bits() {
					return true
				}
				owner := r.bestPathInterner.ownerAt(prev.rec.peerIdx())
				peerAddr := r.bestPathInterner.peerAt(prev.rec.peerIdx())
				nextHop := r.bestPathInterner.nextHopAt(prev.rec.nextHopIdx())
				_, attrs, _, _, held := r.replayPath(fam, pfx, nil, owner, peerAddr, prev.pathID)
				if !held {
					return true
				}
				c := parseContributorAttrs(pfx, attrs, nextHop)
				if neighbor, external := r.externalNeighborAS(owner); external {
					c.ContributingASes = append(c.ContributingASes, neighbor)
				}
				contributors = append(contributors, c)
				return true
			})
		}
		sh.mu.RUnlock()
	}

	if len(contributors) == 0 {
		return nil
	}
	slices.SortFunc(contributors, func(a, b aggregateContributor) int {
		if a.Prefix.Bits() != b.Prefix.Bits() {
			if a.Prefix.Bits() < b.Prefix.Bits() {
				return -1
			}
			return 1
		}
		return a.Prefix.Addr().Compare(b.Prefix.Addr())
	})
	return contributors
}

// aggregateLocalAddresses lists this speaker's own addresses, the sessions'
// local ends first. aggregateNextHop takes the first usable one, so the
// sessions' addresses are sorted: peerMeta answers in no stable order, and an
// aggregate whose NEXT_HOP follows it is sent again for no change.
func (r *RIBManager) aggregateLocalAddresses() []netip.Addr {
	var out []netip.Addr
	seen := make(map[netip.Addr]struct{})
	add := func(addr netip.Addr) {
		if !addr.IsValid() {
			return
		}
		addr = addr.Unmap()
		if _, dup := seen[addr]; dup {
			return
		}
		seen[addr] = struct{}{}
		out = append(out, addr)
	}

	var sessionAddrs []netip.Addr
	r.peerMu.RLock()
	for _, meta := range r.peerMeta {
		if meta != nil && meta.LocalAddress.IsValid() {
			sessionAddrs = append(sessionAddrs, meta.LocalAddress)
		}
	}
	r.peerMu.RUnlock()
	slices.SortFunc(sessionAddrs, netip.Addr.Compare)
	for _, addr := range sessionAddrs {
		add(addr)
	}

	if r.localAddrsFn != nil {
		for _, addr := range r.localAddrsFn() {
			add(addr)
		}
		return out
	}
	sysAddrs, err := systemLocalInterfaceAddrs()
	if err != nil {
		logger().Warn("bgp-rib: reading local interface addresses for aggregate next-hop failed",
			"code", codeDoctorBGPAggregateSuppressed,
			"error", err)
		return out
	}
	for _, addr := range sysAddrs {
		add(addr)
	}
	return out
}

func systemLocalInterfaceAddrs() ([]netip.Addr, error) {
	ifAddrs, err := network.InterfaceAddrs()
	if err != nil {
		return nil, err
	}
	out := make([]netip.Addr, 0, len(ifAddrs))
	for _, raw := range ifAddrs {
		ipNet, ok := raw.(*net.IPNet)
		if !ok {
			continue
		}
		if ipNet == nil {
			continue
		}
		if addr, ok := netip.AddrFromSlice(ipNet.IP); ok {
			out = append(out, addr.Unmap())
		}
	}
	return out, nil
}

// publishAggregateRoute installs the aggregate locally as a discard route and
// sends it to the peers that may hold it. The Loc-RIB path and the best-change
// event keep the aggregate's NEXT_HOP beside the discard: it is what peers are
// told, and the FIB ignores it on a route type that discards.
//
// RFC 9774 Section 6.3: "BGP implementations performing aggregation discard packets that match the aggregate route but do not match any of the more specific routes."
func (r *RIBManager) publishAggregateRoute(agg *synthesizedAggregate, action routeaction.Action) {
	r.insertLocRIBInstance(agg.Family, agg.Prefix, aggregateDiscardPath(agg.NextHop, agg.MED), nil)
	entry := aggregateBestChange(agg, action)
	r.publishBestChanges([]bestChangeEntry{entry}, agg.Family)
	r.settleAggregatePeers(agg.Prefix, agg, true)
	// After the announcements, so a peer that is sent the aggregate goes from the
	// learned route to it with no withdrawal between.
	r.selectedDispatch.setAggregateStanding(advertiseKey{family: agg.Family, prefix: agg.Prefix}, true)
}

// bgpLocRIBInstanceAggregate is the Loc-RIB Instance an aggregate is installed
// under, beside the learned route for the same prefix (bgpLocRIBInstance).
const bgpLocRIBInstanceAggregate = ribevents.LocRIBInstanceAggregate

// aggregateDiscardPath is the Loc-RIB path of an aggregate, the one construction
// for the install and for the question whether a contributor survives it.
func aggregateDiscardPath(nextHop netip.Addr, med uint32) locrib.Path {
	return locrib.Path{
		Source:         bgpProtocolID,
		Instance:       bgpLocRIBInstanceAggregate,
		NextHop:        nextHop,
		IsBGP:          true,
		Metric:         med,
		RouteType:      routetype.Blackhole,
		LocalAggregate: true,
	}
}

// contributorsBesideDiscard keeps the contributors whose next hop still resolves
// with the aggregate's discard in the routing table. One that resolves only
// through a less specific route, such as the default, would lose its next hop to
// the discard, leave the selection and take the aggregate with it, and then come
// back: the two would replace each other for ever. A next hop that resolves
// through another such contributor is lost the same way, and the question
// follows the whole chain, so both are left out.
//
// Two contributors of one aggregate carry one MED, so each is asked with its own
// and the path offered is the path that would be installed.
//
// RFC 4271 Section 9.1.2: "If the NEXT_HOP attribute of a BGP route depicts
// an address that is not resolvable, or if it would become unresolvable if
// the route was installed in the routing table, the BGP route MUST be
// excluded from the Phase 2 decision function."
//
// Caller MUST NOT hold a bestPrev shard lock or peerMu.
func (r *RIBManager) contributorsBesideDiscard(rule aggregateRule, contributors []aggregateContributor) []aggregateContributor {
	loc, remote := r.locRIB.Load(), r.forkRIB
	if loc == nil && remote == nil {
		return contributors // No routing table, so no discard to install.
	}
	type offer struct {
		nextHop netip.Addr
		med     uint32
	}
	answers := make(map[offer]bool)
	kept := contributors[:0]
	for i := range contributors {
		ask := offer{nextHop: contributors[i].NextHop, med: contributors[i].MED}
		survives, asked := answers[ask]
		if !asked {
			path := aggregateDiscardPath(ask.nextHop, ask.med)
			switch {
			case !ask.nextHop.IsValid():
				survives = true // The route names no address to resolve.
			case remote != nil:
				survives = remote.prospectiveDistance(rule.Family, rule.Prefix, path).Resolved
			default:
				survives = igpcost.ResolveProspective(loc, ask.nextHop, rule.Family, rule.Prefix, path).Resolved
			}
			answers[ask] = survives
		}
		if survives {
			kept = append(kept, contributors[i])
		}
	}
	return kept
}

// removeLeftAggregates removes the discard routes that an earlier bgp-rib of this
// process left in loc when it stopped. The routes it learned stay there as well,
// so the discard is right to stay while no bgp-rib runs: without it, traffic that
// no more specific route covers would follow a less specific one. This manager
// forms its own aggregates again from the routes it learns.
//
// A stale discard is one of the last run of ze, which a planned restart put back
// before any plugin ran. It stays until BGP has selected its routes again
// (retainedroutes, ribevents.LocRIBReleaseTargets).
//
// RFC 4724 Section 4.1: "When the Restarting Speaker restarts, it MUST retain, if possible, the forwarding state for the BGP routes in the Loc-RIB and MUST mark them as stale."
//
// Caller MUST NOT hold aggregateMu or peerMu.
func (r *RIBManager) removeLeftAggregates(loc *locrib.RIB) {
	for _, fam := range loc.Families() {
		var left []netip.Prefix
		loc.Iterate(fam, func(prefix netip.Prefix, group locrib.PathGroup) bool {
			for i := range group.Paths {
				path := &group.Paths[i]
				if path.Source == bgpProtocolID && path.Instance == bgpLocRIBInstanceAggregate && !path.Stale {
					left = append(left, prefix)
					break
				}
			}
			return true
		})
		for _, prefix := range left {
			if _, active := r.ActiveAggregate(prefix); !active {
				loc.Remove(fam, prefix, bgpProtocolID, bgpLocRIBInstanceAggregate)
			}
		}
	}
}

// aggregateBestChange is the best-change entry of an active aggregate, the one
// construction for the live publication and for a replay, so a consumer that
// asks for a replay cannot be handed a forwarding route.
//
// RFC 9774 Section 6.3: "BGP implementations performing aggregation discard packets that match the aggregate route but do not match any of the more specific routes."
func aggregateBestChange(agg *synthesizedAggregate, action routeaction.Action) bestChangeEntry {
	entry := bestChangeEntry{
		Action:       action,
		Prefix:       agg.Prefix,
		NextHop:      agg.NextHop,
		Priority:     200,
		Metric:       agg.MED,
		ProtocolType: routeaction.ProtocolIBGP,
		RouteType:    routetype.Blackhole,
	}
	setEntryPath(&entry, agg.ASPath, agg.Attributes)
	return entry
}

// withdrawAggregateRoute takes the aggregate back from every peer that holds it,
// and then removes the discard route. While a peer still sends traffic for the
// aggregate, the discard keeps that traffic off a less specific route, which can
// lead back to the peer (RFC 9774 Section 6.3).
//
// A peer that does not answer cannot keep the discard: once
// aggregateWithdrawBudget is spent it goes before the next peer is told.
//
// Caller MUST hold aggregatePublishMu, and MUST have deleted agg from
// activeAggregates first. An aggregate that forms again meanwhile waits for the
// mutex, so its discard and its announcements follow everything done here.
func (r *RIBManager) withdrawAggregateRoute(agg *synthesizedAggregate) {
	if agg == nil {
		return
	}
	removed := false
	removeDiscard := func() {
		if removed {
			return
		}
		removed = true
		r.removeLocRIBInstance(agg.Family, agg.Prefix, bgpLocRIBInstanceAggregate)
		entry := bestChangeEntry{
			Action:       ribevents.BestChangeWithdraw,
			Prefix:       agg.Prefix,
			NextHop:      agg.NextHop,
			ProtocolType: routeaction.ProtocolIBGP,
		}
		r.publishBestChanges([]bestChangeEntry{entry}, agg.Family)
		// The learned route of the prefix forwards again, so peers may have it.
		r.selectedDispatch.setAggregateStanding(advertiseKey{family: agg.Family, prefix: agg.Prefix}, false)
	}
	defer removeDiscard()

	clk := r.deferClock()
	deadline := clk.Now().Add(aggregateWithdrawBudget)
	_, holders := r.aggregateSends(agg.Prefix, nil, true)
	for _, target := range holders {
		if !clk.Now().Before(deadline) {
			removeDiscard()
		}
		r.withdrawAggregateFromPeer(context.Background(), agg.Prefix, target)
	}
}
