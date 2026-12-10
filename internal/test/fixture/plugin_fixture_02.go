package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func init() {
	Register("plugin/api-rib-inject", observer02("rib-inject-test", apiRIBInject02), StopsDaemon)
	Register("plugin/api-rib-out-clear", observer02("rib-out-clear-test", apiRIBOutClear02), StopsDaemon)
	Register("plugin/api-rib-out-show", observer02("rib-out-show-test", apiRIBOutShow02), StopsDaemon)
	Register("plugin/api-rib-withdraw", observer02("rib-withdraw-test", apiRIBWithdraw02), StopsDaemon)
	Register("plugin/api-route-refresh", observer02("route-refresh-test", apiRouteRefresh02), StopsDaemon)
	Register("plugin/api-subscribe", observer02("subscribe-test", apiSubscribe02), StopsDaemon)
	Register("plugin/api-unsubscribe", observer02("unsubscribe-test", apiUnsubscribe02), StopsDaemon)
	Register("plugin/as112-disable", observer02("as112-disable-test", as112Disable02), StopsDaemon)
	Register("plugin/as112-doh", as112DoH02, StopsDaemon)
	Register("plugin/as112-dot-pki", observer02("as112-dot-pki-test", as112DotPKI02), StopsDaemon)
	Register("plugin/as112-dot", observer02("as112-dot-test", func(ctx context.Context, plugin *sdk.Plugin) error {
		return as112Enabled02(ctx, plugin, "127.0.0.1:18853", 20, "dot-bound")
	}), StopsDaemon)
	Register("plugin/as112-enable", observer02("as112-enable-test", func(ctx context.Context, plugin *sdk.Plugin) error {
		return as112Enabled02(ctx, plugin, "", 0, "")
	}), StopsDaemon)
	Register("plugin/as112-health", observer02("as112-health-test", as112Health02), StopsDaemon)
	Register("plugin/asn4-transcode-pooled-buffer", routeServerObserver02("shutdown-after-up", 2, "10.0.0.0/24"), StopsDaemon)
	Register("plugin/aspath-filter-accept", observer02("test-aspath-accept", adjRIBRouteObserver02), StopsDaemon)
	Register("plugin/aspath-filter-chain", observer02("test-aspath-chain", adjRIBRouteObserver02), StopsDaemon)
	Register("plugin/aspath-filter-reject", observer02("test-aspath-reject", updateReceivedObserver02), StopsDaemon)
	Register("plugin/aspath-filter-shortform", observer02("test-aspath-short", adjRIBRouteObserver02), StopsDaemon)
	Register("plugin/aspath-length-reject", observer02("test-aspath-len", updateReceivedObserver02), StopsDaemon)
	Register("plugin/attach-process-delivery-graph", deliveryGraphDriver02, StopsDaemon)
	Register("plugin/authz-rpc-identity", observer02("rpc-dispatcher", authzRPCIdentity02), StopsDaemon)
	Register("plugin/bestpath-reason", observer02("reason-test", bestpathReason02), StopsDaemon)
	Register("plugin/bfd-auth-sha1", observer02("bfd-auth-sha1-test", bfdAuthSHA102), StopsDaemon)
	Register("plugin/bfd-auth-simple-password", observer02("bfd-auth-simple-password-test", bfdAuthSimplePassword02), StopsDaemon)
	Register("plugin/llgr-stale-received-depreferenced", observer02("llgr-received-test", llgrStaleReceived02), StopsDaemon)
	// The reject-asn drivers sit beside the as-path ones because they are the
	// same shape: one filter chain, one route, and a decision read off the log.
	Register("plugin/path-asn-filter-accept", observer02("test-path-asn-accept", adjRIBRouteObserver02), StopsDaemon)
	Register("plugin/path-asn-filter-export-reject", pathASNExportDriver02(), StopsDaemon)
	Register("plugin/path-asn-filter-peer-is-listed", observer02("test-path-asn-peer-listed", adjRIBRouteObserver02), StopsDaemon)
	Register("plugin/path-asn-filter-reject", observer02("test-path-asn-reject", updateReceivedObserver02), StopsDaemon)
	Register("plugin/path-asn-show", observer02("test-path-asn-show", pathASNShow02), StopsDaemon)
}

func observer02(name string, scenario ObserverScenario) Driver {
	return func(ctx context.Context, args []string) error {
		if len(args) != 0 {
			return fmt.Errorf("%s takes no arguments", name)
		}
		return Observe(ctx, name, &sdk.Registration{}, scenario)
	}
}

// as112DoH02 drives as112-doh. Its argument is the runner-leased $PORT2, the
// port the test's config gives the DoH listener: a fixed port collided with
// every other test that bound 18443 at the same time (rbac-web-config-deny).
func as112DoH02(ctx context.Context, args []string) error {
	address, err := as112DoHAddress02(args)
	if err != nil {
		return err
	}
	return Observe(ctx, "as112-doh-test", &sdk.Registration{}, func(ctx context.Context, plugin *sdk.Plugin) error {
		return as112Enabled02(ctx, plugin, address, 20, "doh-bound")
	})
}

