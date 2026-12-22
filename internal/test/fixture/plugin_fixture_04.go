// Design: docs/architecture/bgp/fanout-dedup.md -- route-server fast-path and local-AS plugin fixtures

package fixture

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func init() {
	Register("plugin/bgp-rs-reactor-fastpath-fallback", rsObserver04(1, "10.0.0.0/24", false), StopsDaemon)
	Register("plugin/bgp-rs-reactor-fastpath", rsObserver04(2, "10.0.0.0/24", true), StopsDaemon)
	Register("plugin/bgp-local-as-options", rsObserver04(5, "10.0.0.0/24", true), StopsDaemon)
	Register("plugin/bgp-local-as-inbound-untouched", rsObserver04(3, "10.0.0.0/24", true), StopsDaemon)
	Register("plugin/bgp-rs-relay-aspath-transparency", rsObserver04(3, "10.0.0.0/24", true), StopsDaemon)
	// One prepend reached one client, and the request value was stripped from
	// what both clients were written (reactor recordRSCommunityEdits).
	Register("plugin/rs-prepend-control-community", rsObserver04(3, "10.0.0.0/24", true,
		"ze_bgp_rs_prepend_applied_total 1",
		"ze_bgp_rs_large_control_community_stripped_total 2"), StopsDaemon)
	// The marker route 10.0.1.0/24 is the one both receivers get: the RS:X
	// whitelist withholds 10.0.0.0/24 from one of them on purpose.
	Register("plugin/rs-control-community-scrub", rsObserver04(3, "10.0.1.0/24", true), StopsDaemon)
	Register("plugin/rs-control-community-scrub-local-as", rsObserver04(3, "10.0.1.0/24", true), StopsDaemon)
	Register("plugin/bgp-rs-replaying-gate", rsObserver04(1, "", true), StopsDaemon)
	Register("plugin/prefixsid-ebgp-egress-boundary", rsObserver04(3, "10.0.0.0/24", true), StopsDaemon)
	Register("plugin/bgp-summary-flat-payload", observe04(summaryFlat04), StopsDaemon)
	Register("plugin/bgp-summary-route-counts", observe04(summaryCounts04), StopsDaemon)
	Register("plugin/bmp-lg-bestpath-isolation", bmpBestpath04, StopsDaemon)
	Register("plugin/bmp-lg-disconnect", bmpDisconnect04, StopsDaemon)
	Register("plugin/bmp-lg-ingest", bmpIngest04, StopsDaemon)
	Register("plugin/bmp-lg-http-routes", bmpLGHTTPRoutes04, StopsDaemon)
	Register("plugin/bmp-locrib", observe04(markerObserver04(100, 100*time.Millisecond)), StopsDaemon)
	Register("plugin/bmp-locrib-collector", bmpCollector04("locrib"))
	Register("plugin/bmp-locrib-dump-order", bmpLocRIBDumpOrderObserver04, StopsDaemon)
	Register("plugin/bmp-locrib-dump-order-collector", bmpCollector04(modeLocRIBDumpOrder04))
	Register("plugin/bmp-receiver-messages", bmpMessages04, StopsDaemon)
	Register("plugin/bmp-receiver-session", bmpReceiverSessionDriver04, StopsDaemon)
	Register("plugin/bmp-sender-peer-up-open", observe04(markerObserver04(60, 250*time.Millisecond)), StopsDaemon)
	Register("plugin/bmp-sender-peer-up-open-collector", bmpCollector04("peer-up"))
	Register("plugin/bmp-sender-route-mirroring", observe04(markerObserver04(60, 250*time.Millisecond)), StopsDaemon)
	Register("plugin/bmp-sender-route-mirroring-collector", bmpCollector04("mirroring"))
	Register("plugin/bmp-sender-route-monitoring", observe04(markerObserver04(60, 250*time.Millisecond)), StopsDaemon)
	Register("plugin/bmp-sender-route-monitoring-collector", bmpCollector04("monitoring"))
	// A larger fallback than the others: the collector waits for TWO Statistics
	// Reports at the one-second interval the .ci configures, so the marker it
	// writes is a second or more behind the first message ze sends.
	Register("plugin/bmp-sender-statistics", observe04(markerObserver04(100, 250*time.Millisecond)), StopsDaemon)
	Register("plugin/bmp-sender-statistics-collector", bmpCollector04("statistics"))
	Register("plugin/bmp-sessions-show", bmpSessions04, StopsDaemon)
	Register("plugin/bmp-slow-collector-reset", observe04(bmpSlowObserver04), StopsDaemon)
	Register("plugin/bmp-slow-collector-reset-collector", bmpSlowCollector04)
	Register("plugin/capture-interface-show", observe04(captureInterface04), StopsDaemon)
	Register("plugin/clear-dns-cache", observe04(clearDNS04), StopsDaemon)
	Register("plugin/cli-commit-reject-plugin", commitRejectPlugin04)
	Register("plugin/cli-commit-reject-driver", cliCommitDriver04(true))
	Register("plugin/cli-commit-transactional", cliCommitDriver04(false))
	Register("plugin/cli-grammar-action-first", observe04(grammarActionFirst04), StopsDaemon)
	Register("plugin/cli-log-set", observe04(logSet04), StopsDaemon)
	Register("plugin/cli-log-show", observe04(logShow04), StopsDaemon)
	Register("plugin/cli-metrics-deep-show", observe04(metricsDeepShow04), StopsDaemon)
	Register("plugin/cli-metrics-list-deep", observe04(metricsListDeep04), StopsDaemon)
	Register("plugin/cli-metrics-list", observe04(metricsList04), StopsDaemon)
	Register("plugin/cli-metrics-plugin-health", observe04(metricsPluginHealth04), StopsDaemon)
	Register("plugin/cli-metrics-show", observe04(metricsShow04), StopsDaemon)
	Register("plugin/cli-run-command-peer", observe04(runCommandPeer04), StopsDaemon)
	Register("plugin/cli-run-command", observe04(runCommand04), StopsDaemon)
	Register("plugin/cli-summary-show", observe04(summaryShow04), StopsDaemon)
	Register("plugin/commit-announce-held-until-end", observe04(commitAnnounceHeldUntilEnd04), StopsDaemon)
	Register("plugin/commit-end-peer-rows", observe04(commitEndPeerRows04), StopsDaemon)
	Register("plugin/commit-end-per-peer-report", observe04(commitEndPerPeerReport04), StopsDaemon)
	Register("plugin/community-attributes-json", communityAttributes04, StopsDaemon)
}

