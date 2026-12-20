// Design: docs/architecture/api/text-format.md — shared keyword definitions for text protocol
// Related: scanner.go — shared text tokenizer
// Related: ../format/text.go — message formatting uses keyword constants

package textparse

// Canonical keyword names (long forms used internally).
const (
	// Attribute keywords — parsed as flat key-value pairs in commands,
	// recognized as section boundaries in event parsing.
	KWOrigin            = "origin"
	KWASPath            = "as-path"
	KWMED               = "med"
	KWLocalPreference   = "local-preference"
	KWAtomicAggregate   = "atomic-aggregate"
	KWAggregator        = "aggregator"
	KWOriginatorID      = "originator-id"
	KWClusterList       = "cluster-list"
	KWCommunity         = "community"
	KWLargeCommunity    = "large-community"
	KWExtendedCommunity = "extended-community"
	KWAIGP              = "aigp"
	KWNextHop           = "next-hop"
	// KWPrefixSIDSRv6 takes a parenthesized value, `( l3-service <sid> [0xNN] [struct] )`,
	// which is the spelling ExaBGP writes (RFC 9252 SRv6 Service TLV).
	KWPrefixSIDSRv6 = "bgp-prefix-sid-srv6"
	// KWPrefixSID takes a bracketed value, `[ <index> ]` or
	// `[ <index>, [ ( <base>,<range> ) ... ] ]`, the label-index form the config
	// file and ExaBGP write (RFC 8669 Label-Index and Originator SRGB TLVs).
	KWPrefixSID = "bgp-prefix-sid"
	// KWAttribute takes `[ 0x<code> 0x<flags> 0x<value> ]`, one path attribute
	// given as its wire octets, read by ParseRawAttribute for the config file too.
	KWAttribute = "attribute"

	// Structure keywords.
	KWNLRI            = "nlri"
	KWNLRIError       = "nlri-error"
	KWRaw             = "raw"
	KWPathInformation = "path-information"
	KWRD              = "rd"
	KWLabel           = "label"
	KWWatchdog        = "watchdog"
	KWAttr            = "attr"
	// KWSourcePolicyEpoch is received provenance, not a route attribute.
	KWSourcePolicyEpoch = "source-policy-epoch"
	// KWSourceReceipt identifies the original engine-recorded source session.
	KWSourceReceipt = "source-receipt"
	// KWPeerOwner identifies the immutable engine Peer incarnation.
	KWPeerOwner = "peer-owner"
	// KWConnectionID is immutable physical-session provenance in an event header.
	KWConnectionID = "connection-id"

	// Value keywords.
	KWSelf = "self"
)

// Action keywords (NLRI-only): add is MP_REACH, del is MP_UNREACH, eor is the
// End-of-RIB marker. A configured update row's operation leaf is written into
// the text these keywords start, so `./le arch enumeration check` holds the
// two sets equal.
// enumeration: yang ze-bgp-conf/bgp/update/nlri/operation
const (
	KWAdd = "add"
	KWDel = "del"
	KWEOR = "eor"
)

// Short forms for API output (compact wire format).
// These are the forms printed by the event formatter.
const (
	ShortNext = "next"
	ShortPref = "pref"
	ShortPath = "path"
	ShortSCom = "s-com"
	ShortLCom = "l-com"
	ShortXCom = "x-com"
	ShortInfo = "info"
	ShortRD   = "rd" // rd is already the short form
)

// aliasToCanonical maps all accepted keyword forms to their canonical (long) name.
// Every keyword that has a short form or alternate spelling is listed here.
// Keywords without aliases (origin, med, label, nlri, etc.) resolve to themselves.
var aliasToCanonical = map[string]string{
	// next-hop aliases.
	ShortNext: KWNextHop,
	KWNextHop: KWNextHop,
	"nhop":    KWNextHop, // legacy, still accepted

	// local-preference aliases.
	ShortPref:         KWLocalPreference,
	KWLocalPreference: KWLocalPreference,

	// as-path aliases.
	ShortPath: KWASPath,
	KWASPath:  KWASPath,

	// community aliases (x-com pattern).
	ShortSCom:         KWCommunity,
	KWCommunity:       KWCommunity,
	"short-community": KWCommunity,

	// large-community aliases.
	ShortLCom:        KWLargeCommunity,
	KWLargeCommunity: KWLargeCommunity,

	// extended-community aliases.
	ShortXCom:           KWExtendedCommunity,
	"e-com":             KWExtendedCommunity, // also accepted
	KWExtendedCommunity: KWExtendedCommunity,

	// path-information aliases.
	ShortInfo:         KWPathInformation,
	KWPathInformation: KWPathInformation,

	// route-distinguisher aliases.
	ShortRD:               KWRD,
	"route-distinguisher": KWRD,
}