// as112DoHAddress02 is the loopback address as112-doh expects its DoH listener
// on: the one port the test passes, never a fixed one.
func as112DoHAddress02(args []string) (string, error) {
	if len(args) != 1 {
		return "", fmt.Errorf("plugin/as112-doh takes one argument, the DoH listen port, got %d", len(args))
	}
	port, err := parsePort(args, 0)
	if err != nil {
		return "", err
	}
	return net.JoinHostPort(addrLoopback, strconv.Itoa(port)), nil
}

func command02(ctx context.Context, plugin *sdk.Plugin, command string) (string, json.RawMessage, error) {
	status, data, err := plugin.DispatchCommand(ctx, command)
	if err != nil {
		if status == statusError || strings.HasPrefix(err.Error(), "rpc error:") {
			encoded, marshalErr := json.Marshal(err.Error())
			return statusError, encoded, marshalErr
		}
		return status, nil, err
	}
	return status, data, nil
}

func requireDone02(ctx context.Context, plugin *sdk.Plugin, command string) (json.RawMessage, error) {
	status, data, err := command02(ctx, plugin, command)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", command, err)
	}
	if status != statusDone {
		return nil, fmt.Errorf("%s: status=%s data=%s", command, status, data)
	}
	return data, nil
}

func decode02(raw json.RawMessage, out any) error {
	if len(raw) == 0 {
		return nil
	}
	if raw[0] == '"' {
		var text string
		if err := json.Unmarshal(raw, &text); err != nil {
			return err
		}
		raw = json.RawMessage(text)
	}
	return json.Unmarshal(raw, out)
}

func text02(raw json.RawMessage) string {
	if len(raw) != 0 && raw[0] == '"' {
		var text string
		if json.Unmarshal(raw, &text) == nil {
			return text
		}
	}
	return string(raw)
}

