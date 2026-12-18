// Design: docs/architecture/bgp/filter-path-asn.md -- BGP prefix-filter functional fixture helpers

package fixture

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func p12PrefixChainOrder(ctx context.Context, plugin *sdk.Plugin) error {
	if !Poll(ctx, 100, 200*time.Millisecond, func() bool {
		return p12NumberAtLeast(p12PeerField(ctx, plugin, "peer1", "127.0.0.1", "updates-received"), 1)
	}) {
		return fmt.Errorf("ze never received the UPDATE")
	}
	return p12Quiesce(ctx, plugin)
}

// p12PrefixRuleOrder waits for both UPDATEs of prefix-filter-rule-order.ci,
// then requires exactly one route in the Adj-RIB-In: rules run in the order
// the operator wrote them, so one prefix meets its deny rule first and the
// other its accept rule first. Zero routes is a chain that refuses both, two
// is one that accepts both; which prefix survived is the .ci's decision lines.
func p12PrefixRuleOrder(ctx context.Context, plugin *sdk.Plugin) error {
	if !Poll(ctx, 100, 200*time.Millisecond, func() bool {
		return p12NumberAtLeast(p12PeerField(ctx, plugin, "peer1", "127.0.0.1", "updates-received"), 2)
	}) {
		return fmt.Errorf("ze never received both UPDATEs")
	}
	if err := p12Quiesce(ctx, plugin); err != nil {
		return err
	}
	total, ok := p12RouteTotal(ctx, plugin)
	if !ok {
		return fmt.Errorf("show rib | limit protocol bgp | adj-rib-in | status did not return total-routes")
	}
	if total != 1 {
		return fmt.Errorf("expected 1 route (one prefix denied, one accepted by the rule written first), got %d", total)
	}
	fmt.Fprintln(os.Stderr, "OK: one route stored, one refused")
	return nil
}

func p12PrefixReject(ctx context.Context, plugin *sdk.Plugin) error {
	if !Poll(ctx, 100, 200*time.Millisecond, func() bool {
		return p12NumberAtLeast(p12PeerField(ctx, plugin, "peer1", "127.0.0.1", "updates-received"), 1)
	}) {
		return fmt.Errorf("ze never received the UPDATE")
	}
	if err := p12Quiesce(ctx, plugin); err != nil {
		return err
	}
	total, ok := p12RouteTotal(ctx, plugin)
	if !ok {
		return fmt.Errorf("show rib | limit protocol bgp | adj-rib-in | status did not return total-routes")
	}
	if total != 0 {
		return fmt.Errorf("expected 0 routes (implicit deny), got %d", total)
	}
	fmt.Fprintln(os.Stderr, "OK: route correctly rejected by prefix-list (implicit deny)")
	return nil
}
func p12WaitRoutes(minimum int) p12Scenario {
	return func(ctx context.Context, plugin *sdk.Plugin) error {
		if !Poll(ctx, 20, 250*time.Millisecond, func() bool {
			total, ok := p12RouteTotal(ctx, plugin)
			return ok && total >= minimum
		}) {
			return fmt.Errorf("adj-rib-in never reached %d routes", minimum)
		}
		return nil
	}
}

func p12RIBCount(ctx context.Context, plugin *sdk.Plugin) (int, bool) {
	status, data, err := p12DispatchObject(ctx, plugin, cmdShowBGPRIBReceivedCount)
	if err != nil || status != statusDone {
		return 0, false
	}
	value, exists := data["count"]
	if !exists {
		return 0, false
	}
	return p12Number(value)
}

func p12WarnOnlyDropsNLRI(ctx context.Context, plugin *sdk.Plugin) error {
	var count int
	var readable bool
	Poll(ctx, 60, 250*time.Millisecond, func() bool {
		count, readable = p12RIBCount(ctx, plugin)
		return readable && count >= 1
	})
	if !readable {
		return fmt.Errorf("bgp-rib did not answer show rib | limit protocol bgp | received | count")
	}
	if count < 1 {
		return fmt.Errorf("the control route never reached the RIB: count=%d, wanted at least 1", count)
	}
	fmt.Fprintln(os.Stderr, "OK control: an in-limit route is installed, show rib | limit protocol bgp | received | count=", count)

	Poll(ctx, 12, 250*time.Millisecond, func() bool {
		count, readable = p12RIBCount(ctx, plugin)
		return readable && count > 2
	})
	if !readable {
		return fmt.Errorf("show rib | limit protocol bgp | received | count stopped answering")
	}
	if count > 2 {
		return fmt.Errorf("AC-2: warn-only must not install routes past the maximum: count=%d, maximum=2, announced=4, after-control=3", count)
	}
	fmt.Fprintf(os.Stderr, "OK AC-2: %d of 4 announced routes are installed, never past the maximum of 2, so the over-limit UPDATE was dropped\n", count)
	return p12WaitPeersEOR(ctx, plugin, peerNameOne)
}

