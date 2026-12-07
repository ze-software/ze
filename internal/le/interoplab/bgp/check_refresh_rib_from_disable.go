// Design: docs/architecture/testing/interop.md -- reactor-answered ROUTE-REFRESH for a peer with rib from disable, judged by FRR.
// Related: check_refresh_rib_from_disable_predicate.go -- the pure predicates this checker decides with.
// Related: register_refresh_rib_from_disable.go -- the checker and helper-process registration.
// Related: test/interop/scenarios/refresh-rib-from-disable/ze.conf -- peer1 with rib from disable, static, default-originate, and direct-origin.
package bgp

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/interoplab"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// The refresh-rib-from-disable scenario. Peer peer1 in
// test/interop/scenarios/refresh-rib-from-disable/ze.conf configures
// `bus { participant /bgp/peer/peer1 { rib { from disable; } } }`, so bgp-rib
// sends nothing to peer1 and the reactor answers ROUTE-REFRESH itself
// (ResendDirectAndConfiguredForPeer, RFC 2918 Section 4, RFC 7313 Section 4).
// Three IPv4 unicast routes populate peer1's Adj-RIB-Out: a peer-configured
// static route, a configured default-originate route, and a direct-origin
// route announced by external process endpoint direct-origin.
const (
	refreshRIBFromDisableScenario     = "refresh-rib-from-disable"
	refreshRIBFromDisableStaticPrefix = "198.51.100.0/24"
	refreshRIBFromDisableDefault      = "0.0.0.0/0"
	refreshRIBFromDisableDirectPrefix = "203.0.113.0/24"
	refreshRIBFromDisableRequestBound = 4 * time.Second
	refreshRIBFromDisableLogWait      = 60 * time.Second
	refreshRIBFromDisableEvidenceWait = 20 * time.Second
)

var refreshRIBFromDisablePrefixes = [3]string{
	refreshRIBFromDisableStaticPrefix,
	refreshRIBFromDisableDefault,
	refreshRIBFromDisableDirectPrefix,
}

// checkRefreshRIBFromDisableFRR proves that when a peer configured with
// `rib from disable` sends a normal IPv4 unicast ROUTE-REFRESH via FRR's
// `clear bgp ipv4 unicast <ze> soft in`, Ze answers on the same Established
// session with BoRR, re-sent UPDATEs for configured static, default-originate,
// and direct-origin routes, and EoRR (AC-20; RFC 2918 Section 4; RFC 7313
// Section 4).
//
// FRR's counters (`decodeRefreshCounters`, `refreshAnswered`) prove that FRR
// sent its ROUTE-REFRESH, received Ze's BoRR and EoRR (`routeRefreshRecv` +2),
// and received UPDATEs (`updatesRecv` raised) on the same session without
// restarting. Slicing FRR's append-only `/tmp/frr.log` (`manualEORLogAfter`)
// after the initial three decodes and running `requireRefreshRIBFromDisableDecoded`
// proves FRR decoded re-sent announcement UPDATEs for all three prefixes after
// the clear, and the final route table and session checks confirm FRR kept all
// three routes across EoRR on the original session.
func checkRefreshRIBFromDisableFRR(ctx context.Context, check *interoplab.CheckContext) error {
	if !check.Network.IPv4.IsValid() {
		return errors.New("assertion 1: the refresh-rib-from-disable lab has no selected IPv4 network")
	}
	zeAddress := labIPv4(check.Network, zeHostNumber)
	assertion := 0
	fail := func(cause error) error {
		evidenceCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), refreshRIBFromDisableEvidenceWait)
		defer cancel()
		return checkerFailure(evidenceCtx, check.Lab, refreshRIBFromDisableScenario, assertion, withFRRLogTail(evidenceCtx, check.Lab, cause))
	}
	readLog := func(probeCtx context.Context) (string, error) {
		return check.Lab.Query(probeCtx, peerFRR, []string{cmdCat, frrLogPath}, nil)
	}

	// Assertion 1. FRR's BGP session with ze is Established.
	assertion++
	session := operation{kind: opFRRSession, argument: zeAddress}
	if err := runOperation(ctx, check.Network, check.Lab, &session); err != nil {
		return fail(err)
	}

	// Assertion 2. All three initial routes (static, default-originate, direct)
	// reached FRR's IPv4 unicast BGP table.
	assertion++
	for _, prefix := range refreshRIBFromDisablePrefixes {
		route := operation{kind: opFRRRoute, argument: prefix, timeout: refreshRIBFromDisableLogWait}
		if err := runOperation(ctx, check.Network, check.Lab, &route); err != nil {
			return fail(fmt.Errorf("initial route %s: %w", prefix, err))
		}
	}

	// Assertion 3. FRR's log already contains all three initial decodes, so
	// snapshotting logBefore fences every initial-sync line out of the
	// post-clear tail.
	assertion++
	logBefore, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout:     refreshRIBFromDisableLogWait,
		Interval:    time.Second,
		Description: "FRR's initial decode of static, default, and direct routes from ze",
	}, readLog, func(log string) bool {
		return requireRefreshRIBFromDisableDecoded(log, zeAddress) == nil
	})
	if err != nil {
		return fail(err)
	}

	// Assertion 4. Snapshot FRR's session and message counters before the clear.
	assertion++
	before, err := waitRefreshCounters(ctx, check.Lab, zeAddress, func(refreshCounters) error { return nil })
	if err != nil {
		return fail(err)
	}

	// Assertion 5. Trigger a normal IPv4 unicast ROUTE-REFRESH from FRR.
	assertion++
	softClear := []string{cmdVtysh, "-c", "clear bgp ipv4 unicast " + zeAddress + " soft in"}
	if _, err := check.Lab.Exec(ctx, peerFRR, softClear, nil); err != nil {
		return fail(fmt.Errorf("FRR soft clear: %w", err))
	}

	// Assertion 6. FRR's own counters prove the refresh exchange completed on
	// the same session (ROUTE-REFRESH sent, BoRR + EoRR received, UPDATEs
	// received, unchanged established and dropped counts).
	assertion++
	if _, err := waitRefreshCounters(ctx, check.Lab, zeAddress, func(now refreshCounters) error {
		return refreshAnswered(before, now)
	}); err != nil {
		return fail(err)
	}

	// Assertion 7. FRR's post-clear log tail holds accepted announcement
	// decodes for all three prefixes (static, default-originate, direct).
	assertion++
	var lastTailErr error
	if _, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout:     refreshRIBFromDisableLogWait,
		Interval:    time.Second,
		Description: "FRR's post-clear decode of re-sent static, default, and direct routes from ze",
	}, readLog, func(log string) bool {
		tail, tailErr := manualEORLogAfter(logBefore, log)
		if tailErr != nil {
			lastTailErr = tailErr
			return false
		}
		if decodeErr := requireRefreshRIBFromDisableDecoded(tail, zeAddress); decodeErr != nil {
			lastTailErr = decodeErr
			return false
		}
		lastTailErr = nil
		return true
	}); err != nil {
		if lastTailErr != nil {
			return fail(fmt.Errorf("%w: %w", err, lastTailErr))
		}
		return fail(err)
	}

	// Assertion 8. FRR still holds all three prefixes in its BGP table after
	// EoRR, and the session counters remain on the original session.
	assertion++
	for _, prefix := range refreshRIBFromDisablePrefixes {
		route := operation{kind: opFRRRoute, argument: prefix, timeout: refreshRIBFromDisableLogWait}
		if err := runOperation(ctx, check.Network, check.Lab, &route); err != nil {
			return fail(fmt.Errorf("post-refresh route %s: %w", prefix, err))
		}
	}
	finalCounters, err := waitRefreshCounters(ctx, check.Lab, zeAddress, func(refreshCounters) error { return nil })
	if err != nil {
		return fail(err)
	}
	if err := requireRefreshRIBFromDisableSessionUnchanged(before, finalCounters); err != nil {
		return fail(err)
	}
	return nil
}

