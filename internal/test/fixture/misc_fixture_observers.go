package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func init() {
	Register("encode/watchdog-encode", observeDriver("service-watchdog", watchdogScenario), StopsDaemon)
	Register("managed/config-push-transactional-observer", managedRejectObserver)
	Register("parse/healthcheck-parse", idleDriver)
	Register("reload/mgmt-guard-reload-auth-rebuild", reloadRESTObserver("mgmt-auth-rebuild-test", reloadRESTAuthRebuild), StopsDaemon)
	Register("reload/mgmt-guard-reload-refuses-unauth", reloadRESTObserver("mgmt-refuses-unauth-test", reloadRESTRefusesUnauth), StopsDaemon)
	Register("reload/mgmt-guard-reload-unbuilt-transport", reloadRESTObserver("mgmt-unbuilt-transport-test", reloadRESTUnbuiltTransport), StopsDaemon)
	Register("reload/reload-import-policy-applies", observeDriver("reload-policy-applies", reloadPolicyScenario), StopsDaemon)
	Register("reload/reload-prefix-updated-clears-stale", observeDriver("prefix-stale-reload", reloadPrefixScenario), StopsDaemon)
	Register("reload/signal-quit", observeDriver("quit-test", signalQuitScenario), StopsDaemon)
	Register("runner/json-assertion-survives-sink-peer", observeDriver("sink-json", sinkJSONScenario), StopsDaemon)
	Register("vpp/vpp-fib-route-lookup-observer", observeDriver("lookup-test", vppLookupScenario), StopsDaemon)
}

func observeDriver(pluginName string, scenario ObserverScenario) Driver {
	return func(ctx context.Context, args []string) error {
		if len(args) != 0 {
			return fmt.Errorf("%s takes no arguments", pluginName)
		}
		return Observe(ctx, pluginName, &sdk.Registration{}, scenario)
	}
}

func idleDriver(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("healthcheck fixture takes no arguments")
	}
	<-ctx.Done()
	return nil
}

// dispatchJSON runs command and decodes its answer as whatever JSON value it
// is: an object, an array, or a structured answer carried as a JSON string.
func dispatchJSON(ctx context.Context, plugin *sdk.Plugin, command string) (string, any, error) {
	status, raw, err := plugin.DispatchCommand(ctx, command)
	if err != nil {
		return status, nil, err
	}
	var value any
	if len(raw) != 0 {
		if err := json.Unmarshal(raw, &value); err != nil {
			return status, nil, fmt.Errorf("decode %q: %w", command, err)
		}
		if encoded, ok := value.(string); ok && encoded != "" {
			if err := json.Unmarshal([]byte(encoded), &value); err != nil {
				return status, nil, fmt.Errorf("decode structured answer for %q: %w", command, err)
			}
		}
	}
	return status, value, nil
}

// dispatchMap runs command and answers its decoded answer, which MUST be a
// JSON object.
func dispatchMap(ctx context.Context, plugin *sdk.Plugin, command string) (string, map[string]any, error) {
	status, value, err := dispatchJSON(ctx, plugin, command)
	if err != nil {
		return status, nil, err
	}
	object, ok := value.(map[string]any)
	if !ok {
		return status, nil, fmt.Errorf("decode %q: answer is %T, want object", command, value)
	}
	return status, object, nil
}

func peerDetail(ctx context.Context, plugin *sdk.Plugin, selector string) (map[string]any, error) {
	status, value, err := dispatchMap(ctx, plugin, "show bgp | limit peer "+selector+" | extensive")
	if err != nil {
		return nil, err
	}
	if status != statusDone {
		return nil, fmt.Errorf("show bgp | limit peer %s | extensive status=%s", selector, status)
	}
	peers, ok := value["peers"].([]any)
	if !ok {
		return nil, fmt.Errorf("show bgp | limit peer %s | extensive has no peers array", selector)
	}
	var first map[string]any
	for _, raw := range peers {
		peer, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if peer[fieldAddress] == selector {
			return peer, nil
		}
		if peer[fieldPeer] == selector {
			return peer, nil
		}
		if first == nil {
			first = peer
		}
	}
	if first != nil {
		return first, nil
	}
	return nil, fmt.Errorf("show bgp | limit peer %s | extensive returned no peer", selector)
}

func peerCounter(ctx context.Context, plugin *sdk.Plugin, selector, counter string) int64 {
	peer, err := peerDetail(ctx, plugin, selector)
	if err != nil {
		return -1
	}
	value, ok := peer[counter].(float64)
	if !ok {
		return -1
	}
	return int64(value)
}