// canonicalToShort maps canonical names to their short (API) form.
var canonicalToShort = map[string]string{
	KWNextHop:           ShortNext,
	KWLocalPreference:   ShortPref,
	KWASPath:            ShortPath,
	KWCommunity:         ShortSCom,
	KWLargeCommunity:    ShortLCom,
	KWExtendedCommunity: ShortXCom,
	KWPathInformation:   ShortInfo,
	KWRD:                ShortRD,
}

// ResolveAlias returns the canonical keyword name for any accepted form.
// If the token is not a known alias, returns the token unchanged.
func ResolveAlias(token string) string {
	if canonical, ok := aliasToCanonical[token]; ok {
		return canonical
	}
	return token
}

// shortForm returns the short (API) form of a canonical keyword.
// If no short form exists, returns the canonical name unchanged.
func shortForm(canonical string) string {
	if short, ok := canonicalToShort[canonical]; ok {
		return short
	}
	return canonical
}

// attributeKeywords are keywords that introduce an attribute value in commands
// and act as section boundaries in event parsing.
var attributeKeywords = map[string]bool{
	KWOrigin:            true,
	KWASPath:            true,
	KWMED:               true,
	KWLocalPreference:   true,
	KWAtomicAggregate:   true,
	KWAggregator:        true,
	KWOriginatorID:      true,
	KWClusterList:       true,
	KWCommunity:         true,
	KWLargeCommunity:    true,
	KWExtendedCommunity: true,
	KWAIGP:              true,
	KWNextHop:           true,
}

// topLevelKeywords are all keywords that stop NLRI token collection in event parsing.
// This is the union of attribute keywords plus structural keywords.
var topLevelKeywords = map[string]bool{
	KWOrigin:            true,
	KWASPath:            true,
	KWMED:               true,
	KWLocalPreference:   true,
	KWAtomicAggregate:   true,
	KWAggregator:        true,
	KWOriginatorID:      true,
	KWClusterList:       true,
	KWCommunity:         true,
	KWLargeCommunity:    true,
	KWExtendedCommunity: true,
	KWAIGP:              true,
	KWNextHop:           true,
	KWNLRI:              true,
	KWNLRIError:         true,
	KWSourcePolicyEpoch: true,
	KWSourceReceipt:     true,
	KWPeerOwner:         true,
	KWConnectionID:      true,
}

// isAttributeKeyword returns true if the token is an attribute keyword.
// Resolves aliases internally — accepts both short and long forms.
func isAttributeKeyword(token string) bool {
	return attributeKeywords[ResolveAlias(token)]
}

// IsTopLevelKeyword returns true if the token stops NLRI collection.
// Resolves aliases internally — accepts both short and long forms.
func IsTopLevelKeyword(token string) bool {
	return topLevelKeywords[ResolveAlias(token)]
}

// NLRITypeKeywords are NLRI type keywords that start a new NLRI entry.
// Used for keyword-boundary format: "nlri add prefix <a> prefix <b>".
var NLRITypeKeywords = nlriTypeKeywords()

// evpnRouteTypeKeywords are the EVPN route types, each of which starts an EVPN
// NLRI entry. A configured EVPN row's route-type leaf is written into that
// text, so `./le arch enumeration check` holds the two sets equal.
// enumeration: yang ze-bgp-conf/bgp/update/nlri/payload/evpn/evpn/route-type
var evpnRouteTypeKeywords = [...]string{
	"ethernet-ad",
	"mac-ip",
	"multicast",
	"ethernet-segment",
	"ip-prefix",
}

// nlriTypeKeywords builds NLRITypeKeywords from the keywords of the other
// families and the EVPN route types.
func nlriTypeKeywords() map[string]bool {
	keywords := map[string]bool{
		"prefix":       true,
		"rd":           true,
		"reachability": true,
		"node":         true,
		"link":         true,
		"srv6-sid":     true,
		"flow":         true,
		"flow-vpn":     true,
	}
	for _, keyword := range evpnRouteTypeKeywords {
		keywords[keyword] = true
	}
	return keywords
}
