// Design: docs/architecture/api/commands.md — text UPDATE parsing handlers
// Overview: doc.go — bgp-cmd-update plugin registration
// Detail: update_text_nlri.go — NLRI section parsing
// Detail: update_text_evpn.go — EVPN NLRI parsing
// Detail: update_text_flowspec.go — FlowSpec NLRI parsing
// Detail: update_text_vpls.go — VPLS NLRI parsing
// RFC: standards/rfc/short/rfc1997.md -- COMMUNITIES attribute and well-known values (parseCommunityText)
// RFC: standards/rfc/short/rfc3765.md -- NOPEER well-known community (parseCommunityText)
// RFC: standards/rfc/short/rfc2545.md -- an explicit IPv6 next hop must be global (parseNhopFlat)
// RFC: standards/rfc/short/rfc4271.md -- ATOMIC_AGGREGATE and AGGREGATOR (parseAggregatorText)
// RFC: standards/rfc/short/rfc4456.md -- ORIGINATOR_ID and CLUSTER_LIST (parseClusterIDText)
// RFC: standards/rfc/short/rfc6793.md -- the AGGREGATOR ASN is written four-octet (parseAggregatorText)
// RFC: standards/rfc/short/rfc7607.md -- AS 0 is refused in the AGGREGATOR (parseAggregatorText)
// RFC: standards/rfc/short/rfc7311.md -- the AIGP metric (parseCommonAttributeText)
// RFC: standards/rfc/short/rfc9252.md -- the SRv6 Service TLV of BGP Prefix-SID (parseCommonAttributeText)
// RFC: standards/rfc/short/rfc9774.md -- AS_SET refusal for non-bridge callers (parseCommonAttributeText)
//
// update_text.go provides the update text parser for the "update text" command format.
//
// Grammar (flat — no set/add/del on attributes):
//
//	<update-text>  := <attribute>* <nlri-section>+
//	<attribute>    := <attr-name> <value> | atomic-aggregate
//	<attr-name>    := origin | med | local-preference | as-path | community |
//	                  large-community | extended-community | aggregator |
//	                  originator-id | cluster-list | aigp | bgp-prefix-sid |
//	                  bgp-prefix-sid-srv6 | nhop | path-information | rd | label
//	<nlri-section> := nlri [<modifier>]* <nlri-op>+ | nlri eor
//	                | mp <family> [<modifier>]* <nlri-op>+ | mp <family> eor
//	<modifier>     := path-information <id> | rd <value> | label <value>
//	<nlri-op>      := add <prefix>+ [watchdog set <name>] | del <prefix>+
//
// The section keyword names the UPDATE section, as in the filter text protocol:
// nlri is IPv4 unicast in the NLRI and Withdrawn Routes fields (RFC 4271
// Section 4.3) and takes no family; mp is MP_REACH_NLRI and MP_UNREACH_NLRI
// (RFC 4760). A family typed after nlri is refused as any word before add or
// del is.
//
// atomic-aggregate is the one attribute that takes no value: RFC 4271 Section
// 4.3 f) makes it "a well-known discretionary attribute of length 0", so its
// presence in the command is the whole value.
//
// Attributes are flat declarations (keyword + value). No set/add/del on attributes.
// add/del are NLRI-only keywords (announce vs withdraw).
// Attributes must precede all nlri and mp sections (no interleaving).
//
// Note: rd and label are ignored for families that don't support them.
package update

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/route"
	"github.com/ze-software/ze/internal/component/bgp/textparse"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginprocess "github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/family"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/parse"
	"github.com/ze-software/ze/internal/core/selector"

	"github.com/ze-software/ze/internal/component/command"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/core/bgp/asn"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

var (
	errMissingOriginValue               = errors.New("missing origin value")
	errMissingLocalPreferenceValue      = errors.New("missing local-preference value")
	errMissingMedValue                  = errors.New("missing med value")
	errMissingAsPathValue               = errors.New("missing as-path value")
	errMissingOriginASValue             = errors.New("missing origin-as value")
	errMissingCommunityValue            = errors.New("missing community value")
	errMissingLargeCommunityValue       = errors.New("missing large-community value")
	errMissingExtendedCommunityValue    = errors.New("missing extended-community value")
	errMissingAggregatorValue           = errors.New("missing aggregator value")
	errMissingOriginatorIDValue         = errors.New("missing originator-id value")
	errMissingClusterListValue          = errors.New("missing cluster-list value")
	errMissingAIGPValue                 = errors.New("missing aigp value")
	errMissingPrefixSIDValue            = errors.New("missing bgp-prefix-sid-srv6 value")
	errMissingPrefixSIDIndexValue       = errors.New("missing bgp-prefix-sid value: write bgp-prefix-sid [ <label-index> ]")
	errPrefixSIDTwice                   = errors.New("the BGP Prefix-SID attribute is given twice: bgp-prefix-sid and bgp-prefix-sid-srv6 both write attribute 40, and an UPDATE carries it once; keep one of them")
	errEmptyClusterList                 = errors.New("cluster-list requires at least one cluster id")
	errRestoreConfiguredAfterNLRI       = errors.New("restore-configured must precede the nlri and mp sections: it says how the whole command withdraws, so write `update text restore-configured nlri del <prefix>` or `update text restore-configured mp <family> del <prefix>`")
	errSetDelKeywordsRemovedUseNext     = errors.New("set/del keywords removed; use: next-hop <address|self>")
	errSetDelKeywordsRemovedUseRd       = errors.New("set/del keywords removed; use: rd <value>")
	errSetDelKeywordsRemovedUseLabel    = errors.New("set/del keywords removed; use: label <value> or label [ <value>... ]")
	errSetDelKeywordsRemovedUsePathInfo = errors.New("set/del keywords removed; use: path-information <id>")
	errLabelRequiresValue               = errors.New("label requires a value (0-1048575) or a list [ <value>... ]")
	errPathInfoRequiresValue            = errors.New("path-information requires a value (0-4294967295)")
	errUsageSendUpdateEncoding          = errors.New("usage: send bgp <selector> update <text|hex|b64|cursor>")
)

// labelMax is the largest MPLS label. RFC 3032 Section 2.1 gives the Label field
// 20 bits, so a wider value is refused rather than truncated onto the wire.
const labelMax = 0xFFFFF

// YANG schema paths for attribute validation.
const (
	yangPathOrigin    = "bgp/peer/update/attribute/origin"
	yangPathMED       = "bgp/peer/update/attribute/med"
	yangPathLocalPref = "bgp/peer/update/attribute/local-preference"
)

// UpdateText command keywords.
const (
	kwAttr     = "attr"
	kwNLRI     = textparse.KWNLRISection // NLRI and Withdrawn Routes fields (RFC 4271 Section 4.3)
	kwMP       = textparse.KWMPSection   // MP_REACH_NLRI and MP_UNREACH_NLRI (RFC 4760)
	kwWatchdog = "watchdog"
	// kwRestoreConfigured makes the command's withdrawals give back a route
	// the peer's static config holds (bgptypes.NLRIBatch.RestoreConfigured).
	kwRestoreConfigured = "restore-configured"
	kwNhop              = "nhop"             // Top-level next-hop keyword.
	kwPathInfo          = "path-information" // ADD-PATH path-id keyword.
)

// UpdateText action keywords (NLRI-only: add=MP_REACH, del=MP_UNREACH). The
// YANG nlri operation words are textparse's, which declares them once.
const (
	kwAdd = textparse.KWAdd
	kwDel = textparse.KWDel
	kwSet = "set"           // Rejected with migration hint — kept for detection only.
	kwEOR = textparse.KWEOR // End-of-RIB marker (RFC 4724).
)

// Attribute keywords for per-attribute syntax.
const (
	kwOrigin            = "origin"
	kwMED               = "med"
	kwLocalPref         = "local-preference"
	kwASPath            = "as-path"
	kwOriginAS          = "origin-as"
	kwCommunity         = "community"
	kwLargeCommunity    = "large-community"
	kwExtendedCommunity = "extended-community"
)

// Structure keywords for NLRI modifiers.
const (
	kwRD    = "rd"    // Route Distinguisher for VPN families.
	kwLabel = "label" // MPLS label for VPN/labeled families.
)

// isAttributeKeyword returns true if token is a per-attribute keyword.
//
// atomic-aggregate is one of them even though ParseUpdateText handles it in its
// own case: the NLRI sub-parsers ask isBoundaryKeyword where a section ends, and
// a value-less attribute ends one exactly as a valued attribute does.
func isAttributeKeyword(token string) bool {
	return slices.Contains(attributeKeywords, token)
}

// attributeKeywords are the per-attribute keywords. Each one that writes a path
// attribute must be paired with that attribute's type code in textparse's
// attributeKeywordCodes, which TestAttributeKeywordsPaired walks this list to
// prove.
var attributeKeywords = []string{
	kwOrigin, kwMED, kwLocalPref, kwASPath, kwOriginAS,
	kwCommunity, kwLargeCommunity, kwExtendedCommunity,
	textparse.KWAtomicAggregate, textparse.KWAggregator,
	textparse.KWOriginatorID, textparse.KWClusterList, textparse.KWAIGP,
	textparse.KWPrefixSID, textparse.KWPrefixSIDSRv6, textparse.KWAttribute,
}

// isBoundaryKeyword returns true if token starts a new top-level section.
// Used by NLRI sub-parsers (EVPN, FlowSpec, VPLS) to detect section boundaries.
// Tokens are already alias-resolved (nhop→next-hop, path-id→path-information).
func isBoundaryKeyword(token string) bool {
	switch token {
	case kwAttr, kwNLRI, kwMP, kwWatchdog, kwRestoreConfigured, textparse.KWNextHop, kwPathInfo, kwRD, kwLabel:
		return true
	}
	return isAttributeKeyword(token)
}

