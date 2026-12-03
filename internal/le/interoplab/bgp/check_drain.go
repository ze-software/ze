// Design: docs/architecture/testing/interop.md -- FRR interop checkers for stop-drain and restart-GR.
// Related: register_drain.go -- registers all five scenario checkers in specialCheckers.
// Related: check_drain_predicate.go -- pure FRR output parsers and verdicts.
// RFC: standards/rfc/short/rfc8326.md -- Section 4.2/4.3 GRACEFUL_SHUTDOWN community.
// RFC: standards/rfc/short/rfc6987.md -- Section 2 MaxLinkMetric Router-LSA.
// RFC: standards/rfc/short/rfc3623.md -- Section 2.1 Grace-LSA reliable flooding and helper mode.
// RFC: standards/rfc/short/rfc3787.md -- Section 4 IS-IS Overload Bit and Section 5 narrow metrics.
package bgp

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	bgpGracefulShutdownDrainScenario     = "bgp-graceful-shutdown-drain-frr"
	ospfDrainOnShutdownScenario          = "ospf-drain-on-shutdown-frr"
	ospfv3DrainOnShutdownScenario        = "ospfv3-drain-on-shutdown-frr"
	ospfGracefulRestartOnRestartScenario = "ospf-graceful-restart-on-restart-frr"
	isisDrainOnShutdownScenario          = "isis-drain-on-shutdown-frr"

	drainZeRouterID         = "10.255.0.2"
	drainBGPPrefix          = "10.90.0.0/24"
	drainOSPFv2PrefixE1     = "10.91.1.0/24"
	drainOSPFv2PrefixE2     = "10.91.2.0/24"
	drainOSPFv3PrefixE1     = "2001:db8:9201::/48"
	drainOSPFv3PrefixE2     = "2001:db8:9202::/48"
	drainISISLoopbackPrefix = "10.95.0.2/32"
	drainISISNarrowPrefix   = "10.95.1.0/24"
	drainISISWideV4Prefix   = "10.95.2.0/24"
	drainISISWideV6Prefix   = "2001:db8:9502::/48"
	drainISISZeHostname     = "ze-drain"
	drainISISZeSystemID     = "0000.0000.0002"

	drainLogStarted  = "drain started"
	drainLogFinished = "drain finished"
	drainKindStop    = "kind=stop"
	drainKindRestart = "kind=restart"

	drainReadyTimeout = 90 * time.Second
	drainWaitTimeout  = 45 * time.Second
	drainPollInterval = 250 * time.Millisecond

	frrShowIPRoutePrefix        = "show ip route "
	frrShowIPv6RoutePrefix      = "show ipv6 route "
	frrJSONSuffix               = " json"
	frrShowOSPFGRHelperDetailJS = "show ip ospf graceful-restart helper detail json"
	frrShowISISDatabaseDetail   = frrShowISISDatabase + " detail"
	frrShowISISRoute            = "show isis route"
	frrProtocolOSPF             = "ospf"
	frrProtocolOSPF6            = "ospf6"
)

// waitPeerVerdict polls peer with command until verdict returns nil, reporting
// the last verdict and raw output on timeout.
func waitPeerVerdict(ctx context.Context, lab interoplab.CheckerLab, peer string, command []string, timeout, interval time.Duration, description string, verdict func(string) error) error {
	var lastOutput string
	var lastVerdict error
	_, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout:     timeout,
		Interval:    interval,
		Description: description,
	}, func(probeCtx context.Context) (string, error) {
		output, queryErr := queryAnswered(probeCtx, lab, peer, command)
		lastOutput = output
		return output, queryErr
	}, func(output string) bool {
		if !answered(output) {
			return false
		}
		lastVerdict = verdict(output)
		return lastVerdict == nil
	})
	if err != nil {
		if lastVerdict != nil {
			return fmt.Errorf("%w (last verdict: %w); last reply: %s", err, lastVerdict, strings.TrimSpace(lastOutput))
		}
		return fmt.Errorf("%w; last reply: %s", err, strings.TrimSpace(lastOutput))
	}
	return nil
}

// waitZeLogAll polls Ze's container logs until every needle appears.
func waitZeLogAll(ctx context.Context, lab interoplab.CheckerLab, timeout time.Duration, needles ...string) error {
	_, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout:     timeout,
		Interval:    drainPollInterval,
		Description: "ze drain log",
	}, func(probeCtx context.Context) (string, error) {
		logs, logErr := lab.Logs(probeCtx, "ze", 2000)
		if logErr != nil {
			return "", logErr
		}
		if !logs.Available {
			return "", errors.New("ze logs were not read")
		}
		return logs.Text, nil
	}, func(output string) bool {
		return containsAll(output, needles)
	})
	return err
}

