// Design: docs/guide/rpki.md -- policy revalidation of retained received routes.
// Related: prepare.go -- ze-reload.conf selects the daemon's writable SIGHUP input.
package bgp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	rpkiReloadScenario = "rtr-stayrtr"
	rpkiReloadInvalid  = "9.58.0.0/24"
	rpkiReloadControl  = "10.58.0.0/16"
)

type rpkiReloadRoute struct {
	Family     string               `json:"family"`
	Attributes rpkiReloadRouteAttrs `json:"attributes"`
}

type rpkiReloadRouteAttrs struct {
	Address    string `json:"address"`
	Key        string `json:"key"`
	Attributes string `json:"attr-hex"`
	NextHop    string `json:"nhop-hex"`
	NLRI       string `json:"nlri-hex"`
	State      *uint8 `json:"validation-state"`
	Ineligible *bool  `json:"ineligible"`
}

type rpkiReloadSource struct {
	Generation uint64
	Counters   map[string]int64
}

type rpkiReloadSink struct {
	Since        string
	NeighborID   string
	LocalAddress string
	LocalPort    int64
	RemotePort   int64
	Counters     map[string]int64
}

// checkRPKIPolicyReload leaves FRR's configuration untouched for the entire run.
// Source UPDATE/refresh counters and FRR's session generation fence the policy
// transitions. BIRD's session identity and Ze's sink connection/OPEN counters
// fence downstream export and withdrawal. RTR may reconnect during replaceConfig;
// each phase requires a synchronized, usable copy of the same StayRTR payload set.
func checkRPKIPolicyReload(ctx context.Context, check *interoplab.CheckContext) error {
	// Preserve the existing independent RTR and per-prefix validation checks.
	initial := []operation{
		{kind: opWaitContains, peer: peerStayRTR, command: []string{"wget", "-q", "-O", "-", "http://127.0.0.1:9847/rpki.json"}, contains: []string{"prefix"}},
		{kind: opWaitJSONFields, peer: "ze", command: zeCommand("show bgp rpki | status"), minimum: map[string]int{"vrp-count-ipv4": 2, "vrp-count-ipv6": 2}, timeout: 90 * time.Second},
		{kind: opRequireContains, peer: "ze", command: zeCommand("show bgp rpki | roas"), contains: []string{"9.58.0.0/16", "10.58.0.0/16", "2001:db8:58::/48", "2001:db8:59::/48", "4200000001", "65001"}},
		{kind: opRequireJSONFields, peer: "ze", command: zeCommand("request bgp rpki validate 9.58.0.0/16 4200000001"), fields: map[string]string{fieldState: rpkiStateValid}},
		{kind: opRequireJSONFields, peer: "ze", command: zeCommand("request bgp rpki validate 9.58.0.0/24 4200000001"), fields: map[string]string{fieldState: rpkiStateValid}},
		{kind: opRequireJSONFields, peer: "ze", command: zeCommand("request bgp rpki validate 9.58.0.0/25 4200000001"), fields: map[string]string{fieldState: rpkiStateInvalid}},
		{kind: opRequireJSONFields, peer: "ze", command: zeCommand("request bgp rpki validate 9.58.0.0/16 65001"), fields: map[string]string{fieldState: rpkiStateInvalid}},
		{kind: opRequireJSONFields, peer: "ze", command: zeCommand("request bgp rpki validate 10.58.0.0/16 65001"), fields: map[string]string{fieldState: rpkiStateValid}},
		{kind: opRequireJSONFields, peer: "ze", command: zeCommand("request bgp rpki validate 10.58.0.0/24 65001"), fields: map[string]string{fieldState: rpkiStateInvalid}},
		{kind: opRequireJSONFields, peer: "ze", command: zeCommand("request bgp rpki validate 2001:db8:58::/48 4200000001"), fields: map[string]string{fieldState: rpkiStateValid}},
		{kind: opRequireJSONFields, peer: "ze", command: zeCommand("request bgp rpki validate 2001:db8:58::/64 4200000001"), fields: map[string]string{fieldState: rpkiStateInvalid}},
		{kind: opRequireJSONFields, peer: "ze", command: zeCommand("request bgp rpki validate 11.58.0.0/16 65001"), fields: map[string]string{fieldState: rpkiStateNotFound}},
		{kind: opRequireJSONFields, peer: "ze", command: zeCommand("request bgp rpki validate 2001:db8:5a::/48 65001"), fields: map[string]string{fieldState: rpkiStateNotFound}},
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opBIRDSession, argument: birdZeProtocol},
		{kind: opFRRRoute, argument: rpkiReloadInvalid},
		{kind: opFRRRoute, argument: rpkiReloadControl},
	}
	for index := range initial {
		if err := runOperation(ctx, check.Network, check.Lab, &initial[index]); err != nil {
			return checkerFailure(ctx, check.Lab, rpkiReloadScenario, index+1, err)
		}
	}
	source, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout: 60 * time.Second, Interval: time.Second, Description: "FRR initial UPDATE and End-of-RIB",
	}, func(probeCtx context.Context) (rpkiReloadSource, error) {
		return readRPKIReloadSource(probeCtx, check)
	}, func(state rpkiReloadSource) bool {
		return state.Counters[zeFieldUpdatesReceived] > 0 && state.Counters["eor-received"] > 0
	})
	if err != nil {
		return err
	}
	sink, err := readRPKIReloadSink(ctx, check)
	if err != nil {
		return err
	}
	original, err := waitRPKIReloadPhase(ctx, check, "initial reject", false, nil)
	if err != nil {
		return err
	}
	if err := requireRPKIReloadContinuity(ctx, check, source, sink); err != nil {
		return err
	}
	for _, phase := range []struct {
		name     string
		config   string
		accepted bool
	}{
		{"accept retained Invalid", zeMountedReloadConfig, true},
		{"restore rejection", zeMountedConfig, false},
	} {
		if err := applyZeReload(ctx, check.Lab, phase.config); err != nil {
			return fmt.Errorf("%s: %w", phase.name, err)
		}
		if _, err := waitRPKIReloadPhase(ctx, check, phase.name, phase.accepted, original); err != nil {
			return err
		}
		if err := requireRPKIReloadContinuity(ctx, check, source, sink); err != nil {
			return fmt.Errorf("%s: %w", phase.name, err)
		}
	}
	return nil
}