// parsedAttrs collects attribute declarations during flat parsing.
// Includes next-hop which is NOT part of path attributes.
// Path-id moved to per-NLRI-section modifier (in nlriAccum).
type parsedAttrs struct {
	NextHop       netip.Addr
	NextHopPolicy bgptypes.NextHopPolicy

	// Path attributes (wire-first: build directly to wire format).
	Origin              *uint8
	LocalPreference     *uint32
	MED                 *uint32
	ASPath              []uint32
	ASPathAttr          *attribute.ASPath
	AllowASSet          bool
	OriginAS            uint32
	Communities         []uint32
	LargeCommunities    []bgptypes.LargeCommunity
	ExtendedCommunities []attribute.ExtendedCommunity
	// IPv6ExtendedCommunities is IPV6_EXTENDED_COMMUNITIES (attribute 25, RFC
	// 5701), which the `extended-community` keyword fills beside
	// ExtendedCommunities when a redirect-to-IP action names an IPv6 target.
	IPv6ExtendedCommunities []attribute.IPv6ExtendedCommunity
	AtomicAggregate         bool
	Aggregator              *attribute.Aggregator
	OriginatorID            netip.Addr
	ClusterList             []uint32
	AIGP                    *uint64
	PrefixSID               []byte // BGP Prefix-SID TLVs (attribute 40), already encoded
	// Raw are the generic attributes, `attribute [ 0x<code> 0x<flags>
	// 0x<value> ]`, in the order written. withRawAttrs merges them into the
	// block snapshot builds, refusing a code given twice.
	Raw []registry.PluginRouteAttr

	// VPN/labeled NLRI modifiers.
	RD     nlri.RouteDistinguisher // Route Distinguisher for VPN families.
	Labels []uint32                // MPLS labels for VPN/labeled families.
	PathID uint32                  // ADD-PATH path identifier (RFC 7911 Section 3).
	// HasPathID records that the operator wrote `path-information`. RFC 7911
	// Section 3 reserves no Path Identifier value, so `path-information 0`
	// names identifier zero and PathID alone cannot say one was written.
	HasPathID bool
}

// nlriAccum holds VPN/labeled NLRI accumulator values for snapshot.
type nlriAccum struct {
	PathID uint32
	// HasPathID records that a `path-information` keyword set PathID, whether
	// at the top level or inside the nlri section. RFC 7911 Section 3 gives the
	// Path Identifier no absent value, so zero is an identifier.
	HasPathID bool
	RD        nlri.RouteDistinguisher
	Labels    []uint32
}

// nlriParseResult holds the return values from NLRI section parsing.
type nlriParseResult struct {
	Family   family.Family
	Announce []nlri.NLRI
	Withdraw []nlri.NLRI
	Watchdog string
	Consumed int
	// Attrs are the path attributes the section itself wrote, built by the
	// family's config-route parser (registry.SectionRouteParserFor): an SR
	// Policy's Tunnel Encapsulation attribute. They join the attributes written
	// before the section, for this section's routes only.
	Attrs []registry.PluginRouteAttr
}

// errSectionAttrTwice refuses a section attribute whose type code the
// attributes written before the section already carry. RFC 4271 Section 6.3:
// "If any attribute appears more than once in the UPDATE message, then the
// Error Subcode MUST be set to Malformed Attribute List."
var errSectionAttrTwice = errors.New("attribute given twice")

// withSectionAttrs answers the attribute block of a section's routes: the
// attributes written before the section, plus the ones the section wrote,
// all in ascending type-code order.
//
// RFC 4271 Section 5: "The sender of an UPDATE message SHOULD order path
// attributes within the UPDATE message in ascending order of attribute type."
// The reactor writes its own attributes into this block by that order, so the
// merge keeps it. A nil wire is an empty block.
func withSectionAttrs(wire *attribute.AttributesWire, extra []registry.PluginRouteAttr) (*attribute.AttributesWire, error) {
	var base []byte
	if wire != nil {
		base = wire.Packed()
	}
	sorted := slices.Clone(extra)
	slices.SortFunc(sorted, func(a, b registry.PluginRouteAttr) int { return int(a.Code) - int(b.Code) })

	size := len(base)
	for i := range sorted {
		if len(sorted[i].Value) > 0xFFFF {
			return nil, fmt.Errorf("attribute %d is %d octets, above the 65535 an attribute length holds", sorted[i].Code, len(sorted[i].Value))
		}
		if _, _, _, found := attribute.AttrFind(base, attribute.AttributeCode(sorted[i].Code)); found {
			return nil, fmt.Errorf("%w: type %d is written before the section and by it", errSectionAttrTwice, sorted[i].Code)
		}
		size += 4 + len(sorted[i].Value)
	}

	merged := make([]byte, size) // command path: the block the section's routes own
	off := 0
	next := 0
	it := attribute.NewAttrIterator(base)
	for code, flags, value, ok := it.Next(); ok; code, flags, value, ok = it.Next() {
		for next < len(sorted) && attribute.AttributeCode(sorted[next].Code) < code {
			off += writeSectionAttr(merged, off, sorted[next])
			next++
		}
		off += attribute.WriteHeaderTo(merged, off, flags, code, uint16(len(value))) //nolint:gosec // G115: the value came out of a length field of at most 16 bits
		off += copy(merged[off:], value)
	}
	for ; next < len(sorted); next++ {
		off += writeSectionAttr(merged, off, sorted[next])
	}
	return attribute.NewAttributesWire(merged[:off], context.APIContextID), nil
}

// writeSectionAttr writes one section attribute at off and answers its size.
// The caller checked that the value fits a 16-bit length.
func writeSectionAttr(buf []byte, off int, attr registry.PluginRouteAttr) int {
	n := attribute.WriteHeaderTo(buf, off, attribute.AttributeFlags(attr.Flags), attribute.AttributeCode(attr.Code), uint16(len(attr.Value))) //nolint:gosec // G115: withSectionAttrs refused a value above 65535 octets
	return n + copy(buf[off+n:], attr.Value)
}

// snapshot returns a wire-format snapshot of the current attribute state.
// Builds attributes using Builder for wire-first encoding.
// Also returns the current NLRI accumulators (pathID, RD, labels).
func (a *parsedAttrs) snapshot() (*attribute.AttributesWire, bgptypes.RouteNextHop, nlriAccum) {
	// Build wire-format attributes.
	// Note: ORIGIN and AS_PATH are not forced here; reactor adds mandatory
	// attributes if missing (with correct iBGP/eBGP AS_PATH handling).
	b := attribute.NewBuilder()

	if a.Origin != nil {
		b.SetOrigin(*a.Origin)
	}
	if a.ASPathAttr != nil && len(a.ASPathAttr.Segments) > 0 {
		b.SetASPathAttr(a.ASPathAttr)
	} else if len(a.ASPath) > 0 {
		b.SetASPath(a.ASPath)
	}
	if a.LocalPreference != nil {
		b.SetLocalPref(*a.LocalPreference)
	}
	if a.MED != nil {
		b.SetMED(*a.MED)
	}
	for _, c := range a.Communities {
		b.AddCommunityValue(c)
	}
	for _, lc := range a.LargeCommunities {
		b.AddLargeCommunity(lc.GlobalAdmin, lc.LocalData1, lc.LocalData2)
	}
	for _, ec := range a.ExtendedCommunities {
		b.AddExtendedCommunity(ec)
	}
	for _, ec := range a.IPv6ExtendedCommunities {
		b.AddIPv6ExtendedCommunity(ec)
	}
	if a.AtomicAggregate {
		b.SetAtomicAggregate()
	}
	if a.Aggregator != nil {
		b.SetAggregator(a.Aggregator.ASN, a.Aggregator.Address)
	}
	if a.OriginatorID.IsValid() {
		b.SetOriginatorID(a.OriginatorID)
	}
	if len(a.ClusterList) > 0 {
		b.SetClusterList(a.ClusterList)
	}
	if a.AIGP != nil {
		b.SetAIGP(*a.AIGP)
	}
	if len(a.PrefixSID) > 0 {
		b.SetPrefixSID(a.PrefixSID)
	}

	// Build wire bytes and wrap
	wireBytes := b.Build()
	var wire *attribute.AttributesWire
	if len(wireBytes) > 0 {
		wire = attribute.NewAttributesWire(wireBytes, context.APIContextID)
	}

	// The address and typed policy stay together until the destination resolves it.
	nh := bgptypes.RouteNextHop{Policy: a.NextHopPolicy, Addr: a.NextHop}

	// Deep copy labels slice
	var labels []uint32
	if a.Labels != nil {
		labels = make([]uint32, len(a.Labels))
		copy(labels, a.Labels)
	}
	return wire, nh, nlriAccum{PathID: a.PathID, HasPathID: a.HasPathID, RD: a.RD, Labels: labels}
}

// The commands whose arguments parseCommonAttributeText reads, as the operator
// types them: a refusal names its value under them and retypes them as its fix.
const (
	updateTextCommand   = "update text"
	updateCursorCommand = "update cursor"
)

// asPathArgsContainSet reports whether the as-path value starting at args[0]
// carries a parenthesized AS_SET delimiter ('(' or ')'). Bracketed lists stop
// at their closing ']', so a later parenthesized attribute (such as
// bgp-prefix-sid-srv6) is never inspected.
func asPathArgsContainSet(args []string) bool {
	if len(args) == 0 {
		return false
	}
	if strings.ContainsAny(args[0], "()") {
		return true
	}
	tokens, _ := parseBracketedListText(args)
	for _, tok := range tokens {
		if strings.ContainsAny(tok, "()") {
			return true
		}
	}
	return false
}

// errASSetNotAllowed refuses parenthesized AS_SET segments on callers without
// the daemon-minted ExaBGP bridge grant.
//
// RFC 9774 Section 3: "Unless explicitly configured by a network operator to do
// otherwise (e.g., during a transition phase), BGP speakers: MUST NOT advertise
// BGP UPDATE messages containing AS_SETs or AS_CONFED_SETs."
func errASSetNotAllowed() error {
	return opererr.New(
		"AS_SET segments in as-path are prohibited by RFC 9774 Section 3",
		"RFC 9774 Section 3 forbids originating AS_SET or AS_CONFED_SET segments; only ExaBGP compatibility scripts running via ze exabgp plugin may originate them.",
		"remove the parenthesized AS_SET segment from as-path (write a flat AS_SEQUENCE such as as-path [ 65001 65002 ]), or run the ExaBGP script through a ze exabgp plugin endpoint",
	)
}

// parseCommonAttributeText parses a common BGP attribute by keyword into parsedAttrs.
// Returns the number of args consumed (0 if keyword not handled), or error.
// invoked is the command args were typed after (updateTextCommand,
// updateCursorCommand), which a value refusal names. Refuses parenthesized
// AS_SET segments (RFC 9774 Section 3); authorized ExaBGP bridge callers enter
// through parseCommonAttributeTextWithASSet.
func parseCommonAttributeText(invoked, key string, args []string, idx int, attrs *parsedAttrs) (int, error) {
	return parseCommonAttributeTextWithASSet(invoked, key, args, idx, attrs, false)
}