// RFC requirement: RFC8326-4.3-1 positive -- with `bgp drain-on-shutdown` set,
// SIGTERM causes Ze to re-advertise 10.90.0.0/24 carrying GRACEFUL_SHUTDOWN
// (65535:0) before sending Cease, and FRR's inbound receiver policy lowers Ze's
// path to LOCAL_PREF 0 and shifts best path to the alternate speaker while Ze's
// session is still Established.
//
// RFC 8326 Section 4.3: "BGP Implementers SHOULD provide configuration knobs that utilize the GRACEFUL_SHUTDOWN community to inform BGP neighbors in preparation for an impending neighbor shutdown."
func checkBGPGracefulShutdownDrainFRR(ctx context.Context, check *interoplab.CheckContext) error {
	const name = "bgp-graceful-shutdown-drain-frr"
	fail := func(assertion int, cause error) error {
		return checkerFailure(ctx, check.Lab, name, assertion, cause)
	}
	if !check.Network.IPv4.IsValid() {
		return fail(1, errors.New("BGP drain scenario has no selected IPv4 network"))
	}
	zeAddr := networkHostAddress(check.Network, zeHostNumber)
	sinkAddr := networkHostAddress(check.Network, extendedSinkHost)
	routeCmd := []string{cmdVtysh, "-c", "show bgp ipv4 unicast " + drainBGPPrefix + frrJSONSuffix}
	zeNbrCmd := []string{cmdVtysh, "-c", "show bgp neighbor " + zeAddr + frrJSONSuffix}

	// Assertion 1. Both FRR sessions are Established and FRR selects Ze as best
	// path for 10.90.0.0/24 with no GRACEFUL_SHUTDOWN community yet.
	if err := waitPeerVerdict(ctx, check.Lab, peerFRR, routeCmd, drainReadyTimeout, time.Second,
		"FRR holds both paths with Ze as initial best path",
		func(output string) error {
			return bgpDrainPreStateVerdict(output, zeAddr, sinkAddr)
		}); err != nil {
		return fail(1, err)
	}

	// Assertion 2. Signal SIGTERM to Ze and confirm the stop drain starts.
	if err := check.Lab.Signal(ctx, "ze", signalTERM); err != nil {
		return fail(2, err)
	}
	if err := waitZeLogAll(ctx, check.Lab, 30*time.Second, drainLogStarted, drainKindStop); err != nil {
		return fail(2, err)
	}

	// Assertion 3. During the drain wait, FRR receives GRACEFUL_SHUTDOWN on Ze's
	// path and moves best path to frr-sink before Ze sends Cease.
	if err := waitPeerVerdict(ctx, check.Lab, peerFRR, routeCmd, 15*time.Second, drainPollInterval,
		"FRR shifts best path to alternate after GRACEFUL_SHUTDOWN",
		func(output string) error {
			return bgpDrainSwitchedBestPathVerdict(output, zeAddr, sinkAddr)
		}); err != nil {
		return fail(3, err)
	}

	// Assertion 4. Ze's session to FRR is still Established with zero drops,
	// proving the best-path switch occurred before Cease arrived.
	nbrOut, err := check.Lab.Query(ctx, peerFRR, zeNbrCmd, nil)
	if err != nil {
		return fail(4, err)
	}
	if err := frrNeighborEstablishedNoDropsVerdict(nbrOut, zeAddr); err != nil {
		return fail(4, interoplab.WithSearchedOutput(err, nbrOut))
	}

	// Assertion 5. The drain finishes cleanly.
	if err := waitZeLogAll(ctx, check.Lab, drainWaitTimeout, drainLogFinished); err != nil {
		return fail(5, err)
	}
	return nil
}

