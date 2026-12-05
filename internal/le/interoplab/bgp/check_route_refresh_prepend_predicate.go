// Design: docs/architecture/testing/interop.md -- a route refresh through an export prepend, judged by FRR.
// Related: check_route_refresh_prepend.go -- the checker body these predicates decide for.
package bgp

import (
	"encoding/json"
	"errors"
	"fmt"
)

// frrRefreshPrependRoute is the part of FRR's `show bgp ipv4 unicast <prefix>
// json` answer the AS_PATH check reads. route_vty_out_detail
// (bgpd/bgp_route.c) attaches each path's aspath object, and
// aspath_make_str_count (bgpd/bgp_aspath.c) fills its "string" with the path
// as FRR prints it: the ASNs of an AS_SEQUENCE separated by one space. The
// string is a pointer, so an answer that omits it is refused rather than read
// as an empty path.
type frrRefreshPrependRoute struct {
	Paths []struct {
		ASPath *struct {
			String *string `json:"string"`
		} `json:"aspath"`
	} `json:"paths"`
}

// refreshPrependASPathVerdict refuses FRR's answer unless it holds exactly one
// path for refreshPrependPrefix and that path's AS_PATH string is refreshPrependASPath. One path, because
// ze is FRR's only neighbor: a second path is a route this scenario did not
// send. Exact equality, because one prepend too many is the defect under test
// and a containment check would accept it.
func refreshPrependASPathVerdict(output string) error {
	prefix := refreshPrependPrefix
	var route frrRefreshPrependRoute
	if err := json.Unmarshal([]byte(output), &route); err != nil {
		return fmt.Errorf("route %s answer is not FRR route JSON: %w", prefix, err)
	}
	if len(route.Paths) == 0 {
		return fmt.Errorf("FRR holds no path for %s", prefix)
	}
	if len(route.Paths) != 1 {
		return fmt.Errorf("FRR holds %d paths for %s, want the one from ze", len(route.Paths), prefix)
	}
	aspath := route.Paths[0].ASPath
	if aspath == nil {
		return fmt.Errorf("route %s path carries no aspath object", prefix)
	}
	if aspath.String == nil {
		return fmt.Errorf("route %s aspath carries no string", prefix)
	}
	if *aspath.String != refreshPrependASPath {
		return fmt.Errorf("route %s AS_PATH is %q, want %q: one export prepend and Ze's own eBGP prepend", prefix, *aspath.String, refreshPrependASPath)
	}
	return nil
}

// frrRefreshNeighbor is the part of FRR's `show bgp neighbors <address> json`
// answer the refresh fence reads. bgp_show_peer (bgpd/bgp_vty.c) prints the
// state, the session counts and the messageStats object, whose counters
// bgp_process_packet (bgpd/bgp_packet.c) advances as it processes each
// message. Every field is a pointer, so a counter FRR did not print is
// refused rather than read as zero.
type frrRefreshNeighbor struct {
	State       string                  `json:"bgpState"`
	Established *uint64                 `json:"connectionsEstablished"`
	Dropped     *uint64                 `json:"connectionsDropped"`
	Stats       *frrRefreshMessageStats `json:"messageStats"`
}

// frrRefreshMessageStats holds the three messageStats counters the fence
// compares across a soft clear.
type frrRefreshMessageStats struct {
	UpdatesReceived   *uint64 `json:"updatesRecv"`
	RefreshesSent     *uint64 `json:"routeRefreshSent"`
	RefreshesReceived *uint64 `json:"routeRefreshRecv"`
}

// refreshCounters is FRR's view of its session with ze at one read.
// refreshesReceived counts every ROUTE-REFRESH message, so a BoRR and an EoRR
// are two.
type refreshCounters struct {
	sessions          uint64
	drops             uint64
	updatesReceived   uint64
	refreshesSent     uint64
	refreshesReceived uint64
}

// decodeRefreshCounters decodes FRR's answer, one object per neighbor keyed by
// its address, and answers ze's counters. It refuses a neighbor that is not
// Established and an answer missing any counter.
func decodeRefreshCounters(output, address string) (refreshCounters, error) {
	var neighbors map[string]frrRefreshNeighbor
	if err := json.Unmarshal([]byte(output), &neighbors); err != nil {
		return refreshCounters{}, fmt.Errorf("decode FRR's neighbor JSON: %w", err)
	}
	neighbor, found := neighbors[address]
	if !found {
		return refreshCounters{}, fmt.Errorf("FRR's neighbor JSON holds no neighbor %s", address)
	}
	if neighbor.State != stateEstablished {
		return refreshCounters{}, fmt.Errorf("FRR's session with ze is %q, want %s", neighbor.State, stateEstablished)
	}
	if neighbor.Established == nil {
		return refreshCounters{}, errors.New("FRR printed no connectionsEstablished for ze")
	}
	if neighbor.Dropped == nil {
		return refreshCounters{}, errors.New("FRR printed no connectionsDropped for ze")
	}
	stats := neighbor.Stats
	if stats == nil {
		return refreshCounters{}, errors.New("FRR printed no messageStats for ze")
	}
	if stats.UpdatesReceived == nil {
		return refreshCounters{}, errors.New("FRR printed no updatesRecv for ze")
	}
	if stats.RefreshesSent == nil {
		return refreshCounters{}, errors.New("FRR printed no routeRefreshSent for ze")
	}
	if stats.RefreshesReceived == nil {
		return refreshCounters{}, errors.New("FRR printed no routeRefreshRecv for ze")
	}
	return refreshCounters{
		sessions:          *neighbor.Established,
		drops:             *neighbor.Dropped,
		updatesReceived:   *stats.UpdatesReceived,
		refreshesSent:     *stats.RefreshesSent,
		refreshesReceived: *stats.RefreshesReceived,
	}, nil
}

// refreshAnswered answers nil once now shows a whole refresh exchange since
// before, on the same session: FRR sent its request, received ze's BoRR and
// EoRR, and received at least one UPDATE. A session that ended or restarted
// is refused, because a new session sends the first-send AS_PATH again and
// would pass the AS_PATH check whatever a refresh does.
func refreshAnswered(before, now refreshCounters) error {
	if now.sessions != before.sessions {
		return fmt.Errorf("FRR counts %d established sessions with ze, was %d: the session restarted, so its AS_PATH is a fresh send, not a refresh answer", now.sessions, before.sessions)
	}
	if now.drops != before.drops {
		return fmt.Errorf("FRR counts %d dropped sessions with ze, was %d", now.drops, before.drops)
	}
	if now.refreshesSent <= before.refreshesSent {
		return fmt.Errorf("FRR has sent no ROUTE-REFRESH since the soft clear (routeRefreshSent %d)", now.refreshesSent)
	}
	if now.refreshesReceived < before.refreshesReceived+2 {
		return fmt.Errorf("FRR counts %d ROUTE-REFRESH messages from ze, %d before the soft clear: want two more, the BoRR and the EoRR", now.refreshesReceived, before.refreshesReceived)
	}
	if now.updatesReceived <= before.updatesReceived {
		return errors.New("FRR has received no UPDATE from ze since the soft clear: the refresh answer re-advertised nothing")
	}
	return nil
}
