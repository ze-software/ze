// Design: docs/architecture/testing/interop.md -- BGP aggregation between a contributor and another AS.
// Related: check_aggregate_frr_predicate.go -- the decisions made on each answer.
// Related: register_aggregate_frr.go -- the scenario's name, prefixes and registration.
//
// FRR 10.7.1 facts this checker relies on, by function. Most of them were read
// through a summarizing reader, so each check carries the text it searched.
//   - bgpd/bgp_route.c: route_vty_out_detail prints atomicAggregate only when it
//     is set, and aggregatorAs and aggregatorId only for an accepted AGGREGATOR.
//   - bgpd/bgp_route.c: bgp_show_table prints a whole table with its vrfId and
//     routerId even when it is empty, so a table can prove an absence.
//   - bgpd/bgp_route.c: bgp_static_set runs `network` and `no network` at once.
//   - bgpd/bgp_dump.c: bgp_dump_packet writes each received UPDATE before
//     bgp_update judges it, so a route FRR refused is still in the dump.
package bgp

import (
	"context"
	"errors"
	"net/netip"
	"time"

	"github.com/ze-software/ze/internal/le/interoplab"
)

// checkAggregateFRR follows one configured aggregate through its life at its
// default, with no brief-origin-as: what the peer outside the contributing AS
// receives, what the contributor does not, what the kernel does with it, and
// that all of it leaves with the contributor.
//
// RFC 9774 Section 6.2: "An aggregate prefix SHOULD NOT be announced to the contributing ASes."
// Ze's export filter sets next-hop:self, so the aggregate would leave with a
// next hop A accepts. Without it RFC 4271 Section 5.1.3 withholds the route from
// A whatever the Section 6.2 code does, and the absence would prove nothing.
//
// MUTATION: aggregateWithheldFrom answering false for a known AS must fail
// assertion 8, and publishAggregateRoute and aggregateBestChange without a
// RouteType must fail assertion 6.
func checkAggregateFRR(ctx context.Context, check *interoplab.CheckContext) error {
	fail := func(assertion int, cause error) error {
		return checkerFailure(ctx, check.Lab, aggregateFRRScenario, assertion, cause)
	}
	if !check.Network.IPv4.IsValid() {
		return fail(1, errors.New("the aggregation scenario has no selected IPv4 network"))
	}
	zeAddress := networkHostAddress(check.Network, 2)
	ze := netip.MustParseAddr(zeAddress)
	contributor := netip.MustParseAddr(networkHostAddress(check.Network, 3))

	// Assertions 1 and 2. Both peers run the release whose output is read, and
	// both sessions are up.
	for _, peer := range []string{peerFRR, peerFRRSink} {
		if err := (bestRouteTransitFRRNative{}).version(ctx, check.Lab, peer); err != nil {
			return fail(1, err)
		}
		if err := waitFRRNeighborEstablished(ctx, check.Lab, peer, zeAddress); err != nil {
			return fail(2, err)
		}
	}

	// Assertion 3. B holds the aggregate Ze made.
	if err := waitAggregateFRR(ctx, check.Lab, peerFRRSink, aggregateShowRoute(aggregatePrefix), "the aggregate at FRR B",
		func(output string) error { return requireAggregateReceived(output, ze) }); err != nil {
		return fail(3, err)
	}
	// Assertion 4. Ze suppresses no more specific route, and B holds A's.
	for _, prefix := range []string{aggregateSpecific, aggregateSurvivor} {
		if err := waitAggregateFRR(ctx, check.Lab, peerFRRSink, aggregateShowRoute(prefix), "A's route "+prefix+" at FRR B",
			func(output string) error {
				return requireBestRouteTransitFRRRoute(output, prefix, aggregatePathZeA, ze)
			}); err != nil {
			return fail(4, err)
		}
	}
	// Assertion 5. The reading assertion 8 makes of A's dump finds the aggregate
	// in B's, so assertion 8 looks for the form Ze really sends.
	if err := requireAggregateDump(ctx, check.Lab, peerFRRSink, aggregatePrefix); err != nil {
		return fail(5, err)
	}

	// Assertion 6. RFC 9774 Section 6.3: Ze's kernel discards what only the
	// aggregate covers, and forwards what A's route covers.
	survivor := aggregateKernelRoute{prefix: aggregateSurvivor, want: kernelRouteForwarded, gateway: contributor}
	if err := waitAggregateKernel(ctx, check.Lab, "the aggregate and its contributor in Ze's kernel", []aggregateKernelRoute{
		{prefix: aggregatePrefix, want: kernelRouteDiscard},
		{prefix: aggregateSpecific, want: kernelRouteForwarded, gateway: contributor},
		survivor,
	}); err != nil {
		return fail(6, err)
	}

	// Assertion 7. B starts the control only now, after it holds the aggregate,
	// so a table of A's that holds the control is later than the aggregate.
	if _, err := check.Lab.Exec(ctx, peerFRRSink, aggregateNetworkCommand(aggregateBAS, "network "+aggregateControl), nil); err != nil {
		return fail(7, err)
	}
	if err := waitAggregateFRR(ctx, check.Lab, peerFRR, aggregateShowRoute(aggregateControl), "B's control route at FRR A",
		func(output string) error {
			return requireBestRouteTransitFRRRoute(output, aggregateControl, aggregatePathZeB, ze)
		}); err != nil {
		return fail(7, err)
	}

	// Assertion 8. A was not sent the aggregate. Ze owes no order between two
	// prefixes, so the answer is read again after a hold.
	if err := requireAggregateWithheld(ctx, check.Lab); err != nil {
		return fail(8, err)
	}
	if err := holdAggregate(ctx); err != nil {
		return fail(8, err)
	}
	if err := requireAggregateWithheld(ctx, check.Lab); err != nil {
		return fail(8, err)
	}

	// Assertions 9 and 10. The last contributor leaves, and the aggregate with
	// it. A's other route stays in both tables, so its session and Ze's kernel
	// programming are alive in the very answer that shows the absence.
	if _, err := check.Lab.Exec(ctx, peerFRR, aggregateNetworkCommand(aggregateAAS, "no network "+aggregateSpecific), nil); err != nil {
		return fail(9, err)
	}
	if err := waitAggregateFRR(ctx, check.Lab, peerFRRSink, showTableJSON, "the aggregate and its contributor leaving FRR B",
		func(output string) error {
			return requireFRRTablePrefixes(output, []string{aggregateSurvivor}, []string{aggregatePrefix, aggregateSpecific})
		}); err != nil {
		return fail(9, err)
	}
	if err := waitAggregateKernel(ctx, check.Lab, "the aggregate and its contributor leaving Ze's kernel", []aggregateKernelRoute{
		{prefix: aggregatePrefix, want: kernelRouteUnspecified},
		{prefix: aggregateSpecific, want: kernelRouteUnspecified},
		survivor,
	}); err != nil {
		return fail(10, err)
	}

	// Assertion 11. The withdrawal sent A no aggregate either.
	if err := requireAggregateWithheld(ctx, check.Lab); err != nil {
		return fail(11, err)
	}
	return nil
}

