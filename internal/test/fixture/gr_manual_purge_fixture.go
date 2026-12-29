// Design: docs/guide/graceful-restart.md -- what an operator's purge leaves of a restart cycle
// RFC: standards/rfc/short/rfc4724.md -- Section 4.2, the stale routes of a peer
// RFC: standards/rfc/short/rfc9494.md -- Section 4.2, the long-lived period
// Related: gr_member_as_change_fixture.go -- the routes and the waits these observers share
// Related: register_gr_member_as_change.go -- fixture registration

package fixture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	// The peers of gr-manual-purge-before-end-of-rib.ci that restart.
	grPurgedWhole     = addrLoopbackThird
	grPurgedOneFamily = addrLoopbackFourth
	grPurgedLongLived = "127.0.0.5"

	// grPurgeReturns starts the second connection of each of them.
	grPurgeReturns = "routes-purged"

	// grPurgeKept is the route of grPurgedOneFamily that the operator does not purge.
	grPurgeKept = "2001:db8:2::/48"
	// grPurgeLastPrefix is what grPurgedOneFamily sends after its last End-of-RIB.
	grPurgeLastPrefix = "10.88.22.0/24"
	// grPurgeWatcherLast is what the watcher announces once grPurgeKept was
	// withdrawn.
	grPurgeWatcherLast = "100.66.0.0/24"

	grPurgeRefusedCode = "doctor-bgp-gr-rib-command-failed"
)

// grManualPurge observes gr-manual-purge-before-end-of-rib.ci. Its goal is to prove
// that an operator can purge the routes Graceful Restart retains without breaking
// the cycle that bgp-gr runs. Method: the observer purges by hand while three peers
// are down, and lets them come back once the one with a long-lived period entered
// it. A route each peer sends after its End-of-RIB proves that ze published it.
func grManualPurge(ctx context.Context, p *sdk.Plugin) error {
	restarting := []string{grPurgedWhole, grPurgedOneFamily, grPurgedLongLived}
	for _, address := range append([]string{addrLoopbackSecond}, restarting...) {
		if !rsSourceSequenceWaitUp(ctx, p, address) {
			return fmt.Errorf("bgp-rs never reported %s up", address)
		}
	}
	if err := grPurgeAnnounce(ctx, p, grASChangeAnnounce, restarting...); err != nil {
		return err
	}
	if _, err := grASChangeAwaitRoute(ctx, p, grASChangeWatcherFirst); err != nil {
		return fmt.Errorf("the watcher never confirmed the six routes: %w", err)
	}
	// The peer with the short Restart Time closes last and is purged first.
	for _, address := range restarting {
		if err := grPurgeAnnounce(ctx, p, grASChangeClose, address); err != nil {
			return err
		}
		if !rsSourceSequenceWaitRetained(ctx, p, address) {
			return fmt.Errorf("%s never reached down with its routes retained stale", address)
		}
	}

	// A purge that ends a cycle is reported with what follows from it, so one run
	// shows both.
	ended := errors.Join(
		grPurgeByHand(ctx, p, grPurgedLongLived, ""),
		grPurgeByHand(ctx, p, grPurgedWhole, ""),
		grPurgeByHand(ctx, p, grPurgedOneFamily, " ipv4/unicast"),
	)
	if err := errors.Join(ended, grPurgeReturn(ctx, p, restarting)); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: bgp-gr ended each restart cycle whose routes were purged by hand")
	return nil
}

