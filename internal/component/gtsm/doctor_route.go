// Design: docs/architecture/gtsm.md -- the doctor findings for a host route the kernel refused
// Design: docs/architecture/doctor-and-health-checks.md -- the readiness check this component owns
// Overview: doctor.go -- installedStateDiagnostics, which asks this file about a route that is missing or was not renewed
// Related: route_linux.go -- occupiedRouteError and resolveNextHop, which make these errors

package gtsm

import (
	"errors"
	"io/fs"
	"net/netip"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// routeGetCommand is the command that shows which route the kernel uses for a peer.
// `ip route get` takes no zone in the address: the interface follows it.
func routeGetCommand(addr netip.Addr) string {
	zone := addr.Zone()
	if zone == "" {
		return "ip route get " + textbuf.StringAddr(addr)
	}
	return "ip -6 route get " + textbuf.StringAddr(addr.WithZone("")) + " oif " + zone
}

// routeRefusal answers why Ze could not install the route of the peer at addr, for
// a reason that a restart meets again, or nil. A peer without a path at the time,
// most often because its interface was not up, is no such reason once the kernel
// has a path: a restart then installs the route.
func routeRefusal(addr netip.Addr) error {
	refusal := routeInstallError(addr)
	if _, unresolved := errors.AsType[*unresolvedRouteError](refusal); unresolved && peerRouteResolvable(addr) == nil {
		return nil
	}
	return refusal
}

// routeRetry says when Ze installs a route again that the kernel refused. The
// operator corrects the cause first. A restart is one way to the next publication
// and not the only one: each publication retries the route (SetPeers).
const routeRetry = "correct that cause, and Ze tries again at the next commit that changes a BGP peer, or at a restart;" +
	" look at the route with: "

// routeShowCommand is the command that shows every host route to addr. A route has
// no zone, and PrefixFrom drops the one of addr.
func routeShowCommand(addr netip.Addr) string {
	family := "-6"
	if addr.Is4() {
		family = "-4"
	}
	return "ip " + family + " route show exact " + netip.PrefixFrom(addr, addr.BitLen()).String()
}

// refusedRouteDiagnostic names the peer whose host route the kernel did not take,
// the cause, and the command that shows it.
func refusedRouteDiagnostic(p Peer, refusal error) diagnostic.Diagnostic {
	look := routeGetCommand(p.Addr)
	// Another route holds the prefix and the metric (occupiedRouteError), which
	// only an IPv6 route meets.
	if errors.Is(refusal, fs.ErrExist) {
		look = routeShowCommand(p.Addr)
	}
	var tb textbuf.Buffer
	tb.Str("gtsm: ").Addr(p.Addr).Str(": Ze could not install the host route carrying hop limit ").Uint(uint64(p.HopLimit)).
		Str(", so ICMP errors to this peer leave with the default hop limit (").Err(refusal).
		Str("); ").Str(routeRetry).Str(look)
	return routeDiagnostic(p, tb.String(), look)
}

// failedMoveDiagnostic names a peer that has its GTSM route although the kernel
// refused the last write of it: the route was put back (install), or another
// program wrote it. The hop limit is right, and the next hop can be an old one.
// The report ends when a publication settles the route.
func failedMoveDiagnostic(p Peer, refusal error) diagnostic.Diagnostic {
	look := routeShowCommand(p.Addr)
	var tb textbuf.Buffer
	tb.Str("gtsm: ").Addr(p.Addr).Str(": Ze could not write the host route again (").Err(refusal).
		Str("), so packets to this peer can keep an old next hop; ").Str(routeRetry).Str(look)
	return routeDiagnostic(p, tb.String(), look)
}

func routeDiagnostic(p Peer, message, look string) diagnostic.Diagnostic {
	return diagnostic.Diagnostic{
		Code:     CodeDoctorKernelState,
		Severity: diagnostic.SeverityWarning,
		Message:  message,
		Path:     textbuf.StringAddr(p.Addr),
		Fix:      look,
	}
}
