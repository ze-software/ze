// Design: docs/architecture/behavior/peer-lifecycle.md -- how long an idle dynamic member stays
// RFC: standards/rfc/short/rfc9494.md -- Section 4.2, how long a stale route is retained
// Related: gr_member_as_change_fixture.go -- the routes and the waits both observers use
// Related: register_gr_member_as_change.go -- fixture registration

package fixture

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	// grIdleClockGone starts the second neighbor whose member is a clock: it
	// exists once the member of the first one was removed.
	grIdleClockGone = "first-clock-gone"
	// grIdleFence is the route sent to the watcher while it still holds the
	// retained prefix.
	grIdleFence = "198.18.0.0/24"
)

// grMemberIdle observes gr-dynamic-member-idle.ci. Its goal is to prove that the
// idle time of a listen-range member does not end the retention of its paths, and
// that the member goes once the retention did. Method: the removal of two members
// that state no Graceful Restart, one after the other, is the clock. Their idle
// time has the same length as the retained member's, and each starts after one of
// that member's did, so an idle time of the retained member ended before each
// removal.
func grMemberIdle(ctx context.Context, p *sdk.Plugin) error {
	for _, address := range []string{addrLoopbackSecond, addrLoopback} {
		if !rsSourceSequenceWaitUp(ctx, p, address) {
			return fmt.Errorf("bgp-rs never reported %s up", address)
		}
	}
	if err := grASChangeRelease(ctx, p, grASChangeAnnounce); err != nil {
		return err
	}
	if _, err := grASChangeAwaitRoute(ctx, p, grASChangeWatcherFirst); err != nil {
		return fmt.Errorf("the watcher never confirmed the member's prefix: %w", err)
	}
	if err := grASChangeRelease(ctx, p, grASChangeClose); err != nil {
		return err
	}
	if !rsSourceSequenceWaitRetained(ctx, p, addrLoopback) {
		return errors.New("the member never reached down with its route retained stale")
	}

	for _, starts := range []string{grASChangeRetained, grIdleClockGone} {
		if err := os.WriteFile(starts, []byte("ok"), 0o600); err != nil {
			return fmt.Errorf("write %s: %w", starts, err)
		}
		if err := grIdleClockTick(ctx, p); err != nil {
			return fmt.Errorf("the neighbor that starts after %s: %w", starts, err)
		}
	}
	present, err := grIdleMemberPresent(ctx, p, addrLoopback)
	if err != nil {
		return err
	}
	if !present {
		return errors.New("the member whose path is retained was removed at the end of an idle time")
	}
	held, err := grASChangeRoutes(ctx, p, grASChangeFirstPrefix)
	if err != nil {
		return err
	}
	if len(held) != 1 {
		return fmt.Errorf("bgp-rib retains %d routes of %s after two idle times, want 1: %v", len(held), grASChangeFirstPrefix, held)
	}
	// What ze withdrew from the watcher before now is in front of this route.
	if _, _, err := p.UpdateRoute(ctx, addrLoopbackSecond, "update text origin igp nhop 1.1.1.1 nlri add "+grIdleFence); err != nil {
		return fmt.Errorf("send %s to the watcher: %w", grIdleFence, err)
	}
	if _, err := grASChangeAwaitRoute(ctx, p, grASChangeWatcherSecond); err != nil {
		return fmt.Errorf("the watcher never confirmed %s with %s still announced: %w", grIdleFence, grASChangeFirstPrefix, err)
	}

	const purge = "request bgp rib purge-stale " + addrLoopback
	if err := requireDone13(purge, command13(ctx, p, purge)); err != nil {
		return err
	}
	if _, err := grASChangeAwaitRoute(ctx, p, grASChangeLateAnswer); err != nil {
		return fmt.Errorf("the watcher never confirmed the withdrawal of %s: %w", grASChangeFirstPrefix, err)
	}
	if err := grIdleAwaitGone(ctx, p, addrLoopback); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: an idle member stayed with its retained path and was removed after the retention ended")
	return nil
}

// grIdleClockTick waits until a neighbor at 127.0.0.3 is up, has it close TCP, and
// returns once its member is gone.
func grIdleClockTick(ctx context.Context, p *sdk.Plugin) error {
	if !rsSourceSequenceWaitUp(ctx, p, addrLoopbackThird) {
		return fmt.Errorf("bgp-rs never reported %s up", addrLoopbackThird)
	}
	if _, _, err := p.UpdateRoute(ctx, addrLoopbackThird, "update text origin igp nhop 1.1.1.1 nlri add "+grASChangeClose); err != nil {
		return fmt.Errorf("send %s to %s: %w", grASChangeClose, addrLoopbackThird, err)
	}
	return grIdleAwaitGone(ctx, p, addrLoopbackThird)
}

// grIdleAwaitGone polls until ze has no peer at address.
func grIdleAwaitGone(ctx context.Context, p *sdk.Plugin, address string) error {
	problem := errors.New("the peers were never read")
	if Poll(ctx, grASChangeAttempts, grASChangeDelay, func() bool {
		present, err := grIdleMemberPresent(ctx, p, address)
		if err != nil {
			problem = err
			return false
		}
		problem = fmt.Errorf("the member at %s was never removed", address)
		return !present
	}) {
		return nil
	}
	return problem
}

// grIdleMemberPresent reports whether ze has a peer at address. It reads every
// peer, and an answer without the watcher is a failure, never an absence: the
// configuration holds that peer for the whole test.
func grIdleMemberPresent(ctx context.Context, p *sdk.Plugin, address string) (bool, error) {
	rows, err := dispatchBGPPeerRows(ctx, p, "")
	if err != nil {
		return false, err
	}
	if _, configured := bgpPeerRowFor(rows, addrLoopbackSecond); !configured {
		return false, fmt.Errorf("show bgp peer names no peer at %s, which the configuration holds", addrLoopbackSecond)
	}
	_, present := bgpPeerRowFor(rows, address)
	return present, nil
}
