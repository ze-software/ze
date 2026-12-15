// Design: docs/architecture/testing/interop.md -- FRR refresh wire discrimination.
// Related: check_route_refresh.go -- scenario runner and capture driver.
// Related: check_route_refresh_wire_nobgp.go -- what the check answers without the gate.
// Related: check_enhanced_refresh_count_wire.go -- the second user of refreshSession and refreshRouteChanges.
//
// The check decodes the captured OPEN, UPDATE and ROUTE-REFRESH frames with
// the BGP engine's own message types, which feature-gates.txt keeps behind
// ze_bgp, so this file does too.

//go:build ze_bgp

package bgp

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
)

// refreshOffers reads the capabilities one side's OPEN offered, and refuses a
// direction that does not open with OPEN then KEEPALIVE, or that carries a
// second OPEN or any NOTIFICATION later on the same connection.
func refreshOffers(frames []delayOpenMessage) ([]capability.Capability, error) {
	if len(frames) < 2 {
		return nil, errors.New("missing initial OPEN/KEEPALIVE in refresh exchange")
	}
	if frames[0].Type != bgpOpen {
		return nil, errors.New("first refresh session frame is not OPEN")
	}
	if frames[1].Type != bgpKeepalive {
		return nil, errors.New("second refresh session frame is not KEEPALIVE")
	}
	for _, frame := range frames[2:] {
		if frame.Type == bgpOpen {
			return nil, errors.New("unexpected second OPEN within refresh session")
		}
		if frame.Type == bgpNotification {
			return nil, errors.New("unexpected NOTIFICATION within refresh session")
		}
	}
	open, err := message.UnpackOpen(frames[0].Body)
	if err != nil {
		return nil, err
	}
	return capability.ParseFromOptionalParams(open.OptionalParams, open.ExtendedParams)
}

// refreshSession negotiates the session the two OPENs of a refresh capture
// describe (Ze AS 65001, FRR AS 65002), and refuses one that did not
// negotiate both Route Refresh and Enhanced Route Refresh.
func refreshSession(ze, frr []delayOpenMessage) (*capability.Negotiated, error) {
	local, err := refreshOffers(ze)
	if err != nil {
		return nil, err
	}
	remote, err := refreshOffers(frr)
	if err != nil {
		return nil, err
	}
	session := capability.Negotiate(local, remote, capability.PeerIdentity{LocalASN: 65001, PeerASN: 65002})
	if !session.RouteRefresh {
		return nil, errors.New("both OPENs must advertise Route Refresh")
	}
	if !session.EnhancedRouteRefresh {
		return nil, errors.New("both OPENs must advertise Enhanced Route Refresh")
	}
	return session, nil
}

func requireRefreshExchange(ze, frr []delayOpenMessage) error {
	session, err := refreshSession(ze, frr)
	if err != nil {
		return err
	}
	var request delayOpenMessage
	for _, frame := range frr {
		if frame.Type != 5 {
			continue
		}
		kind, err := refreshSubtype(frame)
		if err != nil {
			return err
		}
		if kind != message.RouteRefreshNormal {
			return fmt.Errorf("expected FRR normal request, got subtype %d", kind)
		}
		if !request.First.IsZero() {
			return errors.New("duplicate FRR normal request")
		}
		request = frame
	}
	if request.First.IsZero() {
		return errors.New("no FRR normal request")
	}

	addPath := session.AddPathMode(family.IPv4Unicast)&capability.AddPathSend != 0
	var before, inside int
	var initialEOR, began, ended bool
	for _, frame := range ze[2:] {
		switch frame.Type {
		case 5:
			kind, err := refreshSubtype(frame)
			if err != nil {
				return err
			}
			if !frame.First.After(request.Complete) {
				return errors.New("refresh marker from Ze precedes the completed FRR request")
			}
			switch kind {
			case message.RouteRefreshBoRR:
				if began {
					return errors.New("duplicate BoRR")
				}
				began = true
			case message.RouteRefreshEoRR:
				if !began {
					return errors.New("EoRR preceded BoRR")
				}
				if ended {
					return errors.New("duplicate EoRR")
				}
				ended = true
			case message.RouteRefreshNormal:
				return errors.New("unexpected Ze normal request")
			default:
				return fmt.Errorf("unknown refresh subtype %d", kind)
			}
		case bgpUpdate:
			update, err := message.UnpackUpdate(frame.Body)
			if err != nil {
				return err
			}
			if update.IsEndOfRIB() && frame.Complete.Before(request.First) {
				initialEOR = true
			}
			count, err := refreshTargets(update, addPath)
			if err != nil {
				return err
			}
			if count == 0 {
				continue
			}
			if frame.Complete.Before(request.First) {
				before += count
				continue
			}
			if !frame.First.After(request.Complete) {
				return errors.New("target announcement overlapped the FRR request")
			}
			if !began {
				return errors.New("target announcement outside refresh bracket, before BoRR")
			}
			if ended {
				return errors.New("target announcement outside refresh bracket, after EoRR")
			}
			inside += count
		}
	}
	if !initialEOR {
		return errors.New("missing initial IPv4 unicast End-of-RIB before request")
	}
	if before != 1 {
		return fmt.Errorf("%d target announcements before request, want one", before)
	}
	if !ended {
		return errors.New("missing Ze EoRR")
	}
	if inside != 1 {
		return fmt.Errorf("%d target announcements inside refresh bracket, want one", inside)
	}
	return nil
}

