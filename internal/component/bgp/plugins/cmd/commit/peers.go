// Design: docs/architecture/api/commands.md -- what each peer took of a named commit
// Overview: commit.go -- the commit actions
// Related: announce.go -- the sends that fill the report these rows come from

package commit

import (
	"net/netip"
	"slices"
	"strings"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// Keys of the rows that state what each peer took. The counts of a row are of
// withdrawals: the rows of jsonKeyAnnouncements state what was announced.
const (
	jsonKeyPeers       = "peers"
	jsonKeyAddress     = "address"
	jsonKeyName        = "name"
	jsonKeyState       = "state"
	jsonKeyUpdatesSent = "updates-sent"
	jsonKeyWaiting     = "withdrawals-waiting"
	jsonKeyRIBDecides  = "withdrawals-decided-by-rib"
	jsonKeyNotOwed     = "withdrawals-not-owed"
	jsonKeyRIBKeeps    = "withdrawals-kept-by-rib"
	jsonKeyLost        = "withdrawals-lost"
	jsonKeyEORLost     = "eor-lost"
)

// comparePeerRows orders rows by address, as numbers.
func comparePeerRows(a, b *bgptypes.PeerCommitResult) int {
	// An address that does not parse is the zero Addr, which sorts first.
	left, _ := netip.ParseAddr(a.Address)
	right, _ := netip.ParseAddr(b.Address)
	if order := left.Compare(right); order != 0 {
		return order
	}
	return strings.Compare(a.Address, b.Address)
}

// peerRows answers one row for each peer. withdrew says the commit held
// withdrawals: without one, a row carries no count of them.
func peerRows(peers []*bgptypes.PeerCommitResult, withdrew bool) []map[string]any {
	rows := make([]map[string]any, 0, len(peers))
	for _, p := range peers {
		row := map[string]any{
			jsonKeyAddress: p.Address,
			jsonKeyState:   p.State,
			jsonKeyEORSent: p.EORSent,
		}
		if withdrew {
			row[jsonKeyRoutesWdr] = p.RoutesWithdrawn
			row[jsonKeyUpdatesSent] = p.UpdatesSent
			row[jsonKeyWaiting] = p.RoutesWaiting
			row[jsonKeyRIBDecides] = p.RoutesDecidedByRIB
			row[jsonKeyNotOwed] = p.WithdrawalsNotOwed
			row[jsonKeyRIBKeeps] = p.WithdrawalsKeptByRIB
			row[jsonKeyLost] = p.RoutesLost
		}
		if p.Name != "" {
			row[jsonKeyName] = p.Name
		}
		if len(p.EORLost) > 0 {
			lost := make([]string, 0, len(p.EORLost))
			for _, fam := range p.EORLost {
				lost = append(lost, fam.String())
			}
			row[jsonKeyEORLost] = lost
		}
		if len(p.Reasons) > 0 {
			row[jsonKeyReasons] = p.Reasons
		}
		rows = append(rows, row)
	}
	return rows
}

// peerFailures answers one sentence part for each peer that lost work, with the
// reasons that are a loss. Work that waits is not one.
func peerFailures(peers []*bgptypes.PeerCommitResult) []string {
	var failures []string
	for _, p := range peers {
		if len(p.LossReasons) == 0 {
			continue
		}
		var part textbuf.Buffer
		part.Str(p.Address).Str(" (").Str(textbuf.Join(p.LossReasons, "; ")).Byte(')')
		failures = append(failures, part.String())
	}
	return failures
}

// addWithdrawalRetries adds the commands that withdraw again what each peer
// lost.
func (released *releasedRoutes) addWithdrawalRetries(sent *sentLines) {
	slices.SortFunc(released.report.Peers, comparePeerRows)
	for _, p := range released.report.Peers {
		if len(p.WithdrawalsLost) == 0 {
			continue
		}
		released.retries = append(released.retries, withdrawalRetries(p.Address, p.WithdrawalsLost, sent)...)
	}
}

// addEORRetries adds the commands that send again each End-of-RIB a peer lost.
func (released *releasedRoutes) addEORRetries() {
	slices.SortFunc(released.report.Peers, comparePeerRows)
	for _, p := range released.report.Peers {
		for _, fam := range p.EORLost {
			released.retries = append(released.retries, eorRetry(p.Address, fam))
		}
	}
}
