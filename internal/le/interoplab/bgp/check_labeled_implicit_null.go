// Design: docs/architecture/testing/interop.md -- a labeled-unicast route received with Implicit NULL.
// Related: check_labeled_implicit_null_predicate.go -- the decisions made on each answer.
// Related: register_labeled_implicit_null.go -- the scenario's name, prefixes and registration.
//
// FRR 10.7.1 facts this checker relies on, by function:
//   - bgpd/bgp_route.c: bgp_lu_need_null_label picks Implicit NULL for a route of
//     `network`, unless the address family is configured for Explicit NULL, and
//     bgp_lu_handle_label_allocation stores it as the route's local label.
//   - bgpd/bgp_label.c: bgp_adv_label sends that local label, except to a
//     neighbor whose next hop FRR leaves unchanged.
package bgp

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"time"

	"github.com/ze-software/ze/internal/le/interoplab"
)

// checkLabeledImplicitNull follows the label FRR gives its own prefix, 3, from
// the UPDATE to Ze's kernel, for IPv4 and IPv6. Ze shows the label it received
// and installs the prefix without it. A route with an ordinary label, received
// from a second peer, is installed with that label.
//
// RFC 3032 Section 2.1: "A value of 3 represents the \"Implicit NULL Label\".
// This is a label that an LSR may assign and distribute, but which never
// actually appears in the encapsulation."
//
// MUTATION: imposedLabels (sysrib ldp_binding.go) returning its input unchanged
// must fail assertion 3 or 5, because the system RIB's publication check refuses
// label 3 and stops the plugin. imposedLabels returning nil for a stack without
// label 3 must fail assertion 5 on the control routes.
func checkLabeledImplicitNull(ctx context.Context, check *interoplab.CheckContext) error {
	fail := func(assertion int, cause error) error {
		return checkerFailure(ctx, check.Lab, labeledImplicitNullScenario, assertion, cause)
	}
	if !check.Network.IPv4.IsValid() {
		return fail(1, errors.New("the scenario has no selected IPv4 network"))
	}
	if !check.Network.IPv6.IsValid() {
		return fail(1, errors.New("the scenario has no selected IPv6 network"))
	}
	injector := networkHostAddress(check.Network, 9)
	received4 := labeledRouteWant{
		prefix: netip.MustParsePrefix(labeledImplicitNullPrefix4), label: labeledImplicitNullLabel,
		nextHop: netip.MustParseAddr(networkHostAddress(check.Network, 3)),
	}
	received6 := labeledRouteWant{
		prefix: netip.MustParsePrefix(labeledImplicitNullPrefix6), label: labeledImplicitNullLabel,
		nextHop: netip.MustParseAddr(networkHostAddress6(check.Network, 3)),
	}
	ordinary4 := labeledRouteWant{
		prefix: netip.MustParsePrefix(labeledOrdinaryPrefix4), label: labeledOrdinaryLabel4,
		nextHop: netip.MustParseAddr(injector), pushed: true,
	}
	ordinary6 := labeledRouteWant{
		prefix: netip.MustParsePrefix(labeledOrdinaryPrefix6), label: labeledOrdinaryLabel6,
		nextHop: netip.MustParseAddr(labeledOrdinaryNextHop6), pushed: true,
	}

	// Assertion 1. FRR is the release whose label choice is cited above.
	if err := (bestRouteTransitFRRNative{}).version(ctx, check.Lab, peerFRR); err != nil {
		return fail(1, err)
	}
	// Assertion 2. Both sessions are up.
	if err := waitFRRNeighborEstablished(ctx, check.Lab, peerFRR, networkHostAddress(check.Network, 2)); err != nil {
		return fail(2, err)
	}
	if err := waitZePeerState(ctx, check.Lab, injector, labeledImplicitNullWait); err != nil {
		return fail(2, err)
	}

	// Assertions 3 and 4. Ze shows the label each peer sent. Assertion 3 is also
	// the proof that FRR sent label 3, without which assertion 5 proves nothing.
	for _, step := range []struct {
		assertion int
		want      labeledRouteWant
	}{{3, received4}, {3, received6}, {4, ordinary4}, {4, ordinary6}} {
		if err := waitPeerVerdict(ctx, check.Lab, "ze", ribCandidatesCommand(step.want.prefix), labeledImplicitNullWait, time.Second,
			"the received label of "+step.want.prefix.String(),
			func(output string) error { return requireReceivedLabel(output, step.want) }); err != nil {
			return fail(step.assertion, err)
		}
	}

	// Assertion 5. Ze's kernel forwards FRR's prefix to FRR with no
	// encapsulation, and pushes the ordinary label of the control. One answer
	// holds both, so it would have shown an encapsulation of FRR's prefix.
	for _, table := range []struct {
		family string
		wants  []labeledRouteWant
	}{
		{fibDepthFlagIPv4, []labeledRouteWant{received4, ordinary4}},
		{labeledImplicitNullFlagIPv6, []labeledRouteWant{received6, ordinary6}},
	} {
		if err := waitPeerVerdict(ctx, check.Lab, "ze", []string{fibDepthCmdIP, table.family, ipObjectRoute, ipActionShow}, labeledImplicitNullWait, time.Second,
			"the labels in Ze's kernel table "+table.family,
			func(output string) error { return requireKernelLabels(output, table.wants) }); err != nil {
			return fail(5, err)
		}
	}

	// Assertion 6. A packet from Ze to an address of FRR's prefix is answered.
	for _, host := range []string{labeledImplicitNullHost4, labeledImplicitNullHost6} {
		if _, err := check.Lab.Query(ctx, "ze", []string{cmdPing, "-n", "-c", "3", "-W", "2", host}, nil); err != nil {
			return fail(6, fmt.Errorf("ping %s, an address of FRR's prefix: %w", host, err))
		}
	}

	// Assertion 7. No route failed on the way to the state above. It is read
	// last, because the error list keeps every failure of the run.
	command := zeCommand("show errors")
	output, err := check.Lab.Query(ctx, "ze", command, queryEnvironment("ze", command))
	if err != nil {
		return fail(7, err)
	}
	if err := requireNoFIBSyncFailure(output); err != nil {
		return fail(7, interoplab.WithSearchedOutput(err, output))
	}
	return nil
}
