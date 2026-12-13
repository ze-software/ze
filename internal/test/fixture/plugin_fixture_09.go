// Design: docs/architecture/l2tp/subscriber-session-model.md -- interface, BGP announce/withdraw, and L2TP show functional fixtures

package fixture

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func init() {
	Register("plugin/interface-type-show", interfaceTypeShow09, StopsDaemon)
	Register("plugin/ipv4-announce-withdraw", announceWithdraw09("ipv4/unicast", "origin igp local-preference 200 nhop 10.0.1.254 nlri add 10.0.1.0/24", "nlri del 10.0.1.0/24"), StopsDaemon)
	Register("plugin/ipv6-announce-withdraw", announceWithdraw09("ipv6/unicast", "origin igp local-preference 200 nhop 2001::11 mp ipv6/unicast add fc00:1::/64", "mp ipv6/unicast del fc00:1::/64"), StopsDaemon)
	Register("plugin/l2tp-config-show", l2tpConfigShow09, StopsDaemon)
	Register("plugin/l2tp-empty-show", l2tpEmptyShow09, StopsDaemon)
	Register("plugin/l2tp-health-show", l2tpHealthShow09, StopsDaemon)
	Register("plugin/l2tp-history-show", l2tpHistoryShow09, StopsDaemon)
	Register("plugin/l2tp-session-detail-show", l2tpSessionDetailShow09, StopsDaemon)
	Register("plugin/l2tp-sessions-show", l2tpSessionsShow09, StopsDaemon)
	Register("plugin/l2tp-statistics-show", l2tpStatisticsShow09, StopsDaemon)
	Register("plugin/l2tp-tunnel-detail-show", l2tpTunnelDetailShow09, StopsDaemon)
	Register("plugin/l2tp-tunnels-show", l2tpTunnelsShow09, StopsDaemon)
	Register("plugin/l2tp-history-show-peer", l2tpPeer09(true))
	Register("plugin/l2tp-session-detail-show-peer", l2tpPeer09(true))
	Register("plugin/l2tp-sessions-show-peer", l2tpPeer09(true))
	Register("plugin/l2tp-statistics-show-peer", l2tpPeer09(false))
	Register("plugin/l2tp-tunnel-detail-show-peer", l2tpPeer09(false))
	Register("plugin/l2tp-tunnels-show-peer", l2tpPeer09(false))
	Register("plugin/lg-aspath-search", lgASPathSearch, StopsDaemon)
	Register("plugin/lg-covering-lookup", lgCoveringLookup, StopsDaemon)
	Register("plugin/lg-csv-download", lgCSVDownload09, StopsDaemon)
	Register("plugin/lg-named-next-hop", lgNamedNextHopDriver, StopsDaemon)
	Register("plugin/lg-origin-search", lgOriginSearch, StopsDaemon)
	Register("plugin/lg-paginate", lgInjectRoutes09("lg-paginate"))
	Register("plugin/lg-peer-history", lgPeerHistory, StopsDaemon)
	Register("plugin/lg-route-age", lgRouteAge, StopsDaemon)
	Register("plugin/lg-simulated-network", lgSimulatedNetworkFixture)
	Register("plugin/lg-simulated-unchanged-next-hop", lgSimulatedNextHopUnchangedFixture)
	Register("plugin/lg-ui-pages", lgInjectRoutes09("lg-ui-pages"))
	Register("plugin/lg-tls-default-on", lgTLSDefaultOn09)
	Register("plugin/lg-token-gate", lgTokenGate09)
	Register("plugin/llgr-egress-state-unloaded", llgrReadvertise09, StopsDaemon)
	Register("plugin/llgr-readvertise-multipeer", llgrReadvertise09, StopsDaemon)
	Register("plugin/local-pref-strip-ebgp", localPrefStrip09, StopsDaemon)
	Register("plugin/mcp-tools-list-hidden-command", mcpHiddenCommand09)
	Register("plugin/med-ibgp-post-selection-removal", medRawDrop09, StopsDaemon)
	Register("plugin/med-locally-set-reaches-peer", medLocallySet09)
	Register("plugin/med-not-propagated-across-as", rsObserver09("med-not-propagated-across-as", 3), StopsDaemon)
	Register("plugin/med-removal-before-decision", medRemovalBeforeDecision09, StopsDaemon)
	Register("plugin/med-removal-configured", rsObserver09("med-removal-configured", 2), StopsDaemon)
	Register("plugin/med-removal-export-refused", rsObserver09("med-removal-export-refused", 2), StopsDaemon)
	Register("plugin/metrics-flap-notification-duration", metricsFlap09, StopsDaemon)
	Register("plugin/metrics-name-show", metricsNameShow09, StopsDaemon)
	Register("plugin/metrics-session-lifecycle", metricsLifecycle09, StopsDaemon)
	Register("plugin/modify-accumulator-per-peer-isolation", accumulatorIsolation09, StopsDaemon)
	Register("plugin/rpki-ov-community-ebgp-boundary", rpkiOVBoundary09, StopsDaemon)
}

