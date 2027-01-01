package fixture

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/test/externalyang"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const fixture10PollDelay = 100 * time.Millisecond

type fixture10Driver struct {
	pluginName     string
	registration   sdk.Registration
	nodes          map[string]externalyang.FixtureNode
	setup          func(*sdk.Plugin)
	scenario       ObserverScenario
	replayScenario func(context.Context, *sdk.Plugin, uint64) error
}

func init() {
	observers := map[string]fixture10Driver{
		"plugin/modify-community-add":        {pluginName: "test-modify-comm", scenario: fixture10WaitAdjRIBIn},
		"plugin/modify-oversize-suppress":    {pluginName: "test-oversize", scenario: fixture10OversizeSuppress},
		"plugin/monitor-basic":               {pluginName: "monitor-basic-test", scenario: fixture10MonitorBasic},
		"plugin/monitor-events":              {pluginName: "monitor-events-test", scenario: fixture10MonitorEvents},
		"plugin/monitor-peer":                {pluginName: "monitor-peer-test", scenario: fixture10MonitorPeer},
		"plugin/monitor-system-netlink":      {pluginName: "monitor-system-netlink-test", scenario: fixture10MonitorSystemNetlink},
		"plugin/monitor-traceroute":          {pluginName: "monitor-traceroute-test", scenario: fixture10MonitorTraceroute},
		"plugin/mpls-forwarding-show":        {pluginName: "mpls-forwarding-show-test", scenario: fixture10MPLSForwardingShow},
		"plugin/mpls-push":                   {pluginName: "route-driver", scenario: fixture10MPLSPush},
		"plugin/mpls-withdraw":               {pluginName: "route-driver", scenario: fixture10MPLSWithdraw},
		"plugin/mrt-dump-all":                {pluginName: "mrt-observer", scenario: fixture10MRTAll},
		"plugin/mrt-dump-updates":            {pluginName: "mrt-observer", scenario: fixture10MRTUpdates},
		"plugin/multipath-basic":             {pluginName: "multipath-test", scenario: fixture10Multipath},
		"plugin/mup-ipv4-announce":           {pluginName: "announce-routes", scenario: fixture10MUPIPv4},
		"plugin/open-in-established":         {pluginName: "watch-down", scenario: fixture10OpenInEstablished},
		"plugin/mup-ipv6-announce":           {pluginName: "announce-routes", scenario: fixture10MUPIPv6},
		"plugin/nexthop-self-ipv6-forward":   {pluginName: "rr-ipv6-test", scenario: fixture10NextHopSelfIPv6},
		"plugin/nexthop-self":                {pluginName: "nh-test", scenario: fixture10NextHopSelf},
		"plugin/nexthop-unchanged":           {pluginName: "nh-test", scenario: fixture10NextHopUnchanged},
		"plugin/originated-nexthop-peer-own": {pluginName: "originated-nh", scenario: fixture10OriginatedNextHop},
		"plugin/peer-selector-asn":           {pluginName: "peer-selector-asn", scenario: fixture10PeerSelectorASN},
		"plugin/peer-selector-name-and-ip":   {pluginName: "peer-selector", scenario: fixture10PeerSelectorNameIP},
		"plugin/ping-show":                   {pluginName: "ping-show-test", scenario: fixture10PingShow},
		"plugin/pki-ca-root-export":          {pluginName: "pki-ca-root-export-test", scenario: fixture10PKICARootExport},
		"plugin/pki-certificate-export-show": {pluginName: "pki-export-show-test", scenario: fixture10PKIExport},
		// Both report their initial contribution using the original peer-UP
		// receipt. Their reports do not delay the independent End-of-RIB.
		"plugin/plugin-announce": {
			pluginName:     pluginNameAddRemove,
			registration:   sdk.Registration{SignalsSessionReady: true},
			replayScenario: fixture10PluginAnnounce,
		},
		"plugin/plugin-attributes": {
			pluginName:     pluginNameAddRemove,
			registration:   sdk.Registration{SignalsSessionReady: true},
			replayScenario: fixture10PluginAttributes,
		},
		"plugin/plugin-command-completion": {
			pluginName: "completion-test",
			registration: sdk.Registration{Commands: []sdk.CommandDecl{
				{Name: cmdShowTestCompletionVisible},
				{Name: cmdShowTestCompletionHidden},
			}},
			nodes: map[string]externalyang.FixtureNode{
				cmdShowTestCompletionVisible: {Summary: "Visible command"},
				cmdShowTestCompletionHidden:  {Summary: "Hidden command", Hidden: true},
			},
			setup: fixture10CompletionSetup, scenario: fixture10CommandCompletion,
		},
		// One command declares both texts and one declares the summary alone,
		// so the answer proves each half reaches its own surface AND that an
		// absent long text is not read as an absent summary.
		"plugin/plugin-command-two-texts": {
			pluginName: "two-texts-test",
			registration: sdk.Registration{Commands: []sdk.CommandDecl{
				{Name: cmdShowTestTwoTextsBoth},
				{Name: cmdShowTestTwoTextsSummary},
			}},
			nodes: map[string]externalyang.FixtureNode{
				cmdShowTestTwoTextsBoth:    {Summary: twoTextsSummary, Explanation: twoTextsLong},
				cmdShowTestTwoTextsSummary: {Summary: twoTextsSummaryOnly},
			},
			setup: fixture10TwoTextsSetup, scenario: fixture10CommandTwoTexts,
		},
	}
	// Each closure keeps its own copy of the driver, so the value is copied
	// deliberately rather than indexed.
	for name, observer := range observers { //nolint:gocritic // the registered closure outlives the iteration
		// Each command an observer declares is the path of a ze:command node
		// of the module it brings; an observer that declares none brings none.
		observer.registration.Schemas = append(observer.registration.Schemas,
			fixtureCommandSchemasWithNodes(observer.pluginName, observer.registration.Commands, observer.nodes)...)
		Register(name, func(ctx context.Context, _ []string) error {
			if observer.setup == nil && observer.replayScenario == nil {
				return Observe(ctx, observer.pluginName, &observer.registration, observer.scenario)
			}
			return fixture10Observe(ctx, &observer)
		}, StopsDaemon)
	}
	Register("plugin/plugin-check", fixture10PluginCheck, StopsDaemon)
	Register("plugin/api-eor-during-initial-sync", fixture10EORDuringInitialSync, StopsDaemon)
}

func fixture10Observe(ctx context.Context, driver *fixture10Driver) error {
	if driver.replayScenario != nil {
		return fixtureObserveInitialReplay(ctx, driver.pluginName, &driver.registration, driver.replayScenario)
	}
	if declared, err := answerQuery(mergeObserverSends(&driver.registration)); declared {
		return err
	}
	plugin, err := newObserver(driver.pluginName)
	if err != nil {
		return fmt.Errorf("connect observer %s: %w", driver.pluginName, err)
	}
	defer plugin.Close() //nolint:errcheck // fixture teardown, so a close failure changes no assertion
	if driver.setup != nil {
		driver.setup(plugin)
	}
	result := make(chan error, 1)
	plugin.OnAllPluginsReady(func() error {
		go func() {
			scenarioErr := invokeScenario(ctx, plugin, driver.scenario)
			result <- scenarioErr
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_, _, _ = plugin.DispatchCommand(shutdownCtx, "request shutdown")
		}()
		return nil
	})
	runErr := runObserver(ctx, plugin, &driver.registration)
	select {
	case scenarioErr := <-result:
		return errors.Join(scenarioErr, runErr)
	default:
		return runErr
	}
}