// parseCommonAttributeTextWithASSet is parseCommonAttributeText with an
// explicit allowASSet flag set only when the daemon verified the calling
// process is a `ze exabgp plugin` endpoint.
func parseCommonAttributeTextWithASSet(invoked, key string, args []string, idx int, attrs *parsedAttrs, allowASSet bool) (int, error) {
	switch key {
	case kwOrigin:
		if idx+1 >= len(args) {
			return 0, errMissingOriginValue
		}
		// YANG validation for origin enum (single source of truth)
		if plugin.YANGValidator() != nil {
			if err := plugin.YANGValidator().Validate(yangPathOrigin, args[idx+1]); err != nil {
				return 0, originRefusal(invoked, args, idx+1, err)
			}
		}
		origin, err := parseOriginText(args[idx+1])
		if err != nil {
			return 0, err
		}
		attrs.Origin = &origin
		return 1, nil

	case "local-preference":
		if idx+1 >= len(args) {
			return 0, errMissingLocalPreferenceValue
		}
		lp, err := strconv.ParseUint(args[idx+1], 10, 32)
		if err != nil {
			return 0, fmt.Errorf("invalid local-preference: %w", err)
		}
		lpVal := uint32(lp)
		// YANG validation for local-preference uint32 (single source of truth)
		if plugin.YANGValidator() != nil {
			if err := plugin.YANGValidator().Validate(yangPathLocalPref, lpVal); err != nil {
				return 0, fmt.Errorf("invalid local-preference: %w", err)
			}
		}
		attrs.LocalPreference = &lpVal
		return 1, nil

	case "med":
		if idx+1 >= len(args) {
			return 0, errMissingMedValue
		}
		med, err := strconv.ParseUint(args[idx+1], 10, 32)
		if err != nil {
			return 0, fmt.Errorf("invalid med: %w", err)
		}
		medVal := uint32(med)
		// YANG validation for MED uint32 (single source of truth)
		if plugin.YANGValidator() != nil {
			if err := plugin.YANGValidator().Validate(yangPathMED, medVal); err != nil {
				return 0, fmt.Errorf("invalid med: %w", err)
			}
		}
		attrs.MED = &medVal
		return 1, nil

	case kwASPath:
		if idx+1 >= len(args) {
			return 0, errMissingAsPathValue
		}
		if asPathArgsContainSet(args[idx+1:]) {
			// RFC 9774 Section 3
			if !allowASSet {
				return 0, errASSetNotAllowed()
			}
			parsed, consumed, err := attribute.ParseASPathArgsWithSets(args[idx+1:])
			if err != nil {
				return 0, err
			}
			attrs.ASPath = nil
			attrs.ASPathAttr = parsed
			attrs.AllowASSet = attribute.ContainsASSet(parsed)
			return consumed, nil
		}
		tokens, consumed := parseBracketedListText(args[idx+1:])
		asPath := make([]uint32, 0, len(tokens))
		for _, tok := range tokens {
			// asn.Parse reads asplain, asdot and asdot+, so a path copied from
			// a router that displays a dotted notation is accepted as typed.
			number, err := asn.Parse(tok)
			if err != nil {
				return 0, fmt.Errorf("invalid ASN in as-path: %s", tok)
			}
			asPath = append(asPath, number)
		}
		attrs.ASPath = asPath
		attrs.ASPathAttr = nil
		attrs.AllowASSet = false
		return consumed, nil

	case kwOriginAS:
		// origin-as <asn>: originate as a virtual router with this AS. Unlike the
		// verbatim as-path, the reactor applies the normal export rule ([asn] to
		// iBGP, [localAS, asn] to eBGP). Carried as a batch directive, not a wire
		// attribute, so the reactor synthesizes the AS_PATH per peer.
		if idx+1 >= len(args) {
			return 0, errMissingOriginASValue
		}
		number, err := asn.Parse(args[idx+1])
		if err != nil || number == 0 {
			return 0, fmt.Errorf("invalid origin-as %q: expected 1..4294967295", args[idx+1])
		}
		attrs.OriginAS = number
		return 1, nil

	case kwCommunity:
		if idx+1 >= len(args) {
			return 0, errMissingCommunityValue
		}
		tokens, consumed := parseBracketedListText(args[idx+1:])
		communities := make([]uint32, 0, len(tokens))
		for _, tok := range tokens {
			c, err := parseCommunityText(tok)
			if err != nil {
				return 0, err
			}
			communities = append(communities, c)
		}
		attrs.Communities = communities
		return consumed, nil

	case kwLargeCommunity:
		if idx+1 >= len(args) {
			return 0, errMissingLargeCommunityValue
		}
		tokens, consumed := parseBracketedListText(args[idx+1:])
		lcs := make([]bgptypes.LargeCommunity, 0, len(tokens))
		for _, tok := range tokens {
			lc, err := attribute.ParseLargeCommunity(tok)
			if err != nil {
				return 0, err
			}
			lcs = append(lcs, lc)
		}
		attrs.LargeCommunities = lcs
		return consumed, nil

	case kwExtendedCommunity:
		if idx+1 >= len(args) {
			return 0, errMissingExtendedCommunityValue
		}
		// Use route.ParseExtendedCommunities which handles both function syntax
		// (traffic-rate, discard, redirect, traffic-marking) and list syntax.
		ecs, ecs6, consumed, err := route.ParseExtendedCommunityAttributes(args[idx+1:])
		if err != nil {
			return 0, err
		}
		attrs.ExtendedCommunities = ecs
		attrs.IPv6ExtendedCommunities = ecs6
		return consumed, nil

	case textparse.KWAggregator:
		if idx+1 >= len(args) {
			return 0, errMissingAggregatorValue
		}
		asn, addr, err := parseAggregatorText(args[idx+1])
		if err != nil {
			return 0, err
		}
		attrs.Aggregator = &attribute.Aggregator{ASN: asn, Address: addr}
		return 1, nil

	case textparse.KWOriginatorID:
		if idx+1 >= len(args) {
			return 0, errMissingOriginatorIDValue
		}
		addr, err := parseRouterIDText(args[idx+1])
		if err != nil {
			return 0, fmt.Errorf("invalid originator-id: %w", err)
		}
		attrs.OriginatorID = addr
		return 1, nil

	case textparse.KWClusterList:
		if idx+1 >= len(args) {
			return 0, errMissingClusterListValue
		}
		tokens, consumed := parseBracketedListText(args[idx+1:])
		// RFC 4456 Section 8: CLUSTER_LIST "is a sequence of CLUSTER_ID values
		// representing the reflection path that the route has passed". An empty
		// sequence names no reflector, so it is refused rather than encoded as a
		// zero-length attribute the operator did not ask for.
		if len(tokens) == 0 {
			return 0, errEmptyClusterList
		}
		ids := make([]uint32, 0, len(tokens))
		for _, tok := range tokens {
			id, err := parseClusterIDText(tok)
			if err != nil {
				return 0, err
			}
			ids = append(ids, id)
		}
		attrs.ClusterList = ids
		return consumed, nil

	case textparse.KWAIGP:
		if idx+1 >= len(args) {
			return 0, errMissingAIGPValue
		}
		// RFC 7311 Section 3: the AIGP TLV carries "Length: 11" with an 8-octet
		// "Value: Accumulated IGP Metric", so the metric is an unsigned 64-bit
		// integer and any wider or non-numeric token is refused here.
		metric, err := strconv.ParseUint(args[idx+1], 10, 64)
		if err != nil {
			return 0, fmt.Errorf("invalid aigp %q: expected 0..18446744073709551615", args[idx+1])
		}
		attrs.AIGP = &metric
		return 1, nil

	case textparse.KWPrefixSID:
		// RFC 4271 Section 6.3: "If any attribute appears more than once in
		// the UPDATE message, then the Error Subcode MUST be set to Malformed
		// Attribute List." A second Prefix-SID keyword is refused rather than
		// silently replacing the first.
		if attrs.PrefixSID != nil {
			return 0, errPrefixSIDTwice
		}
		if idx+1 >= len(args) {
			return 0, errMissingPrefixSIDIndexValue
		}
		// RFC 8669 Section 3.1 Label-Index TLV and Section 3.2 Originator SRGB
		// TLV. The bracketed tokens are rejoined and handed to the SAME encoder
		// the config file reaches (attribute.EncodePrefixSID), so both
		// spellings produce one attribute.
		value, consumed, err := route.ParseBracketedValue(args[idx+1:])
		if err != nil {
			return 0, fmt.Errorf("invalid bgp-prefix-sid: %w", err)
		}
		tlvs, err := attribute.EncodePrefixSID(value)
		if err != nil {
			return 0, fmt.Errorf("invalid bgp-prefix-sid: %w", err)
		}
		attrs.PrefixSID = tlvs
		return consumed, nil

	case textparse.KWPrefixSIDSRv6:
		// RFC 4271 Section 6.3, as for bgp-prefix-sid above.
		if attrs.PrefixSID != nil {
			return 0, errPrefixSIDTwice
		}
		if idx+1 >= len(args) {
			return 0, errMissingPrefixSIDValue
		}
		// ExaBGP writes the value in parentheses:
		// `bgp-prefix-sid-srv6 ( l3-service 2001:db8:1:1:: 0x48 [64,24,16,0,0,0] )`.
		// The tokens are rejoined and handed to the SAME encoder the config file
		// reaches, so both spellings produce one attribute (prefixsid.go).
		value, consumed, err := route.ParseParenthesizedValue(args[idx+1:])
		if err != nil {
			return 0, fmt.Errorf("invalid bgp-prefix-sid-srv6: %w", err)
		}
		tlvs, err := attribute.EncodePrefixSIDSRv6(value)
		if err != nil {
			return 0, err
		}
		attrs.PrefixSID = tlvs
		return consumed, nil

	case textparse.KWAttribute:
		raw, consumed, err := parseRawAttributeText(args[idx+1:])
		if err != nil {
			return 0, err
		}
		attrs.Raw = append(attrs.Raw, raw)
		return consumed, nil
	}

	return 0, nil
}

// parseAggregatorText parses the "<asn>:<ip>" AGGREGATOR value form.
//
// RFC 4271 Section 5.1.7: "A BGP speaker that performs route aggregation MAY add
// the AGGREGATOR attribute, which SHALL contain its own AS number and IP
// address." RFC 4271 Section 4.3 g) fixes the layout: "the last AS number that
// formed the aggregate route (encoded as 2 octets), followed by the IP address of
// the BGP speaker that formed the aggregate route (encoded as 4 octets)". Ze
// writes the RFC 6793 four-octet AS form, and narrows it to AS_TRANS for a peer
// that did not negotiate four-octet AS numbers (attribute.Aggregator).
func parseAggregatorText(s string) (uint32, netip.Addr, error) {
	asnText, addrText, found := strings.Cut(s, ":")
	if !found {
		return 0, netip.Addr{}, fmt.Errorf("invalid aggregator %q: expected <asn>:<ip>", s)
	}

	number, err := asn.Parse(asnText)
	if err != nil {
		return 0, netip.Addr{}, fmt.Errorf("invalid aggregator ASN %q: expected 1..4294967295", asnText)
	}
	// RFC 7607 Section 2: "A BGP speaker MUST NOT originate or propagate a route
	// with an AS number of zero in the AS_PATH, AS4_PATH, AGGREGATOR, or
	// AS4_AGGREGATOR attributes."
	if number == 0 {
		return 0, netip.Addr{}, errors.New("invalid aggregator ASN 0: RFC 7607 forbids originating AS 0")
	}

	addr, err := parseRouterIDText(addrText)
	if err != nil {
		return 0, netip.Addr{}, fmt.Errorf("invalid aggregator address: %w", err)
	}
	return number, addr, nil
}

