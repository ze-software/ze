// Design: docs/functional-tests.md -- what Ze reports when VPP does not answer
// Related: vpp_fixture_wedged.go -- the rig: the silent stub, the daemon and the readers
// Related: register_vpp_wedged.go -- the names the .ci files run

package fixture

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
)

const (
	wedgedShowFIB      = "show fib vpp"
	wedgedShowStatic   = "show rib static"
	wedgedShowWarnings = "show warnings"
	wedgedRoutesKey    = "routes"
	// wedgedNotKnown is the reason for a request VPP left unanswered.
	wedgedNotKnown = "VPP did not answer, so Ze does not know if VPP has this route"
	// wedgedNotSent is the reason for the requests that wait behind it.
	wedgedNotSent = "VPP did not answer the request for another route, so Ze did not send this one"
	// The routes of the two route tests. The first is there before VPP is silent.
	wedgedRouteBefore = "10.21.0.0/24"
	wedgedRouteAsked  = "10.22.0.0/24"
	wedgedRouteBehind = "10.23.0.0/24"
	wedgedRouteAfter  = "10.24.0.0/24"
)

// wedgedRoutes answers one static route for each prefix and next-hop pair.
func wedgedRoutes(pairs ...[2]string) string {
	var routes strings.Builder
	for _, pair := range pairs {
		routes.WriteString("route " + pair[0] + " { next { hop " + pair[1] + " { } } } ")
	}
	return routes.String()
}

// wedgedProgrammed reports whether every prefix has a row without a skip reason.
func wedgedProgrammed(rows []map[string]any, prefixes ...string) bool {
	return !slices.ContainsFunc(prefixes, func(prefix string) bool {
		row := wedgedRow(rows, columnPrefix, prefix)
		return row == nil || wedgedSkipReason(row) != ""
	})
}

// wedgedFIBReports drives a main-table route into fib-vpp while VPP does not
// answer the request for it.
func wedgedFIBReports(ctx context.Context, args []string) error {
	const (
		counter = "ze_fibvpp_reply_timeouts_total"
		finding = "doctor-fib-vpp-route-failed"
		hop     = "10.0.0.1"
	)
	body := func(routes string) string {
		return "connected {}\n" +
			"interface { backend vpp; dummy vpp-route0 { unit 0 { ipv4 { address [ 10.0.0.2/24 ]; } } } }\n" +
			"static { table default { " + routes + "} }\nfib { vpp { } }\n"
	}
	before := [2]string{wedgedRouteBefore, hop}
	rig, stop, err := startWedgedVPP(ctx, args, vppMsgIPRouteAddDelV2, body(wedgedRoutes(before)))
	if err != nil {
		return err
	}
	defer stop()
	if _, err := rig.awaitRows(ctx, wedgedShowFIB, wedgedRoutesKey, "the route from before is not in VPP", func(rows []map[string]any) bool {
		return wedgedProgrammed(rows, wedgedRouteBefore)
	}); err != nil {
		return err
	}
	if err := rig.nothingCounted(ctx, counter); err != nil {
		return err
	}

	if err := rig.silence(); err != nil {
		return err
	}
	if err := rig.reloaded(ctx, body(wedgedRoutes(before, [2]string{wedgedRouteAsked, hop}))); err != nil {
		return err
	}
	rows, err := rig.awaitRows(ctx, wedgedShowFIB, wedgedRoutesKey, "the unanswered route is not reported", func(rows []map[string]any) bool {
		row := wedgedRow(rows, columnPrefix, wedgedRouteAsked)
		return row != nil && row["skipped"] == true && strings.Contains(wedgedSkipReason(row), wedgedNotKnown)
	})
	if err != nil {
		return err
	}
	if !wedgedProgrammed(rows, wedgedRouteBefore) {
		return fmt.Errorf("the route VPP has is reported too: %v", rows)
	}
	findings, err := rig.findings(ctx)
	if err != nil {
		return err
	}
	if wedgedFinding(findings, finding, true, wedgedRouteAsked, "VPP did not answer") == nil {
		return fmt.Errorf("show doctor has no %s for %s with a fix: %v", finding, wedgedRouteAsked, findings)
	}
	if wedgedFinding(findings, finding, false, wedgedRouteBefore) != nil {
		return fmt.Errorf("show doctor reports the route VPP has: %v", findings)
	}
	counted, err := rig.awaitCounted(ctx, counter)
	if err != nil {
		return err
	}
	if err := rig.answersWhileSilent(ctx); err != nil {
		return err
	}

	// A change of the route is what makes fib-vpp ask for it again.
	if err := rig.answerAgain(); err != nil {
		return err
	}
	if err := rig.reloaded(ctx, body(wedgedRoutes(before, [2]string{wedgedRouteAsked, "10.0.0.3"}))); err != nil {
		return err
	}
	if _, err := rig.awaitRows(ctx, wedgedShowFIB, wedgedRoutesKey, "the route is still reported after VPP answered", func(rows []map[string]any) bool {
		return wedgedProgrammed(rows, wedgedRouteBefore, wedgedRouteAsked)
	}); err != nil {
		return err
	}
	if err := rig.sentAnswered(wedgedRouteAsked); err != nil {
		return err
	}
	if findings, err = rig.findings(ctx); err != nil {
		return err
	}
	if wedgedFinding(findings, finding, false) != nil {
		return fmt.Errorf("show doctor still has %s after VPP answered: %v", finding, findings)
	}
	if err := rig.recovered(ctx, counter, counted); err != nil {
		return err
	}
	return importSay("fib-vpp reported the route VPP did not answer for, and took it back when VPP answered")
}