// requireAggregateWithheld reads A once: its table and every UPDATE it received
// hold B's control route and not the aggregate. The dump decides whether Ze
// sent it, because a route A refused never reaches the table.
func requireAggregateWithheld(ctx context.Context, lab interoplab.CheckerLab) error {
	table, err := lab.Query(ctx, peerFRR, []string{cmdVtysh, "-c", showTableJSON}, nil)
	if err != nil {
		return err
	}
	if err := requireFRRTablePrefixes(table, []string{aggregateControl}, []string{aggregatePrefix}); err != nil {
		return interoplab.WithSearchedOutput(err, table)
	}
	return requireAggregateDump(ctx, lab, peerFRR, aggregateControl, aggregatePrefix)
}

// requireAggregateDump reads once every UPDATE peer received. FRR writes an
// UPDATE to the dump before it installs the route, so a caller that waited for
// present in peer's table needs no second wait here.
func requireAggregateDump(ctx context.Context, lab interoplab.CheckerLab, peer, present string, absent ...string) error {
	dump, err := lab.Query(ctx, peer, []string{"sh", shellErrexitCommand, aggregateUpdateDumpHex}, nil)
	if err != nil {
		return err
	}
	if err := requireDumpAnnounced(dump, present, absent...); err != nil {
		return interoplab.WithSearchedOutput(err, dump)
	}
	return nil
}

func waitAggregateFRR(ctx context.Context, lab interoplab.CheckerLab, peer, vtysh, description string, verdict func(string) error) error {
	return waitPeerVerdict(ctx, lab, peer, []string{cmdVtysh, "-c", vtysh}, aggregateWait, time.Second, description, verdict)
}

// waitAggregateKernel reads the whole IPv4 table in text, the form
// bgp-rfc7999-blackhole-frr already reads a discard route in.
func waitAggregateKernel(ctx context.Context, lab interoplab.CheckerLab, description string, wants []aggregateKernelRoute) error {
	return waitPeerVerdict(ctx, lab, "ze", []string{fibDepthCmdIP, fibDepthFlagIPv4, ipObjectRoute, ipActionShow}, aggregateWait, time.Second,
		description, func(output string) error { return requireKernelPrefixRoutes(output, wants) })
}

func aggregateShowRoute(prefix string) string {
	return "show bgp ipv4 unicast " + prefix + frrJSONSuffix
}

func aggregateNetworkCommand(asn, statement string) []string {
	return []string{
		cmdVtysh, "-c", frrConfigureTerminal, "-c", "router bgp " + asn,
		"-c", frrAddressFamilyIPv4Unicast, "-c", statement,
	}
}

// holdAggregate waits aggregateHold, or until ctx ends. A's dump is cumulative,
// so the reading after the hold sees every UPDATE that arrived during it.
func holdAggregate(ctx context.Context) error {
	hold := time.NewTimer(aggregateHold)
	defer hold.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-hold.C:
		return nil
	}
}
