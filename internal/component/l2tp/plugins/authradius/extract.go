// Design: docs/architecture/l2tp/bng-1-radius-attributes.md -- RADIUS attribute extraction
// Related: handler.go -- doRADIUS calls extractAuthMetadata on Access-Accept
// Related: attribute_length.go -- refuseForAttributeLength, which judges the lengths first

package l2tpauthradius

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/l2tp"
	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
	"github.com/ze-software/ze/internal/component/radius"
	"github.com/ze-software/ze/internal/component/traffic"
	coreCos "github.com/ze-software/ze/internal/core/cos"
	"github.com/ze-software/ze/internal/core/report"
	coreshaper "github.com/ze-software/ze/internal/core/shaper"
)

// extractAuthMetadata extracts subscriber profile attributes from a
// RADIUS Access-Accept response. Returns nil when no profile
// attributes are present.
//
// RFC 2865 Section 5.8: Framed-IP-Address is 4 octets, network order.
// RFC 2865 Section 5.9: Framed-IP-Netmask is 4 octets, network order.
// RFC 2865 Section 5.11: Filter-Id is a UTF-8 string.
// RFC 2865 Section 5.12: Framed-MTU is 4 octets, network order (extractFramedMTU).
// RFC 2865 Section 5.27: Session-Timeout is 4 octets, network order.
// RFC 2865 Section 5.28: Idle-Timeout is 4 octets, network order.
// RFC 2869 Section 5.16: Acct-Interim-Interval is 4 octets, network order.
// RFC 2865 Section 5.25: Class is one or more octets, kept unread (extractClass).
// Framed-Pool (type 88) is a UTF-8 string.
//
// subscriber names the subscriber the Access-Accept authorizes; a framed
// route Ze skips is reported under it (appendFramedRoutes).
func extractAuthMetadata(resp *radius.Packet, subscriber string) *l2tp.AuthMetadata {
	var meta l2tp.AuthMetadata
	var found bool

	if raw := resp.FindAttr(radius.AttrFramedIPAddress); len(raw) == 4 {
		addr := netip.AddrFrom4([4]byte(raw))
		switch addr {
		case framedIPUserSelects:
			// RFC 2865 Section 5.8: "The value 0xFFFFFFFF indicates that the NAS
			// Should allow the user to select an address (e.g. Negotiated)."
			// FramedIP stays unset so RFC 2866 Section 4.1 accounting reports
			// the actual IPCP-negotiated address, never 255.255.255.255.
			meta.FramedIPNegotiated = true
			found = true
		case framedIPNASSelects:
			// RFC 2865 Section 5.8: "The value 0xFFFFFFFE indicates that the NAS
			// should select an address for the user (e.g. Assigned from a pool of
			// addresses kept by the NAS)." It names no address, so FramedIP stays
			// unset and the pool chooses. RFC 2866 Section 4.1 then requires the
			// Accounting-Request to "contain the actual IP address assigned", which
			// the pinned 255.255.255.254 would have replaced.
		default:
			if isValidSubscriberIP(addr) {
				meta.FramedIP = addr
				found = true
			}
		}
	}

	if raw := resp.FindAttr(radius.AttrFramedIPNetmask); len(raw) == 4 {
		meta.FramedNetmask = net.IPv4Mask(raw[0], raw[1], raw[2], raw[3])
		found = true
	}

	// RFC 2865 Section 5.12: Framed-MTU, the IP MTU for the subscriber's
	// interface (extractFramedMTU).
	if mtu, ok := extractFramedMTU(resp, subscriber); ok {
		meta.FramedMTU = mtu
		found = true
	}

	// RFC 2865: attribute value max is 253 bytes; cap defensively.
	if raw := resp.FindAttr(radius.AttrFramedPool); len(raw) > 0 && len(raw) <= 253 {
		meta.FramedPool = string(raw)
		found = true
	}

	if raw := resp.FindAttr(radius.AttrSessionTimeout); len(raw) == 4 {
		meta.SessionTimeout = binary.BigEndian.Uint32(raw)
		found = true
	}

	if raw := resp.FindAttr(radius.AttrIdleTimeout); len(raw) == 4 {
		meta.IdleTimeout = binary.BigEndian.Uint32(raw)
		found = true
	}

	var hasFilterRate bool
	var rateSources int
	for _, raw := range resp.FindAllAttr(radius.AttrFilterID) {
		if len(raw) == 0 || len(raw) > 253 {
			continue
		}
		s := string(raw)
		if name, ok := coreCos.ParseFilterID(s); ok {
			if meta.CoSProfile == "" {
				meta.CoSProfile = name
			}
			found = true
			continue
		}
		if name, ok := coreshaper.ParseFilterID(s); ok {
			if meta.ShaperPolicy != "" {
				meta.RateRefusal = "Access-Accept contains multiple shaper: Filter-Id attributes"
			}
			meta.ShaperPolicy = name
			rateSources++
			found = true
			continue
		}
		if down, up, ok := traffic.ParseFilterIDRate(s); ok {
			if hasFilterRate {
				meta.RateRefusal = "Access-Accept contains multiple rate Filter-Id attributes"
			}
			meta.DownloadRate = down
			meta.UploadRate = up
			meta.FilterID = s
			hasFilterRate = true
			rateSources++
			found = true
			continue
		}
		if meta.FilterID == "" {
			meta.FilterID = s
		}
		found = true
	}

	if meta.CoSProfile == "" {
		if name := extractVSACoSProfile(resp); name != "" {
			meta.CoSProfile = name
			found = true
		}
	}
	if down, up := extractVSARates(resp); down > 0 {
		rateSources++
		if !hasFilterRate && meta.ShaperPolicy == "" {
			meta.DownloadRate = down
			meta.UploadRate = up
			if meta.FilterID == "" {
				meta.FilterID = mikrotikRateToFilterID(down, up)
			}
		}
		found = true
	}
	wisprDown, wisprUp, hasWISPrDown, hasWISPrUp, wisprErr := extractWISPrRates(resp)
	if wisprErr != nil {
		meta.RateRefusal = wisprErr.Error()
		found = true
	} else if hasWISPrDown || hasWISPrUp {
		rateSources++
		if rateSources == 1 {
			meta.DownloadRate = wisprDown
			meta.UploadRate = wisprUp
		}
		found = true
	}
	if rateSources > 1 && meta.RateRefusal == "" {
		meta.RateRefusal = "Access-Accept contains conflicting rate or shaper attributes"
		found = true
	}

	if raw := resp.FindAttr(radius.AttrAcctInterimInterval); len(raw) == 4 {
		meta.AcctInterimInterval = binary.BigEndian.Uint32(raw)
		found = true
	}

	// RFC 2548 Sections 2.7.6 and 2.7.7: the subscriber's resolvers, which
	// the pool's radius source offers in IPCP.
	if primary, secondary := extractMSDNSServers(resp); primary.IsValid() || secondary.IsValid() {
		meta.DNSPrimary = primary
		meta.DNSSecondary = secondary
		found = true
	}

	// RFC 2865 Section 5.22: Framed-Route (multi-valued, text).
	// RFC 3162 Section 2.5: Framed-IPv6-Route (multi-valued, text).
	routes := extractFramedRoutes(resp, subscriber)
	if len(routes) > 0 {
		meta.FramedRoutes = routes
		found = true
	}

	// RFC 2865 Section 5.25 (extractClass).
	if class := extractClass(resp); len(class) > 0 {
		meta.Class = class
		found = true
	}

	if !found {
		return nil
	}
	return &meta
}

