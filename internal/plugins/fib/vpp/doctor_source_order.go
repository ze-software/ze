// Design: docs/architecture/fib/fib-vpp-route-ownership.md -- which source wins a prefix in VPP
// Related: routesource.go -- the source of Ze's routes, its priority and the dump of one source
// Related: register_doctor.go -- registers the explanation of the codes these checks report
//
// Two checks report a prefix where VPP does not forward by Ze's route because of
// the order of its FIB sources. fib-vpp-source-priority reports a source of Ze's
// that an older Ze registered behind every Linux route. fib-vpp-linux-routes
// reports each route typed by hand in Linux that hides one of Ze's. Both run in
// the runtime phase through fib-vpp's own doctor callback, because the writer
// and its GoVPP channel live in fib-vpp's process.
package fibvpp

import (
	"errors"
	"slices"

	"go.fd.io/govpp/binapi/fib_types"
	"go.fd.io/govpp/binapi/ip"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	// sourcePriorityCheckName is the runtime doctor check for the priority VPP
	// holds Ze's source at.
	sourcePriorityCheckName = "fib-vpp-source-priority"
	// linuxRoutesCheckName is the runtime doctor check for the Linux routes that
	// hide Ze's.
	linuxRoutesCheckName = "fib-vpp-linux-routes"

	// codeSourcePriority names a source an older Ze registered with a priority
	// behind every Linux route.
	codeSourcePriority = "doctor-fib-vpp-source-priority"
	// codeLinuxRoute names a route typed by hand in Linux that VPP prefers to
	// Ze's route for the same prefix.
	codeLinuxRoute = "doctor-fib-vpp-linux-route"

	// sourcePriorityFix restarts the VPP that kept the older source. Only a VPP
	// that outlives Ze can hold one: Ze stops the VPP it started when it stops.
	sourcePriorityFix = "sudo systemctl restart 'ze-vpp@*.service'"

	// linuxStaticSourceName is the FIB source linux-cp registers for the Linux
	// routes of protocol static or lower, which are the ones typed by hand.
	linuxStaticSourceName = "lcp-rt"
)

// sourcePriorityCheckDecl and linuxRoutesCheckDecl declare the runtime checks in
// fib-vpp's Stage 1 registration, so `show doctor` asks fib-vpp's process.
var (
	sourcePriorityCheckDecl = rpc.DoctorCheckDecl{
		Name:  sourcePriorityCheckName,
		Phase: rpc.DoctorPhaseRuntime,
		Codes: []string{codeSourcePriority},
	}
	linuxRoutesCheckDecl = rpc.DoctorCheckDecl{
		Name:  linuxRoutesCheckName,
		Phase: rpc.DoctorPhaseRuntime,
		Codes: []string{codeLinuxRoute},
	}
)

// sourcePriorityCodeMeta is the explanation `ze show diagnostic` prints for
// codeSourcePriority.
var sourcePriorityCodeMeta = diagnostic.CodeMeta{
	Code:  codeSourcePriority,
	Title: "VPP still prefers every Linux route to Ze's",
	Description: "Ze installs its routes in VPP under a FIB source of its own, `ze-fib-vpp`. VPP gives a source its " +
		"priority once, when the source is registered, and prefers the lower number. An older Ze registered the " +
		"source at 128, which is behind every route VPP copies from Linux, and this Ze uses 16. This WARNING means " +
		"VPP kept running while Ze was upgraded and still holds the older source, so a route Linux learned hides " +
		"Ze's route for the same prefix. Remedy: restart VPP. Ze then connects again, registers the source at 16 " +
		"and installs every route. The restart stops VPP's forwarding until it is ready again.",
	Examples: []string{exampleShowDoctor, "ze show diagnostic doctor-fib-vpp-source-priority"},
}

// linuxRouteCodeMeta is the explanation `ze show diagnostic` prints for
// codeLinuxRoute.
var linuxRouteCodeMeta = diagnostic.CodeMeta{
	Code:  codeLinuxRoute,
	Title: "A Linux route typed by hand hides a route of Ze in VPP",
	Description: "VPP copies Linux routes into its own FIB: the ones through the Linux side of a VPP interface, and " +
		"every `blackhole`, `unreachable` and `prohibit` route. It prefers a copied route of protocol `static`, or " +
		"one typed by hand, to Ze's route for the same prefix. This WARNING names the prefix, the VPP table, and " +
		"whether VPP forwards by the Linux route or drops the traffic. It also appears when VPP did not list its " +
		"routes, because Ze then cannot tell. Remedy: remove the Linux route with the command of the finding, and " +
		"VPP uses Ze's route again. A route that systemd-networkd or netplan writes comes back until it is " +
		"removed from their configuration too.",
	Examples: []string{exampleShowDoctor, "ze show diagnostic doctor-fib-vpp-linux-route"},
}