func p12RouteServerReplay(plugin *sdk.Plugin) p12Scenario {
	var mu sync.Mutex
	eorPeers := make(map[string]struct{})
	forwardSeen := false
	progress := make(chan struct{}, 4)
	plugin.OnEvent(func(event string) error {
		var decoded map[string]any
		if json.Unmarshal([]byte(event), &decoded) != nil {
			return nil //nolint:nilerr // a malformed event is skipped, and failing the handler would end the session
		}
		bgp, _ := decoded["bgp"].(map[string]any)
		message, _ := bgp["message"].(map[string]any)
		if message["direction"] != directionSent {
			return nil
		}
		update, _ := bgp["update"].(map[string]any)
		nlri, hasNLRI := update["nlri"]
		progressed := false
		mu.Lock()
		if !hasNLRI || p12EmptyCollection(nlri) {
			peer, _ := bgp["peer"].(map[string]any)
			remote, _ := peer["remote"].(map[string]any)
			if address, _ := remote["address"].(string); address != "" {
				if _, exists := eorPeers[address]; !exists {
					eorPeers[address] = struct{}{}
					progressed = true
				}
			}
		}
		if !forwardSeen && strings.Contains(string(mustJSONP12(update)), "10.0.0.0/24") {
			forwardSeen = true
			progressed = true
		}
		mu.Unlock()
		if progressed {
			progress <- struct{}{}
		}
		return nil
	})

	return func(ctx context.Context, plugin *sdk.Plugin) error {
		idleWindow := WaitBudget(60, 30*time.Second)
		idle := time.NewTimer(idleWindow)
		defer idle.Stop()
		hard := time.NewTimer(idleWindow * 8)
		defer hard.Stop()

		for {
			mu.Lock()
			complete := len(eorPeers) >= 2 && forwardSeen
			mu.Unlock()
			if complete {
				return p12WaitPeersEOR(ctx, plugin, p12PeerSource)
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-hard.C:
				mu.Lock()
				hardErr := fmt.Errorf("route server replay exceeded hard deadline (eor-peers=%d forward-seen=%t)", len(eorPeers), forwardSeen)
				mu.Unlock()
				return hardErr
			case <-idle.C:
				mu.Lock()
				idleErr := fmt.Errorf("route server replay made no progress for %s (eor-peers=%d forward-seen=%t)", idleWindow, len(eorPeers), forwardSeen)
				mu.Unlock()
				return idleErr
			case <-progress:
				if !idle.Stop() {
					select {
					case <-idle.C:
					default:
					}
				}
				idle.Reset(idleWindow)
			}
		}
	}
}

func p12EmptyCollection(value any) bool {
	switch collection := value.(type) {
	case nil:
		return true
	case []any:
		return len(collection) == 0
	case map[string]any:
		return len(collection) == 0
	default:
		return false
	}
}

func mustJSONP12(value any) []byte {
	raw, _ := json.Marshal(value)
	return raw
}

// p12QuiesceBarrier sends two routes and quiesces. It first waits for peer1's
// initial-sync End-of-RIB: a peer whose TCP connect has not completed is
// reported settled, so without it the quiesce could answer, and the run end,
// before the session the .ci checks exists.
func p12QuiesceBarrier(ctx context.Context, plugin *sdk.Plugin) error {
	if err := p12WaitPeersEOR(ctx, plugin, peerNameOne); err != nil {
		return err
	}
	for _, command := range []string{
		cmdAnnounceFirstPrefix,
		"update text nhop 101.1.101.1 nlri add 1.2.0.0/25",
	} {
		if _, _, err := plugin.UpdateRoute(ctx, "*", command); err != nil {
			return fmt.Errorf("send %q: %w", command, err)
		}
	}
	return p12Quiesce(ctx, plugin)
}
