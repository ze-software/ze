// Design: docs/architecture/config/transaction-protocol.md -- static-route session-path risk warnings
// Related: register.go -- OnConfigVerifyWithContext emits static route risk warnings

package static

import (
	"net/netip"
	"slices"
	"strings"

	staticevents "github.com/ze-software/ze/internal/plugins/static/events"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	riskCodeStaticRemoved = "static-session-route-removed"
	riskCodeStaticChanged = "static-session-route-changed"
	riskCodeStaticAdded   = "static-session-route-added"

	staticRiskFix = "run commit confirmed <seconds> to apply with automatic rollback, or commit now force to override risk warnings"
)

type staticRouteKey struct {
	table  uint32
	prefix netip.Prefix
}

// checkStaticRiskWarnings warns of each static route in the committing session's
// network instance that the commit removes, changes or adds, when that can change the
// path of the session.
//
// A removed or a changed route matters when a static route carries the session, or when
// nobody can tell what does. A new route matters whatever carries the session now. Every
// other static route edit emits no warning.
func checkStaticRiskWarnings(running, candidate []staticRoute, origin *rpc.VerifyOrigin) []rpc.VerifyWarning {
	if origin == nil {
		return nil
	}
	if origin.LocalVerified {
		return nil
	}
	warnings := newStaticRouteRiskWarnings(running, candidate, origin)
	route, judged := origin.SessionRouteFor(staticevents.Namespace)
	// Another protocol owns the route, so no running static route carries the session.
	if !judged {
		return warnings
	}

	routePrefix, _ := netip.ParsePrefix(strings.TrimSpace(route.RoutePrefix))
	remoteAddr := parseOriginAddr(origin.RemoteAddr)
	if !routePrefix.IsValid() && !remoteAddr.IsValid() {
		return warnings
	}
	vrf := strings.TrimSpace(route.VRF)

	candByKey := staticRoutesByKey(candidate)
	for i := range running {
		r := &running[i]
		if !routeInSessionVRF(*r, vrf) {
			continue
		}
		if !routeCoversSession(r.Prefix, routePrefix, remoteAddr) {
			continue
		}
		next, exists := candByKey[staticRouteKey{table: r.Table, prefix: r.Prefix}]
		if !exists {
			warnings = append(warnings, rpc.VerifyWarning{
				Code:     riskCodeStaticRemoved,
				Severity: rpc.VerifyWarningSeverityRisk,
				Subject:  r.Prefix.String(),
				Message:  "removes static route " + r.Prefix.String() + " covering the committing session path",
				Fix:      staticRiskFix,
			})
			continue
		}
		if staticForwardingChanged(*r, *next) {
			warnings = append(warnings, rpc.VerifyWarning{
				Code:     riskCodeStaticChanged,
				Severity: rpc.VerifyWarningSeverityRisk,
				Subject:  r.Prefix.String(),
				Message:  "changes forwarding or next-hop of static route " + r.Prefix.String() + " covering the committing session path",
				Fix:      staticRiskFix,
			})
		}
	}
	return warnings
}

// newStaticRouteRiskWarnings warns of each route the commit adds that can take the
// session over from the route that carries it: one that covers the remote address and is
// at least as specific as that route. When the prefix of that route is unknown, each new
// route that covers the remote address can.
func newStaticRouteRiskWarnings(running, candidate []staticRoute, origin *rpc.VerifyOrigin) []rpc.VerifyWarning {
	remote := parseOriginAddr(origin.RemoteAddr)
	if !remote.IsValid() {
		return nil
	}
	// No static route carries a loopback session.
	if remote.IsLoopback() {
		return nil
	}
	var route rpc.SessionRoute
	if origin.SessionRoute != nil {
		route = *origin.SessionRoute
	}
	sessionPrefix, _ := netip.ParsePrefix(strings.TrimSpace(route.RoutePrefix))
	vrf := strings.TrimSpace(route.VRF)

	runByKey := staticRoutesByKey(running)
	var warnings []rpc.VerifyWarning
	for i := range candidate {
		r := &candidate[i]
		if _, existed := runByKey[staticRouteKey{table: r.Table, prefix: r.Prefix}]; existed {
			continue
		}
		if !routeInSessionVRF(*r, vrf) {
			continue
		}
		if !r.Prefix.Contains(remote) {
			continue
		}
		if sessionPrefix.IsValid() && r.Prefix.Bits() < sessionPrefix.Bits() {
			continue
		}
		warnings = append(warnings, rpc.VerifyWarning{
			Code:     riskCodeStaticAdded,
			Severity: rpc.VerifyWarningSeverityRisk,
			Subject:  r.Prefix.String(),
			Message:  "adds static route " + r.Prefix.String() + " that can take over the committing session path",
			Fix:      staticRiskFix,
		})
	}
	return warnings
}

// staticRoutesByKey indexes routes. The values alias routes, so a caller MUST NOT write
// to them.
func staticRoutesByKey(routes []staticRoute) map[staticRouteKey]*staticRoute {
	byKey := make(map[staticRouteKey]*staticRoute, len(routes))
	for i := range routes {
		byKey[staticRouteKey{table: routes[i].Table, prefix: routes[i].Prefix}] = &routes[i]
	}
	return byKey
}

// routeInSessionVRF reports whether r is in the table of the session's network instance.
// A routing table that has the name of the instance is another table.
func routeInSessionVRF(r staticRoute, vrf string) bool {
	if vrf == "" {
		return r.Table == 0
	}
	return r.NetworkInstance == vrf
}

func routeCoversSession(candidate, routePrefix netip.Prefix, remoteAddr netip.Addr) bool {
	if routePrefix.IsValid() {
		if candidate == routePrefix {
			return true
		}
		if candidate.Addr().Is4() != routePrefix.Addr().Is4() {
			return false
		}
		return candidate.Contains(routePrefix.Addr()) && candidate.Bits() <= routePrefix.Bits()
	}
	return candidate.Contains(remoteAddr)
}

func staticForwardingChanged(before, after staticRoute) bool {
	if before.Action != after.Action {
		return true
	}
	if before.LocalInterface != after.LocalInterface {
		return true
	}
	if before.NextTable != after.NextTable {
		return true
	}
	if before.NextTableID != after.NextTableID {
		return true
	}
	if before.Metric != after.Metric {
		return true
	}
	if before.HasDistance != after.HasDistance {
		return true
	}
	if before.Distance != after.Distance {
		return true
	}
	aNH := sortedNextHops(before.NextHops)
	bNH := sortedNextHops(after.NextHops)
	return !slices.Equal(aNH, bNH)
}

func parseOriginAddr(raw string) netip.Addr {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return netip.Addr{}
	}
	if ap, err := netip.ParseAddrPort(raw); err == nil {
		return ap.Addr().Unmap()
	}
	addr, err := netip.ParseAddr(raw)
	if err != nil {
		return netip.Addr{}
	}
	return addr.Unmap()
}