func map02(raw json.RawMessage) (map[string]any, error) {
	out := make(map[string]any)
	if err := decode02(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func int02(value any) int {
	switch value := value.(type) {
	case float64:
		return int(value)
	case int:
		return value
	case json.Number:
		n, _ := value.Int64()
		return int(n)
	default:
		return 0
	}
}

func eorSent02(ctx context.Context, plugin *sdk.Plugin, selector string, expected, attempts int) bool {
	return Poll(ctx, attempts, 250*time.Millisecond, func() bool {
		raw, err := requireDone02(ctx, plugin, "show bgp | limit peer "+selector+" | extensive")
		if err != nil {
			return false
		}
		data, err := map02(raw)
		if err != nil {
			return false
		}
		peers, _ := data["peers"].([]any)
		ready := 0
		for _, value := range peers {
			row, _ := value.(map[string]any)
			if int02(row["eor-sent"]) >= 1 {
				ready++
			}
		}
		return ready >= expected
	})
}

func quiesce02(ctx context.Context, plugin *sdk.Plugin) error {
	_, err := requireDone02(ctx, plugin, "request quiesce")
	return err
}

func apiRIBReady02(ctx context.Context, plugin *sdk.Plugin) error {
	if !eorSent02(ctx, plugin, "peer1", 1, 40) {
		return fmt.Errorf("peer1 initial-sync EOR never reached the wire")
	}
	return quiesce02(ctx, plugin)
}

func apiRIBInject02(ctx context.Context, plugin *sdk.Plugin) error {
	if err := apiRIBReady02(ctx, plugin); err != nil {
		return err
	}
	data, err := requireDone02(ctx, plugin, "request bgp rib inject 10.0.0.99 ipv4/unicast 192.168.1.0/24 origin igp aspath 64500,64501")
	if err != nil {
		return err
	}
	if !strings.Contains(text02(data), "192.168.1.0/24") {
		return fmt.Errorf("inject response missing prefix: %s", text02(data))
	}
	data, err = requireDone02(ctx, plugin, "show bgp rib | received")
	if err != nil {
		return err
	}
	if !strings.Contains(text02(data), "192.168.1.0/24") {
		return fmt.Errorf("injected route not in rib show: %.200s", text02(data))
	}
	fmt.Fprintln(os.Stderr, "OK: rib inject + show verified")
	return nil
}

func apiRIBOutClear02(ctx context.Context, plugin *sdk.Plugin) error {
	if err := apiRIBReady02(ctx, plugin); err != nil {
		return err
	}
	if _, err := requireDone02(ctx, plugin, "clear bgp rib out *"); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: rib clear out * dispatched")
	return nil
}

func apiRIBOutShow02(ctx context.Context, plugin *sdk.Plugin) error {
	if err := apiRIBReady02(ctx, plugin); err != nil {
		return err
	}
	if _, err := requireDone02(ctx, plugin, "show bgp rib | sent"); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: show bgp rib | sent dispatched")
	return nil
}

func apiRIBWithdraw02(ctx context.Context, plugin *sdk.Plugin) error {
	if err := apiRIBReady02(ctx, plugin); err != nil {
		return err
	}
	if _, err := requireDone02(ctx, plugin, "request bgp rib inject 10.0.0.99 ipv4/unicast 192.168.1.0/24 origin igp"); err != nil {
		return err
	}
	data, err := requireDone02(ctx, plugin, "request bgp rib withdraw 10.0.0.99 ipv4/unicast 192.168.1.0/24")
	if err != nil {
		return err
	}
	if !strings.Contains(text02(data), `"existed":true`) {
		return fmt.Errorf("withdraw should report existed=true: %s", text02(data))
	}
	data, err = requireDone02(ctx, plugin, "show bgp rib | received")
	if err != nil {
		return err
	}
	if strings.Contains(text02(data), "192.168.1.0/24") {
		return fmt.Errorf("withdrawn route still in rib show: %.200s", text02(data))
	}
	fmt.Fprintln(os.Stderr, "OK: rib inject + withdraw + show verified")
	return nil
}

func apiRouteRefresh02(ctx context.Context, plugin *sdk.Plugin) error {
	if err := apiRIBReady02(ctx, plugin); err != nil {
		return err
	}
	if _, err := requireDone02(ctx, plugin, "request peer peer1 refresh ipv4/unicast"); err != nil {
		return err
	}
	// The command answers done whether or not it wrote anything: a peer that is
	// not Established, or that did not negotiate route refresh, is skipped
	// (reactorAPIAdapter.sendRouteRefresh). The sent counter steps only once the
	// message is on the socket, so it is what the scenario waits for, where a
	// fixed one-second pause stood before.
	if !Poll(ctx, 40, 250*time.Millisecond, func() bool {
		sent, err := routeRefreshSent02(ctx, plugin)
		return err == nil && sent >= 1
	}) {
		return fmt.Errorf("ze answered the refresh request but wrote no ROUTE-REFRESH to peer1")
	}
	fmt.Fprintln(os.Stderr, "OK: route-refresh sent")
	return nil
}

// routeRefreshSent02 answers how many ROUTE-REFRESH messages ze has written to
// peer1 (127.0.0.1).
func routeRefreshSent02(ctx context.Context, plugin *sdk.Plugin) (int, error) {
	peers, err := peerFields02(ctx, plugin, "peer1")
	if err != nil {
		return 0, err
	}
	row, _ := peers[addrLoopback].(map[string]any)
	messages, _ := row["messages"].(map[string]any)
	sent, _ := messages["sent"].(map[string]any)
	return int02(sent["route-refresh"]), nil
}

func apiSubscribe02(ctx context.Context, plugin *sdk.Plugin) error {
	if err := apiRIBReady02(ctx, plugin); err != nil {
		return err
	}
	raw, err := requireDone02(ctx, plugin, "request subscribe bgp event update")
	if err != nil {
		return err
	}
	data, err := map02(raw)
	if err != nil {
		return err
	}
	if data["namespace"] != namespaceBGP || data["event"] != eventUpdate {
		return fmt.Errorf("expected bgp/update, got %v/%v", data["namespace"], data["event"])
	}
	fmt.Fprintln(os.Stderr, "OK: subscribed to bgp event update")
	return nil
}

func apiUnsubscribe02(ctx context.Context, plugin *sdk.Plugin) error {
	if err := apiRIBReady02(ctx, plugin); err != nil {
		return err
	}
	if _, err := requireDone02(ctx, plugin, "request subscribe bgp event update"); err != nil {
		return err
	}
	raw, err := requireDone02(ctx, plugin, "request unsubscribe bgp event update")
	if err != nil {
		return err
	}
	data, err := map02(raw)
	if err != nil {
		return err
	}
	if data["namespace"] != namespaceBGP {
		return fmt.Errorf("expected namespace bgp, got %v", data["namespace"])
	}
	fmt.Fprintln(os.Stderr, "OK: subscribe+unsubscribe verified")
	return nil
}

func as112Show02(ctx context.Context, plugin *sdk.Plugin) (map[string]any, error) {
	raw, err := requireDone02(ctx, plugin, "show as112")
	if err != nil {
		return nil, err
	}
	return map02(raw)
}

func as112Disable02(ctx context.Context, plugin *sdk.Plugin) error {
	if err := apiRIBReady02(ctx, plugin); err != nil {
		return err
	}
	data, err := as112Show02(ctx, plugin)
	if err != nil {
		return err
	}
	if enabled, ok := data["enabled"].(bool); !ok || enabled {
		return fmt.Errorf("as112: expected enabled=false, got %v", data)
	}
	fmt.Fprintln(os.Stderr, "OK: as112 enabled=false")
	return nil
}

func listenerBound02(ctx context.Context, address string, attempts int) bool {
	return Poll(ctx, attempts, 0, func() bool {
		dialer := net.Dialer{Timeout: time.Second}
		conn, err := dialer.DialContext(ctx, "tcp", address)
		if err != nil {
			return false
		}
		_ = conn.Close()
		return true
	})
}

func as112Enabled02(ctx context.Context, plugin *sdk.Plugin, address string, attempts int, suffix string) error {
	if err := apiRIBReady02(ctx, plugin); err != nil {
		return err
	}
	data, err := as112Show02(ctx, plugin)
	if err != nil {
		return err
	}
	if data["enabled"] != true {
		return fmt.Errorf("as112: expected enabled=true, got %v", data["enabled"])
	}
	if int02(data["zones"]) != 22 {
		return fmt.Errorf("as112: expected zones=22, got %v", data["zones"])
	}
	if address != "" && !listenerBound02(ctx, address, attempts) {
		return fmt.Errorf("as112 listener not bound on %s", address)
	}
	line := "OK: as112 enabled=true zones=22"
	if suffix != "" {
		line += " " + suffix
	}
	fmt.Fprintln(os.Stderr, line)
	return nil
}

func as112DotPKI02(ctx context.Context, plugin *sdk.Plugin) error {
	if err := apiRIBReady02(ctx, plugin); err != nil {
		return err
	}
	if !listenerBound02(ctx, "127.0.0.1:18854", 40) {
		return fmt.Errorf("dot: listener not bound on 127.0.0.1:18854 (pki certificate reference did not resolve)")
	}
	fmt.Fprintln(os.Stderr, "OK: as112 dot bound with pki certificate")
	return nil
}

func checkAS112Health02(result sdk.DispatchResult, dispatchErr error, target string) (bool, error) {
	// The external plugin receives the health document even when the DNS
	// probe fails. Only the completed terminator can establish that outcome.
	metadata := result.RecordAnswer
	if err := metadata.Validate(result.Status); err != nil {
		return false, err
	}
	if dispatchErr != nil && dispatchErr.Error() != metadata.Message {
		return false, fmt.Errorf("dispatch failed without a matching command terminator: %.240w", dispatchErr)
	}
	if metadata.Count != 1 {
		return false, fmt.Errorf("got %d health documents, want one", metadata.Count)
	}
	if metadata.Faults != 0 {
		return false, fmt.Errorf("health response has %d record faults", metadata.Faults)
	}
	if metadata.Warning {
		return false, errors.New("health response has a warning terminator")
	}
	if len(result.Warnings) != 0 {
		return false, fmt.Errorf("health response has %d warnings", len(result.Warnings))
	}
	var data struct {
		Healthy *bool  `json:"healthy"`
		Target  string `json:"target"`
	}
	if err := json.Unmarshal(result.Data, &data); err != nil {
		return false, fmt.Errorf("decoding the health document: %w", err)
	}
	if data.Healthy == nil {
		return false, errors.New("health document has no boolean health result")
	}
	if data.Target != target {
		return false, fmt.Errorf("health document names %.120q, want %q", data.Target, target)
	}
	if *data.Healthy {
		if result.Status != rpc.VerdictDone {
			return false, fmt.Errorf("healthy probe returned status %.80q, terminator %.240q", result.Status, metadata.Message)
		}
		if dispatchErr != nil {
			return false, fmt.Errorf("healthy probe returned a dispatch error: %.240w", dispatchErr)
		}
		return true, nil
	}
	reason := "as112 healthcheck: " + target + " did not answer 10.in-addr.arpa. SOA"
	if result.Status != rpc.VerdictAborted {
		return false, fmt.Errorf("failed probe returned status %.80q, want aborted", result.Status)
	}
	if metadata.Message != reason {
		return false, fmt.Errorf("failed probe reported %.240q, want %q", metadata.Message, reason)
	}
	if dispatchErr == nil {
		return false, errors.New("failed probe returned no dispatch error")
	}
	return false, nil
}

func as112Health02(ctx context.Context, plugin *sdk.Plugin) error {
	const command = "request as112 healthcheck"
	for _, probe := range []struct{ command, target string }{
		{command, addrLoopback + ":53"},
		{command + " target " + addrLoopbackSecond, addrLoopbackSecond + ":53"},
	} {
		result, dispatchErr := plugin.DispatchCommandResult(ctx, probe.command)
		healthy, err := checkAS112Health02(result, dispatchErr, probe.target)
		if err != nil {
			return fmt.Errorf("%s: %w", probe.command, err)
		}
		var line textbuf.Buffer
		line.Str("OK: ").Str(probe.command).Str(" dispatched, target=").Str(probe.target).Str(" healthy=").Bool(healthy).Byte('\n')
		_, _ = os.Stderr.Write(line.Bytes())
	}
	if !eorSent02(ctx, plugin, "peer1", 1, 40) {
		return fmt.Errorf("peer1 initial-sync EOR never reached the wire")
	}
	return nil
}

// adjRIBRouteObserver02 waits until one route has reached the adj-RIB-in, which
// is what an accept-side .ci means by "the route survived the filter chain".
//
// The timeout is an ERROR. Until 2026-09-02 this discarded Poll's answer and
// returned nil, so a chain that rejected everything and a store that held
// nothing both read as success: the file's only remaining assertion was the
// plugin's own decision log, which is written before the verdict is returned.
// A fixture that meets a failed assertion MUST return an error
// (ai/rules/testing.md).
//
// The caller's config MUST declare the adj-rib-in endpoint on the bus so the
// Adj-RIB-In receives accepted routes; without it the poll would time out on a
// route the chain accepted.
func adjRIBRouteObserver02(ctx context.Context, plugin *sdk.Plugin) error {
	if !eorSent02(ctx, plugin, "peer1", 1, 40) {
		return errors.New("peer1 initial-sync EOR never reached the wire")
	}
	if Poll(ctx, 20, 250*time.Millisecond, func() bool {
		raw, err := requireDone02(ctx, plugin, "show bgp rib | adj-rib-in | status")
		if err != nil {
			return false
		}
		data, err := map02(raw)
		return err == nil && int02(data["total-routes"]) >= 1
	}) {
		return nil
	}
	return errors.New("no route reached the adj-RIB-in: the filter chain rejected it, or no peer attaches adj-rib-in")
}

func peerFields02(ctx context.Context, plugin *sdk.Plugin, selector string) (map[string]any, error) {
	raw, err := requireDone02(ctx, plugin, "show bgp | limit peer "+selector+" | extensive")
	if err != nil {
		return nil, err
	}
	data, err := map02(raw)
	if err != nil {
		return nil, err
	}
	list, _ := data["peers"].([]any)
	peers := make(map[string]any, len(list))
	for _, value := range list {
		row, ok := value.(map[string]any)
		if !ok {
			continue
		}
		if addr, ok := row[fieldAddress].(string); ok && addr != "" {
			peers[addr] = row
		}
	}
	return peers, nil
}

// updateReceivedObserver02 waits until peer1 has been read one UPDATE, then
// quiesces so the ingress work that UPDATE started is finished before the
// daemon stops.
//
// The timeout is an ERROR, for the reason adjRIBRouteObserver02 gives above: a
// barrier that never fires and a barrier that fires read the same to the .ci,
// and the file's remaining assertions would then be judged against a daemon
// that read nothing.
func updateReceivedObserver02(ctx context.Context, plugin *sdk.Plugin) error {
	if !eorSent02(ctx, plugin, "peer1", 1, 40) {
		return errors.New("peer1 initial-sync EOR never reached the wire")
	}
	if !Poll(ctx, 100, 200*time.Millisecond, func() bool {
		peers, err := peerFields02(ctx, plugin, "peer1")
		if err != nil {
			return false
		}
		row, _ := peers[addrLoopback].(map[string]any)
		return int02(row["updates-received"]) >= 1
	}) {
		return errors.New("peer1 never reported an UPDATE received")
	}
	return quiesce02(ctx, plugin)
}

// pathASNExportDriver02 drives path-asn-filter-export-reject.ci. It takes the
// path of the readiness marker the .ci waits on before it starts the source peer.
// Relative paths resolve in the runner's fresh per-test working directory.
//
// Two barriers, and each closes a hole that would make the file assert nothing.
//
// The marker is the first. The route-server rail DROPS a forward whose
// destination is not established yet, and says so ("forward matched no target
// ... not-yet-up"), so a source peer that reaches the wire before peer2 does
// leaves the export chain unconsulted and the forbidden bytes unable to arrive.
// The marker is written after peer2's own initial-sync end-of-rib, which is the
// shape redistribute-export-modify.ci already uses.
//
// The receiver's completion marker is the second barrier. Its action=rewrite
// runs only after it checks the subject withdrawal and the permitted fence
// announcement. EOR plus the withdrawal can already make updates-sent two, so
// that total cannot establish whether the permitted route reached the receiver.
func pathASNExportDriver02() Driver {
	return func(ctx context.Context, args []string) error {
		if len(args) != 1 {
			return errors.New("path-asn-filter-export-reject requires a readiness marker path")
		}
		marker := args[0]
		_ = os.Remove(marker) //nolint:errcheck // a stale marker from an earlier run is the only thing this can remove

		return Observe(ctx, "test-path-asn-export", &sdk.Registration{}, func(ctx context.Context, plugin *sdk.Plugin) error {
			if !p12WaitPeerCounter(ctx, plugin, "127.0.0.2", "eor-sent", 1) {
				return errors.New("peer2 never finished its initial sync, so the source peer would have raced it")
			}
			if err := os.WriteFile(marker, []byte("ready"), 0o600); err != nil {
				return fmt.Errorf("write readiness marker %s: %w", marker, err)
			}
			defer os.Remove(marker) //nolint:errcheck // scratch cleanup, so a removal failure changes no assertion
			if !eorSent02(ctx, plugin, "peer1", 1, 40) {
				return errors.New("peer1 initial-sync EOR never reached the wire")
			}

			if err := waitForMarker02(ctx, "path-asn-export.received"); err != nil {
				return fmt.Errorf("peer2 never confirmed receipt of the permitted fence: %w", err)
			}
			return nil
		})
	}
}

func deliveryGraphDriver02(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("delivery-graph-test takes no arguments")
	}
	reg := &sdk.Registration{
		Receives: bgpReceiveDecls([]string{eventState}, nil),
		Sends: []sdk.MessageSendDecl{
			{Message: bgpevents.Namespace + ":" + bgpevents.SendUpdate},
			{Message: "cli:show bgp"},
			{Message: "cli:show event delivery"},
		},
	}
	return Observe(ctx, "delivery-graph-test", reg, deliveryGraph02)
}

func deliveryGraph02(ctx context.Context, plugin *sdk.Plugin) error {
	if !eorSent02(ctx, plugin, addrLoopback, 1, 40) {
		return fmt.Errorf("delivery: peer1 never reached its initial-sync end-of-rib")
	}
	raw, err := requireDone02(ctx, plugin, "show event delivery")
	if err != nil {
		return err
	}
	type processEdge struct {
		Process string   `json:"process"`
		Path    string   `json:"path"`
		Receive []string `json:"receive"`
		Send    []string `json:"send"`
		Origin  string   `json:"origin"`
	}
	type peerSpec struct {
		path      string
		wantEdge  *processEdge
		wantCount int
	}
	var data struct {
		Peers []struct {
			Peer      string        `json:"peer"`
			Path      string        `json:"path"`
			Processes []processEdge `json:"processes"`
		} `json:"peers"`
	}
	if err := decode02(raw, &data); err != nil {
		return err
	}
	expected := map[string]peerSpec{
		addrLoopback: {
			path: "/bgp/peer/peer1",
			wantEdge: &processEdge{
				Process: "delivery-graph-test",
				Path:    "/bus/endpoint/delivery-graph-test",
				Receive: []string{eventState},
				Origin:  "written",
			},
			wantCount: 1,
		},
		"192.0.2.9": {
			path: "/bgp/peer/peer2",
			wantEdge: &processEdge{
				Process: "delivery-graph-test",
				Path:    "/bus/endpoint/delivery-graph-test",
				Send:    []string{eventUpdate},
				Origin:  "written",
			},
			wantCount: 1,
		},
		"192.0.2.10": {
			path:      "/bgp/peer/peer3",
			wantCount: 0,
		},
	}
	if len(data.Peers) != len(expected) {
		return fmt.Errorf("delivery: expected %d peers, got %d", len(expected), len(data.Peers))
	}
	for _, peer := range data.Peers {
		want, found := expected[peer.Peer]
		if !found {
			return fmt.Errorf("delivery: unexpected or duplicate peer %s", peer.Peer)
		}
		delete(expected, peer.Peer)
		if peer.Path != want.path {
			return fmt.Errorf("delivery: peer %s path is %q, want %q", peer.Peer, peer.Path, want.path)
		}
		var gotTestEdges []processEdge
		sawRole := false
		for _, edge := range peer.Processes {
			if edge.Process == "bgp-role" {
				if slices.Contains(edge.Receive, eventState) {
					sawRole = true
				}
			}
			if edge.Process == "delivery-graph-test" {
				gotTestEdges = append(gotTestEdges, edge)
			}
		}
		if !sawRole {
			return fmt.Errorf("delivery: peer %s missing bgp-role state edge in %v", peer.Peer, peer.Processes)
		}
		if len(gotTestEdges) != want.wantCount {
			return fmt.Errorf("delivery: peer %s delivery-graph-test edges=%v, want count %d", peer.Peer, gotTestEdges, want.wantCount)
		}
		if want.wantEdge == nil {
			continue
		}
		edge := gotTestEdges[0]
		if edge.Path != want.wantEdge.Path {
			return fmt.Errorf("delivery: peer %s endpoint path is %q, want %q", peer.Peer, edge.Path, want.wantEdge.Path)
		}
		if !slices.Equal(edge.Receive, want.wantEdge.Receive) {
			return fmt.Errorf("delivery: peer %s receive is %v, want %v", peer.Peer, edge.Receive, want.wantEdge.Receive)
		}
		if !slices.Equal(edge.Send, want.wantEdge.Send) {
			return fmt.Errorf("delivery: peer %s send is %v, want %v", peer.Peer, edge.Send, want.wantEdge.Send)
		}
		if edge.Origin != want.wantEdge.Origin {
			return fmt.Errorf("delivery: peer %s origin is %q, want %q", peer.Peer, edge.Origin, want.wantEdge.Origin)
		}
	}
	fmt.Fprintln(os.Stderr, "OK: delivery graph published for 3 peers")
	return nil
}

func authzRPCIdentity02(ctx context.Context, plugin *sdk.Plugin) error {
	if !eorSent02(ctx, plugin, "*", 1, 40) {
		return errors.New("ze never sent its initial-sync End-of-Rib")
	}
	if _, err := requireDone02(ctx, plugin, "show version"); err != nil {
		return fmt.Errorf("internal RPC dispatch refused on RBAC box: %w", err)
	}
	fmt.Fprintln(os.Stderr, "OK: internal RPC dispatch authorized on RBAC box")
	return nil
}

func bestpathReason02(ctx context.Context, plugin *sdk.Plugin) error {
	if !eorSent02(ctx, plugin, "peer1", 1, 40) {
		return fmt.Errorf("ze never sent its End-of-RIB to peer1")
	}
	if err := bestNextHopCover.install(ctx, plugin); err != nil {
		return err
	}
	if _, err := requireDone02(ctx, plugin, "request bgp rib inject 10.0.0.99 ipv4/unicast 10.1.0.0/24 origin igp aspath 65002 localpref 100"); err != nil {
		return fmt.Errorf("rib inject failed: %w", err)
	}
	var chosen map[string]any
	if !Poll(ctx, 20, 250*time.Millisecond, func() bool {
		raw, err := requireDone02(ctx, plugin, "show bgp rib | best | reason")
		if err != nil {
			return false
		}
		data, err := map02(raw)
		if err != nil {
			return false
		}
		entries, _ := data["best-path-reason"].([]any)
		for _, value := range entries {
			entry, _ := value.(map[string]any)
			candidates, _ := entry["candidates"].([]any)
			if entry["prefix"] == prefixTenOne && len(candidates) >= 2 {
				chosen = entry
				return true
			}
		}
		return false
	}) {
		return fmt.Errorf("no reason entry with two candidates for 10.1.0.0/24")
	}
	steps, _ := chosen["steps"].([]any)
	if len(steps) == 0 {
		return fmt.Errorf("no decision steps, candidates: %v", chosen["candidates"])
	}
	step, _ := steps[0].(map[string]any)
	stepName, _ := step["step"].(string)
	reason, _ := step["reason"].(string)
	if !strings.Contains(stepName, "local-preference") {
		return fmt.Errorf("expected local-preference step, got %v", step)
	}
	if !strings.Contains(reason, "200") || !strings.Contains(reason, "100") {
		return fmt.Errorf("reason should mention LP 200 and 100, got %s", reason)
	}
	fmt.Fprintf(os.Stderr, "OK: best-path reason: %s %s\n", stepName, reason)
	if !eorSent02(ctx, plugin, "peer1", 1, 40) {
		return fmt.Errorf("ze never sent its End-of-RIB to peer1")
	}
	return nil
}

// bfdAuthSimplePassword02 checks that a profile carrying
// `auth { type simple-password }` builds a live session and signs the packets
// it sends. RFC 5880 Section 6.7.2 requires the password and Key ID in the
// Authentication Section of EACH outgoing Control packet, so a transmitting
// session is what proves the signer is installed: a password the signer
// refused would leave no session for `show bfd` to answer with.
func bfdAuthSimplePassword02(ctx context.Context, plugin *sdk.Plugin) error {
	if !eorSent02(ctx, plugin, "*", 1, 40) {
		return errors.New("ze never sent its initial-sync End-of-Rib")
	}
	raw, err := requireDone02(ctx, plugin, "show bfd profile | limit name clear-text")
	if err != nil {
		return err
	}
	profile, err := map02(raw)
	if err != nil {
		return fmt.Errorf("profile name: %v (decode: %w)", profile, err)
	}
	if profile["name"] != "clear-text" {
		return fmt.Errorf("profile name: %v (decode: <nil>)", profile)
	}
	raw, err = requireDone02(ctx, plugin, "show bfd | limit address 203.0.113.9")
	if err != nil {
		return err
	}
	envelope, err := map02(raw)
	if err != nil {
		return err
	}
	sessions, ok := envelope["sessions"].([]any)
	if !ok {
		return fmt.Errorf("unexpected sessions envelope: %v", envelope)
	}
	if len(sessions) != 1 {
		return fmt.Errorf("unexpected sessions count: %v", envelope)
	}
	session, ok := sessions[0].(map[string]any)
	if !ok {
		return fmt.Errorf("unexpected session entry: %v", sessions[0])
	}
	if session["peer"] != addrTestNet3Nine {
		return fmt.Errorf("unexpected session peer: %v", session)
	}
	if session["profile"] != "clear-text" {
		return fmt.Errorf("unexpected session profile: %v", session)
	}
	if int02(session["tx-packets"]) == 0 {
		return fmt.Errorf("no simple-password signed tx packets recorded: %v", session)
	}
	return nil
}

func bfdAuthSHA102(ctx context.Context, plugin *sdk.Plugin) error {
	if !eorSent02(ctx, plugin, "*", 1, 40) {
		return errors.New("ze never sent its initial-sync End-of-Rib")
	}
	raw, err := requireDone02(ctx, plugin, "show bfd profile | limit name fast-auth")
	if err != nil {
		return err
	}
	profile, err := map02(raw)
	if err != nil {
		return fmt.Errorf("profile name: %v (decode: %w)", profile, err)
	}
	if profile["name"] != "fast-auth" {
		return fmt.Errorf("profile name: %v (decode: <nil>)", profile)
	}
	raw, err = requireDone02(ctx, plugin, "show bfd | limit address 203.0.113.9")
	if err != nil {
		return err
	}
	envelope, err := map02(raw)
	if err != nil {
		return err
	}
	sessions, ok := envelope["sessions"].([]any)
	if !ok {
		return fmt.Errorf("unexpected sessions envelope: %v", envelope)
	}
	if len(sessions) != 1 {
		return fmt.Errorf("unexpected sessions count: %v", envelope)
	}
	session, ok := sessions[0].(map[string]any)
	if !ok {
		return fmt.Errorf("unexpected session entry: %v", sessions[0])
	}
	if session["peer"] != addrTestNet3Nine {
		return fmt.Errorf("unexpected session peer: %v", session)
	}
	if session["profile"] != "fast-auth" {
		return fmt.Errorf("unexpected session profile: %v", session)
	}
	if int02(session["tx-packets"]) == 0 {
		return fmt.Errorf("no signed tx packets recorded: %v", session)
	}
	return nil
}

// pathASNShow02 drives path-asn-show.ci: the three `show bgp reject-asn`
// answers, read back over the same command dispatch an operator's CLI uses.
//
// The unit tests prove the answers are built correctly. This proves an operator
// can REACH them: the command reaches the plugin process, the plugin holds the
// list the config declared, and the answer arrives as structured data. Each
// assertion names a value the unit tests fix, so a stub answering an empty
// document fails here.
func pathASNShow02(ctx context.Context, plugin *sdk.Plugin) error {
	raw, err := requireDone02(ctx, plugin, "show bgp reject-asn")
	if err != nil {
		return err
	}
	data, err := map02(raw)
	if err != nil {
		return err
	}
	lists, _ := data["lists"].([]any)
	if len(lists) != 1 {
		return fmt.Errorf("show bgp reject-asn: want one list, got %v", data["lists"])
	}
	list, _ := lists[0].(map[string]any)
	if list["name"] != "NO-TRANSIT" {
		return fmt.Errorf("show bgp reject-asn: wrong list: %v", list)
	}
	// peer1 names the list on import, so the attachment count says so.
	if int02(list["import-peers"]) != 1 {
		return fmt.Errorf("show bgp reject-asn: import-peers=%v, want 1", list["import-peers"])
	}
	if err := pathASNEntry02(list); err != nil {
		return err
	}

	raw, err = requireDone02(ctx, plugin, "show bgp reject-asn | limit name NO-TRANSIT")
	if err != nil {
		return err
	}
	named, err := map02(raw)
	if err != nil {
		return err
	}
	if named["name"] != "NO-TRANSIT" {
		return fmt.Errorf("show bgp reject-asn | limit name: %v", named)
	}

	// An unknown name is an error, not an empty list. Without this the file
	// would pass against a handler that answers an empty document for anything.
	if status, _, _ := command02(ctx, plugin, "show bgp reject-asn | limit name NO-SUCH-LIST"); status != statusError {
		return fmt.Errorf("show bgp reject-asn | limit name NO-SUCH-LIST: status=%s, want error", status)
	}

	return pathASNTransitFree02(ctx, plugin)
}

// pathASNEntry02 checks the one entry the .ci config declares: AS3356 refused at
// transit and origin, annotated with the network the curated table names.
func pathASNEntry02(list map[string]any) error {
	entries, _ := list["entries"].([]any)
	if len(entries) != 1 {
		return fmt.Errorf("show bgp reject-asn: want one entry, got %v", list["entries"])
	}
	entry, _ := entries[0].(map[string]any)
	if int02(entry["asn"]) != 3356 {
		return fmt.Errorf("show bgp reject-asn: wrong ASN: %v", entry)
	}
	if entry["network"] != "Lumen Technologies" {
		return fmt.Errorf("show bgp reject-asn: annotation %v, want the curated network name", entry["network"])
	}
	positions, _ := entry["positions"].([]any)
	if len(positions) != 2 || positions[0] != "transit" || positions[1] != "origin" {
		return fmt.Errorf("show bgp reject-asn: positions %v, want via expanded to transit and origin", positions)
	}
	return nil
}

// pathASNTransitFree02 checks the authoring aid answers a pasteable block and
// the same set as records.
func pathASNTransitFree02(ctx context.Context, plugin *sdk.Plugin) error {
	raw, err := requireDone02(ctx, plugin, "show bgp reject-asn known transit-free")
	if err != nil {
		return err
	}
	known, err := map02(raw)
	if err != nil {
		return err
	}
	if text, _ := known["curated"].(string); text == "" {
		return fmt.Errorf("show bgp reject-asn known transit-free: no curated date: %v", known)
	}
	networks, _ := known["networks"].([]any)
	if len(networks) == 0 {
		return errors.New("show bgp reject-asn known transit-free: no networks")
	}

	block, _ := known["block"].([]any)
	for _, value := range block {
		line, _ := value.(string)
		if !strings.HasPrefix(line, "indirect [") {
			continue
		}
		if !strings.Contains(line, " 3356 ") {
			return fmt.Errorf("the pasteable line holds no AS3356: %q", line)
		}
		fmt.Fprintf(os.Stderr, "OK: reject-asn show answered %d networks and one pasteable line\n", len(networks))
		// The .ci asserts the peer reads this session's End-of-RIB, and this
		// plugin returning is what ends the daemon. Without the fence the two
		// races: the CLI answer above needs no session, so the plugin can finish
		// while the marker is still owed, and the peer then reads the Cease
		// NOTIFICATION of the shutdown where it expected the marker. Observed
		// 2026-09-19: the daemon logged this line at .577 and sent Cease at
		// .579. pendingSync counts the owed marker (peer.go), so `request
		// quiesce` is what waits for it.
		return apiRIBReady02(ctx, plugin)
	}
	return fmt.Errorf("no `indirect [ ... ];` line in the block: %v", block)
}