// checkOSPFDrainOnShutdownFRR proves AC-11 (v2), AC-19, AC-22, AC-31, AC-32,
// and AC-34 against FRR ospfd: on SIGTERM Ze raises non-stub and stub Router-LSA
// links to 65535 (RFC 6987 + Q-8), type-2 external to 16777214, and type-1
// external to 8388607 while keeping Full adjacency and FRR routes installed,
// and retains 65535 after FRR clears and re-forms the adjacency mid-wait.
func checkOSPFDrainOnShutdownFRR(ctx context.Context, check *interoplab.CheckContext) error {
	const name = "ospf-drain-on-shutdown-frr"
	fail := func(assertion int, cause error) error {
		return checkerFailure(ctx, check.Lab, name, assertion, cause)
	}
	if !check.Network.IPv4.IsValid() {
		return fail(1, errors.New("OSPFv2 drain scenario has no selected IPv4 network"))
	}
	zeHop := networkHostAddress(check.Network, zeHostNumber)
	nbrCmd := []string{cmdVtysh, "-c", frrShowOSPFNeighbor}
	routerLSACmd := []string{cmdVtysh, "-c", frrShowOSPFDatabaseRouter + " " + drainZeRouterID}
	externalLSACmd := []string{cmdVtysh, "-c", "show ip ospf database external json"}
	ospfRouteCmd := []string{cmdVtysh, "-c", "show ip ospf route"}

	// Assertion 1. Adjacency reaches Full and FRR holds Ze's pre-drain Router-LSA
	// (metric 10) and pre-drain E1/E2 AS-External-LSAs and routes.
	if err := waitContains(ctx, check.Lab, peerFRR, nbrCmd, drainReadyTimeout, drainZeRouterID, ospfStateFull); err != nil {
		return fail(1, err)
	}
	if err := waitPeerVerdict(ctx, check.Lab, peerFRR, routerLSACmd, 30*time.Second, time.Second,
		"FRR pre-drain OSPFv2 Router-LSA at metric 10",
		func(output string) error {
			return ospfv2RouterLSAMetricsVerdict(output, 10)
		}); err != nil {
		return fail(1, err)
	}
	preExternals := []ospfExternalWant{
		{prefix: netip.MustParsePrefix(drainOSPFv2PrefixE1), metric: 50, metricType: ospfExternalE1, tag: 100},
		{prefix: netip.MustParsePrefix(drainOSPFv2PrefixE2), metric: 20, metricType: ospfExternalE2, tag: 0},
	}
	if err := waitPeerVerdict(ctx, check.Lab, peerFRR, externalLSACmd, 60*time.Second, time.Second,
		"FRR pre-drain OSPFv2 AS-External-LSAs",
		func(output string) error {
			return ospfDrainExternalsVerdict(output, preExternals)
		}); err != nil {
		return fail(1, err)
	}
	for _, prefix := range []string{drainOSPFv2PrefixE1, drainOSPFv2PrefixE2} {
		if err := waitPeerVerdict(ctx, check.Lab, peerFRR, []string{cmdVtysh, "-c", frrShowIPRoutePrefix + prefix + frrJSONSuffix},
			30*time.Second, time.Second, "FRR pre-drain OSPFv2 route "+prefix,
			func(output string) error {
				return requireRouteInstalledVia(output, prefix, zeHop, frrProtocolOSPF)
			}); err != nil {
			return fail(1, err)
		}
	}

	// Assertion 2. Signal SIGTERM to Ze and confirm the stop drain starts.
	if err := check.Lab.Signal(ctx, "ze", signalTERM); err != nil {
		return fail(2, err)
	}
	if err := waitZeLogAll(ctx, check.Lab, 30*time.Second, drainLogStarted, drainKindStop); err != nil {
		return fail(2, err)
	}

	// Assertion 3. While Full, FRR's LSDB shows Ze's Router-LSA non-stub AND stub
	// links at 65535, E2 external at 16777214, and E1 external at 8388607.
	if err := waitPeerVerdict(ctx, check.Lab, peerFRR, routerLSACmd, 15*time.Second, drainPollInterval,
		"FRR drained OSPFv2 Router-LSA at metric 65535",
		func(output string) error {
			return ospfv2RouterLSAMetricsVerdict(output, drainOSPFMaxLinkMetric)
		}); err != nil {
		return fail(3, err)
	}
	drainedExternals := []ospfExternalWant{
		{prefix: netip.MustParsePrefix(drainOSPFv2PrefixE1), metric: drainOSPFExternalType1Cost, metricType: ospfExternalE1, tag: 100},
		{prefix: netip.MustParsePrefix(drainOSPFv2PrefixE2), metric: drainOSPFExternalType2Cost, metricType: ospfExternalE2, tag: 0},
	}
	if err := waitPeerVerdict(ctx, check.Lab, peerFRR, externalLSACmd, 15*time.Second, drainPollInterval,
		"FRR drained OSPFv2 AS-External-LSAs",
		func(output string) error {
			return ospfDrainExternalsVerdict(output, drainedExternals)
		}); err != nil {
		return fail(3, err)
	}

	// Assertion 4. Adjacency is still Full and FRR's routing table still holds
	// both external prefixes via Ze as E1 and E2 (drain steers, not withdraws).
	nbrOut, err := check.Lab.Query(ctx, peerFRR, nbrCmd, nil)
	if err != nil {
		return fail(4, err)
	}
	if err := requireContains(nbrOut, drainZeRouterID, ospfStateFull); err != nil {
		return fail(4, err)
	}
	for _, prefix := range []string{drainOSPFv2PrefixE1, drainOSPFv2PrefixE2} {
		routeOut, queryErr := check.Lab.Query(ctx, peerFRR, []string{cmdVtysh, "-c", frrShowIPRoutePrefix + prefix + frrJSONSuffix}, nil)
		if queryErr != nil {
			return fail(4, queryErr)
		}
		if err := requireRouteInstalledVia(routeOut, prefix, zeHop, frrProtocolOSPF); err != nil {
			return fail(4, interoplab.WithSearchedOutput(err, routeOut))
		}
	}
	ospfRoutesOut, err := check.Lab.Query(ctx, peerFRR, ospfRouteCmd, nil)
	if err != nil {
		return fail(4, err)
	}
	if err := ospfRouteTypesVerdict(ospfRoutesOut); err != nil {
		return fail(4, interoplab.WithSearchedOutput(err, ospfRoutesOut))
	}

	// Assertion 5 (AC-22). Clear FRR's OSPF process mid-wait, wait for Full to
	// re-form, and assert Ze's re-originated Router-LSA still carries 65535 and
	// both externals keep their drain metrics.
	if _, err := check.Lab.Exec(ctx, peerFRR, []string{cmdVtysh, "-c", "clear ip ospf process"}, nil); err != nil {
		return fail(5, err)
	}
	if err := waitContains(ctx, check.Lab, peerFRR, nbrCmd, 15*time.Second, drainZeRouterID, ospfStateFull); err != nil {
		return fail(5, err)
	}
	if err := waitPeerVerdict(ctx, check.Lab, peerFRR, routerLSACmd, 15*time.Second, drainPollInterval,
		"FRR retains metric 65535 after mid-drain adjacency clear",
		func(output string) error {
			return ospfv2RouterLSAMetricsVerdict(output, drainOSPFMaxLinkMetric)
		}); err != nil {
		return fail(5, err)
	}
	if err := waitPeerVerdict(ctx, check.Lab, peerFRR, externalLSACmd, 15*time.Second, drainPollInterval,
		"FRR retains drained OSPFv2 externals after mid-drain adjacency clear",
		func(output string) error {
			return ospfDrainExternalsVerdict(output, drainedExternals)
		}); err != nil {
		return fail(5, err)
	}

	// Assertion 6. The drain finishes cleanly.
	if err := waitZeLogAll(ctx, check.Lab, drainWaitTimeout, drainLogFinished); err != nil {
		return fail(6, err)
	}
	return nil
}

