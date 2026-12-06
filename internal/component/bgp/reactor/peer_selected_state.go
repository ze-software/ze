// Design: docs/architecture/api/process-protocol.md -- exact selected destinations.
// Related: dissemination_snapshot.go -- cached, fully resolved output owner.
package reactor

// selectedStateDestination reads the already published exact-session owner.
// No process-manager lookup or configuration resolution runs during delivery.
// An absent/invalid snapshot grants no selected output; the configuration gate
// refuses invalid declarations before a peer starts. Explicit roles are served
// by their own owner, rather than the ordinary advertiser.
func (p *Peer) selectedStateDestination() (session uint64, ordinaryOwner string) {
	return p.selectedDestinationForSession(p.currentSession())
}

// selectedDestinationForSession projects the exact producing connection.
// A delayed callback retains its old token, but MUST NOT acquire a replacement's
// owner. The caller MUST pass the original captured Session, or nil for an
// explicitly unrecorded observation. Safe for concurrent use.
func (p *Peer) selectedDestinationForSession(current *Session) (session uint64, ordinaryOwner string) {
	session, ordinaryOwner, _, _ = p.selectedDestinationStateForSession(current)
	return session, ordinaryOwner
}

// selectedDestinationStateForSession projects the exact producing connection's
// destination session token, ordinary dissemination owner, and compiled RIB
// disable facts from the session-bound dissemination snapshot. The RIB disable
// facts are projected even when no ordinary owner applies (or an explicit role
// holds the session) so state and refresh events carry them consistently. Safe
// for concurrent use.
func (p *Peer) selectedDestinationStateForSession(current *Session) (session uint64, ordinaryOwner string, ribFromDisable, ribToDisable bool) {
	if current == nil {
		return 0, "", false, false
	}
	session = current.initialReplay.Load()
	if p.currentSession() != current {
		return session, "", false, false
	}
	snapshot := p.selectedOwnerSnapshot()
	if snapshot == nil {
		return session, "", false, false
	}
	if snapshot.err != nil {
		return session, "", false, false
	}
	if snapshot.peer != p {
		return session, "", false, false
	}
	if snapshot.session != current {
		return session, "", false, false
	}
	ribFromDisable = snapshot.ribFromDisable
	ribToDisable = snapshot.ribToDisable
	if !snapshot.owner.IsSet() {
		return session, "", ribFromDisable, ribToDisable
	}
	if snapshot.owner.Explicit() {
		return session, "", ribFromDisable, ribToDisable
	}
	return session, snapshot.owner.Name(), ribFromDisable, ribToDisable
}
