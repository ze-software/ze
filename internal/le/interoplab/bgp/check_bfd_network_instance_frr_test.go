// Design: docs/architecture/testing/interop.md -- unit checks for the static next-hop BFD network-instance FRR checker.
// Related: check_bfd_network_instance_frr.go -- the predicates judged here.
package bgp

import (
	"strings"
	"testing"
)

// bfdInstanceFRRCheckerBranches drives every parser and judge of
// bfd-network-instance-frr in both passing and failing directions.
//
// VALIDATES: the checker accepts exactly 1 Ze session in `red` with refcount 1,
// checks discriminator preservation and new packets after VRF recreation, checks
// 0 sessions after control reload, checks FRR's single session state, and checks
// kernel route presence/absence by exact prefix token.
// PREVENTS: false passes when a session opens in `default`, changes discriminator
// on VRF recreation, stays present after reload, or matches a prefix substring.
// MUTATION: drop the LocalDiscr comparison in requireBFDInstanceFRRBack.
func bfdInstanceFRRCheckerBranches(t *testing.T) {
	const (
		frr  = "172.30.0.3"
		ze   = "172.30.0.2"
		good = `[{"peer":"172.30.0.3","network-instance":"red","state":"up","local-discriminator":7,"refcount":1,"rx-packets":20}]`
	)

	row, err := parseBFDInstanceFRRRow(good, frr)
	if err != nil {
		t.Fatal(err)
	}
	want := bfdInstanceFRRRow{Peer: frr, Instance: bfdInstanceName, State: bfdSharedUp, LocalDiscr: 7, Refcount: 1, RxPackets: 20}
	if row != want {
		t.Fatalf("row = %+v, want %+v", row, want)
	}

	parse := func(output string) error {
		_, err := parseBFDInstanceFRRRow(output, frr)
		return err
	}
	one := strings.Trim(good, "[]")
	judgeAggregateCases(t, []aggregateVerdictCase{
		{"wrong instance", parse(strings.Replace(good, `"red"`, `"default"`, 1)), false},
		{"wrong peer", parse(strings.Replace(good, frr, "172.30.0.4", 1)), false},
		{"wrong refcount", parse(strings.Replace(good, `"refcount":1`, `"refcount":2`, 1)), false},
		{"no session", parse("[]"), false},
		{"two sessions", parse("[" + one + "," + one + "]"), false},
		{"invalid json", parse("not json"), false},
	})

	down := row
	down.State = bfdSharedDown
	back := row
	back.RxPackets = down.RxPackets + bfdInstanceNewPackets
	otherDiscr := back
	otherDiscr.LocalDiscr++
	zeroDiscr := back
	zeroDiscr.LocalDiscr = 0
	stillDown := back
	stillDown.State = bfdSharedDown
	judgeAggregateCases(t, []aggregateVerdictCase{
		{"same session back", requireBFDInstanceFRRBack(row, down, back), true},
		{"new discriminator", requireBFDInstanceFRRBack(row, down, otherDiscr), false},
		{"zero discriminator", requireBFDInstanceFRRBack(row, down, zeroDiscr), false},
		{"no new packets", requireBFDInstanceFRRBack(row, down, row), false},
		{"still down", requireBFDInstanceFRRBack(row, down, stillDown), false},
	})

	const (
		releasedAdminDown = `[{"peer":"172.30.0.3","network-instance":"red","state":"admin-down","local-discriminator":7,"refcount":0,"rx-packets":20}]`
		releasedStillUp   = `[{"peer":"172.30.0.3","network-instance":"red","state":"up","local-discriminator":7,"refcount":0,"rx-packets":20}]`
	)
	judgeAggregateCases(t, []aggregateVerdictCase{
		{"zero sessions", requireZeBFDSessionReleased("[]"), true},
		{"released admin-down refcount 0", requireZeBFDSessionReleased(releasedAdminDown), true},
		{"active session remains", requireZeBFDSessionReleased(good), false},
		{"refcount 0 but still up", requireZeBFDSessionReleased(releasedStillUp), false},
		{"invalid json", requireZeBFDSessionReleased(""), false},
	})

	const (
		frrUp   = `[{"peer":"172.30.0.2","status":"up"}]`
		frrDown = `[{"peer":"172.30.0.2","status":"down"}]`
	)
	judgeAggregateCases(t, []aggregateVerdictCase{
		{"FRR up", requireFRROneBFDSession(frrUp, ze, bfdSharedUp), true},
		{"FRR down", requireFRROneBFDSession(frrDown, ze, bfdSharedDown), true},
		{"FRR down want up", requireFRROneBFDSession(frrDown, ze, bfdSharedUp), false},
		{"FRR up want down", requireFRROneBFDSession(frrUp, ze, bfdSharedDown), false},
		{"FRR wrong peer", requireFRROneBFDSession(frrUp, "172.30.0.9", bfdSharedUp), false},
		{"FRR zero peers", requireFRROneBFDSession("[]", ze, bfdSharedUp), false},
		{"FRR two peers", requireFRROneBFDSession(`[{"peer":"172.30.0.2","status":"up"},{"peer":"172.30.0.9","status":"up"}]`, ze, bfdSharedUp), false},
	})

	const (
		tableWithRoute    = "10.99.0.0/24 via 172.30.0.3 dev eth0 proto 250 metric 10\nunreachable default metric 4278198272\n"
		tableWithoutRoute = "10.99.0.0/25 via 172.30.0.3 dev eth0 proto 250 metric 10\nunreachable default metric 4278198272\n"
	)
	judgeAggregateCases(t, []aggregateVerdictCase{
		{"route present", requireKernelRouteState(tableWithRoute, true), true},
		{"route absent", requireKernelRouteState(tableWithoutRoute, false), true},
		{"route missing when wanted", requireKernelRouteState(tableWithoutRoute, true), false},
		{"route present when unwanted", requireKernelRouteState(tableWithRoute, false), false},
	})
}
