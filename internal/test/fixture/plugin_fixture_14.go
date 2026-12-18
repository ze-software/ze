// Design: docs/architecture/meta/role.md -- RIB reconnect/withdrawal and BGP role OTC functional fixtures

package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const plugin14PollDelay = 200 * time.Millisecond

type plugin14Event map[string]any

type plugin14EventScenario func(context.Context, *sdk.Plugin, <-chan plugin14Event) error

func init() {
	Register("plugin/rib-reconnect", func(ctx context.Context, _ []string) error {
		return plugin14RunUntilShutdown(ctx, "announce-routes", []plugin14Update{{"*", "update text nhop 10.0.0.1 nlri add 192.168.1.0/24"}})
	})
	Register("plugin/rib-withdrawal", plugin14RIBWithdrawal)
	Register("plugin/role-otc-egress-filter", plugin14Observer("test-egress", plugin14OTCEgressFilter), StopsDaemon)
	Register("plugin/role-otc-egress-stamp", plugin14Observer("test-stamp", plugin14OTCEgressStamp), StopsDaemon)
	Register("plugin/role-otc-export-unknown", plugin14Observer("test-unknown", plugin14OTCExportUnknown), StopsDaemon)
	Register("plugin/role-otc-fwd-withdraw", plugin14Observer("test-withdraw", plugin14OTCForwardWithdrawal), StopsDaemon)
	Register("plugin/role-otc-malformed-treat-as-withdraw", plugin14Observer("test-malformed-otc", plugin14OTCMalformedWithdraw), StopsDaemon)
	Register("plugin/role-otc-ingress-reject", plugin14Observer("test-otc", plugin14OTCIngressReject), StopsDaemon)
	Register("plugin/role-otc-rs-client-dest-stamp", plugin14Observer("test-rs-client-stamp", plugin14OTCRSClientStamp), StopsDaemon)
	Register("plugin/role-otc-rs-withdraw-eor", plugin14Observer("test-rs-eor", plugin14OTCRSWithdrawEOR), StopsDaemon)
	Register("plugin/role-otc-unicast-scope", plugin14Observer("test-scope", plugin14OTCUnicastScope), StopsDaemon)
	Register("plugin/route-modify-localpref", plugin14Observer("test-modify-lp", plugin14ModifyLocalpref), StopsDaemon)
	Register("plugin/rpf-multicast", plugin14Observer("rpf-multicast-test", plugin14RPFMulticast), StopsDaemon)
	Register("plugin/rpki-as-set", plugin14Observer("rpki-asset-test", plugin14RPKIAsSet), StopsDaemon)
	Register("plugin/rpki-aspa-disabled", plugin14EventObserver("rpki-aspa-disabled-test", []string{textRPKIDirectionReceived}, plugin14ASPADisabled), StopsDaemon)
	Register("plugin/rpki-aspa-invalid", plugin14ASPAStateObserver("rpki-aspa-invalid-test", "invalid"), StopsDaemon)
	Register("plugin/rpki-aspa-policy-logonly", plugin14EventObserver("rpki-aspa-policy-logonly-test", []string{textRPKIDirectionReceived}, plugin14ASPAPolicyLogOnly), StopsDaemon)
	Register("plugin/rpki-aspa-policy-reject", plugin14EventObserver("rpki-aspa-policy-reject-test", []string{textRPKIDirectionReceived}, func(ctx context.Context, p *sdk.Plugin, events <-chan plugin14Event) error {
		return plugin14ASPAPolicyReject(ctx, p, events, "invalid", "ASPA policy", " policy")
	}), StopsDaemon)
	Register("plugin/rpki-aspa-policy-unknown-reject", plugin14EventObserver("rpki-aspa-policy-unknown-reject-test", []string{textRPKIDirectionReceived}, func(ctx context.Context, p *sdk.Plugin, events <-chan plugin14Event) error {
		return plugin14ASPAPolicyReject(ctx, p, events, "unknown", "ASPA unknown policy", " unknown-action=reject")
	}), StopsDaemon)
	Register("plugin/rpki-aspa-unknown", plugin14ASPAStateObserver("rpki-aspa-unknown-test", "unknown"), StopsDaemon)
	Register("plugin/rpki-aspa-valid", plugin14ASPAStateObserver("rpki-aspa-valid-test", "valid"), StopsDaemon)
	Register("plugin/rpki-cache-connect", plugin14Observer("rpki-cache-test", plugin14RPKICacheConnect), StopsDaemon)
	Register("plugin/rpki-cache-update", plugin14Observer("rpki-update-test", plugin14RPKICacheUpdate), StopsDaemon)
	Register("plugin/rpki-decorator-autoload", plugin14EventObserver("rpki-auto-test", []string{textUpdateRPKIDirectionReceived}, plugin14DecoratorAutoload), StopsDaemon)
	Register("plugin/rpki-decorator-merge", plugin14EventObserver("rpki-dec-test", []string{textUpdateRPKIDirectionReceived}, plugin14DecoratorMerge), StopsDaemon)
	Register("plugin/rpki-decorator-register", plugin14EventObserver("rpki-reg-test", []string{textUpdateRPKIDirectionReceived}, plugin14DecoratorRegister), StopsDaemon)
	Register("plugin/rpki-decorator-timeout", plugin14EventObserver("rpki-to-test", []string{textUpdateRPKIDirectionReceived}, plugin14DecoratorTimeout), StopsDaemon)
	Register("plugin/rpki-event-multi", plugin14EventObserver("rpki-event-multi-test", []string{textRPKIDirectionReceived}, plugin14RPKIEventMulti), StopsDaemon)
	Register("plugin/rpki-event-unavailable", plugin14EventObserver("rpki-unavail-test", []string{textRPKIDirectionReceived}, plugin14RPKIEventUnavailable), StopsDaemon)
	Register("plugin/rpki-event-valid", plugin14EventObserver("rpki-event-test", []string{textRPKIDirectionReceived}, plugin14RPKIEventValid), StopsDaemon)
	Register("plugin/rpki-group-action", plugin14Observer("rpki-group-test", plugin14RPKIGroupAction), StopsDaemon)
	Register("plugin/rpki-maxlength", plugin14Observer("rpki-maxlen-test", plugin14RPKIMaxlength), StopsDaemon)
	Register("plugin/rpki-multi-prefix", plugin14Observer("rpki-multi-test", plugin14RPKIMultiPrefix), StopsDaemon)
}

type plugin14Update struct {
	peer    string
	command string
}