func refreshSubtype(frame delayOpenMessage) (message.RouteRefreshSubtype, error) {
	value, err := message.UnpackRouteRefresh(frame.Body)
	if err != nil {
		return 0, err
	}
	if value.AFI != family.AFIIPv4 {
		return 0, fmt.Errorf("unexpected refresh address family %d, want IPv4", value.AFI)
	}
	if value.SAFI != family.SAFIUnicast {
		return 0, fmt.Errorf("unexpected refresh subsequent address family %d, want unicast", value.SAFI)
	}
	return value.Subtype, nil
}

// refreshTargets counts target occurrences in both NLRI encodings and rejects
// a target withdrawal anywhere on the original connection.
func refreshTargets(update *message.Update, addPath bool) (int, error) {
	target := netip.MustParsePrefix(injectPrefixFirst)
	announced, withdrawn, err := refreshRouteChanges(update, addPath)
	if err != nil {
		return 0, err
	}
	if slices.Contains(withdrawn, target) {
		return 0, errors.New("received a withdrawal from Ze for the refresh target")
	}
	total := 0
	for _, prefix := range announced {
		if prefix == target {
			total++
		}
	}
	return total, nil
}

// refreshRouteChanges lists the IPv4 unicast prefixes one UPDATE announces and
// withdraws, read from both NLRI encodings: the UPDATE's own fields and the
// multiprotocol attributes.
func refreshRouteChanges(update *message.Update, addPath bool) (announced, withdrawn []netip.Prefix, err error) {
	read := func(section []byte, into *[]netip.Prefix) error {
		for len(section) > 0 {
			route, rest, err := nlri.ParseINET(family.AFIIPv4, family.SAFIUnicast, section, addPath)
			if err != nil {
				return err
			}
			inet, ok := route.(*nlri.INET)
			if !ok {
				return fmt.Errorf("parsed IPv4 unicast NLRI has unexpected type %T", route)
			}
			*into = append(*into, inet.Prefix())
			section = rest
		}
		return nil
	}
	if err := read(update.WithdrawnRoutes, &withdrawn); err != nil {
		return nil, nil, err
	}
	if err := read(update.NLRI, &announced); err != nil {
		return nil, nil, err
	}
	attrs := attribute.NewAttrIterator(update.PathAttributes)
	for attrs.Remaining() > 0 {
		code, _, value, ok := attrs.Next()
		if !ok {
			return nil, nil, errors.New("invalid path attributes in refresh UPDATE")
		}
		// Only multiprotocol attributes carry additional NLRI.
		//exhaustive:ignore
		switch code {
		case attribute.AttrMPReachNLRI:
			reach, err := wireu.NewMPReachWire(value)
			if err != nil {
				return nil, nil, err
			}
			if reach.Family() == family.IPv4Unicast {
				if err := read(reach.NLRIBytes(), &announced); err != nil {
					return nil, nil, err
				}
			}
		case attribute.AttrMPUnreachNLRI:
			if len(value) < 3 {
				return nil, nil, errors.New("short MP_UNREACH in refresh UPDATE")
			}
			unreach := wireu.MPUnreachWire(value)
			if unreach.Family() == family.IPv4Unicast {
				if err := read(unreach.WithdrawnBytes(), &withdrawn); err != nil {
					return nil, nil, err
				}
			}
		}
	}
	return announced, withdrawn, nil
}
