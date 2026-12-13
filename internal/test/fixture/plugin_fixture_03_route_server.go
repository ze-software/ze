// Design: docs/architecture/bgp/fanout-dedup.md -- route-server observer and withdrawal functional fixtures

package fixture

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func routeServerObserver03(expectedPeers int, waitForward bool) ObserverScenario {
	return func(ctx context.Context, p *sdk.Plugin) error {
		if !waitPeersEOR03(ctx, p, expectedPeers) {
			return fmt.Errorf("route-server replay did not send End-of-RIB to %d peers", expectedPeers)
		}
		if waitForward {
			if !Poll(ctx, 40, 250*time.Millisecond, func() bool {
				rows, err := peerRows03(ctx, p, "")
				if err != nil {
					return false
				}
				for peer := range rows {
					if count, err := realUpdates03(ctx, p, peer); err == nil && count > 0 {
						return true
					}
				}
				return false
			}) {
				return fmt.Errorf("route-server replay did not forward the route")
			}
		}
		return nil
	}
}

func bgpRSControlWithdraw03(ctx context.Context, p *sdk.Plugin) error {
	if err := withdrawSeedReceipts03(ctx, p); err != nil {
		return err
	}
	if err := quiesce03(ctx, p); err != nil {
		return err
	}
	if !Poll(ctx, 40, 250*time.Millisecond, func() bool {
		count, err := realUpdates03(ctx, p, "127.0.0.3")
		return err == nil && count >= 4
	}) {
		return fmt.Errorf("included client was not sent the seed, both halves and the fence")
	}
	count, err := realUpdates03(ctx, p, "127.0.0.3")
	if err != nil {
		return err
	}
	if count != 4 {
		return fmt.Errorf("included client was sent %d route UPDATEs, want 4 including seed", count)
	}
	if !Poll(ctx, 40, 250*time.Millisecond, func() bool {
		count, err := realUpdates03(ctx, p, "127.0.0.2")
		return err == nil && count >= 3
	}) {
		return fmt.Errorf("excluded client was not sent the seed, withdrawal and fence")
	}
	count, err = realUpdates03(ctx, p, "127.0.0.2")
	if err != nil {
		return err
	}
	if count != 3 {
		return fmt.Errorf("excluded client was sent %d route UPDATEs, want 3 including seed", count)
	}
	return nil
}

// withdrawSeedReceipts03 releases the mixed UPDATE only after both receivers
// acknowledge the source's seed. The peer scripts MUST write these run-relative
// files after checking the seed, and MUST wait for the source-only release route.
func withdrawSeedReceipts03(ctx context.Context, p *sdk.Plugin) error {
	if err := withdrawSourceReady03(ctx, p, 3); err != nil {
		return err
	}
	for _, path := range [...]string{"withdraw-seed-2.received", "withdraw-seed-3.received"} {
		if !Poll(ctx, 40, 100*time.Millisecond, func() bool {
			info, err := os.Stat(path)
			return err == nil && info.Mode().IsRegular()
		}) {
			return fmt.Errorf("withdrawal seed receipt missing: %s", path)
		}
	}
	if _, _, err := p.UpdateRoute(ctx, "127.0.0.1", "update text origin igp nhop 1.1.1.1 nlri add 192.0.3.0/24"); err != nil {
		return fmt.Errorf("release mixed UPDATE after seed receipts: %w", err)
	}
	fmt.Fprintln(os.Stderr, "OK: both receivers acknowledged original withdrawal seed")
	return nil
}

// withdrawSourceReady03 releases the source only after every destination can
// receive the seed. Source scripts MUST await this route before advertising;
// receivers MUST keep reading independently while the source waits for receipts.
func withdrawSourceReady03(ctx context.Context, p *sdk.Plugin, peers int) error {
	if !waitPeersEOR03(ctx, p, peers) {
		return fmt.Errorf("withdrawal seed readiness: %d peers did not send EOR", peers)
	}
	if _, _, err := p.UpdateRoute(ctx, "127.0.0.1", "update text origin igp nhop 1.1.1.1 nlri add 192.0.4.0/24"); err != nil {
		return fmt.Errorf("release original withdrawal seed: %w", err)
	}
	return nil
}