// extractClass answers every Class attribute of an Access-Accept, in the order
// the packet carried them, each copied out of the packet's buffer: the values
// outlive the packet, because every Accounting-Request of the session repeats
// them. A Class is undistinguished octets, so none is parsed, checked as text
// or compared. RFC 2865 Section 5.25 gives the String field as "one or more
// octets", so refuseForAttributeLength refuses the login of an empty one before
// this function runs, and none is stored here. The count is bounded by the
// admitted packet length.
//
// RFC 2865 Section 5.25: "This Attribute is available to be sent by the server
// to the client in an Access-Accept and SHOULD be sent unmodified by the client
// to the accounting server as part of the Accounting-Request packet if
// accounting is supported."
// RFC 2865 Section 5.25: "The client MUST NOT interpret the attribute locally."
func extractClass(resp *radius.Packet) [][]byte {
	var class [][]byte
	for _, raw := range resp.FindAllAttr(radius.AttrClass) {
		if len(raw) == 0 {
			continue
		}
		class = append(class, append([]byte(nil), raw...))
	}
	return class
}

// extractFramedRoutes parses all Framed-Route (attr 22) and
// Framed-IPv6-Route (attr 99) attributes from a RADIUS response.
// RFC 2865 Section 5.22: format is "destination[/mask] gateway [metric]".
// RFC 3162 Section 2.5: format is "prefix[/len] gateway metric...", and a
// gateway of :: means the subscriber itself.
// An entry Ze cannot parse is skipped, logged at WARN and raised on the
// report bus under subscriber, and the rest of the authorization still
// applies: the text cannot fail the Access-Accept. An attribute with no text at
// all has a wrong length, and refuseForAttributeLength refused its login.
// Keep one valid entry beyond the supported limit as an overflow witness.
// The route owner must refuse the whole update, rather than accept a truncated
// authorization. A witness reports at least this many routes, not the full count.
// RFC 2865 Section 5.22: "It is intended to be human readable and MUST NOT affect operation of the protocol."
// RFC 3162 Section 2.5: "It is intended to be human readable and MUST NOT affect operation of the protocol."
func extractFramedRoutes(resp *radius.Packet, subscriber string) []l2tp.FramedRoute {
	routes, full := appendFramedRoutes(nil, resp, radius.AttrFramedRoute, "Framed-Route", subscriber)
	if full {
		return routes
	}
	routes, _ = appendFramedRoutes(routes, resp, radius.AttrFramedIPv6Route, "Framed-IPv6-Route", subscriber)
	return routes
}

