// Design: docs/architecture/api/process-protocol.md -- the cleanup of an ended process withdraws the routes it retained
// RFC: standards/rfc/short/rfc4271.md -- a route with no replacement is withdrawn (Section 9.2)
// Related: register_source_lease.go -- the process-generation cleanup that calls this
// Related: source_receipt.go -- revokeOwnerRetained, the set this works from
// Related: ended_source_withdrawal.go -- the second caller of writeSlotWithdrawals
// Related: selected_cleanup.go -- the same cleanup for the output a process selected
package reactor

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/message"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin/process"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// retireRetainedAtProcessEnd withdraws, from every client, the routes of ended
// sessions that proc retained. Only the process that answers elections could
// take such a route back, and a new one cannot: it is told of live sessions
// only. bgp-rr and bgp-rs hold leases on the same sessions, and their end
// withdraws nothing. It runs after the revocation, so no write under a token of
// proc's lease follows it.
func retireRetainedAtProcessEnd(server *pluginserver.Server, proc *process.Process, retained map[uint64]struct{}) {
	if len(retained) == 0 {
		return
	}
	if !answersElections(proc) {
		return
	}
	retirement, supported := server.Reactor().(interface {
		RetireRetainedSources(map[uint64]struct{}) error
	})
	if !supported {
		return
	}
	if err := retirement.RetireRetainedSources(retained); err != nil {
		message := report.FitMessage("Routes that stopped process " + proc.Name() + " retained could not be withdrawn; affected destination sessions were retired: " + err.Error())
		report.RaiseErrorFix(reportSourceBGP, codeSourceLeaseCleanup, proc.Name(), message, "ze show bgp peer")
		peerLogger().Error(message, "code", codeSourceLeaseCleanup, "plugin", proc.Name(), "fix", "ze show bgp peer")
	}
}

// answersElections reports whether proc declared the recovery command. The
// command registry no longer holds the command when the cleanup runs, so the
// fact comes from what the process declared.
func answersElections(proc *process.Process) bool {
	registration := proc.Registration()
	if registration == nil {
		return false
	}
	return slices.Contains(registration.Commands, recoveryCommandName)
}

// RetireRetainedSources is the process-generation cleanup seam for retained
// routes, beside RetireSelectedOwner.
func (a *reactorAPIAdapter) RetireRetainedSources(receipts map[uint64]struct{}) error {
	var peers []*Peer
	a.r.mu.RLock()
	a.r.forEachPeerLocked(func(_ peerKey, peer *Peer) { peers = append(peers, peer) })
	a.r.mu.RUnlock()
	return retireRetainedSources(slotWithdrawalLimit, peers, receipts)
}

// slotWithdrawalLimit is how long retireRetained may take for one client. Each
// client has a limit of its own, so one that does not read costs no other client
// its session. The clients are served in turn: the whole wait is at most this
// limit for each client that does not read.
const slotWithdrawalLimit = rpc.CancellableRequestTimeout + rpc.RequestCancelTimeout

