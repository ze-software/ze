// Design: docs/architecture/core-design.md -- Design decisions, 2026-12-18: the reactor lock is released before a peer write
// Related: reactor_api_forward.go -- sendRouteRefreshContext, which writes to the targets
// Related: reactor_api.go -- SoftClearPeer, which writes to the targets
// Related: peer_send.go -- sendRefreshMarker, the BoRR and EoRR of one target's session

package reactor

import (
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// refreshTarget is one peer a ROUTE-REFRESH command chose, with the session,
// the state and the negotiation the peer had when it was chosen. A nil session
// is a peer that held none.
//
// The command writes after r.mu is released, so the peer can be removed, or
// move to its next session, before the write. Every write MUST go to session
// and never to the peer's session at the time of the write, and MUST be one
// that refuses a session that left Established: sendRouteRefresh, or
// sendUpdateCounted for a bound refresh. A session that ended answers an error.
// The session after it, and a next connection the neighbor opened on session
// itself, negotiate for themselves and may still be exchanging OPENs, where a
// ROUTE-REFRESH ends them:
// RFC 6608 Section 4: "If a BGP speaker receives an unexpected message (e.g., KEEPALIVE/
// UPDATE/ROUTE-REFRESH message) on a session in OpenSent state, it MUST
// send to the neighbor a NOTIFICATION message with the Error Code
// Finite State Machine Error and the Error Subcode "Receive Unexpected
// Message in OpenSent State"."
type refreshTarget struct {
	peer       *Peer
	session    *Session
	state      PeerState
	negotiated *NegotiatedCapabilities
}

// chooseRefreshTargets resolves sel to the peers sender may refresh, one target
// for each, whatever the peer's state: an empty answer means no peer matched.
//
// It holds r.mu while it chooses and releases it before it returns. The caller
// MUST NOT hold r.mu, here or across the writes it then makes. A peer that does
// not read holds a write for up to the write deadline, and meanwhile the first
// writer of r.mu (a config reload, any session that comes up or goes down)
// would wait for that peer, with every later reader of r.mu behind it. The sent
// callback of a write reads r.mu too (notifyOneMessage), so a writer queued
// between the two reads would block the sender on itself for good.
func (a *reactorAPIAdapter) chooseRefreshTargets(sel *selector.Selector, sender plugin.Sender) ([]refreshTarget, error) {
	return a.chooseRefreshTargetsInInstance("", sel, sender)
}

// chooseRefreshTargetsInInstance resolves sel strictly within instance to the
// peers sender may refresh.
func (a *reactorAPIAdapter) chooseRefreshTargetsInInstance(instance string, sel *selector.Selector, sender plugin.Sender) ([]refreshTarget, error) {
	a.r.mu.RLock()
	defer a.r.mu.RUnlock()

	peers, err := a.getMatchingPeersSelInInstance(instance, sel, refreshOrigin(sender))
	if err != nil {
		return nil, err
	}
	targets := make([]refreshTarget, 0, len(peers))
	for _, peer := range peers {
		// The session is read before the state. A peer leaves Established
		// before it publishes its next session, so Established read after the
		// session is that session's own, or a later session's when this one
		// has ended, and the write to this one then fails.
		session := peer.currentSession()
		state := peer.State()
		targets = append(targets, refreshTarget{
			peer:       peer,
			session:    session,
			state:      state,
			negotiated: peer.negotiated.Load(),
		})
	}
	return targets, nil
}

// refreshFamilyRefused is what a refresh of fam answers when it sent nothing
// because no session it could write to carries fam. peers are those it skipped
// for that reason, and MUST NOT be empty.
//
// ErrFamilyNotNegotiated stays the cause, its text unchanged: a plugin receives
// the refusal as an RPC error string and recognizes it by that text (filter_irr
// familyNotNegotiatedText).
func refreshFamilyRefused(fam family.Family, peers []*Peer) error {
	var problem, fix textbuf.Buffer
	problem.Str("no route refresh was sent: ")
	if len(peers) == 1 {
		problem.Str("the session with peer ").Str(peers[0].addrString).Str(" does not carry ")
		fix.Str(peerShowFix(peers[0].addrString))
	} else {
		problem.Str("none of the sessions with the ").Int(int64(len(peers))).Str(" peers it could go to carries ")
		fix.Str(exampleShowBGPPeer)
	}
	problem.Str(fam.String())
	fix.Str(" | recursive")
	return opererr.Wrap(ErrFamilyNotNegotiated, problem.String(),
		"a route refresh may only name an address family the peer advertised when the session came up, and capabilities > families in the peer's detail lists those both sides configured",
		fix.String())
}
