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

	staticRiskFix = "run commit confirmed <seconds> to apply with automatic rollback, or commit now force to override risk warnings"
)

type staticRouteKey struct {
	table  uint32
	prefix netip.Prefix
}

// checkStaticRiskWarnings checks whether removing or changing a static route
// threatens the committing session's route prefix when a static route carries the
// session, or when nobody can tell what does. Unrelated static route edits emit
// zero warnings.
func checkStaticRiskWarnings(running, candidate []staticRoute, origin *rpc.VerifyOrigin) []rpc.VerifyWarning {
	route, judged := origin.SessionRouteFor(staticevents.Namespace)
	// refuse-by-default: guards registerStaticCallbacksWithInit -- another protocol owns the route, so no static route carries the session
	if !judged {
		return nil
	}
	if len(running) == 0 {
		return nil
	}

	routePrefix, _ := netip.ParsePrefix(strings.TrimSpace(route.RoutePrefix))
	remoteAddr := parseOriginAddr(origin.RemoteAddr)
	if !routePrefix.IsValid() && !remoteAddr.IsValid() {
		return nil
	}
	vrf := strings.TrimSpace(route.VRF)

	candByKey := make(map[staticRouteKey]staticRoute, len(candidate))
	for i := range candidate {
		r := candidate[i]
		candByKey[staticRouteKey{table: r.Table, prefix: r.Prefix}] = r
	}

	var warnings []rpc.VerifyWarning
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
		if staticForwardingChanged(*r, next) {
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

func routeInSessionVRF(r staticRoute, vrf string) bool {
	if vrf == "" {
		return r.Table == 0
	}
	return r.TableName == vrf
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
