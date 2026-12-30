// Design: docs/architecture/update-building.md -- a resend that an election may decide
// RFC: standards/rfc/short/rfc9494.md -- Section 4.3, a long-lived stale route loses to every other route
// Related: replay_transition.go -- the offer and the commit that ask and act
// Related: source_receipt_election.go -- when an election may judge an ended session
// Related: recovery_owed.go -- the worker that decides an owed prefix
package reactor

import (
	"bytes"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// resendElection is what an election does with the resend of one held route.
type resendElection uint8

const (
	// resendElectionNone: the resend is written, or withdrawn, as every other one.
	resendElectionNone resendElection = iota
	// resendElectionLeft: nothing is written, and the election decides.
	resendElectionLeft
	// resendElectionOwed: the resend is written and the prefix is owed too. A
	// withdrawal in its place is left to the election, but for an ADD-PATH
	// destination, where it is written.
	resendElectionOwed
)

// resendElectionFor judges the resend that batch offers for key, a route this
// session holds from source under receipt. owed says that an election owes key
// already. Only an offer that permits it is ever left to an election
// (bgptypes.ReplayLeaveToElectionMeta). Caller MUST hold writeMu and MUST NOT hold
// the table mutex.
//
// RFC 9494 Section 4.3: "Treat the route as the least preferred in route selection"
// The session holds a route that just became long-lived stale, so another source's
// route can be the better one now.
func (s *Session) resendElectionFor(batch *bgptypes.NLRIBatch, key adjOutKey, source *Peer, receipt uint64, owed bool) resendElection {
	ctrl := &batch.ReplayControl
	if !ctrl.LeaveToElection {
		return resendElectionNone
	}
	if owed && !key.addPath {
		return resendElectionLeft
	}
	if max(ctrl.StaleLevel, batch.Stale) < longLivedStaleLevel {
		return resendElectionNone
	}
	if source == nil {
		return resendElectionNone // A route Ze originates has one origin.
	}
	if !s.recoveryOwedFor(source) {
		return resendElectionNone
	}
	if key.addPath {
		if s.pathsLimit[batch.Family] == nil {
			return resendElectionNone // The destination gets every path.
		}
		return resendElectionOwed
	}
	if resendReceiptOpen(batch, receipt) {
		// An election passes over the source until its receipt closes, so a resend
		// left to it now would lose its LLGR_STALE.
		return resendElectionOwed
	}
	return resendElectionLeft
}

// resendReceiptOpen reports whether the end of the session that received the
// route is still being delivered. A route that a peer-up replay wrote has no
// recorded receipt, and its offer names the connection.
func resendReceiptOpen(batch *bgptypes.NLRIBatch, receipt uint64) bool {
	if receipt == 0 {
		found, err := sourceReceipts.originalReceipt(batch.ReplaySource.Owner, batch.ReplaySource.ConnectionID)
		// refuse-by-default: guards resendElectionFor -- a closed receipt leaves the resend to an election, which judges the session itself
		if err != nil {
			return false // No record is left of that session, so its end was delivered.
		}
		receipt = found
	}
	return sourceReceipts.receiptOpen(receipt)
}

// resendOwe is the prefix of one resend as the owed table keeps it.
type resendOwe struct {
	key    adjOutKey
	family family.Family
	nlri   []byte
}

// newResendOwe reads the prefix from raw, the NLRI of the resend with its Path
// Identifier on an ADD-PATH session, in the framing of a withdrawal when withdraw
// is set. An ADD-PATH prefix is owed without its identifier, as oweDeparture does.
func newResendOwe(fam family.Family, raw []byte, addPath, withdraw bool) (resendOwe, error) {
	owe := resendOwe{key: adjOutKey{addPath: addPath}, family: fam}
	if addPath {
		if len(raw) < 4 {
			return resendOwe{}, errAdjOutProvenance
		}
		raw = raw[4:]
	}
	var scratch [nlrisplit.PrefixKeyScratchSize]byte
	if err := fwdPathKeyFor(&owe.key.path, fam, 0, raw, withdraw, scratch[:]); err != nil {
		return resendOwe{}, err
	}
	owe.nlri = bytes.Clone(raw)
	if withdraw {
		oweAnnouncementFraming(fam, owe.nlri)
		return owe, nil
	}
	framed, err := departureOweFraming(fam, owe.nlri)
	if err != nil {
		return resendOwe{}, err
	}
	owe.nlri = framed
	return owe, nil
}

// oweResend owes the prefix to an election at this session. The route became less
// preferred since a round in progress asked the RIB, so the epoch moves and that
// round cannot settle the prefix. Caller MUST hold writeMu and MUST NOT hold the
// table mutex.
func (s *Session) oweResend(peer *Peer, owe resendOwe) {
	peer.adjOut.mu.Lock()
	record := peer.adjOut.owe(owe.key, s, owe.family, owe.nlri)
	record.epoch++
	peer.adjOut.mu.Unlock()
	s.wakeRecovery()
}

// leaveResend writes nothing for the offer of batch, owes its prefix to an
// election and answers so. An election that owes the prefix already keeps it.
// Caller MUST hold writeMu and MUST NOT hold the table mutex.
func (s *Session) leaveResend(peer *Peer, batch *bgptypes.NLRIBatch, raw []byte, callerKey string, callerOwner plugin.SelectedOwner, cut uint64, output *rpc.UpdateRouteOutput) error {
	owe, err := newResendOwe(batch.Family, raw, false, false)
	if err != nil {
		return err
	}
	slot, err := s.replayRegister.allocSlot(callerKey, callerOwner, batch.ReplayControl.TxID)
	if err != nil {
		return err
	}
	slot.markCancelled(s.initialReplay.Load(), peer.sourceOwner, cut)
	slot.outcome = replaySlotOutcomeLeftToElection
	s.oweResend(peer, owe)
	output.ReplayResult = slot.toReplayResult(peer, s, false, nil)
	return nil
}
