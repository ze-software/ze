// Design: docs/architecture/update-building.md -- a withdrawal outlives the session that sent it
// RFC: standards/rfc/short/rfc4271.md -- a route with no replacement is withdrawn (Section 9.2)
// Related: retained_cleanup.go -- writeSlotWithdrawals, which hands slots to the final writer
// Related: reactor_api_forward_batch.go -- the forward of cached UPDATEs that calls this
// Related: forward_pool.go -- the worker that calls this for an item that waited
// Related: relay_recovery.go -- the departure of a source, which names only what it still offers
package reactor

import (
	"errors"
	"slices"

	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/family"
)

// withdrawnPath is one route that an UPDATE withdraws, as its source named it.
// path.received holds the source's Path Identifier, 0 when addPath is false.
type withdrawnPath struct {
	path    fwdPathKey
	addPath bool
}

// endedUpdate names an UPDATE whose source session ended: the source, the
// generation of that session, and the message ID under which it was received.
type endedUpdate struct {
	source     *Peer
	generation uint64
	message    uint64
}

// withdrawAfterSourceEnd takes the routes that update withdraws back from peers,
// once the session that sent update has ended. Such an UPDATE is not forwarded,
// and the departure of the source does not repeat its withdrawals: a forwarder
// names there only the routes that the source still offered. Without this a
// client keeps a withdrawn route for as long as its own session lasts.
//
// complete reports that update only withdraws, so that nothing of it is left
// undone when err is nil. It is false while that session is still up. The caller
// MUST hold a retain on update. It MAY hold a write token of a source: nothing here
// waits for a client.
//
// Each client's own worker writes the withdrawals (writeEndedWithdrawals), behind
// the forwards that already wait for that client. A client that does not read thus
// delays neither the caller nor another client, and the bounds of every forward
// apply to it: its write deadline and the congestion controller end its session.
// RFC 4271 Section 9.2: "All newly installed routes and all newly unfeasible
// routes for which there is no replacement route SHALL be advertised to its
// peers by means of an UPDATE message."
func withdrawAfterSourceEnd(update *ReceivedUpdate, peers []*Peer) (complete bool, err error) {
	if forwardSourceCurrent(update.receivedPeer, update.receivedGeneration) {
		return false, nil // Refused for another reason: the live session still owes its routes.
	}
	paths, announces, err := withdrawnPathsOf(update)
	if err != nil {
		return false, err
	}
	if len(paths) == 0 {
		return false, nil
	}
	for _, peer := range peers {
		if peer == update.receivedPeer {
			continue
		}
		session := peer.currentSession()
		if session == nil {
			continue
		}
		// The worker reads the client's table when it writes, because a forward that
		// waits before this item can still change it.
		item := fwdItem{peer: peer, session: session, authority: adjOutForwarded,
			receivedPeer: update.receivedPeer, receivedGeneration: update.receivedGeneration,
			sourceMessageID: update.sourceMessageID(), endedPaths: paths}
		peer.reactor.fwdPool.enqueueForward(fwdKeyForSettings(peer.Settings()), &item)
	}
	return !announces, nil
}

// withdrawAfterFailedForward does the same for a forward of update to peers that
// failed with cause, because the session can end after the forward had checked it.
// It returns what is left of cause: nil when update only withdraws.
func withdrawAfterFailedForward(cause error, update *ReceivedUpdate, peers []*Peer) error {
	complete, err := withdrawAfterSourceEnd(update, peers)
	if err != nil {
		return errors.Join(cause, err)
	}
	if complete {
		return nil
	}
	return cause
}

// withdrawnPathsOf reads the routes that update withdraws, and whether it
// announces any. A route that update both withdraws and announces is not
// withdrawn: the source still offers it, so its departure names it.
//
// RFC 4271 Section 4.3 and RFC 4760 Section 4: the routes are in the Withdrawn
// Routes field and in MP_UNREACH_NLRI.
// RFC 4271 Section 4.3: "A BGP speaker SHOULD treat an UPDATE message of this
// form as though the WITHDRAWN ROUTES do not contain the address prefix."
func withdrawnPathsOf(update *ReceivedUpdate) (paths []withdrawnPath, announces bool, err error) {
	encoding := bgpctx.Registry.Get(update.WireUpdate.SourceCtxID())
	announced := make(map[withdrawnPath]struct{})
	var scratch [nlrisplit.PrefixKeyScratchSize]byte
	err = fwdBodySections(update.WireUpdate.Payload(), func(data []byte, fam family.Family, withdraw, _ bool) error {
		return fwdProvenancePaths(data, fam, encoding, withdraw, func(native []byte, received uint32, addPath bool) error {
			path := withdrawnPath{addPath: addPath}
			if keyErr := fwdPathKeyFor(&path.path, fam, received, native, withdraw, scratch[:]); keyErr != nil {
				return keyErr
			}
			if withdraw {
				paths = append(paths, path)
			} else {
				announced[path] = struct{}{}
			}
			return nil
		})
	})
	if err != nil {
		return nil, false, err
	}
	paths = slices.DeleteFunc(paths, func(path withdrawnPath) bool {
		_, again := announced[path]
		return again
	})
	return paths, len(announced) != 0, nil
}