func queryRPKIReloadJSON(ctx context.Context, lab interoplab.CheckerLab, command string, target any) error {
	argv := zeCommand(command)
	output, err := lab.Query(ctx, "ze", argv, queryEnvironment("ze", argv))
	if err != nil {
		return err
	}
	if err := json.Unmarshal([]byte(output), target); err != nil {
		return fmt.Errorf("%s: decode JSON: %w; output: %s", command, err, output)
	}
	return nil
}

// queryRPKIReloadPeerRows reads the rows of `show bgp peer | limit peer <address>`.
func queryRPKIReloadPeerRows(ctx context.Context, lab interoplab.CheckerLab, address string) ([]map[string]any, error) {
	command := "show bgp peer | limit peer " + address
	argv := zeCommand(command)
	output, err := lab.Query(ctx, "ze", argv, queryEnvironment("ze", argv))
	if err != nil {
		return nil, err
	}
	rows, err := decodeZePeerRows[map[string]any](output)
	if err != nil {
		return nil, fmt.Errorf("%s: %w; output: %s", command, err, output)
	}
	return rows, nil
}

// applyZeReload replaces ze's running config with config, a file mounted in
// ze's container (zeMountedReloadConfig or zeMountedConfig), sends SIGHUP, and
// waits until `show system reload | status` reports exactly one more generation with
// outcome "applied". Every scenario carrying ze-reload.conf reloads through it.
func applyZeReload(ctx context.Context, lab interoplab.CheckerLab, config string) error {
	type reloadStatus struct {
		Generation *uint64 `json:"generation"`
		Outcome    string  `json:"last-outcome"`
	}
	var before reloadStatus
	if err := queryRPKIReloadJSON(ctx, lab, "show system reload | status", &before); err != nil {
		return err
	}
	if before.Generation == nil {
		return errors.New("reload status has no generation")
	}
	if _, err := lab.Exec(ctx, "ze", []string{"cp", config, zeRunningConfig}, nil); err != nil {
		return err
	}
	if err := lab.Signal(ctx, "ze", signalHUP); err != nil {
		return err
	}
	after, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout: 60 * time.Second, Interval: time.Second, Description: "daemon SIGHUP completion",
	}, func(probeCtx context.Context) (reloadStatus, error) {
		var current reloadStatus
		err := queryRPKIReloadJSON(probeCtx, lab, "show system reload | status", &current)
		return current, err
	}, func(current reloadStatus) bool {
		return current.Generation != nil && *current.Generation > *before.Generation
	})
	if err != nil {
		return err
	}
	if *after.Generation != *before.Generation+1 || after.Outcome != "applied" {
		return fmt.Errorf("reload generation/outcome = %d/%s, want %d/applied", *after.Generation, after.Outcome, *before.Generation+1)
	}
	return nil
}

