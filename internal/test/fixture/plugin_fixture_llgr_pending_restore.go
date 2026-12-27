// Design: docs/architecture/testing/ci-format.md — the compiled observer API
// RFC: standards/rfc/short/rfc9494.md -- Section 4.3, LLGR_STALE stays on a route that is further advertised
// Related: register_gr_sender_facts.go -- registers this observer
// Related: reload_fixture_live_stages.go -- runLiveStage, which runs each step

package fixture

import (
	"context"
	"fmt"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// llgrPendingRestoreSteps takes 10.1.0.0/24 to the state the test is about: its
// neighbor asked for its routes under a policy that denies it, so bgp-rib holds
// it as a route policy withdrew, its source is in LLGR, and policy permits it
// again. Each marker file is written by the neighbor's test peer.
var llgrPendingRestoreSteps = [...]string{
	`has show bgp peer 127.0.0.2 | json => "state":"established"`,
	`has show bgp peer 127.0.0.1 | json => "state":"established"`,
	// The source announces 10.1.0.0/24 behind this route.
	`route 127.0.0.1 update text origin igp nhop 10.0.0.1 nlri add 192.0.2.0/24`,
	`await-file announced`,
	`has show rib bgp | advertised => 10.1.0.0/24`,
	// No bgp-adj-rib-in runs, so the reload cannot judge the route again: the
	// neighbor still holds it, and its ROUTE-REFRESH is what withdraws it.
	`reload config-deny.conf`,
	`has show rib bgp | advertised => 10.1.0.0/24`,
	// The neighbor sends ROUTE-REFRESH behind this route.
	`route 127.0.0.2 update text med 1 nhop 2001:db8::ff mp ipv6/unicast add 2001:db8::ff00/128`,
	`await-file withdrawn`,
	`lacks show rib bgp | advertised => 10.1.0.0/24`,
	// The source closes TCP behind this route.
	`route 127.0.0.1 update text origin igp nhop 10.0.0.1 nlri add 198.51.100.0/24`,
	`has show rib | limit protocol bgp | limit prefix 10.1.0.0/24 | limit community 65535:6 | received => "stale-level":2`,
	`reload config-permit.conf`,
}

// llgrPendingRestore runs llgrPendingRestoreSteps, then asks bgp-rib to send its
// routes again as bgp-gr does, and keeps the daemon up until the neighbor has
// read the restored route. The neighbor asserts the bytes. The replay goes to
// every neighbor but the named owner, and no neighbor has this one.
func llgrPendingRestore(ctx context.Context, p *sdk.Plugin) error {
	for _, step := range llgrPendingRestoreSteps {
		if err := runLiveStage(ctx, p, step); err != nil {
			return fmt.Errorf("LLGR-PENDING-RESTORE %q: %w", step, err)
		}
	}
	replay := plugin15Dispatch(ctx, p, "clear bgp rib out-excluding-owner owner 18446744073709551615 family ipv4/unicast")
	if !plugin15Done(replay) {
		return fmt.Errorf("the replay of the permitted route was refused: %s", replay.text())
	}
	return runLiveStage(ctx, p, "await-file restored")
}