// parseClusterIDText parses one CLUSTER_ID as dotted-decimal "a.b.c.d".
//
// RFC 4456 Section 7: "all RRs in the same cluster can be configured with a
// 4-byte CLUSTER_ID so that an RR can discard routes from other RRs in the same
// cluster." Four octets is what the attribute carries, and the dotted form is the
// one Ze renders (attribute.ClusterList.AppendText), so it is the one it reads.
func parseClusterIDText(s string) (uint32, error) {
	addr, err := parseRouterIDText(s)
	if err != nil {
		return 0, fmt.Errorf("invalid cluster-list id: %w", err)
	}
	v4 := addr.As4()
	return binary.BigEndian.Uint32(v4[:]), nil
}

// parseRouterIDText parses a four-octet router identifier written as an IPv4
// address, and returns it in its IPv4 form.
//
// RFC 4456 Section 8: ORIGINATOR_ID "is 4 bytes long and it will be created by an
// RR in reflecting a route." The CLUSTER_ID (Section 7) and the AGGREGATOR
// address (RFC 4271 Section 4.3 g)) are the same four octets. An IPv6 address has
// nowhere to go in four octets, so it is refused here rather than truncated or
// zero-filled at the encoder.
func parseRouterIDText(s string) (netip.Addr, error) {
	addr, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Addr{}, fmt.Errorf("%q is not an address", s)
	}
	if !addr.Is4() && !addr.Is4In6() {
		return netip.Addr{}, fmt.Errorf("%q is not an IPv4 address (the field is 4 octets)", s)
	}
	return addr.Unmap(), nil
}

// originRefusal answers the schema's refusal of the origin value at index at of
// args as the operator who typed invoked reads it: the walk names the value
// under its schema path (bgp peer update attribute origin), which no operator
// typed, so the refusal is re-rooted to the command words, `update text
// origin`, and its fix is the command retyped with the correction in place of
// the value. A refusal that holds no operator error keeps the schema's text.
func originRefusal(invoked string, args []string, at int, err error) error {
	refusal, ok := errors.AsType[*configyang.ValidationError](err)
	if !ok {
		return fmt.Errorf("invalid origin: %w", err)
	}
	if !refusal.HoldsOperatorError() {
		return fmt.Errorf("invalid origin: %w", err)
	}
	path := append(strings.Fields(invoked), kwOrigin)
	var fix textbuf.Buffer
	fix.Str(invoked)
	for i, token := range args {
		fix.Byte(' ')
		if i == at {
			fix.Str(refusal.Correction())
			continue
		}
		command.WriteInvocationValue(&fix, token)
	}
	return refusal.WithPath(path).WithFix(fix.String())
}

// parseOriginText parses origin string to value. The names and their wire
// values come from the attribute package, which holds the one spelling of them.
func parseOriginText(s string) (uint8, error) {
	origin, ok := attribute.OriginFromText(strings.ToLower(s))
	if !ok {
		return 0, fmt.Errorf("invalid origin: %s (valid: %s)", s, strings.Join(attribute.OriginTextNames(), ", "))
	}
	return uint8(origin), nil
}

// parseBracketedListText parses [ v1 v2 ] or v1,v2 or [ v1, v2 ] style lists.
// Returns tokens and consumed arg count.
func parseBracketedListText(args []string) ([]string, int) {
	if len(args) == 0 {
		return nil, 0
	}

	first := args[0]

	// Case 1: "[" as separate token
	if first == "[" {
		var tokens []string
		consumed := 1
		for i := 1; i < len(args); i++ {
			if args[i] == "]" {
				return tokens, i + 1
			}
			// The close may sit on the last value, `[ 54591:123]`, which is how
			// ExaBGP's own qa corpus writes a list (4.2 api-vpls); the value
			// was read with the bracket on it and refused as malformed.
			value, closed := strings.CutSuffix(args[i], "]")
			// Split by comma if present
			for tok := range strings.SplitSeq(value, ",") {
				tok = strings.TrimSpace(tok)
				if tok != "" {
					tokens = append(tokens, tok)
				}
			}
			consumed = i + 1
			if closed {
				return tokens, consumed
			}
		}
		return tokens, consumed
	}

	// Case 2: "[value]" as single token (entire list in one arg)
	if strings.HasPrefix(first, "[") && strings.HasSuffix(first, "]") {
		inner := first[1 : len(first)-1]
		var tokens []string
		for tok := range strings.SplitSeq(inner, " ") {
			tok = strings.TrimSpace(tok)
			if tok != "" {
				tokens = append(tokens, tok)
			}
		}
		return tokens, 1
	}

	// Case 3: "[value" followed by more tokens then "value]" (brackets attached)
	if strings.HasPrefix(first, "[") {
		var tokens []string
		// First token without leading bracket
		firstVal := strings.TrimPrefix(first, "[")
		for tok := range strings.SplitSeq(firstVal, ",") {
			tok = strings.TrimSpace(tok)
			if tok != "" {
				tokens = append(tokens, tok)
			}
		}
		consumed := 1

		// Continue until we find closing bracket
		for i := 1; i < len(args); i++ {
			consumed = i + 1
			arg := args[i]
			if before, ok := strings.CutSuffix(arg, "]"); ok {
				// Last token - strip trailing bracket
				lastVal := before
				for tok := range strings.SplitSeq(lastVal, ",") {
					tok = strings.TrimSpace(tok)
					if tok != "" {
						tokens = append(tokens, tok)
					}
				}
				return tokens, consumed
			}
			// Middle tokens
			for tok := range strings.SplitSeq(arg, ",") {
				tok = strings.TrimSpace(tok)
				if tok != "" {
					tokens = append(tokens, tok)
				}
			}
		}
		return tokens, consumed
	}

	// Case 4: Single value or comma-separated list without brackets
	var tokens []string
	for tok := range strings.SplitSeq(first, ",") {
		tok = strings.TrimSpace(tok)
		if tok != "" {
			tokens = append(tokens, tok)
		}
	}
	return tokens, 1
}

// parseCommunityText parses a community token via the canonical parser:
// ASN:value, hex (0xNNNNNNNN), bare integer, or any IANA well-known name
// (no-export, no-advertise, no-export-subconfed, nopeer, blackhole, ...).
// Delegates to attribute.ParseCommunity so this "update text" replay path
// (used by watchdog/GR route replay, among others) stays in sync with the
// config-time YANG community leaf-list parser instead of duplicating a
// partial well-known-name table. Bug found by spec-as112-3: this function
// previously hardcoded only 3 of the ~15 registered well-known names, so a
// route configured with e.g. "community [ nopeer ]" (RFC 3765, ze-bgp-conf.yang:237)
// failed to re-parse when replayed through watchdog announce, silently
// dropping the route instead of announcing it with the configured community.
func parseCommunityText(s string) (uint32, error) {
	v, err := attribute.ParseCommunity(s)
	if err != nil {
		return 0, fmt.Errorf("invalid community format: %s (expected ASN:value or well-known name)", s)
	}
	return v, nil
}

// errAttrsAfterNLRI is returned when attributes appear after the first nlri section.
var errAttrsAfterNLRI = errors.New("attributes must precede all nlri sections")

// resolveAliases returns a copy of args with all keyword aliases resolved to canonical forms.
// Uses textparse.ResolveAlias so "next"→"next-hop", "pref"→"local-preference", etc.
func resolveAliases(args []string) []string {
	resolved := make([]string, len(args))
	for i, token := range args {
		resolved[i] = textparse.ResolveAlias(token)
	}
	return resolved
}

// ParseUpdateText parses the "update text" command format.
// Flat grammar: attributes are keyword-value pairs (no set/add/del).
// Attributes must all precede the NLRI sections (nlri and mp).
// All keyword aliases are resolved before parsing (next→next-hop, pref→local-preference, etc.).
// Refuses parenthesized AS_SET segments (RFC 9774 Section 3); authorized
// ExaBGP bridge calls enter through handleUpdateText.
func ParseUpdateText(args []string) (*bgptypes.UpdateTextResult, error) {
	return parseUpdateText(args, false)
}