type fixture10Reply struct {
	status string
	raw    json.RawMessage
	err    error
}

func fixture10Call(ctx context.Context, plugin *sdk.Plugin, command string) fixture10Reply {
	var raw json.RawMessage
	status, err := Dispatch(ctx, plugin, command, &raw)
	return fixture10Reply{status: status, raw: raw, err: err}
}

func (reply fixture10Reply) requireDone(label string) error {
	if reply.err != nil || reply.status != statusDone {
		return fmt.Errorf("%s: status=%q data=%s error=%w", label, reply.status, reply.raw, reply.err)
	}
	return nil
}

func fixture10Decode(raw json.RawMessage, value any) error {
	if len(raw) == 0 {
		return fmt.Errorf("empty command data")
	}
	if raw[0] == '"' {
		var text string
		if err := json.Unmarshal(raw, &text); err != nil {
			return err
		}
		raw = json.RawMessage(text)
	}
	if err := json.Unmarshal(raw, value); err != nil {
		return err
	}
	return nil
}

func fixture10Object(reply fixture10Reply, label string) (map[string]any, error) {
	if err := reply.requireDone(label); err != nil {
		return nil, err
	}
	var data map[string]any
	if err := fixture10Decode(reply.raw, &data); err != nil {
		return nil, fmt.Errorf("%s: decode data: %w", label, err)
	}
	return data, nil
}

func fixture10Number(value any) int {
	switch number := value.(type) {
	case float64:
		return int(number)
	case int:
		return number
	case json.Number:
		value, _ := number.Int64()
		return int(value)
	default:
		return 0
	}
}

func fixture10Quiesce(ctx context.Context, plugin *sdk.Plugin) error {
	reply := fixture10Call(ctx, plugin, "request quiesce")
	return reply.requireDone("request quiesce")
}

func fixture10Update(ctx context.Context, plugin *sdk.Plugin, selector, command string) error {
	_, _, err := plugin.UpdateRoute(ctx, selector, command)
	if err != nil {
		return fmt.Errorf("update route for %s: %w", selector, err)
	}
	return nil
}

func fixture10PeerRows(ctx context.Context, plugin *sdk.Plugin, selector string) (map[string]any, bool) {
	// `show bgp peer` answers the peer rows themselves, a list, which the
	// piped form carries in its data/pipe envelope, and every row carries the
	// detail fields.
	reply := fixture10Call(ctx, plugin, bgpPeerRowsCommand(selector))
	if err := reply.requireDone("peer detail"); err != nil {
		return nil, false
	}
	list, err := bgpPeerRowsAnswer(reply.raw)
	if err != nil {
		return nil, false
	}
	rows := make(map[string]any, len(list))
	for _, row := range list {
		if addr, ok := row[fieldAddress].(string); ok && addr != "" {
			rows[addr] = row
		} else if name, ok := row[fieldName].(string); ok && name != "" {
			rows[name] = row
		}
	}
	return rows, true
}

func fixture10PeerCounter(ctx context.Context, plugin *sdk.Plugin, selector, field string) (int, bool) { //nolint:unparam // the peer-wait guard (plugin_fixture_peer_wait_test.go) reads the selector at argument 2 to learn which peer each poll reads
	rows, ok := fixture10PeerRows(ctx, plugin, selector)
	if !ok {
		return 0, false
	}
	for _, raw := range rows {
		row, ok := raw.(map[string]any)
		if ok {
			return fixture10Number(row[field]), true
		}
	}
	return 0, false
}

func fixture10WaitEOR(ctx context.Context, plugin *sdk.Plugin, selector string, attempts int) error {
	if Poll(ctx, attempts, fixture10PollDelay, func() bool {
		rows, ok := fixture10PeerRows(ctx, plugin, selector)
		if !ok {
			return false
		}
		for _, raw := range rows {
			if row, ok := raw.(map[string]any); ok && fixture10Number(row["eor-sent"]) >= 1 {
				return true
			}
		}
		return false
	}) {
		return nil
	}
	return fmt.Errorf("ze never sent its End-of-RIB to %s", selector)
}

func fixture10WaitAdjRIBIn(ctx context.Context, plugin *sdk.Plugin) error {
	if !Poll(ctx, 60, fixture10PollDelay, func() bool {
		data, err := fixture10Object(fixture10Call(ctx, plugin, "show rib | limit protocol bgp | adj-rib-in | status"), "adj-rib-in status")
		return err == nil && fixture10Number(data["total-routes"]) >= 1
	}) {
		return fmt.Errorf("adj-rib-in never reported the received route")
	}
	return nil
}

func fixture10OversizeSuppress(ctx context.Context, plugin *sdk.Plugin) error {
	if err := p12WaitPeersEOR(ctx, plugin, "source-peer", "dest-peer"); err != nil {
		return err
	}
	if !Poll(ctx, 100, fixture10PollDelay, func() bool {
		rows, ok := fixture10PeerRows(ctx, plugin, "*")
		if !ok || len(rows) != 2 {
			return false
		}
		source, sourceOK := rows["127.0.0.1"].(map[string]any)
		dest, destOK := rows["127.0.0.2"].(map[string]any)
		return sourceOK && destOK && fixture10Number(source["updates-received"])-fixture10Number(source["eor-received"]) >= 1 && fixture10Number(dest["eor-sent"]) >= 1
	}) {
		return fmt.Errorf("route or two-peer End-of-RIB state never became observable")
	}
	if err := fixture10Quiesce(ctx, plugin); err != nil {
		return err
	}
	rows, ok := fixture10PeerRows(ctx, plugin, "*")
	if !ok || len(rows) != 2 {
		return fmt.Errorf("expected two peer rows after quiesce")
	}
	dest, ok := rows["127.0.0.2"].(map[string]any)
	if !ok {
		return fmt.Errorf("destination peer 127.0.0.2 missing")
	}
	if beyond := fixture10Number(dest["updates-sent"]) - fixture10Number(dest["eor-sent"]); beyond != 0 {
		return fmt.Errorf("destination received %d UPDATEs beyond its End-of-RIB", beyond)
	}
	fmt.Fprintln(os.Stderr, "OK: route accepted from the source, nothing beyond EOR sent to the dest")
	return nil
}

func fixture10MonitorBasic(ctx context.Context, plugin *sdk.Plugin) error {
	if err := fixture10WaitEOR(ctx, plugin, "peer1", 60); err != nil {
		return err
	}
	return streamingOnlyRefused(ctx, plugin, "monitor bgp")
}

func fixture10MonitorEvents(ctx context.Context, plugin *sdk.Plugin) error {
	if err := fixture10WaitEOR(ctx, plugin, "peer1", 60); err != nil {
		return err
	}
	return streamingOnlyRefused(ctx, plugin, "monitor bgp | limit event update,state")
}

