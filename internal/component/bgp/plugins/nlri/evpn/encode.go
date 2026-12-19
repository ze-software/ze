// Design: docs/architecture/wire/nlri-evpn.md — EVPN NLRI plugin
// RFC: standards/rfc/short/rfc7432.md

package evpn

import (
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/bgp/message"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
)

var (
	errMissingEvpnRouteType      = errors.New("missing EVPN route type")
	errMissingRouteType          = errors.New("missing route type")
	errMissingRouteDistinguisher = errors.New("missing route-distinguisher")
	errMissingMacAddress         = errors.New("missing mac address")
	errMissingPrefix             = errors.New("missing prefix")
)

// fieldRedundancyMode names the route keyword that states the multihoming mode
// an Ethernet A-D per ES route signals. It is an encode keyword only: the
// decoded JSON reports the ESI Label community, not the operator's intent.
const fieldRedundancyMode = "redundancy-mode"

// routeIntent holds what the operator asked a route to signal, beside the
// fields it carries: the keywords that are checked against the route's bytes
// rather than written into them.
type routeIntent struct {
	// redundancyMode is the mode an Ethernet A-D per ES route's ESI Label signals.
	redundancyMode message.EVPNRedundancyMode
	// overlayIndex is the Overlay Index an IP Prefix route carries.
	overlayIndex overlayIndex
}

// EncodeRoute encodes an EVPN route command into UPDATE body bytes and NLRI bytes.
// This implements the InProcessRouteEncoder signature for the plugin registry.
func EncodeRoute(routeCmd, _ string, localAS uint32, isIBGP, asn4, addPath bool) ([]byte, []byte, error) {
	ub := message.GetUpdateBuilder(localAS, isIBGP, asn4, addPath)
	defer message.PutUpdateBuilder(ub)

	// Parse route command - expects "mac-ip|ip-prefix|... <args>"
	args := strings.Fields(routeCmd)
	if len(args) < 1 {
		return nil, nil, errMissingEvpnRouteType
	}

	// Parse using L2VPN argument parser
	parsed, intent, err := parseL2VPNArgs(args)
	if err != nil {
		return nil, nil, fmt.Errorf("parse error: %w", err)
	}

	// Convert L2VPNRoute to EVPNParams (builds NLRI bytes internally)
	params, err := l2vpnRouteToEVPNParams(parsed, intent)
	if err != nil {
		return nil, nil, fmt.Errorf("conversion error: %w", err)
	}

	// Build UPDATE
	update, err := ub.BuildEVPN(params)
	if err != nil {
		return nil, nil, err
	}

	// Pack UPDATE body using PackTo
	updateBody := message.PackTo(update, nil)

	// NLRI bytes are pre-built in params
	return updateBody, params.NLRI, nil
}