func parseUpdateText(args []string, allowASSet bool) (*bgptypes.UpdateTextResult, error) {
	args = resolveAliases(args)

	var attrs parsedAttrs
	var groups []bgptypes.NLRIGroup
	var eorFamilies []family.Family
	var watchdog string
	restoreConfigured := false
	seenNLRI := false
	i := 0

	for i < len(args) {
		token := args[i] //nolint:gosec // G602 false positive: loop condition guards access

		switch token {
		case kwNLRI, kwMP:
			seenNLRI = true
			wire, nh, nlriAcc := attrs.snapshot()
			wire, err := withRawAttrs(wire, attrs.Raw)
			if err != nil {
				return nil, err
			}
			result, err := parseNLRISection(args[i:], nlriAcc, nh)
			if err != nil {
				return nil, err
			}
			if len(result.Attrs) > 0 {
				wire, err = withSectionAttrs(wire, result.Attrs)
				if err != nil {
					return nil, err
				}
			}
			// RFC 9252 Section 7: the SID Structure's transposition must be 0 on routes
			// where the Transposition Scheme is not applicable. The attributes precede
			// every section, so the family of these routes is known only here.
			if wire != nil && len(result.Announce) > 0 {
				if _, _, prefixSID, found := attribute.AttrFind(wire.Packed(), attribute.AttrPrefixSID); found {
					if err := attribute.CheckSRv6TranspositionForFamily(prefixSID, result.Family); err != nil {
						return nil, err
					}
				}
			}
			if result.Family == (family.Family{AFI: family.AFIL2VPN, SAFI: family.SAFIEVPN}) {
				// snapshot returns a nil wire when no attribute was given, so a
				// section without attributes carries no extended community.
				var extCommunities []byte
				if wire != nil {
					_, _, extCommunities, _ = attribute.AttrFind(wire.Packed(), attribute.AttrExtCommunity)
				}
				for _, announced := range result.Announce {
					// RFC 7911 Section 3: Bytes leads with the Path Identifier when
					// the command wrote one, so the validator is told to step over it.
					if err := message.ValidateEVPNOrigination(announced.Bytes(), extCommunities, nlriAcc.HasPathID); err != nil {
						return nil, err
					}
				}
			}

			// RFC 4724: EOR is signaled by valid family with empty announce/withdraw lists.
			if len(result.Announce) == 0 && len(result.Withdraw) == 0 && result.Family.AFI != 0 {
				eorFamilies = append(eorFamilies, result.Family)
			} else {
				// Attributes precede every section, so the sections of one line
				// usually carry the same block. An AttributesWire is immutable and
				// a named commit keeps the groups, so equal blocks are kept once.
				if len(groups) > 0 && wire != nil {
					previous := groups[len(groups)-1].Wire
					if previous != nil && bytes.Equal(previous.Packed(), wire.Packed()) {
						wire = previous
					}
				}
				groups = append(groups, bgptypes.NLRIGroup{
					Family:       result.Family,
					Announce:     result.Announce,
					Withdraw:     result.Withdraw,
					Wire:         wire,
					NextHop:      nh,
					WatchdogName: result.Watchdog,
					OriginAS:     attrs.OriginAS,

					RestoreConfigured: restoreConfigured,
					AllowASSet:        attrs.AllowASSet,
				})
				if result.Watchdog != "" {
					watchdog = result.Watchdog
				}
			}
			i += result.Consumed

		case kwRestoreConfigured:
			if seenNLRI {
				return nil, errRestoreConfiguredAfterNLRI
			}
			restoreConfigured = true
			i++

		case kwWatchdog:
			if i+1 >= len(args) {
				return nil, errors.New("missing watchdog name")
			}
			watchdog = args[i+1]
			i += 2

		case textparse.KWNextHop:
			if seenNLRI {
				return nil, errAttrsAfterNLRI
			}
			consumed, err := parseNhopFlat(args[i:], &attrs)
			if err != nil {
				return nil, err
			}
			i += consumed

		case textparse.KWAtomicAggregate:
			// RFC 4271 Section 4.3 f): "ATOMIC_AGGREGATE is a well-known
			// discretionary attribute of length 0." It takes no value, so it
			// cannot go through parseCommonAttributeText, whose contract reads a
			// zero consumed-count as "keyword not handled".
			if seenNLRI {
				return nil, errAttrsAfterNLRI
			}
			attrs.AtomicAggregate = true
			i++

		case kwPathInfo:
			if seenNLRI {
				return nil, errAttrsAfterNLRI
			}
			consumed, err := parsePathInfoFlat(args[i:], &attrs)
			if err != nil {
				return nil, err
			}
			i += consumed

		case kwRD:
			if seenNLRI {
				return nil, errAttrsAfterNLRI
			}
			consumed, err := parseRDFlat(args[i:], &attrs)
			if err != nil {
				return nil, err
			}
			i += consumed

		case kwLabel:
			if seenNLRI {
				return nil, errAttrsAfterNLRI
			}
			consumed, err := parseLabelFlat(args[i:], &attrs)
			if err != nil {
				return nil, err
			}
			i += consumed

		default: // attribute keywords and unknown tokens
			if isAttributeKeyword(token) {
				if seenNLRI {
					return nil, errAttrsAfterNLRI
				}
				// Reject old set/add/del syntax with migration hint.
				if i+1 < len(args) && (args[i+1] == kwSet || args[i+1] == kwAdd || args[i+1] == kwDel) {
					return nil, fmt.Errorf("%s keyword removed for attributes; use: %s <value>", args[i+1], token)
				}
				// Flat attribute parsing: keyword + value(s).
				extra, err := parseCommonAttributeTextWithASSet(updateTextCommand, token, args, i, &attrs, allowASSet)
				if err != nil {
					return nil, err
				}
				if extra == 0 {
					return nil, fmt.Errorf("missing value for %s", token)
				}
				i += 1 + extra
				continue
			}
			return nil, fmt.Errorf("unexpected token '%s'; valid: origin, med, local-preference (pref), as-path (path), community (s-com), large-community (l-com), extended-community (x-com), atomic-aggregate, aggregator, originator-id, cluster-list, aigp, bgp-prefix-sid, bgp-prefix-sid-srv6, attribute, next-hop (next), path-information (info), rd, label, nlri, mp, watchdog", token)
		}
	}

	return &bgptypes.UpdateTextResult{Groups: groups, WatchdogName: watchdog, EORFamilies: eorFamilies}, nil
}

// parseNhopFlat parses next-hop <address|self|default address> (flat, no set/del).
func parseNhopFlat(args []string, accum *parsedAttrs) (int, error) {
	// args[0] = "next-hop" (alias-resolved)
	if len(args) < 2 {
		return 0, errors.New("next-hop requires a value (address or self)")
	}
	// Reject old set/del syntax.
	if args[1] == kwSet || args[1] == kwDel {
		return 0, errSetDelKeywordsRemovedUseNext
	}
	value := args[1]
	if value == kwSelf {
		accum.NextHopPolicy = bgptypes.NextHopSelf
		accum.NextHop = netip.Addr{}
		return 2, nil
	}
	policy := bgptypes.NextHopExplicit
	consumed := 2
	if value == "default" {
		if len(args) < 3 {
			return 0, opererr.New("next-hop default requires a gateway address",
				"The destination peer needs a gateway candidate before it can choose the route's next hop.",
				"update text next-hop default 192.0.2.1 nlri add 203.0.113.0/24")
		}
		value = args[2]
		policy = bgptypes.NextHopDefault
		consumed = 3
	}
	addr, err := netip.ParseAddr(value)
	if err != nil {
		if policy == bgptypes.NextHopDefault {
			return 0, invalidDefaultNextHop(err)
		}
		return 0, fmt.Errorf("invalid next-hop: %w", err)
	}
	// A default candidate is an IGP gateway; its link-local scope can make the
	// destination choose self instead. Validate the advertised address only
	// after that choice. Explicit input names that address now.
	// RFC 2545 Section 3: the explicit IPv6 field needs a global address before
	// the optional link-local half Ze appends from the session's link-local leaf.
	if policy == bgptypes.NextHopExplicit {
		if err := attribute.ValidateGlobalNextHop(addr); err != nil {
			return 0, err
		}
	}
	accum.NextHop = addr
	accum.NextHopPolicy = policy
	return consumed, nil
}

func invalidDefaultNextHop(cause error) error {
	return opererr.Wrap(cause, "next-hop default gateway is invalid",
		"The gateway candidate must be a valid IP address before each destination selects its next hop.",
		"update text next-hop default 192.0.2.1 nlri add 203.0.113.0/24")
}

// parseRDFlat parses rd <value> (flat, no set/del).
// RD format: ASN:NN or IP:NN (e.g., "65000:100" or "192.0.2.1:100").
func parseRDFlat(args []string, accum *parsedAttrs) (int, error) {
	// args[0] = "rd"
	if len(args) < 2 {
		return 0, errors.New("rd requires a value (ASN:NN or IP:NN)")
	}
	if args[1] == kwSet || args[1] == kwDel {
		return 0, errSetDelKeywordsRemovedUseRd
	}
	rd, err := nlri.ParseRDString(args[1])
	if err != nil {
		return 0, fmt.Errorf("invalid rd: %w", err)
	}
	accum.RD = rd
	return 2, nil
}

// parsePathInfoFlat parses path-information <id> at the top level.
//
// The value is read by parse.PathID, the parser the config shares, so the
// decimal and the dotted a.b.c.d forms are accepted in both places.
//
// The keyword is accepted here AND inside an nlri section, as `rd` and `label`
// are. It used to be accepted only inside one, so a command that wrote all three
// in the same position had two of them read and the third refused as an unknown
// token (parseNLRISection).
func parsePathInfoFlat(args []string, accum *parsedAttrs) (int, error) {
	// args[0] = "path-information" (alias-resolved from "info").
	if len(args) < 2 {
		return 0, errPathInfoRequiresValue
	}
	if args[1] == kwSet || args[1] == kwDel {
		return 0, errSetDelKeywordsRemovedUsePathInfo
	}
	// RFC 7911 Section 3
	id, err := parse.PathID(args[1])
	if err != nil {
		return 0, err
	}
	accum.PathID = id
	accum.HasPathID = true
	return 2, nil
}

// parseLabelFlat parses label <value> or label [ <value>... ] (flat, no set/del).
func parseLabelFlat(args []string, accum *parsedAttrs) (int, error) {
	// args[0] = "label"
	if len(args) < 2 {
		return 0, errLabelRequiresValue
	}
	if args[1] == kwSet || args[1] == kwDel {
		return 0, errSetDelKeywordsRemovedUseLabel
	}
	labels, consumed, err := parseLabelStack(args[1:])
	if err != nil {
		return 0, err
	}
	accum.Labels = labels
	return 1 + consumed, nil
}

// parseLabelStack reads the value of a `label` keyword: one bare number, or a
// bracketed list of them.
//
// An MPLS label stack is a LIST, so the command has to be able to say one. RFC
// 8277 Section 2 encodes "one or more Label fields" of three octets each and
// puts the Bottom of Stack bit on the last one; the encoder registered for the
// family writes those octets, and this parser only reads the values.
//
// One parser for both positions the keyword appears in, top level and inside an
// nlri section, so the two cannot accept different things.
func parseLabelStack(args []string) ([]uint32, int, error) {
	tokens, consumed := parseBracketedListText(args)
	if len(tokens) == 0 {
		return nil, 0, errLabelRequiresValue
	}

	labels := make([]uint32, 0, len(tokens))
	for _, token := range tokens {
		label, err := strconv.ParseUint(token, 10, 32)
		if err != nil {
			return nil, 0, fmt.Errorf("invalid label %q: expected 0..%d", token, labelMax)
		}
		if label > labelMax {
			return nil, 0, fmt.Errorf("label out of range (max %d): %d", labelMax, label)
		}
		labels = append(labels, uint32(label)) //nolint:gosec // G115: bounded by the check above
	}
	return labels, consumed, nil
}

func effectiveInstance(ctx *plugindispatch.CommandContext) string {
	if ctx == nil {
		return ""
	}
	inst := ctx.Instance
	if inst == "" {
		inst = ctx.NetworkInstance
	}
	if inst == ni.DefaultName {
		return ""
	}
	return inst
}

