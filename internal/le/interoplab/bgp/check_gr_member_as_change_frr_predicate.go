// Design: docs/architecture/testing/interop.md -- pure predicates for the address that changes AS while its routes are retained.
// Related: check_gr_member_as_change_frr.go -- the checker body these predicates decide for.
// Related: check_gr_retention_bird_predicate.go -- the decoders of Ze's peer row, RIB status and received routes used here.
package bgp

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	// The AS numbers and prefixes below are those of frr.conf, frr-after.conf
	// and bird.conf in the scenario directory.
	grMemberASChangeFirstAS  uint32 = 65002
	grMemberASChangeSecondAS uint32 = 65004

	// grMemberASChangeFirstPrefix is what the first router announces and Ze
	// retains. grMemberASChangeSecondPrefix is what the second one announces.
	grMemberASChangeFirstPrefix  = "10.89.1.0/24"
	grMemberASChangeSecondPrefix = "10.89.2.0/24"

	// The AS_PATH each route has at BIRD. Ze is a route server and prepends
	// nothing (RFC 7947 Section 2.2.2.1), so the path is the announcing router.
	grMemberASChangeFirstPath  = "65002"
	grMemberASChangeSecondPath = "65004"

	// grMemberASChangeRestartTime is the Restart Time both FRR configurations
	// advertise, and the connect-retry after which Ze removes a disconnected
	// member with its retained routes. Either would end the retention too, so
	// the checker finishes within it or fails (requireGRMemberASChangeMargin).
	grMemberASChangeRestartTime uint16 = 3600

	// FRR 10.7.1 logs one of these for IPv4 unicast in each capability it sends
	// (bgp_peer_send_gr_capability, bgpd/bgp_open.c). The dots are part of the
	// line: for a capability it received, FRR logs the neighbor's address there
	// (bgp_capability_restart).
	grMemberASChangeForwardingSet   = "... F-bit SET for IPv4 Unicast"
	grMemberASChangeForwardingClear = "... F-bit NOT-SET for IPv4 Unicast"
)

// requireGRMemberASChangeTable decides BIRD's whole `show route all` answer: one
// route of held, with exactly the AS_PATH path, and none of absent. Both halves
// are read from one answer, so the route that is held proves the table was read.
func requireGRMemberASChangeTable(output, held, path, absent string) error {
	blocks := birdPrefixBlocks(output)
	block, found := blocks[held]
	if !found {
		return fmt.Errorf("BIRD holds no route for %s", held)
	}
	if err := requireBIRDASPath(block, held, path); err != nil {
		return err
	}
	if _, kept := blocks[absent]; kept {
		return fmt.Errorf("BIRD holds %s beside %s, want %s alone", absent, held, held)
	}
	return nil
}

// frrGRMemberNeighbor is the part of FRR 10.7.1's `show bgp neighbor <address>
// json` that says which router answers and whether its session is up
// (bgp_show_peer and bgp_show_peer_status, bgpd/bgp_vty.c).
type frrGRMemberNeighbor struct {
	State   string  `json:"bgpState"`
	LocalAS *uint32 `json:"localAs"`
}

// requireGRMemberASChangeSession decides whether FRR runs as AS want and holds
// its session with Ze Established. The AS tells the two routers apart, because
// they run in one container at one address.
func requireGRMemberASChangeSession(output, zeAddress string, want uint32) error {
	var neighbors map[string]frrGRMemberNeighbor
	if err := json.Unmarshal([]byte(output), &neighbors); err != nil {
		return fmt.Errorf("decode FRR neighbor JSON: %w", err)
	}
	neighbor, found := neighbors[zeAddress]
	if !found {
		return fmt.Errorf("FRR neighbor JSON holds no neighbor %s", zeAddress)
	}
	if neighbor.LocalAS == nil {
		return errors.New("FRR printed no localAs for its session with ze")
	}
	if *neighbor.LocalAS != want {
		return fmt.Errorf("FRR runs as AS %d, want AS %d", *neighbor.LocalAS, want)
	}
	if neighbor.State != stateEstablished {
		return fmt.Errorf("FRR's session of AS %d with ze is %q, want %s", want, neighbor.State, stateEstablished)
	}
	return nil
}

