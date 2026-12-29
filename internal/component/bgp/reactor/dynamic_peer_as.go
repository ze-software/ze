// Design: docs/architecture/behavior/peer-lifecycle.md -- which session a dynamic member's AS belongs to
// Related: reactor_dynamic.go -- resolveDynamicPeerSettings, which learns the AS at establishment
// Related: session_negotiate.go -- prepareOpen, which judges an OPEN by openingSettings
// Related: source_policy_reload.go -- runRetainedPurge, the end of a peer's retention
// RFC: standards/rfc/short/rfc4271.md -- Section 6.2, Bad Peer AS
// RFC: standards/rfc/short/rfc4724.md -- Section 4.2, the stale routes of a peer

package reactor

import (
	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// openingSettings returns the settings a connection that has yet to send its
// OPEN is judged by: a copy of the peer's settings, whose PeerAS is the AS a
// dynamic member learned only while the session it came from is Established.
//
// No configuration states that AS, so once its session ended it says nothing
// about who connects next. PeerAS 0 is the group template's own answer, and
// peerASAccepted then judges the OPEN as it judged the member's first one. The
// settings keep the AS, because the paths Graceful Restart retains, and the
// chains that judge them, are still that peer's (dropDepartedAS).
//
// RFC 4271 Section 6.2: "The determination of acceptable Autonomous System numbers is outside the scope of this protocol."
//
// Safe for concurrent use. The caller MUST NOT hold p.mu.
func (p *Peer) openingSettings() *PeerSettings {
	p.mu.RLock()
	defer p.mu.RUnlock()
	snapshot := *p.settings
	if p.peerASConnection == 0 {
		return &snapshot
	}
	if p.peerASConnection == connectionIDOf(p.session) {
		if p.session.State() == fsm.StateEstablished {
			return &snapshot
		}
	}
	snapshot.PeerAS = 0
	return &snapshot
}

// peerASOn returns the AS the settings hold for session, and 0, the
// not-yet-known state, when a dynamic member learned it from another session:
// an event of this session must not name the AS of the one before it. A nil
// session asks about the peer between two sessions and gets the last AS.
// Safe for concurrent use. The caller MUST NOT hold p.mu.
func (p *Peer) peerASOn(session *Session) uint32 {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.peerASConnection == 0 {
		return p.settings.PeerAS
	}
	if session == nil {
		return p.settings.PeerAS
	}
	if p.peerASConnection == session.connectionID {
		return p.settings.PeerAS
	}
	return 0
}

// dropDepartedAS ends what a dynamic member still holds of the peer that was at
// its address, when session brings a peer of another AS. It purges the paths
// Graceful Restart retained for the departed peer and puts the member back in
// the state createDynamicPeer leaves. It does nothing for the same AS.
//
// Everything that reads a retained path takes its source facts (the AS, iBGP or
// eBGP) from this member, so the paths MUST be gone before the member carries
// another AS. Another AS also means that another router answers at the address,
// so nothing says that the departed one still forwards.
//
// RFC 4724 Section 4.2: "In the event that it determines that its peer's forwarding state is not viable prior to the re-establishment of the session, the speaker MAY delete all the stale routes from the peer that it is retaining."
//
// An RFC 7705 migration group accepts two AS numbers of ONE peer, so a change
// between them departs nobody.
//
// The FSM callback MUST call it on entry to Established before anything of the
// session is published, and MUST close the session on a refusal: the departed
// peer's paths may remain, and the settings still name its AS. Nil means done.
// The caller MUST hold neither r.mu nor p.mu.
func (p *Peer) dropDepartedAS(session *Session) *opererr.Error {
	arrived := session.negotiatedPeerASNoWait()
	p.mu.RLock()
	departed := p.settings.PeerAS
	learned := p.peerASConnection != 0
	migration := p.settings.MigrationAS != 0
	r := p.reactor
	p.mu.RUnlock()
	if !learned {
		return nil
	}
	if migration {
		return nil
	}
	if departed == arrived {
		return nil
	}

	if r != nil {
		// RFC 4724 Section 4.2
		if fix, cause := r.runRetainedPurge(p); cause != nil {
			var tb textbuf.Buffer
			problem := tb.Str("peer ").Str(p.addrString).Str(": AS ").Uint32(arrived).
				Str(" connected from the address AS ").Uint32(departed).
				Str(" had, but the purge of the paths that AS left retained (Graceful Restart) did not complete").String()
			return retainedPurgeError(problem, wholePurge(p), cause, fix)
		}
	}
	// The held generations mirror the paths just purged.
	p.typedNLRIHeld.beginSession(false)

	p.mu.Lock()
	p.settings.PeerAS = 0
	p.resolvedPeerAS.Store(0)
	p.peerASConnection = 0
	p.settings.ImportPolicy = p.dynImportPolicy
	p.settings.ExportPolicy = p.dynExportPolicy
	// The sent routes the RIB replays to this address were judged for the
	// departed peer, also when the chain is the same for both.
	p.noteExportPolicyChangeLocked()
	p.mu.Unlock()

	if r != nil {
		r.republishDepartedNode(p)
	}
	peerLogger().Info("dynamic peer address now has a peer of another AS",
		"peer", p.addrString, "previousAS", departed, "peerAS", arrived)
	return nil
}

// republishDepartedNode publishes the delivery graph again when the node it holds
// for p is not the one p's settings give now, with the departed AS gone. The node
// holds the session facts of that AS only when something published the graph while
// its session was up: a member that learns its AS publishes nothing
// (publishDynamicResolution). An unchanged node set is never compiled again for a
// session (docs/architecture/api/architecture.md, Design decisions).
// The caller MUST NOT hold r.mu.
func (r *Reactor) republishDepartedNode(p *Peer) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.deliveryPublished {
		return
	}
	node := r.publishedDeliveryPeerLocked(p)
	if r.DeliveryGraph().HoldsNode(&node) {
		return
	}
	r.publishDeliveryGraphLocked()
}

// reportDepartedPathsKept records that Ze closes a session because
// dropDepartedAS refused. The caller MUST still close it.
func reportDepartedPathsKept(p *Peer, refusal *opererr.Error) {
	message := report.FitMessage("BGP session closed: " + refusalText(refusal))
	report.RaiseErrorFix(reportSourceBGP, codeDoctorBGPDepartedPathsKept, p.peerAddrLabel(), message, refusal.Fix())
	peerLogger().Error(message, "peer", p.peerAddrLabel(),
		"code", codeDoctorBGPDepartedPathsKept, "fix", refusal.Fix(), "error", refusal.Unwrap())
}