func init() {
	command.RegisterInstanceCommand("send bgp update")
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{WireMethod: "ze-bgp:peer-update", Handler: handleUpdate, RequiresSelector: true, AcceptsDestinationSession: true},
	)
	plugindispatch.RegisterPluginCleanup(clearCursorsOf)
}

// The leaves of the update container (ze-update-cmd.yang). message carries
// ze:rest-of-line, so it holds every word after the encoding, and no word in it
// is read as a keyword (command.ValidateArgs).
const (
	updateLeafEncoding = "encoding"
	updateLeafMessage  = "message"
)

// handleUpdate dispatches update subcommands by encoding.
// Syntax: send bgp <selector> update <encoding> [<message>...]
//
// It reads the two leaves the model bound: the encoding, typed bare or after its
// keyword, and the message, which the encoding's handler reads word by word.
// The message is the words the operator typed joined by one space, so splitting
// it on white space answers those words again; no word of any encoding's
// grammar holds a space.
func handleUpdate(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	_, errResp, err := plugindispatch.RequireBGP(ctx, noBGPConsequence)
	if err != nil {
		return errResp, err
	}

	word, found := validated.Value(updateLeafEncoding)
	if !found {
		return nil, errUsageSendUpdateEncoding
	}

	encoding := strings.ToLower(word)
	handler, ok := updateEncodings[encoding]
	if !ok {
		return nil, fmt.Errorf("unknown encoding: %s", encoding)
	}
	// An absent message hands the encoding no word, as a line that ended at the
	// encoding always did; each encoding's handler refuses what it cannot send.
	var words []string
	if message, typed := validated.Keyed(updateLeafMessage); typed {
		words = strings.Fields(message)
	}
	return handler(ctx, words)
}

// updateEncodings dispatches `send bgp <selector> update <encoding>` to the
// handler that reads that encoding.
//
// It is the ONLY place in Ze that spells the four encoding words, which are the
// `encoding` enumeration of ze-update-cmd.yang. The map carries what the model
// does not, a handler for each word, so the model stays the grammar and this
// table stays the dispatch; TestUpdateEncodingsMatchTheYANGModel holds the two
// together.
// enumeration: gated by TestUpdateEncodingsMatchTheYANGModel
var updateEncodings = map[string]func(*plugindispatch.CommandContext, []string) (*plugin.Response, error){
	"text":   handleUpdateText,
	"hex":    handleUpdateHex,
	"b64":    handleUpdateB64,
	"cursor": handleUpdateCursor,
}

// errUpdateTextWatchdog refuses `watchdog <name>` and `watchdog set <name>` in
// update text, and `watchdog <name>` in the hex and b64 wire modes
// (handleUpdateWire). The grammar reads the word, but this handler sends at
// once: a route waits for its group only when the bgp-watchdog plugin holds it,
// from the config or given at runtime with `request bgp watchdog give`
// (internal/component/bgp/plugins/watchdog/given.go). Sending the route here
// would ignore what the operator asked for, so it is refused.
var errUpdateTextWatchdog = errors.New("an update command cannot place a route under a watchdog: " +
	"the update command sends the route at once, so it would not wait for its group.\n" +
	"Give the route to the watchdog, which holds it until the group is announced:\n" +
	"request bgp watchdog give <name> owner <owner> selector <peer> [withdraw] announce <n> <update text> withdrawal <update text>\n" +
	"or configure it in the peer's update block with watchdog { name <name>; }, then run:\n" +
	"request bgp watchdog announce <name>")

// ParseSendableUpdateText parses update text the way the `update text` handler
// does: ParseUpdateText, then every refusal the handler makes before it sends
// a route. A caller that judges what the daemon would send MUST use it rather
// than ParseUpdateText, which accepts words the handler refuses.
func ParseSendableUpdateText(args []string) (*bgptypes.UpdateTextResult, error) {
	return parseSendableUpdateText(args, false)
}

// ParseSendableUpdateTextWithProcess is ParseSendableUpdateText scoped to one
// plugin process. Only a process carrying the daemon-minted `ze exabgp plugin`
// grant (AllowsASSetOrigination) may originate parenthesized AS_SET segments;
// a nil or ungranted process stays refused naming RFC 9774 Section 3.
func ParseSendableUpdateTextWithProcess(proc *pluginprocess.Process, args []string) (*bgptypes.UpdateTextResult, error) {
	return parseSendableUpdateText(args, proc != nil && proc.AllowsASSetOrigination())
}

func parseSendableUpdateText(args []string, allowASSet bool) (*bgptypes.UpdateTextResult, error) {
	result, err := parseUpdateText(args, allowASSet)
	if err != nil {
		return nil, err
	}
	if result.WatchdogName != "" {
		return nil, errUpdateTextWatchdog
	}
	return result, nil
}

// handleUpdateText handles: send bgp <selector> update text ...
// Parses the update text format and dispatches to reactor batch methods.
// RFC 4271 Section 4.3: UPDATE Message Format.
// RFC 4724 Section 2: End-of-RIB marker.
// RFC 9774 Section 3: AS_SET origination restricted to verified ze exabgp plugin processes.
func handleUpdateText(ctx *plugindispatch.CommandContext, args []string) (*plugin.Response, error) {
	var proc *pluginprocess.Process
	if ctx != nil {
		proc = ctx.Process
	}
	result, err := ParseSendableUpdateTextWithProcess(proc, args)
	if err != nil {
		return &plugin.Response{Status: plugin.StatusError, Error: err.Error()}, err
	}

	// BGP-specific operations: EOR, announce, withdraw
	bgpReactor, errResp, bgpErr := requireBGPReactor(ctx)
	if bgpErr != nil {
		return errResp, bgpErr
	}

	// Handle EOR markers (RFC 4724)
	inst := effectiveInstance(ctx)
	peerSelector := ctx.PeerSelector()
	sel := selector.ParseDefault(peerSelector)
	var eorSent int
	announceEOR := func(sel *selector.Selector, afi uint16, safi uint8, sender plugin.Sender) error {
		if inst != "" {
			if replayEORFromMeta(ctx.Meta) {
				if ir, ok := bgpReactor.(interface {
					AnnounceReplayEORInInstance(string, *selector.Selector, uint16, uint8, plugin.Sender) error
				}); ok {
					return ir.AnnounceReplayEORInInstance(inst, sel, afi, safi, sender)
				}
			} else if ir, ok := bgpReactor.(interface {
				AnnounceEORInInstance(string, *selector.Selector, uint16, uint8, plugin.Sender) error
			}); ok {
				return ir.AnnounceEORInInstance(inst, sel, afi, safi, sender)
			}
		}
		if replayEORFromMeta(ctx.Meta) {
			return bgpReactor.AnnounceReplayEOR(sel, afi, safi, sender)
		}
		return bgpReactor.AnnounceEOR(sel, afi, safi, sender)
	}
	for _, fam := range result.EORFamilies {
		if err := announceEOR(sel, uint16(fam.AFI), uint8(fam.SAFI), ctx.Sender); err != nil {
			return &plugin.Response{Status: plugin.StatusError, Error: err.Error()}, err
		}
		eorSent++
	}

	// If only EOR (no NLRI groups), return early unless this request carries a
	// pure session-bound replay transaction control (status, cancel, ack, commit, renew).
	if len(result.Groups) == 0 && !hasReplayActionMeta(ctx.Meta) {
		if eorSent > 0 {
			return &plugin.Response{
				Status: plugin.StatusDone,
				Data: plugin.Map{
					"eor": eorSent,
				},
			}, nil
		}
		return &plugin.Response{
			Status: plugin.StatusWarning,
			Data:   plugin.Map{"message": "no routes or EOR markers to send"},
		}, nil
	}

	resp, err := DispatchNLRIGroups(ctx, result.Groups)
	if err != nil {
		return resp, err
	}

	// Add EOR count to response if both were sent
	if eorSent > 0 {
		if respData, ok := resp.Data.(plugin.Map); ok {
			respData["eor"] = eorSent
		}
	}

	return resp, nil
}

// DispatchNLRIGroups sends NLRI groups to the reactor for announce/withdraw.
// Returns response with counts and any warnings, or error response.
func DispatchNLRIGroups(ctx *plugindispatch.CommandContext, groups []bgptypes.NLRIGroup) (*plugin.Response, error) {
	filters, err := replayFiltersOf(ctx)
	if err != nil {
		return updateRouteAdmissionFailure(err)
	}
	resp, err := dispatchNLRIGroups(ctx, groups, filters)
	noteFilterTimeout(resp, filters)
	return resp, err
}

