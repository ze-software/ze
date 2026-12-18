// Design: docs/architecture/testing/interop.md -- the Link-Local-only multihop receive scenario
// Related: register_linklocal_multihop_receive.go -- the checker and preparation registration
// Related: check_linklocal_multihop.go -- the egress half, and withFRRLogTail
// Related: ze_piped_rows.go -- decodeZeBGPRoutes, the received rows

package bgp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	linkLocalMultihopReceiveScenario = "bgp-linklocal-only-multihop-receive-frr"

	// injectMultihopLoopback is the injector's session address, on its loopback:
	// outside every subnet Ze is attached to, so Ze asks the kernel for the route.
	injectMultihopLoopback = "10.255.0.9"

	// inject.msg (1) and (2): one prefix, with a Global next hop and then with the
	// Link-Local fe80::9 alone. inject.msg (3) is the control, sent after both.
	multihopReceiveSubject = "2001:db8:5701::/48"
	multihopReceiveControl = "2001:db8:5702::/48"
	// multihopReceiveGlobal is the next hop of generation 1 and of the control.
	multihopReceiveGlobal = "2001:db8:9::9"

	// receivedRouteRefusedCode is the doctor code of the refusal.
	receivedRouteRefusedCode = "doctor-bgp-received-route-refused"
)

// multihopReceiveSettle bounds the wait for the control at FRR and for each of the
// three consequences of the refusal. The four together are 60s, inside the 67 to
// 90s for which inject.msg holds its session open after the control (three of Ze's
// KEEPALIVEs), because the end of that session withdraws the subject too.
const multihopReceiveSettle = 15 * time.Second

// prepareLinkLocalMultihopReceive puts the injector's session address on its
// loopback before it listens. The injector's image has iproute2, but its container
// gets NET_ADMIN, which the kernel asks for to add an address, only here. The core
// start wrapper runs a Prestart under sh -e, so a refused address stops the
// container.
func prepareLinkLocalMultihopReceive(peers []interoplab.PeerConfig, _ string) ([]interoplab.PeerConfig, error) {
	at := slices.IndexFunc(peers, func(peer interoplab.PeerConfig) bool { return peer.Name == peerInject })
	if at < 0 {
		return peers, errors.New(linkLocalMultihopReceiveScenario + " starts no injector to carry the multihop session address")
	}
	inject := &peers[at]
	inject.Capabilities = append(slices.Clone(inject.Capabilities), capabilityNetAdmin)
	inject.Prestart += "ip address add " + injectMultihopLoopback + "/32 dev lo\n"
	return peers, nil
}

// checkLinkLocalOnlyMultihopReceive proves that Ze does not use a route whose only
// next hop is Link-Local when the route to its sender goes through a gateway, and
// that FRR, for which Ze is the next hop, loses the prefix.
//
// draft-ietf-idr-linklocal-capability Section 4: "If a BGP speaker receives a
// route with a link-local-only next hop, the route SHOULD be considered unusable
// for forwarding, consistent with the next-hop resolvability requirements
// described in [RFC4271]."
//
// The injector's loopback is one gateway away for the kernel, and no other router
// stands between the two containers, so this proves the verdict on the kernel's
// route and not a physically multihop path.
//
// FRR 10.7.1, bgpd/bgp_route.c: bgp_update keeps the path when the same attributes
// come again ("duplicate ignored"), and bgp_withdraw removes it. FRR losing the
// subject while it keeps the control is therefore a withdrawal Ze sent.
func checkLinkLocalOnlyMultihopReceive(ctx context.Context, check *interoplab.CheckContext) error {
	fail := func(assertion int, cause error) error {
		return checkerFailure(ctx, check.Lab, linkLocalMultihopReceiveScenario, assertion, withFRRLogTail(ctx, check.Lab, cause))
	}
	if !check.Network.IPv4.IsValid() {
		return fail(1, errors.New("link-local multihop receive scenario has no selected IPv4 network"))
	}
	if !check.Network.IPv6.IsValid() {
		return fail(1, errors.New("link-local multihop receive scenario has no selected IPv6 network"))
	}

	// Assertion 1. Ze reaches the injector's loopback through its lab address, and
	// FRR's session is up. Ze redials the injector until the route is there.
	route := operation{kind: opExec, peer: "ze", command: []string{"ip", ipObjectRoute, ipActionReplace, injectMultihopLoopback + "/32", kernelViaKeyword, networkHostAddress(check.Network, 9)}}
	if err := runOperation(ctx, check.Network, check.Lab, &route); err != nil {
		return fail(1, err)
	}
	session := operation{kind: opFRRSession, argument: networkHostAddress6(check.Network, zeHostNumber)}
	if err := runOperation(ctx, check.Network, check.Lab, &session); err != nil {
		return fail(1, err)
	}

	// Assertion 2. Generation 1 is in Ze's RIB with its Global next hop, and at
	// FRR: what the refusal must take back.
	generation1 := map[string]string{multihopReceiveSubject: multihopReceiveGlobal}
	if err := waitMultihopReceived(ctx, check.Lab, 120*time.Second, "Ze holds generation 1", func(hops map[string]string) bool {
		return maps.Equal(hops, generation1)
	}); err != nil {
		return fail(2, err)
	}
	learned := operation{kind: opFRRRoute, argument: multihopReceiveSubject, family: frrFamilyIPv6Unicast, timeout: 20 * time.Second}
	if err := runOperation(ctx, check.Network, check.Lab, &learned); err != nil {
		return fail(2, err)
	}

	// Assertion 3. The control, sent after generation 2 on the same session, is in
	// Ze's RIB and at FRR, so Ze has judged generation 2.
	if err := waitMultihopReceived(ctx, check.Lab, 150*time.Second, "Ze holds the control route", func(hops map[string]string) bool {
		return hops[multihopReceiveControl] == multihopReceiveGlobal
	}); err != nil {
		return fail(3, err)
	}
	control := operation{kind: opFRRRoute, argument: multihopReceiveControl, family: frrFamilyIPv6Unicast, timeout: multihopReceiveSettle}
	if err := runOperation(ctx, check.Network, check.Lab, &control); err != nil {
		return fail(3, err)
	}

	// Assertion 4. The three consequences of the refusal. Each is read whatever the
	// others answered, so one failing run names every one that is missing.
	refused := map[string]string{multihopReceiveControl: multihopReceiveGlobal}
	inRIB := waitMultihopReceived(ctx, check.Lab, multihopReceiveSettle, "Ze holds the control alone", func(hops map[string]string) bool {
		return maps.Equal(hops, refused)
	})
	withdrawn := operation{kind: opFRRRouteAbsent, argument: multihopReceiveSubject, family: frrFamilyIPv6Unicast, timeout: multihopReceiveSettle}
	atFRR := runOperation(ctx, check.Network, check.Lab, &withdrawn)
	inDoctor := waitReceivedRouteRefused(ctx, check.Lab)
	if err := errors.Join(
		unmetConsequence("Ze's RIB does not hold the control alone", inRIB),
		unmetConsequence("FRR still holds the prefix through Ze", atFRR),
		unmetConsequence("show doctor does not report the refusal", inDoctor),
	); err != nil {
		return fail(4, err)
	}

	// Assertion 5. Both sessions are up, so no session reset took the route away.
	state, err := zePeerState(ctx, check.Lab, injectMultihopLoopback)
	if err != nil {
		return fail(5, err)
	}
	if state != peerStateEstablished {
		return fail(5, fmt.Errorf("ze's session with the injector is %q, so the route may have left with the session", state))
	}
	if err := runOperation(ctx, check.Network, check.Lab, &session); err != nil {
		return fail(5, err)
	}
	return nil
}