// waitPeerEORSent polls until the peers matching selector have sent at least
// one End-of-RIB marker.
func waitPeerEORSent(ctx context.Context, plugin *sdk.Plugin, selector string, attempts int) bool {
	return Poll(ctx, attempts, 100*time.Millisecond, func() bool {
		return peerCounter(ctx, plugin, selector, "eor-sent") >= 1
	})
}

func quiesce(ctx context.Context, plugin *sdk.Plugin) error {
	status, err := Dispatch(ctx, plugin, "request quiesce", nil)
	if err != nil {
		return err
	}
	if status != statusDone {
		return fmt.Errorf("request quiesce status=%s", status)
	}
	return nil
}

func watchdogScenario(ctx context.Context, plugin *sdk.Plugin) error {
	if !waitPeerEORSent(ctx, plugin, "*", 100) {
		return errors.New("initial-sync EOR never reached the wire")
	}
	for range 3 {
		for _, command := range []string{cmdWatchdogAnnounceDNSR, cmdWatchdogWithdrawDNSR} {
			status, err := Dispatch(ctx, plugin, command, nil)
			if err != nil || status != statusDone {
				return fmt.Errorf("%s status=%s: %w", command, status, err)
			}
			if err := quiesce(ctx, plugin); err != nil {
				return err
			}
		}
	}
	return nil
}

type reloadRESTMode int

const (
	reloadRESTAuthRebuild reloadRESTMode = iota
	reloadRESTRefusesUnauth
	reloadRESTUnbuiltTransport
)

func reloadRESTObserver(pluginName string, mode reloadRESTMode) Driver {
	return func(ctx context.Context, args []string) error {
		if len(args) != 1 {
			return errors.New("reload REST observer requires the REST port")
		}
		port, err := strconv.Atoi(args[0])
		if err != nil {
			return fmt.Errorf("REST port: %w", err)
		}
		return Observe(ctx, pluginName, &sdk.Registration{}, func(ctx context.Context, plugin *sdk.Plugin) error {
			return runReloadRESTScenario(ctx, plugin, mode, port)
		})
	}
}

