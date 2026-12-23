// Design: docs/architecture/plugin/rib-storage-design.md -- a standing aggregate holds back the learned route of its prefix
// RFC: standards/rfc/short/rfc9774.md -- Section 6.2 not advertising the aggregate prefix to contributing ASes
// Related: aggregate.go -- publishAggregateRoute and withdrawAggregateRoute say when an aggregate stands
// Related: rib_origins.go -- currentScopeLocked and electOriginLocked ask learnedHeldBackLocked

package rib

// learnedHeldBackLocked reports whether the peer of scope is kept from the
// learned route for key, because this router discards what only that route
// covers. A peer in a contributing AS is not sent the aggregate, and offering it
// the learned route would announce the same prefix to it. A peer that is owed the
// aggregate and was not sent it keeps the learned route.
// Caller MUST hold d.mu.
//
// RFC 9774 Section 6.2: "An aggregate prefix SHOULD NOT be announced to the contributing ASes."
func (d *selectedDispatch) learnedHeldBackLocked(scope originScope, key advertiseKey) bool {
	if _, standing := d.aggregates[key]; !standing {
		return false
	}
	_, unsent := d.aggregateUnsent[key][scope]
	return !unsent
}

// setAggregateStanding records whether the aggregate for key stands as a discard
// route, and offers each destination what that changes. The learned route takes a
// new revision when it returns: the writer refuses one older than the withdrawal
// it sent.
func (d *selectedDispatch) setAggregateStanding(key advertiseKey, standing bool) {
	if d == nil {
		return // No ordinary destination, so nothing to hold back.
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.stopped {
		return // No destination is sent anything more.
	}
	if !standing {
		delete(d.aggregateUnsent, key)
	}
	if _, stands := d.aggregates[key]; stands == standing {
		return
	}
	if err := d.advanceLocked(); err != nil {
		return // advanceLocked recorded the failure for the doctor.
	}
	if standing {
		d.aggregates[key] = struct{}{}
	} else {
		delete(d.aggregates, key)
		if learned := d.current[key]; learned != nil {
			next := *learned
			next.wire.Revision = uint64(d.cut)
			d.current[key] = &next
		}
	}
	for scope := range d.originScopesLocked(key) {
		if err := d.reelectOriginLocked(scope, key, false); err != nil {
			d.failLocked(err)
			return
		}
	}
	for _, destination := range d.destinations {
		d.queueSelectedKeyLocked(destination, key)
	}
	d.signalLocked()
}

// noteAggregateUnsentLocked records that the peer of scope is owed the aggregate
// for key and was not sent it. refused says that its writer cannot send it. The
// record outlives the admission, which originIntake removes, and an attempt to
// send again, so the peer keeps the learned route until the aggregate is
// written. It ends then, and with the session, the peer or the aggregate, and
// when the peer is no longer owed the aggregate.
// Caller MUST hold d.mu.
func (d *selectedDispatch) noteAggregateUnsentLocked(scope originScope, key advertiseKey, refused bool) {
	if d.aggregateUnsent[key] == nil {
		d.aggregateUnsent[key] = make(map[originScope]bool)
	}
	d.aggregateUnsent[key][scope] = refused
}

// noteAggregateNotSent records an announcement of the aggregate that ended in an
// error, offers the peer the learned route again, and answers whether the writer
// refused the aggregate. The refusal is read once: the next announcement is
// judged by what the writer answers then.
// Caller MUST NOT hold d.mu.
func (d *selectedDispatch) noteAggregateNotSent(scope originScope, key advertiseKey) (refused bool) {
	if d == nil {
		return false // No ordinary destination, so no learned route to offer.
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.stopped {
		return false // No destination is sent anything more.
	}
	refused, unsent := d.aggregateUnsent[key][scope]
	d.noteAggregateUnsentLocked(scope, key, false)
	if unsent {
		return refused // The peer is already offered the learned route.
	}
	if !d.scopeHasDestinationLocked(scope) {
		return false // The next session drops the record and is sent the aggregate.
	}
	// The learned route takes a new revision: the writer refuses one older than
	// the withdrawal it sent.
	// refuse-by-default: guards selectedDispatch.failLocked -- the error is kept there and ends the dispatch, so false leaves the aggregate owed and claims no refusal
	if err := d.reelectOriginLocked(scope, key, true); err != nil {
		d.failLocked(err)
		return false
	}
	d.signalLocked()
	return false
}

// dropAggregateUnsent ends the record of a peer that is no longer owed the
// aggregate, so the learned route is held back from it as from any such peer.
// Caller MUST NOT hold d.mu.
func (d *selectedDispatch) dropAggregateUnsent(scope originScope, key advertiseKey) {
	if d == nil {
		return // No ordinary destination, so nothing to hold back.
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.stopped {
		return // No destination is sent anything more.
	}
	if err := d.dropAggregateUnsentLocked(scope, key); err != nil {
		d.failLocked(err)
	}
}

// dropAggregateUnsentLocked is dropAggregateUnsent for a caller that holds d.mu.
// Caller MUST hold d.mu.
func (d *selectedDispatch) dropAggregateUnsentLocked(scope originScope, key advertiseKey) error {
	// refuse-by-default: guards selectedDispatch.forgetAggregateUnsentLocked -- a peer with no record has the learned route held back already, so nothing is elected again
	if _, unsent := d.aggregateUnsent[key][scope]; !unsent {
		return nil
	}
	d.forgetAggregateUnsentLocked(scope, key)
	if err := d.reelectOriginLocked(scope, key, false); err != nil {
		return err
	}
	d.signalLocked()
	return nil
}

// forgetAggregateUnsentLocked drops one record, and the key with its last one.
// Caller MUST hold d.mu.
func (d *selectedDispatch) forgetAggregateUnsentLocked(scope originScope, key advertiseKey) {
	delete(d.aggregateUnsent[key], scope)
	if len(d.aggregateUnsent[key]) == 0 {
		delete(d.aggregateUnsent, key)
	}
}

// retireAggregateUnsentLocked drops the records of a peer that was removed.
// Caller MUST hold d.mu.
func (d *selectedDispatch) retireAggregateUnsentLocked(owner uint64) {
	for key, scopes := range d.aggregateUnsent {
		for scope := range scopes {
			if scope.owner == owner {
				d.forgetAggregateUnsentLocked(scope, key)
			}
		}
	}
}
