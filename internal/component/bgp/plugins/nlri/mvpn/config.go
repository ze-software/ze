// Design: docs/architecture/config/syntax.md -- MVPN config route parsing
// RFC: standards/rfc/short/rfc6514.md -- MCAST-VPN NLRI (SAFI 5) + route grouping
// Related: types.go -- MVPN NLRI types

package mvpn

import (
	"errors"
	"net/netip"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
)

// MVPN path attribute wire constants.
const (
	attrCodeNextHop uint8 = 3 // NEXT_HOP, which MVPN never sends.
	attrCodeExtComm uint8 = 16

	flagOptTrans = 0xC0 // EXT_COMMUNITIES.
)

var (
	errMVPNMissingRouteType = errors.New("mvpn nlri requires a route type (shared-join/source-join/source-ad)")
	errMVPNMissingRD        = errors.New("mvpn nlri requires an rd")
)

// parseConfigRoute implements registry.InProcessConfigRouteParser for MVPN.
// It builds the RFC 6514 MCAST-VPN NLRI from the content tokens and assembles
// the generic path attributes from the pre-parsed attribute block. MVPN sets
// Group=true so the reactor packs same-attribute routes into one UPDATE.
func parseConfigRoute(req registry.ConfigRouteRequest) (registry.PluginRoute, error) {
	fields, err := parseMVPNFields(req.Content, req.IsIPv6)
	if err != nil {
		return registry.PluginRoute{}, err
	}

	nlri, err := mvpnNLRI(fields.routeType, fields.rd, fields.sourceAS, fields.source, fields.group)
	if err != nil {
		return registry.PluginRoute{}, err
	}

	var attrs []registry.PluginRouteAttr

	// No NEXT_HOP (code 3): the next hop rides in MP_REACH_NLRI alone.
	// RFC 4760 Section 3: "An UPDATE message that carries no NLRI, other than the
	// one encoded in the MP_REACH_NLRI attribute, SHOULD NOT carry the NEXT_HOP
	// attribute."
	// EXTENDED_COMMUNITIES (code 16): config order, unsorted (MVPN convention).
	if len(req.ExtCommunity) > 0 {
		attrs = append(attrs, registry.PluginRouteAttr{Code: attrCodeExtComm, Flags: flagOptTrans, Value: req.ExtCommunity})
	}

	return registry.PluginRoute{
		IsIPv6:  req.IsIPv6,
		NLRI:    nlri,
		NextHop: req.NextHop,
		Attrs:   attrs,
		Group:   true,
	}, nil
}

var errMVPNNLRITooLong = errors.New("mvpn nlri data exceeds the 255-byte RFC 6514 Length field")

// mvpnNLRI builds an RFC 6514 MCAST-VPN NLRI: RouteType(1) Length(1) Data, where
// Data = RD(8) [+ Source-AS(4) for join types 6/7] + Source(addr) + Group(addr).
// The Length field is a single octet, so the data is rejected if it exceeds 255
// bytes (route types 5/6/7 max out at 46 today; the guard protects future types).
func mvpnNLRI(routeType byte, rd [8]byte, sourceAS uint32, source, group netip.Addr) ([]byte, error) {
	data := make([]byte, 0, 8+4+17+17)
	data = append(data, rd[:]...)
	if routeType == 6 || routeType == 7 {
		data = append(data, byte(sourceAS>>24), byte(sourceAS>>16), byte(sourceAS>>8), byte(sourceAS))
	}
	data = appendMVPNAddr(data, source)
	data = appendMVPNAddr(data, group)

	if len(data) > 255 {
		return nil, errMVPNNLRITooLong
	}

	nlri := make([]byte, 0, 2+len(data))
	nlri = append(nlri, routeType, byte(len(data)))
	nlri = append(nlri, data...)
	return nlri, nil
}

// appendMVPNAddr appends a prefix-length + address pair (RFC 6514 Section 4):
// length is 32 for IPv4, 128 for IPv6.
func appendMVPNAddr(buf []byte, addr netip.Addr) []byte {
	if addr.Is4() {
		b := addr.As4()
		buf = append(buf, 32)
		return append(buf, b[:]...)
	}
	b := addr.As16()
	buf = append(buf, 128)
	return append(buf, b[:]...)
}

// validateMVPNTree rejects specifying both source and rp in one MVPN route.
func validateMVPNTree(tree *config.Tree) error {
	_, hasSource := tree.Get("source")
	_, hasRP := tree.Get("rp")
	if hasSource && hasRP {
		return errMVPNSourceRPConflict
	}
	return nil
}

// rdStringToBytes parses an RFC 4364 Route Distinguisher string into its 8-byte
// wire form via nlri.ParseRDString (supporting asplain, RFC 5396 asdot, IPv4,
// and explicit type-prefixed forms).
func rdStringToBytes(s string) ([8]byte, error) {
	parsed, err := nlri.ParseRDString(s)
	if err != nil {
		return [8]byte{}, err
	}
	var rd [8]byte
	parsed.WriteTo(rd[:], 0)
	return rd, nil
}