// requireGRMemberASChangeForwarding decides from the second router's log whether
// each OPEN it sent carried the Forwarding State bit. Without the bit, bgp-gr
// purges the stale routes itself when the session comes up (RFC 4724 Section
// 4.2), and the scenario would say nothing about the engine's purge.
func requireGRMemberASChangeForwarding(log string) error {
	if strings.Contains(log, grMemberASChangeForwardingClear) {
		return errors.New("FRR sent a Graceful Restart capability with the Forwarding State bit clear")
	}
	if !strings.Contains(log, grMemberASChangeForwardingSet) {
		return errors.New("FRR logged no Graceful Restart capability with the Forwarding State bit set for IPv4 unicast")
	}
	return nil
}

// requireGRMemberASChangeFirstUp decides Ze's row of the first router: the first
// session of the address, with the Restart Time the margin relies on.
func requireGRMemberASChangeFirstUp(detail *grRetentionPeerDetail) error {
	if detail.state != peerStateEstablished {
		return fmt.Errorf("ze's session is %q, want %s", detail.state, peerStateEstablished)
	}
	if detail.established != 1 {
		return fmt.Errorf("connections-established = %d, want 1", detail.established)
	}
	if !detail.hasGR {
		return errors.New("ze negotiated no Graceful Restart with the first router")
	}
	if detail.grRestartTime != grMemberASChangeRestartTime {
		return fmt.Errorf("the first router's restart-time = %d, want %d", detail.grRestartTime, grMemberASChangeRestartTime)
	}
	return nil
}

// requireGRMemberASChangeLost decides whether Ze lost the first router without a
// NOTIFICATION in either direction. RFC 4724 Section 4 retains nothing after one.
func requireGRMemberASChangeLost(detail *grRetentionPeerDetail) error {
	if detail.state == peerStateEstablished {
		return errors.New("ze's session is still established after the kill")
	}
	if detail.dropped != 1 {
		return fmt.Errorf("connections-dropped = %d, want 1", detail.dropped)
	}
	if detail.notificationsReceived != 0 {
		return fmt.Errorf("ze received %d NOTIFICATION messages, want 0", detail.notificationsReceived)
	}
	if detail.notificationsSent != 0 {
		return fmt.Errorf("ze sent %d NOTIFICATION messages, want 0", detail.notificationsSent)
	}
	return nil
}

// requireGRMemberASChangeRetained decides Ze's RIB status after the loss: the one
// route is stale, and the retention runs with the Restart Time the router sent.
func requireGRMemberASChangeRetained(status grRetentionRIBStatus) error {
	if status.staleRoutes != 1 {
		return fmt.Errorf("stale-routes = %d, want 1", status.staleRoutes)
	}
	if status.grRestartTime == nil {
		return errors.New("ze's RIB status names no retention (gr-state) for the address")
	}
	if *status.grRestartTime != grMemberASChangeRestartTime {
		return fmt.Errorf("the retention's restart-time = %d, want %d", *status.grRestartTime, grMemberASChangeRestartTime)
	}
	return nil
}

// requireGRMemberASChangeSecondUp decides Ze's row of the second router. Two
// sessions on one row say that Ze kept the member, so the end of its idle time
// removed nothing. A count of 0 End-of-RIB markers says that none reached bgp-gr,
// which purges the stale routes when one does (RFC 4724 Section 4.2).
func requireGRMemberASChangeSecondUp(detail *grRetentionPeerDetail) error {
	if detail.state != peerStateEstablished {
		return fmt.Errorf("ze's session is %q, want %s", detail.state, peerStateEstablished)
	}
	if detail.established != 2 {
		return fmt.Errorf("connections-established = %d, want 2", detail.established)
	}
	if detail.dropped != 1 {
		return fmt.Errorf("connections-dropped = %d, want 1", detail.dropped)
	}
	if detail.eorReceived != 0 {
		return fmt.Errorf("eor-received = %d, want 0: an End-of-RIB also ends the retention", detail.eorReceived)
	}
	return nil
}

// requireGRMemberASChangeMargin refuses a run that lasted as long as the Restart
// Time. elapsed counts from before the kill, so it is at least as long as any
// timer that the loss started has run.
func requireGRMemberASChangeMargin(elapsed time.Duration) error {
	limit := time.Duration(grMemberASChangeRestartTime) * time.Second
	if elapsed >= limit {
		return fmt.Errorf("the routes of the first router were gone %s after its loss, and its restart time is %s: the expiry explains it too", elapsed, limit)
	}
	return nil
}
