// Design: docs/architecture/testing/interop.md -- pure verdicts for the dormant BGP peer scenario.
// Related: check_local_address_dormant_frr.go -- the checker that runs the probes judged here.
// Related: check_local_address_dormant_frr_test.go -- unit tests exercising both polarities.
package bgp

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// zeLocalAddressDormantRow is the subset of one `show bgp peer` JSON row read
// by the dormant local-address scenario. Pointer fields ensure omitted keys
// fail closed rather than defaulting to zero.
type zeLocalAddressDormantRow struct {
	Address            string  `json:"address"`
	State              *string `json:"state"`
	PeerState          *string `json:"peer-state"`
	StateReason        *string `json:"state-reason"`
	ReasonDetail       string  `json:"reason-detail"`
	AdminDown          *bool   `json:"administrative-down"`
	Established        *uint64 `json:"connections-established"`
	Dropped            *uint64 `json:"connections-dropped"`
	EORReceived        *uint64 `json:"eor-received"`
	NegotiatedHoldTime *uint16 `json:"negotiated-hold-time"`
	LastNotification   *struct {
		Direction string `json:"direction"`
		Code      *uint8 `json:"code"`
		Subcode   *uint8 `json:"subcode"`
	} `json:"last-notification"`
}

// localAddressDormantZePeer is a validated snapshot of one Ze BGP peer row.
type localAddressDormantZePeer struct {
	state              string
	peerState          string
	stateReason        string
	reasonDetail       string
	adminDown          bool
	established        uint64
	dropped            uint64
	eorReceived        uint64
	hasHoldTime        bool
	negotiatedHoldTime uint16
	hasLastNotif       bool
	lastNotifDirection string
	lastNotifCode      uint8
	lastNotifSubcode   uint8
}

// decodeLocalAddressDormantZePeer decodes Ze's `show bgp peer | limit ip <addr>`
// JSON answer and refuses missing rows or omitted required fields.
func decodeLocalAddressDormantZePeer(output, address string) (localAddressDormantZePeer, error) {
	rows, err := decodeZePeerRows[zeLocalAddressDormantRow](output)
	if err != nil {
		return localAddressDormantZePeer{}, fmt.Errorf("decode ze peer JSON: %w", err)
	}
	var (
		row   zeLocalAddressDormantRow
		found bool
	)
	for _, entry := range rows {
		if entry.Address == address {
			row, found = entry, true
			break
		}
	}
	if !found {
		return localAddressDormantZePeer{}, fmt.Errorf("ze peer JSON omits peer %s", address)
	}
	if row.State == nil {
		return localAddressDormantZePeer{}, fmt.Errorf("ze peer %s omits state", address)
	}
	if row.PeerState == nil {
		return localAddressDormantZePeer{}, fmt.Errorf("ze peer %s omits peer-state", address)
	}
	if row.StateReason == nil {
		return localAddressDormantZePeer{}, fmt.Errorf("ze peer %s omits state-reason", address)
	}
	if row.AdminDown == nil {
		return localAddressDormantZePeer{}, fmt.Errorf("ze peer %s omits administrative-down", address)
	}
	if row.Established == nil {
		return localAddressDormantZePeer{}, fmt.Errorf("ze peer %s omits connections-established", address)
	}
	if row.Dropped == nil {
		return localAddressDormantZePeer{}, fmt.Errorf("ze peer %s omits connections-dropped", address)
	}
	if row.EORReceived == nil {
		return localAddressDormantZePeer{}, fmt.Errorf("ze peer %s omits eor-received", address)
	}
	peer := localAddressDormantZePeer{
		state:        *row.State,
		peerState:    *row.PeerState,
		stateReason:  *row.StateReason,
		reasonDetail: row.ReasonDetail,
		adminDown:    *row.AdminDown,
		established:  *row.Established,
		dropped:      *row.Dropped,
		eorReceived:  *row.EORReceived,
	}
	if row.NegotiatedHoldTime != nil {
		peer.hasHoldTime = true
		peer.negotiatedHoldTime = *row.NegotiatedHoldTime
	}
	if row.LastNotification != nil {
		if row.LastNotification.Code == nil {
			return localAddressDormantZePeer{}, fmt.Errorf("ze peer %s last-notification omits code", address)
		}
		if row.LastNotification.Subcode == nil {
			return localAddressDormantZePeer{}, fmt.Errorf("ze peer %s last-notification omits subcode", address)
		}
		peer.hasLastNotif = true
		peer.lastNotifDirection = row.LastNotification.Direction
		peer.lastNotifCode = *row.LastNotification.Code
		peer.lastNotifSubcode = *row.LastNotification.Subcode
	}
	return peer, nil
}