// dispatchNLRIGroups is DispatchNLRIGroups with what a refresh offer says about
// the filters of plugins, nil for every other request.
func dispatchNLRIGroups(ctx *plugindispatch.CommandContext, groups []bgptypes.NLRIGroup, filters *bgptypes.ReplayFilters) (*plugin.Response, error) {
	bgpReactor, errResp, bgpErr := requireBGPReactor(ctx)
	if bgpErr != nil {
		return errResp, bgpErr
	}

	sel := selector.ParseDefault(ctx.PeerSelector())
	var announced, withdrawn int
	var warnings []string
	var admissions []rpc.RouteAdmission
	originCtx := command.ContextWithInstance(ctx.OriginContext(), effectiveInstance(ctx))

	// RFC 9494: the LLGR readvertise producer stamps meta["stale"] on the
	// UpdateRoute RPC; carry it onto the announce batch so AnnounceNLRIBatch runs
	// the per-peer readvertise egress filters. Zero for every non-stale command.
	staleLevel := staleLevelFromMeta(ctx.Meta)

	// RFC 4271 Section 9.2 has this speaker withhold a route a peer already
	// holds, and each peer's Adj-RIB-Out is what answers that (adj_rib_out.go).
	// A RESEND exists to put those same routes back on the wire, so it says so
	// and the reactor sends them.
	replay, replayErr := replayFromMeta(ctx.Meta)
	if replayErr != nil {
		return updateRouteAdmissionFailure(replayErr)
	}
	recoverySource, recoveryGeneration, recoveryErr := recoveryFromMeta(ctx.Meta)
	if recoveryErr != nil {
		return updateRouteAdmissionFailure(recoveryErr)
	}
	recoveryOwner, recoveryOwnerErr := recoveryOwnerFromMeta(ctx.Meta)
	if recoveryOwnerErr != nil {
		return updateRouteAdmissionFailure(recoveryOwnerErr)
	}
	sentOwnerMessage, ownerErr := sentOwnerMessageFromMeta(ctx.Meta)
	if ownerErr != nil {
		return updateRouteAdmissionFailure(ownerErr)
	}
	destinationOwner, destinationErr := destinationOwnerFromMeta(ctx.Meta)
	if destinationErr != nil {
		return updateRouteAdmissionFailure(destinationErr)
	}
	initial, initialErr := initialReplayFromMeta(ctx.Meta, sentOwnerMessage)
	if initialErr != nil {
		return updateRouteAdmissionFailure(initialErr)
	}
	if initial.InitialReplay != 0 {
		for _, group := range groups {
			if len(group.Withdraw) > 0 {
				err := errors.New("initial replay cannot withdraw routes")
				return updateRouteAdmissionFailure(err)
			}
		}
	}
	replayControl, replayCtrlErr := replayControlFromMeta(ctx.Meta, sentOwnerMessage, groups)
	if replayCtrlErr != nil {
		return updateRouteAdmissionFailure(replayCtrlErr)
	}
	reconcile, reconcileErr := reconcileFromMeta(ctx.Meta, replay, sentOwnerMessage)
	if reconcileErr != nil {
		return updateRouteAdmissionFailure(reconcileErr)
	}
	if reconcile {
		if replayControl.Action != bgptypes.ReplayActionNone {
			err := errors.New(`meta["reconcile"] reconciles a held announcement and cannot ride a replay control`)
			return updateRouteAdmissionFailure(err)
		}
		for _, group := range groups {
			if len(group.Withdraw) > 0 {
				err := errors.New(`meta["reconcile"] reconciles a held announcement and cannot ride a withdrawal`)
				return updateRouteAdmissionFailure(err)
			}
		}
	}
	// RFC 2918 Section 4: "the BGP speaker shall re-advertise to that peer the
	// Adj-RIB-Out of the <AFI, SAFI> carried in the message, based on its
	// outbound route filtering policy." A replay hands back the input that
	// policy first read beside the sent block, and the reactor picks the view.
	prePolicy, prePolicyMeta, prePolicyErr := prePolicyFromMeta(ctx.Meta, replay.IsReplay(), sentOwnerMessage, replayControl.Action)
	if prePolicyErr != nil {
		return updateRouteAdmissionFailure(prePolicyErr)
	}
	if prePolicy.Recorded() {
		for _, group := range groups {
			if len(group.Withdraw) > 0 {
				err := errors.New("an export input (pre-policy-*) restates an announcement and cannot ride a withdrawal")
				return updateRouteAdmissionFailure(err)
			}
		}
	}
	// A received route is restated under the source session it was received
	// on, so a forward-rail input names that revision and no other request
	// does. The members are provenance the reactor verifies, never authority.
	replaySource, replaySourceErr := replaySourceFromMeta(ctx.Meta, prePolicy)
	if replaySourceErr != nil {
		return updateRouteAdmissionFailure(replaySourceErr)
	}

	// Pure replay controls (status, cancel, ack, commit, renew) carry no route
	// NLRI groups and dispatch directly through BatchResultReactor.
	if replayControl.Action != bgptypes.ReplayActionNone && len(groups) == 0 {
		batch := bgptypes.NLRIBatch{
			Family:            replayControl.Family,
			Stale:             staleLevel,
			Replay:            replay,
			ReplayControl:     replayControl,
			ReplayFilters:     filters,
			DestinationOwner:  destinationOwner,
			SourcePolicyEpoch: ctx.SourcePolicyEpoch,
			OriginAdmissionID: plugin.OriginAdmissionID(originCtx),
		}
		output, ctrlErr := announceBatchResult(originCtx, bgpReactor, sel, &batch, ctx.Sender)
		var replayResult *rpc.ReplayResult
		if output != nil {
			announced += int(output.Announced)
			withdrawn += int(output.Withdrawn)
			warnings = append(warnings, output.Warnings...)
			admissions = append(admissions, output.Admissions...)
			if err := mergeReplayResult(&replayResult, output.ReplayResult); err != nil {
				return updateRouteReplayFailure(announced, withdrawn, warnings, admissions, nil, err)
			}
		}
		if ctrlErr != nil {
			return updateRouteReplayFailure(announced, withdrawn, warnings, admissions, replayResult, ctrlErr)
		}
		return &plugin.Response{
			Status: plugin.StatusDone,
			Data: &plugin.RouteResult{
				Announced:    uint32(announced), //nolint:gosec // bounded control count
				Withdrawn:    uint32(withdrawn), //nolint:gosec // bounded control count
				Warnings:     warnings,
				Admissions:   admissions,
				ReplayResult: replayResult,
			},
		}, nil
	}

	// A route for a family no selected peer is configured for can reach no
	// session, so the command is refused before any of its routes is sent,
	// rather than queued for a down session that can never negotiate it.
	inst := effectiveInstance(ctx)
	for _, group := range groups {
		if len(group.Announce) == 0 {
			continue
		}
		var carryErr error
		if inst == "" {
			carryErr = bgpReactor.SelectedPeersCarry(sel, uint16(group.Family.AFI), uint8(group.Family.SAFI), ctx.Sender)
		} else if ir, ok := bgpReactor.(interface {
			SelectedPeersCarryInInstance(string, *selector.Selector, uint16, uint8, plugin.Sender) error
		}); ok {
			carryErr = ir.SelectedPeersCarryInInstance(inst, sel, uint16(group.Family.AFI), uint8(group.Family.SAFI), ctx.Sender)
		} else {
			carryErr = bgpReactor.SelectedPeersCarry(sel, uint16(group.Family.AFI), uint8(group.Family.SAFI), ctx.Sender)
		}
		if carryErr != nil {
			return updateRouteAdmissionFailure(carryErr)
		}
	}

	var replayResult *rpc.ReplayResult
	for _, group := range groups {
		if len(group.Announce) > 0 {
			batch := bgptypes.NLRIBatch{
				Family:               group.Family,
				NLRIs:                group.Announce,
				NextHop:              group.NextHop,
				Wire:                 group.Wire,
				PrePolicy:            prePolicy,
				PrePolicyMeta:        prePolicyMeta,
				ReplaySource:         replaySource,
				OriginAS:             group.OriginAS,
				Stale:                staleLevel,
				Replay:               replay,
				Reconcile:            reconcile,
				ReplayControl:        replayControl,
				ReplayFilters:        filters,
				SentOwnerMessage:     sentOwnerMessage,
				DestinationOwner:     destinationOwner,
				SourcePolicyEpoch:    ctx.SourcePolicyEpoch,
				OriginAdmissionID:    plugin.OriginAdmissionID(originCtx),
				InitialReplay:        initial.InitialReplay,
				InitialLocal:         initial.InitialLocal,
				InitialSourcePeer:    initial.InitialSourcePeer,
				InitialSourceID:      initial.InitialSourceID,
				InitialSourceOwner:   initial.InitialSourceOwner,
				InitialSourcePath:    initial.InitialSourcePath,
				InitialSourceAddPath: initial.InitialSourceAddPath,
				InitialSourceMessage: initial.InitialSourceMessage,
				AllowASSet:           group.AllowASSet,
			}
			output, announceErr := announceBatchResult(originCtx, bgpReactor, sel, &batch, ctx.Sender)
			if output != nil {
				announced += int(output.Announced)
				withdrawn += int(output.Withdrawn)
				warnings = append(warnings, output.Warnings...)
				admissions = append(admissions, output.Admissions...)
				if err := mergeReplayResult(&replayResult, output.ReplayResult); err != nil {
					return updateRouteReplayFailure(announced, withdrawn, warnings, admissions, nil, err)
				}
			}
			if err := announceErr; err != nil {
				if errors.Is(err, route.ErrNoPeersAcceptedFamily) {
					warnings = append(warnings, fmt.Sprintf("announce %v: %s", group.Family, err))
					continue
				}
				return updateRouteReplayFailure(announced, withdrawn, warnings, admissions, replayResult, err)
			}
		}
		if len(group.Withdraw) > 0 {
			// The withdrawal carries what the operator wrote in front of its section, the
			// same block the announce above carries. Dropping Wire and NextHop here
			// is how `send bgp <selector> update text <attributes> mp <family> del
			// <nlri>` acknowledged attributes that never reached the wire: the
			// reactor received a batch that named none, so it could not tell the
			// command apart from one that asked for none (ai/rules/principles.md).
			// RFC 4760 Section 4 permits both shapes -- "An UPDATE message that
			// contains the MP_UNREACH_NLRI is not required to carry any other path
			// attributes" -- so the command is what decides which one is sent.
			batch := bgptypes.NLRIBatch{
				Family:              group.Family,
				NLRIs:               group.Withdraw,
				NextHop:             group.NextHop,
				Wire:                group.Wire,
				RecoverySource:      recoverySource,
				RecoverySourceOwner: recoveryOwner,
				RecoveryGeneration:  recoveryGeneration,
				OriginAdmissionID:   plugin.OriginAdmissionID(originCtx),
				SentOwnerMessage:    sentOwnerMessage,
				DestinationOwner:    destinationOwner,

				RestoreConfigured: group.RestoreConfigured,
				Report:            group.Report,
			}
			output, withdrawErr := withdrawBatchResult(originCtx, bgpReactor, sel, &batch, ctx.Sender)
			if output != nil {
				announced += int(output.Announced)
				withdrawn += int(output.Withdrawn)
				warnings = append(warnings, output.Warnings...)
				admissions = append(admissions, output.Admissions...)
				if err := mergeReplayResult(&replayResult, output.ReplayResult); err != nil {
					return updateRouteReplayFailure(announced, withdrawn, warnings, admissions, nil, err)
				}
			}
			switch err := withdrawErr; {
			case err == nil:
			case errors.Is(err, route.ErrWithdrawWithheld):
				// The named peers had been advertised nothing on this session,
				// so the withdrawal named no route to them (RFC 4271
				// Section 4.3). The command DID what it asked for, so it is
				// counted and answered `done`, and the peers it wrote nothing
				// to are named: a zero UPDATE count with a bare `done` and no
				// reason is the silent no-op this rail must never produce
				// (ai/rules/principles.md).
				warnings = append(warnings, fmt.Sprintf("withdraw %v: %s", group.Family, err))
			case errors.Is(err, route.ErrWithdrawHeldForRIB):
				// A direct withdrawal met a slot held by the RIB's selected
				// route with no direct route there (C-12, Item 15, AC-16): the
				// slot rule held the withdrawal back so the RIB's route stays
				// advertised. Answer `done` with its own distinct warning
				// naming the peer and prefix without rewriting it into
				// route.ErrWithdrawWithheld.
				var tb textbuf.Buffer
				warnings = append(warnings, tb.Str("withdraw ").Str(group.Family.String()).Str(": ").Err(err).String())
			case errors.Is(err, route.ErrWithdrawStillOwed):
				// A departure toward a peer behind its replay fence, or one that
				// reads slowly: the engine keeps the routes as owed and sends the
				// result by itself. An error would make the forwarding plugin
				// keep a debt that only the end of the peer's session clears.
				var tb textbuf.Buffer
				warnings = append(warnings, tb.Str("withdraw ").Str(group.Family.String()).Str(": ").Err(err).String())
			case errors.Is(err, route.ErrNoPeersAcceptedFamily):
				warnings = append(warnings, fmt.Sprintf("withdraw %v: %s", group.Family, err))
				continue
			default:
				return updateRouteReplayFailure(announced, withdrawn, warnings, admissions, replayResult, err)
			}
		}
	}

	// A message answer has no place for the time limit a filter reached.
	if announced == 0 && withdrawn == 0 && len(admissions) == 0 && replayResult == nil && !filters.TimedOut() {
		msg := "no routes to announce or withdraw"
		if len(warnings) > 0 {
			msg = textbuf.Join(warnings, "; ")
		}
		return &plugin.Response{
			Status: plugin.StatusWarning,
			Data:   plugin.Map{"message": msg},
		}, nil
	}

	result := &plugin.RouteResult{
		Announced:    uint32(announced), //nolint:gosec // bounded by NLRI count
		Withdrawn:    uint32(withdrawn), //nolint:gosec // bounded by NLRI count
		Warnings:     warnings,
		Admissions:   admissions,
		ReplayResult: replayResult,
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   result,
	}, nil
}