// wedgedStaticReports commits two static routes of a named table while VPP
// answers no request for a route.
func wedgedStaticReports(ctx context.Context, args []string) error {
	const (
		counter = "ze_static_vpp_reply_timeouts_total"
		finding = "doctor-static-route-skipped"
		warning = "doctor-static-vpp-timeout"
	)
	body := func(prefixes ...string) string {
		const hop = "192.0.2.1"
		pairs := make([][2]string, 0, 1+len(prefixes))
		pairs = append(pairs, [2]string{prefixTenTwenty, hop})
		for _, prefix := range prefixes {
			pairs = append(pairs, [2]string{prefix, hop})
		}
		return "interface { backend vpp; }\n" +
			"routing { table blue { id 171; static { " + wedgedRoutes(pairs...) + "} } }\n"
	}
	rig, stop, err := startWedgedVPP(ctx, args, "ip_route_add_del", body())
	if err != nil {
		return err
	}
	defer stop()
	// The first apply can run before VPP is connected, so the route from before
	// comes with a commit.
	if err := rig.reloaded(ctx, body(wedgedRouteBefore)); err != nil {
		return err
	}
	if _, err := rig.awaitRows(ctx, wedgedShowStatic, wedgedRoutesKey, "the route from before is not in VPP", func(rows []map[string]any) bool {
		return wedgedSelected(rows, wedgedRouteBefore)
	}); err != nil {
		return err
	}
	if err := rig.nothingCounted(ctx, counter); err != nil {
		return err
	}

	if err := rig.silence(); err != nil {
		return err
	}
	if err := rig.reloaded(ctx, body(wedgedRouteBefore, wedgedRouteAsked, wedgedRouteBehind)); err != nil {
		return err
	}
	rows, err := rig.rows(ctx, wedgedShowStatic, wedgedRoutesKey)
	if err != nil {
		return err
	}
	if !wedgedSelected(rows, wedgedRouteBefore) {
		return fmt.Errorf("the route VPP has did not stay as it was: %v", rows)
	}
	if err := wedgedStaticReasons(rows); err != nil {
		return err
	}
	counted, err := rig.awaitCounted(ctx, counter)
	if err != nil {
		return err
	}
	if counted != 1 {
		return fmt.Errorf("one commit met %d missing answers, want 1: static did not stop at the first", counted)
	}
	// static reports through a queue, so the warning can come after the commit.
	if _, err := rig.awaitRows(ctx, wedgedShowWarnings, fieldWarnings, "the warning is not raised", func(rows []map[string]any) bool {
		return wedgedFinding(rows, warning, true) != nil
	}); err != nil {
		return err
	}
	findings, err := rig.findings(ctx)
	if err != nil {
		return err
	}
	if wedgedFinding(findings, finding, false, wedgedRouteAsked, wedgedRouteBehind, wedgedNotKnown) == nil {
		return fmt.Errorf("show doctor has no %s for both routes: %v", finding, findings)
	}
	if err := rig.answersWhileSilent(ctx); err != nil {
		return err
	}

	// The next commit that changes a static route sends the open ones again.
	if err := rig.answerAgain(); err != nil {
		return err
	}
	if err := rig.reloaded(ctx, body(wedgedRouteBefore, wedgedRouteAsked, wedgedRouteBehind, wedgedRouteAfter)); err != nil {
		return err
	}
	if rows, err = rig.rows(ctx, wedgedShowStatic, wedgedRoutesKey); err != nil {
		return err
	}
	for _, prefix := range []string{wedgedRouteBefore, wedgedRouteAsked, wedgedRouteBehind, wedgedRouteAfter} {
		if !wedgedSelected(rows, prefix) {
			return fmt.Errorf("%s is not in VPP after VPP answered: %v", prefix, rows)
		}
		if err := rig.sentAnswered(prefix); err != nil {
			return err
		}
	}
	if _, err := rig.awaitRows(ctx, wedgedShowWarnings, fieldWarnings, "the warning is not cleared", func(rows []map[string]any) bool {
		return wedgedFinding(rows, warning, false) == nil
	}); err != nil {
		return err
	}
	if findings, err = rig.findings(ctx); err != nil {
		return err
	}
	if wedgedFinding(findings, finding, false) != nil {
		return fmt.Errorf("show doctor still has %s after VPP answered: %v", finding, findings)
	}
	if err := rig.recovered(ctx, counter, counted); err != nil {
		return err
	}
	return importSay("static reported the routes VPP did not answer for, and sent them again at the next commit")
}

