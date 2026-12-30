// Design: docs/architecture/isis/isis-4-component-config.md -- IS-IS routing functional fixtures

package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func init() {
	Register("isis/isis-ipv6", routingObserver("isis-ipv6", isisIPv6Scenario), StopsDaemon)
	Register("isis/isis-route-install", routingObserver("isis-route", isisRouteScenario), StopsDaemon)
	Register("isis/isis-show", routingObserver("isis-show", isisShowScenario), StopsDaemon)
	Register("isis/isis-redist-no-bgp", routingObserver("isis-redist-no-bgp", isisRedistNoBGPScenario), StopsDaemon)
	Register("isis/isis-export-chain", routingObserver("isis-export-chain", isisExportChainScenario), StopsDaemon)
	Register("ldp/ldp-convergence", routingObserver("ldp-converge", ldpConvergenceScenario), StopsDaemon)
	Register("ldp/ldp-reload", routingObserver("ldp-reload", ldpReloadScenario), StopsDaemon)
	Register("ldp/ldp-session", routingObserver("ldp-show", ldpSessionScenario), StopsDaemon)
	Register("ospf/ospf-instance-demux", routingObserver("ospf-instance-demux", ospfInstanceDemuxScenario), StopsDaemon)
	Register("ospf/ospf-instance-teardown", routingObserver("ospf-instance-teardown", ospfInstanceTeardownScenario), StopsDaemon)
	Register("ospf/ospf-inter-area-cli", routingObserver("ospf-inter-area-cli", ospfInterAreaScenario), StopsDaemon)
	Register("ospf/ospf-interface-runtime", routingObserver("ospf-runtime", ospfInterfaceRuntimeScenario), StopsDaemon)
	Register("ospf/ospf-ldp-sync-broadcast", routingObserver("ospf-ldp-sync-broadcast", ospfLDPSyncBroadcastScenario), StopsDaemon)
	Register("ospf/ospf-ldp-sync-down", routingObserver("ospf-ldp-sync-down", ospfLDPSyncDownScenario), StopsDaemon)
	Register("ospf/ospf-ldp-sync-restore", routingObserver("ospf-ldp-sync-restore", ospfLDPSyncRestoreScenario), StopsDaemon)
	Register("ospf/ospf-ldp-sync-show", routingObserver("ospf-ldp-sync-show", ospfLDPSyncShowScenario), StopsDaemon)
	Register("ospf/ospf-multiaf-reconcile", routingObserver("ospf-multiaf-reconcile", ospfMultiAFReconcileScenario), StopsDaemon)
	Register("ospf/ospf-multiaf-show", routingObserver("ospf-multiaf-show", ospfMultiAFShowScenario), StopsDaemon)
	Register("ospf/ospf-multiaf-views", routingObserver("ospf-multiaf-views", ospfMultiAFViewsScenario), StopsDaemon)
	Register("plugin/redistribute-chain-static-ospf", routingObserver("redistribute-chain-static-ospf", ospfRedistChainStaticScenario), StopsDaemon)
	Register("ospf/ospf-multiaf-v4-route", routingObserver("ospf-multiaf-v4-route", ospfMultiAFV4RouteScenario), StopsDaemon)
	Register("ospf/ospf-multiaf", routingObserver("ospf-multiaf", ospfMultiAFScenario), StopsDaemon)
	Register("ospf/ospf-nbma", routingObserver("ospf-nbma", ospfNBMAScenario), StopsDaemon)
	Register("ospf/ospf-ptmp", routingObserver("ospf-ptmp", ospfPTMPScenario), StopsDaemon)
	Register("ospf/ospf-route-daemon", routingObserver("ospf-route", ospfRouteScenario), StopsDaemon)
	Register("ospf/ospf-show", routingObserver("ospf-show", ospfShowScenario), StopsDaemon)
	Register("ospfv3/ospfv3-nbma", routingObserver("ospfv3-nbma", ospfv3NBMAScenario), StopsDaemon)
	Register("ospfv3/ospfv3-ptmp", routingObserver("ospfv3-ptmp", ospfv3PTMPScenario), StopsDaemon)
	Register("ospfv3/ospfv3-vlink", routingObserver("ospfv3-vlink", ospfv3VLinkScenario), StopsDaemon)
	Register("rsvpte/rsvpte-bandwidth", routingObserver("rsvpte-bw", rsvpteBandwidthScenario), StopsDaemon)
	Register("rsvpte/rsvpte-frr", routingObserver("rsvpte-frr", rsvpteFRRScenario), StopsDaemon)
	Register("rsvpte/rsvpte-lsp-setup", routingObserver("rsvpte-setup", rsvpteSetupScenario), StopsDaemon)
	Register("rsvpte/rsvpte-lsp-teardown", routingObserver("rsvpte-teardown", rsvpteTeardownScenario), StopsDaemon)
	Register("rsvpte/rsvpte-reroute", routingObserver("rsvpte-reroute", rsvpteRerouteScenario), StopsDaemon)
	Register("vrrp/vrrp-show", routingObserver("vrrp-show", vrrpShowScenario), StopsDaemon)
}

func routingObserver(name string, scenario ObserverScenario) Driver {
	return func(ctx context.Context, _ []string) error {
		return Observe(ctx, name, &sdk.Registration{}, scenario)
	}
}

func routingValue(ctx context.Context, plugin *sdk.Plugin, command string) (any, error) {
	var value any
	status, err := Dispatch(ctx, plugin, command, &value)
	if err != nil {
		return nil, fmt.Errorf("%s: status=%s: %w", command, status, err)
	}
	if status != statusDone {
		return nil, fmt.Errorf("%s: expected done, got status=%s data=%v", command, status, value)
	}
	return value, nil
}

// routingRefused dispatches a bare clear prefix and requires the daemon to
// refuse it with an answer that names the explicit all form. A clear that
// stops before its selector must never reach the all-effect (ai/rules/cli.md).
func routingRefused(ctx context.Context, plugin *sdk.Plugin, bare, whole string) error {
	var value any
	status, err := Dispatch(ctx, plugin, bare, &value)
	if err == nil {
		return fmt.Errorf("%s: expected a refusal naming %q, got status=%s data=%v", bare, whole, status, value)
	}
	if !strings.Contains(err.Error(), whole) {
		return fmt.Errorf("%s: the refusal does not name %q: %w", bare, whole, err)
	}
	return nil
}

// routingRows dispatches command and answers its JSON list as object rows. A
// null answer is refused like any other value that is not a list.
func routingRows(ctx context.Context, plugin *sdk.Plugin, command string) ([]map[string]any, error) {
	value, err := routingValue(ctx, plugin, command)
	if err != nil {
		return nil, err
	}
	return routingRowsOf(command, value)
}