// grPurgeReturn drives the test from the purges to the end of each restart cycle.
func grPurgeReturn(ctx context.Context, p *sdk.Plugin, restarting []string) error {
	if _, err := grASChangeAwaitRoute(ctx, p, grASChangeWatcherSecond); err != nil {
		return fmt.Errorf("the watcher never confirmed the withdrawal of the purged routes: %w", err)
	}
	if err := grPurgeAwaitLongLived(ctx, p); err != nil {
		return err
	}
	if err := os.WriteFile(grPurgeReturns, []byte("ok"), 0o600); err != nil {
		return fmt.Errorf("write %s: %w", grPurgeReturns, err)
	}
	if _, err := grASChangeAwaitRoute(ctx, p, grASChangeLateAnswer); err != nil {
		return fmt.Errorf("the watcher never confirmed the first route of each second session: %w", err)
	}
	held, err := grASChangeRoutes(ctx, p, grPurgeKept)
	if err != nil {
		return err
	}
	if len(held) != 1 {
		return fmt.Errorf("bgp-rib holds %d routes of %s before the End-of-RIB of its family, want 1: %v", len(held), grPurgeKept, held)
	}
	// The script waits for all three, because ze sends the first two again when the
	// session comes up. The third one releases the last End-of-RIB.
	for _, prefix := range []string{grASChangeAnnounce, grASChangeClose, grIdleFence} {
		if err := grPurgeAnnounce(ctx, p, prefix, grPurgedOneFamily); err != nil {
			return err
		}
	}
	if _, err := grASChangeAwaitRoute(ctx, p, grPurgeLastPrefix); err != nil {
		return fmt.Errorf("the route sent after the last End-of-RIB: %w", err)
	}
	if _, err := grASChangeAwaitRoute(ctx, p, grPurgeWatcherLast); err != nil {
		return fmt.Errorf("the watcher never confirmed the withdrawal of %s: %w", grPurgeKept, err)
	}
	if err := grPurgeAwaitNoCycle(ctx, p, restarting); err != nil {
		return err
	}

	// bgp-gr has run every command of the End-of-RIBs once this returns.
	const quiesce = "request quiesce"
	if err := requireDone13(quiesce, command13(ctx, p, quiesce)); err != nil {
		return err
	}
	const showDoctor = "show doctor"
	for _, command := range []string{"show errors", showDoctor} {
		result := command13(ctx, p, command)
		if err := requireDone13(command, result); err != nil {
			return err
		}
		if strings.Contains(string(result.raw), grPurgeRefusedCode) {
			return fmt.Errorf("%s reports %s: %s", command, grPurgeRefusedCode, result.raw)
		}
	}
	return nil
}

// grPurgeAnnounce sends one route to each address, which their scripts wait for.
func grPurgeAnnounce(ctx context.Context, p *sdk.Plugin, prefix string, addresses ...string) error {
	for _, address := range addresses {
		if _, _, err := p.UpdateRoute(ctx, address, "update text origin igp nhop 1.1.1.1 nlri add "+prefix); err != nil {
			return fmt.Errorf("send %s to %s: %w", prefix, address, err)
		}
	}
	return nil
}

// grPurgeByHand runs the operator's purge for address, and requires that its restart
// cycle is still in the Restart Time afterwards.
func grPurgeByHand(ctx context.Context, p *sdk.Plugin, address, family string) error {
	purge := "request bgp rib purge-stale " + address + family
	if err := requireDone13(purge, command13(ctx, p, purge)); err != nil {
		return err
	}
	row, running, err := grPurgeCycle(ctx, p, address)
	if err != nil {
		return err
	}
	if !running {
		return fmt.Errorf("%s ended the restart cycle that bgp-gr runs for %s", purge, address)
	}
	if number13(row["restart-time"]) == 0 {
		return fmt.Errorf("the Restart Time of %s ended before %s, so this run tested another case", address, purge)
	}
	return nil
}

// grPurgeCycle answers the gr-state row of address, and whether it has one.
func grPurgeCycle(ctx context.Context, p *sdk.Plugin, address string) (map[string]any, bool, error) {
	const command = "show rib | limit protocol bgp | status"
	result := command13(ctx, p, command)
	if err := requireDone13(command, result); err != nil {
		return nil, false, err
	}
	answer := result.object()
	if _, counted := answer["stale-routes"]; !counted {
		return nil, false, fmt.Errorf("%s answered no stale-routes count: %s", command, result.raw)
	}
	// The key is absent when no peer restarts.
	rows, _ := answer["gr-state"].([]any)
	for _, value := range rows {
		row, isRow := value.(map[string]any)
		if isRow && row[columnAddress] == address {
			return row, true, nil
		}
	}
	return nil, false, nil
}

// grPurgeAwaitLongLived polls until grPurgedLongLived left its Restart Time.
func grPurgeAwaitLongLived(ctx context.Context, p *sdk.Plugin) error {
	problem := errors.New("the restart cycles were never read")
	if Poll(ctx, grASChangeAttempts, grASChangeDelay, func() bool {
		row, running, err := grPurgeCycle(ctx, p, grPurgedLongLived)
		if err != nil {
			problem = err
			return false
		}
		problem = fmt.Errorf("%s never entered its long-lived period: %v", grPurgedLongLived, row)
		return running && number13(row["restart-time"]) == 0
	}) {
		return nil
	}
	return problem
}

// grPurgeAwaitNoCycle polls until no address has a restart cycle.
func grPurgeAwaitNoCycle(ctx context.Context, p *sdk.Plugin, addresses []string) error {
	for _, address := range addresses {
		problem := errors.New("the restart cycles were never read")
		if !Poll(ctx, grASChangeAttempts, grASChangeDelay, func() bool {
			row, running, err := grPurgeCycle(ctx, p, address)
			if err != nil {
				problem = err
				return false
			}
			problem = fmt.Errorf("%s is still under gr-state after its last End-of-RIB: %v", address, row)
			return !running
		}) {
			return problem
		}
	}
	return nil
}