func fixture10MonitorPeer(ctx context.Context, plugin *sdk.Plugin) error {
	if err := fixture10WaitEOR(ctx, plugin, "peer1", 60); err != nil {
		return err
	}
	return streamingOnlyRefused(ctx, plugin, "monitor bgp | limit peer 10.0.0.1")
}

func fixture10MonitorSystemNetlink(ctx context.Context, plugin *sdk.Plugin) error {
	// Observe runs this scenario in a worker and returns its post-startup
	// callback immediately, so waiting here does not hold startup open.
	// The scenario MUST observe the peer's EOR before any successful return
	// lets Observe request shutdown; the .ci peer MUST linger for the API checks.
	if err := fixture10WaitEOR(ctx, plugin, "peer1", 60); err != nil {
		return err
	}
	for _, command := range []string{"monitor system netlink", "monitor system netlink route"} {
		if err := streamingOnlyRefused(ctx, plugin, command); err != nil {
			return err
		}
	}
	bogus := fixture10Call(ctx, plugin, "monitor system netlink bogus")
	if bogus.status != statusError && bogus.err == nil {
		return fmt.Errorf("netlink monitor bogus group: expected error, got status=%q data=%s", bogus.status, bogus.raw)
	}
	fmt.Fprintln(os.Stderr, "OK: monitor system netlink all/route refused, bogus group refused")
	return nil
}

func fixture10Probe(ctx context.Context, plugin *sdk.Plugin, command, label string) error {
	reply := fixture10Call(ctx, plugin, command)
	if reply.status == statusError || reply.err != nil {
		if reply.err == nil || !strings.Contains(reply.err.Error(), "CAP_NET_RAW") {
			return fmt.Errorf("%s: unexpected error (want CAP_NET_RAW): %w", label, reply.err)
		}
		fmt.Fprintf(os.Stderr, "OK: %s wired; raw ICMP needs CAP_NET_RAW: %v\n", label, reply.err)
		return nil
	}
	data, err := fixture10Object(reply, label)
	if err != nil {
		return err
	}
	hops, ok := data["hops"].([]any)
	if !ok || len(hops) == 0 {
		return fmt.Errorf("%s: expected non-empty hops, got %v", label, data["hops"])
	}
	hop, ok := hops[0].(map[string]any)
	if !ok || fixture10Number(hop["ttl"]) != 1 || hop["addr"] != addrLoopback {
		return fmt.Errorf("%s: invalid first hop: %v", label, hops[0])
	}
	for _, field := range []string{"ttl", "addr", "rtt-ms"} {
		if _, found := hop[field]; !found {
			return fmt.Errorf("%s: missing %q in first hop: %v", label, field, hop)
		}
	}
	return nil
}

func fixture10MonitorTraceroute(ctx context.Context, plugin *sdk.Plugin) error {
	if err := fixture10WaitEOR(ctx, plugin, "peer1", 60); err != nil {
		return err
	}
	if err := fixture10Probe(ctx, plugin, "monitor traceroute 127.0.0.1 max-hops 1", "monitor-traceroute"); err != nil {
		return err
	}
	return fixture10Probe(ctx, plugin, "show probe-round 127.0.0.1 max-hops 1", "probe-round")
}

func fixture10MPLSForwardingShow(ctx context.Context, plugin *sdk.Plugin) error {
	// The .ci expects ze's initial-sync End-of-RIB on the peer. Returning before
	// it is on the wire lets ze shut down first, and the peer then reads the
	// Cease NOTIFICATION where the marker should be.
	if err := fixture10WaitEOR(ctx, plugin, "peer1", 60); err != nil {
		return err
	}
	// Ze reads the kernel MPLS table on Linux alone. On any other host the
	// command refuses with an error naming the OS, because an empty table there
	// would read as "no MPLS routes". The fixture runs on the host ze runs on,
	// so its own GOOS says which answer is correct.
	if runtime.GOOS != "linux" {
		if err := fixture10MPLSForwardingRefused(fixture10Call(ctx, plugin, "show mpls forwarding"), "mpls-forwarding"); err != nil {
			return err
		}
		if err := fixture10MPLSForwardingRefused(fixture10Call(ctx, plugin, "show mpls forwarding | first 5"), "mpls-forwarding-first"); err != nil {
			return err
		}
		fmt.Fprintln(os.Stderr, "OK: show mpls forwarding refused, naming "+runtime.GOOS)
		return nil
	}
	data, err := fixture10Object(fixture10Call(ctx, plugin, "show mpls forwarding"), "mpls-forwarding")
	if err != nil {
		return err
	}
	entries, ok := data["entries"].([]any)
	if !ok || len(entries) != 0 {
		return fmt.Errorf("mpls-forwarding: expected empty entries list, got %v", data["entries"])
	}
	limited, err := fixture10Object(fixture10Call(ctx, plugin, "show mpls forwarding | first 5"), "mpls-forwarding-first")
	if err != nil {
		return err
	}
	if _, ok := limited["entries"].([]any); !ok {
		return fmt.Errorf("mpls-forwarding-first: entries is %T", limited["entries"])
	}
	fmt.Fprintln(os.Stderr, "OK: show mpls forwarding returned an empty table")
	return nil
}

// fixture10MPLSForwardingRefused checks the answer `show mpls forwarding` gives
// on a host that is not Linux: an error that names Linux and the host's OS,
// never a table.
func fixture10MPLSForwardingRefused(reply fixture10Reply, label string) error {
	if reply.status != statusError && reply.err == nil {
		return fmt.Errorf("%s: expected a refusal off Linux, got status=%q data=%s", label, reply.status, reply.raw)
	}
	if reply.err == nil {
		return fmt.Errorf("%s: refusal carries no error text", label)
	}
	for _, want := range []string{"Linux", runtime.GOOS} {
		if !strings.Contains(reply.err.Error(), want) {
			return fmt.Errorf("%s: refusal does not name %q: %w", label, want, reply.err)
		}
	}
	return nil
}

const fixture10MPLSAnnounce = "update text origin igp local-preference 100 nhop 10.0.0.2 mp ipv4/mpls-label label 1000 add 10.1.0.0/24"

func fixture10MPLSPush(ctx context.Context, plugin *sdk.Plugin) error {
	if err := fixture10WaitEOR(ctx, plugin, "peer1", 60); err != nil {
		return err
	}
	if err := fixture10Update(ctx, plugin, "*", fixture10MPLSAnnounce); err != nil {
		return err
	}
	return fixture10Quiesce(ctx, plugin)
}

func fixture10MPLSWithdraw(ctx context.Context, plugin *sdk.Plugin) error {
	if err := fixture10MPLSPush(ctx, plugin); err != nil {
		return err
	}
	if !Poll(ctx, 60, fixture10PollDelay, func() bool {
		count, ok := fixture10PeerCounter(ctx, plugin, "peer1", "updates-sent")
		return ok && count >= 2
	}) {
		return fmt.Errorf("labeled announce never reached the wire")
	}
	if err := fixture10Update(ctx, plugin, "*", "update text mp ipv4/mpls-label label 1000 del 10.1.0.0/24"); err != nil {
		return err
	}
	return fixture10Quiesce(ctx, plugin)
}