func observe04(s ObserverScenario) Driver {
	return func(ctx context.Context, args []string) error {
		if len(args) != 0 {
			return fmt.Errorf("unexpected arguments: %v", args)
		}
		return Observe(ctx, "fixture-plugin-04", &sdk.Registration{}, s)
	}
}

func command04(ctx context.Context, p *sdk.Plugin, command string) (string, any, error) {
	status, raw, err := p.DispatchCommand(ctx, command)
	if err != nil {
		if status == statusError || strings.HasPrefix(err.Error(), "rpc error:") {
			return statusError, err.Error(), nil
		}
		return status, nil, err
	}
	if len(raw) == 0 {
		return status, nil, nil
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return status, nil, fmt.Errorf("decode %q: %w", command, err)
	}
	if text, ok := value.(string); ok && json.Valid([]byte(text)) {
		if err := json.Unmarshal([]byte(text), &value); err != nil {
			return status, nil, fmt.Errorf("decode nested %q: %w", command, err)
		}
	}
	return status, value, nil
}

func commandMap04(ctx context.Context, p *sdk.Plugin, command string) (string, map[string]any, error) {
	status, value, err := command04(ctx, p, command)
	if err != nil {
		return status, nil, err
	}
	m, _ := value.(map[string]any)
	return status, m, nil
}

func requireDone04(ctx context.Context, p *sdk.Plugin, command string) (map[string]any, error) {
	status, data, err := commandMap04(ctx, p, command)
	if err != nil {
		return nil, err
	}
	if status != statusDone {
		return nil, fmt.Errorf("%s: status=%s data=%v", command, status, data)
	}
	return data, nil
}

func number04(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case json.Number:
		f, _ := n.Float64()
		return f
	case int:
		return float64(n)
	case int64:
		return float64(n)
	}
	return 0
}

func stringSlice04(v any) []string {
	rows, _ := v.([]any)
	out := make([]string, 0, len(rows))
	for _, row := range rows {
		if s, ok := row.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func mapSlice04(v any) []map[string]any {
	rows, _ := v.([]any)
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		if m, ok := row.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

// peerAddress04 is the address of the only peer these fixtures configure.
const peerAddress04 = "127.0.0.1"

func findPeer04(summary map[string]any) map[string]any {
	for _, peer := range mapSlice04(summary["peers"]) {
		if peer["address"] == peerAddress04 {
			return peer
		}
	}
	return nil
}

func pollCommand04(ctx context.Context, p *sdk.Plugin, attempts int, command string, pred func(string, any) bool) (string, any, error) {
	var status string
	var value any
	var lastErr error
	ok := Poll(ctx, attempts, 200*time.Millisecond, func() bool {
		status, value, lastErr = command04(ctx, p, command)
		return lastErr == nil && pred(status, value)
	})
	if !ok {
		if lastErr != nil {
			return status, value, lastErr
		}
		return status, value, fmt.Errorf("%s did not reach the required state: status=%s data=%v", command, status, value)
	}
	return status, value, nil
}

func waitPeerEOR04(ctx context.Context, p *sdk.Plugin) error {
	_, _, err := pollCommand04(ctx, p, 40, "show bgp", func(status string, value any) bool {
		data, _ := value.(map[string]any)
		peer := findPeer04(data)
		return status == statusDone && peer != nil && number04(peer["eor-sent"]) >= 1
	})
	return err
}