// ospfDrainExternalsVerdict verifies each wanted AS-External-LSA from Ze in
// FRR's `show ip ospf database external json`.
func ospfDrainExternalsVerdict(output string, wants []ospfExternalWant) error {
	lsas, err := ospfExternalLSAs(output)
	if err != nil {
		return err
	}
	zeRouter := netip.MustParseAddr(drainZeRouterID)
	for i := range wants {
		if err := ospfExternalLSAVerdict(lsas, zeRouter, &wants[i]); err != nil {
			return err
		}
	}
	return nil
}

// checkOSPFv3DrainOnShutdownFRR proves AC-11 (v3), AC-31, AC-32, and AC-34
// against FRR ospf6d: on SIGTERM Ze raises OSPFv3 Router-LSA interface metrics
// and Router-referencing Intra-Area-Prefix-LSA metrics to 65535, type-2 external
// to 16777214, and type-1 external to 8388607 while keeping Full adjacency and
// both IPv6 external routes installed via Ze.
func checkOSPFv3DrainOnShutdownFRR(ctx context.Context, check *interoplab.CheckContext) error {
	const name = "ospfv3-drain-on-shutdown-frr"
	fail := func(assertion int, cause error) error {
		return checkerFailure(ctx, check.Lab, name, assertion, cause)
	}
	nbrCmd := []string{cmdVtysh, "-c", frrShowOSPF6Neighbor}
	routerLSACmd := []string{cmdVtysh, "-c", frrShowOSPF6DatabaseRouter + " detail"}
	intraPrefixCmd := []string{cmdVtysh, "-c", "show ipv6 ospf6 database intra-prefix detail"}
	externalCmd := []string{cmdVtysh, "-c", "show ipv6 ospf6 database as-external detail"}

	// Assertion 1. OSPFv3 adjacency reaches Full and FRR holds pre-drain LSAs
	// and IPv6 routes via Ze.
	if err := waitContains(ctx, check.Lab, peerFRR, nbrCmd, drainReadyTimeout, drainZeRouterID, ospfStateFull); err != nil {
		return fail(1, err)
	}
	if err := waitPeerVerdict(ctx, check.Lab, peerFRR, routerLSACmd, 30*time.Second, time.Second,
		"FRR pre-drain OSPFv3 Router-LSA at metric 10",
		func(output string) error {
			return ospfv3RouterLSAMetricsVerdict(output, 10)
		}); err != nil {
		return fail(1, err)
	}
	preExternals := []ospfv3ExternalWant{
		{prefix: drainOSPFv3PrefixE1, metric: 50, type2: false},
		{prefix: drainOSPFv3PrefixE2, metric: 20, type2: true},
	}
	if err := waitPeerVerdict(ctx, check.Lab, peerFRR, externalCmd, 60*time.Second, time.Second,
		"FRR pre-drain OSPFv3 AS-External-LSAs",
		func(output string) error {
			return ospfv3ExternalLSAsVerdict(output, preExternals)
		}); err != nil {
		return fail(1, err)
	}
	for _, prefix := range []string{drainOSPFv3PrefixE1, drainOSPFv3PrefixE2} {
		if err := waitPeerVerdict(ctx, check.Lab, peerFRR, []string{cmdVtysh, "-c", frrShowIPv6RoutePrefix + prefix + frrJSONSuffix},
			30*time.Second, time.Second, "FRR pre-drain OSPFv3 route "+prefix,
			func(output string) error {
				return requireIPv6RouteInstalledOnInterface(output, prefix, frrProtocolOSPF6)
			}); err != nil {
			return fail(1, err)
		}
	}

	// Assertion 2. Signal SIGTERM to Ze and confirm the stop drain starts.
	if err := check.Lab.Signal(ctx, "ze", signalTERM); err != nil {
		return fail(2, err)
	}
	if err := waitZeLogAll(ctx, check.Lab, 30*time.Second, drainLogStarted, drainKindStop); err != nil {
		return fail(2, err)
	}

	// Assertion 3. While Full, FRR's OSPFv3 LSDB shows Ze's Router-LSA interface
	// metrics at 65535, Router-referencing Intra-Area-Prefix-LSA metrics at 65535,
	// type-1 external at 8388607, and type-2 external at 16777214.
	if err := waitPeerVerdict(ctx, check.Lab, peerFRR, routerLSACmd, 15*time.Second, drainPollInterval,
		"FRR drained OSPFv3 Router-LSA at metric 65535",
		func(output string) error {
			return ospfv3RouterLSAMetricsVerdict(output, drainOSPFMaxLinkMetric)
		}); err != nil {
		return fail(3, err)
	}
	if err := waitPeerVerdict(ctx, check.Lab, peerFRR, intraPrefixCmd, 15*time.Second, drainPollInterval,
		"FRR drained OSPFv3 Intra-Area-Prefix-LSA at metric 65535", ospfv3IntraPrefixMetricsVerdict); err != nil {
		return fail(3, err)
	}
	drainedExternals := []ospfv3ExternalWant{
		{prefix: drainOSPFv3PrefixE1, metric: drainOSPFExternalType1Cost, type2: false},
		{prefix: drainOSPFv3PrefixE2, metric: drainOSPFExternalType2Cost, type2: true},
	}
	if err := waitPeerVerdict(ctx, check.Lab, peerFRR, externalCmd, 15*time.Second, drainPollInterval,
		"FRR drained OSPFv3 AS-External-LSAs",
		func(output string) error {
			return ospfv3ExternalLSAsVerdict(output, drainedExternals)
		}); err != nil {
		return fail(3, err)
	}

	// Assertion 4. Adjacency is still Full and FRR's IPv6 routing table still
	// holds both redistributed prefixes via Ze.
	nbrOut, err := check.Lab.Query(ctx, peerFRR, nbrCmd, nil)
	if err != nil {
		return fail(4, err)
	}
	if err := requireContains(nbrOut, drainZeRouterID, ospfStateFull); err != nil {
		return fail(4, err)
	}
	for _, prefix := range []string{drainOSPFv3PrefixE1, drainOSPFv3PrefixE2} {
		routeOut, queryErr := check.Lab.Query(ctx, peerFRR, []string{cmdVtysh, "-c", frrShowIPv6RoutePrefix + prefix + frrJSONSuffix}, nil)
		if queryErr != nil {
			return fail(4, queryErr)
		}
		if err := requireIPv6RouteInstalledOnInterface(routeOut, prefix, frrProtocolOSPF6); err != nil {
			return fail(4, interoplab.WithSearchedOutput(err, routeOut))
		}
	}

	// Assertion 5. The drain finishes cleanly.
	if err := waitZeLogAll(ctx, check.Lab, drainWaitTimeout, drainLogFinished); err != nil {
		return fail(5, err)
	}
	return nil
}