func fixture10MRT(ctx context.Context, plugin *sdk.Plugin, label string) error {
	if !Poll(ctx, 100, 200*time.Millisecond, func() bool {
		count, ok := fixture10PeerCounter(ctx, plugin, "peer1", "updates-sent")
		return ok && count >= 1
	}) {
		return fmt.Errorf("timeout waiting for %s BGP UPDATE exchange", label)
	}
	return nil
}

func fixture10MRTAll(ctx context.Context, plugin *sdk.Plugin) error {
	return fixture10MRT(ctx, plugin, "all-message")
}

func fixture10MRTUpdates(ctx context.Context, plugin *sdk.Plugin) error {
	return fixture10MRT(ctx, plugin, "updates")
}

func fixture10BestPaths(reply fixture10Reply) ([]any, error) {
	data, err := fixture10Object(reply, "show rib | limit protocol bgp | best")
	if err != nil {
		return nil, err
	}
	rows, ok := data["routes"].([]any)
	if !ok {
		return nil, fmt.Errorf("routes is %T", data["routes"])
	}
	return rows, nil
}

func fixture10FindPrefix(rows []any, prefix string) map[string]any {
	for _, raw := range rows {
		if row, ok := raw.(map[string]any); ok && row["prefix"] == prefix {
			return row
		}
	}
	return nil
}

func fixture10PrefixRows(rows []any, prefix string) []map[string]any {
	var matched []map[string]any
	for _, raw := range rows {
		if row, ok := raw.(map[string]any); ok && row["prefix"] == prefix {
			matched = append(matched, row)
		}
	}
	return matched
}

var multipathNextHopCovers10 = terminalCovers{label: "multipath", device: deviceBestFixture,
	instance: 4271, addresses: []string{addrPeerOne, addrPeerTwo}}

func fixture10Multipath(ctx context.Context, plugin *sdk.Plugin) error {
	if err := fixture10WaitEOR(ctx, plugin, "peer1", 40); err != nil {
		return err
	}
	if err := multipathNextHopCovers10.install(ctx, plugin); err != nil {
		return err
	}
	if err := fixture10WaitEOR(ctx, plugin, "peer2", 40); err != nil {
		return err
	}
	var matched []map[string]any
	if !Poll(ctx, 60, fixture10PollDelay, func() bool {
		rows, err := fixture10BestPaths(fixture10Call(ctx, plugin, "show rib | limit protocol bgp | best"))
		if err != nil {
			return false
		}
		matched = fixture10PrefixRows(rows, "10.1.0.0/24")
		return len(matched) == 2
	}) {
		return fmt.Errorf("10.1.0.0/24 never formed a two-path multipath entry")
	}
	bestPeer, siblings := fixture06BestPeers(matched)
	if len(siblings) != 1 {
		return fmt.Errorf("10.1.0.0/24 has siblings %v beside best %v, want one of each", siblings, bestPeer)
	}
	for _, address := range []string{addrLoopback, addrLoopbackSecond} {
		if bestPeer != address && siblings[0] != address {
			return fmt.Errorf("the path of %s is not in the multipath set: best %v, sibling %v", address, bestPeer, siblings[0])
		}
	}
	fmt.Fprintln(os.Stderr, "OK: multipath: best=", bestPeer, "siblings=", siblings)
	return fixture10WaitEOR(ctx, plugin, "peer1", 40)
}

func fixture10MUPIPv4(ctx context.Context, plugin *sdk.Plugin) error {
	if err := fixture10WaitEOR(ctx, plugin, "peer1", 40); err != nil {
		return err
	}
	for _, command := range []string{
		"update text origin igp local-preference 200 nhop 10.0.1.254 nlri add 10.0.1.0/24",
		"update text nlri del 10.0.1.0/24",
	} {
		if err := fixture10Update(ctx, plugin, "*", command); err != nil {
			return err
		}
		if err := fixture10Quiesce(ctx, plugin); err != nil {
			return err
		}
	}
	return nil
}

func fixture10MUPIPv6(ctx context.Context, plugin *sdk.Plugin) error {
	if err := fixture10WaitEOR(ctx, plugin, "peer1", 40); err != nil {
		return err
	}
	for _, command := range []string{
		"update text origin igp local-preference 200 nhop 2001::11 mp ipv6/unicast add fc00:1::/64",
		"update text mp ipv6/unicast del fc00:1::/64",
	} {
		if err := fixture10Update(ctx, plugin, "*", command); err != nil {
			return err
		}
		if err := fixture10Quiesce(ctx, plugin); err != nil {
			return err
		}
	}
	return nil
}

func fixture10NextHopSelfIPv6(ctx context.Context, plugin *sdk.Plugin) error {
	if err := fixture10WaitEOR(ctx, plugin, "peer-src", 40); err != nil {
		return err
	}
	reply := fixture10Call(ctx, plugin, "show bgp peer | limit name peer-src")
	if err := reply.requireDone("peer detail"); err != nil {
		return err
	}
	if !strings.Contains(string(reply.raw), "route-reflector-client") {
		return fmt.Errorf("peer detail missing route-reflector-client: %.300s", reply.raw)
	}
	fmt.Fprintln(os.Stderr, "OK: IPv6 RR client config accepted, peer detail shows RR fields")
	return nil
}

func fixture10NextHopMode(ctx context.Context, plugin *sdk.Plugin, mode string) error {
	if err := fixture10WaitEOR(ctx, plugin, "peer1", 40); err != nil {
		return err
	}
	if err := bestNextHopCover.install(ctx, plugin); err != nil {
		return err
	}
	reply := fixture10Call(ctx, plugin, "show bgp peer | limit name peer1")
	if err := reply.requireDone("peer detail"); err != nil {
		return err
	}
	text := string(reply.raw)
	if !strings.Contains(text, `"export-policy"`) {
		return fmt.Errorf("peer detail does not show export-policy: %.300s", text)
	}
	wantRef := `"next-hop:` + mode + `"`
	if !strings.Contains(text, wantRef) {
		return fmt.Errorf("peer detail does not show export-policy %s: %.300s", wantRef, text)
	}
	if !Poll(ctx, 60, fixture10PollDelay, func() bool {
		rows, err := fixture10BestPaths(fixture10Call(ctx, plugin, "show rib | limit protocol bgp | best"))
		return err == nil && fixture10FindPrefix(rows, "10.1.0.0/24") != nil
	}) {
		return fmt.Errorf("route 10.1.0.0/24 not in RIB")
	}
	fmt.Fprintf(os.Stderr, "OK: next-hop %s configured and route in RIB\n", mode)
	return nil
}

func fixture10NextHopSelf(ctx context.Context, plugin *sdk.Plugin) error {
	return fixture10NextHopMode(ctx, plugin, "self")
}

func fixture10NextHopUnchanged(ctx context.Context, plugin *sdk.Plugin) error {
	return fixture10NextHopMode(ctx, plugin, "unchanged")
}

