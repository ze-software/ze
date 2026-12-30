// Design: docs/guide/graceful-restart.md -- end-of-rib-wait, how long a neighbor that is back keeps its stale routes
// RFC: standards/rfc/short/rfc4724.md -- Section 4.2, the stale routes of a peer
// Related: register_gr_end_of_rib_wait.go -- fixture registration
// Related: gr_manual_purge_fixture.go -- grPurgeCycle, grPurgeAnnounce and grPurgeAwaitNoCycle
// Related: gr_member_as_change_fixture.go -- the routes and the waits these observers share

package fixture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	// The peers of gr-helper-keeps-stale-after-return.ci that restart.
	grWaitKeeper = addrLoopbackThird  // sends its End-of-RIBs late
	grWaitSilent = addrLoopbackFourth // never sends one

	// grWaitReturns starts the second connection of each of them.
	grWaitReturns = "routes-retained"

	// What each of them announces first after its return.
	grWaitKeeperBack = "10.89.11.0/24"
	grWaitSilentBack = "10.89.13.0/24"
	// The IPv4 route that grWaitSilent sends in both sessions.
	grWaitSilentAgain = "10.89.3.0/24"

	// grWaitPastDeadline is how long after the deadline of the loss the routes are
	// still read: the row gives that deadline in whole seconds.
	grWaitPastDeadline = 2 * time.Second
	grWaitHeldAttempts = 200
)

// grKeepsStaleAfterReturn observes gr-helper-keeps-stale-after-return.ci and its
// forked form. Its goal is to prove that a neighbor that is back keeps its stale routes
// until its End-of-RIB, or until end-of-rib-wait ends. Method: the observer reads the
// deadline that bgp-rib set at the loss, lets both peers come back, and requires every
// stale route until that deadline is over. It then releases the End-of-RIBs of one
// peer. The watcher answers once the stale routes of both peers were withdrawn.
func grKeepsStaleAfterReturn(ctx context.Context, p *sdk.Plugin) error {
	restarting := []string{grWaitKeeper, grWaitSilent}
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
	if err := grPurgeAnnounce(ctx, p, grASChangeClose, restarting...); err != nil {
		return err
	}
	var lossDeadline time.Time
	for _, address := range restarting {
		if !rsSourceSequenceWaitRetained(ctx, p, address) {
			return fmt.Errorf("%s never reached down with its routes retained stale", address)
		}
		deadline, err := grWaitDeadline(ctx, p, address)
		if err != nil {
			return err
		}
		if deadline.After(lossDeadline) {
			lossDeadline = deadline
		}
	}
	if err := os.WriteFile(grWaitReturns, []byte("ok"), 0o600); err != nil {
		return fmt.Errorf("write %s: %w", grWaitReturns, err)
	}
	for _, prefix := range []string{grWaitKeeperBack, grWaitSilentBack} {
		if _, err := grASChangeAwaitRoute(ctx, p, prefix); err != nil {
			return fmt.Errorf("the first route after a return: %w", err)
		}
	}
	for _, address := range restarting {
		moved, err := grWaitDeadline(ctx, p, address)
		if err != nil {
			return err
		}
		if !moved.After(lossDeadline) {
			return fmt.Errorf("the return of %s left the deadline of bgp-rib at %s, and the loss set %s", address, moved, lossDeadline)
		}
	}
	if err := grWaitHeld(ctx, p, lossDeadline.Add(grWaitPastDeadline),
		"10.89.2.0/24", "2001:db8:11::/48", "10.89.4.0/24", "2001:db8:12::/48"); err != nil {
		return err
	}

	// The script of grWaitKeeper waits for all three, because ze sends the first two
	// again when the session comes up. The third one releases its End-of-RIBs.
	for _, prefix := range []string{grASChangeAnnounce, grASChangeClose, grIdleFence} {
		if err := grPurgeAnnounce(ctx, p, prefix, grWaitKeeper); err != nil {
			return err
		}
	}
	if _, err := grASChangeAwaitRoute(ctx, p, grASChangeWatcherSecond); err != nil {
		return fmt.Errorf("the watcher never confirmed the withdrawal of the four stale routes: %w", err)
	}
	again, err := grASChangeRoutes(ctx, p, grWaitSilentAgain)
	if err != nil {
		return err
	}
	if len(again) != 1 {
		return fmt.Errorf("bgp-rib holds %d routes of %s, which %s sent again, want 1: %v", len(again), grWaitSilentAgain, grWaitSilent, again)
	}
	if err := grPurgeAwaitNoCycle(ctx, p, restarting); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: the stale routes of two peers that came back outlived the deadline of the loss, and went at the End-of-RIB and at the end of end-of-rib-wait")
	return nil
}

// grWaitDeadline answers when bgp-rib removes the stale routes of address by itself.
func grWaitDeadline(ctx context.Context, p *sdk.Plugin, address string) (time.Time, error) {
	row, running, err := grPurgeCycle(ctx, p, address)
	if err != nil {
		return time.Time{}, err
	}
	if !running {
		return time.Time{}, fmt.Errorf("bgp-rib runs no restart cycle for %s", address)
	}
	text, _ := row["expires-at"].(string)
	deadline, err := time.Parse(time.RFC3339, text)
	if err != nil {
		return time.Time{}, fmt.Errorf("the gr-state row of %s has no readable expires-at: %w", address, err)
	}
	return deadline, nil
}

// grWaitHeld requires that bgp-rib holds one route of each prefix at every look, the
// last one after until. The passage of a deadline is what the test is about, so the
// clock ends this loop and no other state can.
func grWaitHeld(ctx context.Context, p *sdk.Plugin, until time.Time, prefixes ...string) error {
	var lost error
	ended := Poll(ctx, grWaitHeldAttempts, grASChangeDelay, func() bool {
		over := time.Now().After(until)
		for _, prefix := range prefixes {
			held, err := grASChangeRoutes(ctx, p, prefix)
			if err != nil {
				lost = err
				return true
			}
			if len(held) != 1 {
				lost = fmt.Errorf("bgp-rib holds %d routes of %s before its End-of-RIB and before the end of end-of-rib-wait, want 1", len(held), prefix)
				return true
			}
		}
		return over
	})
	if lost != nil {
		return lost
	}
	if !ended {
		return errors.New("the routes were not read until the deadline of the loss was over")
	}
	return nil
}