func plugin14RunUntilShutdown(ctx context.Context, name string, updates []plugin14Update) error {
	declaration := &sdk.Registration{}
	if declared, err := answerQuery(mergeObserverSends(declaration)); declared {
		return err
	}
	plugin, err := newObserver(name)
	if err != nil {
		return fmt.Errorf("connect observer %s: %w", name, err)
	}
	defer plugin.Close() //nolint:errcheck // fixture teardown, so a close failure changes no assertion

	result := make(chan error, 1)
	// The .ci script reconnects once; its second initial sync completes the
	// replay assertion. Wait outside the readiness callback so peers can start.
	waitReplay := func() {
		if !p12WaitPeerCounter(ctx, plugin, "peer1", "eor-sent", 2) {
			result <- errors.New("peer1 never completed its reconnect initial sync")
			return
		}
		result <- nil
	}
	plugin.OnAllPluginsReady(func() error {
		for _, update := range updates {
			if _, _, err := plugin.UpdateRoute(ctx, update.peer, update.command); err != nil {
				result <- fmt.Errorf("send %q: %w", update.command, err)
				return err
			}
			status, _, err := plugin.DispatchCommand(ctx, "request quiesce")
			if err != nil || status != rpc.StatusDone {
				barrierErr := fmt.Errorf("wait for update acknowledgement: status=%q: %w", status, err)
				result <- barrierErr
				return barrierErr
			}
		}
		go waitReplay()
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

func plugin14RIBWithdrawal(ctx context.Context, _ []string) error {
	declaration := &sdk.Registration{}
	if declared, err := answerQuery(mergeObserverSends(declaration)); declared {
		return err
	}
	plugin, err := newObserver("announce-routes")
	if err != nil {
		return fmt.Errorf("connect observer announce-routes: %w", err)
	}
	defer plugin.Close() //nolint:errcheck // fixture teardown, so a close failure changes no assertion

	result := make(chan error, 1)
	// Run outside OnAllPluginsReady so peers start before this fixture polls
	// peer1. Sending announce and withdrawal during startup lets OriginIntake
	// cancel them in Loc-RIB before peer1 establishes.
	runScenario := func() {
		result <- plugin14RunRIBWithdrawal(ctx, plugin)
	}
	plugin.OnAllPluginsReady(func() error {
		go runScenario()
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

func plugin14RunRIBWithdrawal(ctx context.Context, plugin *sdk.Plugin) error {
	if !p12WaitPeerCounter(ctx, plugin, peerNameOne, "eor-sent", 1) {
		return errors.New("peer1 never sent its initial-sync End-of-RIB")
	}
	if _, _, err := plugin.UpdateRoute(ctx, "*", "update text nhop 10.0.0.1 nlri add 192.168.1.0/24"); err != nil {
		return fmt.Errorf("announce 192.168.1.0/24: %w", err)
	}
	if err := plugin14Quiesce(ctx, plugin); err != nil {
		return err
	}
	if !p12WaitPeerCounter(ctx, plugin, peerNameOne, "updates-sent", 2) {
		return errors.New("peer1 was never sent the 192.168.1.0/24 announcement")
	}
	if _, _, err := plugin.UpdateRoute(ctx, "*", "update text nlri del 192.168.1.0/24"); err != nil {
		return fmt.Errorf("withdraw 192.168.1.0/24: %w", err)
	}
	if err := plugin14Quiesce(ctx, plugin); err != nil {
		return err
	}
	if !p12WaitPeerCounter(ctx, plugin, peerNameOne, "eor-sent", 2) {
		return errors.New("peer1 never completed its reconnect initial sync")
	}
	return nil
}

func plugin14Observer(name string, scenario ObserverScenario) Driver {
	return func(ctx context.Context, _ []string) error {
		return Observe(ctx, name, &sdk.Registration{}, scenario)
	}
}

func plugin14EventObserver(name string, subscriptions []string, scenario plugin14EventScenario) Driver {
	return func(ctx context.Context, _ []string) error {
		events := make(chan plugin14Event, 256)
		setup := func(plugin *sdk.Plugin) error {
			plugin.OnEvent(func(event string) error {
				var decoded plugin14Event
				if err := json.Unmarshal([]byte(event), &decoded); err != nil {
					return nil //nolint:nilerr // a malformed event is skipped, and failing the handler would end the session
				}
				select {
				case events <- decoded:
				default:
					return errors.New("observer event buffer exhausted")
				}
				return nil
			})
			return nil
		}
		reg := &sdk.Registration{
			Receives: bgpReceiveDecls(subscriptions, nil),
		}
		return observeConfigured(ctx, name, reg, setup, func(ctx context.Context, plugin *sdk.Plugin) error {
			if err := scenario(ctx, plugin, events); err != nil {
				return err
			}
			return p12WaitPeersEOR(ctx, plugin, peerNameOne)
		})
	}
}

func plugin14ASPAStateObserver(name, want string) Driver {
	return plugin14EventObserver(name, []string{textRPKIDirectionReceived}, func(ctx context.Context, plugin *sdk.Plugin, events <-chan plugin14Event) error {
		if ok := plugin14WaitEvent(ctx, events, 15*time.Second, func(event plugin14Event) bool {
			return plugin14RPKISection(event, false)["aspa-state"] == want
		}); !ok {
			if want == "valid" {
				diagnosticCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
				defer cancel()
				for _, command := range []string{cmdShowBGPRPKIStatus, plugin14AdjRIBInCommand, "show bgp peer | limit peer 127.0.0.1 | statistics", "show bgp peer | limit peer 127.0.0.1"} {
					status, value, err := plugin14Dispatch(diagnosticCtx, plugin, command)
					fmt.Fprintf(os.Stderr, "ASPA failure diagnostic: command=%q status=%q error=%v data=%s\n", command, status, err, plugin14Text(value))
				}
			}
			return fmt.Errorf("no rpki event with aspa-state=%s", want)
		}
		fmt.Fprintf(os.Stderr, "OK: rpki event has aspa-state=%s\n", want)
		return nil
	})
}

func plugin14Dispatch(ctx context.Context, plugin *sdk.Plugin, command string) (string, any, error) {
	var value any
	status, err := Dispatch(ctx, plugin, command, &value)
	return status, value, err
}

func plugin14DispatchMap(ctx context.Context, plugin *sdk.Plugin, command string) (string, map[string]any, error) {
	status, value, err := plugin14Dispatch(ctx, plugin, command)
	if err != nil {
		return status, nil, err
	}
	row, _ := value.(map[string]any)
	return status, row, nil
}

func plugin14Text(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	encoded, _ := json.Marshal(value)
	return string(encoded)
}

func plugin14Map(value any) map[string]any {
	row, _ := value.(map[string]any)
	return row
}

func plugin14Maps(value any) []any {
	rows, _ := value.([]any)
	return rows
}

func plugin14Number(value any) int {
	switch number := value.(type) {
	case float64:
		return int(number)
	case int:
		return number
	case json.Number:
		parsed, _ := number.Int64()
		return int(parsed)
	default:
		return 0
	}
}

// plugin14PeerRows keys the rows of a decoded `show bgp peer` answer, bare or
// in the data/pipe envelope of a piped form, by address. An unreadable answer
// holds no row.
func plugin14PeerRows(data any) map[string]any {
	list, err := bgpPeerRowsOf(data)
	// refuse-by-default: guards plugin14EORSent -- every caller is a poll predicate or a counter read that a later attempt or the caller's own refusal answers, so an unreadable answer holds no row and is never read as a count
	if err != nil {
		return map[string]any{}
	}
	rows := make(map[string]any, len(list))
	for _, row := range list {
		if addr, ok := row[fieldAddress].(string); ok && addr != "" {
			rows[addr] = row
		}
	}
	return rows
}

func plugin14PeerCounter(ctx context.Context, plugin *sdk.Plugin, peer, counter string) int {
	_, data, err := plugin14Dispatch(ctx, plugin, "show bgp peer")
	if err != nil {
		return 0
	}
	return plugin14Number(plugin14Map(plugin14PeerRows(data)[peer])[counter])
}

func plugin14Quiesce(ctx context.Context, plugin *sdk.Plugin) error {
	status, _, err := plugin14Dispatch(ctx, plugin, "request quiesce")
	if err != nil || status != rpc.StatusDone {
		return fmt.Errorf("quiesce barrier did not settle: status=%q: %w", status, err)
	}
	return nil
}

func plugin14PollCommand(ctx context.Context, plugin *sdk.Plugin, attempts int, command string, predicate func(string, any) bool) (string, any, error) {
	var status string
	var value any
	var lastErr error
	matched := Poll(ctx, attempts, plugin14PollDelay, func() bool {
		status, value, lastErr = plugin14Dispatch(ctx, plugin, command)
		return lastErr == nil && predicate(status, value)
	})
	if !matched {
		if lastErr != nil {
			return status, value, lastErr
		}
		return status, value, fmt.Errorf("condition not reached after %d attempts", attempts)
	}
	return status, value, nil
}

func plugin14WaitEvent(ctx context.Context, events <-chan plugin14Event, timeout time.Duration, predicate func(plugin14Event) bool) bool {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return false
		case <-timer.C:
			return false
		case event := <-events:
			if predicate(event) {
				return true
			}
		}
	}
}

func plugin14NextEvent(ctx context.Context, events <-chan plugin14Event, timeout time.Duration) (plugin14Event, bool) {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return nil, false
	case <-timer.C:
		return nil, false
	case event := <-events:
		return event, true
	}
}

// plugin14EventTimeout bounds one wait for the next event.
const plugin14EventTimeout = 500 * time.Millisecond

func plugin14WaitEventAttempts(ctx context.Context, events <-chan plugin14Event, attempts int, predicate func(plugin14Event) bool) (plugin14Event, bool) {
	for range attempts {
		event, ok := plugin14NextEvent(ctx, events, plugin14EventTimeout)
		if ok && predicate(event) {
			return event, true
		}
		if ctx.Err() != nil {
			break
		}
	}
	return nil, false
}

func plugin14MessageType(event plugin14Event) string {
	bgp := plugin14Map(event["bgp"])
	message := plugin14Map(bgp["message"])
	typeName, _ := message["type"].(string)
	return typeName
}

func plugin14RPKISection(event plugin14Event, allowUnavailable bool) map[string]any {
	if plugin14MessageType(event) != "rpki" {
		return nil
	}
	rpki := plugin14Map(plugin14Map(event["bgp"])["rpki"])
	if rpki == nil || (!allowUnavailable && rpki["status"] == "unavailable") {
		return nil
	}
	return rpki
}

func plugin14RPKIEventHasPrefix(event plugin14Event, prefix, state string) bool {
	rpki := plugin14RPKISection(event, false)
	family := plugin14Map(rpki["ipv4/unicast"])
	return family[prefix] == state
}

func plugin14EORSent(status string, value any) bool {
	if status != rpc.StatusDone {
		return false
	}
	for _, row := range plugin14PeerRows(value) {
		if plugin14Number(plugin14Map(row)["eor-sent"]) >= 1 {
			return true
		}
	}
	return false
}

func plugin14DestGotRoute(status string, value any) bool {
	if status != rpc.StatusDone {
		return false
	}
	for _, row := range plugin14PeerRows(value) {
		peer := plugin14Map(row)
		if plugin14Number(peer["updates-sent"])-plugin14Number(peer["eor-sent"]) >= 1 {
			return true
		}
	}
	return false
}

func plugin14OTCEgressFilter(ctx context.Context, plugin *sdk.Plugin) error {
	if err := p12WaitPeersEOR(ctx, plugin, "peer1", "dest-peer"); err != nil {
		return err
	}
	_, _, err := plugin14PollCommand(ctx, plugin, 100, "show bgp peer", func(status string, value any) bool {
		if status != rpc.StatusDone {
			return false
		}
		count := 0
		for _, row := range plugin14PeerRows(value) {
			if plugin14Number(plugin14Map(row)["eor-sent"]) >= 1 {
				count++
			}
		}
		return count >= 2
	})
	if err != nil {
		return fmt.Errorf("ze never sent an initial-sync EOR to both peers: %w", err)
	}
	if err := plugin14Quiesce(ctx, plugin); err != nil {
		return fmt.Errorf("forwarding decision not yet made: %w", err)
	}
	_, detail, err := plugin14Dispatch(ctx, plugin, "show bgp peer")
	if err != nil {
		return err
	}
	rows := plugin14PeerRows(detail)
	source := plugin14Map(rows["127.0.0.1"])
	dest := plugin14Map(rows["127.0.0.2"])
	if source == nil || dest == nil {
		return fmt.Errorf("peer detail missing a peer row")
	}
	if plugin14Number(source["updates-received"]) < 1 {
		return fmt.Errorf("source peer UPDATE never reached ze: %v", source)
	}
	// The destination was never advertised the route, so the refusal owes it
	// nothing: no announcement and no withdrawal (RFC 4271 Section 3.1). The
	// peer fixture rejects either NLRI form, and this count proves no other
	// UPDATE was sent in their place.
	updates := plugin14Number(dest["updates-sent"]) - plugin14Number(dest["eor-sent"])
	if updates != 0 {
		return fmt.Errorf("provider destination was sent %d UPDATEs for a route it was never advertised: %v", updates, dest)
	}
	_, adj, _ := plugin14DispatchMap(ctx, plugin, plugin14AdjRIBInStatusCommand)
	total := -1
	if value, exists := adj["total-routes"]; exists {
		total = plugin14Number(value)
	}
	fmt.Fprintf(os.Stderr, "OK: route accepted from the provider source (%d in adj-rib-in), %d UPDATE sent to the provider dest\n", total, updates)
	return nil
}

func plugin14OTCEgressStamp(ctx context.Context, plugin *sdk.Plugin) error {
	if err := waitEORSent13(ctx, plugin, "source-peer"); err != nil {
		return err
	}
	if err := plugin14Quiesce(ctx, plugin); err != nil {
		return err
	}
	status, value, err := plugin14PollCommand(ctx, plugin, 24, "show bgp peer | limit peer dest-peer", plugin14DestGotRoute)
	if err != nil || !plugin14DestGotRoute(status, value) {
		return fmt.Errorf("dest peer was never sent the OTC-stamped route: %s", plugin14Text(value))
	}
	_, adj, err := plugin14DispatchMap(ctx, plugin, plugin14AdjRIBInStatusCommand)
	if err != nil {
		return err
	}
	total := plugin14Number(adj["total-routes"])
	if _, exists := adj["total-routes"]; !exists {
		return errors.New("adj-rib-in query failed")
	}
	fmt.Fprintf(os.Stderr, "INFO: %d route(s) in adj-rib-in from source Customer peer\n", total)
	fmt.Fprintf(os.Stderr, "INFO: dest-peer detail after the re-advertisement: %s\n", plugin14Text(value))
	fmt.Fprintln(os.Stderr, "OK: dest peer was sent the OTC-stamped route")
	return nil
}

func plugin14OTCExportUnknown(ctx context.Context, plugin *sdk.Plugin) error {
	if err := waitEORSent13(ctx, plugin, "peer1"); err != nil {
		return err
	}
	_, _, err := plugin14PollCommand(ctx, plugin, 100, plugin14AdjRIBInStatusCommand, func(_ string, value any) bool {
		return plugin14Number(plugin14Map(value)["total-routes"]) >= 1
	})
	if err != nil {
		return err
	}
	if err := plugin14Quiesce(ctx, plugin); err != nil {
		return err
	}
	_, data, err := plugin14DispatchMap(ctx, plugin, plugin14AdjRIBInStatusCommand)
	if err != nil {
		return err
	}
	total := plugin14Number(data["total-routes"])
	if total < 1 {
		return fmt.Errorf("adj-rib-in never stored the route, got total=%d", total)
	}
	// The dest peer's wire assertion is this test's subject, and returning
	// stops the daemon. Under load the source's route lands before the dest
	// session is up (bgp-rs logs "forward matched no target") and reaches the
	// dest only on its later initial sync, so return only once ze sent it.
	if err := plugin14WaitDestUpdates(ctx, plugin, 1, "the untagged peer's route"); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: route from untagged peer accepted while dest wire assertion verified forwarding")
	return nil
}

func plugin14WaitDestUpdates(ctx context.Context, plugin *sdk.Plugin, count int, what string) error {
	if !Poll(ctx, 40, plugin14PollDelay, func() bool {
		_, data, err := plugin14Dispatch(ctx, plugin, "show bgp peer | limit peer dest-peer")
		if err != nil {
			return false
		}
		dest := plugin14Map(plugin14PeerRows(data)["127.0.0.2"])
		return plugin14Number(dest["updates-sent"])-plugin14Number(dest["eor-sent"]) >= count
	}) {
		return fmt.Errorf("dest peer was never sent %s", what)
	}
	fmt.Fprintf(os.Stderr, "OK: dest was sent %s\n", what)
	return nil
}

func plugin14OTCForwardWithdrawal(ctx context.Context, plugin *sdk.Plugin) error {
	if err := waitEORSent13(ctx, plugin, "source-peer"); err != nil {
		return err
	}
	if err := plugin14Quiesce(ctx, plugin); err != nil {
		return err
	}
	if err := plugin14WaitDestUpdates(ctx, plugin, 1, "the stamped advertisement"); err != nil {
		return err
	}
	if _, _, err := plugin.UpdateRoute(ctx, "127.0.0.1", "update text origin igp nhop 1.1.1.1 nlri add 192.0.2.0/24"); err != nil {
		return err
	}
	return plugin14WaitDestUpdates(ctx, plugin, 2, "the forwarded withdrawal")
}

// plugin14OTCMalformedWithdraw holds the daemon up until the dest peer was
// sent both UPDATEs it asserts: first the announcement carrying the length-4
// OTC, then the treat-as-withdraw withdrawal the length-3 OTC causes (RFC 9234
// Section 5). The bytes are judged by the dest peer's expect lines; this
// observer only decides when shutdown is safe, and a dest that never gets the
// second UPDATE is an error rather than a timeout.
func plugin14OTCMalformedWithdraw(ctx context.Context, plugin *sdk.Plugin) error {
	if err := waitEORSent13(ctx, plugin, "source-peer"); err != nil {
		return err
	}
	if err := plugin14WaitDestUpdates(ctx, plugin, 1, "the length-4 OTC announcement"); err != nil {
		return err
	}
	return plugin14WaitDestUpdates(ctx, plugin, 2, "the treat-as-withdraw withdrawal")
}

func plugin14OTCIngressReject(ctx context.Context, plugin *sdk.Plugin) error {
	if err := p12WaitPeersEOR(ctx, plugin, "peer1", "dest-peer"); err != nil {
		return err
	}
	// An empty adj-rib-in proves the ingress verdict only once the leaked
	// UPDATE has arrived: before it, the RIB is empty whatever the filter does.
	if !Poll(ctx, 100, plugin14PollDelay, func() bool {
		return plugin14PeerCounter(ctx, plugin, "127.0.0.1", "updates-received") >= 1
	}) {
		return errors.New("the customer peer's leaked UPDATE never arrived, so the adj-rib-in check proves nothing")
	}
	if err := plugin14Quiesce(ctx, plugin); err != nil {
		return err
	}
	_, data, err := plugin14DispatchMap(ctx, plugin, plugin14AdjRIBInStatusCommand)
	if err != nil {
		return err
	}
	total, exists := data["total-routes"]
	if !exists {
		return errors.New("adj-rib-in query failed: total-routes missing")
	}
	if plugin14Number(total) != 0 {
		return fmt.Errorf("OTC ingress filter did NOT reject the customer route leak: adj-rib-in total-routes=%d, want 0", plugin14Number(total))
	}
	fmt.Fprintln(os.Stderr, "OK: OTC ingress filter rejected route leak from customer (adj-rib-in empty)")
	return nil
}

func plugin14OTCRSClientStamp(ctx context.Context, plugin *sdk.Plugin) error {
	if err := waitEORSent13(ctx, plugin, "source-peer"); err != nil {
		return err
	}
	if err := plugin14Quiesce(ctx, plugin); err != nil {
		return err
	}
	return plugin14WaitDestUpdates(ctx, plugin, 1, "the OTC-stamped route")
}

func plugin14OTCRSWithdrawEOR(ctx context.Context, plugin *sdk.Plugin) error {
	if err := waitEORSent13(ctx, plugin, "source-peer"); err != nil {
		return err
	}
	if err := plugin14Quiesce(ctx, plugin); err != nil {
		return err
	}
	if err := plugin14WaitDestUpdates(ctx, plugin, 1, "the OTC-stamped advertisement"); err != nil {
		return err
	}
	if _, _, err := plugin.UpdateRoute(ctx, "127.0.0.1", "update text origin igp nhop 1.1.1.1 nlri add 192.0.2.0/24"); err != nil {
		return err
	}
	if err := plugin14WaitDestUpdates(ctx, plugin, 2, "the forwarded withdrawal"); err != nil {
		return err
	}
	if _, _, err := plugin.UpdateRoute(ctx, "127.0.0.1", "update text origin igp nhop 1.1.1.1 nlri add 198.51.100.0/24"); err != nil {
		return err
	}
	if err := plugin14WaitDestUpdates(ctx, plugin, 3, "the relayed End-of-RIB"); err != nil {
		return err
	}
	status, value, err := plugin14PollCommand(ctx, plugin, 100, "show bgp peer", plugin14EORSent)
	if err != nil || !plugin14EORSent(status, value) {
		return errors.New("ze did not send the End-of-RIB to the peer before shutdown")
	}
	return nil
}

func plugin14OTCUnicastScope(ctx context.Context, plugin *sdk.Plugin) error {
	if err := waitEORSent13(ctx, plugin, "peer1"); err != nil {
		return err
	}
	if err := plugin14Quiesce(ctx, plugin); err != nil {
		return err
	}
	status, value, err := plugin14PollCommand(ctx, plugin, 24, "show bgp peer | limit peer dest-peer", plugin14DestGotRoute)
	if err != nil || !plugin14DestGotRoute(status, value) {
		return fmt.Errorf("dest peer was never sent the multicast route: %s", plugin14Text(value))
	}
	_, data, err := plugin14DispatchMap(ctx, plugin, plugin14AdjRIBInStatusCommand)
	if err != nil {
		return err
	}
	if total := plugin14Number(data["total-routes"]); total < 1 {
		return fmt.Errorf("adj-rib-in never stored the multicast route, got total=%d", total)
	}
	fmt.Fprintln(os.Stderr, "OK: multicast route with OTC accepted and forwarded to the dest peer")
	return nil
}

func plugin14ModifyLocalpref(ctx context.Context, plugin *sdk.Plugin) error {
	_, _, _ = plugin14PollCommand(ctx, plugin, 100, plugin14AdjRIBInStatusCommand, func(_ string, value any) bool {
		return plugin14Number(plugin14Map(value)["total-routes"]) >= 1
	})
	return nil
}

// rpfNextHopCovers resolves the next hops of the two multicast routes
// plugin14RPFMulticast injects. bgp-rib leaves a route whose next hop does not
// resolve out of the Loc-RIB (RFC 4271 Section 9.1.2), where show rib rpf looks
// it up, so without the covers the lookup answers found only on a host that has
// an interface address covering 10.0.0.1 and 10.0.0.2.
var rpfNextHopCovers = terminalCovers{label: "multicast RPF", device: deviceBestFixture,
	instance: 4271, addresses: []string{addrPeerOne, addrPeerTwo}}

func plugin14RPFMulticast(ctx context.Context, plugin *sdk.Plugin) error {
	status, value, err := plugin14PollCommand(ctx, plugin, 60, "show bgp peer | limit peer peer1", plugin14EORSent)
	if err != nil || !plugin14EORSent(status, value) {
		return errors.New("peer1 never sent its initial-sync End-of-RIB")
	}
	if err := rpfNextHopCovers.install(ctx, plugin); err != nil {
		return err
	}
	for _, command := range []string{
		"request bgp rib inject 10.0.0.99 ipv4/multicast 224.0.0.0/4 nhop 10.0.0.1",
		"request bgp rib inject 10.0.0.99 ipv4/multicast 224.1.0.0/16 nhop 10.0.0.2",
	} {
		status, value, err = plugin14Dispatch(ctx, plugin, command)
		if err != nil || status != rpc.StatusDone {
			return fmt.Errorf("inject status=%q data=%s: %w", status, plugin14Text(value), err)
		}
	}
	_, _, _ = plugin14PollCommand(ctx, plugin, 100, "show rib rpf family ipv4/multicast address 224.1.2.5", func(_ string, value any) bool {
		return plugin14Map(value)["matched-prefix"] == "224.1.0.0/16"
	})
	status, data, err := plugin14DispatchMap(ctx, plugin, "show rib rpf family ipv4/multicast address 224.1.2.5")
	if err != nil || status != rpc.StatusDone {
		return fmt.Errorf("rpf status=%q: %w", status, err)
	}
	if data["found"] != true || data["matched-prefix"] != "224.1.0.0/16" {
		return fmt.Errorf("unexpected RPF match: %v", data)
	}
	status, data, err = plugin14DispatchMap(ctx, plugin, "show rib rpf family ipv4/multicast address 192.168.1.1")
	if err != nil || status != rpc.StatusDone || data["found"] != false {
		return fmt.Errorf("RPF no-match failed: status=%q data=%v: %w", status, data, err)
	}
	status, value, err = plugin14Dispatch(ctx, plugin, "show rib rpf family l2vpn/evpn address 10.0.0.1")
	if status != rpc.StatusError {
		return fmt.Errorf("rpf non-CIDR should error, got status=%q data=%s: %w", status, plugin14Text(value), err)
	}
	fmt.Fprintln(os.Stderr, "OK: rpf multicast verified")
	return nil
}

func plugin14WaitRPKIReady(ctx context.Context, plugin *sdk.Plugin) error {
	if err := waitEORSent13(ctx, plugin, "peer1"); err != nil {
		return err
	}
	if !Poll(ctx, 150, plugin14PollDelay, func() bool {
		_, data, err := plugin14DispatchMap(ctx, plugin, "show bgp rpki | status")
		return err == nil && plugin14Number(data["vrp-count-ipv4"]) >= 1
	}) {
		return errors.New("RTR never synced a VRP")
	}
	if !Poll(ctx, 150, plugin14PollDelay, func() bool {
		return plugin14PeerCounter(ctx, plugin, "127.0.0.1", "updates-received") >= 1
	}) {
		return errors.New("ze never received the UPDATE")
	}
	return plugin14Quiesce(ctx, plugin)
}

// plugin14AdjRIBInCommand and plugin14AdjRIBInStatusCommand are the Adj-RIB-In
// commands these presence and status assertions read.
const (
	plugin14AdjRIBInCommand       = "show rib | limit protocol bgp | adj-rib-in"
	plugin14AdjRIBInStatusCommand = "show rib | limit protocol bgp | adj-rib-in | status"
)

// plugin14AssertRouteValidation waits for the retained route's completed
// validation result. Absence cannot distinguish rejection from a verdict
// still in flight; eligibility and origin state can.
func plugin14AssertRouteValidation(ctx context.Context, plugin *sdk.Plugin, prefix string, state int, ineligible bool, label string) error {
	status, value, err := plugin14PollCommand(ctx, plugin, 100, plugin14AdjRIBInCommand, func(status string, value any) bool {
		return status == rpc.StatusDone && plugin14RouteValidation(value, prefix, state, ineligible)
	})
	if err != nil || status != rpc.StatusDone || !plugin14RouteValidation(value, prefix, state, ineligible) {
		return fmt.Errorf("%s: route %s never reached validation state %d, ineligible=%t: status=%q data=%s",
			label, prefix, state, ineligible, status, plugin14Text(value))
	}
	return nil
}

// plugin14RPKIAsSet proves an AS_SET route never reaches RPKI validation.
//
// RFC 9774 Section 3: BGP speakers "MUST use the "treat-as-withdraw" error
// handling behavior per [RFC7606] upon reception of BGP UPDATE messages
// containing AS_SETs or AS_CONFED_SETs in the AS_PATH or AS4_PATH". The peer
// sends the AS_SET route 10.0.1.0/24 first and the AS_SEQUENCE sentinel
// 10.0.2.0/24 after it on the same session, so once the sentinel is validated
// the AS_SET UPDATE has been handled, and its route MUST be absent rather than
// retained and judged Invalid.
func plugin14RPKIAsSet(ctx context.Context, plugin *sdk.Plugin) error {
	if err := plugin14WaitRPKIReady(ctx, plugin); err != nil {
		return err
	}
	if err := plugin14AssertRouteValidation(ctx, plugin, "10.0.2.0/24", 1, false, "AS_SEQUENCE sentinel"); err != nil {
		return err
	}
	status, value, err := plugin14Dispatch(ctx, plugin, plugin14AdjRIBInCommand)
	if err != nil {
		return fmt.Errorf("%s failed after the sentinel was validated: %w", plugin14AdjRIBInCommand, err)
	}
	if status != rpc.StatusDone {
		return fmt.Errorf("%s failed after the sentinel was validated: status=%q", plugin14AdjRIBInCommand, status)
	}
	if route := plugin14FindRoute(value, "10.0.1.0/24"); route != nil {
		return fmt.Errorf("AS_SET route 10.0.1.0/24 retained in adj-rib-in; RFC 9774 Section 3 requires treat-as-withdraw: %v", route)
	}
	fmt.Fprintln(os.Stderr, "OK: route with AS_SET treated as withdraw and never validated (RFC 9774 Section 3)")
	return nil
}

func plugin14ASPADisabled(ctx context.Context, _ *sdk.Plugin, events <-chan plugin14Event) error {
	event, ok := plugin14WaitEventAttempts(ctx, events, 30, func(event plugin14Event) bool {
		return plugin14RPKISection(event, false) != nil
	})
	if !ok {
		return errors.New("no rpki event received at all")
	}
	rpki := plugin14RPKISection(event, false)
	if _, exists := rpki["aspa-state"]; exists {
		return fmt.Errorf("aspa-state present when disabled: %v", rpki)
	}
	fmt.Fprintln(os.Stderr, "OK: rpki event has no aspa-state (disabled)")
	return nil
}

func plugin14ASPAPolicyLogOnly(ctx context.Context, plugin *sdk.Plugin, events <-chan plugin14Event) error {
	if _, ok := plugin14WaitEventAttempts(ctx, events, 30, func(event plugin14Event) bool {
		return plugin14RPKISection(event, false)["aspa-state"] == verdictInvalid
	}); !ok {
		return errors.New("no rpki event with aspa-state=invalid")
	}
	fmt.Fprintln(os.Stderr, "OK: rpki event has aspa-state=invalid (log-only mode)")
	status, value, err := plugin14PollCommand(ctx, plugin, 100, plugin14AdjRIBInCommand, func(_ string, value any) bool {
		return plugin14RouteValidation(value, "10.0.1.0/24", 1, false)
	})
	if err != nil || status != rpc.StatusDone || !plugin14RouteValidation(value, "10.0.1.0/24", 1, false) {
		return fmt.Errorf("route 10.0.1.0/24 should be accepted under log-only policy: status=%q data=%s", status, plugin14Text(value))
	}
	fmt.Fprintln(os.Stderr, "OK: route 10.0.1.0/24 correctly accepted under log-only ASPA policy")
	return nil
}

func plugin14ASPAPolicyReject(ctx context.Context, plugin *sdk.Plugin, events <-chan plugin14Event, state, label, outputSuffix string) error {
	if _, ok := plugin14WaitEventAttempts(ctx, events, 30, func(event plugin14Event) bool {
		return plugin14RPKISection(event, false)["aspa-state"] == state
	}); !ok {
		return fmt.Errorf("no rpki event with aspa-state=%s", state)
	}
	fmt.Fprintf(os.Stderr, "OK: rpki event has aspa-state=%s\n", state)
	status, value, err := plugin14PollCommand(ctx, plugin, 100, plugin14AdjRIBInCommand, func(_ string, value any) bool {
		return plugin14RouteValidation(value, "10.0.1.0/24", 1, true)
	})
	if err != nil || status != rpc.StatusDone || !plugin14RouteValidation(value, "10.0.1.0/24", 1, true) {
		return fmt.Errorf("%s must retain route 10.0.1.0/24 as ineligible: status=%q data=%s", label, status, plugin14Text(value))
	}
	fmt.Fprintf(os.Stderr, "OK: route 10.0.1.0/24 retained as ineligible by ASPA%s\n", outputSuffix)
	return nil
}

func plugin14RouteValidation(value any, prefix string, state int, ineligible bool) bool {
	route := plugin14FindRoute(value, prefix)
	if route == nil {
		return false
	}
	attrs := plugin14Map(route[fieldAttributes])
	if plugin14Number(attrs["validation-state"]) != state {
		return false
	}
	if attrs["ineligible"] != ineligible {
		return false
	}
	for _, key := range []string{"attr-hex", "nhop-hex", "nlri-hex"} {
		wire, ok := attrs[key].(string)
		if !ok {
			return false
		}
		if wire == "" {
			return false
		}
	}
	return true
}

func plugin14FindRoute(value any, prefix string) map[string]any {
	for _, item := range plugin14Maps(plugin14Map(value)["routes"]) {
		route := plugin14Map(item)
		if route[fieldFamily] == familyIPv4Unicast && route[columnPrefix] == prefix {
			return route
		}
	}
	return nil
}

func plugin14RPKICacheConnect(ctx context.Context, plugin *sdk.Plugin) error {
	status, value, err := plugin14PollCommand(ctx, plugin, 60, "show bgp peer | limit peer peer1", plugin14EORSent)
	if err != nil || !plugin14EORSent(status, value) {
		return errors.New("peer1 never sent its initial-sync End-of-RIB")
	}
	status, value, err = plugin14PollCommand(ctx, plugin, 100, "show bgp rpki | status", func(_ string, value any) bool {
		data := plugin14Map(value)
		return plugin14Number(data["vrp-count-ipv4"]) >= 1 && plugin14Number(data["sessions"]) >= 1
	})
	data := plugin14Map(value)
	if err != nil || status != rpc.StatusDone || plugin14Number(data["vrp-count-ipv4"]) < 1 || plugin14Number(data["sessions"]) < 1 {
		return fmt.Errorf("RPKI cache did not synchronize: status=%q data=%v: %w", status, data, err)
	}
	fmt.Fprintf(os.Stderr, "OK: rpki status vrp-count-ipv4=%d sessions=%d\n", plugin14Number(data["vrp-count-ipv4"]), plugin14Number(data["sessions"]))
	return nil
}

func plugin14RPKICacheUpdate(ctx context.Context, plugin *sdk.Plugin) error {
	if err := waitEORSent13(ctx, plugin, "peer1"); err != nil {
		return err
	}
	status, value, err := plugin14PollCommand(ctx, plugin, 100, "show bgp rpki | roas", func(_ string, value any) bool {
		return plugin14Number(plugin14Map(value)["total-vrps"]) >= 1
	})
	data := plugin14Map(value)
	if err != nil || status != rpc.StatusDone || plugin14Number(data["total-vrps"]) < 1 {
		return fmt.Errorf("rpki roa did not load a VRP: status=%q data=%v: %w", status, data, err)
	}
	total := plugin14Number(data["total-vrps"])
	status, value, err = plugin14PollCommand(ctx, plugin, 100, plugin14AdjRIBInCommand, func(_ string, value any) bool {
		return strings.Contains(plugin14Text(value), "10.0.1.0/24")
	})
	if err != nil || status != rpc.StatusDone || !strings.Contains(plugin14Text(value), "10.0.1.0/24") {
		return fmt.Errorf("route 10.0.1.0/24 not in adj-rib-in: status=%q data=%s", status, plugin14Text(value))
	}
	fmt.Fprintf(os.Stderr, "OK: RTR cache updated, route validated (total-vrps=%d)\n", total)
	return nil
}

func plugin14DecoratorAutoload(ctx context.Context, _ *sdk.Plugin, events <-chan plugin14Event) error {
	if _, ok := plugin14WaitEventAttempts(ctx, events, 20, func(event plugin14Event) bool {
		return plugin14MessageType(event) == messageTypeUpdateRPKI
	}); !ok {
		return errors.New("no update-rpki events -- decorator may not have been auto-loaded")
	}
	fmt.Fprintln(os.Stderr, "OK: update-rpki event received -- decorator was auto-loaded")
	return nil
}

func plugin14DecoratorRegister(ctx context.Context, _ *sdk.Plugin, events <-chan plugin14Event) error {
	if _, ok := plugin14WaitEventAttempts(ctx, events, 20, func(event plugin14Event) bool {
		return plugin14MessageType(event) == messageTypeUpdateRPKI
	}); !ok {
		return errors.New("no update-rpki events received -- registration may have failed")
	}
	fmt.Fprintln(os.Stderr, "OK: update-rpki event received -- dynamic event type registration works")
	return nil
}

func plugin14CollectEventAttempts(ctx context.Context, events <-chan plugin14Event, attempts int, timeout time.Duration, match func(plugin14Event) bool) []plugin14Event {
	collected := make([]plugin14Event, 0, 8)
	for range attempts {
		event, ok := plugin14NextEvent(ctx, events, timeout)
		if ok && match(event) {
			collected = append(collected, event)
		}
		if ctx.Err() != nil {
			break
		}
	}
	return collected
}

func plugin14RPKISyncedVRPs(ctx context.Context, plugin *sdk.Plugin, minIPv4 uint64) error {
	var cache struct {
		Running *bool   `json:"running"`
		Synced  *bool   `json:"synced"`
		VRPs    *uint64 `json:"vrp-count-ipv4"`
	}
	status, err := Dispatch(ctx, plugin, "show bgp rpki | status", &cache)
	if err != nil {
		return err
	}
	if status != rpc.StatusDone {
		return fmt.Errorf("RPKI status answered %q instead of done", status)
	}
	if cache.Running == nil {
		return errors.New("RPKI status omitted running")
	}
	if !*cache.Running {
		return errors.New("RPKI is not running")
	}
	if cache.Synced == nil {
		return errors.New("RPKI status omitted synced")
	}
	if !*cache.Synced {
		return errors.New("RPKI cache has not synchronized")
	}
	if cache.VRPs == nil {
		return errors.New("RPKI status omitted vrp-count-ipv4")
	}
	if *cache.VRPs < minIPv4 {
		return fmt.Errorf("RPKI cache has %d IPv4 VRPs, want at least %d", *cache.VRPs, minIPv4)
	}
	return nil
}

func plugin14DecoratorMerge(ctx context.Context, plugin *sdk.Plugin, events <-chan plugin14Event) error {
	// Wait until bgp-rpki has synced both covering VRPs from the mock RTR server
	// before releasing peer1's routes; otherwise under load the routes arrive
	// before sync or before rpki-dec-test subscribes and rpki-decorator's union
	// timeout emits an unmerged event with empty rpki state.
	last := errors.New("RPKI cache state has not been inspected")
	if !Poll(ctx, 100, 100*time.Millisecond, func() bool {
		last = plugin14RPKISyncedVRPs(ctx, plugin, 2)
		return last == nil
	}) {
		return fmt.Errorf("RPKI cache never synced both VRPs: %w", last)
	}
	if err := os.WriteFile("rpki-ready.gate", nil, 0o600); err != nil {
		return fmt.Errorf("write rpki-ready.gate: %w", err)
	}
	deadline := time.Now().Add(15 * time.Second)
	foundValid, foundInvalid, foundNotFound := false, false, false
	seen := 0
	for {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			break
		}
		wait := min(remaining, 500*time.Millisecond)
		event, ok := plugin14NextEvent(ctx, events, wait)
		if !ok {
			if ctx.Err() != nil {
				break
			}
			continue
		}
		if plugin14MessageType(event) != messageTypeUpdateRPKI {
			continue
		}
		seen++
		bgp := plugin14Map(event["bgp"])
		update := plugin14Map(bgp["update"])
		// Each event's message, update and rpki section, so a run that misses a
		// state shows which event carried what rather than only the count.
		var line textbuf.Buffer
		line.Str("update-rpki event ").Int(int64(seen)).
			Str(": message=").Str(plugin14Text(bgp["message"])).
			Str(" update=").Str(plugin14Text(update)).
			Str(" rpki=").Str(plugin14Text(bgp["rpki"])).Byte('\n')
		if err := line.StdErr(); err != nil {
			return err
		}
		if len(update) == 0 {
			return fmt.Errorf("update-rpki event missing or empty update section: %v", event)
		}
		if _, ok := update["attr"]; !ok {
			return fmt.Errorf("update section missing attr key: %v", update)
		}
		family := plugin14Map(plugin14Map(bgp["rpki"])["ipv4/unicast"])
		foundValid = foundValid || family["9.0.1.0/24"] == verdictValid
		foundInvalid = foundInvalid || family["10.0.1.0/24"] == verdictInvalid
		foundNotFound = foundNotFound || family["11.0.1.0/24"] == "not-found"
		if foundValid && foundInvalid && foundNotFound {
			var okLine textbuf.Buffer
			okLine.Str("OK: all 3 validation states found in ").Int(int64(seen)).Str(" update-rpki events\n")
			return okLine.StdErr()
		}
	}
	if seen == 0 {
		return errors.New("no update-rpki events received")
	}
	missing := make([]string, 0, 3)
	if !foundValid {
		missing = append(missing, "valid (9.0.1.0/24)")
	}
	if !foundInvalid {
		missing = append(missing, "invalid (10.0.1.0/24)")
	}
	if !foundNotFound {
		missing = append(missing, "not-found (11.0.1.0/24)")
	}
	return fmt.Errorf("missing states: %s in %d events", strings.Join(missing, ", "), seen)
}

func plugin14DecoratorTimeout(ctx context.Context, _ *sdk.Plugin, events <-chan plugin14Event) error {
	collected := plugin14CollectEventAttempts(ctx, events, 20, 500*time.Millisecond, func(event plugin14Event) bool {
		return plugin14MessageType(event) == messageTypeUpdateRPKI
	})
	if len(collected) == 0 {
		return errors.New("no update-rpki events received after timeout")
	}
	for _, event := range collected {
		bgp := plugin14Map(event["bgp"])
		if len(plugin14Map(bgp["update"])) == 0 {
			return fmt.Errorf("update-rpki event missing update section: %v", event)
		}
		if _, exists := bgp["rpki"]; exists {
			fmt.Fprintln(os.Stderr, "WARNING: rpki section present despite no RTR (may be stale)")
		}
	}
	fmt.Fprintf(os.Stderr, "OK: %d update-rpki events with UPDATE data, graceful timeout\n", len(collected))
	return nil
}

func plugin14RPKIEventMulti(ctx context.Context, _ *sdk.Plugin, events <-chan plugin14Event) error {
	if ok := plugin14WaitEvent(ctx, events, 12*time.Second, func(event plugin14Event) bool {
		return plugin14RPKIEventHasPrefix(event, "10.0.1.0/24", "valid")
	}); !ok {
		return errors.New("no rpki event with valid state for prefix")
	}
	fmt.Fprintln(os.Stderr, "OK: rpki event has per-prefix validation states")
	return nil
}

func plugin14RPKIEventUnavailable(ctx context.Context, _ *sdk.Plugin, events <-chan plugin14Event) error {
	if ok := plugin14WaitEvent(ctx, events, 15*time.Second, func(event plugin14Event) bool {
		return plugin14RPKISection(event, true)["status"] == "unavailable"
	}); !ok {
		return errors.New("expected rpki=unavailable, not found")
	}
	fmt.Fprintln(os.Stderr, "OK: rpki event shows unavailable (empty cache)")
	return nil
}

func plugin14RPKIEventValid(ctx context.Context, _ *sdk.Plugin, events <-chan plugin14Event) error {
	if ok := plugin14WaitEvent(ctx, events, 15*time.Second, func(event plugin14Event) bool {
		return plugin14RPKIEventHasPrefix(event, "10.0.1.0/24", "valid")
	}); !ok {
		return errors.New("no rpki event with valid state for 10.0.1.0/24")
	}
	fmt.Fprintln(os.Stderr, "OK: rpki event has 10.0.1.0/24=valid")
	return nil
}

func plugin14RPKIGroupAction(ctx context.Context, plugin *sdk.Plugin) error {
	if err := plugin14WaitRPKIReady(ctx, plugin); err != nil {
		return err
	}
	if err := plugin14AssertRouteValidation(ctx, plugin, "10.0.1.0/24", 3, false, "group override"); err != nil {
		return err
	}
	_, statusData, err := plugin14DispatchMap(ctx, plugin, "show bgp rpki | status")
	if err != nil {
		return err
	}
	var selected map[string]any
	for _, value := range plugin14Maps(statusData["peer-actions"]) {
		row := plugin14Map(value)
		if row["peer"] == addrLoopback {
			selected = row
			break
		}
	}
	if selected == nil {
		return fmt.Errorf("peer-actions missing 127.0.0.1: %v", statusData["peer-actions"])
	}
	invalid := plugin14Map(selected["invalid"])
	if invalid["action"] != actionAccept || invalid["source"] != sourceGroup {
		return fmt.Errorf("peer 127.0.0.1 invalid action/source wrong (want accept/group): %v", invalid)
	}
	fmt.Fprintln(os.Stderr, "OK: Invalid route accepted via group inheritance; status source=group")
	return nil
}

func plugin14RPKIMaxlength(ctx context.Context, plugin *sdk.Plugin) error {
	if err := plugin14WaitRPKIReady(ctx, plugin); err != nil {
		return err
	}
	if err := plugin14AssertRouteValidation(ctx, plugin, "10.0.1.0/25", 3, true, "maxLength validation"); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: route 10.0.1.0/25 correctly rejected (exceeds maxLength /24)")
	return nil
}

func plugin14RPKIMultiPrefix(ctx context.Context, plugin *sdk.Plugin) error {
	if err := plugin14WaitRPKIReady(ctx, plugin); err != nil {
		return err
	}
	for _, route := range []struct {
		prefix     string
		state      int
		ineligible bool
	}{
		{"10.0.1.0/24", 1, false},
		{"10.0.2.0/24", 3, true},
		{"192.168.1.0/24", 2, false},
	} {
		if err := plugin14AssertRouteValidation(ctx, plugin, route.prefix, route.state, route.ineligible, "multi-prefix validation"); err != nil {
			return err
		}
	}
	fmt.Fprintln(os.Stderr, "OK: 2 routes accepted, 1 rejected (multi-prefix validation)")
	return nil
}
