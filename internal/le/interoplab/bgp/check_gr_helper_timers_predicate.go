// Design: docs/architecture/testing/interop.md -- what Ze keeps of a neighbor that restarts, for how long, and what its clients hold.
// Related: check_gr_helper_timers.go -- the checker that collects the observations judged here.
// Related: check_gr_retention_bird_predicate.go -- the decoders of Ze's peer row and RIB status.
// Related: check_gr_marker_order_predicate.go -- decodeGRMarkerSink, the record of a client.
// RFC: standards/rfc/short/rfc4724.md -- Section 4.2, the stale routes of a restarting neighbor.
// RFC: standards/rfc/short/rfc9494.md -- Section 4.2, the long-lived stale time.
package bgp

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	// grHelperRestartTime is the Restart Time of the first configuration, in seconds. It
	// governs the first loss. grHelperAfterRestartTime is that of the second one.
	grHelperRestartTime      uint16 = 120
	grHelperAfterRestartTime uint16 = 10

	// grHelperStaleTime is the long-lived stale time that the neighbor announces, in
	// seconds, and grHelperStaleLimit the max-stale-time of ze.conf.
	grHelperStaleTime  uint32 = 3600
	grHelperStaleLimit uint32 = 20

	// grHelperPastRestartTime is how long after the end of the Restart Time the routes
	// are read again. It is longer than the five seconds that bgp-rib adds to it.
	grHelperPastRestartTime = 10 * time.Second
	// grHelperLimitMargin is how late Ze may be seen to hold a route past the limit. Ze
	// repeats a removal that a plugin refused, and its first five pauses add up to 31
	// seconds (owedRemovalPauseMin, bgp-gr). The limit and the margin together stay below
	// grHelperTimeout, so waitLimit still sees a removal that is too late, and far below
	// grHelperStaleTime.
	grHelperLimitMargin = 45 * time.Second

	grHelperStaleLevelLongLived uint8 = 2

	// grHelperPath is the AS_PATH of a route of the restarting neighbor at a client. The
	// neighbor prepends its AS once more, so the route of the second source is better.
	// Neither a route server nor a reflector adds the AS of Ze.
	grHelperPath = "65002 65002"
	// grHelperSourcePath is the AS_PATH of the second source at a client.
	grHelperSourcePath = "65004"

	// grHelperLoweredLog is the message of logLoweredStaleTimes (bgp-gr), which writes it
	// at each loss of the neighbor. grHelperLosses is how often the checker kills it.
	grHelperLoweredLog = "long-lived stale time of the peer lowered to max-stale-time"
	grHelperLosses     = 2
)

// grHelperRoute is a route that a client of Ze is left with.
type grHelperRoute struct {
	prefix netip.Prefix
	path   string
}

// requireGRHelperClient judges the whole record of a client. It is left with the routes
// of held and no other one, and over its whole session it read one withdrawal of each
// prefix of withdrawn and of no other one. A withdrawal that a later announcement
// repairs is refused too: the client had no route in between.
func requireGRHelperClient(record string, held []grHelperRoute, withdrawn []netip.Prefix) error {
	events, err := decodeGRMarkerSink(record)
	if err != nil {
		return err
	}
	paths := make(map[netip.Prefix]string, len(held))
	gone := make(map[netip.Prefix]bool, len(withdrawn))
	for _, event := range events {
		if !event.withdrawn {
			paths[event.prefix] = event.path
			continue
		}
		if !slices.Contains(withdrawn, event.prefix) {
			return fmt.Errorf("the client read a withdrawal of %s, which it must keep", event.prefix)
		}
		if gone[event.prefix] {
			return fmt.Errorf("the client read a second withdrawal of %s", event.prefix)
		}
		delete(paths, event.prefix)
		gone[event.prefix] = true
	}
	if err := requireGRMarkerPrefixes("the client read withdrawals", gone, withdrawn); err != nil {
		return err
	}
	for _, route := range held {
		path, found := paths[route.prefix]
		if !found {
			return fmt.Errorf("the client holds no route for %s, want AS_PATH %q", route.prefix, route.path)
		}
		if path != route.path {
			return fmt.Errorf("the client holds %s with AS_PATH %q, want %q", route.prefix, path, route.path)
		}
	}
	if len(paths) != len(held) {
		return fmt.Errorf("the client holds %d routes, want %d: %v", len(paths), len(held), paths)
	}
	return nil
}