// routingRowsOf answers value, the JSON answer of command, as object rows, and
// an error naming command when value is not a list of objects.
func routingRowsOf(command string, value any) ([]map[string]any, error) {
	values, ok := value.([]any)
	if !ok {
		return nil, fmt.Errorf("%s: expected JSON list, got %#v", command, value)
	}
	rows := make([]map[string]any, 0, len(values))
	for _, value := range values {
		row, ok := value.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("%s: expected object row, got %#v", command, value)
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// Named JSON object envelope keys returned by Stage 4 OSPF and IS-IS show handlers
// over plugin.DispatchCommand (without a `| json` pipe that runs unwrapSingleKeyArray).
const (
	envelopeKeyInterfaces    = "interfaces"
	envelopeKeyInstances     = "instances"
	envelopeKeyRoutes        = "routes"
	envelopeKeyNeighbors     = "neighbors"
	envelopeKeyLSPs          = "lsps"
	envelopeKeyDatabases     = "databases"
	envelopeKeyBorderRouters = "border-routers"
	envelopeKeyRuns          = "runs"
	envelopeKeyHostnames     = "hostnames"
	envelopeKeyEntries       = "entries"
)

func routingEnvelopeRows(ctx context.Context, plugin *sdk.Plugin, command, key string) ([]map[string]any, error) {
	object, err := routingObject(ctx, plugin, command)
	if err != nil {
		return nil, err
	}
	return routingObjectRows(object, command, key)
}

// ospfRIBCommand is OSPF's route table: the ospf provider of show rib, which
// answers the routes every OSPFv2 and OSPFv3 engine computed.
const ospfRIBCommand = "show rib ospf"

// ospfRIBRows answers the rows of a `show rib ospf` line, the routes OSPF's
// engines computed. It refuses a row the ospf provider does not write: one of
// another protocol, or one whose attributes name no OSPF version, so a row
// from elsewhere never passes as an OSPF route.
func ospfRIBRows(ctx context.Context, plugin *sdk.Plugin, command string) ([]map[string]any, error) {
	rows, err := routingEnvelopeRows(ctx, plugin, command, envelopeKeyRoutes)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if routingString(row, "protocol") != protocolOSPF {
			return nil, fmt.Errorf("%s: a row of protocol %#v, want ospf: %#v", command, row["protocol"], row)
		}
		attributes, ok := row["attributes"].(map[string]any)
		if !ok {
			return nil, fmt.Errorf("%s: a row with no attributes: %#v", command, row)
		}
		switch routingNumber(attributes, "version") {
		case 2, 3:
		default:
			return nil, fmt.Errorf("%s: a row whose attributes name OSPF version %#v, want 2 or 3: %#v", command, attributes["version"], row)
		}
	}
	return rows, nil
}

// isisRIBCounters are the counters only the isis provider of show rib puts in
// its routes envelope: the system RIB's own show rib answer carries neither.
var isisRIBCounters = []string{"routes-l1", "routes-l2"}

// isisRIBRows answers the rows of a `show rib isis` line, IS-IS's SPF result.
// An answer without the IS-IS counters did not come from the isis provider,
// so its rows say nothing about IS-IS and are refused.
func isisRIBRows(ctx context.Context, plugin *sdk.Plugin, command string) ([]map[string]any, error) {
	object, err := routingObject(ctx, plugin, command)
	if err != nil {
		return nil, err
	}
	for _, counter := range isisRIBCounters {
		if _, present := object[counter]; !present {
			return nil, fmt.Errorf("%s: missing the IS-IS counter %q, so the isis provider did not answer: %#v", command, counter, object)
		}
	}
	return routingObjectRows(object, command, envelopeKeyRoutes)
}

// routingObjectRows answers the object rows of the list object holds under key.
func routingObjectRows(object map[string]any, command, key string) ([]map[string]any, error) {
	raw, present := object[key]
	if !present {
		return nil, fmt.Errorf("%s: missing %q key in %#v", command, key, object)
	}
	values, ok := raw.([]any)
	if !ok {
		return nil, fmt.Errorf("%s: %q is not a JSON list: %#v", command, key, raw)
	}
	rows := make([]map[string]any, 0, len(values))
	for _, value := range values {
		row, ok := value.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("%s: expected object row in %q, got %#v", command, key, value)
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func routingOSPFDatabaseEnvelope(ctx context.Context, plugin *sdk.Plugin, command string) (map[string]any, error) {
	object, err := routingObject(ctx, plugin, command)
	if err != nil {
		return nil, err
	}
	for _, key := range []string{"areas", "as-external"} {
		raw, present := object[key]
		if !present {
			return nil, fmt.Errorf("%s: missing %q key in %#v", command, key, object)
		}
		if _, ok := raw.([]any); !ok {
			return nil, fmt.Errorf("%s: %q is not a JSON list: %#v", command, key, raw)
		}
	}
	return object, nil
}

func routingObject(ctx context.Context, plugin *sdk.Plugin, command string) (map[string]any, error) {
	value, err := routingValue(ctx, plugin, command)
	if err != nil {
		return nil, err
	}
	object, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s: expected JSON object, got %#v", command, value)
	}
	return object, nil
}

func routingString(row map[string]any, key string) string {
	value, _ := row[key].(string)
	return value
}

func routingNumber(row map[string]any, key string) float64 {
	value, _ := row[key].(float64)
	return value
}

func routingBool(row map[string]any, key string) bool {
	value, _ := row[key].(bool)
	return value
}

func isisIPv6Scenario(ctx context.Context, plugin *sdk.Plugin) error {
	const command = "show rib isis | limit family ipv6/unicast"
	routes, err := isisRIBRows(ctx, plugin, command)
	if err != nil {
		return err
	}
	if len(routes) != 0 {
		return fmt.Errorf("%s: expected empty list (no peer), got %#v", command, routes)
	}
	fmt.Fprintln(os.Stderr, "OK: IS-IS IPv6 route table empty with no adjacency (dual-stack SPF wired, no phantom routes)")
	return nil
}

func isisRouteScenario(ctx context.Context, plugin *sdk.Plugin) error {
	routes, err := isisRIBRows(ctx, plugin, cmdShowRIBISIS)
	if err != nil {
		return err
	}
	if len(routes) != 0 {
		return fmt.Errorf("%s: expected empty list (no peer), got %#v", cmdShowRIBISIS, routes)
	}
	fmt.Fprintln(os.Stderr, "OK: IS-IS route table empty with no adjacency (SPF wired, no phantom routes)")
	return nil
}

func isisShowScenario(ctx context.Context, plugin *sdk.Plugin) error {
	neighbors, err := routingEnvelopeRows(ctx, plugin, "show isis neighbor", envelopeKeyNeighbors)
	if err != nil {
		return err
	}
	if len(neighbors) != 0 {
		return fmt.Errorf("show isis neighbor: expected empty, got %#v", neighbors)
	}
	database, err := routingEnvelopeRows(ctx, plugin, "show isis database", envelopeKeyLSPs)
	if err != nil {
		return err
	}
	if len(database) == 0 {
		return fmt.Errorf("show isis database: expected the own LSP, got empty")
	}
	detail, err := routingEnvelopeRows(ctx, plugin, "show isis database | recursive", envelopeKeyLSPs)
	if err != nil {
		return err
	}
	if len(detail) == 0 {
		return fmt.Errorf("show isis database | recursive: expected rows, got empty")
	}
	if !routingRowsContainKey(database, "lsp-id") {
		return fmt.Errorf("show isis database: rows missing lsp-id: %#v", database)
	}
	if !routingRowsContainKey(detail, "tlvs") {
		return fmt.Errorf("show isis database | recursive: rows missing tlvs: %#v", detail)
	}
	lspID := regexp.MustCompile(`^[0-9a-f]{4}\.[0-9a-f]{4}\.[0-9a-f]{4}\.[0-9a-f]{2}-[0-9a-f]{2}$`)
	for _, view := range []struct {
		name string
		rows []map[string]any
	}{{"show isis database", database}, {"show isis database | recursive", detail}} {
		for _, row := range view.rows {
			own, present := row["own"]
			if !present {
				return fmt.Errorf("%s: row missing the own key: %#v", view.name, row)
			}
			if own != true {
				return fmt.Errorf("%s: this node's own LSP reported own != true: %#v", view.name, row["lsp-id"])
			}
			id, _ := row["lsp-id"].(string)
			if !lspID.MatchString(id) {
				return fmt.Errorf("%s: lsp-id carries more than the LSP ID: %#v", view.name, id)
			}
		}
	}
	if _, err := isisRIBRows(ctx, plugin, cmdShowRIBISIS); err != nil {
		return err
	}
	interfaces, err := routingEnvelopeRows(ctx, plugin, "show isis interface", envelopeKeyInterfaces)
	if err != nil {
		return err
	}
	if !routingAny(interfaces, func(row map[string]any) bool {
		return routingString(row, fieldName) == "lo" && routingBool(row, "passive")
	}) {
		return fmt.Errorf("show isis interface: passive lo not reported: %#v", interfaces)
	}
	hosts, err := routingEnvelopeRows(ctx, plugin, "show isis hostname", envelopeKeyHostnames)
	if err != nil {
		return err
	}
	if !routingAny(hosts, func(row map[string]any) bool { return routingString(row, "hostname") == "r1-isis" }) {
		return fmt.Errorf("show isis hostname: r1-isis mapping missing: %#v", hosts)
	}
	if _, err := routingEnvelopeRows(ctx, plugin, "show isis spf-log", envelopeKeyEntries); err != nil {
		return err
	}
	if err := routingRefused(ctx, plugin, "clear isis adjacency", "clear isis adjacency all"); err != nil {
		return err
	}
	for _, command := range []string{"clear isis adjacency all", "clear isis counters"} {
		if _, err := routingValue(ctx, plugin, command); err != nil {
			return err
		}
	}
	fmt.Fprintln(os.Stderr, "OK: show isis neighbor/database[ | recursive]/route/interface/hostname/spf-log + clear isis adjacency all/counters dispatched through the engine")
	return nil
}

func routingRowsContainKey(rows []map[string]any, key string) bool {
	for _, row := range rows {
		if _, ok := row[key]; ok {
			return true
		}
	}
	return false
}

func routingAny(rows []map[string]any, predicate func(map[string]any) bool) bool {
	return slices.ContainsFunc(rows, predicate)
}

func ldpConvergenceScenario(ctx context.Context, plugin *sdk.Plugin) error {
	neighbors, err := routingRows(ctx, plugin, "show ldp neighbor")
	if err != nil {
		return err
	}
	if len(neighbors) != 0 {
		return fmt.Errorf("show ldp neighbor: expected empty list (no peer), got %#v", neighbors)
	}
	fmt.Fprintln(os.Stderr, "OK: LDP converged to an empty neighbor table with no peer")
	return nil
}

func ldpReloadScenario(ctx context.Context, plugin *sdk.Plugin) error {
	bindings, err := routingRows(ctx, plugin, "show ldp binding")
	if err != nil {
		return err
	}
	for _, binding := range bindings {
		direction := routingString(binding, "direction")
		if direction != directionLocal && direction != directionRemote {
			return fmt.Errorf("show ldp binding: bad direction in %#v", binding)
		}
		if _, ok := binding["fec"]; !ok {
			return fmt.Errorf("show ldp binding: missing fec in %#v", binding)
		}
		if _, ok := binding["label"]; !ok {
			return fmt.Errorf("show ldp binding: missing label in %#v", binding)
		}
	}
	fmt.Fprintln(os.Stderr, "OK: LDP booted on the configured interface and answered show ldp binding")
	return nil
}

func ldpSessionScenario(ctx context.Context, plugin *sdk.Plugin) error {
	neighbors, err := routingRows(ctx, plugin, "show ldp neighbor")
	if err != nil {
		return err
	}
	if len(neighbors) != 0 {
		return fmt.Errorf("show ldp neighbor: expected empty list (no peer), got %#v", neighbors)
	}
	bindings, err := routingRows(ctx, plugin, "show ldp binding")
	if err != nil {
		return err
	}
	for _, binding := range bindings {
		direction := routingString(binding, "direction")
		if direction != directionLocal && direction != directionRemote {
			return fmt.Errorf("show ldp binding: bad direction in %#v", binding)
		}
	}
	fmt.Fprintln(os.Stderr, "OK: show ldp neighbor + binding dispatched through the LDP engine")
	return nil
}

func ospfInstanceDemuxScenario(ctx context.Context, plugin *sdk.Plugin) error {
	rows, err := routingEnvelopeRows(ctx, plugin, "show ospf instance", envelopeKeyInstances)
	if err != nil {
		return err
	}
	byID := make(map[int]map[string]any, len(rows))
	for _, row := range rows {
		byID[int(routingNumber(row, "instance-id"))] = row
	}
	for _, id := range []int{0, 5} {
		row, ok := byID[id]
		if !ok {
			return fmt.Errorf("show ospf instance missing Instance ID %d: %#v", id, byID)
		}
		if routingNumber(row, "interface-count") < 1 {
			return fmt.Errorf("instance %d must carry eth0: %#v", id, byID)
		}
		if routingString(row, "router-id") != addrPeerOne {
			return fmt.Errorf("router-id per instance = %#v", byID)
		}
	}
	fmt.Fprintln(os.Stderr, "OK: OSPF multi-instance demux OK")
	return nil
}

func ospfInstanceTeardownScenario(ctx context.Context, plugin *sdk.Plugin) error {
	rows, err := routingEnvelopeRows(ctx, plugin, "show ospf instance", envelopeKeyInstances)
	if err != nil {
		return err
	}
	ids := make([]int, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, int(routingNumber(row, "instance-id")))
	}
	slices.Sort(ids)
	if len(ids) != 1 || ids[0] != 0 {
		return fmt.Errorf("show ospf instance IDs = %#v, want exactly [0] (base only, no phantom instance)", ids)
	}
	fmt.Fprintln(os.Stderr, "OK: OSPF instance set tracks config OK")
	return nil
}

func ospfInterAreaScenario(ctx context.Context, plugin *sdk.Plugin) error {
	if _, err := routingEnvelopeRows(ctx, plugin, "show ospf border-routers", envelopeKeyBorderRouters); err != nil {
		return err
	}
	if _, err := ospfRIBRows(ctx, plugin, ospfRIBCommand); err != nil {
		return err
	}
	if err := waitOSPFSPFAreas(ctx, plugin, 2); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: OSPF inter-area CLI dispatch OK")
	return nil
}

// waitOSPFSPFAreas blocks until `show ospf spf` carries a row for at least areas
// areas, and says which way it ended.
//
// A row exists only where SPF has RUN: the snapshot is rendered from the
// computer's per-area state map, which a run fills for each area it walked
// (ospf/spf/computer.go, SPFSnapshot over Computer.state, written at the end of
// Run). The first run is armed by an LSDB change and fires a throttle delay
// later (DefaultSPFDelay is 50ms, and the back-off raises it), so an observer
// that starts with the daemon reads the table before it exists. Reading once
// asked the question about 250ms after startup and took the empty list for an
// answer.
func waitOSPFSPFAreas(ctx context.Context, plugin *sdk.Plugin, areas int) error {
	var rows []map[string]any
	var dispatchErr error
	if Poll(ctx, 40, 200*time.Millisecond, func() bool {
		rows, dispatchErr = routingEnvelopeRows(ctx, plugin, "show ospf spf", envelopeKeyRuns)
		return dispatchErr == nil && len(rows) >= areas
	}) {
		return nil
	}
	if dispatchErr != nil {
		return dispatchErr
	}
	return fmt.Errorf("show ospf spf: expected %d configured areas, got %#v", areas, rows)
}

func ospfInterfaceRuntimeScenario(ctx context.Context, plugin *sdk.Plugin) error {
	rows, err := routingEnvelopeRows(ctx, plugin, "show ospf interface", envelopeKeyInterfaces)
	if err != nil {
		return err
	}
	if err := requireOSPFInterface(rows, "lo0", "loopback", false, "loopback"); err != nil {
		return err
	}
	if err := requireOSPFInterface(rows, "passive0", "", true, "down"); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: OSPF runtime interface table includes passive and loopback rows")
	return nil
}

const fieldNetworkType = "network-type"

func requireOSPFInterface(rows []map[string]any, name, networkType string, passive bool, state string) error {
	for _, row := range rows {
		if routingString(row, fieldName) != name {
			continue
		}
		if networkType != "" && routingString(row, fieldNetworkType) != networkType {
			return fmt.Errorf("%s: network-type = %#v, want %q", name, row[fieldNetworkType], networkType)
		}
		if routingBool(row, "passive") != passive {
			return fmt.Errorf("%s: passive = %#v, want %t", name, row["passive"], passive)
		}
		if routingString(row, "state") != state {
			return fmt.Errorf("%s: state = %#v, want %q", name, row["state"], state)
		}
		return nil
	}
	return fmt.Errorf("show ospf interface: missing %q in %#v", name, rows)
}

// errLDPRowAbsent says the ldp-sync table carries no row for the interface.
var errLDPRowAbsent = errors.New("show ospf ldp-sync carries no row for " + ldpSyncIface)

func ospfLDPRow(ctx context.Context, plugin *sdk.Plugin) (map[string]any, error) {
	rows, err := routingEnvelopeRows(ctx, plugin, "show ospf ldp-sync", envelopeKeyInterfaces)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if routingString(row, "interface") == ldpSyncIface {
			return row, nil
		}
	}
	return nil, errLDPRowAbsent
}

