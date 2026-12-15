// Design: docs/architecture/testing/interop.md -- a peer's received route count across an FRR enhanced route refresh.
// Related: check_enhanced_refresh_count.go -- the runner that captures the exchange.
// Related: check_enhanced_refresh_count_wire_nobgp.go -- what the check answers without the gate.
// Related: check_route_refresh_wire.go -- the session and UPDATE decoders shared with bgp-route-refresh-frr.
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
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/family"
)

// enhancedRefreshPhase is where an FRR frame falls in its own stream: before
// FRR's BoRR, inside the BoRR/EoRR bracket, or after the EoRR.
type enhancedRefreshPhase uint8

const (
	enhancedRefreshBefore enhancedRefreshPhase = iota
	enhancedRefreshInside
	enhancedRefreshAfter
)

// enhancedRefreshChanges holds the prefixes FRR announced and withdrew in one
// phase, each with the number of times it did.
type enhancedRefreshChanges struct {
	announced, withdrawn map[netip.Prefix]int
}

// enhancedRefreshEoRRSent reports whether FRR's frames, as far as captured,
// hold an EoRR for ipv4/unicast.
func enhancedRefreshEoRRSent(frr []delayOpenMessage) (bool, error) {
	for _, frame := range frr {
		if frame.Type != bgpRouteRefresh {
			continue
		}
		kind, err := refreshSubtype(frame)
		if err != nil {
			return false, err
		}
		if kind == message.RouteRefreshEoRR {
			return true, nil
		}
	}
	return false, nil
}

// requireEnhancedRefreshCountExchange judges the one captured session of
// bgp-enhanced-refresh-received-count-frr. Both OPENs negotiated Enhanced
// Route Refresh and no side sent a NOTIFICATION (so no maximum-prefix Cease);
// Ze sent exactly one normal ROUTE-REFRESH request; FRR answered it with one
// BoRR and one EoRR after it (RFC 7313 Section 4); before its BoRR FRR
// announced the 10 routes it originates and withdrew none, so the deny entry
// did not reach Ze outside the refresh; inside the bracket FRR withdrew exactly
// the 3 denied routes and announced exactly the 7 others; after the EoRR it
// announced exactly the 3 added routes and withdrew none.
func requireEnhancedRefreshCountExchange(ze, frr []delayOpenMessage) error {
	session, err := refreshSession(ze, frr)
	if err != nil {
		return err
	}
	var request delayOpenMessage
	for _, frame := range ze[2:] {
		if frame.Type != bgpRouteRefresh {
			continue
		}
		kind, err := refreshSubtype(frame)
		if err != nil {
			return err
		}
		if kind != message.RouteRefreshNormal {
			return fmt.Errorf("ze sent ROUTE-REFRESH subtype %d, want only its normal request", kind)
		}
		if !request.First.IsZero() {
			return errors.New("ze sent a second route refresh request")
		}
		request = frame
	}
	if request.First.IsZero() {
		return errors.New("no Ze route refresh request was captured")
	}
	addPath := session.AddPathMode(family.IPv4Unicast)&capability.AddPathReceive != 0
	changes := [...]enhancedRefreshChanges{
		{announced: map[netip.Prefix]int{}, withdrawn: map[netip.Prefix]int{}},
		{announced: map[netip.Prefix]int{}, withdrawn: map[netip.Prefix]int{}},
		{announced: map[netip.Prefix]int{}, withdrawn: map[netip.Prefix]int{}},
	}
	phase := enhancedRefreshBefore
	for _, frame := range frr[2:] {
		switch frame.Type {
		case bgpRouteRefresh:
			kind, err := refreshSubtype(frame)
			if err != nil {
				return err
			}
			next, err := enhancedRefreshMarker(phase, kind, frame, request)
			if err != nil {
				return err
			}
			phase = next
		case bgpUpdate:
			update, err := message.UnpackUpdate(frame.Body)
			if err != nil {
				return err
			}
			announced, withdrawn, err := refreshRouteChanges(update, addPath)
			if err != nil {
				return err
			}
			if phase == enhancedRefreshBefore && len(announced)+len(withdrawn) > 0 && !frame.Complete.Before(request.First) {
				return errors.New("FRR sent a route change between Ze's request and its BoRR")
			}
			for _, prefix := range announced {
				changes[phase].announced[prefix]++
			}
			for _, prefix := range withdrawn {
				changes[phase].withdrawn[prefix]++
			}
		}
	}
	switch phase {
	case enhancedRefreshBefore:
		return errors.New("FRR sent no BoRR after Ze's request")
	case enhancedRefreshInside:
		return errors.New("FRR sent no EoRR after its BoRR")
	case enhancedRefreshAfter:
	}
	originated := slices.Concat(enhancedRefreshKept, enhancedRefreshDenied)
	return errors.Join(
		enhancedRefreshPrefixes("announced before the BoRR", changes[enhancedRefreshBefore].announced, originated),
		enhancedRefreshPrefixes("withdrawn before the BoRR", changes[enhancedRefreshBefore].withdrawn, nil),
		enhancedRefreshPrefixes("withdrawn inside the refresh", changes[enhancedRefreshInside].withdrawn, enhancedRefreshDenied),
		enhancedRefreshPrefixes("announced inside the refresh", changes[enhancedRefreshInside].announced, enhancedRefreshKept),
		enhancedRefreshPrefixes("announced after the EoRR", changes[enhancedRefreshAfter].announced, enhancedRefreshAdded),
		enhancedRefreshPrefixes("withdrawn after the EoRR", changes[enhancedRefreshAfter].withdrawn, nil),
	)
}