// l2vpnRouteToEVPNParams converts L2VPNRoute to EVPNParams.
// Builds EVPN NLRI bytes internally using NewEVPNType*().
//
//nolint:goconst // String literals are clearer for route type matching.
func l2vpnRouteToEVPNParams(r bgptypes.L2VPNRoute, intent routeIntent) (message.EVPNParams, error) {
	p := message.EVPNParams{
		NextHop:           r.NextHop,
		Origin:            attribute.OriginIGP,
		ExtCommunityBytes: r.ExtCommunityBytes,
		RedundancyMode:    intent.redundancyMode,
	}
	if intent.overlayIndex != overlayIndexUnspecified {
		// The Overlay Index belongs to the IP Prefix route alone (RFC 9136 Section 3.2).
		if r.RouteType != RouteNameIPPrefix {
			return p, errors.New("overlay-index applies only to an ip-prefix route; remove it")
		}
	}
	if intent.redundancyMode != message.EVPNRedundancyUnspecified {
		// The ESI Label, and so the mode it signals, belongs to the Ethernet
		// A-D per ES route alone (RFC 7432 Section 8.2.1).
		if r.RouteType != "ethernet-ad" {
			return p, errors.New("redundancy-mode applies only to an Ethernet A-D per ES route; " +
				"remove it, or originate ethernet-ad with etag 4294967295")
		}
		if r.EthernetTag != 0xffffffff {
			return p, errors.New("redundancy-mode applies only to an Ethernet A-D per ES route, " +
				"whose Ethernet Tag is MAX-ET; set etag 4294967295, or remove redundancy-mode")
		}
	}
	if r.Label1 > 0xfffff {
		return p, errors.New("EVPN label exceeds 20 bits")
	}
	if r.Label2 > 0xfffff {
		return p, errors.New("EVPN second label exceeds 20 bits")
	}

	// Parse RD
	var rd RouteDistinguisher
	if r.RD != "" {
		var err error
		rd, err = ParseRDString(r.RD)
		if err != nil {
			return p, fmt.Errorf("invalid RD: %w", err)
		}
	}

	// Parse ESI
	esi, err := parseESIString(r.ESI)
	if err != nil {
		return p, fmt.Errorf("invalid ESI: %w", err)
	}
	esiArr := [10]byte(esi)

	// Build EVPN NLRI based on route type
	var evpnNLRI EVPN
	switch r.RouteType {
	case "ethernet-ad":
		// RFC 7432 Section 7.1 carries one label even when its value is zero.
		evpnNLRI = NewEVPNType1(rd, esiArr, r.EthernetTag, r.Label1)
	case "mac-ip":
		mac, macErr := parseMAC(r.MAC)
		if macErr != nil {
			return p, fmt.Errorf("invalid MAC: %w", macErr)
		}
		labels := []uint32{r.Label1}
		if r.Label2 != 0 {
			labels = append(labels, r.Label2)
		}
		evpnNLRI = NewEVPNType2(rd, esiArr, r.EthernetTag, mac, r.IP, labels)
	case "multicast":
		originator := r.IP
		if !originator.IsValid() {
			originator = r.NextHop
		}
		if !originator.IsValid() {
			return p, errors.New("multicast route requires an originating router IP")
		}
		evpnNLRI = NewEVPNType3(rd, r.EthernetTag, originator)
	case RouteNameEthernetSegment:
		originator := r.IP
		if !originator.IsValid() {
			originator = r.NextHop
		}
		if !originator.IsValid() {
			return p, errors.New("an Ethernet Segment route requires an originating router IP")
		}
		evpnNLRI = NewEVPNType4(rd, esiArr, originator)
	case RouteNameIPPrefix:
		if !r.Prefix.IsValid() {
			return p, errMissingPrefix
		}
		if r.Gateway.IsValid() {
			if r.Gateway.Is4() != r.Prefix.Addr().Is4() {
				return p, errors.New("EVPN gateway and prefix address families differ")
			}
		}
		// RFC 9136 Section 3.1
		if err := checkOverlayIndex(intent.overlayIndex, esiArr, r.Gateway); err != nil {
			return p, err
		}
		// RFC 9136 Section 3 carries a fixed label field, including zero.
		evpnNLRI = newEVPNType5(rd, esiArr, r.EthernetTag, r.Prefix.Masked(), r.Gateway, []uint32{r.Label1})
	default:
		return p, fmt.Errorf("unknown EVPN route type: %s", r.RouteType)
	}

	p.NLRI = evpnNLRI.Bytes()
	return p, nil
}

// parseMAC parses a MAC address string like "00:11:22:33:44:55".
func parseMAC(s string) ([6]byte, error) {
	var mac [6]byte
	if s == "" {
		return mac, nil
	}

	// Handle different separators
	s = strings.ReplaceAll(s, "-", ":")
	parts := strings.Split(s, ":")
	if len(parts) != 6 {
		return mac, fmt.Errorf("invalid MAC format: %s", s)
	}

	for i, p := range parts {
		b, err := strconv.ParseUint(p, 16, 8)
		if err != nil {
			return mac, fmt.Errorf("invalid MAC byte: %s", p)
		}
		mac[i] = byte(b)
	}

	return mac, nil
}

// routeTypeName maps compact config and encoder spellings to the same EVPN type.
func routeTypeName(word string) (string, error) {
	routeType := strings.ToLower(word)
	switch routeType {
	case "mac-ip", "macip", routeTypeToken2:
		return "mac-ip", nil
	case RouteNameIPPrefix, "ipprefix", routeTypeToken5:
		return RouteNameIPPrefix, nil
	case "multicast", RouteNameInclusiveMulticast, routeTypeToken3:
		return "multicast", nil
	case RouteNameEthernetSegment, "es", routeTypeToken4:
		return RouteNameEthernetSegment, nil
	case "ethernet-ad", "ead", routeTypeToken1:
		return "ethernet-ad", nil
	default:
		return "", fmt.Errorf("invalid route type: %s", routeType)
	}
}