// ldpSyncIface is the interface every LDP-sync fixture drives.
const ldpSyncIface = "eth0"

func emitLDPSession(ctx context.Context, plugin *sdk.Plugin, eventType string) error {
	event, err := json.Marshal(map[string]string{argInterface: ldpSyncIface, "session-state": "operational"})
	if err != nil {
		return err
	}
	_, err = plugin.EmitEvent(ctx, "ldp", eventType, "", "", string(event))
	return err
}

func waitOSPFLDPState(ctx context.Context, plugin *sdk.Plugin, state string) (map[string]any, error) {
	var row map[string]any
	var dispatchErr error
	if !Poll(ctx, 30, 200*time.Millisecond, func() bool {
		row, dispatchErr = ospfLDPRow(ctx, plugin)
		return dispatchErr == nil && routingString(row, "state") == state
	}) {
		if dispatchErr != nil && !errors.Is(dispatchErr, errLDPRowAbsent) {
			return nil, dispatchErr
		}
		return nil, fmt.Errorf("%s did not reach %s; last = %#v", ldpSyncIface, state, row)
	}
	return row, nil
}

func ospfLDPSyncBroadcastScenario(ctx context.Context, plugin *sdk.Plugin) error {
	row, err := ospfLDPRow(ctx, plugin)
	if err != nil && !errors.Is(err, errLDPRowAbsent) {
		return err
	}
	if routingString(row, "state") != stateNotSynchronized {
		return fmt.Errorf("initial broadcast eth0 = %#v, want not-synchronized", row)
	}
	if err := emitLDPSession(ctx, plugin, "session-up"); err != nil {
		return err
	}
	if _, err := waitOSPFLDPState(ctx, plugin, "synchronized"); err != nil {
		return fmt.Errorf("broadcast %w", err)
	}
	fmt.Fprintln(os.Stderr, "OK: broadcast ldp-sync interface driven to synchronized")
	return nil
}

