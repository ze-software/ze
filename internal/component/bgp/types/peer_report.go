// Design: docs/architecture/api/commands.md -- the per-peer outcome of a route send
// Overview: types.go -- PeerCommitResult, the row this fills, and the reasons it carries

package types

import (
	"slices"

	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
)

// PeerReport states what route sends came to at each matched peer, for a caller
// that asks. It is an in-process value that no plugin transport carries. One
// report MAY serve several sends in turn, and then adds them up.
//
// A nil report records nothing: every method of it, and of the nil row it
// answers, does nothing, so a send nobody asks about pays one nil test.
// NOT safe for concurrent use.
type PeerReport struct {
	Peers     []*PeerCommitResult // One row per matched peer, in the order first met.
	byAddress map[string]*PeerCommitResult
}

// Offer opens the row of one matched peer, or finds it, and states that routes
// more routes are offered to it. Each of them MUST then be settled by a method
// of the row, or Close counts it as lost when the send failed.
func (r *PeerReport) Offer(address, name, state string, routes int) *PeerCommitResult {
	if r == nil {
		return nil
	}
	row := r.byAddress[address]
	if row == nil {
		if r.byAddress == nil {
			r.byAddress = make(map[string]*PeerCommitResult)
		}
		row = &PeerCommitResult{Address: address, Name: name}
		r.byAddress[address] = row
		r.Peers = append(r.Peers, row)
	}
	row.State = state
	row.offered += routes
	row.lostBefore = len(row.WithdrawalsLost)
	return row
}

// Row answers the row Offer opened for address, or nil.
func (r *PeerReport) Row(address string) *PeerCommitResult {
	if r == nil {
		return nil
	}
	return r.byAddress[address]
}

// Close ends one send of withdrawals, which answered err. The routes no row
// settled did not go when err is not nil: they are lost.
func (r *PeerReport) Close(withdrawals []nlri.NLRI, err error) {
	if r == nil {
		return
	}
	for _, row := range r.Peers {
		open := row.offered - row.settled
		if open <= 0 {
			continue
		}
		row.settled = row.offered
		if err == nil {
			continue
		}
		row.RoutesLost += open
		// Which routes are open is not known, so all of them are named, in place
		// of the ones this send named already: none is named twice.
		row.WithdrawalsLost = append(row.WithdrawalsLost[:row.lostBefore], withdrawals...)
		row.lostBecause(CommitReasonSendStopped)
	}
}

// PeerTotals is the sum of the rows of a PeerReport.
type PeerTotals struct {
	Offered         int // Routes offered. The same as before a send says it asked no peer.
	RoutesLost      int
	RoutesWithdrawn int
	UpdatesSent     int
	EORSent         int
}

// Totals sums the rows.
func (r *PeerReport) Totals() PeerTotals {
	var totals PeerTotals
	if r == nil {
		return totals
	}
	for _, row := range r.Peers {
		totals.Offered += row.offered
		totals.RoutesLost += row.RoutesLost
		totals.RoutesWithdrawn += row.RoutesWithdrawn
		totals.UpdatesSent += row.UpdatesSent
		totals.EORSent += row.EORSent
	}
	return totals
}

// Because states why the peer took less than it was offered, once.
func (p *PeerCommitResult) Because(reason string) {
	if p == nil {
		return
	}
	if !slices.Contains(p.Reasons, reason) {
		p.Reasons = append(p.Reasons, reason)
	}
}

// lostBecause states, once, a reason that is a loss.
func (p *PeerCommitResult) lostBecause(reason string) {
	p.Because(reason)
	if !slices.Contains(p.LossReasons, reason) {
		p.LossReasons = append(p.LossReasons, reason)
	}
}

// Wrote counts what the final writer accepted for the peer. It settles nothing,
// because export policy can change what the offered routes become.
func (p *PeerCommitResult) Wrote(updates, announced, withdrawn int) {
	if p == nil {
		return
	}
	p.UpdatesSent += updates
	p.RoutesAnnounced += announced
	p.RoutesWithdrawn += withdrawn
}

// WrittenCounts is what the final writer accepted for one peer.
type WrittenCounts struct {
	Updates   int
	Announced int
	Withdrawn int
}

// Written is what the final writer accepted so far.
func (p *PeerCommitResult) Written() WrittenCounts {
	if p == nil {
		return WrittenCounts{}
	}
	return WrittenCounts{Updates: p.UpdatesSent, Announced: p.RoutesAnnounced, Withdrawn: p.RoutesWithdrawn}
}

// Unwrite takes back what was counted since before, for a send whose messages
// did not leave the writer's buffer.
func (p *PeerCommitResult) Unwrite(before WrittenCounts) {
	if p == nil {
		return
	}
	p.UpdatesSent, p.RoutesAnnounced, p.RoutesWithdrawn = before.Updates, before.Announced, before.Withdrawn
}

// Sent settles routes whose send succeeded, of which the writer accepted
// written.
func (p *PeerCommitResult) Sent(routes, written int) {
	if p == nil {
		return
	}
	p.settled += routes
	if written < routes {
		p.Because(CommitReasonRoutesDropped)
	}
}

// Skip settles routes the peer is not owed, for reason.
func (p *PeerCommitResult) Skip(routes int, reason string) {
	if p == nil {
		return
	}
	if routes <= 0 {
		return
	}
	p.settled += routes
	p.Because(reason)
}

// Wait settles routes that a queue of the peer took and will send later.
func (p *PeerCommitResult) Wait(routes int, reason string) {
	if p == nil {
		return
	}
	p.RoutesWaiting += max(routes, 0)
	p.Skip(routes, reason)
}

// Decide settles routes the RIB plugin took. It decides what the peer is sent,
// and does not say what that was.
func (p *PeerCommitResult) Decide(routes int) {
	if p == nil {
		return
	}
	p.RoutesDecidedByRIB += max(routes, 0)
	p.Skip(routes, CommitReasonRIBDecides)
}

// NotOwed settles withdrawals of routes the peer was never given.
func (p *PeerCommitResult) NotOwed(routes int) {
	if p == nil {
		return
	}
	p.WithdrawalsNotOwed += max(routes, 0)
	p.Skip(routes, CommitReasonNothingToWithdraw)
}

// Keep settles withdrawals that were not sent because the RIB's own route holds
// the prefix at the peer.
func (p *PeerCommitResult) Keep(routes int) {
	if p == nil {
		return
	}
	p.WithdrawalsKeptByRIB += max(routes, 0)
	p.Skip(routes, CommitReasonRIBKeepsRoute)
}

// LoseWithdrawals settles withdrawals that were neither sent nor queued.
func (p *PeerCommitResult) LoseWithdrawals(routes []nlri.NLRI, reason string) {
	if p == nil {
		return
	}
	if len(routes) == 0 {
		return
	}
	p.settled += len(routes)
	p.RoutesLost += len(routes)
	p.WithdrawalsLost = append(p.WithdrawalsLost, routes...)
	p.lostBecause(reason)
}

// TookEOR counts an End-of-RIB written on the peer's session, or queued on it
// behind the routes it follows.
func (p *PeerCommitResult) TookEOR() {
	if p == nil {
		return
	}
	p.EORSent++
}

// LoseEOR states that the End-of-RIB of fam was neither written nor queued, and
// that nothing else sends it.
func (p *PeerCommitResult) LoseEOR(fam family.Family, reason string) {
	if p == nil {
		return
	}
	p.EORLost = append(p.EORLost, fam)
	p.lostBecause(reason)
}