// sourcePriorityDoctorFindings answers the fib-vpp-source-priority check: one
// warning while VPP holds Ze's source at a priority behind fibSourcePriority.
func sourcePriorityDoctorFindings(f *fibVPP) []rpc.DoctorCheckDiagnostic {
	// refuse-by-default: guards answerDoctorCheck -- with no writer no source was read, and the vpp component reports why VPP is unreachable
	if f == nil {
		return nil
	}
	f.mu.RLock()
	routes := f.routes
	f.mu.RUnlock()
	// refuse-by-default: guards answerDoctorCheck -- a writer over a mock backend holds no VPP, so it has no source
	if routes == nil {
		return nil
	}
	if routes.priority <= fibSourcePriority {
		return nil
	}
	var tb textbuf.Buffer
	tb.Str("fib-vpp: VPP holds Ze's routes at the priority an older Ze gave them (").
		Int(int64(routes.priority)).Str(", now ").Int(fibSourcePriority).
		Str("), so for the same prefix VPP forwards by a route Linux learned and not by Ze's. VPP keeps that " +
			"priority until it restarts. Restart a VPP that systemd does not run the way it was started")
	return []rpc.DoctorCheckDiagnostic{{
		Code:     codeSourcePriority,
		Severity: string(diagnostic.SeverityWarning),
		Message:  tb.String(),
		Fix:      sourcePriorityFix,
	}}
}

// hidingRoute is one Linux route that VPP prefers to Ze's route at key.
type hidingRoute struct {
	key srv6RouteKey
	// drops is true for a route VPP drops the traffic of, false for one it
	// forwards by.
	drops bool
}

// linuxRouteDoctorFindings answers the fib-vpp-linux-routes check: one warning
// for each hiding route, at most labelFindingsMax of them, and a count of the
// rest. A dump that failed is one warning that says so, never silence. Safe for
// concurrent use: it takes f.mu.
func linuxRouteDoctorFindings(f *fibVPP) []rpc.DoctorCheckDiagnostic {
	// refuse-by-default: guards answerDoctorCheck -- with no writer VPP holds no route of this run, and the vpp component reports why VPP is unreachable
	if f == nil {
		return nil
	}
	hiding, err := f.linuxRoutesHidingOurs()
	// refuse-by-default: guards answerDoctorCheck -- the vpp component reports the connection that is gone
	if errors.Is(err, errConnectionLost) {
		return nil
	}
	if err != nil {
		var tb textbuf.Buffer
		tb.Str("fib-vpp: VPP did not list the routes it copied from Linux (").Str(err.Error()).
			Str("), so Ze cannot tell whether one of them hides a route of Ze. Ask again once VPP answers")
		return []rpc.DoctorCheckDiagnostic{linuxRouteFinding(tb.String(), exampleShowDoctor)}
	}

	slices.SortFunc(hiding, func(a, b hidingRoute) int { return compareRouteKeys(a.key, b.key) })
	shown := min(len(hiding), labelFindingsMax)
	var findings []rpc.DoctorCheckDiagnostic
	for _, route := range hiding[:shown] {
		findings = append(findings, linuxRouteFinding(route.message(), route.fix()))
	}
	if rest := len(hiding) - shown; rest > 0 {
		var tb textbuf.Buffer
		tb.Str("fib-vpp: ").Int(int64(rest)).Str(" more Linux routes hide a route of Ze in VPP. " +
			"Remove the ones named above, then ask again")
		findings = append(findings, linuxRouteFinding(tb.String(), exampleShowDoctor))
	}
	return findings
}

