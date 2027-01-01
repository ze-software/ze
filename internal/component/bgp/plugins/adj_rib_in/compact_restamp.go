// Design: docs/architecture/plugin/rib-storage-design.md -- source-policy lifecycle owner
// RFC: standards/rfc/short/rfc8212.md -- Section 3, the denial an abort reverses
// Overview: compact_store.go -- the store whose routes this restamps

package adj_rib_in

// routePin identifies one received route so that it can be recognized later. A
// record's place does not: another route can take it. The message ID and the
// connection do, and validation recovery keeps both.
type routePin struct {
	messageID    uint64
	connectionID uint64
	sequence     uint64
}

// pin returns the identity of the route.
func (f *routeFacts) pin() routePin {
	return routePin{messageID: f.messageID, connectionID: f.connectionID, sequence: f.sequence}
}

// matches reports whether the pinned route is the one facts describe. A zero
// message ID names no UPDATE, so such a route has to be at the sequence it was
// pinned at: one that recovery moved is not recognized, and stays denied.
func (p routePin) matches(facts *routeFacts) bool {
	if p.connectionID != facts.connectionID {
		return false
	}
	if p.messageID != facts.messageID {
		return false
	}
	if p.messageID == 0 {
		return p.sequence == facts.sequence
	}
	return true
}

// epochRestamp gives routes of one table a new policy epoch. The routes of one
// UPDATE share its record, and only some of them may be restamped, so it moves
// each to a record of the new epoch and makes at most one for each old one. It
// is for one pass under one lock: the caller MUST NOT store, move or remove a
// route while it uses it.
type epochRestamp struct {
	table *receivedTable
	epoch uint64
	moved map[receivedRef]receivedRef
}

// restampTo begins a pass that gives routes epoch.
func (t *receivedTable) restampTo(epoch uint64) epochRestamp {
	return epochRestamp{table: t, epoch: epoch, moved: make(map[receivedRef]receivedRef)}
}

// route restamps the route of key if it is the pinned one, and reports whether
// it is. On an error the route keeps the epoch it had.
func (e *epochRestamp) route(key compactRouteKey, pin routePin) (bool, error) {
	route, stored := e.table.lookup(key)
	if !stored {
		return false, nil
	}
	facts := route.facts()
	if !pin.matches(&facts) {
		return false, nil
	}
	ref, err := e.held(route.header().receivedRef())
	if err != nil {
		return true, err
	}
	route.header().setReceivedRef(ref)
	return true, nil
}

// held restamps one reference the caller holds and returns the one that
// replaces it. On an error the caller still holds ref, unchanged.
func (e *epochRestamp) held(ref receivedRef) (receivedRef, error) {
	updates := &e.table.updates
	chunk, record := updates.at(ref)
	origin := chunk.origins[record.origin].updateOrigin
	if origin.policyEpoch == e.epoch {
		return ref, nil
	}
	origin.policyEpoch = e.epoch
	if moved, made := e.moved[ref]; made {
		updates.hold(moved)
		e.table.release(ref)
		return moved, nil
	}
	if record.references == 1 {
		chunk.setOrigin(record, origin)
		return ref, nil
	}
	moved, err := e.copyUpdate(ref, origin)
	if err != nil {
		return ref, err
	}
	e.moved[ref] = moved
	e.table.release(ref)
	return moved, nil
}

// copyUpdate makes a second record of the UPDATE of ref, under origin and with
// one reference. Both records name the same octets, which it does not read.
func (e *epochRestamp) copyUpdate(ref receivedRef, origin updateOrigin) (receivedRef, error) {
	store := e.table.store
	attributes, nextHop := e.table.updateShared(ref)
	if err := shareOctets(store.shared.attributes, attributes); err != nil {
		return 0, err
	}
	if err := shareOctets(store.shared.nextHops, nextHop); err != nil {
		releaseOctets(store.shared.attributes, attributes)
		return 0, err
	}
	chunk, record := e.table.updates.at(ref)
	moved, err := e.table.updates.add(attributes, nextHop, chunk.messageID(record), record.flags&^updateUnversioned, origin, store.updateChunksMax)
	if err != nil {
		releaseOctets(store.shared.attributes, attributes)
		releaseOctets(store.shared.nextHops, nextHop)
		return 0, err
	}
	return moved, nil
}