// RFC requirement: RFC3623-2.1-3 positive -- on `ze signal --user interop restart`
// with the OSPF restarter role enabled, Ze originates a Grace-LSA (reason 1,
// software restart), waits for FRR's LSAck before replying to the drain RPC,
// FRR enters graceful-restart helper mode for Ze while keeping the adjacency
// Full, and Ze originates no 65535 MaxLinkMetric Router-LSA.
//
// RFC 3623 Section 2.1: "If Router X wants to ensure that its neighbors receive the grace-LSAs, it should retransmit the grace-LSAs until they are acknowledged (i.e., perform standard OSPF reliable flooding of the grace-LSAs)."
func checkOSPFGracefulRestartOnRestartFRR(ctx context.Context, check *interoplab.CheckContext) error {
	const name = "ospf-graceful-restart-on-restart-frr"
	fail := func(assertion int, cause error) error {
		return checkerFailure(ctx, check.Lab, name, assertion, cause)
	}
	nbrCmd := []string{cmdVtysh, "-c", frrShowOSPFNeighbor}
	routerLSACmd := []string{cmdVtysh, "-c", frrShowOSPFDatabaseRouter + " " + drainZeRouterID}
	helperCmd := []string{cmdVtysh, "-c", frrShowOSPFGRHelperDetailJS}

	// Assertion 1. Full adjacency forms on both sides (waiting on Ze's CLI also
	// proves SSH on 127.0.0.1:2222 is up before invoking `ze signal`), Ze's
	// Router-LSA carries metric 10, and FRR is not yet helping Ze.
	if err := waitContains(ctx, check.Lab, peerFRR, nbrCmd, drainReadyTimeout, drainZeRouterID, ospfStateFull); err != nil {
		return fail(1, err)
	}
	if err := waitContains(ctx, check.Lab, "ze", zeCommand("show ospf neighbor"), drainReadyTimeout, zeOSPFNeighborFull); err != nil {
		return fail(1, err)
	}
	if err := waitPeerVerdict(ctx, check.Lab, peerFRR, routerLSACmd, 30*time.Second, time.Second,
		"FRR pre-restart OSPFv2 Router-LSA at metric 10",
		func(output string) error {
			return ospfv2RouterLSAMetricsVerdict(output, 10)
		}); err != nil {
		return fail(1, err)
	}
	preHelper, err := check.Lab.Query(ctx, peerFRR, helperCmd, nil)
	if err != nil {
		return fail(1, err)
	}
	if err := ospfGRHelperPreRestartVerdict(preHelper); err != nil {
		return fail(1, interoplab.WithSearchedOutput(err, preHelper))
	}

	// Assertion 2. Trigger an in-place restart over SSH via `ze signal --user interop restart`.
	// Flags MUST precede the verb because `ze signal` parses with flag.FlagSet.
	restartOp := operation{
		kind:    opExec,
		peer:    "ze",
		command: []string{"ze", zeSignalCommand, "--user", "interop", "restart"},
	}
	if err := runOperation(ctx, check.Network, check.Lab, &restartOp); err != nil {
		return fail(2, err)
	}

	// Assertion 3. FRR enters helper mode for Ze with reason Software Restart
	// and keeps Ze's adjacency Full.
	if err := waitPeerVerdict(ctx, check.Lab, peerFRR, helperCmd, 30*time.Second, drainPollInterval,
		"FRR enters OSPF GR helper mode for Ze", ospfGRHelperActiveVerdict); err != nil {
		return fail(3, err)
	}
	nbrOut, err := check.Lab.Query(ctx, peerFRR, nbrCmd, nil)
	if err != nil {
		return fail(3, err)
	}
	if err := requireContains(nbrOut, drainZeRouterID, ospfStateFull); err != nil {
		return fail(3, err)
	}

	// Assertion 4. Ze's log shows restart-kind drain finished with Grace-LSA
	// acknowledged (reason=1, acked=1, lost=0, unacked=0).
	if err := waitZeLogAll(ctx, check.Lab, drainWaitTimeout,
		drainLogStarted, drainKindRestart,
		"ospf drain: graceful restart Grace-LSA wait finished",
		"reason=1", "acked=1", "lost=0", "unacked=0",
		drainLogFinished); err != nil {
		return fail(4, err)
	}

	// Assertion 5. No 65535 MaxLinkMetric Router-LSA was originated: FRR still
	// holds Ze's Router-LSA at its configured cost 10.
	routerOut, err := check.Lab.Query(ctx, peerFRR, routerLSACmd, nil)
	if err != nil {
		return fail(5, err)
	}
	if err := ospfv2RouterLSAMetricsVerdict(routerOut, 10); err != nil {
		return fail(5, interoplab.WithSearchedOutput(err, routerOut))
	}
	return nil
}