func fixture10OriginatedNextHop(ctx context.Context, plugin *sdk.Plugin) error {
	if err := fixture10WaitEOR(ctx, plugin, "under-test", 60); err != nil {
		return err
	}
	peerUpdates := func() (int, bool) {
		rows, ok := fixture10PeerRows(ctx, plugin, "127.0.0.1")
		if !ok {
			return 0, false
		}
		for _, raw := range rows {
			if row, ok := raw.(map[string]any); ok {
				return fixture10Number(row["updates-sent"]) - fixture10Number(row["eor-sent"]), true
			}
		}

		return 0, false
	}
	before, _ := peerUpdates()
	announce := func(nextHop, prefix string) error {
		if err := fixture10Update(ctx, plugin, "127.0.0.1", "update text origin igp nhop "+nextHop+" nlri add "+prefix); err != nil {
			return err
		}
		return fixture10Quiesce(ctx, plugin)
	}
	if err := announce("203.0.113.1", "10.0.0.0/24"); err != nil {
		return err
	}
	if !Poll(ctx, 40, fixture10PollDelay, func() bool { count, ok := peerUpdates(); return ok && count > before }) {
		return fmt.Errorf("peer was never sent the route before the withheld one")
	}
	middle, _ := peerUpdates()
	// The peer's own address as next hop: the writer withholds the route, and the
	// command names the peer and the reason instead of answering done.
	refused := announce("127.0.0.1", "10.1.0.0/24")
	if refused == nil {
		return fmt.Errorf("the route whose next hop is the peer's own address was answered as sent")
	}
	for _, want := range []string{"The route was not sent to 127.0.0.1", "no next hop this peer can use"} {
		if !strings.Contains(refused.Error(), want) {
			return fmt.Errorf("the refusal of the withheld route lacks %q: %w", want, refused)
		}
	}
	if err := fixture10Quiesce(ctx, plugin); err != nil {
		return err
	}
	if err := announce("203.0.113.1", "10.2.0.0/24"); err != nil {
		return err
	}
	if !Poll(ctx, 40, fixture10PollDelay, func() bool { count, ok := peerUpdates(); return ok && count > middle }) {
		return fmt.Errorf("peer was never sent the route after the withheld one")
	}
	fmt.Fprintln(os.Stderr, "OK: peer received the routes before and after the withheld route")
	return nil
}

func fixture10OpenInEstablished(ctx context.Context, plugin *sdk.Plugin) error {
	const metric = "ze_bgp_open_in_established_total"
	labels := promPeerLabels(addrLoopback)
	var observed error
	if !Poll(ctx, 60, 250*time.Millisecond, func() bool {
		data, err := fixture10Object(fixture10Call(ctx, plugin, "show metrics values"), "show metrics values")
		if err != nil {
			observed = err
			return false
		}
		text, _ := data["metrics"].(string)
		snapshot := parsePromMetrics(text)
		observed = snapshot.requireExact(metric, labels, 1)
		return observed == nil
	}) {
		return fmt.Errorf("the refused OPEN did not increment %s: %w", metric, observed)
	}
	if !plugin01WaitCounter(ctx, plugin, "peer1", "connections-dropped", 1, 60) {
		return fmt.Errorf("peer1 never finished dropping the refused OPEN session")
	}
	fmt.Fprintln(os.Stderr, "OK: session dropped after the second OPEN was refused")
	fmt.Fprintln(os.Stderr, "OK: peer went down after the second OPEN was refused")
	return nil
}
func fixture10PeerSelectorASN(ctx context.Context, plugin *sdk.Plugin) error {
	if err := fixture10WaitEOR(ctx, plugin, "peer1", 60); err != nil {
		return err
	}
	if err := fixture10Update(ctx, plugin, "as1", "update text nhop 101.1.101.1 nlri add 1.1.0.0/24"); err != nil {
		return err
	}
	return fixture10Quiesce(ctx, plugin)
}

func fixture10PeerSelectorNameIP(ctx context.Context, plugin *sdk.Plugin) error {
	if err := fixture10WaitEOR(ctx, plugin, "peer1", 60); err != nil {
		return err
	}
	if err := fixture10Update(ctx, plugin, "peer1", "update text nhop 101.1.101.1 nlri add 1.1.0.0/24"); err != nil {
		return err
	}
	if err := fixture10Quiesce(ctx, plugin); err != nil {
		return err
	}
	if err := fixture10Update(ctx, plugin, "127.0.0.1", "update text nhop 101.1.101.1 nlri add 2.2.0.0/24"); err != nil {
		return err
	}
	return fixture10Quiesce(ctx, plugin)
}

func fixture10PingCAPError(reply fixture10Reply, label string) error {
	if reply.status != statusError && reply.err == nil {
		return fmt.Errorf("%s: expected error, got status=%q data=%s", label, reply.status, reply.raw)
	}
	if reply.err == nil || !strings.Contains(reply.err.Error(), "CAP_NET_RAW") {
		return fmt.Errorf("%s: unexpected error (want CAP_NET_RAW): %w", label, reply.err)
	}
	return nil
}

func fixture10PingShow(ctx context.Context, plugin *sdk.Plugin) error {
	if err := fixture10WaitEOR(ctx, plugin, "peer1", 60); err != nil {
		return err
	}
	plain := fixture10Call(ctx, plugin, "show ping 127.0.0.1 count 1 timeout 2s")
	if plain.status == statusDone && plain.err == nil {
		data, err := fixture10Object(plain, "ping")
		if err != nil {
			return err
		}
		replies, ok := data["replies"].([]any)
		if data["destination"] != addrLoopback || fixture10Number(data["sent"]) != 1 || fixture10Number(data["received"]) != 1 || !ok || len(replies) != 1 {
			return fmt.Errorf("ping: unexpected loopback result: %v", data)
		}
		reply, ok := replies[0].(map[string]any)
		if !ok || reply["status"] != "ok" || reply["rtt-ms"] == nil {
			return fmt.Errorf("ping: invalid reply: %v", replies[0])
		}
	} else if err := fixture10PingCAPError(plain, "ping"); err != nil {
		return err
	}

	named := fixture10Call(ctx, plugin, "show ping count 1 destination 127.0.0.1 timeout 1500ms")
	if named.status == statusDone && named.err == nil {
		data, err := fixture10Object(named, "ping destination")
		if err != nil {
			return err
		}
		if data["destination"] != addrLoopback {
			return fmt.Errorf("ping destination: expected loopback, got %v", data)
		}
		if fixture10Number(data["sent"]) != 1 {
			return fmt.Errorf("ping destination: expected one request, got %v", data)
		}
	} else if err := fixture10PingCAPError(named, "ping destination"); err != nil {
		return err
	}
	over := fixture10Call(ctx, plugin, "show ping destination 127.0.0.1 count 101")
	if over.err == nil {
		return fmt.Errorf("ping count: accepted 101 requests")
	}
	if !strings.Contains(over.err.Error(), "100") {
		return fmt.Errorf("ping count: expected bound naming 100, got %w", over.err)
	}

	sized := fixture10Call(ctx, plugin, "show ping 127.0.0.1 count 1 size 1400 timeout 2s")
	if sized.status != statusDone || sized.err != nil {
		if err := fixture10PingCAPError(sized, "ping size 1400"); err != nil {
			return err
		}
	}

	rejected := fixture10Call(ctx, plugin, "show ping 127.0.0.1 count 1 size 99999 timeout 2s")
	if rejected.status != statusError && rejected.err == nil {
		return fmt.Errorf("ping size: expected error for 99999")
	}
	if rejected.err == nil || !strings.Contains(rejected.err.Error(), "65507") {
		return fmt.Errorf("ping size: expected bound naming 65507, got %w", rejected.err)
	}

	batch := fixture10Call(ctx, plugin, "show ping 127.0.0.1 count 3 timeout 2s")
	if batch.status == statusDone && batch.err == nil {
		data, err := fixture10Object(batch, "ping batch")
		if err != nil {
			return err
		}
		replies, ok := data["replies"].([]any)
		if fixture10Number(data["sent"]) != 3 || fixture10Number(data["received"]) != 3 || !ok || len(replies) != 3 {
			return fmt.Errorf("ping batch: invalid result: %v", data)
		}
		for index, raw := range replies {
			reply, ok := raw.(map[string]any)
			if !ok || fixture10Number(reply["seq"]) != index || reply["status"] == nil {
				return fmt.Errorf("ping batch: invalid reply %d: %v", index, raw)
			}
		}
	} else if err := fixture10PingCAPError(batch, "ping batch"); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: show ping plain, size, bound, and batch contracts held")
	return nil
}