// parseL2VPNArgs parses L2VPN/EVPN command arguments for encode command.
//
//nolint:goconst // String literals are clearer for route type parsing
func parseL2VPNArgs(args []string) (bgptypes.L2VPNRoute, routeIntent, error) {
	var route bgptypes.L2VPNRoute
	var intent routeIntent

	if len(args) < 1 {
		return route, intent, errMissingRouteType
	}
	if len(args)%2 == 0 {
		return route, intent, fmt.Errorf("missing value for %s", args[len(args)-1])
	}

	routeType, typeErr := routeTypeName(args[0])
	if typeErr != nil {
		return route, intent, typeErr
	}
	route.RouteType = routeType

	// Parse remaining key-value pairs
	for i := 1; i < len(args)-1; i += 2 {
		key := strings.ToLower(args[i])
		value := args[i+1]

		switch key {
		case fieldRD:
			route.RD = value
		case fieldESI:
			route.ESI = value
		case fieldEthernetTag, "etag":
			n, err := strconv.ParseUint(value, 10, 32)
			if err != nil {
				return route, intent, fmt.Errorf("invalid ethernet-tag: %s", value)
			}
			route.EthernetTag = uint32(n)
		case fieldMAC:
			route.MAC = value
		case fieldIP:
			ip, err := netip.ParseAddr(value)
			if err != nil {
				return route, intent, fmt.Errorf("invalid ip: %s", value)
			}
			route.IP = ip
		case fieldPrefix:
			prefix, err := netip.ParsePrefix(value)
			if err != nil {
				return route, intent, fmt.Errorf("invalid prefix: %s", value)
			}
			route.Prefix = prefix
		case fieldGateway, "gw":
			gw, err := netip.ParseAddr(value)
			if err != nil {
				return route, intent, fmt.Errorf("invalid gateway: %s", value)
			}
			route.Gateway = gw
		case fieldLabel, "label1":
			n, err := strconv.ParseUint(value, 10, 32)
			if err != nil {
				return route, intent, fmt.Errorf("invalid label: %s", value)
			}
			route.Label1 = uint32(n)
		case "label2":
			if route.RouteType != "mac-ip" {
				return route, intent, errors.New("only MAC/IP advertisements carry a second label")
			}
			n, err := strconv.ParseUint(value, 10, 32)
			if err != nil {
				return route, intent, fmt.Errorf("invalid label2: %s", value)
			}
			route.Label2 = uint32(n)
		case "extended-community":
			var ec attribute.ExtendedCommunity
			var err error
			if strings.HasPrefix(value, "0x") || strings.HasPrefix(value, "0X") {
				ec, err = attribute.ParseExtendedCommunityHex(value)
			} else {
				ec, err = attribute.ParseSingleExtCommunity(value)
			}
			if err != nil {
				return route, intent, err
			}
			route.ExtCommunityBytes = append(route.ExtCommunityBytes, ec[:]...)
		case fieldRedundancyMode:
			switch strings.ToLower(value) {
			case "all-active":
				intent.redundancyMode = message.EVPNRedundancyAllActive
			case "single-active":
				intent.redundancyMode = message.EVPNRedundancySingleActive
			default:
				return route, intent, fmt.Errorf("invalid redundancy-mode %q: use all-active or single-active", value)
			}
		case fieldOverlayIndex:
			index, err := parseOverlayIndex(value)
			if err != nil {
				return route, intent, err
			}
			intent.overlayIndex = index
		case "next-hop":
			nh, err := netip.ParseAddr(value)
			if err != nil {
				return route, intent, fmt.Errorf("invalid next-hop: %s", value)
			}
			route.NextHop = nh

		default:
			return route, intent, fmt.Errorf("unknown l2vpn keyword: %s", key)
		}
	}

	// Validate required fields based on route type
	if route.RD == "" {
		return route, intent, errMissingRouteDistinguisher
	}

	if route.RouteType == "mac-ip" && route.MAC == "" {
		return route, intent, errMissingMacAddress
	}

	if route.RouteType == RouteNameIPPrefix && !route.Prefix.IsValid() {
		return route, intent, errMissingPrefix
	}

	return route, intent, nil
}