// appendFramedRoutes appends every parseable value of one framed-route
// attribute to routes and logs each value it skips, raising it under
// subscriber (reportFramedRouteSkipped). It reports full once routes holds
// the overflow witness, one entry past the limit, so the caller stops
// reading. The logged value is route text, never a secret.
func appendFramedRoutes(routes []l2tp.FramedRoute, resp *radius.Packet, attr uint8, attrName, subscriber string) ([]l2tp.FramedRoute, bool) {
	for _, raw := range resp.FindAllAttr(attr) {
		r, err := parseFramedRoute(string(raw))
		if err != nil {
			logger().Warn("l2tp-auth-radius: skipped a framed route Ze cannot parse; the other routes of the Access-Accept still apply. Correct the subscriber's RADIUS profile",
				"code", codeDoctorRADIUSFramedRouteSkipped, "subscriber", subscriber,
				"attribute", attrName, "value", string(raw), "reason", err.Error())
			reportFramedRouteSkipped(subscriber, attrName, err)
			continue
		}
		routes = append(routes, r)
		if len(routes) > l2tpevents.FramedRoutesMax {
			return routes, true
		}
	}
	return routes, false
}

// parseFramedRoute parses a single Framed-Route or Framed-IPv6-Route
// text value. Format: "prefix[/len] gateway [metric...]".
// The gateway is kept for the PPP session, which installs the route through
// the subscriber's interface. The redistribution announcement does not use
// it: the subscriber is reached through Ze, so the route is announced with
// NextHop=zero (nhop self per-peer substitution).
// Returns the parsed route on success, and an error naming the field that
// failed on any parse error, including a gateway that is not an address of
// the prefix's family.
// RFC 2865 Section 5.22: "The length specifier may be omitted, in which case it defaults to 8 bits for class A prefixes, 16 bits for class B prefixes, and 24 bits for class C prefixes."
// RFC 2865 Section 5.22: "That is followed by a space, a gateway address in dotted quad form, a space, and one or more metrics separated by spaces."
// RFC 2865 Section 5.22: "The Text field is one or more octets, and its contents are implementation dependent. It is intended to be human readable and MUST NOT affect operation of the protocol."
// RFC 3162 Section 2.5: "it SHOULD contain a destination prefix optionally followed by a slash and a decimal length specifier stating how many high order bits of the prefix to use."
func parseFramedRoute(text string) (l2tp.FramedRoute, error) {
	fields := strings.Fields(text)
	if len(fields) < 2 {
		return l2tp.FramedRoute{}, errors.New("want a prefix and a gateway separated by a space")
	}
	prefix, err := parseFramedRoutePrefix(fields[0])
	if err != nil {
		return l2tp.FramedRoute{}, err
	}
	gateway, err := netip.ParseAddr(fields[1])
	if err != nil {
		return l2tp.FramedRoute{}, fmt.Errorf("gateway %q is not an address", fields[1])
	}
	if gateway.Zone() != "" {
		return l2tp.FramedRoute{}, fmt.Errorf("gateway %q carries a zone", fields[1])
	}
	if gateway.Is4() != prefix.Addr().Is4() {
		return l2tp.FramedRoute{}, fmt.Errorf("gateway %q is not of the prefix's address family", fields[1])
	}
	var metric uint32
	if len(fields) >= 3 {
		// RFC 2865 Section 5.22 specifies "one or more metrics separated by spaces"
		// (example: "192.168.1.0/24 192.168.1.1 1 2 -1 3 400") and RFC 3162
		// Section 2.5 specifies "one or more metrics (encoded in decimal) separated
		// by spaces". Read fields[2] as a decimal metric and reject a non-numeric
		// word here so appendFramedRoutes skips that malformed route (warning +
		// doctor-radius-framed-route-skipped) without fabricating Metric=0;
		// per "MUST NOT affect operation of the protocol", the Access-Accept and its
		// valid routes still apply.
		m, err := strconv.ParseUint(fields[2], 10, 32)
		if err != nil {
			return l2tp.FramedRoute{}, fmt.Errorf("metric %q is not a 32-bit decimal number", fields[2])
		}
		metric = uint32(m)
	}
	return l2tp.FramedRoute{Prefix: prefix, Gateway: gateway, Metric: metric}, nil
}