func ospfLDPSyncDownScenario(ctx context.Context, plugin *sdk.Plugin) error {
	if _, err := waitOSPFLDPState(ctx, plugin, "not-synchronized"); err != nil {
		return err
	}
	if err := emitLDPSession(ctx, plugin, "session-up"); err != nil {
		return err
	}
	row, err := waitOSPFLDPState(ctx, plugin, "synchronized")
	if err != nil {
		return err
	}
	if routingNumber(row, "effective-metric") != 100 {
		return fmt.Errorf("synchronized effective-metric = %#v, want 100", row["effective-metric"])
	}
	if err := emitLDPSession(ctx, plugin, "session-down"); err != nil {
		return err
	}
	row, err = waitOSPFLDPState(ctx, plugin, "not-synchronized")
	if err != nil {
		return err
	}
	if routingNumber(row, "effective-metric") != 65535 {
		return fmt.Errorf("after session-down effective-metric = %#v, want 65535", row["effective-metric"])
	}
	fmt.Fprintln(os.Stderr, "OK: LDP session-down re-forces LSInfinity")
	return nil
}

func ospfLDPSyncRestoreScenario(ctx context.Context, plugin *sdk.Plugin) error {
	row, err := ospfLDPRow(ctx, plugin)
	if err != nil && !errors.Is(err, errLDPRowAbsent) {
		return err
	}
	if routingString(row, "state") != stateNotSynchronized {
		return fmt.Errorf("initial eth0 = %#v, want not-synchronized", row)
	}
	if err := emitLDPSession(ctx, plugin, "session-up"); err != nil {
		return err
	}
	timer := time.NewTimer(200 * time.Millisecond)
	select {
	case <-ctx.Done():
		timer.Stop()
		return ctx.Err()
	case <-timer.C:
	}
	row, err = ospfLDPRow(ctx, plugin)
	if err != nil && !errors.Is(err, errLDPRowAbsent) {
		return err
	}
	if routingString(row, "state") != "hold-down" {
		return fmt.Errorf("after session-up eth0 = %#v, want hold-down", row)
	}
	if routingNumber(row, "effective-metric") != 65535 {
		return fmt.Errorf("hold-down effective-metric = %#v, want 65535", row["effective-metric"])
	}
	row, err = waitOSPFLDPState(ctx, plugin, "synchronized")
	if err != nil {
		return err
	}
	if routingNumber(row, "effective-metric") != 100 {
		return fmt.Errorf("restored effective-metric = %#v, want configured 100", row["effective-metric"])
	}
	fmt.Fprintln(os.Stderr, "OK: LDP session-up + hold-down restores configured cost")
	return nil
}

