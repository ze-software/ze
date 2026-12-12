// Design: docs/architecture/plugin/rib-storage-design.md — attribute formatting for show commands
// Overview: rib.go — RIB plugin core types and event handlers
// Related: rib_commands.go — command handling and JSON responses
// Related: rib_nlri.go — NLRI wire format helpers
// Related: bestpath.go — best-path selection (asPathLength, firstASInPath shared concern)
// Related: rib_pipeline.go — iterator pipeline for show commands
package rib

import (
	"encoding/hex"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/core/bgp/asn"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// asPathList wraps an AS path for lazy JSON marshaling in the notation the
// bgp/as-notation leaf selected.
//
// asplain writes the numbers themselves. That is the array every release
// before the leaf existed answered with, and the array a `| json` consumer
// parses. A dotted notation cannot be a JSON number, so asdot and asdot+ write
// quoted strings instead. An operator who asks to READ 1.10 is asking for the
// text, and it reaches every renderer of the row at once.
type asPathList []uint32

func (ap asPathList) MarshalJSON() ([]byte, error) {
	if len(ap) == 0 {
		return []byte("[]"), nil
	}
	notation := asn.Configured()
	// 11 bytes holds the longest AS number either notation writes, plus a
	// separator and the two quotes a dotted rendering adds.
	buf := make([]byte, 0, len(ap)*14)
	buf = append(buf, '[')
	for i, number := range ap {
		if i > 0 {
			buf = append(buf, ',')
		}
		if notation == asn.NotationPlain {
			buf = asn.Append(buf, number, notation)
			continue
		}
		buf = append(buf, '"')
		buf = asn.Append(buf, number, notation)
		buf = append(buf, '"')
	}
	buf = append(buf, ']')
	return buf, nil
}

// communityList wraps a typed community slice for lazy JSON marshaling.
// MarshalJSON produces a JSON array of quoted strings identical to
// json.Marshal([]string{...}) but without per-element string allocations.
type communityList []attribute.Community

func (cl communityList) MarshalJSON() ([]byte, error) {
	if len(cl) == 0 {
		return []byte("[]"), nil
	}
	buf := make([]byte, 0, len(cl)*12)
	buf = append(buf, '[')
	for i, c := range cl {
		if i > 0 {
			buf = append(buf, ',')
		}
		buf = append(buf, '"')
		buf = c.AppendText(buf)
		buf = append(buf, '"')
	}
	buf = append(buf, ']')
	return buf, nil
}

// largeCommunityList wraps a typed large community slice for lazy JSON marshaling.
type largeCommunityList []attribute.LargeCommunity

func (cl largeCommunityList) MarshalJSON() ([]byte, error) {
	if len(cl) == 0 {
		return []byte("[]"), nil
	}
	buf := make([]byte, 0, len(cl)*20)
	buf = append(buf, '[')
	for i, lc := range cl {
		if i > 0 {
			buf = append(buf, ',')
		}
		buf = append(buf, '"')
		buf = lc.AppendText(buf)
		buf = append(buf, '"')
	}
	buf = append(buf, ']')
	return buf, nil
}

// extCommunityList wraps a typed extended community slice for lazy JSON marshaling.
type extCommunityList []attribute.ExtendedCommunity

func (cl extCommunityList) MarshalJSON() ([]byte, error) {
	if len(cl) == 0 {
		return []byte("[]"), nil
	}
	buf := make([]byte, 0, len(cl)*20)
	buf = append(buf, '[')
	for i, ec := range cl {
		if i > 0 {
			buf = append(buf, ',')
		}
		buf = append(buf, '"')
		buf = hex.AppendEncode(buf, ec[:])
		buf = append(buf, '"')
	}
	buf = append(buf, ']')
	return buf, nil
}

// communityByteList wraps raw community pool bytes for lazy JSON marshaling.
// The byte slice must be a copy of the pool data (not a reference into pool
// storage) because json.Marshal may run after the pool shard lock is released.
type communityByteList []byte

func (cl communityByteList) MarshalJSON() ([]byte, error) {
	n := len(cl) / 4
	if n == 0 {
		return []byte("[]"), nil
	}
	buf := make([]byte, 0, n*12)
	buf = append(buf, '[')
	for i := 0; i+4 <= len(cl); i += 4 {
		if i > 0 {
			buf = append(buf, ',')
		}
		buf = append(buf, '"')
		c := uint32(cl[i])<<24 | uint32(cl[i+1])<<16 | uint32(cl[i+2])<<8 | uint32(cl[i+3])
		buf = attribute.Community(c).AppendText(buf)
		buf = append(buf, '"')
	}
	buf = append(buf, ']')
	return buf, nil
}

// Octets one value takes in the pool bytes of each community attribute.
// RFC 8092 Section 3: "Each BGP Large Community value is encoded as a
// 12-octet quantity". RFC 4360 Section 2: "Each Extended Community is
// encoded as an 8-octet quantity".
const (
	largeCommunityOctets = 12
	extCommunityOctets   = 8
)

// largeCommunityByteList wraps raw LARGE_COMMUNITIES pool bytes for lazy JSON
// marshaling, in the RFC 8092 canonical text largeCommunityList writes for a
// sent route. The byte slice must be a copy of the pool data, for the reason
// communityByteList states. A trailing partial value is not a community and
// is not written.
type largeCommunityByteList []byte

func (cl largeCommunityByteList) MarshalJSON() ([]byte, error) {
	n := len(cl) / largeCommunityOctets
	if n == 0 {
		return []byte("[]"), nil
	}
	buf := make([]byte, 0, n*20)
	buf = append(buf, '[')
	for i := 0; i+largeCommunityOctets <= len(cl); i += largeCommunityOctets {
		if i > 0 {
			buf = append(buf, ',')
		}
		lc := attribute.LargeCommunity{
			GlobalAdmin: poolUint32(cl[i:]),
			LocalData1:  poolUint32(cl[i+4:]),
			LocalData2:  poolUint32(cl[i+8:]),
		}
		buf = append(buf, '"')
		buf = lc.AppendText(buf)
		buf = append(buf, '"')
	}
	buf = append(buf, ']')
	return buf, nil
}

// poolUint32 reads the big-endian 32-bit number data starts with. The caller
// MUST hand it at least four octets.
func poolUint32(data []byte) uint32 {
	return uint32(data[0])<<24 | uint32(data[1])<<16 | uint32(data[2])<<8 | uint32(data[3])
}

// extCommunityByteList wraps raw EXTENDED_COMMUNITIES pool bytes for lazy JSON
// marshaling, in the lower-case hex extCommunityList writes for a sent route.
// The byte slice must be a copy of the pool data, for the reason
// communityByteList states. A trailing partial value is not a community and
// is not written.
type extCommunityByteList []byte

func (cl extCommunityByteList) MarshalJSON() ([]byte, error) {
	n := len(cl) / extCommunityOctets
	if n == 0 {
		return []byte("[]"), nil
	}
	buf := make([]byte, 0, n*20)
	buf = append(buf, '[')
	for i := 0; i+extCommunityOctets <= len(cl); i += extCommunityOctets {
		if i > 0 {
			buf = append(buf, ',')
		}
		buf = append(buf, '"')
		buf = hex.AppendEncode(buf, cl[i:i+extCommunityOctets])
		buf = append(buf, '"')
	}
	buf = append(buf, ']')
	return buf, nil
}

// writeStaleFact writes a stale route's graceful-restart marks onto its row:
// `"stale": true` and `"stale-level": N`, both omitted for a fresh route. The
// stale level is per-route metadata, never a path attribute
// (rib-storage-design.md, "Stale Route Tracking"), so it sits on the route row
// beside the prefix and never inside the row's `attributes` map.
func writeStaleFact(row map[string]any, level uint8) {
	if level <= storage.StaleLevelFresh {
		return
	}
	row[rowKeyStale] = true
	row[rowKeyStaleLevel] = level
}

// enrichRouteMapFromEntry adds path attributes from a pool-based RouteEntry to a route map.
// Only adds attributes that are present (valid handle) — missing attributes are omitted.
// Each attribute value is wrapped with RFC 4271 flag booleans. It writes path
// attributes only: the route's stale marks are metadata (writeStaleFact).
func enrichRouteMapFromEntry(routeMap map[string]any, entry storage.RouteEntry) {
	b := entry.GetBundle()
	if b.HasNextHop() {
		if data, err := pool.NextHop.Get(b.NextHop); err == nil {
			routeMap["next-hop"] = formatNextHop(data)
		}
	}
	// RFC 5549 / RFC 8950: an IPv6 next-hop can only travel in MP_REACH_NLRI,
	// because NEXT_HOP (type 3) is IPv4-only. attrparse.go interns type 3 alone
	// into Bundle.NextHop and routes MP_REACH to OtherAttrs, so the branch above
	// renders nothing for a native IPv6 route or an IPv4 NLRI with an extended
	// next-hop. Recover it from the stored MP_REACH exactly as the forward path
	// does in bestCandidateNextHopAddr (rib_bestchange.go).
	if _, shown := routeMap["next-hop"]; !shown && b.HasOtherAttrs() {
		if addr := extractMPNextHopAddr(b); addr.IsValid() {
			routeMap["next-hop"] = textbuf.StringAddr(addr)
		}
	}
	if b.HasOrigin() {
		if data, err := pool.Origin.Get(b.Origin); err == nil {
			if origin := formatOrigin(data); origin != "" {
				routeMap["origin"] = attrWithFlags(origin, attribute.FlagTransitive)
			}
		}
	}
	if entry.HasASPath() {
		if data, err := pool.ASPath.Get(entry.ASPath); err == nil {
			if asPath := formatASPath(data); asPath != nil {
				routeMap["as-path"] = attrWithFlags(asPathList(asPath), attribute.FlagTransitive)
			}
		}
	}
	if b.HasMED() {
		if data, err := pool.MED.Get(b.MED); err == nil {
			if v, ok := formatUint32Attr(data); ok {
				routeMap["med"] = attrWithFlags(v, attribute.FlagOptional)
			}
		}
	}
	if b.HasLocalPref() {
		if data, err := pool.LocalPref.Get(b.LocalPref); err == nil {
			if v, ok := formatUint32Attr(data); ok {
				routeMap["local-preference"] = attrWithFlags(v, attribute.FlagTransitive)
			}
		}
	}
	if b.HasCommunities() {
		if data, err := pool.Communities.Get(b.Communities); err == nil {
			if len(data) >= 4 && len(data)%4 == 0 {
				cp := make([]byte, len(data))
				copy(cp, data)
				routeMap["community"] = attrWithFlags(communityByteList(cp), attribute.FlagOptional|attribute.FlagTransitive)
			}
		}
	}
	// A received route shows its large and extended communities under the
	// keys and in the text a sent route shows them (enrichRouteMapFromRoute).
	// The row left them out, so a stored route's communities reached no
	// reader, and `| match` had to read the pool behind the row to find one.
	if b.LargeCommunities.IsValid() {
		if data, err := pool.LargeCommunities.Get(b.LargeCommunities); err == nil {
			if len(data) >= largeCommunityOctets {
				cp := make([]byte, len(data))
				copy(cp, data)
				routeMap["large-community"] = attrWithFlags(largeCommunityByteList(cp), attribute.FlagOptional|attribute.FlagTransitive)
			}
		}
	}
	if b.ExtCommunities.IsValid() {
		if data, err := pool.ExtCommunities.Get(b.ExtCommunities); err == nil {
			if len(data) >= extCommunityOctets {
				cp := make([]byte, len(data))
				copy(cp, data)
				routeMap["extended-community"] = attrWithFlags(extCommunityByteList(cp), attribute.FlagOptional|attribute.FlagTransitive)
			}
		}
	}
}

// enrichRouteMapFromRoute adds path attributes from a Route (Adj-RIB-Out) to a route map.
// Only non-empty/non-nil attributes are added. Each value is wrapped with RFC 4271 flags.
func enrichRouteMapFromRoute(routeMap map[string]any, rt *Route) {
	if rt.Origin != nil {
		if s := rt.Origin.LowerString(); s != "" {
			routeMap["origin"] = attrWithFlags(s, attribute.FlagTransitive)
		}
	}
	if len(rt.ASPath) > 0 {
		routeMap["as-path"] = attrWithFlags(asPathList(rt.ASPath), attribute.FlagTransitive)
	}
	if rt.MED != nil {
		routeMap["med"] = attrWithFlags(*rt.MED, attribute.FlagOptional)
	}
	if rt.LocalPreference != nil {
		routeMap["local-preference"] = attrWithFlags(*rt.LocalPreference, attribute.FlagTransitive)
	}
	if len(rt.Communities) > 0 {
		routeMap["community"] = attrWithFlags(communityList(rt.Communities), attribute.FlagOptional|attribute.FlagTransitive)
	}
	if len(rt.LargeCommunities) > 0 {
		routeMap["large-community"] = attrWithFlags(largeCommunityList(rt.LargeCommunities), attribute.FlagOptional|attribute.FlagTransitive)
	}
	if len(rt.ExtendedCommunities) > 0 {
		routeMap["extended-community"] = attrWithFlags(extCommunityList(rt.ExtendedCommunities), attribute.FlagOptional|attribute.FlagTransitive)
	}
}

// attrWithFlags wraps an attribute value with RFC 4271 flag booleans.
func attrWithFlags(value any, flags attribute.AttributeFlags) map[string]any {
	return map[string]any{
		"value":      value,
		"optional":   flags.IsOptional(),
		"transitive": flags.IsTransitive(),
		"partial":    flags.IsPartial(),
	}
}

// formatOrigin converts raw ORIGIN pool bytes to RFC 4271 name.
// ORIGIN is 1 byte: 0=IGP, 1=EGP, 2=INCOMPLETE. The names come from the
// attribute package, which holds the one spelling of them.
func formatOrigin(data []byte) string {
	if len(data) == 0 {
		return ""
	}
	if name := attribute.Origin(data[0]).LowerString(); name != "" {
		return name
	}
	var b textbuf.Buffer
	return b.Reset().Str("unknown(").Uint8(data[0]).Byte(')').String()
}

// formatASPath converts raw AS_PATH pool bytes to a flat ASN slice.
// RFC 4271 Section 4.3b: segments are [type(1)][count(1)][ASN(4)*count].
// AS_SEQUENCE (type 2) and AS_SET (type 1) are both flattened.
func formatASPath(data []byte) []uint32 {
	if len(data) == 0 {
		return nil
	}
	var result []uint32
	offset := 0
	for offset+2 <= len(data) {
		// segType := data[offset] — not needed for flat list
		count := int(data[offset+1])
		offset += 2
		for range count {
			if offset+4 > len(data) {
				return nil // truncated data — don't return partial results
			}
			asn := uint32(data[offset])<<24 | uint32(data[offset+1])<<16 |
				uint32(data[offset+2])<<8 | uint32(data[offset+3])
			result = append(result, asn)
			offset += 4
		}
	}
	return result
}

// formatUint32Attr converts 4 big-endian bytes to uint32.
// Used for MED (type 4) and LOCAL_PREF (type 5).
func formatUint32Attr(data []byte) (uint32, bool) {
	if len(data) < 4 {
		return 0, false
	}
	v := uint32(data[0])<<24 | uint32(data[1])<<16 | uint32(data[2])<<8 | uint32(data[3])
	return v, true
}

// formatCommunities converts raw COMMUNITIES pool bytes to display strings.
// RFC 1997: each community is 4 bytes. Uses attribute.Community.String()
// which resolves well-known names (no-export, no-advertise, etc.).
func formatCommunities(data []byte) []string {
	if len(data) == 0 || len(data)%4 != 0 {
		return nil
	}
	result := make([]string, 0, len(data)/4)
	for i := 0; i+4 <= len(data); i += 4 {
		c := attribute.CommunityFrom4([4]byte(data[i : i+4]))
		result = append(result, c.String())
	}
	return result
}
