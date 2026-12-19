// Design: docs/architecture/behavior/peer-lifecycle.md -- the AS a dynamic member learned
// RFC: standards/rfc/short/rfc4724.md -- Section 4.2, the stale routes of a peer
// Related: gr_member_as_change_fixture.go -- the AS change both observers drive
// Related: register_gr_member_as_change.go -- fixture registration

package fixture

import (
	"context"
	"fmt"
	"os"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	// grASChangeLate starts the late peer: it exists once the second member's
	// prefix was relayed.
	grASChangeLate = "second-member-relayed"
	// grASChangeLateFence is the route sent to the late peer once its replay is
	// complete, and grASChangeLateAnswer the one it announces when it has it.
	grASChangeLateFence  = "198.18.0.0/24"
	grASChangeLateAnswer = "100.65.0.0/24"
)

// grMemberASChangeLatePeer observes gr-dynamic-member-as-change-late-peer.ci. Its
// goal is to prove that a peer that comes up after another AS took the address is
// not replayed the paths of the AS before it. Method: the second member sends no
// End-of-RIB, so nothing but the AS change can remove them. `request quiesce`
// joins the replays bgp-rs owes the late peer, and the fence sent after it
// follows them on that session. The late peer rejects the departed prefix on its
// wire, so it answers the fence only when the prefix did not come before it.
func grMemberASChangeLatePeer(ctx context.Context, p *sdk.Plugin) error {
	if err := grASChangeSequence(ctx, p); err != nil {
		return err
	}
	if err := os.WriteFile(grASChangeLate, []byte("ok"), 0o600); err != nil {
		return fmt.Errorf("write %s: %w", grASChangeLate, err)
	}
	if !rsSourceSequenceWaitUp(ctx, p, addrLoopbackThird) {
		return fmt.Errorf("bgp-rs never reported %s up", addrLoopbackThird)
	}
	const quiesce = "request quiesce"
	if err := requireDone13(quiesce, command13(ctx, p, quiesce)); err != nil {
		return err
	}
	if _, _, err := p.UpdateRoute(ctx, addrLoopbackThird, "update text origin igp nhop 1.1.1.1 nlri add "+grASChangeLateFence); err != nil {
		return fmt.Errorf("send %s to the late peer: %w", grASChangeLateFence, err)
	}
	if _, err := grASChangeAwaitRoute(ctx, p, grASChangeLateAnswer); err != nil {
		return fmt.Errorf("the late peer never confirmed %s: %w", grASChangeLateFence, err)
	}
	fmt.Fprintln(os.Stderr, "OK: a peer that came up after the AS change was replayed no path of the AS before it")
	return nil
}
