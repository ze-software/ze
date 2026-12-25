// Design: docs/architecture/testing/interop.md -- dormant BGP peer on local address loss against FRR.
// Related: register_local_address_dormant_frr.go -- scenario constants and registration.
// Related: check_local_address_dormant_frr_predicate.go -- pure verdicts on Ze and FRR output.
//
// FRR 10.7.1 facts this checker relies on (docs/architecture/testing/interop.md Facts):
//   - bgpd/bgpd.c peer_timers_set accepts `timers 1 4` and puts 4 in OPEN Hold Time.
//   - bgpd/bgp_vty.c bgp_show_peer_status prints bgpState, connectionsEstablished,
//     and connectionsDropped in `show bgp neighbor <addr> json`.
package bgp

import (
	"context"
	"errors"
	"net/netip"
	"time"

	"github.com/ze-software/ze/internal/le/interoplab"
)

// checkLocalAddressDormantFRR proves the dormant-peer lifecycle against FRR 10.7.1
// (`spec-bgp-local-address-lifecycle`):
//  1. Ze (accept false, explicit local IP) and FRR (passive, timers 1 4) establish
//     BGP and exchange 10.249.1.0/24.
//  2. Removing Ze's peering IP from eth0 leaves the session to end by the 4s hold
//     timer (without Ze sending an administrative shutdown), Ze parks the peer in
//     idle-hold with state-reason address-wait, FRR leaves Established, and the
//     route clears from Ze's RIB.
//  3. Re-adding Ze's peering IP to eth0 wakes the dormant peer with NO operator
//     command on either daemon; BGP re-establishes and route exchange resumes.
//
// MUTATION: making Peer.localAddressAllowsStart always return true (reverting the
// address-wait gate) leaves Ze retrying the missing local address with a connect
// failure instead of idle-hold / address-wait, failing assertion 5.
func checkLocalAddressDormantFRR(ctx context.Context, check *interoplab.CheckContext) error {
	fail := func(assertion int, cause error) error {
		return checkerFailure(ctx, check.Lab, localAddressDormantFRRScenario, assertion, cause)
	}
	if !check.Network.IPv4.IsValid() {
		return fail(1, errors.New("the dormant local-address scenario has no selected IPv4 network"))
	}
	zeAddress := networkHostAddress(check.Network, zeHostNumber)
	frrAddress := networkHostAddress(check.Network, frrHostNumber)
	zePrefix := netip.PrefixFrom(netip.MustParseAddr(zeAddress), check.Network.IPv4.Bits()).String()

	frrShowNeighbor := []string{cmdVtysh, "-c", "show bgp neighbor " + zeAddress + frrJSONSuffix}
	zeShowPeer := zeCommand("show bgp peer | limit ip " + frrAddress)
	zeShowReceived := zeCommand(grRetentionShowReceived)
	zeShowRIBStatus := zeCommand(zeShowBGPRIBStatus)

	// Assertion 1. FRR runs the pinned 10.7.1 release.
	if err := (bestRouteTransitFRRNative{}).version(ctx, check.Lab, peerFRR); err != nil {
		return fail(1, err)
	}

	// Assertion 2. FRR reports the first Established session with Ze.
	if err := waitPeerVerdict(ctx, check.Lab, peerFRR, frrShowNeighbor,
		localAddressDormantWait, time.Second, "FRR initial session with Ze",
		func(output string) error { return requireLocalAddressDormantFRRUp(output, zeAddress, 1, 0) }); err != nil {
		return fail(2, err)
	}

	// Assertion 3. Ze reports Established at the 4-second negotiated hold timer.
	if err := waitPeerVerdict(ctx, check.Lab, "ze", zeShowPeer,
		localAddressDormantWait, time.Second, "Ze initial session with FRR",
		func(output string) error { return requireLocalAddressDormantZeUp(output, frrAddress, 1, 0, 1) }); err != nil {
		return fail(3, err)
	}

	// Assertion 4. Route exchange works on session 1.
	if err := waitPeerVerdict(ctx, check.Lab, "ze", zeShowReceived,
		localAddressDormantWait, time.Second, "Ze receives initial route from FRR",
		func(output string) error {
			return requireLocalAddressDormantZeRoute(output, frrAddress)
		}); err != nil {
		return fail(4, err)
	}

	// Assertion 5. Remove Ze's peering IP from eth0 (ze cli still runs over
	// 127.0.0.1:2222). The session ends by the 4-second hold timer (4/0) and Ze
	// parks the peer in idle-hold with state-reason address-wait.
	if _, err := check.Lab.Exec(ctx, "ze", localAddressDormantIPCommand(localAddressDormantIPActionDel, zePrefix), nil); err != nil {
		return fail(5, err)
	}
	if err := waitPeerVerdict(ctx, check.Lab, "ze", zeShowPeer,
		localAddressDormantWait, time.Second, "Ze peer enters idle-hold / address-wait after hold expiry",
		func(output string) error {
			return requireLocalAddressDormantZeWaiting(output, frrAddress, zeAddress)
		}); err != nil {
		return fail(5, err)
	}

	// Assertion 6. FRR also left Established after the hold timer expired.
	if err := waitPeerVerdict(ctx, check.Lab, peerFRR, frrShowNeighbor,
		localAddressDormantWait, time.Second, "FRR leaves Established after hold expiry",
		func(output string) error { return requireLocalAddressDormantFRRDown(output, zeAddress) }); err != nil {
		return fail(6, err)
	}

	// Assertion 7. The route from session 1 is cleared from Ze's RIB while dormant.
	if err := waitPeerVerdict(ctx, check.Lab, "ze", zeShowRIBStatus,
		localAddressDormantWait, time.Second, "Ze RIB drops route while peer is dormant",
		requireLocalAddressDormantZeRIBEmpty); err != nil {
		return fail(7, err)
	}

	// Assertion 8. Re-add Ze's peering IP to eth0. With NO operator command on
	// either daemon, Ze wakes the dormant peer and re-establishes BGP with FRR.
	if _, err := check.Lab.Exec(ctx, "ze", localAddressDormantIPCommand(ipActionAdd, zePrefix), nil); err != nil {
		return fail(8, err)
	}
	if err := waitPeerVerdict(ctx, check.Lab, "ze", zeShowPeer,
		localAddressDormantWait, time.Second, "Ze peer recovers automatically after address returns",
		func(output string) error { return requireLocalAddressDormantZeUp(output, frrAddress, 2, 1, 2) }); err != nil {
		return fail(8, err)
	}

	// Assertion 9. FRR reports the recovered Established session.
	if err := waitPeerVerdict(ctx, check.Lab, peerFRR, frrShowNeighbor,
		localAddressDormantWait, time.Second, "FRR session recovers with Ze",
		func(output string) error { return requireLocalAddressDormantFRRUp(output, zeAddress, 2, 1) }); err != nil {
		return fail(9, err)
	}

	// Assertion 10. Route exchange resumes on the recovered session.
	if err := waitPeerVerdict(ctx, check.Lab, "ze", zeShowReceived,
		localAddressDormantWait, time.Second, "Ze receives route again after recovery",
		func(output string) error {
			return requireLocalAddressDormantZeRoute(output, frrAddress)
		}); err != nil {
		return fail(10, err)
	}
	return nil
}

func localAddressDormantIPCommand(action, prefix string) []string {
	return []string{"ip", ipObjectAddress, action, prefix, ipOptionDevice, containerInterface}
}
