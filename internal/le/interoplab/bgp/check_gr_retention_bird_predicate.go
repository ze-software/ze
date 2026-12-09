// Design: docs/architecture/testing/interop.md -- pure predicates for BIRD 3 Graceful Restart retention.
// Related: check_gr_retention_bird.go -- the checker body these predicates decide for.
// Related: check_gr_retention_bird_test.go -- unit tests exercising both polarities of each predicate.
package bgp

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	grRetentionBIRDHost uint8 = 4

	grRetentionBIRDRestartTime uint16 = 120
	grRetentionStaleLevelGR    uint8  = 1

	grRetentionPrefix1 = "10.47.1.0/24"
	grRetentionPrefix2 = "10.47.2.0/24"
	grRetentionPrefix3 = "10.47.3.0/24"

	grRetentionLogLinesMax = 20000
	grRetentionSessionLog  = `"session closed"`
)

var (
	grRetentionInitialPrefixes = []string{grRetentionPrefix1, grRetentionPrefix2, grRetentionPrefix3}
	grRetentionAfterPrefixes   = []string{grRetentionPrefix1, grRetentionPrefix2}
)

// zeGRRetentionPeerDetail is the subset of Ze's `show bgp | limit peer <address> | extensive`
// JSON answer produced by handleBgpOverview (cmd/peer/summary.go). Pointer fields
// ensure missing counters fail closed instead of defaulting to zero.
type zeGRRetentionPeerDetail struct {
	Address     string  `json:"address"`
	State       *string `json:"state"`
	PeerState   *string `json:"peer-state"`
	Established *uint64 `json:"connections-established"`
	Dropped     *uint64 `json:"connections-dropped"`
	EORReceived *uint64 `json:"eor-received"`
	Messages    *struct {
		Received *struct {
			Notifications *uint64 `json:"notifications"`
		} `json:"received"`
		Sent *struct {
			Notifications *uint64 `json:"notifications"`
		} `json:"sent"`
	} `json:"messages"`
	LastNotification *struct {
		Direction string `json:"direction"`
		Code      uint8  `json:"code"`
		Subcode   uint8  `json:"subcode"`
	} `json:"last-notification"`
	Capabilities *struct {
		GracefulRestart *struct {
			RestartTime *uint16 `json:"restart-time"`
		} `json:"graceful-restart"`
	} `json:"capabilities"`
}

// grRetentionPeerDetail is Ze's decoded peer detail snapshot for the BIRD peer.
type grRetentionPeerDetail struct {
	state                 string
	established           uint64
	dropped               uint64
	eorReceived           uint64
	notificationsReceived uint64
	notificationsSent     uint64
	hasLastNotification   bool
	lastNotifDirection    string
	lastNotifCode         uint8
	lastNotifSubcode      uint8
	hasGR                 bool
	grRestartTime         uint16
}