func ospfLDPSyncShowScenario(ctx context.Context, plugin *sdk.Plugin) error {
	row, err := ospfLDPRow(ctx, plugin)
	if err != nil && !errors.Is(err, errLDPRowAbsent) {
		return err
	}
	if row == nil {
		return fmt.Errorf("show ospf ldp-sync: %s missing", ldpSyncIface)
	}
	if routingString(row, "state") != stateNotSynchronized {
		return fmt.Errorf("eth0 state = %#v, want not-synchronized", row["state"])
	}
	if routingNumber(row, "effective-metric") != 65535 {
		return fmt.Errorf("eth0 effective-metric = %#v, want 65535 (LSInfinity)", row["effective-metric"])
	}
	fmt.Fprintln(os.Stderr, "OK: show ospf ldp-sync reports not-synchronized/LSInfinity")
	return nil
}

func ospfMultiAFRows(ctx context.Context, plugin *sdk.Plugin) ([]map[string]any, error) {
	return routingEnvelopeRows(ctx, plugin, "show ospf ipv6", envelopeKeyInstances)
}

func ospfMultiAFReconcileScenario(ctx context.Context, plugin *sdk.Plugin) error {
	rows, err := ospfMultiAFRows(ctx, plugin)
	if err != nil {
		return err
	}
	afs := make(map[string]bool, len(rows))
	for _, row := range rows {
		afs[routingString(row, "address-family")] = true
	}
	if !afs["ipv6-unicast"] || !afs["ipv4-unicast"] {
		return fmt.Errorf("expected both AF engines up after configuring two AFs, got %#v", afs)
	}
	fmt.Fprintln(os.Stderr, "OK: added OSPFv3 address family engine is up")
	return nil
}

func ospfMultiAFShowScenario(ctx context.Context, plugin *sdk.Plugin) error {
	rows, err := ospfMultiAFRows(ctx, plugin)
	if err != nil {
		return err
	}
	byAF := make(map[string]map[string]any, len(rows))
	for _, row := range rows {
		byAF[routingString(row, "address-family")] = row
	}
	if row := byAF["ipv6-unicast"]; row == nil || routingNumber(row, "instance-id") != 0 {
		return fmt.Errorf("show ospf ipv6: missing ipv6-unicast at instance 0: %#v", rows)
	}
	if row := byAF["ipv4-unicast"]; row == nil || routingNumber(row, "instance-id") != 64 {
		return fmt.Errorf("show ospf ipv6: missing ipv4-unicast at instance 64: %#v", rows)
	}
	fmt.Fprintln(os.Stderr, "OK: show ospf ipv6 identifies both AF instances")
	return nil
}

// ospfMultiAFViewsIPv4Unicast is the RFC 5838 address family test/ospf/ospf-multiaf-views.ci
// runs beside IPv6 unicast, the one every narrowed view names.
const ospfMultiAFViewsIPv4Unicast = "ipv4-unicast"

// ospfMultiAFViewsInstances is the Instance ID of each address family
// test/ospf/ospf-multiaf-views.ci configures. A row naming any other family, or
// this family with another Instance ID, did not come from the engine it names.
var ospfMultiAFViewsInstances = map[string]float64{"ipv6-unicast": 0, ospfMultiAFViewsIPv4Unicast: 64}

// ospfMultiAFViewsRouterID is the router-id the .ci configures, so the
// advertising router of every LSA this router originated.
const ospfMultiAFViewsRouterID = "10.0.0.1"

// ospfMultiAFViewsScenario: spec-ospfv3-views-every-address-family AC-1, AC-2,
// AC-4, AC-5, AC-6, through the daemon command path an operator uses.
//
// The database answers one record per address family, so the narrowed and the
// whole answer are both judged on records. One router with no neighbor computes
// no route and forms no adjacency, so the route and neighbor rows are judged for
// their tags only: those two views prove the command reaches the plugin and the
// keyword narrows, and the unit tests prove the rows of a second family.
func ospfMultiAFViewsScenario(ctx context.Context, plugin *sdk.Plugin) error {
	if err := ospfMultiAFViewsDatabase(ctx, plugin); err != nil {
		return err
	}
	const narrowedDatabase = "show ospf ipv6 database | limit address-family ipv4-unicast"
	narrowed, err := routingEnvelopeRows(ctx, plugin, narrowedDatabase, envelopeKeyDatabases)
	if err != nil {
		return err
	}
	if err := ospfMultiAFViewsTagged(narrowedDatabase, narrowed, ospfMultiAFViewsIPv4Unicast); err != nil {
		return err
	}
	if len(narrowed) != 1 {
		return fmt.Errorf("%s: want the one ipv4-unicast record, got %#v", narrowedDatabase, narrowed)
	}
	for _, view := range []struct {
		command string
		key     string
	}{
		{"show ospf ipv6 neighbor", envelopeKeyNeighbors},
	} {
		rows, err := routingEnvelopeRows(ctx, plugin, view.command, view.key)
		if err != nil {
			return err
		}
		if err := ospfMultiAFViewsTagged(view.command, rows, ""); err != nil {
			return err
		}
		command := view.command + " | limit address-family ipv4-unicast"
		rows, err = routingEnvelopeRows(ctx, plugin, command, view.key)
		if err != nil {
			return err
		}
		if err := ospfMultiAFViewsTagged(command, rows, ospfMultiAFViewsIPv4Unicast); err != nil {
			return err
		}
	}
	// The routes of every OSPFv3 address family are rows of show rib ospf, each
	// naming its canonical family and its instance's Instance ID; | limit family
	// ipv4/unicast narrows them to the ipv4/unicast family.
	for _, view := range []struct{ command, only string }{
		{ospfRIBCommand, ""},
		{ospfRIBCommand + " | limit family " + ospfMultiAFRIBIPv4Unicast, ospfMultiAFRIBIPv4Unicast},
	} {
		rows, err := ospfRIBRows(ctx, plugin, view.command)
		if err != nil {
			return err
		}
		if err := ospfMultiAFRIBTagged(view.command, rows, view.only); err != nil {
			return err
		}
	}
	// AC-5: a family the config does not run is refused by the plugin, naming the
	// running ones and the listing that shows them.
	if err := ospfMultiAFViewsRefused(ctx, plugin, "show ospf ipv6 neighbor | limit address-family ipv4-multicast",
		"ipv6-unicast", ospfMultiAFViewsIPv4Unicast, "show ospf ipv6 instance"); err != nil {
		return err
	}
	// AC-6: a word the enumeration does not hold is refused, naming the four the
	// model admits.
	if err := ospfMultiAFViewsRefused(ctx, plugin, "show ospf ipv6 neighbor | limit address-family bogus",
		"ipv6-unicast", "ipv6-multicast", ospfMultiAFViewsIPv4Unicast, "ipv4-multicast"); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: OSPFv3 views answer every address family and address-family narrows them")
	return nil
}

