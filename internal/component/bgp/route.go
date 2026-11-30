// Design: docs/architecture/plugin/rib-storage-design.md — BGP route types for plugins
// Related: event.go — event parsing and family operations
// Related: format.go — route command formatting
// Related: nlri.go — NLRI value parsing
//
// Package bgp provides common BGP domain types used by multiple BGP plugins
// (bgp-rib, bgp-adj-rib-in, bgp-watchdog, and future plugins).
//
// RFC 7911: ADD-PATH path-id is included in route keys when present.
// Multiple paths to the same prefix with different path-ids are stored separately.
package bgp

import (
	"encoding/hex"
	"time"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// Route represents a stored route with full path attributes.
// RFC 7911: PathID is included when ADD-PATH is negotiated.
type Route struct {
	MsgID             uint64        `json:"msg-id,omitempty"`
	SourcePolicyEpoch uint64        `json:"source-policy-epoch,omitempty"`
	Family            family.Family `json:"family"`
	Prefix            string        `json:"prefix"`
	PathID            uint32        `json:"path-id,omitempty"`  // RFC 7911: ADD-PATH path identifier
	AddPath           bool          `json:"add-path,omitempty"` // Distinguishes ADD-PATH identifier zero from no identifier.
	NextHop           string        `json:"next-hop"`
	Timestamp         time.Time     `json:"timestamp,omitzero"`

	// Path attributes for full route resend.
	Origin              *attribute.Origin             `json:"origin,omitempty"`
	ASPath              []uint32                      `json:"as-path,omitempty"`
	MED                 *uint32                       `json:"med,omitempty"`
	LocalPreference     *uint32                       `json:"local-preference,omitempty"`
	Communities         []attribute.Community         `json:"communities,omitempty"`
	LargeCommunities    []attribute.LargeCommunity    `json:"large-communities,omitempty"`
	ExtendedCommunities []attribute.ExtendedCommunity `json:"extended-communities,omitempty"`

	// RawAttrs is the hex-encoded path attributes from format=full sent events.
	// When non-empty, FormatAnnounceCommand uses "update hex attr set <hex>" format
	// instead of per-field text format. This preserves ALL transitive attributes
	// (including OTC, unknown attributes) through RIB replay.
	RawAttrs string `json:"raw-attrs,omitempty"`

	// RawNLRI is one hex-encoded native NLRI, including its path identifier when
	// AddPath is true. Opaque families use this for lossless replay and display.
	RawNLRI string `json:"raw-nlri,omitempty"`

	// Meta carries route-level metadata through the RIB for egress filtering on replay.
	// Set by handleSent from ReceivedUpdate.Meta (e.g., "src-role" for OTC suppression).
	// When the RIB replays routes through ForwardUpdate, egress filters read this.
	Meta map[string]any `json:"meta,omitempty"`

	// SourcePeer is the address of the peer that originally sent this route.
	// Set in ribOut entries to scope GR/LLGR stale propagation to the restarting peer.
	SourcePeer string `json:"source-peer,omitempty"`

	// StaleLevel tracks LLGR stale status for ribOut routes.
	// 0 = fresh, 1 = GR stale, 2 = LLGR stale (depreference threshold).
	// Set by markStaleCommand when propagating stale to ribOut.
	// Used by sendRoutes to carry meta["stale"] through ForwardUpdate to egress filters.
	StaleLevel uint8 `json:"stale-level,omitempty"`

	// PrePolicy is the export input of the held advertisement a replay of this
	// route restates, and PrePolicyMeta the registered policy metadata that
	// input carried. bgp-rib sets them on a route it is about to replay, from
	// the Adj-RIB-Out entry, with the input's bytes materialized
	// (AttributesDistinct true). The zero value records no input. Neither is
	// part of the displayed route.
	PrePolicy     wireu.PrePolicyInput `json:"-"`
	PrePolicyMeta map[string]any       `json:"-"`

	// ReplaySource names the received revision a forward-rail input restates
	// (PrePolicy.Rail is wireu.PrePolicyRailForward), from the same Adj-RIB-Out
	// entry. The zero value names none. It is not part of the displayed route.
	ReplaySource bgptypes.ReplaySource `json:"-"`

	// VPN fields — used by watchdog and future VPN route replay.
	RD     string   `json:"rd,omitempty"`     // Route Distinguisher ("ASN:NN" or "IP:NN")
	Labels []uint32 `json:"labels,omitempty"` // MPLS label stack
}

// RouteKey creates a unique key for a route.
// RFC 7911: When ADD-PATH is negotiated, path-id is part of the key. hasPathID
// is that negotiation (Route.AddPath); identifier 0 is part of the key too.
func RouteKey(family, prefix string, pathID uint32, hasPathID bool) string {
	if !hasPathID {
		var tb textbuf.Buffer
		return tb.Str(family).Byte(':').Str(prefix).String()
	}
	b := textbuf.Get()
	defer b.Release()
	return b.Str(family).Byte(':').Str(prefix).Byte(':').Int(int64(pathID)).String()
}

// ParseCommunityStrings converts string-form communities ("ASN:Value") to typed values.
// Invalid entries are silently dropped (source is trusted JSON from ze-bgp).
func ParseCommunityStrings(ss []string) []attribute.Community {
	if len(ss) == 0 {
		return nil
	}
	result := make([]attribute.Community, 0, len(ss))
	for _, s := range ss {
		v, err := attribute.ParseCommunity(s)
		if err == nil {
			result = append(result, attribute.Community(v))
		}
	}
	return result
}

// ParseLargeCommunityStrings converts string-form large communities ("GA:LD1:LD2") to typed values.
func ParseLargeCommunityStrings(ss []string) []attribute.LargeCommunity {
	if len(ss) == 0 {
		return nil
	}
	result := make([]attribute.LargeCommunity, 0, len(ss))
	for _, s := range ss {
		lc, err := attribute.ParseLargeCommunity(s)
		if err == nil {
			result = append(result, lc)
		}
	}
	return result
}

// ParseExtCommunityStrings converts hex-encoded extended community strings to typed values.
func ParseExtCommunityStrings(ss []string) []attribute.ExtendedCommunity {
	if len(ss) == 0 {
		return nil
	}
	result := make([]attribute.ExtendedCommunity, 0, len(ss))
	for _, s := range ss {
		// Two spellings reach here and both are legitimate. A JSON event carries
		// whatever appendExtCommunitiesJSON wrote, which since 2fe792839 is the
		// NAMED form AppendDecoded renders (target:65000:1); older producers and
		// the raw attr-16 fallback carry 16 hex characters. Reading only hex
		// dropped every named string in silence, which left the ribOut path
		// packing an empty EXTENDED_COMMUNITIES attribute.
		if raw, err := hex.DecodeString(s); err == nil && len(raw) == 8 {
			var ec attribute.ExtendedCommunity
			copy(ec[:], raw)
			result = append(result, ec)
			continue
		}
		if ec, err := attribute.ParseSingleExtCommunity(s); err == nil {
			result = append(result, ec)
		}
	}
	return result
}