// grHelperUp is what Ze's row of the neighbor must say of one session.
type grHelperUp struct {
	established uint64
	restartTime uint16
	// endOfRIB is how many End-of-RIB markers Ze has counted over all sessions.
	endOfRIB uint64
}

// requireGRHelperUp judges Ze's row of the neighbor while its session is up.
func requireGRHelperUp(detail *grRetentionPeerDetail, want grHelperUp) error {
	if detail.state != peerStateEstablished {
		return fmt.Errorf("ze's session with the neighbor is %q, want %s", detail.state, peerStateEstablished)
	}
	if detail.established != want.established {
		return fmt.Errorf("connections-established = %d, want %d", detail.established, want.established)
	}
	if detail.dropped != want.established-1 {
		return fmt.Errorf("connections-dropped = %d, want %d", detail.dropped, want.established-1)
	}
	if !detail.hasGR {
		return errors.New("ze negotiated no graceful restart with the neighbor")
	}
	if detail.grRestartTime != want.restartTime {
		return fmt.Errorf("the neighbor's restart-time = %d, want %d", detail.grRestartTime, want.restartTime)
	}
	if detail.eorReceived != want.endOfRIB {
		return fmt.Errorf("eor-received = %d, want %d", detail.eorReceived, want.endOfRIB)
	}
	return requireGRRetentionNoNotification(*detail)
}

// requireGRHelperLost judges Ze's row after the neighbor was killed for the time losses:
// RFC 4724 Section 4 retains nothing after a NOTIFICATION.
func requireGRHelperLost(detail *grRetentionPeerDetail, losses uint64) error {
	if detail.state == peerStateEstablished {
		return errors.New("ze's session with the neighbor is still established after the kill")
	}
	if detail.dropped != losses {
		return fmt.Errorf("connections-dropped = %d, want %d", detail.dropped, losses)
	}
	return requireGRRetentionNoNotification(*detail)
}

// requireGRHelperReturned refuses a neighbor that came back after its Restart Time.
// elapsed counts from before the kill. Ze then removed the routes rightly, and the rest
// of the run would say nothing.
func requireGRHelperReturned(elapsed time.Duration) error {
	limit := time.Duration(grHelperRestartTime) * time.Second
	if elapsed >= limit {
		return fmt.Errorf("the neighbor was back %s after its loss, want less than its restart time of %s: the lab was too slow, and nothing is proven", elapsed, limit)
	}
	return nil
}

// grHelperReceived answers the rows that Ze received from peer, by prefix.
func grHelperReceived(output, peer string) (map[string]*zeBGPRouteRow, error) {
	routes, err := decodeZeBGPRoutes(output, zePipeReceived)
	if err != nil {
		return nil, err
	}
	rows := make(map[string]*zeBGPRouteRow, len(routes))
	for index := range routes {
		row := &routes[index]
		if row.Attributes.Peer != peer {
			continue
		}
		if row.Attributes.Direction != rpc.DirectionReceived {
			return nil, fmt.Errorf("the received row of %s has direction %s", row.Prefix, row.Attributes.Direction)
		}
		rows[row.Prefix] = row
	}
	return rows, nil
}