// ospfMultiAFViewsDatabase waits for show ospf ipv6 database to hold a record
// for each configured family, the ipv4-unicast one holding an LSA this router
// originated. The engines originate after startup, so one early read would
// judge a database that is still being built.
func ospfMultiAFViewsDatabase(ctx context.Context, plugin *sdk.Plugin) error {
	const command = "show ospf ipv6 database"
	var records []map[string]any
	var lastErr error
	if Poll(ctx, 40, 200*time.Millisecond, func() bool {
		records, lastErr = routingEnvelopeRows(ctx, plugin, command, envelopeKeyDatabases)
		if lastErr != nil {
			return false
		}
		lastErr = ospfMultiAFViewsTagged(command, records, "")
		if lastErr != nil {
			return false
		}
		lastErr = ospfMultiAFViewsSelfOriginated(records)
		// refuse-by-default: guards Poll -- only validated family records with this router's LSA open readiness; exhaustion returns lastErr.
		return lastErr == nil
	}) {
		var tb textbuf.Buffer
		tb.Str("OK: ").Str(command).Str(" holds ").Int(int64(len(records))).Str(" records, the ipv4-unicast one with this router's LSAs\n")
		return tb.StdErr()
	}
	return fmt.Errorf("%s: %w", command, lastErr)
}

// ospfMultiAFViewsSelfOriginated requires one record per configured family and
// an LSA in the ipv4-unicast record that this router originated.
func ospfMultiAFViewsSelfOriginated(records []map[string]any) error {
	seen := make(map[string]bool, len(records))
	for _, record := range records {
		seen[routingString(record, "address-family")] = true
	}
	for family := range ospfMultiAFViewsInstances {
		if !seen[family] {
			return fmt.Errorf("no %s record in %#v", family, records)
		}
	}
	for _, record := range records {
		if routingString(record, "address-family") != ospfMultiAFViewsIPv4Unicast {
			continue
		}
		lsas, _ := record["lsas"].([]any)
		for _, entry := range lsas {
			lsa, _ := entry.(map[string]any)
			if !routingBool(lsa, "local-originated") {
				continue
			}
			if routingString(lsa, "advertising-router") == ospfMultiAFViewsRouterID {
				return nil
			}
		}
		return fmt.Errorf("the ipv4-unicast record holds no LSA %s originated: %#v", ospfMultiAFViewsRouterID, record)
	}
	return errors.New("no ipv4-unicast record")
}

// ospfMultiAFViewsTagged requires every row of command to name a configured
// family and that family's Instance ID, and, when only is not empty, that one
// family alone.
func ospfMultiAFViewsTagged(command string, rows []map[string]any, only string) error {
	for _, row := range rows {
		family := routingString(row, "address-family")
		instance, configured := ospfMultiAFViewsInstances[family]
		if !configured {
			return fmt.Errorf("%s: a row names address-family %#v, not a configured family: %#v", command, row["address-family"], row)
		}
		if routingNumber(row, "instance-id") != instance {
			return fmt.Errorf("%s: %s row has instance-id %#v, want %v: %#v", command, family, row["instance-id"], instance, row)
		}
		if only == "" {
			continue
		}
		if family != only {
			return fmt.Errorf("%s: answered a %s row, want %s alone: %#v", command, family, only, row)
		}
	}
	return nil
}

// ospfMultiAFRIBIPv4Unicast is the canonical family the ipv4-unicast address
// family installs into, the one spelling a show rib row carries.
const ospfMultiAFRIBIPv4Unicast = "ipv4/unicast"

// ospfMultiAFRIBInstances maps the canonical family of each OSPFv3 address
// family the .ci configures onto its Instance ID (RFC 5838 Section 2.1).
var ospfMultiAFRIBInstances = map[string]float64{familyIPv6Unicast: 0, ospfMultiAFRIBIPv4Unicast: 64}

// ospfMultiAFRIBTagged requires every OSPFv3 row of a show rib ospf answer to
// name a configured family and that family's Instance ID, and, when only is
// set, every row to be of that family.
func ospfMultiAFRIBTagged(command string, rows []map[string]any, only string) error {
	for _, row := range rows {
		family := routingString(row, "family")
		if only != "" {
			if family != only {
				return fmt.Errorf("%s: answered a %s row, want %s alone: %#v", command, family, only, row)
			}
		}
		attributes, _ := row["attributes"].(map[string]any)
		if routingNumber(attributes, "version") != 3 {
			continue
		}
		instance, configured := ospfMultiAFRIBInstances[family]
		if !configured {
			return fmt.Errorf("%s: an OSPFv3 row names family %#v, not a configured family: %#v", command, row["family"], row)
		}
		if routingNumber(attributes, "instance-id") != instance {
			return fmt.Errorf("%s: %s row has instance-id %#v, want %v: %#v", command, family, attributes["instance-id"], instance, row)
		}
	}
	return nil
}

// ospfMultiAFViewsRefused dispatches command and requires a refusal whose text
// names every one of names.
func ospfMultiAFViewsRefused(ctx context.Context, plugin *sdk.Plugin, command string, names ...string) error {
	var value any
	status, err := Dispatch(ctx, plugin, command, &value)
	if err == nil {
		return fmt.Errorf("%s: expected a refusal, got status=%s data=%v", command, status, value)
	}
	for _, name := range names {
		if !strings.Contains(err.Error(), name) {
			return fmt.Errorf("%s: the refusal does not name %q: %w", command, name, err)
		}
	}
	var tb textbuf.Buffer
	tb.Str("OK: ").Str(command).Str(" refused: ").Str(err.Error()).Byte('\n')
	return tb.StdErr()
}

func ospfMultiAFV4RouteScenario(ctx context.Context, plugin *sdk.Plugin) error {
	rows, err := ospfMultiAFRows(ctx, plugin)
	if err != nil {
		return err
	}
	if !routingAny(rows, func(row map[string]any) bool {
		return routingString(row, "address-family") == ospfMultiAFViewsIPv4Unicast && routingNumber(row, "instance-id") == 64
	}) {
		return fmt.Errorf("IPv4-unicast-over-OSPFv3 instance not running at instance 64: %#v", rows)
	}
	fmt.Fprintln(os.Stderr, "OK: IPv4-unicast-over-OSPFv3 instance running for redistribution")
	return nil
}

func ospfMultiAFScenario(ctx context.Context, plugin *sdk.Plugin) error {
	rows, err := ospfMultiAFRows(ctx, plugin)
	if err != nil {
		return err
	}
	instances := make(map[string]int, len(rows))
	for _, row := range rows {
		instances[routingString(row, "address-family")] = int(routingNumber(row, "instance-id"))
	}
	if instances["ipv6-unicast"] != 0 || instances["ipv4-unicast"] != 64 || len(instances) != 2 {
		return fmt.Errorf("expected exactly two independent AF instances (v6u@0, v4u@64), got %#v", instances)
	}
	fmt.Fprintln(os.Stderr, "OK: two independent OSPFv3 AF engine instances")
	return nil
}