// enhancedRefreshMarker moves the phase on one FRR ROUTE-REFRESH frame: a
// BoRR opens the bracket once, after Ze's completed request, and an EoRR
// closes it once. FRR sends no request of its own in this scenario.
func enhancedRefreshMarker(phase enhancedRefreshPhase, kind message.RouteRefreshSubtype, frame, request delayOpenMessage) (enhancedRefreshPhase, error) {
	switch kind {
	case message.RouteRefreshBoRR:
		if phase != enhancedRefreshBefore {
			return phase, errors.New("FRR sent a second BoRR")
		}
		if !frame.First.After(request.Complete) {
			return phase, errors.New("FRR's BoRR precedes Ze's completed request")
		}
		return enhancedRefreshInside, nil
	case message.RouteRefreshEoRR:
		if phase == enhancedRefreshBefore {
			return phase, errors.New("FRR's EoRR preceded its BoRR")
		}
		if phase == enhancedRefreshAfter {
			return phase, errors.New("FRR sent a second EoRR")
		}
		return enhancedRefreshAfter, nil
	case message.RouteRefreshNormal:
		return phase, errors.New("FRR sent a route refresh request of its own")
	default:
		// The subtype is a wire octet, an open set: 3 to 254 are reserved and
		// 255 is the RFC 7313 private range.
		return phase, fmt.Errorf("FRR sent unknown ROUTE-REFRESH subtype %d", kind)
	}
}

// enhancedRefreshPrefixes refuses a phase whose prefixes differ from want,
// naming each missing and each unexpected prefix. A prefix sent more than
// once counts as sent.
func enhancedRefreshPrefixes(what string, got map[netip.Prefix]int, want []netip.Prefix) error {
	var missing, unexpected []netip.Prefix
	for _, prefix := range want {
		if got[prefix] == 0 {
			missing = append(missing, prefix)
		}
	}
	for prefix := range got {
		if !slices.Contains(want, prefix) {
			unexpected = append(unexpected, prefix)
		}
	}
	if len(missing) == 0 && len(unexpected) == 0 {
		return nil
	}
	slices.SortFunc(unexpected, func(a, b netip.Prefix) int { return a.Addr().Compare(b.Addr()) })
	return fmt.Errorf("FRR prefixes %s: missing %v, unexpected %v", what, missing, unexpected)
}
