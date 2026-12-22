// Design: docs/architecture/doctor-and-health-checks.md -- fib-p4's runtime doctor check
// Overview: fibp4.go -- processEvent, whose refusals this check reports
// Related: register.go -- declares this check at Stage 1 and answers it
// Related: register_doctor.go -- registers the explanation of the code this check reports
//
// The fib-p4-refused-routes check reports each route of a network instance that
// fib-p4 refused, because the P4 switch has one forwarding table and it holds
// the main table, and each route that named no table. It runs in the runtime
// phase through fib-p4's own doctor callback, because the refusals live in
// fib-p4's process, which may be a forked one.
package fibp4

import (
	"cmp"
	"net/netip"
	"slices"

	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	// refusedRoutesCheckName is the runtime doctor check fib-p4 answers itself.
	refusedRoutesCheckName = "fib-p4-refused-routes"

	// codeRouteRefused names a route that does not name the main table.
	codeRouteRefused = "doctor-fib-p4-route-refused"

	// refusedFindingsMax bounds the refused routes one answer lists; the rest
	// are counted in one more finding.
	refusedFindingsMax = 32

	// routeRefusedFix replaces fib-p4 with a writer that has a place for the
	// routes of a network instance. fib-p4 stops, and its findings with it.
	routeRefusedFix = "set fib kernel, delete fib p4, then commit"

	// showDoctor is the command that lists the findings of this check.
	showDoctor = "ze show doctor"
)

// refusedRoutesCheckDecl declares the runtime check in fib-p4's Stage 1
// registration, so `show doctor` asks fib-p4's process for it.
var refusedRoutesCheckDecl = rpc.DoctorCheckDecl{
	Name:  refusedRoutesCheckName,
	Phase: rpc.DoctorPhaseRuntime,
	Codes: []string{codeRouteRefused},
}

// routeRefusedCodeMeta is the explanation `ze show diagnostic` prints for
// codeRouteRefused.
var routeRefusedCodeMeta = diagnostic.CodeMeta{
	Code:  codeRouteRefused,
	Title: "fib-p4 refused a route that does not name the main table",
	Description: "The P4 switch has one forwarding table and it holds the main table, so fib-p4 takes the routes of the " +
		"main table alone. This ERROR means a route of another table was announced, and fib-p4 did not program it: by its " +
		"prefix alone it would replace the main table's route. Remedy: use a writer that keeps each table apart. In the " +
		"configuration editor run `set fib kernel` and `delete fib p4`, then commit. When `interface backend` is `vpp`, " +
		"run `set fib vpp` in place of `set fib kernel`. The finding also clears when the route is withdrawn. A route that " +
		"names no table is refused too, because Ze does not guess it. Its remedy is in the external plugin that " +
		"publishes the route, which must send its table-id: `ze show plugin list` shows the plugins.",
	Examples: []string{showDoctor, "ze show fib p4", "ze show diagnostic doctor-fib-p4-route-refused"},
}

// refusedRoute names a route fib-p4 refused, by its prefix and route table.
type refusedRoute struct {
	prefix netip.Prefix
	table  uint32
}

// refusedRoutes holds each announced route fib-p4 refused for its table. The
// fibP4 that owns it guards it with its mu.
type refusedRoutes map[refusedRoute]bool

// note records the refused route c announces, or drops the one c withdraws. A
// change of the main table never reaches it: the same prefix there is another
// route.
func (r refusedRoutes) note(c *incomingChange) {
	key := refusedRoute{prefix: c.Prefix.Masked(), table: c.TableID}
	switch c.Action.Verb() {
	case routeaction.VerbInstall, routeaction.VerbReplace:
		r[key] = true
	case routeaction.VerbRemove:
		delete(r, key)
	case routeaction.VerbSkip:
		// An unknown action announces no route and withdraws none.
	default:
		panic("BUG: invalid normalized route verb")
	}
}

// findings is one error for each refused route, by table then prefix, at most
// refusedFindingsMax of them, and a count of the rest.
func (r refusedRoutes) findings() []rpc.DoctorCheckDiagnostic {
	routes := make([]refusedRoute, 0, len(r))
	for route := range r {
		routes = append(routes, route)
	}
	slices.SortFunc(routes, func(a, b refusedRoute) int {
		if c := cmp.Compare(a.table, b.table); c != 0 {
			return c
		}
		return a.prefix.Compare(b.prefix)
	})
	shown := min(len(routes), refusedFindingsMax)
	var findings []rpc.DoctorCheckDiagnostic
	for _, route := range routes[:shown] {
		var tb textbuf.Buffer
		tb.Str("fib-p4: route ").Str(route.prefix.String())
		if route.table == 0 {
			tb.Str(" was refused, so it is not programmed: ").Str(sysribevents.ErrNoTable.Problem())
			findings = append(findings, routeRefusedFinding(tb.String(), sysribevents.ErrNoTable.Fix()))
			continue
		}
		tb.Str(" in route table ").Uint32(route.table).
			Str(" was refused, so it is not programmed: the P4 switch has one forwarding table and it holds the main table")
		findings = append(findings, routeRefusedFinding(tb.String(), routeRefusedFix))
	}
	if rest := len(routes) - shown; rest > 0 {
		var tb textbuf.Buffer
		tb.Str("fib-p4: ").Int(int64(rest)).Str(" more routes outside the main table were refused")
		findings = append(findings, routeRefusedFinding(tb.String(), routeRefusedFix))
	}
	return findings
}

// routeRefusedFinding is one codeRouteRefused error carrying message and fix.
func routeRefusedFinding(message, fix string) rpc.DoctorCheckDiagnostic {
	return rpc.DoctorCheckDiagnostic{
		Code:     codeRouteRefused,
		Severity: string(diagnostic.SeverityError),
		Message:  message,
		Fix:      fix,
	}
}