func ospfNBMAScenario(ctx context.Context, plugin *sdk.Plugin) error {
	rows, err := routingEnvelopeRows(ctx, plugin, "show ospf interface", envelopeKeyInterfaces)
	if err != nil {
		return err
	}
	var iface map[string]any
	for _, row := range rows {
		if routingString(row, fieldName) == "nbma0" {
			iface = row
			break
		}
	}
	if iface == nil {
		return fmt.Errorf("missing nbma0 in %#v", rows)
	}
	if routingString(iface, fieldNetworkType) != "nbma" {
		return fmt.Errorf("nbma0 network-type = %#v, want nbma", iface[fieldNetworkType])
	}
	if routingNumber(iface, "poll-interval") != 90 {
		return fmt.Errorf("nbma0 poll-interval = %#v, want 90", iface["poll-interval"])
	}
	state := routingString(iface, "state")
	if state != "waiting" && state != "dr" && state != "backup" && state != "dr-other" && state != linkStateDown {
		return fmt.Errorf("nbma0 state = %#v", iface["state"])
	}
	neighbors, ok := iface["nbma-neighbors"].([]any)
	if !ok && iface["nbma-neighbors"] != nil {
		return fmt.Errorf("nbma0 configured neighbors malformed: %#v", iface["nbma-neighbors"])
	}
	addresses := make(map[string]bool, len(neighbors))
	for _, value := range neighbors {
		neighbor, ok := value.(map[string]any)
		if !ok {
			return fmt.Errorf("nbma0 configured neighbor malformed: %#v", value)
		}
		addresses[routingString(neighbor, "neighbor")] = true
		neighborState := routingString(neighbor, "state")
		if neighborState != "attempt" && neighborState != "heard" {
			return fmt.Errorf("neighbor %#v state must be attempt/heard", neighbor)
		}
	}
	if !addresses["10.0.0.2"] || !addresses["10.0.0.3"] {
		return fmt.Errorf("nbma0 configured neighbors = %#v, want 10.0.0.2 and 10.0.0.3", neighbors)
	}
	fmt.Fprintln(os.Stderr, "OK: OSPF NBMA interface renders poll interval and configured neighbors")
	return nil
}

func ospfPTMPScenario(ctx context.Context, plugin *sdk.Plugin) error {
	rows, err := routingEnvelopeRows(ctx, plugin, "show ospf interface", envelopeKeyInterfaces)
	if err != nil {
		return err
	}
	var iface map[string]any
	for _, row := range rows {
		if routingString(row, fieldName) == "ptmp0" {
			iface = row
			break
		}
	}
	if iface == nil {
		return fmt.Errorf("missing ptmp0 in %#v", rows)
	}
	if routingString(iface, fieldNetworkType) != "point-to-multipoint" {
		return fmt.Errorf("ptmp0 network-type = %#v, want point-to-multipoint", iface[fieldNetworkType])
	}
	state := routingString(iface, "state")
	if state != "point-to-point" && state != linkStateDown {
		return fmt.Errorf("ptmp0 state = %#v, want point-to-point", iface["state"])
	}
	dr := routingString(iface, "dr")
	if dr != "" && dr != "0.0.0.0" {
		return fmt.Errorf("ptmp0 elected a DR %q; PtMP has no DR", dr)
	}
	fmt.Fprintln(os.Stderr, "OK: OSPF point-to-multipoint interface renders with no DR")
	return nil
}

func ospfRouteScenario(ctx context.Context, plugin *sdk.Plugin) error {
	routes, err := ospfRIBRows(ctx, plugin, ospfRIBCommand)
	if err != nil {
		return err
	}
	if len(routes) != 0 {
		return fmt.Errorf("%s: expected empty list (no peer), got %#v", ospfRIBCommand, routes)
	}
	fmt.Fprintln(os.Stderr, "OK: OSPF route table empty with no adjacency (SPF wired, no phantom routes)")
	return nil
}

func ospfShowScenario(ctx context.Context, plugin *sdk.Plugin) error {
	summary, err := routingObject(ctx, plugin, "show ospf")
	if err != nil {
		return err
	}
	if routingString(summary, "router-id") != addrPeerOne {
		return fmt.Errorf("show ospf: router-id = %#v", summary["router-id"])
	}
	if !routingBool(summary, "abr") {
		return fmt.Errorf("show ospf: expected abr=true for two areas, got %#v", summary)
	}
	stub, ok := summary["stub-router"].(map[string]any)
	if !ok || !routingBool(stub, "always") || !routingBool(stub, "active") {
		return fmt.Errorf("show ospf: expected stub-router always/active, got %#v", summary["stub-router"])
	}
	for _, view := range []struct {
		command string
		key     string
	}{
		{"show ospf neighbor", envelopeKeyNeighbors},
		{"show ospf interface", envelopeKeyInterfaces},
		{"show ospf border-routers", envelopeKeyBorderRouters},
		{"show ospf spf", envelopeKeyRuns},
	} {
		if _, err := routingEnvelopeRows(ctx, plugin, view.command, view.key); err != nil {
			return err
		}
	}
	if _, err := ospfRIBRows(ctx, plugin, ospfRIBCommand); err != nil {
		return err
	}
	for _, command := range []string{
		"show ospf database",
		"show ospf database | limit type router",
		"show ospf database | limit type network",
		"show ospf database | limit type summary",
		"show ospf database | limit type asbr-summary",
		"show ospf database | limit type external",
		"show ospf database | limit type nssa-external",
	} {
		if _, err := routingOSPFDatabaseEnvelope(ctx, plugin, command); err != nil {
			return err
		}
	}
	if err := routingRefused(ctx, plugin, "clear ospf neighbor", "clear ospf neighbor all"); err != nil {
		return err
	}
	if err := routingRefused(ctx, plugin, "clear ospf process", "clear ospf process all"); err != nil {
		return err
	}
	for _, command := range []string{"clear ospf process all", "clear ospf neighbor all", "clear ospf counters"} {
		result, err := routingObject(ctx, plugin, command)
		if err != nil {
			return err
		}
		if routingString(result, "action") != command {
			return fmt.Errorf("%s: action = %#v", command, result["action"])
		}
	}
	fmt.Fprintln(os.Stderr, "OK: OSPF show/clear dispatch OK")
	return nil
}

func ospfv3NBMAScenario(context.Context, *sdk.Plugin) error {
	fmt.Fprintln(os.Stderr, "OK: OSPFv3 NBMA engine started")
	return nil
}

func ospfv3PTMPScenario(context.Context, *sdk.Plugin) error {
	fmt.Fprintln(os.Stderr, "OK: OSPFv3 point-to-multipoint engine started")
	return nil
}

func ospfv3VLinkScenario(ctx context.Context, plugin *sdk.Plugin) error {
	if _, err := routingValue(ctx, plugin, "show ospf"); err != nil {
		return fmt.Errorf("show ospf after booting a v6 vlink config: %w", err)
	}
	fmt.Fprintln(os.Stderr, "OK: OSPFv3 virtual-link config booted the daemon cleanly")
	return nil
}

func rsvpteBandwidthScenario(ctx context.Context, plugin *sdk.Plugin) error {
	interfaces, err := routingRows(ctx, plugin, "show rsvp-te interface")
	if err != nil {
		return err
	}
	var lo map[string]any
	for _, iface := range interfaces {
		if routingString(iface, fieldName) == "lo" {
			lo = iface
			break
		}
	}
	if lo == nil {
		return fmt.Errorf("show rsvp-te interface: missing lo: %#v", interfaces)
	}
	for key, want := range map[string]float64{"max-bandwidth": 10e9, "max-reservable": 8e9, "reserved-bandwidth": 0, "available-bandwidth": 8e9} {
		if routingNumber(lo, key) != want {
			return fmt.Errorf("lo %s=%#v, want %g", key, lo[key], want)
		}
	}
	fmt.Fprintln(os.Stderr, "OK: rsvp-te per-interface bandwidth parsed into admission state")
	return nil
}

