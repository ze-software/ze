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

// routeGetCommandInInstance is the command that shows which route the kernel
// uses for a peer, scoped to vrfDevice when non-empty. `ip route get` takes no
// zone in the address: the interface follows it, and a link-local address
// already names its enslaved port as oif.
func routeGetCommandInInstance(addr netip.Addr, vrfDevice string) string {
	if zone := addr.Zone(); zone != "" {
		return "ip -6 route get " + textbuf.StringAddr(addr.WithZone("")) + " oif " + zone
	}
	if vrfDevice == "" {
		return "ip route get " + textbuf.StringAddr(addr)
	}
	var tb textbuf.Buffer
	if addr.Is6() {
		tb.Str("ip -6 route get ")
	} else {
		tb.Str("ip route get ")
	}
	tb.Addr(addr).Str(" oif ").Str(vrfDevice)
	return tb.String()
}

// routeRefusalInInstance answers why Ze could not install the route of the peer
// at addr in instance, for a reason that a restart meets again, or nil. A peer
// without a path at the time, most often because its interface was not up, is
// no such reason once the kernel has a path: a restart then installs the route.
func routeRefusalInInstance(instance, vrfDevice string, addr netip.Addr) error {
	refusal := routeInstallErrorInInstance(instance, addr)
	if _, unresolved := errors.AsType[*unresolvedRouteError](refusal); unresolved && peerRouteResolvableInInstance(vrfDevice, addr) == nil {
		return nil
	}
	return refusal
}

// routeRetry says when Ze installs a route again that the kernel refused. The
// operator corrects the cause first. A restart is one way to the next publication
// and not the only one: each publication retries the route (SetPeers).
const routeRetry = "correct that cause, and Ze tries again at the next commit that changes a BGP peer, or at a restart;" +
	" look at the route with: "

// routeShowCommandInTable is the command that shows every host route to addr in
// tableID, appending `table <id>` for named network-instance tables. A route
// has no zone, and PrefixFrom drops the one of addr.
func routeShowCommandInTable(addr netip.Addr, tableID uint32) string {
	var tb textbuf.Buffer
	if addr.Is4() {
		tb.Str("ip -4 route show exact ")
	} else {
		tb.Str("ip -6 route show exact ")
	}
	tb.Prefix(netip.PrefixFrom(addr, addr.BitLen()))
	if tableID != 0 && tableID != defaultTableID {
		tb.Str(" table ").Uint32(tableID)
	}
	return tb.String()
}

// peerSubject formats a peer or range subject, prefixing named instances so
// operator diagnostics identify which VRF owns the finding.
func peerSubject(instance, source string) string {
	inst := canonicalInstance(instance)
	if inst == "" {
		return source
	}
	var tb textbuf.Buffer
	tb.Str("network instance ").Str(inst).Byte(' ').Str(source)
	return tb.String()
}

// refusedRouteDiagnosticInInstance names the peer whose host route the kernel
// did not take, the cause, and the command that shows it.
func refusedRouteDiagnosticInInstance(instance, vrfDevice string, tableID uint32, p Peer, refusal error) diagnostic.Diagnostic {
	look := routeGetCommandInInstance(p.Addr, vrfDevice)
	// Another route holds the prefix and the metric (occupiedRouteError), which
	// only an IPv6 route meets.
	if errors.Is(refusal, fs.ErrExist) {
		look = routeShowCommandInTable(p.Addr, tableID)
	}
	subject := peerSubject(instance, textbuf.StringAddr(p.Addr))
	var tb textbuf.Buffer
	tb.Str("gtsm: ").Str(subject).Str(": Ze could not install the host route carrying hop limit ").Uint(uint64(p.HopLimit)).
		Str(", so ICMP errors to this peer leave with the default hop limit (").Err(refusal).
		Str("); ").Str(routeRetry).Str(look)
	return routeDiagnostic(subject, tb.String(), look)
}

// failedMoveDiagnosticInInstance names a peer that has its GTSM route although
// the kernel refused the last write of it: the route was put back (install), or
// another program wrote it. The hop limit is right, and the next hop can be an
// old one. The report ends when a publication settles the route.
func failedMoveDiagnosticInInstance(instance string, tableID uint32, p Peer, refusal error) diagnostic.Diagnostic {
	look := routeShowCommandInTable(p.Addr, tableID)
	subject := peerSubject(instance, textbuf.StringAddr(p.Addr))
	var tb textbuf.Buffer
	tb.Str("gtsm: ").Str(subject).Str(": Ze could not write the host route again (").Err(refusal).
		Str("), so packets to this peer can keep an old next hop; ").Str(routeRetry).Str(look)
	return routeDiagnostic(subject, tb.String(), look)
}

func routeDiagnostic(subject, message, look string) diagnostic.Diagnostic {
	return diagnostic.Diagnostic{
		Code:     CodeDoctorKernelState,
		Severity: diagnostic.SeverityWarning,
		Message:  message,
		Path:     subject,
		Fix:      look,
	}
}