// linuxRoutesHidingOurs lists the Linux routes typed by hand that VPP uses in
// place of a route this writer installed. It asks VPP for the routes of that one
// source: they are few, where one request for each route of Ze would be as many
// as the FIB is large. Safe for concurrent use: it takes f.mu, which also orders
// its requests against the writer's on their one channel.
func (f *fibVPP) linuxRoutesHidingOurs() ([]hidingRoute, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.retired {
		return nil, nil
	}
	// A writer over a mock backend holds no VPP to ask.
	if f.routes == nil {
		return nil, nil
	}
	if len(f.installed)+len(f.mplsInstalled) == 0 {
		return nil, nil
	}
	linux, found, err := findFibSource(f.routes.ch, linuxStaticSourceName)
	if err != nil {
		return nil, err
	}
	// refuse-by-default: guards linuxRouteDoctorFindings -- VPP listed every source and has no lcp-rt, so it copies no Linux route
	if !found {
		return nil, nil
	}
	var hiding []hidingRoute
	err = dumpSourceRoutes(f.routes.ch, linux.ID, func(at ipRouteKey, route *ip.IPRouteV2) {
		// VPP answers with the best source of the prefix. Another one, such as
		// its interface route for a connected prefix, hides both routes.
		if route.Src != linux.ID {
			return
		}
		key := srv6RouteKey{prefix: at.prefix, table: at.table}
		if !f.forwardsByIPRouteLocked(key) {
			return
		}
		hiding = append(hiding, hidingRoute{key: key, drops: dropsTraffic(route.Paths)})
	})
	if err != nil {
		return nil, err
	}
	return hiding, nil
}

// forwardsByIPRouteLocked reports whether this writer wants VPP to forward key
// by an IP route or a labeled push it installed. SRv6 steering is ahead of every
// Linux route, so none hides a steered prefix. Caller MUST hold f.mu.
func (f *fibVPP) forwardsByIPRouteLocked(key srv6RouteKey) bool {
	if f.srv6Installed[key] {
		return false
	}
	if f.mplsInstalled[key] {
		return true
	}
	_, installed := f.installed[key]
	return installed
}

// dropsTraffic reports whether VPP drops what a route of paths matches, because
// none of them forwards.
func dropsTraffic(paths []fib_types.FibPath) bool {
	for i := range paths {
		switch paths[i].Type {
		case fib_types.FIB_API_PATH_TYPE_DROP, fib_types.FIB_API_PATH_TYPE_ICMP_UNREACH,
			fib_types.FIB_API_PATH_TYPE_ICMP_PROHIBIT:
			continue
		case fib_types.FIB_API_PATH_TYPE_NORMAL, fib_types.FIB_API_PATH_TYPE_LOCAL,
			fib_types.FIB_API_PATH_TYPE_UDP_ENCAP, fib_types.FIB_API_PATH_TYPE_BIER_IMP,
			fib_types.FIB_API_PATH_TYPE_SOURCE_LOOKUP, fib_types.FIB_API_PATH_TYPE_DVR,
			fib_types.FIB_API_PATH_TYPE_INTERFACE_RX, fib_types.FIB_API_PATH_TYPE_CLASSIFY:
			return false
		default:
			// VPP path types are open. A type Ze does not know is not a drop.
			return false
		}
	}
	return true
}

// message names the prefix, its table and what VPP does with the traffic.
func (r *hidingRoute) message() string {
	var tb textbuf.Buffer
	tb.Str("fib-vpp: a route typed by hand in Linux for ").Str(r.key.prefix.String()).
		Str(" hides Ze's route in IP table ").Uint32(r.key.table)
	if r.drops {
		tb.Str(". It is a blackhole, unreachable or prohibit route, so VPP drops the traffic for this prefix")
	} else {
		tb.Str(", so VPP forwards the prefix by the next hop of the Linux route")
	}
	tb.Str(". A route that systemd-networkd or netplan writes comes back, so remove it from their configuration too")
	return tb.String()
}

// fix is the command that removes the Linux route. The main table of Linux is
// VPP table 0. Another table is named, because the plain command would remove
// the route of the main table.
func (r *hidingRoute) fix() string {
	var tb textbuf.Buffer
	tb.Str("ip route del ").Str(r.key.prefix.String())
	if r.key.table != 0 {
		tb.Str(" table ").Uint32(r.key.table)
	}
	return tb.String()
}

// linuxRouteFinding is one codeLinuxRoute warning carrying message and fix.
func linuxRouteFinding(message, fix string) rpc.DoctorCheckDiagnostic {
	return rpc.DoctorCheckDiagnostic{
		Code:     codeLinuxRoute,
		Severity: string(diagnostic.SeverityWarning),
		Message:  message,
		Fix:      fix,
	}
}