// localAddressDormantExpectedDetail formats the exact reason-detail text
// produced by addressWaitDetail in reactor/peer_local_address.go.
func localAddressDormantExpectedDetail(zeAddress string) string {
	var b textbuf.Buffer
	return b.Str("no interface has the local address ").Str(zeAddress).
		Str("; the peer starts when it is there").String()
}

// requireLocalAddressDormantZeUp verifies that Ze holds an Established session
// with frrAddress at the negotiated short hold timer and with the expected
// session, drop, and End-of-RIB counts.
func requireLocalAddressDormantZeUp(output, frrAddress string, minEstablished, minDropped, minEOR uint64) error {
	peer, err := decodeLocalAddressDormantZePeer(output, frrAddress)
	if err != nil {
		return err
	}
	if peer.state != peerStateEstablished {
		return fmt.Errorf("ze peer %s state is %q, want %s", frrAddress, peer.state, peerStateEstablished)
	}
	if peer.peerState != peerStateEstablished {
		return fmt.Errorf("ze peer %s peer-state is %q, want %s", frrAddress, peer.peerState, peerStateEstablished)
	}
	if peer.stateReason != localAddressDormantStateReasonNone {
		return fmt.Errorf("ze peer %s state-reason is %q, want %s", frrAddress, peer.stateReason, localAddressDormantStateReasonNone)
	}
	if peer.adminDown {
		return fmt.Errorf("ze peer %s is administratively down", frrAddress)
	}
	if !peer.hasHoldTime {
		return fmt.Errorf("ze peer %s omits negotiated-hold-time", frrAddress)
	}
	if peer.negotiatedHoldTime != localAddressDormantHoldTime {
		return fmt.Errorf("ze peer %s negotiated-hold-time is %d, want %d", frrAddress, peer.negotiatedHoldTime, localAddressDormantHoldTime)
	}
	if peer.established < minEstablished {
		return fmt.Errorf("ze peer %s connections-established is %d, want >= %d", frrAddress, peer.established, minEstablished)
	}
	if peer.dropped < minDropped {
		return fmt.Errorf("ze peer %s connections-dropped is %d, want >= %d", frrAddress, peer.dropped, minDropped)
	}
	if minDropped == 0 {
		if peer.dropped != 0 {
			return fmt.Errorf("ze peer %s connections-dropped is %d, want 0 before address removal", frrAddress, peer.dropped)
		}
	}
	if peer.eorReceived < minEOR {
		return fmt.Errorf("ze peer %s eor-received is %d, want >= %d", frrAddress, peer.eorReceived, minEOR)
	}
	return nil
}