type commandResult09 struct {
	status string
	data   any
	text   string
	err    error
}

func dispatch09(ctx context.Context, p *sdk.Plugin, command string) commandResult09 {
	status, raw, err := p.DispatchCommand(ctx, command)
	r := commandResult09{status: status, err: err}
	if err != nil {
		r.text = err.Error()
		return r
	}
	if len(raw) == 0 {
		return r
	}
	for range 4 {
		var decoded any
		if err := json.Unmarshal(raw, &decoded); err != nil {
			r.err = fmt.Errorf("decode %q: %w", command, err)
			r.text = string(raw)
			return r
		}
		text, encoded := decoded.(string)
		if !encoded {
			r.data = decoded
			encodedData, _ := json.Marshal(decoded)
			r.text = string(encodedData)
			return r
		}
		r.data = text
		r.text = text
		if !json.Valid([]byte(text)) {
			return r
		}
		raw = json.RawMessage(text)
	}
	r.err = fmt.Errorf("decode %q: result remained JSON text after 4 layers", command)
	return r
}

func done09(r commandResult09) bool { return r.status == statusDone && r.err == nil }

func map09(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func list09(v any) []any {
	rows, _ := v.([]any)
	return rows
}

func number09(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	case json.Number:
		i, _ := n.Int64()
		return int(i)
	}
	return 0
}

func observe09(ctx context.Context, name string, scenario ObserverScenario) error {
	return Observe(ctx, name, &sdk.Registration{}, scenario)
}
func passiveObserve09(ctx context.Context, name string, registration *sdk.Registration, scenario ObserverScenario) error {
	if declared, err := answerQuery(mergeObserverSends(registration)); declared {
		return err
	}
	plugin, err := newObserver(name)
	if err != nil {
		return fmt.Errorf("connect observer %s: %w", name, err)
	}
	defer plugin.Close() //nolint:errcheck // fixture teardown
	result := make(chan error, 1)
	plugin.OnAllPluginsReady(func() error {
		go func() {
			scenarioErr := invokeScenario(ctx, plugin, scenario)
			result <- scenarioErr
			if scenarioErr != nil {
				_ = plugin.Close()
			}
		}()
		return nil
	})
	runErr := runObserver(ctx, plugin, registration)
	select {
	case scenarioErr := <-result:
		return errors.Join(scenarioErr, runErr)
	default:
		return runErr
	}
}

// announceWithdraw09 announces one route, then withdraws it, quiescing after
// each so the withdraw cannot overtake the announce on the wire. It ends the
// test itself: its peer lingers, so the peer's completion on the withdraw can
// no longer stop the daemon while a quiesce is still in flight. After both
// commands it waits for the peer's eor-sent counter, a session that is synced,
// then returns, and Observe quiesces and requests the shutdown.
func announceWithdraw09(family, add, del string) Driver {
	return func(ctx context.Context, _ []string) error {
		return observe09(ctx, "announce-routes", func(ctx context.Context, p *sdk.Plugin) error {
			if err := fixture10WaitEOR(ctx, p, "peer1", 60); err != nil {
				return err
			}
			for _, command := range []string{add, del} {
				announced, withdrawn, err := p.UpdateRoute(ctx, "*", "update text "+command)
				if err != nil {
					return fmt.Errorf("%s update %q: %w", family, command, err)
				}
				if announced+withdrawn == 0 {
					return fmt.Errorf("%s update %q acknowledged no routes", family, command)
				}
				if quiesced := dispatch09(ctx, p, "request quiesce"); !done09(quiesced) {
					return fmt.Errorf("%s update %q quiesce: status=%s data=%s", family, command, quiesced.status, quiesced.text)
				}
			}
			return fixture10WaitEOR(ctx, p, "peer1", 60)
		})
	}
}