// endedWithdrawals answers the slots of peer that still hold one of paths from the
// source of update. A route that the source announced after update, on the same
// session or on a newer one, stays: update does not withdraw it.
func (a *adjRIBOut) endedWithdrawals(session *Session, peer *Peer, update endedUpdate, paths []withdrawnPath) ([]slotWithdrawal, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.session != session {
		return nil, errAdjOutSession
	}
	var withdrawals []slotWithdrawal
	for i := range paths {
		owner := adjOutPath{source: update.source, received: paths[i].path.received, addPath: paths[i].addPath}
		key := adjOutKey{path: paths[i].path, addPath: peer.addPathFor(paths[i].path.family)}
		key.path.received = 0
		if key.addPath {
			// RFC 7911 Section 5: a Path Identifier that this client was never sent
			// names nothing to withdraw.
			id, sent := a.sourcePaths[adjOutSourceKeyFor(&key, owner)]
			if !sent {
				continue
			}
			key.path.received = id
		}
		entry := a.routes[key]
		if entry == nil {
			continue
		}
		if entry.hasSelection() {
			continue // The process that selected the route takes it back.
		}
		if !adjOutSameOwner(entry.owner, owner) {
			continue
		}
		if entry.owner.generation > update.generation {
			continue
		}
		if entry.owner.message > update.message {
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

// endedInWrite reports whether err is the writer's refusal of item because the
// session of its source ended after the worker had checked it (beginAdjOut).
func (item *fwdItem) endedInWrite(err error) bool {
	if !errors.Is(err, errAdjOutProvenance) {
		return false
	}
	return errors.Is(forwardedSourceEnded(item), errAdjOutProvenance)
}

// writeEndedWithdrawals writes the withdrawals of item, a forward that waited in
// the queue of s until the session of its source ended. The announcements of item
// stay refused. The withdrawals include those that stand in for a route which
// export policy denied: the source had replaced the version that the client holds.
//
// The caller MUST hold writeMu and MUST flush. An error has retired s, because the
// client would keep a route that nothing can remove.
func (s *Session) writeEndedWithdrawals(item *fwdItem) (result error) {
	if item.authority != adjOutForwarded {
		return nil
	}
	if item.session != s {
		return nil // The client's earlier session ended, and its routes with it.
	}
	if item.replayRestore {
		return nil // Its transaction settles the route (handleReplayCommit).
	}
	if item.aigpReplay != nil {
		return nil // Ze's own recomputation of a route, not an UPDATE of the source.
	}
	if s.tearingDown.Load() {
		return nil
	}
	defer func() {
		s.clearItemFacts()
		if result != nil {
			s.retireWrite(result)
		}
	}()
	paths, err := item.withdrawnPaths(bgpctx.Registry.Get(s.sendCtxID))
	if err != nil {
		return err
	}
	ended := endedUpdate{source: item.receivedPeer, generation: item.receivedGeneration, message: item.sourceMessageID}
	withdrawals, err := item.peer.adjOut.endedWithdrawals(s, item.peer, ended, paths)
	if errors.Is(err, errAdjOutSession) {
		return nil // Nothing was sent on this session yet.
	}
	if err != nil {
		return err
	}
	// The facts of the item before this one are not those of the withdrawals.
	s.clearItemFacts()
	return s.writeSlotWithdrawals(item.peer, withdrawals)
}

// withdrawnPaths reads the routes that item withdraws, as its source named them.
// Its bodies carry the framing and the Path Identifiers of the destination, which
// encoding describes, and writePath answers the identity that the source gave.
// A route that the UPDATE withdraws and announces is not among them: the splitters
// dropped that withdrawal when they built the bodies (prepareFwdProvenance).
// An item that withdrawAfterSourceEnd queued names its routes itself.
func (item *fwdItem) withdrawnPaths(encoding *bgpctx.EncodingContext) ([]withdrawnPath, error) {
	if item.endedPaths != nil {
		return item.endedPaths, nil
	}
	var paths []withdrawnPath
	var scratch [nlrisplit.PrefixKeyScratchSize]byte
	read := func(part *fwdItem) error {
		visit := func(data []byte, fam family.Family, withdraw, multiprotocol bool) error {
			if !withdraw {
				return nil
			}
			occurrence := 0
			return fwdProvenancePaths(data, fam, encoding, true, func(native []byte, _ uint32, _ bool) error {
				source, err := part.writePath(fam, native, true, multiprotocol, occurrence)
				if err != nil {
					return err
				}
				occurrence++
				path := withdrawnPath{addPath: source.addPath}
				if err := fwdPathKeyFor(&path.path, fam, source.received, native, true, scratch[:]); err != nil {
					return err
				}
				paths = append(paths, path)
				return nil
			})
		}
		part.writeBody = 0
		for _, body := range part.rawBodies {
			if err := fwdBodySections(body, visit); err != nil {
				return err
			}
			part.writeBody++
		}
		for _, update := range part.updates {
			if err := fwdUpdateSections(update, visit); err != nil {
				return err
			}
			part.writeBody++
		}
		return nil
	}
	for i := range item.policyRemovals {
		removal := policyRemovalItem(item, &item.policyRemovals[i])
		if err := read(&removal); err != nil {
			return nil, err
		}
	}
	if err := read(item); err != nil {
		return nil, err
	}
	return paths, nil
}
