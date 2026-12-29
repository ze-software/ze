// Design: docs/architecture/testing/ci-format.md — the compiled observer API
// RFC: standards/rfc/short/rfc9494.md -- Section 4.3, LLGR_STALE is never removed
// Related: register_gr_sender_facts.go -- registers this observer

package fixture

import (
	"context"
	"fmt"
	"time"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// llgrStalePreservedRoutes is the number of UPDATEs each destination is owed: the
// LLGR_STALE route and the fresh control. Their attributes differ, so one UPDATE
// never holds both.
const llgrStalePreservedRoutes = 2

// llgrStaleCommunityPreserved keeps the daemon up until every destination was
// sent both routes, then replays both to dest-internal, which puts the stale one
// on the stale readvertise rail, and waits for that. The destinations assert the
// bytes; this observer only names the one that was never sent them.
func llgrStaleCommunityPreserved(ctx context.Context, p *sdk.Plugin) error {
	if err := plugin15WaitEOR(ctx, p, "source"); err != nil {
		return err
	}
	// One call for each destination, not a loop:
	// TestPluginObserversWaitForTheScriptedPeer reads constant names only.
	if err := llgrStalePreservedWait(ctx, p, "dest-none", llgrStalePreservedRoutes); err != nil {
		return err
	}
	if err := llgrStalePreservedWait(ctx, p, "dest-remove", llgrStalePreservedRoutes); err != nil {
		return err
	}
	if err := llgrStalePreservedWait(ctx, p, "dest-internal", llgrStalePreservedRoutes); err != nil {
		return err
	}
	replay := plugin15Dispatch(ctx, p, "clear bgp rib out dest-internal family ipv4/unicast")
	if !plugin15Done(replay) {
		return fmt.Errorf("the replay to dest-internal was refused: %s", replay.text())
	}
	return llgrStalePreservedWait(ctx, p, "dest-internal", 2*llgrStalePreservedRoutes)
}

// llgrStalePreservedWait waits until the peer name was sent want routes.
func llgrStalePreservedWait(ctx context.Context, p *sdk.Plugin, name string, want float64) error {
	sent := func(answer plugin15Result) bool { return llgrStalePreservedSent(answer, want) }
	answer := plugin15PollCommand(ctx, p, "show bgp peer | limit name "+name, 24, 250*time.Millisecond, sent)
	if !sent(answer) {
		return fmt.Errorf("%s was not sent its %.0f routes: %s", name, want, answer.text())
	}
	return nil
}

// llgrStalePreservedSent reports whether the one peer of the answer was sent
// want routes, End-of-RIB markers not counted.
func llgrStalePreservedSent(answer plugin15Result, want float64) bool {
	if !plugin15Done(answer) {
		return false
	}
	peers, err := plugin15PeerRows(answer)
	// refuse-by-default: guards llgrStalePreservedWait -- an answer that cannot be read is not "sent": the poll repeats, then the caller fails with the answer's text
	if err != nil {
		return false
	}
	if len(peers) != 1 {
		return false
	}
	return plugin15Number(peers[0]["updates-sent"])-plugin15Number(peers[0]["eor-sent"]) >= want
}
