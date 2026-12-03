// Design: docs/architecture/testing/interop.md -- committed export-policy reload reconciliation judged by FRR.
// Related: check_export_policy_reload.go -- the checker body these predicates decide for.
package bgp

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
)

// exportPolicyReloadRouteWant states the exact single-path attributes FRR 10.7.1
// must report for one prefix in `show bgp ipv4 unicast <prefix> json`.
type exportPolicyReloadRouteWant struct {
	prefix    string
	asPath    string
	med       uint32
	community string
}

// frrExportPolicyReloadRoute is the subset of FRR 10.7.1's `show bgp ipv4
// unicast <prefix> json` answer printed by route_vty_out_detail
// (bgpd/bgp_route.c). Every inspected leaf is a pointer so an omitted field is
// refused rather than silently read as zero.
type frrExportPolicyReloadRoute struct {
	Prefix *string `json:"prefix"`
	Paths  []struct {
		Valid  *bool   `json:"valid"`
		Metric *uint32 `json:"metric"`
		ASPath *struct {
			String *string `json:"string"`
		} `json:"aspath"`
		Community *struct {
			List []string `json:"list"`
		} `json:"community"`
	} `json:"paths"`
}

// exportPolicyReloadRouteVerdict refuses FRR's per-prefix JSON answer unless it
// names want.prefix, holds exactly one valid path from Ze, and carries the exact
// AS_PATH, path MED (distinct from nexthop metric), and single standard community.
func exportPolicyReloadRouteVerdict(output string, want exportPolicyReloadRouteWant) error {
	var route frrExportPolicyReloadRoute
	if err := json.Unmarshal([]byte(output), &route); err != nil {
		return fmt.Errorf("route %s answer is not FRR route JSON: %w", want.prefix, err)
	}
	if route.Prefix == nil {
		return fmt.Errorf("route %s answer carries no prefix field", want.prefix)
	}
	if *route.Prefix != want.prefix {
		return fmt.Errorf("route answer has prefix %q, want %s", *route.Prefix, want.prefix)
	}
	if len(route.Paths) == 0 {
		return fmt.Errorf("FRR holds no path for %s", want.prefix)
	}
	if len(route.Paths) != 1 {
		return fmt.Errorf("FRR holds %d paths for %s, want 1 from ze", len(route.Paths), want.prefix)
	}
	path := &route.Paths[0]
	if path.Valid == nil {
		return fmt.Errorf("route %s path carries no valid flag", want.prefix)
	}
	if !*path.Valid {
		return fmt.Errorf("route %s path is not valid", want.prefix)
	}
	if path.Metric == nil {
		return fmt.Errorf("route %s path carries no MED metric", want.prefix)
	}
	if *path.Metric != want.med {
		return fmt.Errorf("route %s MED is %d, want %d", want.prefix, *path.Metric, want.med)
	}
	if path.ASPath == nil {
		return fmt.Errorf("route %s path carries no aspath object", want.prefix)
	}
	if path.ASPath.String == nil {
		return fmt.Errorf("route %s aspath carries no string", want.prefix)
	}
	if *path.ASPath.String != want.asPath {
		return fmt.Errorf("route %s AS_PATH is %q, want %q", want.prefix, *path.ASPath.String, want.asPath)
	}
	if path.Community == nil {
		return fmt.Errorf("route %s path carries no community object", want.prefix)
	}
	if len(path.Community.List) != 1 {
		return fmt.Errorf("route %s communities = %v, want [%s]", want.prefix, path.Community.List, want.community)
	}
	if !slices.Contains(path.Community.List, want.community) {
		return fmt.Errorf("route %s communities = %v, want [%s]", want.prefix, path.Community.List, want.community)
	}
	return nil
}

// exportPolicyReloadTableVerdict decodes FRR 10.7.1's `show bgp ipv4 unicast
// json` answer (bgp_show_table, bgpd/bgp_route.c) and requires present to exist
// with at least one path (positive control) while absent is omitted from the
// table (proving withdrawal).
func exportPolicyReloadTableVerdict(output, present, absent string) error {
	var table struct {
		Routes map[string][]json.RawMessage `json:"routes"`
	}
	if err := json.Unmarshal([]byte(output), &table); err != nil {
		return fmt.Errorf("decode FRR BGP table JSON: %w", err)
	}
	if table.Routes == nil {
		return errors.New("FRR BGP table JSON carries no routes object")
	}
	if len(table.Routes[present]) == 0 {
		return fmt.Errorf("FRR BGP table is missing surviving control prefix %s", present)
	}
	if paths, exists := table.Routes[absent]; exists && len(paths) > 0 {
		return fmt.Errorf("FRR BGP table still holds withdrawn prefix %s (%d paths)", absent, len(paths))
	}
	return nil
}