// decodeGRRetentionPeerDetail decodes Ze's `show bgp | limit peer <address> | extensive`
// JSON answer and refuses any missing peer entry or omitted counter.
func decodeGRRetentionPeerDetail(output, address string) (grRetentionPeerDetail, error) {
	var document struct {
		Peers []zeGRRetentionPeerDetail `json:"peers"`
	}
	if err := json.Unmarshal([]byte(output), &document); err != nil {
		return grRetentionPeerDetail{}, fmt.Errorf("decode ze peer detail JSON: %w", err)
	}
	if document.Peers == nil {
		return grRetentionPeerDetail{}, errors.New("ze peer detail JSON omits peers list")
	}
	var (
		row   zeGRRetentionPeerDetail
		found bool
	)
	for _, entry := range document.Peers {
		if entry.Address == address {
			row, found = entry, true
			break
		}
	}
	if !found {
		return grRetentionPeerDetail{}, fmt.Errorf("ze peer detail JSON omits peer %s", address)
	}
	state := ""
	if row.PeerState != nil && *row.PeerState != "" {
		state = *row.PeerState
	} else if row.State != nil {
		state = *row.State
	}
	if state == "" {
		return grRetentionPeerDetail{}, fmt.Errorf("ze peer detail for %s omits state", address)
	}
	if row.Established == nil {
		return grRetentionPeerDetail{}, fmt.Errorf("ze peer detail for %s omits connections-established", address)
	}
	if row.Dropped == nil {
		return grRetentionPeerDetail{}, fmt.Errorf("ze peer detail for %s omits connections-dropped", address)
	}
	if row.EORReceived == nil {
		return grRetentionPeerDetail{}, fmt.Errorf("ze peer detail for %s omits eor-received", address)
	}
	if row.Messages == nil {
		return grRetentionPeerDetail{}, fmt.Errorf("ze peer detail for %s omits messages", address)
	}
	if row.Messages.Received == nil {
		return grRetentionPeerDetail{}, fmt.Errorf("ze peer detail for %s omits messages.received", address)
	}
	if row.Messages.Received.Notifications == nil {
		return grRetentionPeerDetail{}, fmt.Errorf("ze peer detail for %s omits messages.received.notifications", address)
	}
	if row.Messages.Sent == nil {
		return grRetentionPeerDetail{}, fmt.Errorf("ze peer detail for %s omits messages.sent", address)
	}
	if row.Messages.Sent.Notifications == nil {
		return grRetentionPeerDetail{}, fmt.Errorf("ze peer detail for %s omits messages.sent.notifications", address)
	}
	detail := grRetentionPeerDetail{
		state:                 state,
		established:           *row.Established,
		dropped:               *row.Dropped,
		eorReceived:           *row.EORReceived,
		notificationsReceived: *row.Messages.Received.Notifications,
		notificationsSent:     *row.Messages.Sent.Notifications,
	}
	if row.LastNotification != nil {
		detail.hasLastNotification = true
		detail.lastNotifDirection = row.LastNotification.Direction
		detail.lastNotifCode = row.LastNotification.Code
		detail.lastNotifSubcode = row.LastNotification.Subcode
	}
	if row.Capabilities != nil && row.Capabilities.GracefulRestart != nil && row.Capabilities.GracefulRestart.RestartTime != nil {
		detail.hasGR = true
		detail.grRestartTime = *row.Capabilities.GracefulRestart.RestartTime
	}
	return detail, nil
}

// requireGRRetentionNoNotification proves no BGP NOTIFICATION was sent or
// received on the BIRD session (RFC 4724 Section 4; spec R-7).
func requireGRRetentionNoNotification(detail grRetentionPeerDetail) error {
	if detail.notificationsReceived != 0 {
		return fmt.Errorf("ze received %d NOTIFICATION(s) from BIRD, want 0", detail.notificationsReceived)
	}
	if detail.notificationsSent != 0 {
		return fmt.Errorf("ze sent %d NOTIFICATION(s) to BIRD, want 0", detail.notificationsSent)
	}
	if detail.hasLastNotification {
		return fmt.Errorf("ze recorded last-notification (%s %d/%d) on BIRD session, want none",
			detail.lastNotifDirection, detail.lastNotifCode, detail.lastNotifSubcode)
	}
	return nil
}

// requireGRRetentionCleanTCPDropLogs proves Ze's own logs recorded the BIRD
// session closing with reason=tcp-failure and zero NOTIFICATION lines (R-7).
func requireGRRetentionCleanTCPDropLogs(logs, birdAddress string) error {
	var peerBuf textbuf.Buffer
	peerToken := peerBuf.Str("peer=").Str(birdAddress).String()
	var tcpBuf textbuf.Buffer
	tcpReasonUnquoted := tcpBuf.Str("reason=").Str(rpc.ReasonTCPFailure).String()
	var tcpQuotedBuf textbuf.Buffer
	tcpReasonQuoted := tcpQuotedBuf.Str(`reason="`).Str(rpc.ReasonTCPFailure).Byte('"').String()
	var notifBuf textbuf.Buffer
	notifReasonUnquoted := notifBuf.Str("reason=").Str(rpc.ReasonNotification).String()
	var notifQuotedBuf textbuf.Buffer
	notifReasonQuoted := notifQuotedBuf.Str(`reason="`).Str(rpc.ReasonNotification).Byte('"').String()

	sawCleanClose := false
	for line := range strings.SplitSeq(logs, "\n") {
		lower := strings.ToLower(line)
		if strings.Contains(lower, "notification received") {
			return fmt.Errorf("ze logged a received NOTIFICATION: %s", strings.TrimSpace(line))
		}
		if strings.Contains(lower, "notification sent") {
			return fmt.Errorf("ze logged a sent NOTIFICATION: %s", strings.TrimSpace(line))
		}
		if strings.Contains(lower, "sent notification") {
			return fmt.Errorf("ze logged a sent NOTIFICATION: %s", strings.TrimSpace(line))
		}
		if !strings.Contains(line, grRetentionSessionLog) {
			continue
		}
		if !strings.Contains(line, peerToken) {
			continue
		}
		if strings.Contains(line, notifReasonUnquoted) {
			return fmt.Errorf("ze closed BIRD session with NOTIFICATION: %s", strings.TrimSpace(line))
		}
		if strings.Contains(line, notifReasonQuoted) {
			return fmt.Errorf("ze closed BIRD session with NOTIFICATION: %s", strings.TrimSpace(line))
		}
		if strings.Contains(line, tcpReasonUnquoted) {
			sawCleanClose = true
		}
		if strings.Contains(line, tcpReasonQuoted) {
			sawCleanClose = true
		}
	}
	if !sawCleanClose {
		return fmt.Errorf("ze logs show no tcp-failure session closed line for peer %s", birdAddress)
	}
	return nil
}