func fixture10PKIData(ctx context.Context, plugin *sdk.Plugin, command, label string) (map[string]any, error) {
	return fixture10Object(fixture10Call(ctx, plugin, command), label)
}

func fixture10RequireBundleRefused(reply fixture10Reply, label string) error {
	if reply.status != statusError && reply.err == nil {
		return fmt.Errorf("%s: expected refusal for external plugin private-key bundle export, got status=%q data=%s", label, reply.status, reply.raw)
	}
	if strings.Contains(string(reply.raw), "PRIVATE KEY") {
		return fmt.Errorf("%s: refusal data leaked private-key material", label)
	}
	if reply.err != nil && strings.Contains(reply.err.Error(), "PRIVATE KEY") {
		return fmt.Errorf("%s: refusal error leaked private-key material", label)
	}
	return nil
}

// fixture10PKIExport reads the certificate surfaces, which say nothing about
// BGP. It still waits for the End-of-RIB first, because
// `pki-certificate-export-show.ci` pins that message on its peer and Observe
// stops the daemon the moment this returns: without the wait the peer can be
// left with a Cease notification where the test declared an UPDATE, and on a
// loaded machine with no connection at all.
func fixture10PKIExport(ctx context.Context, plugin *sdk.Plugin) error {
	if err := fixture10WaitEOR(ctx, plugin, "*", 100); err != nil {
		return err
	}
	pem, err := fixture10PKIData(ctx, plugin, "show pki certificate pem | limit name dev-1", "pem")
	if err != nil {
		return err
	}
	pemText, _ := pem["pem"].(string)
	if !strings.Contains(pemText, "BEGIN CERTIFICATE") || strings.Contains(pemText, "PRIVATE KEY") {
		return fmt.Errorf("pem: certificate-only PEM contract failed")
	}
	if err := fixture10RequireBundleRefused(fixture10Call(ctx, plugin, "show pki certificate bundle pem | limit name dev-1"), "bundle-unconfirmed"); err != nil {
		return err
	}
	if err := fixture10RequireBundleRefused(fixture10Call(ctx, plugin, "show pki certificate bundle pem confirm | limit name dev-1"), "bundle-confirmed"); err != nil {
		return err
	}
	fingerprint, err := fixture10PKIData(ctx, plugin, "show pki certificate fingerprint | limit name dev-1", "fingerprint")
	if err != nil {
		return err
	}
	fp, _ := fingerprint["fingerprint"].(string)
	if fingerprint["algorithm"] != "sha256" || len(fp) != 95 || !strings.Contains(fp, ":") {
		return fmt.Errorf("fingerprint: invalid sha256 fingerprint %q (%v)", fp, fingerprint["algorithm"])
	}
	ca, err := fixture10PKIData(ctx, plugin, "show pki certificate pem | limit name test-ca", "ca-pem")
	if err != nil {
		return err
	}
	if !strings.Contains(fmt.Sprint(ca["pem"]), "BEGIN CERTIFICATE") {
		return fmt.Errorf("ca-pem: missing certificate header")
	}
	if err := fixture10RequireBundleRefused(fixture10Call(ctx, plugin, "show pki certificate bundle pem confirm | limit name test-ca"), "ca-bundle"); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: PKI PEM, fingerprint, CA, and external-plugin bundle refusal contracts held")
	return nil
}

// fixture10PKICARootExport reads the local certificate authority root through
// the command an operator uses to distribute it. It waits for the End-of-RIB
// first, for the reason fixture10PKIExport states.
func fixture10PKICARootExport(ctx context.Context, plugin *sdk.Plugin) error {
	if err := fixture10WaitEOR(ctx, plugin, "*", 100); err != nil {
		return err
	}
	root, err := fixture10PKIData(ctx, plugin, "show pki local-ca pem", "local-ca")
	if err != nil {
		return err
	}

	// The whole payload, not the PEM field alone: a key that reached any other
	// field would be just as published.
	rendered, err := json.Marshal(root)
	if err != nil {
		return fmt.Errorf("local-ca: marshal the export: %w", err)
	}
	if strings.Contains(string(rendered), "PRIVATE KEY") {
		return errors.New("local-ca: the export names a private key")
	}

	text, _ := root["pem"].(string)
	block, rest := pem.Decode([]byte(text))
	if block == nil {
		return fmt.Errorf("local-ca: the export is not PEM: %q", text)
	}
	if strings.TrimSpace(string(rest)) != "" {
		return errors.New("local-ca: the export carries a second PEM block")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return fmt.Errorf("local-ca: parse the exported certificate: %w", err)
	}
	if !cert.IsCA {
		return errors.New("local-ca: the exported certificate is not a certificate authority")
	}
	if root["subject"] != cert.Subject.String() {
		return fmt.Errorf("local-ca: the payload names subject %v, the PEM says %q", root["subject"], cert.Subject.String())
	}
	if root["not-after"] != cert.NotAfter.UTC().Format(time.RFC3339) {
		return fmt.Errorf("local-ca: the payload names expiry %v, the PEM says %q", root["not-after"], cert.NotAfter.UTC().Format(time.RFC3339))
	}
	fmt.Fprintln(os.Stderr, "OK: the local CA root export is a CA certificate and carries no private key")
	return nil
}

func fixture10PluginAnnounce(ctx context.Context, plugin *sdk.Plugin, initialReplay uint64) error {
	for _, command := range []string{
		cmdAnnounceFirstPrefix,
		"update text nhop 101.1.101.1 nlri add 1.2.0.0/25",
	} {
		if err := fixture10Update(ctx, plugin, "*", command); err != nil {
			return err
		}
	}
	if err := fixture10SessionReady(ctx, plugin, initialReplay); err != nil {
		return err
	}
	if err := fixture10WaitEOR(ctx, plugin, "peer1", 60); err != nil {
		return err
	}
	return fixture10Quiesce(ctx, plugin)
}

// fixture10PeerUpRequestBound bounds the two requests the peer-UP handler of
// fixture10EORDuringInitialSync makes. It stays under the engine's 5 s event
// delivery timeout (defaultDeliveryTimeout, plugin/process/delivery.go): past
// that the engine stops waiting for the handler, starts the initial sync, and
// a request still in flight could land after the sync, so the handler gives up
// first and the test fails instead of passing on the wrong timing.
const fixture10PeerUpRequestBound = 4 * time.Second