func waitRPKIReloadPhase(ctx context.Context, check *interoplab.CheckContext, phase string, accepted bool, original map[string]rpkiReloadRoute) (map[string]rpkiReloadRoute, error) {
	var lastErr error
	routes, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout: 60 * time.Second, Interval: time.Second, Description: "RPKI reload " + phase,
	}, func(probeCtx context.Context) (map[string]rpkiReloadRoute, error) {
		routes, err := readRPKIReloadPhase(probeCtx, check, accepted, original)
		lastErr = err
		return routes, err
	}, func(routes map[string]rpkiReloadRoute) bool { return routes != nil })
	if err != nil {
		return nil, fmt.Errorf("%s: %w", phase, errors.Join(err, lastErr))
	}
	return routes, nil
}

func readRPKIReloadPhase(ctx context.Context, check *interoplab.CheckContext, accepted bool, original map[string]rpkiReloadRoute) (map[string]rpkiReloadRoute, error) {
	if err := requireRPKIReloadCache(ctx, check.Lab); err != nil {
		return nil, err
	}
	var received struct {
		Routes []rpkiReloadRoute `json:"routes"`
	}
	// bgp-adj-rib-in answers this view with `show rib` rows: its own facts (the
	// source address, the route key, the validation state) are under
	// `attributes`, which is where rpkiReloadRoute reads them.
	if err := queryRPKIReloadJSON(ctx, check.Lab, "show rib bgp | adj-rib-in", &received); err != nil {
		return nil, err
	}
	source := networkHostAddress(check.Network, 3)
	var sourceRoutes []rpkiReloadRoute
	for _, route := range received.Routes {
		if route.Attributes.Address == source {
			sourceRoutes = append(sourceRoutes, route)
		}
	}
	routes, err := requireRPKIReloadRoutes(sourceRoutes, accepted, original)
	if err != nil {
		return nil, err
	}
	const rpkiReloadBestCommand = "show rib bgp | best | first 10"
	bestArgv := zeCommand(rpkiReloadBestCommand)
	bestOutput, err := check.Lab.Query(ctx, "ze", bestArgv, queryEnvironment("ze", bestArgv))
	if err != nil {
		return nil, err
	}
	selected, err := rpkiReloadWinners(bestOutput)
	if err != nil {
		return nil, fmt.Errorf("%s: %w; output: %s", rpkiReloadBestCommand, err, bestOutput)
	}
	if selected[rpkiReloadControl] != source || (selected[rpkiReloadInvalid] == source) != accepted || (!accepted && selected[rpkiReloadInvalid] != "") {
		return nil, fmt.Errorf("best paths %v do not match Invalid accepted=%t with Valid control from %s", selected, accepted, source)
	}
	output, err := check.Lab.Query(ctx, peerBIRD, []string{cmdBirdc, "show route protocol ze_peer all"}, nil)
	if err != nil {
		return nil, err
	}
	if err := requireRPKIReloadExport(output, accepted); err != nil {
		return nil, err
	}
	// Recheck usable data after the route/export observation, not just before it.
	if err := requireRPKIReloadCache(ctx, check.Lab); err != nil {
		return nil, err
	}
	return routes, nil
}

