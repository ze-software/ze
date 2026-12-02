// Design: docs/architecture/wire/nlri.md — VPN NLRI plugin
// RFC: standards/rfc/short/rfc4364.md

package vpn

import (
	"errors"
	"fmt"
	"strings"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/route"
)

var errMissingRouteCommand = errors.New("missing route command")

// EncodeRoute encodes an L3VPN (mpls-vpn) route command into UPDATE body bytes and NLRI bytes.
// This implements the InProcessRouteEncoder signature for the plugin registry.
func EncodeRoute(routeCmd, family string, localAS uint32, isIBGP, asn4, addPath bool) ([]byte, []byte, error) {
	isIPv6 := strings.HasPrefix(family, "ipv6/")
	ub := message.GetUpdateBuilder(localAS, isIBGP, asn4, addPath)
	defer message.PutUpdateBuilder(ub)

	// Parse route command - expects "<prefix> rd <rd> next-hop <addr> label <label> [attributes...]"
	args := strings.Fields(routeCmd)
	if len(args) < 1 {
		return nil, nil, errMissingRouteCommand
	}

	// Parse using API parser
	parsed, err := route.ParseL3VPNAttributes(args)
	if err != nil {
		return nil, nil, fmt.Errorf("parse error: %w", err)
	}

	// Parse RD once for both NLRI and params
	var rd RouteDistinguisher
	if parsed.RD != "" {
		rd, err = ParseRDString(parsed.RD)
		if err != nil {
			return nil, nil, fmt.Errorf("invalid RD: %w", err)
		}
	}

	// Convert L3VPNRoute to VPNParams (pass pre-parsed RD)
	params := l3vpnRouteToVPNParams(parsed, rd)

	// Build UPDATE
	update := ub.BuildVPN(&params)

	// Pack UPDATE body using PackTo
	updateBody := message.PackTo(update, nil)

	// Build NLRI for -n flag
	var fam Family
	if isIPv6 {
		fam = IPv6VPN
	} else {
		fam = IPv4VPN
	}
	var label uint32
	if len(parsed.Labels) > 0 {
		label = parsed.Labels[0]
	}
	// nlriBytes never carries a Path Identifier: VPN.Bytes writes the payload
	// alone (Length, labels, RD, prefix) whatever addPath holds. addPath is
	// recorded on the NLRI for callers that ask it, and the UPDATE body above
	// is where BuildVPN writes the Path Identifier when ADD-PATH is negotiated
	// (RFC 7911 Section 3).
	vpnNLRI := NewVPN(fam, rd, []uint32{label}, parsed.Prefix, 0, addPath)
	nlriBytes := vpnNLRI.Bytes()

	return updateBody, nlriBytes, nil
}

// l3vpnRouteToVPNParams converts L3VPNRoute to VPNParams.
// Takes pre-parsed RD to avoid double parsing.
func l3vpnRouteToVPNParams(r bgptypes.L3VPNRoute, rd RouteDistinguisher) message.VPNParams {
	attrs := message.ExtractAttrsFromWire(r.Wire)

	p := message.VPNParams{
		Prefix:             r.Prefix,
		NextHop:            r.NextHop,
		Origin:             attrs.Origin,
		LocalPreference:    attrs.LocalPreference,
		HasLocalPreference: attrs.HasLocalPreference,
		MED:                attrs.MED,
		HasMED:             attrs.HasMED,
		ASPath:             attrs.ASPath,
		Communities:        attrs.Communities,
		LargeCommunities:   attrs.LargeCommunities,
		ExtCommunityBytes:  attrs.ExtCommunityBytes,
	}

	// Use pre-parsed RD
	rdBytes := rd.Bytes()
	copy(p.RDBytes[:], rdBytes)

	// Labels (copy from route)
	p.Labels = r.Labels

	return p
}