// fixture10EORDuringInitialSync announces one route and asks for the IPv4
// unicast End-of-RIB from INSIDE its handler for the peer-UP event, and
// returns from the handler only once both requests are answered.
//
// That places both requests inside the peer's initial sync with the queueing
// gate closed, every run. Peer.enterEstablished closes the gate
// (Session.sendingInitialRoutes) before it publishes Established. The peer-UP
// event is then delivered on the FSM callback goroutine (announceEstablished,
// deliverPeerState in bgp/server/events.go), which waits for each process to
// acknowledge, and the SDK acknowledges a delivery only after the handler
// returns (sdk.Plugin.OnEvent). Only after that does the same goroutine start
// the initial sync (startInitialRoutes in Peer's FSM callback), and the gate
// opens at the end of that sync (drainAndCloseQueueGate). So the announce is
// queued for the sync to drain, and the End-of-RIB request meets a peer whose
// sync has not even started.
//
// It then waits for the peer's eor-sent counter, which only a marker that
// reached the socket raises: on a `manual-eor` peer the requested marker is
// the only one Ze may send, so a request dropped during the sync leaves the
// counter at zero and the fixture fails.
func fixture10EORDuringInitialSync(ctx context.Context, _ []string) error {
	requested := make(chan error, 1)
	var once sync.Once
	setup := func(plugin *sdk.Plugin) error {
		plugin.OnEvent(func(event string) error {
			up, err := fixture10IsPeerUp(event, netip.MustParseAddr("127.0.0.1"))
			if err != nil {
				return err
			}
			if !up {
				return nil
			}
			once.Do(func() {
				requestCtx, cancel := context.WithTimeout(ctx, fixture10PeerUpRequestBound)
				defer cancel()
				requested <- fixture10RouteThenEOR(requestCtx, plugin)
			})
			return nil
		})
		return nil
	}
	reg := &sdk.Registration{
		Receives: bgpReceiveDecls([]string{eventState}, nil),
	}
	return observeConfigured(ctx, pluginNameAddRemove, reg, setup, func(ctx context.Context, plugin *sdk.Plugin) error {
		timer := time.NewTimer(10 * time.Second)
		defer timer.Stop()
		select {
		case err := <-requested:
			if err != nil {
				return fmt.Errorf("requests made inside the peer-UP handler: %w", err)
			}
		case <-timer.C:
			return errors.New("peer 127.0.0.1 UP event not received, so no request was made inside the initial sync")
		case <-ctx.Done():
			return ctx.Err()
		}
		if err := fixture10WaitEOR(ctx, plugin, "peer1", 60); err != nil {
			return err
		}
		return fixture10Quiesce(ctx, plugin)
	})
}

// fixture10RouteThenEOR announces the route the peer expects first, then asks
// for the IPv4 unicast End-of-RIB, each answered before the next is sent.
func fixture10RouteThenEOR(ctx context.Context, plugin *sdk.Plugin) error {
	for _, command := range []string{cmdAnnounceFirstPrefix, "update text nlri eor"} {
		if err := fixture10Update(ctx, plugin, "*", command); err != nil {
			return err
		}
	}
	return nil
}

// fixture10IsPeerUp reports whether event is the state event saying the peer
// at remote reached Established. An event that does not decode is an error:
// it says nothing about whether the peer came up.
func fixture10IsPeerUp(event string, remote netip.Addr) (bool, error) {
	var envelope struct {
		BGP struct {
			Message struct {
				Type string `json:"type"`
			} `json:"message"`
			Peer struct {
				Remote struct {
					Address netip.Addr `json:"address"`
				} `json:"remote"`
			} `json:"peer"`
			State string `json:"state"`
		} `json:"bgp"`
	}
	if err := json.Unmarshal([]byte(event), &envelope); err != nil {
		return false, fmt.Errorf("decode state event: %w", err)
	}
	if envelope.BGP.Message.Type != eventState {
		return false, nil
	}
	if envelope.BGP.State != "up" {
		return false, nil
	}
	return envelope.BGP.Peer.Remote.Address == remote, nil
}

// fixture10SessionReady MUST receive the original peer-UP receipt captured before
// replay starts. Callers MUST NOT fetch a later token to complete this work.
// Completion reports the process's contribution; it never holds End-of-RIB.
// These fixtures all use the single peer at 127.0.0.1.
func fixture10SessionReady(ctx context.Context, plugin *sdk.Plugin, initialReplay uint64) error {
	var command textbuf.Buffer
	command.Reset().Str("request peer 127.0.0.1 plugin session ready session ").Uint(initialReplay)
	reply := fixture10Call(ctx, plugin, command.Slice())
	return reply.requireDone(command.Slice())
}

func fixture10PluginAttributes(ctx context.Context, plugin *sdk.Plugin, initialReplay uint64) error {
	for _, command := range []string{
		"update text origin igp local-preference 100 med 100 nhop 101.1.101.1 nlri add 1.0.0.1/32",
		"update text origin igp local-preference 100 med 100 nhop 101.1.101.1 nlri add 1.0.0.2/32",
		"update text origin igp as-path [1 2 3 4] local-preference 200 nhop 202.2.202.2 nlri add 2.0.0.1/32",
		"update text origin igp as-path [1 2 3 4] local-preference 200 nhop 202.2.202.2 nlri add 2.0.0.2/32",
	} {
		if err := fixture10Update(ctx, plugin, "*", command); err != nil {
			return err
		}
	}
	if err := fixture10SessionReady(ctx, plugin, initialReplay); err != nil {
		return err
	}
	if err := fixture10WaitEOR(ctx, plugin, "peer1", 60); err != nil {
		return err
	}
	return fixture10Quiesce(ctx, plugin)
}

func fixture10CompletionSetup(plugin *sdk.Plugin) {
	plugin.OnExecuteCommand(func(_ string, command string, _ []string, _ string, _ []sdk.PipeOperation) (string, any, error) {
		switch command {
		case cmdShowTestCompletionVisible:
			return statusDone, map[string]any{fieldResult: "visible-ok"}, nil
		case cmdShowTestCompletionHidden:
			return statusDone, map[string]any{fieldResult: "hidden-ok"}, nil
		default:
			return statusError, nil, fmt.Errorf("unknown command %q", command)
		}
	})
}

func fixture10CommandCompletion(ctx context.Context, plugin *sdk.Plugin) error {
	if err := fixture10WaitEOR(ctx, plugin, "peer1", 60); err != nil {
		return err
	}
	data, err := fixture10Object(fixture10Call(ctx, plugin, "system command list"), "system command list")
	if err != nil {
		return err
	}
	commands, ok := data["commands"].([]any)
	if !ok || len(commands) < 100 {
		return fmt.Errorf("system command list: too few commands or wrong shape: %T len=%d", data["commands"], len(commands))
	}
	visibleCount, hiddenCount := 0, 0
	for _, raw := range commands {
		command, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		switch command["value"] {
		case cmdShowTestCompletionVisible:
			visibleCount++
			if hidden, _ := command["hidden"].(bool); hidden {
				return fmt.Errorf("visible command marked hidden")
			}
		case cmdShowTestCompletionHidden:
			hiddenCount++
			if hidden, _ := command["hidden"].(bool); !hidden {
				return fmt.Errorf("hidden command not marked hidden")
			}
		}
	}
	if visibleCount != 1 || hiddenCount != 1 {
		return fmt.Errorf("completion entries: visible=%d hidden=%d, want one each", visibleCount, hiddenCount)
	}
	fmt.Fprintln(os.Stderr, "OK: plugin commands in system command list, hidden flag correct, no duplicates")
	return nil
}