// bgpRSFastpathEnabled03 is the file the fast-path observer writes once the
// tracker is on, and the file the .ci's peer holds its route behind
// (option=await-file). It is relative for the reason dynamicGroupMarker02 is.
//
// forwarded counts UPDATE bytes read through Change.Forward, which only a change
// made while the tracker is enabled carries, and this observer runs from
// OnAllPluginsReady, which the engine does NOT order before peer startup
// (sendPostStartupToAll, plugin/server/poststartup.go). A route learned before
// enable is recorded by the enable replay with no bytes (bgpRSFastpathReplay03),
// so without the hold forwarded can stay 0 under load.
const bgpRSFastpathEnabled03 = "bgp-rs-fastpath.enabled"

// bgpRSFastpathNextHopCover03 covers the 101.1.101.1 NEXT_HOP carried by
// bgp-rs-fastpath.ci and bgp-rs-fastpath-replay.ci so RFC 4271 Section 9.1.2
// next-hop admission admits 10.20.30.0/24 into the Loc-RIB.
var bgpRSFastpathNextHopCover03 = terminalCovers{
	label:     "bgp-rs-fastpath",
	device:    "fastpath-fixture0",
	instance:  4271,
	addresses: []string{"101.1.101.1"},
}

func bgpRSFastpath03(ctx context.Context, p *sdk.Plugin) error {
	if err := bgpRSFastpathNextHopCover03.seed(ctx, p); err != nil {
		return err
	}
	value, err := done03(ctx, p, "request bgp rib fastpath enable")
	if err != nil {
		return err
	}
	data, ok := value.(map[string]any)
	if !ok || data["enabled"] != true {
		return fmt.Errorf("fast path not enabled: %v", value)
	}
	if err := os.WriteFile(bgpRSFastpathEnabled03, []byte("enabled"), 0o600); err != nil {
		return fmt.Errorf("release the peer's route after enabling the fast path: %w", err)
	}
	var last any
	if !Poll(ctx, 60, 200*time.Millisecond, func() bool {
		value, err := done03(ctx, p, "request bgp rib fastpath status")
		if err != nil {
			last = err
			return false
		}
		last = value
		status, ok := value.(map[string]any)
		return ok && number03(status["forwarded"]) > 0
	}) {
		return fmt.Errorf("fast path read no forward-handle bytes, last status: %v", last)
	}
	return p12WaitPeersEOR(ctx, p, "test-peer")
}

func bgpRSPprof03(ctx context.Context, p *sdk.Plugin, port string) error {
	if !waitPeersEOR03(ctx, p, 1) {
		return fmt.Errorf("initial-sync EOR never reached the wire")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:"+port+"/debug/pprof/", http.NoBody)
	if err != nil {
		return err
	}
	response, err := (&http.Client{Timeout: 5 * time.Second}).Do(request)
	if err != nil {
		return fmt.Errorf("pprof endpoint not reachable: %w", err)
	}
	defer response.Body.Close() //nolint:errcheck // the body is read
	raw, err := io.ReadAll(response.Body)
	if err != nil {
		return fmt.Errorf("read pprof index: %w", err)
	}
	body := string(raw)
	for _, profile := range []string{"profile", "heap", "allocs"} {
		if !strings.Contains(body, profile) {
			return fmt.Errorf("pprof index missing profile %s", profile)
		}
	}
	return nil
}

func pollHTTP03(ctx context.Context, url string, attempts int, ready func(string) bool) (string, error) {
	client := &http.Client{Timeout: time.Second}
	var body string
	var lastErr error
	ok := Poll(ctx, attempts, 250*time.Millisecond, func() bool {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
		if err != nil {
			lastErr = err
			return false
		}
		resp, err := client.Do(request)
		if err != nil {
			lastErr = err
			return false
		}
		defer resp.Body.Close() //nolint:errcheck // the body is read
		raw, err := io.ReadAll(resp.Body)
		if err != nil {
			lastErr = err
			return false
		}
		body = string(raw)
		return ready(body)
	})
	if !ok {
		if lastErr != nil {
			return body, lastErr
		}
		return body, fmt.Errorf("condition not met at %s", url)
	}
	return body, nil
}