// unmetConsequence names a consequence that did not happen. A nil cause is one
// that did.
func unmetConsequence(what string, cause error) error {
	if cause == nil {
		return nil
	}
	return fmt.Errorf("%s: %w", what, cause)
}

// waitMultihopReceived polls Ze's received routes until ready accepts the next hop
// of each prefix the injector holds there.
func waitMultihopReceived(ctx context.Context, lab interoplab.CheckerLab, timeout time.Duration, description string, ready func(map[string]string) bool) error {
	command := zeCommand(grRetentionShowReceived)
	output, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{Timeout: timeout, Interval: time.Second, Description: description},
		func(probe context.Context) (string, error) {
			return lab.Query(probe, "ze", command, queryEnvironment("ze", command))
		}, func(output string) bool {
			hops, err := receivedNextHops(output, injectMultihopLoopback)
			if err != nil {
				return false
			}
			return ready(hops)
		})
	if err != nil {
		return interoplab.WithSearchedOutput(err, output)
	}
	return nil
}

// receivedNextHops answers the next hop of each IPv6 unicast prefix peer holds in
// `show rib bgp | received`. An empty map means Ze answered and holds none.
func receivedNextHops(output, peer string) (map[string]string, error) {
	rows, err := decodeZeBGPRoutes(output, zePipeReceived)
	if err != nil {
		return nil, err
	}
	hops := make(map[string]string)
	for index := range rows {
		row := &rows[index]
		if row.Attributes.Peer != peer {
			continue
		}
		if row.Family != zeIPv6Unicast {
			return nil, fmt.Errorf("ze holds %s from %s in family %s, want %s alone", row.Prefix, peer, row.Family, zeIPv6Unicast)
		}
		if row.NextHop == "" {
			return nil, fmt.Errorf("ze route row of %s from %s carries no next-hop", row.Prefix, peer)
		}
		if _, held := hops[row.Prefix]; held {
			return nil, fmt.Errorf("ze holds two rows of %s from %s", row.Prefix, peer)
		}
		hops[row.Prefix] = row.NextHop
	}
	return hops, nil
}

// waitReceivedRouteRefused polls `show doctor` until it reports the injector's
// refused route.
func waitReceivedRouteRefused(ctx context.Context, lab interoplab.CheckerLab) error {
	command := zeCommand("show doctor")
	output, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{Timeout: multihopReceiveSettle, Interval: time.Second, Description: "Ze reports " + receivedRouteRefusedCode},
		func(probe context.Context) (string, error) {
			return lab.Query(probe, "ze", command, queryEnvironment("ze", command))
		}, func(output string) bool {
			return requireReceivedRouteRefused(output, injectMultihopLoopback) == nil
		})
	if err != nil {
		return interoplab.WithSearchedOutput(err, output)
	}
	return nil
}

// requireReceivedRouteRefused requires `show doctor` to hold a finding of
// receivedRouteRefusedCode about peer. The reactor opens each such message with
// "BGP peer <address> " (Peer.refusalFindings).
func requireReceivedRouteRefused(output, peer string) error {
	var document struct {
		Diagnostics []struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"diagnostics"`
	}
	if err := json.Unmarshal([]byte(output), &document); err != nil {
		return fmt.Errorf("decode Ze show doctor JSON: %w", err)
	}
	for _, finding := range document.Diagnostics {
		if finding.Code != receivedRouteRefusedCode {
			continue
		}
		if strings.HasPrefix(finding.Message, "BGP peer "+peer+" ") {
			return nil
		}
	}
	return fmt.Errorf("ze show doctor holds no %s about peer %s", receivedRouteRefusedCode, peer)
}