// rpkiReloadWinners reads the `show rib bgp | best | first 10` answer into the
// peer that advertised the winner of each prefix. A multipath sibling is a row
// of its own and wins nothing, and a prefix with two winners is refused.
func rpkiReloadWinners(output string) (map[string]string, error) {
	rows, err := decodeZeBGPRoutes(output, zePipeFirst)
	if err != nil {
		return nil, err
	}
	winners := make(map[string]string, len(rows))
	for index := range rows {
		row := &rows[index]
		won, err := row.winner()
		if err != nil {
			return nil, err
		}
		if !won {
			continue
		}
		if other, twice := winners[row.Prefix]; twice {
			return nil, fmt.Errorf("ze names two winners of %s: %s and %s", row.Prefix, other, row.Attributes.Peer)
		}
		winners[row.Prefix] = row.Attributes.Peer
	}
	return winners, nil
}

func requireRPKIReloadRoutes(received []rpkiReloadRoute, accepted bool, original map[string]rpkiReloadRoute) (map[string]rpkiReloadRoute, error) {
	routes := make(map[string]rpkiReloadRoute, 2)
	for _, route := range received {
		for _, prefix := range []string{rpkiReloadInvalid, rpkiReloadControl} {
			if route.Attributes.Key != "ipv4/unicast:"+prefix {
				continue
			}
			if _, duplicate := routes[prefix]; duplicate {
				return nil, fmt.Errorf("received duplicate path for %s", prefix)
			}
			routes[prefix] = route
		}
	}
	for _, prefix := range []string{rpkiReloadInvalid, rpkiReloadControl} {
		route, exists := routes[prefix]
		state, ineligible := uint8(1), false
		if prefix == rpkiReloadInvalid {
			state, ineligible = 3, !accepted
		}
		attrs := route.Attributes
		badRoute := !exists || route.Family != zeIPv4Unicast
		if badRoute {
			return nil, fmt.Errorf("retained %s does not have validation-state=%d ineligible=%t and received wire attributes: %+v", prefix, state, ineligible, route)
		}
		if attrs.State == nil {
			return nil, fmt.Errorf("retained %s does not have validation-state=%d ineligible=%t and received wire attributes: %+v", prefix, state, ineligible, route)
		}
		if attrs.Ineligible == nil {
			return nil, fmt.Errorf("retained %s does not have validation-state=%d ineligible=%t and received wire attributes: %+v", prefix, state, ineligible, route)
		}
		if *attrs.State != state {
			return nil, fmt.Errorf("retained %s does not have validation-state=%d ineligible=%t and received wire attributes: %+v", prefix, state, ineligible, route)
		}
		if *attrs.Ineligible != ineligible {
			return nil, fmt.Errorf("retained %s does not have validation-state=%d ineligible=%t and received wire attributes: %+v", prefix, state, ineligible, route)
		}
		if attrs.Attributes == "" {
			return nil, fmt.Errorf("retained %s does not have validation-state=%d ineligible=%t and received wire attributes: %+v", prefix, state, ineligible, route)
		}
		if attrs.NextHop == "" {
			return nil, fmt.Errorf("retained %s does not have validation-state=%d ineligible=%t and received wire attributes: %+v", prefix, state, ineligible, route)
		}
		if attrs.NLRI == "" {
			return nil, fmt.Errorf("retained %s does not have validation-state=%d ineligible=%t and received wire attributes: %+v", prefix, state, ineligible, route)
		}
		if before, ok := original[prefix]; ok && (attrs.Attributes != before.Attributes.Attributes || attrs.NextHop != before.Attributes.NextHop || attrs.NLRI != before.Attributes.NLRI) {
			return nil, fmt.Errorf("policy reload changed retained received bytes for %s", prefix)
		}
	}
	return routes, nil
}

func requireRPKIReloadExport(output string, accepted bool) error {
	// Attribute checks stay inside the exact route's block. A control route's
	// AS_PATH cannot establish where the Invalid route came from.
	blocks := birdPrefixBlocks(output)
	if err := requireBIRDASPath(blocks[rpkiReloadControl], rpkiReloadControl, "65000 65001"); err != nil {
		return err
	}
	if accepted {
		return requireBIRDASPath(blocks[rpkiReloadInvalid], rpkiReloadInvalid, "65000 65001")
	}
	if _, present := blocks[rpkiReloadInvalid]; present {
		return fmt.Errorf("BIRD still holds the rejected Invalid route: %s", blocks[rpkiReloadInvalid])
	}
	return nil
}

