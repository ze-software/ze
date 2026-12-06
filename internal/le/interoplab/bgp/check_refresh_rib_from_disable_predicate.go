// Design: docs/architecture/testing/interop.md -- reactor-answered ROUTE-REFRESH for a peer with rib from disable, judged by FRR.
// Related: check_refresh_rib_from_disable.go -- the checker body these predicates decide for.
// Related: check_rfc_predicate.go -- frrDecodeFields, the FRR decode-line matcher reused here.
// Related: check_route_refresh_prepend_predicate.go -- decodeRefreshCounters and refreshAnswered, the counter fence reused here.
package bgp

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

const frrDeniedMarker = "DENIED"

// frrDecodedAcceptedAnnouncement reports whether log holds an FRR 10.7.1
// `debug bgp updates in` decode line from peer for prefix that is an accepted
// announcement rather than a withdrawal (`withdrawn`, bgp_withdraw) or a
// denied update (`DENIED`, bgp_update).
func frrDecodedAcceptedAnnouncement(log, peer, prefix string) bool {
	for line := range strings.SplitSeq(log, "\n") {
		fields := frrDecodeFields(line, peer, prefix)
		if fields == nil {
			continue
		}
		if slices.Contains(fields, frrWithdrawnMarker) {
			continue
		}
		if slices.Contains(fields, frrDeniedMarker) {
			continue
		}
		return true
	}
	return false
}

// requireRefreshRIBFromDisableDecoded proves that log (either the initial
// receive log before the clear or the append-only tail written after the
// clear) contains an accepted announcement decode from peer for every expected
// route class: configured static, default-originate, and standing direct-origin.
func requireRefreshRIBFromDisableDecoded(log, peer string) error {
	if strings.TrimSpace(log) == "" {
		return errors.New("FRR's log holds no decode lines for ze")
	}
	var missing []string
	for _, prefix := range refreshRIBFromDisablePrefixes {
		if !frrDecodedAcceptedAnnouncement(log, peer, prefix) {
			missing = append(missing, prefix)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("FRR's log holds no accepted announcement decode from %s for %s", peer, strings.Join(missing, ", "))
	}
	return nil
}

// requireRefreshRIBFromDisableSessionUnchanged refuses any session drop or
// re-establishment between before and now, because a fresh session sends the
// initial routes again and would pass the post-clear log check without a
// ROUTE-REFRESH answer.
func requireRefreshRIBFromDisableSessionUnchanged(before, now refreshCounters) error {
	if now.sessions != before.sessions {
		return fmt.Errorf("FRR counts %d established sessions with ze, was %d: the session restarted", now.sessions, before.sessions)
	}
	if now.drops != before.drops {
		return fmt.Errorf("FRR counts %d dropped sessions with ze, was %d", now.drops, before.drops)
	}
	return nil
}
