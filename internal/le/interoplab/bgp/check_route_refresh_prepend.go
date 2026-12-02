// Design: docs/architecture/testing/interop.md -- a route refresh through an export prepend, judged by FRR.
// Related: check_route_refresh_prepend_predicate.go -- the pure predicates this body calls.
// Related: register_route_refresh_prepend.go -- the registration of this checker.
// Related: test/interop/scenarios/bgp-route-refresh-prepend-frr/ze.conf -- peer1 static route and export prepend policy.
package bgp

import (
	"context"
	"errors"
	"fmt"

	"github.com/ze-software/ze/internal/le/interoplab"
)

// The bgp-route-refresh-prepend-frr scenario. Peer peer1 in
// test/interop/scenarios/bgp-route-refresh-prepend-frr/ze.conf originates
// refreshPrependPrefix as a peer-configured static route with AS_PATH
// refreshPrependOriginAS, so ROUTE-REFRESH replays it from bgp-rib's ribOut
// (replayConfiguredSent), and Ze, AS 65001, exports it to FRR through
// `as-path-prepend 1`. refreshPrependASPath is what FRR holds after the first
// send: Ze's own eBGP prepend, the export member's one prepend, then the
// origin. A refresh that runs the export chain again over the bytes Ze already
// sent leads with a third 65001.
const (
	routeRefreshPrependScenario     = "bgp-route-refresh-prepend-frr"
	refreshPrependPrefix            = injectPrefixFirst
	refreshPrependOriginAS          = "64900"
	refreshPrependASPath            = "65001 65001 " + refreshPrependOriginAS
	refreshPrependRounds            = 3
	frrShowRefreshPrependPrefixJSON = "show bgp ipv4 unicast " + refreshPrependPrefix + " json"
)

// checkRouteRefreshPrependFRR proves that a ROUTE-REFRESH answer carries the
// AS_PATH the export policy produced on the first send, every time it is
// asked (RFC 2918 Section 4, AC-1 of
// plan/release/fixes/spec-bgp-refresh-reapplies-export-policy.md).
//
// Assertion 1 is the session and assertion 2 the first send's AS_PATH.
// Assertion 3 reads FRR's message counters for ze. Each round then runs
// `clear bgp ipv4 unicast <ze> soft in`, which FRR 10.7.1 answers with a
// normal ROUTE-REFRESH (peer_clear_soft, bgpd/bgpd.c), and judges two things.
// First, FRR's counters show the request sent, Ze's BoRR and EoRR received
// and at least one UPDATE received, on the same session. Then the AS_PATH
// FRR holds is still refreshPrependASPath.
//
// The counters are the fence that makes the AS_PATH read evidence. Before
// Ze's answer arrives FRR still holds the first send, which passes whatever Ze
// does. FRR's packet loop (bgp_process_packet, bgpd/bgp_packet.c) counts each
// message as it processes it, on the same thread that answers vtysh, and
// bgp_update replaces the path's attributes as it processes the UPDATE
// (bgpd/bgp_route.c). Once the EoRR is counted, the UPDATE before it is in
// FRR's table. The UPDATE count is required besides, so a Ze that answers
// with an empty bracket fails here rather than passing on the old path.
// FRR's own EoRR handling would then remove the stale route too
// (bgp_route_refresh_receive). An unchanged connectionsEstablished and
// connectionsDropped rule out the other way to pass: a new session sends the
// first-send path again.
func checkRouteRefreshPrependFRR(ctx context.Context, check *interoplab.CheckContext) error {
	if !check.Network.IPv4.IsValid() {
		return errors.New("assertion 1: the refresh-prepend lab has no selected IPv4 network")
	}
	ze := labIPv4(check.Network, zeHostNumber)
	session := operation{kind: opFRRSession, argument: ze}
	if err := runOperation(ctx, check.Network, check.Lab, &session); err != nil {
		return fmt.Errorf("assertion 1: %w", err)
	}
	if err := waitFRRVerdict(ctx, check.Lab, frrShowRefreshPrependPrefixJSON, "FRR's AS_PATH for Ze's first send", func(output string) error {
		return refreshPrependASPathVerdict(output, refreshPrependASPath)
	}); err != nil {
		return fmt.Errorf("assertion 2: %w", err)
	}
	before, err := waitRefreshCounters(ctx, check.Lab, ze, func(refreshCounters) error { return nil })
	if err != nil {
		return fmt.Errorf("assertion 3: %w", err)
	}
	softClear := []string{cmdVtysh, "-c", "clear bgp ipv4 unicast " + ze + " soft in"}
	show := []string{cmdVtysh, "-c", frrShowRefreshPrependPrefixJSON}
	for round := range refreshPrependRounds {
		answered := 4 + 2*round
		if _, err := check.Lab.Exec(ctx, peerFRR, softClear, nil); err != nil {
			return fmt.Errorf("assertion %d: round %d soft clear: %w", answered, round+1, err)
		}
		after, err := waitRefreshCounters(ctx, check.Lab, ze, func(now refreshCounters) error {
			return refreshAnswered(before, now)
		})
		if err != nil {
			return fmt.Errorf("assertion %d: round %d: %w", answered, round+1, err)
		}
		output, err := check.Lab.Query(ctx, peerFRR, show, queryEnvironment(peerFRR, show))
		if err != nil {
			return fmt.Errorf("assertion %d: round %d: %w", answered+1, round+1, err)
		}
		if err := refreshPrependASPathVerdict(output, refreshPrependASPath); err != nil {
			return fmt.Errorf("assertion %d: round %d: %w", answered+1, round+1, interoplab.WithSearchedOutput(err, output))
		}
		before = after
	}
	return nil
}

// waitRefreshCounters waits until FRR's neighbor answer for ze decodes and
// ready accepts its counters, and answers those counters.
func waitRefreshCounters(ctx context.Context, lab interoplab.CheckerLab, ze string, ready func(refreshCounters) error) (refreshCounters, error) {
	var counters refreshCounters
	err := waitFRRVerdict(ctx, lab, "show bgp neighbors "+ze+" json", "FRR's message counters for ze", func(output string) error {
		decoded, err := decodeRefreshCounters(output, ze)
		if err != nil {
			return err
		}
		if err := ready(decoded); err != nil {
			return err
		}
		counters = decoded
		return nil
	})
	return counters, err
}