func requireRPKIReloadCache(ctx context.Context, lab interoplab.CheckerLab) error {
	var summary struct {
		Enabled bool `json:"validation-enabled"`
		Synced  int  `json:"sessions-synced"`
		VRPs    int  `json:"vrp-count"`
	}
	if err := queryRPKIReloadJSON(ctx, lab, "show bgp rpki | summary", &summary); err != nil {
		return err
	}
	// The RTR state returns to idle between polls. Only a completed,
	// unexpired synchronization proves that this cache can validate routes.
	if !summary.Enabled || summary.Synced != 1 || summary.VRPs != 4 {
		return fmt.Errorf("StayRTR validation is not ready: %+v", summary)
	}
	type vrp struct {
		Prefix    string      `json:"prefix"`
		MaxLength int         `json:"max-length"`
		ASN       json.Number `json:"asn"`
	}
	var payload struct {
		ROAs []vrp `json:"roas"`
	}
	if err := queryRPKIReloadJSON(ctx, lab, "show bgp rpki | roas", &payload); err != nil {
		return err
	}
	want := map[vrp]bool{
		{"9.58.0.0/16", 24, "4200000001"}:      true,
		{"10.58.0.0/16", 16, "65001"}:          true,
		{"2001:db8:58::/48", 56, "4200000001"}: true,
		{"2001:db8:59::/48", 48, "65001"}:      true,
	}
	if len(payload.ROAs) != len(want) {
		return fmt.Errorf("StayRTR payload differs from fixture: %+v", payload.ROAs)
	}
	for _, entry := range payload.ROAs {
		if !want[entry] {
			return fmt.Errorf("StayRTR payload has unexpected or duplicate VRP: %+v", entry)
		}
		delete(want, entry)
	}
	return nil
}

func readRPKIReloadSource(ctx context.Context, check *interoplab.CheckContext) (rpkiReloadSource, error) {
	var result rpkiReloadSource
	source := networkHostAddress(check.Network, 3)
	rows, err := queryRPKIReloadPeerRows(ctx, check.Lab, source)
	if err != nil {
		return result, err
	}
	var peer map[string]any
	for _, entry := range rows {
		if addr, ok := entry["address"].(string); ok && addr == source {
			peer = entry
			break
		}
	}
	if peer[fieldPeerState] != peerStateEstablished {
		return result, fmt.Errorf("FRR source is not established: %v", peer)
	}
	result.Counters = make(map[string]int64, 8)
	for _, key := range []string{zeFieldUpdatesReceived, "eor-received", zeFieldConnectionsEstablished, zeFieldConnectionsDropped} {
		value, ok := number(peer[key])
		if !ok || value < 0 {
			return result, fmt.Errorf("FRR source has no %s counter", key)
		}
		result.Counters[key] = value
	}
	messages, _ := peer["messages"].(map[string]any)
	for _, direction := range []string{"received", "sent"} {
		counters, _ := messages[direction].(map[string]any)
		for _, key := range []string{"opens", "route-refresh"} {
			value, ok := number(counters[key])
			if !ok || value < 0 {
				return result, fmt.Errorf("FRR source has no %s %s counter", direction, key)
			}
			result.Counters[direction+"-"+key] = value
		}
	}
	if result.Counters["connections-established"] < 1 {
		return result, errors.New("FRR source has no established connection counter")
	}
	generation, err := queryFRRSessionGeneration(ctx, check.Lab, networkHostAddress(check.Network, 2))
	result.Generation = generation
	return result, err
}

func requireRPKIReloadContinuity(ctx context.Context, check *interoplab.CheckContext, before rpkiReloadSource, sinkBefore rpkiReloadSink) error {
	after, err := readRPKIReloadSource(ctx, check)
	if err != nil {
		return err
	}
	if before.Generation != after.Generation || !maps.Equal(before.Counters, after.Counters) {
		return fmt.Errorf("source UPDATE, refresh, or session changed during RPKI reload: before=%+v after=%+v", before, after)
	}
	sinkAfter, err := readRPKIReloadSink(ctx, check)
	if err != nil {
		return err
	}
	if sinkBefore.Since != sinkAfter.Since || sinkBefore.NeighborID != sinkAfter.NeighborID ||
		sinkBefore.LocalAddress != sinkAfter.LocalAddress || sinkBefore.LocalPort != sinkAfter.LocalPort || sinkBefore.RemotePort != sinkAfter.RemotePort ||
		!maps.Equal(sinkBefore.Counters, sinkAfter.Counters) {
		return fmt.Errorf("BIRD sink session changed during RPKI reload: before=%+v after=%+v", sinkBefore, sinkAfter)
	}
	return nil
}