// wedgedSelected reports whether static has the path of prefix in VPP.
func wedgedSelected(rows []map[string]any, prefix string) bool {
	return wedgedProgrammed(rows, prefix) && wedgedRow(rows, columnPrefix, prefix)["selected"] == true
}

// wedgedStaticReasons checks the two routes of the commit VPP left open: one was
// asked and not answered, the other was not sent. static owns which is which.
func wedgedStaticReasons(rows []map[string]any) error {
	reasons := []string{
		wedgedSkipReason(wedgedRow(rows, columnPrefix, wedgedRouteAsked)),
		wedgedSkipReason(wedgedRow(rows, columnPrefix, wedgedRouteBehind)),
	}
	for _, want := range []string{wedgedNotKnown, wedgedNotSent} {
		if !slices.ContainsFunc(reasons, func(reason string) bool { return strings.Contains(reason, want) }) {
			return fmt.Errorf("no route of the commit says %q: %q", want, reasons)
		}
	}
	return nil
}

// wedgedIfaceCommitReports commits a second loopback with an address while VPP
// does not answer the request for the address.
func wedgedIfaceCommitReports(ctx context.Context, args []string) error {
	const (
		counter = "ze_iface_backend_timeouts_total"
		message = "sw_interface_add_del_address"
		show    = "show interface"
		key     = "interfaces"
		name    = fieldName
		second  = "lo1"
		base    = "interface { backend vpp; dummy lo0 { } }\n"
		added   = "interface { backend vpp; dummy lo0 { } dummy " + second + " { unit 0 { ipv4 { address [ 10.42.0.1/32 ]; } } } }\n"
	)
	rig, stop, err := startWedgedVPP(ctx, args, message, base)
	if err != nil {
		return err
	}
	defer stop()
	if _, err := rig.awaitRows(ctx, show, key, "the interface from before is not in VPP", func(rows []map[string]any) bool {
		return wedgedRow(rows, name, "lo0") != nil
	}); err != nil {
		return err
	}
	if err := rig.nothingCounted(ctx, counter); err != nil {
		return err
	}

	if err := rig.silence(); err != nil {
		return err
	}
	_, completed, err := rig.reload(ctx, added)
	if err != nil {
		return err
	}
	if completed {
		return errors.New("the commit was accepted, and VPP did not answer for its address")
	}
	refusal, err := rig.awaitRefusal(ctx, "VPP did not answer within the limit", "ze show doctor, then commit again when VPP answers")
	if err != nil {
		return err
	}
	if strings.Contains(refusal, context.DeadlineExceeded.Error()) {
		return fmt.Errorf("the refusal names a missed deadline and not VPP: %s", refusal)
	}
	if err := rig.awaitUndone(ctx); err != nil {
		return err
	}
	// The undo removes the address too, and VPP can leave that open as well.
	counted, err := rig.awaitCounted(ctx, counter)
	if err != nil {
		return err
	}
	rows, err := rig.rows(ctx, show, key)
	if err != nil {
		return fmt.Errorf("while VPP is silent: %w", err)
	}
	if wedgedRow(rows, name, second) != nil {
		return fmt.Errorf("%s is still there after the refused commit: %v", second, rows)
	}
	if err := rig.answersWhileSilent(ctx); err != nil {
		return err
	}

	if err := rig.answerAgain(); err != nil {
		return err
	}
	if err := rig.reloaded(ctx, added); err != nil {
		return err
	}
	if rows, err = rig.rows(ctx, show, key); err != nil {
		return err
	}
	if !strings.Contains(fmt.Sprint(wedgedRow(rows, name, second)), "10.42.0.1") {
		return fmt.Errorf("%s has no address in VPP after VPP answered: %v", second, rows)
	}
	if err := rig.recovered(ctx, counter, counted); err != nil {
		return err
	}
	return importSay("the interface commit VPP did not answer was refused and undone, and accepted when VPP answered")
}
