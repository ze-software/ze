// Design: docs/architecture/bgp/fanout-dedup.md -- route-server fast-path replay functional fixture

package fixture

import (
	"context"
	"fmt"
	"time"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// bgpRSFastpathReplayPrefix03 is the route bgp-rs-fastpath-replay.ci's peer
// announces before the observer enables the fast path.
const bgpRSFastpathReplayPrefix03 = "10.20.30.0/24"

// bgpRSFastpathReplay03 enables the fast path only once the peer's route is
// selected in bgp-rib's Loc-RIB, read through `show rib | limit protocol bgp |
// best`. Enable rebuilds the tracker's state from the Loc-RIB before it
// answers, so the enable answer itself must count that route.
func bgpRSFastpathReplay03(ctx context.Context, p *sdk.Plugin) error {
	if err := bgpRSFastpathNextHopCover03.seed(ctx, p); err != nil {
		return err
	}
	var last any
	if !Poll(ctx, 60, 200*time.Millisecond, func() bool {
		value, err := done03(ctx, p, "show rib | limit protocol bgp | best")
		if err != nil {
			last = err
			return false
		}
		last = value
		doc, ok := value.(map[string]any)
		if !ok {
			return false
		}
		if number03(doc["routes-selected"]) < 1 {
			return false
		}
		routes, ok := doc["routes"].([]any)
		if !ok {
			return false
		}
		for _, raw := range routes {
			row, ok := raw.(map[string]any)
			if ok && row["prefix"] == bgpRSFastpathReplayPrefix03 && row["selected"] == true {
				return true
			}
		}
		return false
	}) {
		return fmt.Errorf("the peer's route never reached the Loc-RIB, last answer: %v", last)
	}
	value, err := done03(ctx, p, "request bgp rib fastpath enable")
	if err != nil {
		return err
	}
	status, ok := value.(map[string]any)
	if !ok || status["enabled"] != true {
		return fmt.Errorf("fast path not enabled: %v", value)
	}
	if number03(status["prefixes"]) != 1 {
		return fmt.Errorf("enable recorded %v prefixes, want the 1 route learned before it: %v", status["prefixes"], value)
	}
	if number03(status["replayed"]) != 1 {
		return fmt.Errorf("enable replayed %v routes from the Loc-RIB, want 1: %v", status["replayed"], value)
	}
	return p12WaitPeersEOR(ctx, p, "test-peer")
}