func restStatus(ctx context.Context, port int, token string) int {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/api/v1/commands", port), http.NoBody)
	if err != nil {
		return 0
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	client := &http.Client{Timeout: 3 * time.Second}
	response, err := client.Do(req)
	if err != nil {
		return 0
	}
	defer response.Body.Close() //nolint:errcheck // status is the assertion
	return response.StatusCode
}

// reloadGeneration answers the reload generation `show system reload | status`
// reports, or -1 when it reports none. A caller that must say why reads
// reloadGenerationAnswer instead.
func reloadGeneration(ctx context.Context, plugin *sdk.Plugin) int64 {
	generation, _ := reloadGenerationAnswer(ctx, plugin)
	return generation
}

// reloadGenerationAnswer answers the reload generation, or -1 with the reason
// the read gave none: the dispatch error, the status, or the answer that held
// no generation. A failure message that names only "no generation" leaves the
// next reader unable to tell a refused dispatch from a wrong answer.
func reloadGenerationAnswer(ctx context.Context, plugin *sdk.Plugin) (int64, string) {
	status, value, err := dispatchMap(ctx, plugin, "show system reload | status")
	if err != nil {
		return -1, "dispatch error: " + err.Error()
	}
	if status != statusDone {
		return -1, "status " + status
	}
	generation, ok := value["generation"].(float64)
	if !ok {
		return -1, fmt.Sprint("answer has no numeric generation: ", value)
	}
	return int64(generation), ""
}

func runReloadRESTScenario(ctx context.Context, plugin *sdk.Plugin, mode reloadRESTMode, port int) error {
	if !waitPeerEORSent(ctx, plugin, "peer1", WaitAttempts(100, 100*time.Millisecond, 80)) {
		return errors.New("peer1 initial-sync EOR never reached the wire")
	}
	bootToken := ""
	initialStatus := http.StatusOK
	if mode != reloadRESTAuthRebuild {
		bootToken = "boot-token"
		initialStatus = http.StatusOK
	}
	if !Poll(ctx, 60, 250*time.Millisecond, func() bool { return restStatus(ctx, port, bootToken) == initialStatus }) {
		return fmt.Errorf("before SIGHUP: REST never answered as expected: status=%d", restStatus(ctx, port, bootToken))
	}
	if mode != reloadRESTAuthRebuild && restStatus(ctx, port, "") != http.StatusUnauthorized {
		return fmt.Errorf("before SIGHUP: unauthenticated read status=%d, want 401", restStatus(ctx, port, ""))
	}
	baseline := int64(-1)
	if !Poll(ctx, 40, 100*time.Millisecond, func() bool {
		baseline = reloadGeneration(ctx, plugin)
		return baseline >= 0
	}) {
		return errors.New("before SIGHUP: show system reload | status returned no generation")
	}
	if err := os.WriteFile("observer.initial-ok", []byte("ok"), 0o600); err != nil {
		return err
	}
	if !Poll(ctx, 100, 100*time.Millisecond, func() bool {
		_, err := os.Stat("reload.done")
		return err == nil
	}) {
		return errors.New("reload trigger never created reload.done")
	}
	generation := int64(-1)
	if !Poll(ctx, 150, 100*time.Millisecond, func() bool {
		generation = reloadGeneration(ctx, plugin)
		return generation > baseline
	}) {
		return fmt.Errorf("reload generation never advanced past %d: got %d", baseline, generation)
	}
	switch mode {
	case reloadRESTAuthRebuild:
		if status := restStatus(ctx, port, ""); status != http.StatusUnauthorized {
			return fmt.Errorf("after SIGHUP: unauthenticated read status=%d, want 401", status)
		}
		if status := restStatus(ctx, port, "reload-secret"); status != http.StatusOK {
			return fmt.Errorf("after SIGHUP: reloaded token status=%d, want 200", status)
		}
	case reloadRESTRefusesUnauth:
		if status := restStatus(ctx, port, ""); status != http.StatusUnauthorized {
			return fmt.Errorf("after refused SIGHUP: unauthenticated read status=%d, want 401", status)
		}
		if status := restStatus(ctx, port, "boot-token"); status != http.StatusOK {
			return fmt.Errorf("after refused SIGHUP: boot token status=%d, want 200", status)
		}
	case reloadRESTUnbuiltTransport:
		if status := restStatus(ctx, port, ""); status != http.StatusOK {
			return fmt.Errorf("after SIGHUP: unauthenticated read status=%d, want 200", status)
		}
	default:
		panic("BUG: unknown REST reload fixture mode")
	}
	return nil
}

func reloadPolicyScenario(ctx context.Context, plugin *sdk.Plugin) error {
	if !waitPeerEORSent(ctx, plugin, "peer1", WaitAttempts(100, 100*time.Millisecond, 80)) {
		return errors.New("peer1 initial-sync EOR never reached the wire")
	}
	const update = "FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF002F02000000144001010040020602010000FDE940030401010101180A0000"
	var policy string
	if !Poll(ctx, 50, 200*time.Millisecond, func() bool {
		peer, err := peerDetail(ctx, plugin, "peer1")
		if err != nil {
			return false
		}
		raw, _ := json.Marshal(peer["import-policy"])
		policy = string(raw)
		return strings.Contains(policy, "DENY")
	}) {
		return fmt.Errorf("reloaded import chain never reached running peer: %s", policy)
	}
	peer, err := peerDetail(ctx, plugin, "peer1")
	if err != nil {
		return err
	}
	if peer[fieldPeerState] != stateEstablished {
		return fmt.Errorf("session must survive import-policy edit, peer-state=%v", peer[fieldPeerState])
	}
	// evaluate answers the dry-run's action and resulting text for the route.
	evaluate := func(selector string) (action, textAfter string, err error) {
		status, value, err := dispatchMap(ctx, plugin, "show policy test import update "+update+" | limit peer "+selector)
		if err != nil {
			return "", "", fmt.Errorf("policy test %s: %w", selector, err)
		}
		if status != statusDone {
			return "", "", fmt.Errorf("policy test %s status=%s", selector, status)
		}
		action, _ = value["action"].(string)
		textAfter, _ = value["text-after"].(string)
		return action, textAfter, nil
	}
	control, _, err := evaluate("control-peer")
	if err != nil {
		return err
	}
	if control != actionAccept {
		return fmt.Errorf("unedited ALLOW chain must accept, got %q", control)
	}
	// An import denial that is not a teardown shows what the session delivers:
	// the withdrawal of the route the peer sent before (dryRunImportDenial).
	after, textAfter, err := evaluate("peer1")
	if err != nil {
		return err
	}
	if after != actionWithdraw {
		return fmt.Errorf("DENY chain must withdraw after reload, got %q", after)
	}
	if textAfter != "nlri del 10.0.0.0/24" {
		return fmt.Errorf("DENY chain must withdraw 10.0.0.0/24 after reload, got text-after %q", textAfter)
	}
	fmt.Fprintln(os.Stderr, "OK: the edited chain withdraws the route the unedited chain accepts")
	return nil
}

func staleWarning(ctx context.Context, plugin *sdk.Plugin) bool {
	status, value, err := dispatchMap(ctx, plugin, "show warnings")
	if err != nil || status != statusDone {
		return false
	}
	warnings, _ := value["warnings"].([]any)
	for _, raw := range warnings {
		warning, _ := raw.(map[string]any)
		if warning["source"] == namespaceBGP && warning["code"] == "doctor-bgp-prefix-stale" {
			return true
		}
	}
	return false
}

func reloadPrefixScenario(ctx context.Context, plugin *sdk.Plugin) error {
	if !waitPeerEORSent(ctx, plugin, "peer1", WaitAttempts(100, 100*time.Millisecond, 80)) {
		return errors.New("peer1 initial-sync EOR never reached the wire")
	}
	if !Poll(ctx, 100, 100*time.Millisecond, func() bool { return staleWarning(ctx, plugin) }) {
		return errors.New("timed out waiting for the doctor-bgp-prefix-stale warning to be raised")
	}
	if err := os.WriteFile("saw-stale", []byte("1"), 0o600); err != nil {
		return err
	}
	if !Poll(ctx, 150, 100*time.Millisecond, func() bool { return !staleWarning(ctx, plugin) }) {
		return errors.New("timed out waiting for the doctor-bgp-prefix-stale warning to clear after reload")
	}
	fmt.Fprintln(os.Stderr, "OK: refreshed prefix dates cleared the stale warning")
	return nil
}

func signalQuitScenario(ctx context.Context, plugin *sdk.Plugin) error {
	if !waitPeerEORSent(ctx, plugin, "peer1", 40) {
		return errors.New("initial-sync EOR never reached the wire")
	}
	status, err := Dispatch(ctx, plugin, "request halt", nil)
	if err != nil {
		return err
	}
	if status != statusDone {
		return fmt.Errorf("quit status=%s", status)
	}
	fmt.Fprintln(os.Stderr, "OK: daemon quit dispatched")
	return nil
}

func sinkJSONScenario(ctx context.Context, plugin *sdk.Plugin) error {
	if !waitPeerEORSent(ctx, plugin, "*", 100) {
		return errors.New("peer never reported eor-sent")
	}
	fmt.Fprintln(os.Stderr, "OK: eor-sent observed")
	return nil
}

func vppLookupScenario(ctx context.Context, plugin *sdk.Plugin) error {
	var value map[string]any
	var status string
	var err error
	if !Poll(ctx, 40, 100*time.Millisecond, func() bool {
		status, value, err = dispatchMap(ctx, plugin, "show route lookup 10.20.0.1")
		return err == nil && status == statusDone
	}) {
		return fmt.Errorf("route lookup status=%s: %w", status, err)
	}
	if value["prefix"] != prefixTenTwenty || value["destination"] != "10.20.0.1" {
		return fmt.Errorf("route lookup returned prefix=%v destination=%v", value["prefix"], value["destination"])
	}
	fmt.Fprintf(os.Stderr, "OK: route lookup returned prefix=%v dest=%v proto=%v\n", value["prefix"], value["destination"], value["protocol"])
	return nil
}

func managedRejectObserver(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("managed reject observer takes no arguments")
	}
	declaration := &sdk.Registration{WantsConfig: []string{namespaceBGP}}
	if declared, err := answerQuery(mergeObserverSends(declaration)); declared {
		return err
	}
	plugin, err := newObserver("managed-reject-plugin")
	if err != nil {
		return err
	}
	defer plugin.Close() //nolint:errcheck // Run carries transport errors
	plugin.OnConfigVerify(func(sections []sdk.ConfigSection) error {
		for _, section := range sections {
			if section.Root == namespaceBGP && strings.Contains(section.Data, "2.2.2.2") {
				fmt.Fprintln(os.Stderr, "OK: rejecting managed candidate router-id 2.2.2.2")
				return errors.New("reject router-id 2.2.2.2")
			}
		}
		return nil
	})
	if err := declareObserverAppliesNothing(plugin); err != nil {
		return err
	}
	return runObserver(ctx, plugin, declaration)
}
