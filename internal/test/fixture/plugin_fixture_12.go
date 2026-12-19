// Design: docs/architecture/bgp/filter-path-asn.md -- BGP prefix-filter chain and rule-order functional fixtures

package fixture

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

type p12Scenario = ObserverScenario

type p12Peer struct {
	name string
	addr string
}

func init() {
	Register("plugin/prefix-filter-chain-order", p12ObserveDriver("test-chain", p12PrefixChainOrder), StopsDaemon)
	Register("plugin/prefix-filter-rule-order", p12ObserveDriver("test-rule-order", p12PrefixRuleOrder), StopsDaemon)
	Register("plugin/prefix-filter-modify-partial", p12ObserveDriver("test-modify-partial", p12WaitRoutes(2)), StopsDaemon)
	Register("plugin/prefix-filter-plain", p12ObserveDriver("test-plain", p12WaitRoutes(1)), StopsDaemon)
	Register("plugin/prefix-filter-reject", p12ObserveDriver("test-prefix-reject", p12PrefixReject), StopsDaemon)
	Register("plugin/prefix-filter-shortform", p12ObserveDriver("test-shortform", p12WaitRoutes(1)), StopsDaemon)
	Register("plugin/prefix-warn-only-drops-nlri", p12ObserveDriver("prefix-drop-test", p12WarnOnlyDropsNLRI), StopsDaemon)
	Register("plugin/prefixsid-ebgp-discard-single-walk", p12SubscribedDriver("shutdown-after-up", []string{eventUpdate}, p12RouteServerReplay), StopsDaemon)
	Register("plugin/quiesce-barrier", p12ObserveDriver("quiesce-barrier", p12QuiesceBarrier), StopsDaemon)
	Register("plugin/rbac-web-config-deny", p12WebRBAC)
	Register("plugin/fsm-connected-events", p12SubscribedDriver("fsm-test", []string{"connected", "fsm"}, p12FSMConnectedEvents), StopsDaemon)
	Register("plugin/signal-event-json", p12SubscribedDriver("signal-json", []string{eventSignal}, p12SignalEventJSON), StopsDaemon)
	Register("plugin/signal-event-text", p12SubscribedDriver("signal-text", []string{eventSignal}, p12SignalEventText), StopsDaemon)
	Register("plugin/reactor-bus-subscribe", p12SubscribedDriver("bus-test", []string{eventState}, p12BusSubscribe), StopsDaemon)

	Register("plugin/redistribute-as112-announce", p12ObserveDriver("as112-announce-test", p12AS112Announce), StopsDaemon)
	Register("plugin/redistribute-as112-community", p12ObserveDriver("as112-community-test", p12AS112Single("request fakeas112 emit add asn 112 community nopeer")), StopsDaemon)
	Register("plugin/redistribute-as112-not-imported", p12ObserveDriver("as112-nocfg-test", p12RedistributeNotConfigured("fakeas112")), StopsDaemon)
	Register("plugin/redistribute-as112-origin-ebgp", p12ObserveDriver("as112-ebgp-test", p12AS112Single("request fakeas112 emit add asn 112")), StopsDaemon)
	Register("plugin/redistribute-as112-withdraw", p12ObserveDriver("as112-withdraw-test", p12AS112Withdraw), StopsDaemon)

	p12RegisterFilterFixtures()

	Register("plugin/redistribute-l2tp-announce", p12ObserveDriver("l2tp-announce-test", p12L2TPAnnounce), StopsDaemon)
	Register("plugin/redistribute-l2tp-multi-peer-nexthop", p12ObserveDriver("l2tp-nexthop-test", p12L2TPMultiPeer), StopsDaemon)
	Register("plugin/redistribute-l2tp-not-configured", p12ObserveDriver("l2tp-nocfg-test", p12RedistributeNotConfigured("fakel2tp")), StopsDaemon)
	Register("plugin/redistribute-l2tp-withdraw", p12ObserveDriver("l2tp-withdraw-test", p12L2TPWithdraw), StopsDaemon)
	Register("plugin/redistribute-bgp-to-ospf-no-plumbing", p12ObserveDriver("redist-no-plumbing-test", redistChainBGPSourceReachesConsumer), StopsDaemon)
	// One driver, two scenarios: the configs differ only by the `redistribute`
	// block, and both must put the peer's route in the Adj-RIB-In.
	Register("plugin/redistribute-block-does-not-gate-peer-routes", p12ObserveDriver("redist-blast-radius-test", redistChainPeerRouteReachesAdjRIBIn), StopsDaemon)
	Register("plugin/redistribute-explicit-attach-kept", p12ObserveDriver("redist-explicit-attach-test", redistChainOperatorStateGrantServes), StopsDaemon)
	Register("plugin/redistribute-late-consumer", p12ObserveDriver("redist-late-consumer-test", redistChainLateConsumer), StopsDaemon)
	Register("plugin/redistribute-chain-narrow-reload", p12ObserveDriver("redist-chain-narrow-test", redistChainNarrowReload), StopsDaemon)
	Register("plugin/redistribute-late-join-configadd", p12WaitForDaemonDriver("late-join-configadd-test", p12LateJoinConfigAdd), StopsDaemon)
	Register("plugin/redistribute-late-join-configadd-trigger", p12LateJoinTrigger)
	Register("plugin/relay-withdraw-nexthop-self", p12ObserveDriver("relay-nhself", p12RelayWithdraw(false)), StopsDaemon)
	Register("plugin/relay-withdraw-reflector", p12ObserveDriver("relay-rr", p12RelayWithdraw(true)), StopsDaemon)
	Register("plugin/reload-hello-interval", p12ObserveDriver("reload-hello-interval-test", p12ReloadL2TP("hello-interval", 45, 90)), StopsDaemon)
	Register("plugin/reload-hello-retries", p12ObserveDriver("reload-hello-retries-test", p12ReloadL2TP("hello-retries", 1, 4)), StopsDaemon)
	Register("plugin/reload-hello-interval-trigger", p12ReloadTrigger)
	Register("plugin/reload-hello-retries-trigger", p12ReloadTrigger)
}