// requireLocalAddressDormantZeWaiting verifies that after Ze's local address
// left eth0, the session ended by Hold Timer Expired (4/0) and Ze parked the
// peer in idle-hold with state-reason address-wait and the expected detail.
func requireLocalAddressDormantZeWaiting(output, frrAddress, zeAddress string) error {
	peer, err := decodeLocalAddressDormantZePeer(output, frrAddress)
	if err != nil {
		return err
	}
	if peer.state != localAddressDormantStateIdle {
		return fmt.Errorf("ze peer %s state is %q, want %s", frrAddress, peer.state, localAddressDormantStateIdle)
	}
	if peer.peerState != localAddressDormantPeerStateIdleHold {
		return fmt.Errorf("ze peer %s peer-state is %q, want %s", frrAddress, peer.peerState, localAddressDormantPeerStateIdleHold)
	}
	if peer.stateReason != localAddressDormantStateReasonWait {
		return fmt.Errorf("ze peer %s state-reason is %q, want %s", frrAddress, peer.stateReason, localAddressDormantStateReasonWait)
	}
	wantDetail := localAddressDormantExpectedDetail(zeAddress)
	if peer.reasonDetail != wantDetail {
		return fmt.Errorf("ze peer %s reason-detail is %q, want %q", frrAddress, peer.reasonDetail, wantDetail)
	}
	if peer.adminDown {
		return fmt.Errorf("ze peer %s is administratively down while waiting for address", frrAddress)
	}
	if peer.established != 1 {
		return fmt.Errorf("ze peer %s connections-established is %d, want 1", frrAddress, peer.established)
	}
	if peer.dropped != 1 {
		return fmt.Errorf("ze peer %s connections-dropped is %d, want 1", frrAddress, peer.dropped)
	}
	if !peer.hasLastNotif {
		return fmt.Errorf("ze peer %s omits last-notification; expected Hold Timer Expired (4/0)", frrAddress)
	}
	if peer.lastNotifCode != localAddressDormantHoldExpiredCode {
		return fmt.Errorf("ze peer %s last-notification code is %d/%d, want Hold Timer Expired (4/0)",
			frrAddress, peer.lastNotifCode, peer.lastNotifSubcode)
	}
	if peer.lastNotifSubcode != 0 {
		return fmt.Errorf("ze peer %s last-notification subcode is %d, want 0", frrAddress, peer.lastNotifSubcode)
	}
	switch peer.lastNotifDirection {
	case localAddressDormantNotifSent, localAddressDormantNotifSendFailed:
		return nil
	default:
		return fmt.Errorf("ze peer %s last-notification direction is %q, want %s or %s",
			frrAddress, peer.lastNotifDirection, localAddressDormantNotifSent, localAddressDormantNotifSendFailed)
	}
}

// frrLocalAddressDormantNeighbor is the subset of FRR 10.7.1's
// `show bgp neighbor <ze> json` read by this scenario.
type frrLocalAddressDormantNeighbor struct {
	BGPState               *string `json:"bgpState"`
	ConnectionsEstablished *uint64 `json:"connectionsEstablished"`
	ConnectionsDropped     *uint64 `json:"connectionsDropped"`
}

func decodeLocalAddressDormantFRRNeighbor(output, zeAddress string) (state string, established, dropped uint64, err error) {
	var neighbors map[string]frrLocalAddressDormantNeighbor
	if err := json.Unmarshal([]byte(output), &neighbors); err != nil {
		return "", 0, 0, fmt.Errorf("decode FRR neighbor JSON: %w", err)
	}
	neighbor, found := neighbors[zeAddress]
	if !found {
		return "", 0, 0, fmt.Errorf("FRR neighbor JSON omits neighbor %s", zeAddress)
	}
	if neighbor.BGPState == nil {
		return "", 0, 0, fmt.Errorf("FRR neighbor %s omits bgpState", zeAddress)
	}
	if *neighbor.BGPState == "" {
		return "", 0, 0, fmt.Errorf("FRR neighbor %s has empty bgpState", zeAddress)
	}
	if neighbor.ConnectionsEstablished == nil {
		return "", 0, 0, fmt.Errorf("FRR neighbor %s omits connectionsEstablished", zeAddress)
	}
	if neighbor.ConnectionsDropped == nil {
		return "", 0, 0, fmt.Errorf("FRR neighbor %s omits connectionsDropped", zeAddress)
	}
	return *neighbor.BGPState, *neighbor.ConnectionsEstablished, *neighbor.ConnectionsDropped, nil
}