// requireGRHelperLongLived requires that Ze holds each prefix from peer, and no other
// one, in its long-lived stale period.
func requireGRHelperLongLived(output, peer string, prefixes []string) error {
	rows, err := grHelperReceived(output, peer)
	if err != nil {
		return err
	}
	for _, prefix := range prefixes {
		row, found := rows[prefix]
		if !found {
			return fmt.Errorf("ze no longer holds %s from %s, want it long-lived stale", prefix, peer)
		}
		if row.Attributes.StaleLevel == nil {
			return fmt.Errorf("ze holds %s from %s with no stale-level, want %d", prefix, peer, grHelperStaleLevelLongLived)
		}
		if *row.Attributes.StaleLevel != grHelperStaleLevelLongLived {
			return fmt.Errorf("ze holds %s from %s at stale-level %d, want %d", prefix, peer, *row.Attributes.StaleLevel, grHelperStaleLevelLongLived)
		}
	}
	if len(rows) != len(prefixes) {
		return fmt.Errorf("ze holds %d routes from %s, want %d", len(rows), peer, len(prefixes))
	}
	return nil
}

// requireGRHelperGone requires that Ze holds no route from peer. The route witness of
// another neighbor must be in the same answer, which proves that the table was read.
func requireGRHelperGone(output, peer, witnessPeer, witness string) error {
	others, err := grHelperReceived(output, witnessPeer)
	if err != nil {
		return err
	}
	if others[witness] == nil {
		return fmt.Errorf("the answer lacks %s from %s, so it proves no absence", witness, witnessPeer)
	}
	rows, err := grHelperReceived(output, peer)
	if err != nil {
		return err
	}
	if len(rows) != 0 {
		return fmt.Errorf("ze still holds %d routes from %s, want none", len(rows), peer)
	}
	return nil
}

// grHelperExpiry is when the checker saw the end of the long-lived period. Ze saw the
// loss between lost and down. held is the start of the last query that still showed the
// routes, and gone the end of the first one that did not.
type grHelperExpiry struct {
	lost, down, held, gone time.Time
}

// requireGRHelperLimit requires that the routes went at the limit of Ze, counted from
// the end of the Restart Time, and not at the time that the neighbor asked for.
//
// RFC 9494 Section 4.2: "The interval for which they are retained is limited by the sum
// of the Restart Time in the received Graceful Restart Capability and the Long-Lived
// Stale Time in the received Long-Lived Graceful Restart Capability".
func requireGRHelperLimit(expiry *grHelperExpiry) error {
	limit := time.Duration(grHelperAfterRestartTime)*time.Second + time.Duration(grHelperStaleLimit)*time.Second
	if early := expiry.gone.Sub(expiry.lost); early < limit {
		return fmt.Errorf("the routes were gone %s after the loss, want at least %s", early, limit)
	}
	if late := expiry.held.Sub(expiry.down); late > limit+grHelperLimitMargin {
		return fmt.Errorf("ze still held the routes %s after the loss, want at most %s", late, limit+grHelperLimitMargin)
	}
	return nil
}

// requireGRHelperLoweredLog requires a log line for each loss that names the neighbor, the
// family, the time it asked for and the limit of Ze. One line is not enough: the first loss
// writes it, and the routes enter their long-lived period only after the second.
func requireGRHelperLoweredLog(logs, peer string) error {
	var text textbuf.Buffer
	fields := []string{
		text.Reset().Str("peer=").Str(peer).String(),
		text.Reset().Str("family=").Str(zeIPv4Unicast).String(),
		text.Reset().Str("received-seconds=").Uint32(grHelperStaleTime).String(),
		text.Reset().Str("limit-seconds=").Uint32(grHelperStaleLimit).String(),
	}
	last, matched := "", 0
	for line := range strings.SplitSeq(logs, "\n") {
		plain := strings.ReplaceAll(line, `"`, "")
		if !strings.Contains(plain, grHelperLoweredLog) {
			continue
		}
		last = plain
		words := strings.Fields(plain)
		if slices.ContainsFunc(fields, func(field string) bool { return !slices.Contains(words, field) }) {
			continue
		}
		matched++
	}
	if last == "" {
		return errors.New("ze did not log that it lowered the long-lived stale time")
	}
	if matched < grHelperLosses {
		return fmt.Errorf("ze logged %d lines with the fields %q, want one for each of %d losses. The last line is %q", matched, fields, grHelperLosses, last)
	}
	return nil
}