func p12ObserveDriver(name string, scenario p12Scenario) Driver {
	return func(ctx context.Context, _ []string) error {
		return Observe(ctx, name, &sdk.Registration{}, scenario)
	}
}

// p12SubscribedDriver is the subscription-capable counterpart to Observe. It
// declares the requested events in Stage 1 Receives before its event loop
// starts.
func p12SubscribedDriver(name string, events []string, setup func(*sdk.Plugin) p12Scenario) Driver {
	return func(ctx context.Context, _ []string) error {
		declaration := &sdk.Registration{
			Receives: bgpReceiveDecls(events, nil),
		}
		if declared, err := answerQuery(mergeObserverSends(declaration)); declared {
			return err
		}
		plugin, err := newObserver(name)
		if err != nil {
			return fmt.Errorf("connect observer %s: %w", name, err)
		}
		defer plugin.Close() //nolint:errcheck // the run result carries transport failures

		scenario := setup(plugin)
		result := make(chan error, 1)
		plugin.OnAllPluginsReady(func() error {
			go func() {
				scenarioErr := invokeScenario(ctx, plugin, scenario)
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
			if scenarioErr != nil {
				return errorsJoinP12(scenarioErr, runErr)
			}
		default:
		}
		return runErr
	}
}

// p12WaitForDaemonDriver preserves observers that deliberately remain alive
// until the daemon reload/test harness shuts them down.
func p12WaitForDaemonDriver(name string, scenario p12Scenario) Driver {
	return func(ctx context.Context, _ []string) error {
		declaration := &sdk.Registration{}
		if declared, err := answerQuery(mergeObserverSends(declaration)); declared {
			return err
		}
		plugin, err := newObserver(name)
		if err != nil {
			return fmt.Errorf("connect observer %s: %w", name, err)
		}
		defer plugin.Close() //nolint:errcheck // fixture teardown, so a close failure changes no assertion

		bye := make(chan struct{})
		var once sync.Once
		plugin.OnBye(func(string) error { once.Do(func() { close(bye) }); return nil })
		result := make(chan error, 1)
		plugin.OnAllPluginsReady(func() error {
			go func() {
				if err := invokeScenario(ctx, plugin, scenario); err != nil {
					result <- err
					shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
					defer cancel()
					_, _, _ = plugin.DispatchCommand(shutdownCtx, "request shutdown")
					return
				}
				select {
				case <-ctx.Done():
					result <- nil
				case <-bye:
					result <- nil
				}
			}()
			return nil
		})
		runErr := runObserver(ctx, plugin, declaration)
		select {
		case scenarioErr := <-result:
			return errorsJoinP12(scenarioErr, runErr)
		default:
			return runErr
		}
	}
}

func errorsJoinP12(first, second error) error {
	if first == nil {
		return second
	}
	if second == nil {
		return first
	}
	return fmt.Errorf("%w; %w", first, second)
}

func p12DispatchObject(ctx context.Context, plugin *sdk.Plugin, command string) (string, map[string]any, error) {
	status, raw, err := plugin.DispatchCommand(ctx, command)
	if err != nil || len(raw) == 0 {
		return status, nil, err
	}
	for range 4 {
		var decoded any
		if err := json.Unmarshal(raw, &decoded); err != nil {
			return status, nil, fmt.Errorf("decode %q result: %w", command, err)
		}
		switch data := decoded.(type) {
		case map[string]any:
			return status, data, nil
		case []any:
			if len(data) == 1 {
				if object, ok := data[0].(map[string]any); ok {
					return status, object, nil
				}
			}
			return status, nil, fmt.Errorf("decode %q result: got %d rows, want one object", command, len(data))
		case string:
			if !json.Valid([]byte(data)) {
				return status, nil, fmt.Errorf("decode %q result: got text, want object", command)
			}
			raw = json.RawMessage(data)
		default:
			return status, nil, fmt.Errorf("decode %q result: got %T, want object", command, decoded)
		}
	}
	return status, nil, fmt.Errorf("decode %q result: remained JSON text after 4 layers", command)
}

func p12RequireDone(ctx context.Context, plugin *sdk.Plugin, command string) error {
	status, err := Dispatch(ctx, plugin, command, nil)
	if err != nil {
		return fmt.Errorf("%s: %w", command, err)
	}
	if status != statusDone {
		return fmt.Errorf("%s: status=%s", command, status)
	}
	return nil
}

func p12Number(value any) (int, bool) {
	switch number := value.(type) {
	case float64:
		integer := int(number)
		return integer, float64(integer) == number
	case json.Number:
		integer, err := number.Int64()
		if err != nil || int64(int(integer)) != integer {
			return 0, false
		}
		return int(integer), true
	case int:
		return number, true
	case int64:
		if int64(int(number)) != number {
			return 0, false
		}
		return int(number), true
	default:
		return 0, false
	}
}
func p12FindField(value any, key string) (any, bool) {
	switch data := value.(type) {
	case map[string]any:
		if field, found := data[key]; found {
			return field, true
		}
		for _, child := range data {
			if field, found := p12FindField(child, key); found {
				return field, true
			}
		}
	case []any:
		for _, child := range data {
			if field, found := p12FindField(child, key); found {
				return field, true
			}
		}
	}
	return nil, false
}

func p12NumberAtLeast(value any, minimum int) bool {
	number, ok := p12Number(value)
	return ok && number >= minimum
}

func p12PeerRows(ctx context.Context, plugin *sdk.Plugin, selector string) map[string]any {
	// `show bgp peer` answers the peer rows themselves, a list, which the
	// piped form carries in its data/pipe envelope, and every row carries the
	// detail fields.
	status, value, err := dispatchValue(ctx, plugin, "show bgp peer | limit name "+selector)
	if err != nil || status != statusDone {
		return nil
	}
	list, err := bgpPeerRowsOf(value)
	if err != nil {
		return nil
	}
	rows := make(map[string]any, len(list))
	for _, row := range list {
		if addr, ok := row[fieldAddress].(string); ok && addr != "" {
			rows[addr] = row
		}
	}
	return rows
}

func p12PeerField(ctx context.Context, plugin *sdk.Plugin, selector, address, field string) any {
	row, _ := p12PeerRows(ctx, plugin, selector)[address].(map[string]any)
	return row[field]
}

func p12PeerCounter(ctx context.Context, plugin *sdk.Plugin, selector, field string) (int, bool) {
	rows := p12PeerRows(ctx, plugin, selector)
	if len(rows) == 0 {
		return 0, false
	}
	total := 0
	for _, raw := range rows {
		row, ok := raw.(map[string]any)
		if !ok {
			return 0, false
		}
		number, ok := p12Number(row[field])
		if !ok {
			return 0, false
		}
		total += number
	}
	return total, true
}

// p12PeerCounterAttempts bounds the wait for a peer counter to reach its minimum.
const p12PeerCounterAttempts = 40

func p12WaitPeerCounter(ctx context.Context, plugin *sdk.Plugin, selector, field string, minimum int) bool {
	return Poll(ctx, p12PeerCounterAttempts, 250*time.Millisecond, func() bool {
		total, ok := p12PeerCounter(ctx, plugin, selector, field)
		return ok && total >= minimum
	})
}

func p12WaitPeerField(ctx context.Context, plugin *sdk.Plugin, peer p12Peer, field string, predicate func(any) bool, what string) error {
	if Poll(ctx, 100, 200*time.Millisecond, func() bool {
		return predicate(p12PeerField(ctx, plugin, peer.name, peer.addr, field))
	}) {
		return nil
	}
	return fmt.Errorf("timeout waiting for %s", what)
}

func p12WaitAllPeerFields(ctx context.Context, plugin *sdk.Plugin, peers []p12Peer, field string, predicate func(p12Peer, any) bool, what string) error {
	if Poll(ctx, 100, 200*time.Millisecond, func() bool {
		for _, peer := range peers {
			if !predicate(peer, p12PeerField(ctx, plugin, peer.name, peer.addr, field)) {
				return false
			}
		}
		return true
	}) {
		return nil
	}
	return fmt.Errorf("timeout waiting for %s", what)
}

// The ze peer names the two-peer relay and route-server scenarios configure.
const (
	p12PeerSource = "source-peer"
	p12PeerDest   = "dest-peer"
)

// p12PeerWaitDelay is the pause between two reads of a peer's counters.
const p12PeerWaitDelay = 250 * time.Millisecond

// p12WaitPeersEOR waits until ze has sent its initial-sync End-of-RIB to every
// named peer, the point at which each session is Established and its initial
// sync is on the wire.
//
// Observe quiesces and stops ze as soon as a scenario returns, and `request
// quiesce` reports a peer whose TCP connect has not completed as settled
// (docs/architecture/api/commands.md, "What the barrier does NOT cover"). So a
// scenario whose .ci scripts a peer waits here before it ends.
// TestPluginObservers12WaitForTheScriptedPeer reads the peer names of each
// call, so pass them as string literals or package constants.
func p12WaitPeersEOR(ctx context.Context, plugin *sdk.Plugin, peers ...string) error {
	for _, peer := range peers {
		if !Poll(ctx, WaitAttempts(80, p12PeerWaitDelay, 80), p12PeerWaitDelay, func() bool {
			sent, ok := p12PeerCounter(ctx, plugin, peer, "eor-sent")
			return ok && sent >= 1
		}) {
			return fmt.Errorf("%s initial-sync End-of-RIB never reached the wire", peer)
		}
	}
	return nil
}

// p12UpdatesSentMark is one peer's updates-sent counter at one point of a
// scenario, so a later read can tell the UPDATEs ze sent after it.
type p12UpdatesSentMark struct {
	peer    string
	updates int
}

// p12MarkUpdatesSent reads every named peer's updates-sent counter.
func p12MarkUpdatesSent(ctx context.Context, plugin *sdk.Plugin, peers ...string) ([]p12UpdatesSentMark, error) {
	marks := make([]p12UpdatesSentMark, 0, len(peers))
	for _, peer := range peers {
		updates, ok := p12PeerCounter(ctx, plugin, peer, "updates-sent")
		if !ok {
			return nil, fmt.Errorf("%s updates-sent could not be read", peer)
		}
		marks = append(marks, p12UpdatesSentMark{peer: peer, updates: updates})
	}
	return marks, nil
}

// p12EmitOnWire runs command and returns once ze has put at least one more
// UPDATE on every named peer's wire than it had before the command.
func p12EmitOnWire(ctx context.Context, plugin *sdk.Plugin, command string, peers ...string) error {
	marks, err := p12MarkUpdatesSent(ctx, plugin, peers...)
	if err != nil {
		return err
	}
	if err := p12RequireDone(ctx, plugin, command); err != nil {
		return err
	}
	for _, mark := range marks {
		minimum := mark.updates + 1
		if !Poll(ctx, WaitAttempts(80, p12PeerWaitDelay, 80), p12PeerWaitDelay, func() bool {
			updates, ok := p12PeerCounter(ctx, plugin, mark.peer, "updates-sent")
			return ok && updates >= minimum
		}) {
			return fmt.Errorf("%q put no UPDATE on %s's wire (updates-sent stayed at %d)", command, mark.peer, mark.updates)
		}
	}
	return nil
}

func p12RouteTotal(ctx context.Context, plugin *sdk.Plugin) (int, bool) {
	status, data, err := p12DispatchObject(ctx, plugin, "show rib | limit protocol bgp | adj-rib-in | status")
	if err != nil || status != statusDone {
		return 0, false
	}
	value, exists := p12FindField(data, "total-routes")
	if !exists {
		return 0, false
	}
	return p12Number(value)
}

func p12Quiesce(ctx context.Context, plugin *sdk.Plugin) error {
	err := p12RequireDone(ctx, plugin, "request quiesce")
	return err
}

func p12BusSubscribe(plugin *sdk.Plugin) p12Scenario {
	peerUp := make(chan struct{}, 1)
	plugin.OnEvent(func(event string) error {
		var decoded map[string]any
		if json.Unmarshal([]byte(event), &decoded) != nil {
			return nil //nolint:nilerr // a malformed event is skipped, and failing the handler would end the session
		}
		bgp, _ := decoded["bgp"].(map[string]any)
		message, _ := bgp["message"].(map[string]any)
		if message["type"] == eventState && bgp["state"] == "up" {
			select {
			case peerUp <- struct{}{}:
			default:
			}
		}
		return nil
	})

	return func(ctx context.Context, plugin *sdk.Plugin) error {
		timer := time.NewTimer(10 * time.Second)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			return fmt.Errorf("no bgp state=up event delivered to the subscribed plugin")
		case <-peerUp:
			fmt.Fprintln(os.Stderr, "OK: Bus lifecycle — peer-up state event delivered")
		}
		if !p12WaitPeerCounter(ctx, plugin, "*", "eor-sent", 1) {
			return fmt.Errorf("ze never put the initial-sync end-of-rib on the wire")
		}
		return nil
	}
}
