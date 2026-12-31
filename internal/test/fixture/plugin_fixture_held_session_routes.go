// Design: docs/architecture/testing/runner-architecture.md -- compiled fixtures that a .ci drives
// Related: register_held_session_routes.go -- the registration of this driver
// Related: plugin_fixture_end_of_rib_deferred.go -- eorDeferredRestart, eorDeferredEnd and the status of the hold
// Related: plugin_fixture_gr_restart_defers.go -- the configuration and both neighbors
// RFC: standards/rfc/short/rfc4724.md -- Section 4.1, the deferral of route selection
package fixture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// heldSessionLeavesNoRoute starts Ze again with `request restart`. Its goal is to prove
// that a session which ends during the startup delay leaves no route in bgp-rib. Method:
// the second neighbor announces a route, ends its session with a Cease before the
// release, comes back and does not announce the route again.
func heldSessionLeavesNoRoute(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: plugin/held-session-leaves-no-route <port>")
	}
	port := args[0]
	dir, err := filepath.Abs(".")
	if err != nil {
		return err
	}
	if err := eorDeferredRestart(ctx, dir, grDeferConfig(port, false), func(sshPort string) error {
		return grDeferWith(ctx, sshPort, port, func(ctx context.Context, run *grDeferRun) error {
			return heldSessionRoutes(ctx, port, run)
		})
	}); err != nil {
		return err
	}
	_, err = os.Stderr.WriteString("OK: the session that ended during the startup delay left no route, and none of its routes was advertised\n")
	return err
}

func heldSessionRoutes(ctx context.Context, port string, run *grDeferRun) error {
	const command = "show rib | limit protocol bgp | limit prefix " + grDeferOnlyFirst + " | received"
	awaitRoute := func(what string, count int) error {
		return grDeferAwait(ctx, what, func() (bool, error) {
			peers, err := grDeferRoutes(run.sshPort, command)
			return len(peers) == count, err
		})
	}
	if err := grDeferAnnounce(run.second, grDeferSecondPath, 3, grDeferOnlyFirstNLRI); err != nil {
		return err
	}
	if err := awaitRoute("the route of the held session stored", 1); err != nil {
		return err
	}
	held := grDeferStatus{
		// refuse-by-default: guards heldSessionLeavesNoRoute -- the answer Ze has to give, compared and never reported as one
		Holding: true, Reason: grDeferNotReleased, Default: true, MaxDelay: 120, Expected: 2, Held: 2,
	}
	if err := eorDeferredAwaitStatus(ctx, "both neighbors held", run.status, held); err != nil {
		return err
	}

	// A Cease without the N bit of RFC 8538 ends the session with no retention.
	if err := eorDeferredEnd(run.second); err != nil {
		return fmt.Errorf("the session that ends during the startup delay: %w", err)
	}
	if err := eorTableAwaitDown(ctx, run.sshPort); err != nil {
		return err
	}
	if err := awaitRoute("the route of the ended session removed", 0); err != nil {
		return err
	}
	status, err := run.status()
	if err != nil {
		return err
	}
	if !status.Holding {
		return fmt.Errorf("the hold ended before the route was judged: %+v", status)
	}

	next, err := eorTableReconnect(ctx, port, 65002)
	if err != nil {
		return err
	}
	defer next.Close() //nolint:errcheck // owned socket, closed after every assertion
	if err := grDeferEndOfRIB(next); err != nil {
		return err
	}
	if err := grDeferEndOfRIB(run.first); err != nil {
		return err
	}
	released := grDeferStatus{
		// refuse-by-default: guards heldSessionLeavesNoRoute -- the answer Ze has to give, compared and never reported as one
		Released: true, Reason: eorDeferredConverged, Default: true, MaxDelay: 120, Expected: 2, Held: 2, Converged: 2,
	}
	if err := eorDeferredAwaitStatus(ctx, "the hold released by both End-of-RIBs", run.status, released); err != nil {
		return err
	}
	// What the release sent is on the wire before the fence is announced.
	if err := storageConsumerCLI(run.sshPort, grDeferQuiesce, nil); err != nil {
		return err
	}
	if err := grDeferAnnounce(next, grDeferSecondPath, 3, grDeferFenceNLRI); err != nil {
		return err
	}
	seen, err := grDeferRead(run.first, grDeferFenceNLRI, grDeferSecondAdvertised)
	if err != nil {
		return fmt.Errorf("the first neighbor never got the fence %s: %w", grDeferFence, err)
	}
	if seen[string(grDeferOnlyFirstNLRI)] {
		return fmt.Errorf("the first neighbor got %s, which only the ended session announced", grDeferOnlyFirst)
	}
	return nil
}