// staleLevelFromMeta reads the LLGR stale level (RFC 9494) from route metadata.
// Returns 0 when meta is nil or carries no "stale" key. In-process (DirectBridge)
// the value arrives as the uint8 the RIB set; a forked plugin's JSON round-trip
// decodes numbers as float64, so both are accepted.
func staleLevelFromMeta(meta map[string]any) uint8 {
	if meta == nil {
		return 0
	}
	switch v := meta["stale"].(type) {
	case uint8:
		return v
	case int:
		if v < 0 || v > 255 {
			return 0
		}
		return uint8(v)
	case float64:
		if v < 0 || v > 255 {
			return 0
		}
		return uint8(v)
	default:
		return 0
	}
}

// replayEORFromMeta reports whether this command's End-of-RIB closes a
// plugin's replay (bgptypes.ReplayEORMeta), so the engine sends it only when
// the session has not already carried the family's marker. False when meta is
// nil or carries no such key: an operator's or a script's EOR goes out each
// time. A forked plugin's JSON round-trip decodes the value as a bool too.
func replayEORFromMeta(meta map[string]any) bool {
	replayEOR, ok := meta[bgptypes.ReplayEORMeta].(bool)
	return ok && replayEOR
}

// replayFromMeta decodes meta["replay"] into a ReplayKind.
//
// Absent or false returns ReplayNone (an ordinary announcement). Boolean true
// returns ReplayRefresh (route-refresh or operator-triggered Adj-RIB-Out
// replay). The string "drain" returns ReplayDrain (graceful-shutdown drain
// replay). Any other value, including an unknown string or non-boolean type,
// is refused with an error so malformed metadata never silently downgrades a
// replay. Both DirectBridge and forked JSON transports preserve bool and
// string values directly.
func replayFromMeta(meta map[string]any) (bgptypes.ReplayKind, error) {
	if meta == nil {
		return bgptypes.ReplayNone, nil
	}
	v, present := meta["replay"]
	// refuse-by-default: guards DispatchNLRIGroups -- ordinary non-replay requests omit meta["replay"]
	if !present {
		return bgptypes.ReplayNone, nil
	}
	kind, ok := bgptypes.ReplayKindFromMetaValue(v)
	if !ok {
		return bgptypes.ReplayNone, errors.New(`meta["replay"] must be a boolean or "drain"`)
	}
	return kind, nil
}

// reconcileFromMeta decodes meta["reconcile"] for committed export-policy
// reconciliation replays (request bgp rib reconcile-export-local).
//
// Absent or false returns false. Boolean true is accepted only on a held
// refresh replay (meta["replay"] == true with a nonzero sent-owner-message
// receipt). Any non-boolean value or out-of-scope use is refused so malformed
// metadata never silently alters Adj-RIB-Out duplicate suppression.
func reconcileFromMeta(meta map[string]any, replay bgptypes.ReplayKind, sentOwnerMessage uint64) (bool, error) {
	if meta == nil {
		return false, nil
	}
	v, present := meta[bgptypes.ReconcileMeta]
	// refuse-by-default: guards DispatchNLRIGroups -- ordinary announcements and RFC 2918 refreshes omit meta["reconcile"]
	if !present {
		return false, nil
	}
	reconcile, ok := v.(bool)
	if !ok {
		return false, errors.New(`meta["reconcile"] must be a boolean`)
	}
	if !reconcile {
		return false, nil
	}
	if replay != bgptypes.ReplayRefresh {
		return false, errors.New(`meta["reconcile"] is accepted only on a held refresh replay`)
	}
	if sentOwnerMessage == 0 {
		return false, errors.New(`meta["reconcile"] requires the sent receipt of the advertisement it reconciles`)
	}
	return true, nil
}

func destinationOwnerFromMeta(meta map[string]any) (uint64, error) {
	value, present := meta["destination-owner"]
	if !present {
		return 0, nil // ordinary operator-selected write
	}
	text, ok := value.(string)
	if !ok {
		return 0, errors.New("destination-owner must be a nonzero decimal string")
	}
	owner, err := strconv.ParseUint(text, 10, 64)
	if err != nil {
		return 0, err
	}
	if owner == 0 {
		return 0, errors.New("destination-owner 0 grants no captured destination authority")
	}
	return owner, nil
}

// sentOwnerMessageFromMeta refuses malformed automatic cleanup rather than
// silently granting the unrestricted authority of an operator withdrawal.
func sentOwnerMessageFromMeta(meta map[string]any) (uint64, error) {
	value, present := meta[bgptypes.SentOwnerMessageMeta]
	if !present {
		if _, lifecycle := meta["rib-lifecycle"]; lifecycle {
			return 0, errors.New("sent lifecycle cleanup requires an owner receipt")
		}
		return 0, nil
	}
	text, ok := value.(string)
	if !ok {
		return 0, errors.New("sent owner receipt must be a decimal string")
	}
	messageID, err := strconv.ParseUint(text, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("sent owner receipt: %w", err)
	}
	if messageID == 0 {
		return 0, errors.New("sent owner receipt must be nonzero")
	}
	return messageID, nil
}

// initialReplayFromMeta accepts only a complete, explicitly typed peer-up
// receipt. Missing receipt pieces MUST NOT downgrade an internal replay into
// ordinary operator origination.
func initialReplayFromMeta(meta map[string]any, sentOwner uint64) (bgptypes.NLRIBatch, error) {
	var batch bgptypes.NLRIBatch
	raw, present := meta[bgptypes.InitialReplayMeta]
	// refuse-by-default: guards DispatchNLRIGroups -- non-initial-replay updates omit initial-replay metadata after checking for orphan sibling keys
	if !present {
		for _, key := range []string{bgptypes.InitialLocalMeta, bgptypes.InitialSourcePeerMeta,
			bgptypes.InitialSourceIDMeta, bgptypes.InitialSourceOwnerMeta, bgptypes.InitialSourcePathMeta,
			bgptypes.InitialSourceMessageMeta} {
			if _, exists := meta[key]; exists {
				return batch, errors.New("initial replay origin lacks session receipt")
			}
		}
		return batch, nil
	}
	receipt, ok := raw.(string)
	if !ok {
		return batch, errors.New("initial replay receipt must be a decimal string")
	}
	var err error
	batch.InitialReplay, err = strconv.ParseUint(receipt, 10, 64)
	if err != nil || batch.InitialReplay == 0 || sentOwner == 0 {
		return batch, errors.New("initial replay requires nonzero session and sent-owner receipts")
	}
	if local, exists := meta[bgptypes.InitialLocalMeta]; exists {
		if local != true {
			return batch, errors.New("initial local origin must be true")
		}
		for _, key := range []string{bgptypes.InitialSourcePeerMeta, bgptypes.InitialSourceIDMeta,
			bgptypes.InitialSourceOwnerMeta, bgptypes.InitialSourcePathMeta, bgptypes.InitialSourceMessageMeta} {
			if _, exists := meta[key]; exists {
				return batch, errors.New("initial local replay cannot carry a forwarding source")
			}
		}
		batch.InitialLocal = true
		return batch, nil
	}
	batch.InitialSourcePeer, ok = meta[bgptypes.InitialSourcePeerMeta].(string)
	if !ok || batch.InitialSourcePeer == "" {
		return batch, errors.New("initial forwarded replay lacks source peer")
	}
	owner, ok := meta[bgptypes.InitialSourceOwnerMeta].(string)
	if !ok {
		return batch, errors.New("initial source owner must be a decimal string")
	}
	batch.InitialSourceOwner, err = strconv.ParseUint(owner, 10, 64)
	if err != nil || batch.InitialSourceOwner == 0 {
		return batch, errors.New("initial source owner must be nonzero")
	}
	sourceID, ok := meta[bgptypes.InitialSourceIDMeta].(string)
	if !ok {
		return batch, errors.New("initial source identity must be a decimal string")
	}
	id, err := strconv.ParseUint(sourceID, 10, 32)
	if err != nil || id == 0 {
		return batch, errors.New("initial source identity must be nonzero")
	}
	batch.InitialSourceID = uint32(id)
	// The source route's received message ID names the revision the
	// destination's Adj-RIB-Out entry will hold, so a later election of the
	// same revision writes nothing to the client.
	sourceMessage, ok := meta[bgptypes.InitialSourceMessageMeta].(string)
	if !ok {
		return batch, errors.New("initial source message must be a decimal string")
	}
	batch.InitialSourceMessage, err = strconv.ParseUint(sourceMessage, 10, 64)
	if err != nil {
		return batch, errors.New("initial source message must be a decimal uint64")
	}
	if batch.InitialSourceMessage == 0 {
		return batch, errors.New("initial source message must be nonzero")
	}
	if rawPath, exists := meta[bgptypes.InitialSourcePathMeta]; exists {
		path, valid := rawPath.(string)
		if !valid {
			return batch, errors.New("initial source path must be a decimal string")
		}
		id, err := strconv.ParseUint(path, 10, 32)
		if err != nil {
			return batch, errors.New("initial source path exceeds uint32")
		}
		batch.InitialSourcePath = uint32(id)
		batch.InitialSourceAddPath = true
	}
	return batch, nil
}