// RFC requirement: RFC3787-4-1 positive -- on SIGTERM with `isis drain-on-shutdown`,
// Ze sets the Overload Bit in its LSP 0, raises wide IPv4/IPv6 reachability to
// 2130706432 and leaked narrow reachability to 63, keeps the L2 adjacency Up
// with every prefix routable on frr-sink, and preserves the overload bit and
// drain metrics after frr-sink clears and re-forms its adjacency mid-wait.
//
// RFC 3787 Section 4: "An implementation SHOULD use the Overload Bit to signal that it is not ready to accept transit traffic."
func checkISISDrainOnShutdownFRR(ctx context.Context, check *interoplab.CheckContext) error {
	const name = "isis-drain-on-shutdown-frr"
	fail := func(assertion int, cause error) error {
		return checkerFailure(ctx, check.Lab, name, assertion, cause)
	}
	if !check.Network.IPv4.IsValid() {
		return fail(1, errors.New("IS-IS drain scenario has no selected IPv4 network"))
	}
	zeHop := networkHostAddress(check.Network, zeHostNumber)
	nbrCmd := []string{cmdVtysh, "-c", frrShowISISNeighbor}
	dbCmd := []string{cmdVtysh, "-c", frrShowISISDatabaseDetail}
	isisRouteCmd := []string{cmdVtysh, "-c", frrShowISISRoute}

	// Assertion 1. Loopback address is present on Ze, L1 adjacency with frr and
	// L2 adjacency with frr-sink are Up, and frr-sink holds Ze's pre-drain L2
	// LSP 0 (overload clear, leaked narrow metric 20) and all four routes via Ze.
	loCheck := operation{
		kind:     opWaitContains,
		peer:     "ze",
		command:  []string{"ip", "-o", "-4", ipObjectAddress, ipActionShow, ipOptionDevice, "lo"},
		contains: []string{drainISISLoopbackPrefix},
		timeout:  30 * time.Second,
	}
	if err := runOperation(ctx, check.Network, check.Lab, &loCheck); err != nil {
		return fail(1, err)
	}
	if _, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout:     drainReadyTimeout,
		Interval:    time.Second,
		Description: "frr L1 IS-IS adjacency Up",
	}, func(probeCtx context.Context) (string, error) {
		return queryAnswered(probeCtx, check.Lab, peerFRR, nbrCmd)
	}, isisAdjacencyUp); err != nil {
		return fail(1, err)
	}
	if _, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout:     drainReadyTimeout,
		Interval:    time.Second,
		Description: "frr-sink L2 IS-IS adjacency Up",
	}, func(probeCtx context.Context) (string, error) {
		return queryAnswered(probeCtx, check.Lab, peerFRRSink, nbrCmd)
	}, isisAdjacencyUp); err != nil {
		return fail(1, err)
	}
	preLSPWants := []isisPrefixExpectation{
		{kind: isisReachNarrowV4, prefix: drainISISNarrowPrefix, metric: 20},
	}
	if err := waitPeerVerdict(ctx, check.Lab, peerFRRSink, dbCmd, drainReadyTimeout, time.Second,
		"frr-sink pre-drain L2 LSP 0 with leaked narrow prefix at metric 20",
		func(output string) error {
			return isisLSPDatabaseVerdict(output, false, preLSPWants)
		}); err != nil {
		return fail(1, err)
	}
	if err := waitISISDrainRoutesOnSink(ctx, check.Lab, zeHop); err != nil {
		return fail(1, err)
	}

	// Assertion 2. Signal SIGTERM to Ze and confirm the stop drain starts.
	if err := check.Lab.Signal(ctx, "ze", signalTERM); err != nil {
		return fail(2, err)
	}
	if err := waitZeLogAll(ctx, check.Lab, 30*time.Second, drainLogStarted, drainKindStop); err != nil {
		return fail(2, err)
	}

	// Assertion 3. During the wait, frr-sink sees Ze's L2 LSP 0 with overload
	// bit set, wide IPv4/IPv6 prefixes at 2130706432, and leaked narrow at 63.
	drainedWants := []isisPrefixExpectation{
		{kind: isisReachWideV4, prefix: drainISISLoopbackPrefix, metric: drainISISWidePrefixCost},
		{kind: isisReachWideV4, prefix: drainISISWideV4Prefix, metric: drainISISWidePrefixCost},
		{kind: isisReachWideV6, prefix: drainISISWideV6Prefix, metric: drainISISWidePrefixCost},
		{kind: isisReachNarrowV4, prefix: drainISISNarrowPrefix, metric: drainISISNarrowPrefixCost},
	}
	if err := waitPeerVerdict(ctx, check.Lab, peerFRRSink, dbCmd, 15*time.Second, drainPollInterval,
		"frr-sink drained L2 LSP 0 with overload bit and drain prefix metrics",
		func(output string) error {
			return isisLSPDatabaseVerdict(output, true, drainedWants)
		}); err != nil {
		return fail(3, err)
	}

	// Assertion 4. Adjacency on frr-sink is still Up and its routing tables
	// (`show isis route`, `show ip route`, `show ipv6 route`) still hold every
	// prefix (loopback, wide IPv4, wide IPv6, leaked narrow) via Ze.
	nbrOut, err := check.Lab.Query(ctx, peerFRRSink, nbrCmd, nil)
	if err != nil {
		return fail(4, err)
	}
	if !isisAdjacencyUp(nbrOut) {
		return fail(4, interoplab.WithSearchedOutput(errors.New("frr-sink IS-IS adjacency dropped during drain"), nbrOut))
	}
	isisRoutesOut, err := check.Lab.Query(ctx, peerFRRSink, isisRouteCmd, nil)
	if err != nil {
		return fail(4, err)
	}
	if err := requireContains(isisRoutesOut, drainISISLoopbackPrefix, drainISISWideV4Prefix, drainISISNarrowPrefix, drainISISWideV6Prefix); err != nil {
		return fail(4, err)
	}
	if err := requireISISDrainRoutesOnSinkNow(ctx, check.Lab, zeHop); err != nil {
		return fail(4, err)
	}

	// Assertion 5 (AC-22). Clear frr-sink's IS-IS adjacency to Ze during the
	// wait by bouncing IS-IS on eth0, wait for Up again, and assert Ze's LSP 0
	// still carries the overload bit and raised drain metrics.
	if _, err := check.Lab.Exec(ctx, peerFRRSink, []string{
		cmdVtysh, "-c", frrConfigureTerminal, "-c", "interface " + containerInterface,
		"-c", "no ip router isis ZE", "-c", "no ipv6 router isis ZE",
	}, nil); err != nil {
		return fail(5, err)
	}
	if _, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout:     10 * time.Second,
		Interval:    drainPollInterval,
		Description: "frr-sink IS-IS adjacency cleared",
	}, func(probeCtx context.Context) (string, error) {
		return queryAnswered(probeCtx, check.Lab, peerFRRSink, nbrCmd)
	}, func(output string) bool {
		return !isisAdjacencyUp(output)
	}); err != nil {
		return fail(5, err)
	}
	if _, err := check.Lab.Exec(ctx, peerFRRSink, []string{
		cmdVtysh, "-c", frrConfigureTerminal, "-c", "interface " + containerInterface,
		"-c", "ip router isis ZE", "-c", "ipv6 router isis ZE",
		"-c", "isis circuit-type level-2-only",
		"-c", "isis metric 10", "-c", "isis priority 32 level-2",
		"-c", "isis hello-interval 1", "-c", "isis hello-multiplier 3",
	}, nil); err != nil {
		return fail(5, err)
	}
	if _, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout:     15 * time.Second,
		Interval:    drainPollInterval,
		Description: "frr-sink IS-IS adjacency re-formed during drain",
	}, func(probeCtx context.Context) (string, error) {
		return queryAnswered(probeCtx, check.Lab, peerFRRSink, nbrCmd)
	}, isisAdjacencyUp); err != nil {
		return fail(5, err)
	}
	if err := waitPeerVerdict(ctx, check.Lab, peerFRRSink, dbCmd, 15*time.Second, drainPollInterval,
		"frr-sink retains Ze overload bit and drain metrics after mid-drain adjacency clear",
		func(output string) error {
			return isisLSPDatabaseVerdict(output, true, drainedWants)
		}); err != nil {
		return fail(5, err)
	}

	// Assertion 6. The drain finishes cleanly.
	if err := waitZeLogAll(ctx, check.Lab, drainWaitTimeout, drainLogFinished); err != nil {
		return fail(6, err)
	}
	return nil
}