func readRPKIReloadSink(ctx context.Context, check *interoplab.CheckContext) (rpkiReloadSink, error) {
	var result rpkiReloadSink
	output, err := check.Lab.Query(ctx, peerBIRD, []string{cmdBirdc, "show protocols all " + birdZeProtocol}, nil)
	if err != nil {
		return result, err
	}
	// BIRD's proto_show() prints last_state_change in Since; bgp_show_proto_info()
	// supplies the established session's neighbor ID and endpoint addresses.
	detail := make(map[string]string)
	for line := range strings.SplitSeq(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 6 && fields[0] == birdZeProtocol && fields[1] == "BGP" && fields[3] == "up" && fields[len(fields)-1] == stateEstablished {
			result.Since = strings.Join(fields[4:len(fields)-1], " ")
		}
		if key, value, ok := strings.Cut(strings.TrimSpace(line), ":"); ok {
			detail[key] = strings.TrimSpace(value)
		}
	}
	result.NeighborID = detail["Neighbor ID"]
	if result.Since == "" || result.NeighborID == "" || detail["BGP state"] != stateEstablished ||
		detail["Neighbor address"] != networkHostAddress(check.Network, 2) || detail["Source address"] != networkHostAddress(check.Network, 4) {
		return result, fmt.Errorf("BIRD sink has no established session identity: %s", output)
	}
	sink := networkHostAddress(check.Network, 4)
	rows, err := queryRPKIReloadPeerRows(ctx, check.Lab, sink)
	if err != nil {
		return result, err
	}
	var peer map[string]any
	for _, entry := range rows {
		if addr, ok := entry["address"].(string); ok && addr == sink {
			peer = entry
			break
		}
	}
	result.LocalAddress, _ = peer["local-ip"].(string)
	var localOK, remoteOK bool
	result.LocalPort, localOK = number(peer["local-port"])
	result.RemotePort, remoteOK = number(peer["remote-port"])
	const invalidIdentity = "no established BIRD sink connection identity in Ze: %v"
	if peer[fieldPeerState] != peerStateEstablished {
		return result, fmt.Errorf(invalidIdentity, peer)
	}
	if result.LocalAddress != networkHostAddress(check.Network, 2) {
		return result, fmt.Errorf(invalidIdentity, peer)
	}
	if !localOK {
		return result, fmt.Errorf(invalidIdentity, peer)
	}
	if !remoteOK {
		return result, fmt.Errorf(invalidIdentity, peer)
	}
	if result.LocalPort <= 0 {
		return result, fmt.Errorf(invalidIdentity, peer)
	}
	if result.RemotePort <= 0 {
		return result, fmt.Errorf(invalidIdentity, peer)
	}
	// UPDATEs must remain free to carry the acceptance and withdrawal. Only
	// lifetime connection/drop and OPEN counters fence a reconnect/replay here.
	result.Counters = make(map[string]int64, 4)
	for _, key := range []string{zeFieldConnectionsEstablished, zeFieldConnectionsDropped} {
		value, ok := number(peer[key])
		if !ok || value < 0 {
			return result, fmt.Errorf("BIRD sink has no %s counter", key)
		}
		result.Counters[key] = value
	}
	messages, _ := peer["messages"].(map[string]any)
	for _, direction := range []string{"received", "sent"} {
		counters, _ := messages[direction].(map[string]any)
		value, ok := number(counters["opens"])
		if !ok || value < 1 {
			return result, fmt.Errorf("BIRD sink has no %s OPEN counter", direction)
		}
		result.Counters[direction+"-opens"] = value
	}
	if result.Counters["connections-established"] < 1 {
		return result, errors.New("BIRD sink has no established connection counter")
	}
	return result, nil
}