// parseFramedRoutePrefix parses "prefix/len" or an omitted-length IPv4 classful
// (RFC 2865 Section 5.22: /8 Class A, /16 Class B, /24 Class C) or IPv6 host
// (/128 per RFC 3162 Section 2.5) destination prefix and masks host bits.
func parseFramedRoutePrefix(raw string) (netip.Prefix, error) {
	if strings.Contains(raw, "/") {
		prefix, err := netip.ParsePrefix(raw)
		if err != nil {
			return netip.Prefix{}, fmt.Errorf("prefix %q is not an address/length", raw)
		}
		return prefix.Masked(), nil
	}
	addr, err := netip.ParseAddr(raw)
	if err != nil {
		return netip.Prefix{}, fmt.Errorf("prefix %q is not an address/length", raw)
	}
	if addr.Zone() != "" {
		return netip.Prefix{}, fmt.Errorf("prefix %q carries a zone", raw)
	}
	if addr.Is4() {
		first := addr.As4()[0]
		switch {
		case first < 128:
			return netip.PrefixFrom(addr, 8).Masked(), nil
		case first < 192:
			return netip.PrefixFrom(addr, 16).Masked(), nil
		case first < 224:
			return netip.PrefixFrom(addr, 24).Masked(), nil
		default:
			return netip.Prefix{}, fmt.Errorf("prefix %q has no length specifier and is not class A, B, or C", raw)
		}
	}
	return netip.PrefixFrom(addr, 128), nil
}

var (
	// framedIPUserSelects is the RFC 2865 Section 5.8 Framed-IP-Address value
	// that allows the user to select an address (e.g. negotiated via IPCP).
	framedIPUserSelects = netip.AddrFrom4([4]byte{0xff, 0xff, 0xff, 0xff})

	// framedIPNASSelects is the RFC 2865 Section 5.8 Framed-IP-Address value that
	// asks the NAS to select the address.
	framedIPNASSelects = netip.AddrFrom4([4]byte{0xff, 0xff, 0xff, 0xfe})
)

// isValidSubscriberIP checks that an address is suitable for
// assignment to a subscriber: valid, unicast, globally routable IPv4.
func isValidSubscriberIP(addr netip.Addr) bool {
	if !addr.IsValid() || !addr.Is4() {
		return false
	}
	if addr.IsMulticast() || addr.IsLoopback() || addr.IsLinkLocalUnicast() || addr.IsUnspecified() {
		return false
	}
	// RFC 919: 255.255.255.255 is limited broadcast.
	if addr == netip.MustParseAddr("255.255.255.255") {
		return false
	}
	return true
}

const (
	// framedRouteEventWindow bounds the events one subscriber raises: a
	// profile that carries a bad route repeats it on every Access-Accept for
	// that subscriber, and the error ring is shared with every other owner.
	framedRouteEventWindow = time.Minute
	// framedRouteSkippedFix is the fix the event carries: the text came from
	// the subscriber's RADIUS profile, so the profile is what changes.
	framedRouteSkippedFix = "correct the subscriber's RADIUS profile"
	// framedRouteNoUserName is the subject of a request that carried no user
	// name: the bus refuses an empty subject, which would lose the event.
	framedRouteNoUserName = "(no user name)"
)

// reportFramedRouteSkipped raises the error event of one framed route Ze
// skipped, under the subscriber, with the attribute name and the parse
// error: the error names the offending field, and no other attribute or
// secret is copied. At most one event per subscriber per
// framedRouteEventWindow. Safe for concurrent use.
func reportFramedRouteSkipped(subscriber, attrName string, cause error) {
	subject := subscriber
	if subject == "" {
		subject = framedRouteNoUserName
	}
	report.RaiseErrorFixOnce(Name, codeDoctorRADIUSFramedRouteSkipped, subject,
		report.FitMessage(attrName+": "+cause.Error()), framedRouteSkippedFix, framedRouteEventWindow)
}