func rsvpteFRRScenario(ctx context.Context, plugin *sdk.Plugin) error {
	rows, err := routingRows(ctx, plugin, "show rsvp-te fast-reroute")
	if err != nil {
		return err
	}
	foundBypass := false
	foundEndpoint := false
	for _, row := range rows {
		if routingString(row, "kind") == "bypass" {
			foundBypass = true
			foundEndpoint = foundEndpoint || routingString(row, "tunnel-endpoint") == "10.0.0.5"
		}
	}
	if !foundBypass {
		return fmt.Errorf("show rsvp-te fast-reroute: expected a configured bypass, got %#v", rows)
	}
	if !foundEndpoint {
		return fmt.Errorf("bypass should terminate at the merge point 10.0.0.5, got %#v", rows)
	}
	fmt.Fprintln(os.Stderr, "OK: rsvp-te fast-reroute show dispatched and reported the bypass")
	return nil
}

func rsvpteSetupScenario(ctx context.Context, plugin *sdk.Plugin) error {
	interfaces, err := routingRows(ctx, plugin, "show rsvp-te interface")
	if err != nil {
		return err
	}
	var lo map[string]any
	for _, iface := range interfaces {
		if routingString(iface, fieldName) == "lo" {
			lo = iface
			break
		}
	}
	if lo == nil {
		return fmt.Errorf("show rsvp-te interface: expected lo, got %#v", interfaces)
	}
	if routingNumber(lo, "max-reservable") != 8e9 {
		return fmt.Errorf("show rsvp-te interface: lo max-reservable=%#v, want 8e9", lo["max-reservable"])
	}
	sessions, err := routingRows(ctx, plugin, "show rsvp-te lsp")
	if err != nil {
		return err
	}
	var lsp map[string]any
	for _, session := range sessions {
		if routingString(session, "tunnel-endpoint") == "10.0.0.9" && routingNumber(session, "tunnel-id") == 1 {
			lsp = session
			break
		}
	}
	if lsp == nil {
		return fmt.Errorf("show rsvp-te lsp: expected the to-egress tunnel LSP (10.0.0.9), got %#v", sessions)
	}
	if routingString(lsp, "role") != "ingress" {
		return fmt.Errorf("show rsvp-te lsp: tunnel LSP role=%#v, want ingress", lsp["role"])
	}
	fmt.Fprintln(os.Stderr, "OK: rsvp-te configured; interface admission + session show dispatched")
	return nil
}

func rsvpteTeardownScenario(ctx context.Context, plugin *sdk.Plugin) error {
	sessions, err := routingRows(ctx, plugin, "show rsvp-te lsp")
	if err != nil {
		return err
	}
	for _, session := range sessions {
		for _, field := range []string{"tunnel-endpoint", fieldTunnelID, fieldState} {
			if _, ok := session[field]; !ok {
				return fmt.Errorf("show rsvp-te lsp: missing %s in %#v", field, session)
			}
		}
	}
	fmt.Fprintln(os.Stderr, "OK: rsvp-te session table queryable with no malformed entries")
	return nil
}

func rsvpteRerouteScenario(ctx context.Context, plugin *sdk.Plugin) error {
	tunnels, err := routingRows(ctx, plugin, "show rsvp-te tunnel")
	if err != nil {
		return err
	}
	for _, tunnel := range tunnels {
		if routingNumber(tunnel, "ero-hops") < 1 {
			return fmt.Errorf("show rsvp-te tunnel: expected ERO hops, got %#v", tunnel)
		}
	}
	if _, err := routingRows(ctx, plugin, "show rsvp-te lsp"); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: rsvp-te tunnel + session show dispatched for an ERO tunnel")
	return nil
}

func vrrpShowPayload(ctx context.Context, plugin *sdk.Plugin, command, key string) (any, error) {
	object, err := routingObject(ctx, plugin, command)
	if err != nil {
		return nil, err
	}
	value, ok := object[key]
	if !ok {
		return nil, fmt.Errorf("%s: missing %q in %#v", command, key, object)
	}
	return value, nil
}

func vrrpShowScenario(ctx context.Context, plugin *sdk.Plugin) error {
	// The .ci expects the peer's EOR on the wire. Asserting before the
	// session has sent it lets the daemon shut down first, because the
	// quiesce barrier treats a peer still connecting as settled.
	if !waitPeerEORSent(ctx, plugin, "*", 100) {
		return errors.New("initial-sync EOR never reached the wire")
	}
	for _, assertion := range []struct {
		command string
		key     string
	}{
		{"show vrrp", "instances"},
		{"show vrrp | statistics", "statistics"},
	} {
		value, err := vrrpShowPayload(ctx, plugin, assertion.command, assertion.key)
		if err != nil {
			return err
		}
		rows, ok := value.([]any)
		if !ok || len(rows) != 0 {
			return fmt.Errorf("%s: expected empty list with zero groups, got %#v", assertion.command, value)
		}
	}
	// A parent no virtual router runs on names nothing `show vrrp` holds, so it
	// is refused listing the parents that host one (the owner's name-kind rule,
	// spec-cli-command-rationalization-families AC-13), never answered an empty
	// list.
	if err := routingRefused(ctx, plugin, "show vrrp | limit name eth0", "no virtual router runs on parent interface"); err != nil {
		return err
	}
	// One word after `show vrrp` is the value of its default selector, so
	// `show vrrp interface` runs as `show vrrp | limit name interface` and gets
	// that refusal whole for the parent named `interface`: the problem, why
	// (this system runs none) and the fix (refuseUnhostedParent).
	if err := routingRefused(ctx, plugin, "show vrrp interface",
		"show vrrp: no virtual router runs on parent interface \"interface\"\n"+
			"this system runs no virtual router\n"+
			"fix: show vrrp"); err != nil {
		return err
	}
	// `statistics` typed alone is a view word of `show vrrp`: the line runs as
	// its pipe form and answers what the pipe form answers
	// (spec-cli-command-rationalization-families AC-9, Choice B).
	viewWord, err := routingObject(ctx, plugin, "show vrrp statistics")
	if err != nil {
		return fmt.Errorf("show vrrp statistics must run as show vrrp | statistics: %w", err)
	}
	viewPipe, err := routingObject(ctx, plugin, "show vrrp | statistics")
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(viewWord, viewPipe) {
		return fmt.Errorf("show vrrp statistics answered %#v, want what show vrrp | statistics answers: %#v", viewWord, viewPipe)
	}
	if err := routingRefused(ctx, plugin, "clear vrrp statistics", "clear vrrp statistics all"); err != nil {
		return err
	}
	cleared, err := vrrpShowPayload(ctx, plugin, "clear vrrp statistics all", "cleared")
	if err != nil {
		return err
	}
	if cleared != float64(0) {
		return fmt.Errorf("clear vrrp statistics all: expected cleared 0, got %#v", cleared)
	}
	fmt.Fprintln(os.Stderr, "OK: vrrp show/interface/statistics/clear all resolve through the daemon path")
	return nil
}