// frrExportPolicyReloadNeighbor is the part of FRR 10.7.1's `show bgp neighbors
// <address> json` answer printed by bgp_show_peer (bgpd/bgp_vty.c). Pointer
// fields ensure missing counters fail closed instead of defaulting to zero.
type frrExportPolicyReloadNeighbor struct {
	State       string                              `json:"bgpState"`
	Established *uint64                             `json:"connectionsEstablished"`
	Dropped     *uint64                             `json:"connectionsDropped"`
	UptimeMsec  *uint64                             `json:"bgpTimerUpMsec"`
	Stats       *frrExportPolicyReloadNeighborStats `json:"messageStats"`
}

// frrExportPolicyReloadNeighborStats holds the received message counters read
// from FRR's messageStats object (bgp_process_packet, bgpd/bgp_packet.c).
type frrExportPolicyReloadNeighborStats struct {
	OpensReceived   *uint64 `json:"opensRecv"`
	UpdatesReceived *uint64 `json:"updatesRecv"`
}

// exportPolicyReloadNeighbor is FRR's decoded continuity snapshot for its BGP
// session with Ze.
type exportPolicyReloadNeighbor struct {
	established     uint64
	dropped         uint64
	uptimeMsec      uint64
	opensReceived   uint64
	updatesReceived uint64
}

// decodeExportPolicyReloadNeighbor decodes FRR's `show bgp neighbors <address>
// json` answer and refuses a non-Established session or any omitted field.
func decodeExportPolicyReloadNeighbor(output, address string) (exportPolicyReloadNeighbor, error) {
	var neighbors map[string]frrExportPolicyReloadNeighbor
	if err := json.Unmarshal([]byte(output), &neighbors); err != nil {
		return exportPolicyReloadNeighbor{}, fmt.Errorf("decode FRR neighbor JSON: %w", err)
	}
	neighbor, found := neighbors[address]
	if !found {
		return exportPolicyReloadNeighbor{}, fmt.Errorf("FRR neighbor JSON holds no neighbor %s", address)
	}
	if neighbor.State != stateEstablished {
		return exportPolicyReloadNeighbor{}, fmt.Errorf("FRR session with ze is %q, want %s", neighbor.State, stateEstablished)
	}
	if neighbor.Established == nil {
		return exportPolicyReloadNeighbor{}, errors.New("FRR printed no connectionsEstablished for ze")
	}
	if neighbor.Dropped == nil {
		return exportPolicyReloadNeighbor{}, errors.New("FRR printed no connectionsDropped for ze")
	}
	if neighbor.UptimeMsec == nil {
		return exportPolicyReloadNeighbor{}, errors.New("FRR printed no bgpTimerUpMsec for ze")
	}
	stats := neighbor.Stats
	if stats == nil {
		return exportPolicyReloadNeighbor{}, errors.New("FRR printed no messageStats for ze")
	}
	if stats.OpensReceived == nil {
		return exportPolicyReloadNeighbor{}, errors.New("FRR printed no opensRecv for ze")
	}
	if stats.UpdatesReceived == nil {
		return exportPolicyReloadNeighbor{}, errors.New("FRR printed no updatesRecv for ze")
	}
	return exportPolicyReloadNeighbor{
		established:     *neighbor.Established,
		dropped:         *neighbor.Dropped,
		uptimeMsec:      *neighbor.UptimeMsec,
		opensReceived:   *stats.OpensReceived,
		updatesReceived: *stats.UpdatesReceived,
	}, nil
}

// exportPolicyReloadSessionKept proves that after stayed on the exact same
// Established BGP session as before (zero drops, no re-establishment, no extra
// OPEN, non-decreasing uptime) while receiving at least one new UPDATE from the
// committed reload.
func exportPolicyReloadSessionKept(before, after exportPolicyReloadNeighbor) error {
	if after.established != before.established {
		return fmt.Errorf("FRR connectionsEstablished = %d, was %d: session restarted across reload", after.established, before.established)
	}
	if after.dropped != before.dropped {
		return fmt.Errorf("FRR connectionsDropped = %d, was %d: session dropped across reload", after.dropped, before.dropped)
	}
	if after.opensReceived != before.opensReceived {
		return fmt.Errorf("FRR opensRecv = %d, was %d: session renegotiated across reload", after.opensReceived, before.opensReceived)
	}
	if after.uptimeMsec < before.uptimeMsec {
		return fmt.Errorf("FRR bgpTimerUpMsec = %d, was %d: session uptime reset across reload", after.uptimeMsec, before.uptimeMsec)
	}
	if after.updatesReceived <= before.updatesReceived {
		return fmt.Errorf("FRR updatesRecv = %d, was %d: Ze sent no reconciliation UPDATE across reload", after.updatesReceived, before.updatesReceived)
	}
	return nil
}