func interfaceTypeShow09(ctx context.Context, _ []string) error {
	return observe09(ctx, "interface-type-show-test", func(ctx context.Context, p *sdk.Plugin) error {
		if err := p12WaitPeersEOR(ctx, p, "peer1"); err != nil {
			return err
		}
		all := dispatch09(ctx, p, "show interface")
		allWrapper := map09(all.data)
		rows, _ := allWrapper["interfaces"].([]any)
		if !done09(all) || len(rows) == 0 {
			return fmt.Errorf("interface-all: expected a non-empty list, status=%s data=%s", all.status, all.text)
		}
		wanted := ""
		expected := make([]string, 0)
		for _, value := range rows {
			row := map09(value)
			typeName, _ := row["type"].(string)
			if wanted == "" && typeName != "" {
				wanted = typeName
			}
		}
		if wanted == "" {
			return fmt.Errorf("interface-all: no interface carries a type: %s", all.text)
		}
		for _, value := range rows {
			row := map09(value)
			if typeName, _ := row["type"].(string); strings.EqualFold(typeName, wanted) {
				if name, ok := row[fieldName].(string); ok {
					expected = append(expected, name)
				}
			}
		}
		slices.Sort(expected)
		filtered := dispatch09(ctx, p, "show interface | limit type "+wanted)
		wrapper := map09(filtered.data)
		filteredRows, ok := wrapper["interfaces"].([]any)
		if !done09(filtered) || !ok {
			return fmt.Errorf("interface-type: expected interfaces wrapper, status=%s data=%s", filtered.status, filtered.text)
		}
		got := make([]string, 0, len(filteredRows))
		for _, value := range filteredRows {
			row := map09(value)
			name, _ := row[fieldName].(string)
			typeName, _ := row["type"].(string)
			got = append(got, name)
			if !strings.EqualFold(typeName, wanted) {
				return fmt.Errorf("interface-type %s: row %s has type=%q", wanted, name, typeName)
			}
		}
		slices.Sort(got)
		if strings.Join(got, "\x00") != strings.Join(expected, "\x00") {
			return fmt.Errorf("interface-type %s: filtered set %v != expected %v", wanted, got, expected)
		}
		unknown := "zz-not-an-interface-type"
		rejected := dispatch09(ctx, p, "show interface | limit type "+unknown)
		if err := checkInterfaceTypeRefusal09(rejected, unknown, wanted); err != nil {
			return err
		}
		// "[a b]" is the text fmt's %v gives a []string.
		var out textbuf.Buffer
		out.Str("OK: show interface | limit type ").Str(wanted).Str(" -> [").Join(got, " ").
			Str("]; ").Str(unknown).Str(" rejected\n").StdErr() //nolint:errcheck // fixture diagnostics
		return nil
	})
}

// The dispatcher judges the type before a handler can return a status.
// Only a dispatch RPC refusal can establish that the value was rejected.
func checkInterfaceTypeRefusal09(result commandResult09, unknown, wanted string) error {
	if result.status != "" {
		return fmt.Errorf("interface-type %s: expected dispatch refusal, got status=%s data=%s", unknown, result.status, result.text)
	}
	if result.err == nil {
		return fmt.Errorf("interface-type %s: expected RPC refusal, got no answer", unknown)
	}
	refusal, ok := errors.AsType[*rpc.RPCCallError](result.err)
	if !ok {
		return fmt.Errorf("interface-type %s: expected RPC refusal, got %w", unknown, result.err)
	}
	problem, rest, _ := strings.Cut(refusal.Message, "\n")
	if problem != "unknown interface type "+unknown {
		return fmt.Errorf("interface-type %s: unexpected problem: %w", unknown, refusal)
	}
	reason, fix, _ := strings.Cut(rest, "\n")
	names, ok := strings.CutPrefix(reason, "Registered interface types are ")
	if !ok {
		return fmt.Errorf("interface-type: missing registered types: %w", refusal)
	}
	registered := strings.Split(strings.ToLower(names), ", ")
	if !slices.Contains(registered, strings.ToLower(wanted)) {
		return fmt.Errorf("interface-type: missing known type %s: %w", wanted, refusal)
	}
	example, ok := strings.CutPrefix(fix, "fix: show interface | limit type ")
	if !ok {
		return fmt.Errorf("interface-type: missing fix: %w", refusal)
	}
	if !slices.Contains(registered, strings.ToLower(example)) {
		return fmt.Errorf("interface-type: fix uses an unregistered type: %w", refusal)
	}
	return nil
}

func injectRoute09(ctx context.Context, p *sdk.Plugin, peer, prefix string) error {
	command := fmt.Sprintf("request bgp rib inject %s ipv4/unicast %s origin igp nhop %s aspath 2914,65100", peer, prefix, peer)
	r := dispatch09(ctx, p, command)
	if !done09(r) {
		return fmt.Errorf("%s: status=%s data=%s", command, r.status, r.text)
	}
	return nil
}

// lgNextHopCoverArgument09 is the driver argument that asks lgInjectRoutes09 to
// give the injected next hop a route first. A scenario that reads the best
// table owes it: bgp-rib excludes a route whose next hop does not resolve
// before ranking (RFC 4271 Section 9.1.2), and every injected route uses the
// next hop 10.0.1.1, which no configured route reaches.
const lgNextHopCoverArgument09 = "next-hop-cover"