// runRefreshRIBFromDisableProcess is the external bus endpoint that announces
// refreshRIBFromDisableDirectPrefix onto peer1's direct rail when peer1 reaches
// Established, then stays connected until container teardown so the route
// remains standing in directOriginTable across FRR's ROUTE-REFRESH.
func runRefreshRIBFromDisableProcess(name string) error {
	plugin, err := sdk.NewFromEnv(name)
	if err != nil {
		return fmt.Errorf("connect %s to engine: %w", name, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var mu sync.Mutex
	plugin.OnEvent(func(event string) error {
		peer, up, decodeErr := manualEORPeerUp(event)
		if decodeErr != nil {
			return decodeErr
		}
		// refuse-by-default: guards manualEORPeerUp -- non-up state events are ignored so only peer-UP announces the direct route.
		if !up {
			return nil
		}
		mu.Lock()
		defer mu.Unlock()
		requestCtx, requestCancel := context.WithTimeout(ctx, refreshRIBFromDisableRequestBound)
		defer requestCancel()
		announced, _, reqErr := plugin.UpdateRoute(
			requestCtx,
			peer.String(),
			"update text origin igp nhop self nlri add "+refreshRIBFromDisableDirectPrefix,
		)
		if reqErr != nil {
			var sentinel textbuf.Buffer
			_ = sentinel.Str("ZE-OBSERVER-FAIL: ").Str(reqErr.Error()).Str("\n").StdErr()
			return reqErr
		}
		if announced != 1 {
			countErr := fmt.Errorf("announce %s to %s counted %d routes, want 1", refreshRIBFromDisableDirectPrefix, peer, announced)
			var sentinel textbuf.Buffer
			_ = sentinel.Str("ZE-OBSERVER-FAIL: ").Str(countErr.Error()).Str("\n").StdErr()
			return countErr
		}
		return nil
	})
	runErr := plugin.Run(ctx, &sdk.Registration{
		Receives: []sdk.MessageReceiveDecl{{Message: "bgp:" + manualEORStateEvent}},
		Sends:    []sdk.MessageSendDecl{{Message: bgpUpdateMessage}},
	})
	if errors.Is(runErr, context.Canceled) {
		return nil
	}
	return runErr
}