// retireRetainedSources runs outside reactor and peer locks, once the leases on
// receipts are revoked and their writes joined. limit holds for each peer.
func retireRetainedSources(limit time.Duration, peers []*Peer, receipts map[uint64]struct{}) error {
	var failures []error
	for _, peer := range peers {
		session := peer.currentSession()
		if session == nil {
			continue
		}
		if !peer.adjOut.holdsReceipts(session, receipts) {
			continue
		}
		if err := session.retireRetained(limit, peer, receipts); err != nil {
			// The client would keep a route that nothing can remove.
			session.seal()
			session.closeConnWithin(0)
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

// retainedBy reports whether entry is a route of one of receipts' sessions. A
// slot that a process selected is that process's to retire.
func (r *adjRIBOutRoute) retainedBy(receipts map[uint64]struct{}) bool {
	if r.owner.source == nil {
		return false
	}
	if r.hasSelection() {
		return false
	}
	_, retained := receipts[r.owner.sourceReceipt]
	return retained
}

func (a *adjRIBOut) holdsReceipts(session *Session, receipts map[uint64]struct{}) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.session != session {
		return false
	}
	for _, entry := range a.routes {
		if entry.retainedBy(receipts) {
			return true
		}
	}
	return false
}

// slotWithdrawal is one slot to withdraw, with the sent revision that the
// writer checks again.
type slotWithdrawal struct {
	key      adjOutKey
	owner    adjOutPath
	revision uint64
	raw      []byte
}

func withdrawalOfSlot(key adjOutKey, entry *adjRIBOutRoute) (slotWithdrawal, error) {
	raw, err := adjOutWithdrawalNLRI(key, entry)
	if err != nil {
		return slotWithdrawal{}, err
	}
	return slotWithdrawal{key: key, owner: entry.owner, revision: entry.revision, raw: raw}, nil
}

func (a *adjRIBOut) retainedWithdrawals(session *Session, receipts map[uint64]struct{}) ([]slotWithdrawal, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.session != session {
		return nil, errAdjOutSession
	}
	var withdrawals []slotWithdrawal
	for key, entry := range a.routes {
		if !entry.retainedBy(receipts) {
			continue
		}
		withdrawal, err := withdrawalOfSlot(key, entry)
		if err != nil {
			return nil, err
		}
		withdrawals = append(withdrawals, withdrawal)
	}
	return withdrawals, nil
}

// retireRetained writes the withdrawals itself. A prefix owed to an election
// now would have no process to answer it, which resets the client's session
// (errRecoveryOwnerGone).
// RFC 4271 Section 9.2: "All newly installed routes and all newly unfeasible
// routes for which there is no replacement route SHALL be advertised to its
// peers by means of an UPDATE message."
//
// The table is read inside the write, so no other writer changes it between its
// answer and the withdrawals. limit bounds the wait for the writer and the write
// together. It is not the bound of the caller's request: that request can end
// while the writer is busy, and nothing would repeat the withdrawals.
func (s *Session) retireRetained(limit time.Duration, peer *Peer, receipts map[uint64]struct{}) error {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	opening := fwdItem{peer: peer, session: s, authority: adjOutExpected}
	return s.sendUpdateCounted(ctx, &message.Update{}, nil, bgptypes.ReplayNone, &opening,
		func(session *Session, _ *message.Update) (result error) {
			defer func() {
				if result != nil {
					session.retireWrite(result)
				}
				session.sentSourcePeerStr, session.sentSourceMessageID = "", 0
			}()
			// writeMu keeps every other writer out of the table until the end.
			withdrawals, err := peer.adjOut.retainedWithdrawals(s, receipts)
			if err != nil {
				return err
			}
			return session.writeSlotWithdrawals(peer, withdrawals)
		})
}

// writeSlotWithdrawals gives each slot to the final writer, which owes it to the
// election of this client, or sends the withdrawal when no process answers
// elections. The caller MUST have held writeMu since it read the slots. It MUST
// clear the sent facts that this leaves on the session, and MUST flush.
func (s *Session) writeSlotWithdrawals(peer *Peer, withdrawals []slotWithdrawal) error {
	for i := range withdrawals {
		slot := &withdrawals[i]
		item := fwdItem{peer: peer, session: s, authority: adjOutExpected, expectedMessage: slot.revision,
			receivedPeer: slot.owner.source, receivedGeneration: slot.owner.generation,
			sourceReceipt: slot.owner.sourceReceipt, sourceMessageID: slot.owner.message,
			sourcePolicyEpoch: slot.owner.policyEpoch, sourcePeerStr: slot.owner.source.addrString}
		s.sentForward = &item
		s.sentSourcePeerStr, s.sentSourceMessageID = item.sourcePeerStr, item.sourceMessageID
		if err := s.writeSelectedWithdrawal(slot.key.path.family, slot.raw); err != nil {
			return err
		}
	}
	return nil
}
