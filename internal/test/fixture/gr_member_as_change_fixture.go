// Design: docs/architecture/behavior/peer-lifecycle.md -- the AS a dynamic member learned
// RFC: standards/rfc/short/rfc4724.md -- Section 4.2, the stale routes of a peer
// Related: register_gr_member_as_change.go -- fixture registration
// Related: gr_member_as_change_late_fixture.go -- the observer that adds a late peer
// Related: register_rs_source_sequence.go -- the readers of bgp-rs and bgp-rib used here
// Related: after_files_fixture.go -- starts the second member once grASChangeRetained exists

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
	// grASChangeRetained releases the second member: it exists once bgp-rib
	// holds the route of the first one stale.
	grASChangeRetained = "first-member-retained"

	// grASChangeGone lets the second member of gr-dynamic-member-as-change.ci
	// send: it exists once the received routes were read without the first one's.
	grASChangeGone = "first-member-gone"

	grASChangeSecondASN = 65004
	// Each member announces one prefix of its own.
	grASChangeFirstPrefix  = "10.87.1.0/24"
	grASChangeSecondPrefix = "10.87.2.0/24"
	// The second member announces it right after its End-of-RIB.
	grASChangeSyncedPrefix = "10.87.3.0/24"

	// The routes the observer sends the first member, which its script waits for
	// before it announces its prefix and before it closes TCP.
	grASChangeAnnounce = "192.0.2.0/24"
	grASChangeClose    = "198.51.100.0/24"
	// The routes the watcher announces once it holds the first member's prefix,
	// and once that prefix was withdrawn and the second member's arrived.
	grASChangeWatcherFirst  = "203.0.113.0/24"
	grASChangeWatcherSecond = "100.64.0.0/24"

	grASChangeAttempts = 100
	grASChangeDelay    = 200 * time.Millisecond
)

// grMemberASChange observes gr-dynamic-member-as-change.ci. Its goal is to prove
// that the paths Graceful Restart retained for a listen-range member are gone
// when a peer of another AS is up at its address. Method: the first member
// closes TCP once the watcher holds its prefix, and the second one starts once
// bgp-rib holds that prefix stale. The received routes are then read ONCE, at
// the first look that shows the second AS Established: ze publishes Established
// after the purge, so no wait is allowed there. The route the second member
// announces after its End-of-RIB proves that ze published the End-of-RIB to
// bgp-gr, and the quiesce Observe runs after this joins what bgp-gr did with it.
func grMemberASChange(ctx context.Context, p *sdk.Plugin) error {
	if err := grASChangeSequence(ctx, p); err != nil {
		return err
	}
	if _, err := grASChangeAwaitRoute(ctx, p, grASChangeSyncedPrefix); err != nil {
		return fmt.Errorf("the prefix the second member sends after its End-of-RIB: %w", err)
	}
	fmt.Fprintln(os.Stderr, "OK: the retained path of one AS was gone when another AS came up at its address")
	return nil
}