// lgNextHopCover09 is the static 10.0.1.1/32 the argument installs. The
// instance is the RFC whose admission the route satisfies.
var lgNextHopCover09 = terminalCovers{label: "looking glass", device: "lg-fixture0",
	instance: 4271, addresses: []string{addrLGPeerFirst}}

// lgInjectRoutes09 injects 15 routes under the peer 10.0.1.1 and stays attached
// until shutdown. With lgNextHopCoverArgument09 it first installs
// lgNextHopCover09 and waits until 10.0.1.1 resolves through it; without, the
// routes are stored and never best.
func lgInjectRoutes09(name string) Driver {
	return func(ctx context.Context, args []string) error {
		cover := false
		switch len(args) {
		case 0:
		case 1:
			if args[0] != lgNextHopCoverArgument09 {
				return fmt.Errorf("%s: unknown argument %q, want none or %q", name, args[0], lgNextHopCoverArgument09)
			}
			cover = true
		default:
			return fmt.Errorf("%s: %d arguments, want none or %q", name, len(args), lgNextHopCoverArgument09)
		}
		return passiveObserve09(ctx, name, &sdk.Registration{}, func(ctx context.Context, p *sdk.Plugin) error {
			if cover {
				if err := lgNextHopCover09.install(ctx, p); err != nil {
					return err
				}
				fmt.Fprintln(os.Stderr, "OK: next hop 10.0.1.1 resolves through static 10.0.1.1/32 on lg-fixture0")
			}
			for i := range 15 {
				if err := injectRoute09(ctx, p, addrLGPeerFirst, fmt.Sprintf("10.20.%d.0/24", i)); err != nil {
					return err
				}
			}
			fmt.Fprintln(os.Stderr, "OK: 15 routes injected")
			return nil
		})
	}
}

func lgCSVDownload09(ctx context.Context, _ []string) error {
	return observe09(ctx, "lg-csv", func(ctx context.Context, p *sdk.Plugin) error {
		if err := p12WaitPeersEOR(ctx, p, "peer1"); err != nil {
			return err
		}
		const peer = addrLGPeerFirst
		if err := injectRoute09(ctx, p, peer, "10.20.0.0/24"); err != nil {
			return err
		}
		port := os.Getenv("ZE_LG_PORT")
		if port == "" {
			return fmt.Errorf("csv: ZE_LG_PORT not set in plugin environment")
		}
		url := "http://127.0.0.1:" + port + "/lg/peer/" + peer + "/download"
		client := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{Proxy: nil}}
		var resp *http.Response
		var lastErr error
		lastStatus := 0
		if !Poll(ctx, 75, 200*time.Millisecond, func() bool {
			request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
			if err != nil {
				lastErr = err
				return false
			}
			candidate, err := client.Do(request)
			lastErr = err
			if err != nil {
				return false
			}
			lastStatus = candidate.StatusCode
			if candidate.StatusCode != http.StatusOK {
				_ = candidate.Body.Close()
				return false
			}
			resp = candidate
			return true
		}) {
			if lastStatus != 0 {
				return fmt.Errorf("csv: expected HTTP 200, got %d", lastStatus)
			}
			return fmt.Errorf("csv: LG download never responded at %s: %w", url, lastErr)
		}
		defer resp.Body.Close() //nolint:errcheck // the body is read
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			return fmt.Errorf("csv: read body: %w", err)
		}
		cd, ct := resp.Header.Get("Content-Disposition"), resp.Header.Get("Content-Type")
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("csv: expected HTTP 200, got %d", resp.StatusCode)
		}
		if !strings.Contains(cd, "routes-"+peer+".csv.gz") {
			return fmt.Errorf("csv: Content-Disposition filename mismatch: %q", cd)
		}
		if ct != "application/gzip" {
			return fmt.Errorf("csv: Content-Type expected application/gzip, got %q", ct)
		}
		zr, err := gzip.NewReader(bytes.NewReader(body))
		if err != nil {
			return fmt.Errorf("csv: body is not valid gzip: %w", err)
		}
		textBytes, err := io.ReadAll(zr)
		_ = zr.Close()
		if err != nil {
			return fmt.Errorf("csv: decompress body: %w", err)
		}
		text := string(textBytes)
		if !strings.Contains(text, "prefix,next-hop,as-path,origin,local-pref,med") || !strings.Contains(text, "10.20.0.0/24") {
			return fmt.Errorf("csv: gzip body missing header or injected route: %.200q", text)
		}
		fmt.Fprintf(os.Stderr, "OK: csv download status=%d cd=%q ct=%q\n", resp.StatusCode, cd, ct)
		return nil
	})
}

func uint16Arg09(args []string, index int, fallback uint16) (uint16, error) {
	if len(args) <= index {
		return fallback, nil
	}
	n, err := strconv.ParseUint(args[index], 0, 16)
	return uint16(n), err
}
