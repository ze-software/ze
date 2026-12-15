// Design: docs/architecture/testing/interop.md -- a peer's received route count across an FRR enhanced route refresh.
// Related: check_enhanced_refresh_count.go -- the runner that applies these decisions.
package bgp

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// enhancedRefreshZeRow is what the checker reads of FRR's row in Ze's
// `show bgp peer` answer. The counts are pointers so an absent field is
// refused rather than read as zero.
type enhancedRefreshZeRow struct {
	Address        string  `json:"address"`
	PeerState      string  `json:"peer-state"`
	RoutesReceived *uint64 `json:"routes-received"`
	Established    *uint64 `json:"connections-established"`
}

// enhancedRefreshCounts is one observation of both ends: Ze's row for FRR and
// FRR's count of the routes it advertises to Ze.
type enhancedRefreshCounts struct {
	Ze            enhancedRefreshZeRow
	FRRAdvertised uint64
}

// decodeEnhancedRefreshZeRow reads the row of the peer at address from Ze's
// `show bgp peer` JSON answer, and refuses an answer without that row or
// without its routes-received and connections-established counts.
func decodeEnhancedRefreshZeRow(output, address string) (enhancedRefreshZeRow, error) {
	rows, err := decodeZePeerRows[enhancedRefreshZeRow](output)
	if err != nil {
		return enhancedRefreshZeRow{}, fmt.Errorf("show bgp peer did not answer its peer rows: %w", err)
	}
	for _, row := range rows {
		if row.Address != address {
			continue
		}
		if row.RoutesReceived == nil {
			return enhancedRefreshZeRow{}, fmt.Errorf("ze's row for %s omits routes-received", address)
		}
		if row.Established == nil {
			return enhancedRefreshZeRow{}, fmt.Errorf("ze's row for %s omits connections-established", address)
		}
		return row, nil
	}
	return enhancedRefreshZeRow{}, fmt.Errorf("show bgp peer has no row for %s", address)
}

// decodeFRRAdvertisedCount reads totalPrefixCounter from FRR's
// `show bgp ipv4 unicast neighbors <ze> advertised-routes json`: the number of
// adj-out entries holding attributes for that neighbor, which FRR counts in
// show_adj_route (bgpd/bgp_route.c, FRR 10.7.1) and prints in peer_adj_routes.
func decodeFRRAdvertisedCount(output string) (uint64, error) {
	var answer struct {
		Total *uint64 `json:"totalPrefixCounter"`
	}
	if err := json.Unmarshal([]byte(output), &answer); err != nil {
		return 0, fmt.Errorf("FRR advertised-routes answer is not JSON: %w", err)
	}
	if answer.Total == nil {
		return 0, errors.New("FRR advertised-routes answer has no totalPrefixCounter")
	}
	return *answer.Total, nil
}

// String names the observation for a wait's timeout, which prints the last
// value it measured.
func (counts enhancedRefreshCounts) String() string {
	var text textbuf.Buffer
	text.Str("peer ").Str(counts.Ze.Address).Str(" peer-state ").Quoted(counts.Ze.PeerState)
	text.Str(" connections-established ")
	if counts.Ze.Established == nil {
		text.Str("absent")
	} else {
		text.Uint(*counts.Ze.Established)
	}
	text.Str(" routes-received ")
	if counts.Ze.RoutesReceived == nil {
		text.Str("absent")
	} else {
		text.Uint(*counts.Ze.RoutesReceived)
	}
	return text.Str(", FRR advertised ").Uint(counts.FRRAdvertised).String()
}

// verdict accepts the observation only when the first and only session is
// Established and Ze's routes-received and FRR's advertised count both equal
// want.
func (counts enhancedRefreshCounts) verdict(want uint64) error {
	if counts.Ze.PeerState != peerStateEstablished {
		return fmt.Errorf("ze's peer %s is %q, want %s", counts.Ze.Address, counts.Ze.PeerState, peerStateEstablished)
	}
	if counts.Ze.Established == nil {
		return fmt.Errorf("ze's row for %s omits connections-established", counts.Ze.Address)
	}
	if *counts.Ze.Established != 1 {
		return fmt.Errorf("ze's peer %s has connections-established %d, want the first session still up", counts.Ze.Address, *counts.Ze.Established)
	}
	if counts.Ze.RoutesReceived == nil {
		return fmt.Errorf("ze's row for %s omits routes-received", counts.Ze.Address)
	}
	if *counts.Ze.RoutesReceived != want {
		return fmt.Errorf("ze's routes-received for %s is %d, want %d", counts.Ze.Address, *counts.Ze.RoutesReceived, want)
	}
	if counts.FRRAdvertised != want {
		return fmt.Errorf("FRR advertises %d routes to Ze, want %d", counts.FRRAdvertised, want)
	}
	return nil
}

// enhancedRefreshRequested reads Ze's answer to `request bgp reset peer-group
// soft in`, and accepts it only when its one row asked the peer at address for
// a route refresh.
func enhancedRefreshRequested(output, address string) error {
	var answer struct {
		Peers []struct {
			Peer   string `json:"peer"`
			Action string `json:"action"`
			Result string `json:"result"`
			Reason string `json:"reason"`
		} `json:"peers"`
	}
	if err := json.Unmarshal([]byte(output), &answer); err != nil {
		return fmt.Errorf("ze's reset answer is not JSON: %w: %s", err, output)
	}
	if len(answer.Peers) != 1 {
		return fmt.Errorf("ze's reset answer holds %d peer rows, want the one FRR peer: %s", len(answer.Peers), output)
	}
	row := answer.Peers[0]
	if row.Peer != address {
		return fmt.Errorf("ze's reset answer names peer %q, want %s", row.Peer, address)
	}
	if row.Action != "route-refresh-request" {
		return fmt.Errorf("ze's reset answer took action %q, want route-refresh-request", row.Action)
	}
	if row.Result != "requested" {
		return fmt.Errorf("ze's reset answer is %q (%s), want requested", row.Result, row.Reason)
	}
	return nil
}