// zeGRRetentionRIBStatus is the subset of Ze's `show bgp rib | status` JSON
// answer produced by statusWithPrefixCounts (plugins/rib/rib_commands.go).
type zeGRRetentionRIBStatus struct {
	Running     *bool `json:"running"`
	RoutesIn    *int  `json:"routes-in"`
	StaleRoutes *int  `json:"stale-routes"`
	RouteCounts []struct {
		Address string `json:"address"`
		In      *int   `json:"in"`
	} `json:"route-counts"`
	GRState []struct {
		Address     *string `json:"address"`
		RestartTime *uint16 `json:"restart-time"`
	} `json:"gr-state"`
}

// grRetentionRIBStatus is Ze's decoded `show bgp rib | status` snapshot for the
// BIRD peer. Pointer fields keep absent entries distinct from zero values.
type grRetentionRIBStatus struct {
	routesIn      int
	staleRoutes   int
	peerRoutesIn  *int
	grRestartTime *uint16
}

// decodeGRRetentionRIBStatus decodes `show bgp rib | status` and refuses any
// missing required counter or non-running RIB answer.
func decodeGRRetentionRIBStatus(output, birdAddress string) (grRetentionRIBStatus, error) {
	var raw zeGRRetentionRIBStatus
	if err := json.Unmarshal([]byte(output), &raw); err != nil {
		return grRetentionRIBStatus{}, fmt.Errorf("decode ze rib status JSON: %w", err)
	}
	if raw.Running == nil {
		return grRetentionRIBStatus{}, errors.New("ze rib status omits running field")
	}
	if !*raw.Running {
		return grRetentionRIBStatus{}, errors.New("ze rib status reports running=false")
	}
	if raw.RoutesIn == nil {
		return grRetentionRIBStatus{}, errors.New("ze rib status omits routes-in")
	}
	if raw.StaleRoutes == nil {
		return grRetentionRIBStatus{}, errors.New("ze rib status omits stale-routes")
	}
	if raw.RouteCounts == nil {
		return grRetentionRIBStatus{}, errors.New("ze rib status omits route-counts")
	}
	status := grRetentionRIBStatus{
		routesIn:    *raw.RoutesIn,
		staleRoutes: *raw.StaleRoutes,
	}
	for _, count := range raw.RouteCounts {
		if count.Address == birdAddress && count.In != nil {
			in := *count.In
			status.peerRoutesIn = &in
			break
		}
	}
	for _, entry := range raw.GRState {
		if entry.Address == nil {
			continue
		}
		if *entry.Address != birdAddress {
			continue
		}
		if entry.RestartTime == nil {
			return grRetentionRIBStatus{}, fmt.Errorf("ze rib status gr-state for %s omits restart-time", birdAddress)
		}
		restartTime := *entry.RestartTime
		status.grRestartTime = &restartTime
		break
	}
	return status, nil
}