func waitISISDrainRoutesOnSink(ctx context.Context, lab interoplab.CheckerLab, zeHop string) error {
	const timeout = 60 * time.Second
	for _, prefix := range []string{drainISISLoopbackPrefix, drainISISWideV4Prefix, drainISISNarrowPrefix} {
		if err := waitPeerVerdict(ctx, lab, peerFRRSink, []string{cmdVtysh, "-c", frrShowIPRoutePrefix + prefix + frrJSONSuffix},
			timeout, time.Second, "frr-sink IS-IS IPv4 route "+prefix,
			func(output string) error {
				return requireRouteInstalledVia(output, prefix, zeHop, sourceISIS)
			}); err != nil {
			return err
		}
	}
	return waitPeerVerdict(ctx, lab, peerFRRSink, []string{cmdVtysh, "-c", frrShowIPv6RoutePrefix + drainISISWideV6Prefix + frrJSONSuffix},
		timeout, time.Second, "frr-sink IS-IS IPv6 route "+drainISISWideV6Prefix,
		func(output string) error {
			return requireIPv6RouteInstalledOnInterface(output, drainISISWideV6Prefix, sourceISIS)
		})
}

func requireISISDrainRoutesOnSinkNow(ctx context.Context, lab interoplab.CheckerLab, zeHop string) error {
	for _, prefix := range []string{drainISISLoopbackPrefix, drainISISWideV4Prefix, drainISISNarrowPrefix} {
		out, err := lab.Query(ctx, peerFRRSink, []string{cmdVtysh, "-c", frrShowIPRoutePrefix + prefix + frrJSONSuffix}, nil)
		if err != nil {
			return err
		}
		if err := requireRouteInstalledVia(out, prefix, zeHop, sourceISIS); err != nil {
			return interoplab.WithSearchedOutput(err, out)
		}
	}
	out6, err := lab.Query(ctx, peerFRRSink, []string{cmdVtysh, "-c", frrShowIPv6RoutePrefix + drainISISWideV6Prefix + frrJSONSuffix}, nil)
	if err != nil {
		return err
	}
	if err := requireIPv6RouteInstalledOnInterface(out6, drainISISWideV6Prefix, sourceISIS); err != nil {
		return interoplab.WithSearchedOutput(err, out6)
	}
	return nil
}