// grASChangeSequence drives the change of AS and returns once the watcher
// confirmed the withdrawal of the first member's prefix and the second one's.
func grASChangeSequence(ctx context.Context, p *sdk.Plugin) error {
	for _, address := range []string{addrLoopbackSecond, addrLoopback} {
		if !rsSourceSequenceWaitUp(ctx, p, address) {
			return fmt.Errorf("bgp-rs never reported %s up", address)
		}
	}
	if err := grASChangeRelease(ctx, p, grASChangeAnnounce); err != nil {
		return err
	}
	if _, err := grASChangeAwaitRoute(ctx, p, grASChangeWatcherFirst); err != nil {
		return fmt.Errorf("the watcher never confirmed the first member's prefix: %w", err)
	}
	if err := grASChangeRelease(ctx, p, grASChangeClose); err != nil {
		return err
	}
	if !rsSourceSequenceWaitRetained(ctx, p, addrLoopback) {
		return errors.New("the first member never reached down with its route retained stale")
	}
	held, err := grASChangeRoutes(ctx, p, grASChangeFirstPrefix)
	if err != nil {
		return err
	}
	if len(held) != 1 {
		return fmt.Errorf("bgp-rib retains %d routes of %s, want 1: %v", len(held), grASChangeFirstPrefix, held)
	}
	if err := os.WriteFile(grASChangeRetained, []byte("ok"), 0o600); err != nil {
		return fmt.Errorf("write %s: %w", grASChangeRetained, err)
	}

	if err := grASChangeAwaitSecond(ctx, p); err != nil {
		return err
	}
	held, err = grASChangeRoutes(ctx, p, grASChangeFirstPrefix)
	if err != nil {
		return err
	}
	if len(held) != 0 {
		return fmt.Errorf("AS %d is up and bgp-rib still holds %s of the AS before it: %v", grASChangeSecondASN, grASChangeFirstPrefix, held)
	}
	// The second member has sent no End-of-RIB yet, so only the engine's purge can
	// have ended this cycle.
	cycle, running, err := grPurgeCycle(ctx, p, addrLoopback)
	if err != nil {
		return err
	}
	if running {
		return fmt.Errorf("AS %d is up and bgp-rib still runs the restart cycle of the AS before it: %v", grASChangeSecondASN, cycle)
	}
	if err := os.WriteFile(grASChangeGone, []byte("ok"), 0o600); err != nil {
		return fmt.Errorf("write %s: %w", grASChangeGone, err)
	}
	own, err := grASChangeAwaitRoute(ctx, p, grASChangeSecondPrefix)
	if err != nil {
		return fmt.Errorf("the second member's prefix: %w", err)
	}
	if len(own) != 1 {
		return fmt.Errorf("bgp-rib holds %d routes of %s, want 1: %v", len(own), grASChangeSecondPrefix, own)
	}
	if _, err := grASChangeAwaitRoute(ctx, p, grASChangeWatcherSecond); err != nil {
		return fmt.Errorf("the watcher never confirmed the withdrawal of %s and the announcement of %s: %w",
			grASChangeFirstPrefix, grASChangeSecondPrefix, err)
	}
	return nil
}

// grASChangeRelease sends the first member one route, which its script waits for.
func grASChangeRelease(ctx context.Context, p *sdk.Plugin, prefix string) error {
	if _, _, err := p.UpdateRoute(ctx, addrLoopback, "update text origin igp nhop 1.1.1.1 nlri add "+prefix); err != nil {
		return fmt.Errorf("send %s to the first member: %w", prefix, err)
	}
	return nil
}

// grASChangeAwaitSecond returns at the first look that shows the member's
// address Established under the second AS.
func grASChangeAwaitSecond(ctx context.Context, p *sdk.Plugin) error {
	row := pollCommand13(ctx, p, bgpPeerRowsCommand(addrLoopback), grASChangeAttempts, grASChangeDelay, func(r commandResult13) bool {
		return grASChangeUpAs(r) == grASChangeSecondASN
	})
	if as := grASChangeUpAs(row); as != grASChangeSecondASN {
		return fmt.Errorf("no session of AS %d established from %s: %s", grASChangeSecondASN, addrLoopback, row.raw)
	}
	return nil
}

// grASChangeUpAs answers the AS of the peer row while its session is
// Established, and 0 while there is no such session.
func grASChangeUpAs(row commandResult13) int {
	state, _ := peerField13(row, fieldState)
	if state != stateEstablished {
		return 0
	}
	remote, _ := peerField13(row, columnRemoteAS)
	return number13(remote)
}

// grASChangeRoutes answers the received routes bgp-rib holds of prefix.
func grASChangeRoutes(ctx context.Context, p *sdk.Plugin, prefix string) ([]any, error) {
	command := "show rib | limit protocol bgp | limit prefix " + prefix + " | received"
	result := command13(ctx, p, command)
	if err := requireDone13(command, result); err != nil {
		return nil, err
	}
	rows, listed := result.object()["routes"].([]any)
	if !listed {
		return nil, fmt.Errorf("%s answered no routes list: %s", command, result.raw)
	}
	return rows, nil
}

// grASChangeAwaitRoute polls bgp-rib until it holds a received route of prefix.
func grASChangeAwaitRoute(ctx context.Context, p *sdk.Plugin, prefix string) ([]any, error) {
	var rows []any
	problem := errors.New("the routes were never read")
	if Poll(ctx, grASChangeAttempts, grASChangeDelay, func() bool {
		var err error
		rows, err = grASChangeRoutes(ctx, p, prefix)
		if err != nil {
			problem = err
			return false
		}
		problem = fmt.Errorf("bgp-rib holds no received route of %s", prefix)
		return len(rows) != 0
	}) {
		return rows, nil
	}
	return nil, problem
}