// The two texts a plugin declares, and the summary of the command that
// declares no explanation. Each one is distinctive, so an assertion that finds
// it in the wrong field names a real crossing rather than a coincidence.
const (
	twoTextsSummary     = "Report the two-text fixture counters."
	twoTextsLong        = "A counter is reset when the plugin restarts, so a gap in the series is a restart rather than a loss."
	twoTextsSummaryOnly = "Report the fixture counters that declare no explanation."
)

func fixture10TwoTextsSetup(plugin *sdk.Plugin) {
	plugin.OnExecuteCommand(func(_ string, command string, _ []string, _ string, _ []sdk.PipeOperation) (string, any, error) {
		switch command {
		case cmdShowTestTwoTextsBoth:
			return statusDone, map[string]any{fieldResult: "both-ok"}, nil
		case cmdShowTestTwoTextsSummary:
			return statusDone, map[string]any{fieldResult: "summary-ok"}, nil
		default:
			return statusError, nil, fmt.Errorf("unknown command %q", command)
		}
	})
}

// fixture10CommandTwoTexts proves a plugin's two help texts each reach the
// surface that reads them, and that the key retired on 2026-09-03 is gone.
//
// VALIDATES: the summary rides under `short-help` and the explanation under
// `description`, a command declaring no explanation still carries its summary,
// and no row carries the retired `help` key.
// PREVENTS: the crossing MergeCommandPaths used to copy across, where one field
// took the other's text, and a silent decode of a retired key to the zero value
// (ai/rules/principles.md).
func fixture10CommandTwoTexts(ctx context.Context, plugin *sdk.Plugin) error {
	if err := fixture10WaitEOR(ctx, plugin, "peer1", 60); err != nil {
		return err
	}
	data, err := fixture10Object(fixture10Call(ctx, plugin, "system command list"), "system command list")
	if err != nil {
		return err
	}
	commands, ok := data["commands"].([]any)
	if !ok || len(commands) < 100 {
		return fmt.Errorf("system command list: too few commands or wrong shape: %T len=%d", data["commands"], len(commands))
	}

	var bothSeen, summarySeen int
	for _, raw := range commands {
		command, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		// The retired key is refused on every row, not only on the two this
		// fixture declares: one row carrying it means the daemon and the client
		// disagree about the wire.
		if _, retired := command["help"]; retired {
			return fmt.Errorf("row %v carries the retired key \"help\"; the summary is published under \"short-help\"", command["value"])
		}
		switch command["value"] {
		case cmdShowTestTwoTextsBoth:
			bothSeen++
			if got, _ := command["short-help"].(string); got != twoTextsSummary {
				return fmt.Errorf("short-help = %q, want the declared summary %q", got, twoTextsSummary)
			}
			if got, _ := command["description"].(string); got != twoTextsLong {
				return fmt.Errorf("description = %q, want the declared explanation %q", got, twoTextsLong)
			}
		case cmdShowTestTwoTextsSummary:
			summarySeen++
			if got, _ := command["short-help"].(string); got != twoTextsSummaryOnly {
				return fmt.Errorf("short-help = %q, want the declared summary %q", got, twoTextsSummaryOnly)
			}
			// The zero value of the explanation must not be read as an absent
			// summary: the row keeps its short-help and omits the explanation.
			if got, _ := command["description"].(string); got != "" {
				return fmt.Errorf("description = %q, want none for a command that declares none", got)
			}
		}
	}
	if bothSeen != 1 || summarySeen != 1 {
		return fmt.Errorf("rows found: both=%d summary-only=%d, want one each", bothSeen, summarySeen)
	}
	fmt.Fprintln(os.Stderr, "OK: each declared text reached its own key, and no row carries the retired one")
	return nil
}

func fixture10PluginCheck(ctx context.Context, _ []string) error {
	declaration := &sdk.Registration{
		Receives: bgpReceiveDecls([]string{eventUpdate}, nil),
	}
	if declared, err := answerQuery(mergeObserverSends(declaration)); declared {
		return err
	}
	plugin, err := newObserver("check-and-announce")
	if err != nil {
		return err
	}
	defer plugin.Close() //nolint:errcheck // fixture teardown, so a close failure changes no assertion
	matched := make(chan struct{}, 1)
	result := make(chan error, 1)
	plugin.SetEventFormat("parsed")
	plugin.SetEncoding(encodingJSON)
	plugin.OnEvent(func(event string) error {
		var root map[string]any
		if json.Unmarshal([]byte(event), &root) != nil {
			return nil //nolint:nilerr // a malformed event is skipped, and failing the handler would end the session
		}
		bgp, _ := root["bgp"].(map[string]any)
		message, _ := bgp["message"].(map[string]any)
		peer, _ := bgp["peer"].(map[string]any)
		remote, _ := peer["remote"].(map[string]any)
		if message["type"] != eventUpdate || remote["address"] != addrLoopback {
			return nil
		}
		update, _ := bgp["update"].(map[string]any)
		nlri, _ := update["nlri"].(map[string]any)
		var families []any
		switch family := nlri["ipv4/unicast"].(type) {
		case []any:
			families = family
		case map[string]any:
			families = []any{family}
		}
		for _, raw := range families {
			op, _ := raw.(map[string]any)
			prefixes, _ := op["nlri"].([]any)
			for _, prefix := range prefixes {
				if prefix == "0.0.0.0/32" {
					select {
					case matched <- struct{}{}:
					default:
					}
					return nil
				}
			}
		}
		return nil
	})
	plugin.OnAllPluginsReady(func() error {
		go func() {
			scenarioErr := func() error {
				if err := fixture10WaitEOR(ctx, plugin, "peer1", 60); err != nil {
					return err
				}
				select {
				case <-matched:
					if updateErr := fixture10Update(ctx, plugin, "127.0.0.1", "update text origin igp local-preference 100 nhop 5.6.7.8 nlri add 1.2.3.4/32"); updateErr != nil {
						return updateErr
					}
				case <-time.After(8 * time.Second):
					if updateErr := fixture10Update(ctx, plugin, "127.0.0.1", "update text nhop 255.255.255.255 nlri add 0.0.0.0/0"); updateErr != nil {
						return updateErr
					}
				}
				return fixture10Quiesce(ctx, plugin)
			}()
			result <- scenarioErr
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_, _, _ = plugin.DispatchCommand(shutdownCtx, "request shutdown")
		}()
		return nil
	})
	runErr := runObserver(ctx, plugin, declaration)
	select {
	case scenarioErr := <-result:
		return errors.Join(scenarioErr, runErr)
	default:
		return runErr
	}
}