// requireLocalAddressDormantFRRUp verifies that FRR reports Established for
// zeAddress with the expected session and drop counts.
func requireLocalAddressDormantFRRUp(output, zeAddress string, minEstablished, minDropped uint64) error {
	state, established, dropped, err := decodeLocalAddressDormantFRRNeighbor(output, zeAddress)
	if err != nil {
		return err
	}
	if state != stateEstablished {
		return fmt.Errorf("FRR neighbor %s bgpState is %q, want %s", zeAddress, state, stateEstablished)
	}
	if established < minEstablished {
		return fmt.Errorf("FRR neighbor %s connectionsEstablished is %d, want >= %d", zeAddress, established, minEstablished)
	}
	if dropped < minDropped {
		return fmt.Errorf("FRR neighbor %s connectionsDropped is %d, want >= %d", zeAddress, dropped, minDropped)
	}
	if minDropped == 0 {
		if dropped != 0 {
			return fmt.Errorf("FRR neighbor %s connectionsDropped is %d, want 0 before address removal", zeAddress, dropped)
		}
	}
	return nil
}

// requireLocalAddressDormantFRRDown verifies that FRR left Established for
// zeAddress after the hold timer expired and recorded at least one drop.
func requireLocalAddressDormantFRRDown(output, zeAddress string) error {
	state, established, dropped, err := decodeLocalAddressDormantFRRNeighbor(output, zeAddress)
	if err != nil {
		return err
	}
	if state == stateEstablished {
		return fmt.Errorf("FRR neighbor %s is still %s, want non-Established", zeAddress, stateEstablished)
	}
	if established != 1 {
		return fmt.Errorf("FRR neighbor %s connectionsEstablished is %d, want 1 while dormant", zeAddress, established)
	}
	if dropped < 1 {
		return fmt.Errorf("FRR neighbor %s connectionsDropped is %d, want >= 1", zeAddress, dropped)
	}
	return nil
}

// requireLocalAddressDormantZeRoute verifies that Ze's `show rib bgp | received`
// holds localAddressDormantPrefix from frrAddress in ipv4/unicast.
func requireLocalAddressDormantZeRoute(output, frrAddress string) error {
	routes, err := decodeZeBGPRoutes(output, zePipeReceived)
	if err != nil {
		return err
	}
	for index := range routes {
		route := &routes[index]
		if route.Attributes.Peer != frrAddress {
			continue
		}
		if route.Attributes.Direction != rpc.DirectionReceived {
			continue
		}
		if route.Family != zeIPv4Unicast {
			continue
		}
		if route.Prefix == localAddressDormantPrefix {
			return nil
		}
	}
	return fmt.Errorf("ze received RIB does not hold %s from %s", localAddressDormantPrefix, frrAddress)
}

// requireLocalAddressDormantZeRIBEmpty verifies that `show rib bgp | status`
// reports a running RIB with zero received routes after the session ended.
func requireLocalAddressDormantZeRIBEmpty(output string) error {
	var raw struct {
		Running  *bool `json:"running"`
		RoutesIn *int  `json:"routes-in"`
	}
	if err := json.Unmarshal([]byte(output), &raw); err != nil {
		return fmt.Errorf("decode ze rib status JSON: %w", err)
	}
	if raw.Running == nil {
		return errors.New("ze rib status omits running")
	}
	if !*raw.Running {
		return errors.New("ze rib status reports running=false")
	}
	if raw.RoutesIn == nil {
		return errors.New("ze rib status omits routes-in")
	}
	if *raw.RoutesIn != 0 {
		return fmt.Errorf("ze rib status routes-in is %d, want 0 while dormant", *raw.RoutesIn)
	}
	return nil
}
