// Design: docs/architecture/testing/interop.md -- FRR refresh wire discrimination.
// Related: check_route_refresh.go -- scenario runner and capture driver.
// Related: check_route_refresh_wire_nobgp.go -- what the check answers without the gate.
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

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
)

func requireRefreshExchange(ze, frr []delayOpenMessage) error {
	offers := func(frames []delayOpenMessage) ([]capability.Capability, error) {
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
	local, err := offers(ze)
	if err != nil {
		return err
	}
	remote, err := offers(frr)
	if err != nil {
		return err
	}
	session := capability.Negotiate(local, remote, capability.PeerIdentity{LocalASN: 65001, PeerASN: 65002})
	if !session.RouteRefresh {
		return errors.New("both OPENs must advertise Route Refresh")
	}
	if !session.EnhancedRouteRefresh {
		return errors.New("both OPENs must advertise Enhanced Route Refresh")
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
	total := 0
	count := func(section []byte, withdraw bool) error {
		for len(section) > 0 {
			route, rest, err := nlri.ParseINET(family.AFIIPv4, family.SAFIUnicast, section, addPath)
			if err != nil {
				return err
			}
			inet, ok := route.(*nlri.INET)
			if !ok {
				return fmt.Errorf("parsed IPv4 unicast NLRI has unexpected type %T", route)
			}
			if inet.Prefix() == target {
				if withdraw {
					return errors.New("received a withdrawal from Ze for the refresh target")
				}
				total++
			}
			section = rest
		}
		return nil
	}
	if err := count(update.WithdrawnRoutes, true); err != nil {
		return 0, err
	}
	if err := count(update.NLRI, false); err != nil {
		return 0, err
	}
	attrs := attribute.NewAttrIterator(update.PathAttributes)
	for attrs.Remaining() > 0 {
		code, _, value, ok := attrs.Next()
		if !ok {
			return 0, errors.New("invalid path attributes in refresh UPDATE")
		}
		// Only multiprotocol attributes carry additional NLRI.
		//exhaustive:ignore
		switch code {
		case attribute.AttrMPReachNLRI:
			reach, err := wireu.NewMPReachWire(value)
			if err != nil {
				return 0, err
			}
			if reach.Family() == family.IPv4Unicast {
				if err := count(reach.NLRIBytes(), false); err != nil {
					return 0, err
				}
			}
		case attribute.AttrMPUnreachNLRI:
			if len(value) < 3 {
				return 0, errors.New("short MP_UNREACH in refresh UPDATE")
			}
			unreach := wireu.MPUnreachWire(value)
			if unreach.Family() == family.IPv4Unicast {
				if err := count(unreach.WithdrawnBytes(), true); err != nil {
					return 0, err
				}
			}
		}
	}
	return total, nil
}