// requireGRRetentionRIBStatus checks exact routes-in, per-peer in count,
// stale-routes count, and GR state presence or absence.
func requireGRRetentionRIBStatus(status grRetentionRIBStatus, wantRoutes, wantStale int, wantGRState bool, wantRestartTime uint16) error {
	if status.routesIn != wantRoutes {
		return fmt.Errorf("rib status routes-in = %d, want %d", status.routesIn, wantRoutes)
	}
	if status.peerRoutesIn == nil {
		return fmt.Errorf("rib status route-counts omits BIRD peer (want in=%d)", wantRoutes)
	}
	if *status.peerRoutesIn != wantRoutes {
		return fmt.Errorf("rib status route-counts[bird].in = %d, want %d", *status.peerRoutesIn, wantRoutes)
	}
	if status.staleRoutes != wantStale {
		return fmt.Errorf("rib status stale-routes = %d, want %d", status.staleRoutes, wantStale)
	}
	if wantGRState {
		if status.grRestartTime == nil {
			return errors.New("rib status omits gr-state row for BIRD peer during restart window")
		}
		if *status.grRestartTime != wantRestartTime {
			return fmt.Errorf("rib status gr-state restart-time = %d, want %d", *status.grRestartTime, wantRestartTime)
		}
		return nil
	}
	if status.grRestartTime != nil {
		return fmt.Errorf("rib status still holds gr-state row (restart-time=%d), want none", *status.grRestartTime)
	}
	return nil
}

// zeGRRetentionReceivedRow is one route row from `show bgp rib | received`.
type zeGRRetentionReceivedRow struct {
	Peer       string               `json:"peer"`
	Direction  rpc.MessageDirection `json:"direction"`
	Prefix     string               `json:"prefix"`
	Family     string               `json:"family"`
	Stale      *bool                `json:"stale"`
	StaleLevel *uint8               `json:"stale-level"`
}

// requireGRRetentionReceivedRoutes verifies that `show bgp rib | received`
// holds exactly wantPrefixes from birdAddress with the expected stale marking
// (stale=true and stale-level=1 when wantStale is true; stale absent or false
// and stale-level absent or 0 when wantStale is false), and contains none of
// wantAbsent.
func requireGRRetentionReceivedRoutes(output, birdAddress string, wantPrefixes []string, wantStale bool, wantAbsent []string) error {
	var routes []zeGRRetentionReceivedRow
	if err := decodeZePipedRows(output, zeRIBRowsKey, zePipeReceived, &routes); err != nil {
		return err
	}
	seen := make(map[string]zeGRRetentionReceivedRow, len(routes))
	peerRowCount := 0
	for _, route := range routes {
		if route.Peer != birdAddress {
			continue
		}
		if route.Direction != rpc.DirectionReceived {
			return fmt.Errorf("received route %s has direction %s, want %s", route.Prefix, route.Direction, rpc.DirectionReceived)
		}
		if route.Family != zeIPv4Unicast {
			return fmt.Errorf("received route %s has unexpected family %q, want %s", route.Prefix, route.Family, zeIPv4Unicast)
		}
		if _, duplicate := seen[route.Prefix]; duplicate {
			return fmt.Errorf("received RIB holds duplicate route for %s from %s", route.Prefix, birdAddress)
		}
		seen[route.Prefix] = route
		peerRowCount++
	}
	for _, absent := range wantAbsent {
		if _, present := seen[absent]; present {
			return fmt.Errorf("received RIB still holds un-purged route %s from %s", absent, birdAddress)
		}
	}
	for _, prefix := range wantPrefixes {
		route, found := seen[prefix]
		if !found {
			return fmt.Errorf("received RIB is missing %s from %s", prefix, birdAddress)
		}
		if err := requireGRRetentionRowStale(route, wantStale); err != nil {
			return err
		}
	}
	if peerRowCount != len(wantPrefixes) {
		return fmt.Errorf("received RIB holds %d routes from %s, want %d", peerRowCount, birdAddress, len(wantPrefixes))
	}
	return nil
}

func requireGRRetentionRowStale(route zeGRRetentionReceivedRow, wantStale bool) error {
	isStale := route.Stale != nil && *route.Stale
	staleLevel := uint8(0)
	if route.StaleLevel != nil {
		staleLevel = *route.StaleLevel
	}
	if wantStale {
		if !isStale {
			return fmt.Errorf("route %s is not marked stale (stale=%t)", route.Prefix, isStale)
		}
		if staleLevel != grRetentionStaleLevelGR {
			return fmt.Errorf("route %s has stale-level=%d, want %d", route.Prefix, staleLevel, grRetentionStaleLevelGR)
		}
		return nil
	}
	if isStale {
		return fmt.Errorf("route %s is still marked stale (stale=true, stale-level=%d)", route.Prefix, staleLevel)
	}
	if staleLevel != 0 {
		return fmt.Errorf("route %s still carries stale-level=%d, want 0", route.Prefix, staleLevel)
	}
	return nil
}
