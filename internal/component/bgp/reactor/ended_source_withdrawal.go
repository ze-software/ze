// Design: docs/architecture/update-building.md -- an UPDATE outlives the session that sent it
// RFC: standards/rfc/short/rfc4271.md -- a route with no replacement is withdrawn (Section 9.2)
// Related: retained_cleanup.go -- writeSlotWithdrawals, which hands slots to the final writer
// Related: reactor_api_forward_batch.go -- the forward of cached UPDATEs that calls this
// Related: forward_pool.go -- the worker that calls this for an item that waited
// Related: relay_recovery.go -- the departure of a source, and the election that sends a retained route
package reactor

import (
	"errors"
	"slices"

	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/family"
)

// endedPath is one route that an UPDATE names, as its source named it. announced
// tells a route that the UPDATE announces from one that it withdraws.
// path.received holds the source's Path Identifier, 0 when addPath is false.
type endedPath struct {
	path      fwdPathKey
	addPath   bool
	announced bool
}

// endedUpdate names an UPDATE whose source session ended: the source, the
// generation of that session, and the message ID under which it was received.
type endedUpdate struct {
	source     *Peer
	generation uint64
	message    uint64
}

// withdrawAfterSourceEnd takes from peers the routes that update ended, once the
// session that sent update has ended: the routes that it withdraws, and, where an
// election can replace them, the earlier versions of the routes that it announces
// (endedWithdrawals). Such an UPDATE is not forwarded. The
// departure of the source does not repeat its withdrawals: a forwarder names there
// only the routes that the source still offered. It does not name a changed route
// either when Graceful Restart retains it. Without this a client keeps a route that
// its source withdrew or replaced for as long as its own session lasts.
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
	paths, announces, err := endedPathsOf(update)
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

// endedPathsOf reads the routes that update names, and whether it announces any. A
// route that update both withdraws and announces is an announced one: the source
// still offers it.
//
// RFC 4271 Section 4.3 and RFC 4760 Section 4: the withdrawn routes are in the
// Withdrawn Routes field and in MP_UNREACH_NLRI.
// RFC 4271 Section 4.3: "A BGP speaker SHOULD treat an UPDATE message of this
// form as though the WITHDRAWN ROUTES do not contain the address prefix."
func endedPathsOf(update *ReceivedUpdate) (paths []endedPath, announces bool, err error) {
	encoding := bgpctx.Registry.Get(update.WireUpdate.SourceCtxID())
	withdraws := false
	var scratch [nlrisplit.PrefixKeyScratchSize]byte
	err = fwdBodySections(update.WireUpdate.Payload(), func(data []byte, fam family.Family, withdraw, _ bool) error {
		return fwdProvenancePaths(data, fam, encoding, withdraw, func(native []byte, received uint32, addPath bool) error {
			path := endedPath{addPath: addPath, announced: !withdraw}
			if keyErr := fwdPathKeyFor(&path.path, fam, received, native, withdraw, scratch[:]); keyErr != nil {
				return keyErr
			}
			paths = append(paths, path)
			announces = announces || path.announced
			withdraws = withdraws || withdraw
			return nil
		})
	})
	if err != nil {
		return nil, false, err
	}
	if !announces {
		return paths, false, nil
	}
	if !withdraws {
		return paths, true, nil
	}
	announced := make(map[endedPath]struct{})
	for _, path := range paths {
		if path.announced {
			announced[path] = struct{}{}
		}
	}
	paths = slices.DeleteFunc(paths, func(path endedPath) bool {
		if path.announced {
			return false
		}
		path.announced = true
		_, again := announced[path]
		return again
	})
	return paths, true, nil
}

// endedWithdrawals answers the slots of peer whose route update ended: a slot that
// still holds one of paths from the source of update, in a version older than
// update. A route that the source announced after update, on the same session or on
// a newer one, stays, and so does the version that update itself announced.
//
// A slot older than an announcement of update is not known to be wrong: a source that
// came back sends its whole table again, mostly unchanged, and Ze can retain it (RFC
// 4724 Section 4.2). Only the RIB can tell, so such a slot is answered here for one
// kind of client alone:
//   - Without ADD-PATH, the final writer owes the slot to an election, which sends
//     the retained version, another route, or the withdrawal.
//   - Without ADD-PATH, and with no process that answers elections for this source,
//     the slot stays. Nothing here knows whether another route takes it.
//   - With ADD-PATH, no election runs, and the slot stays too. A withdrawal would
//     take a path from the client that Ze can still retain.
//
// A slot that stays is settled by the departure of the source when no forwarder
// retains the route, by the source's next announcement or withdrawal of it, or by
// the purge of bgp-rib that ends the retention.
//
// The caller MUST hold writeMu of session.
func (a *adjRIBOut) endedWithdrawals(session *Session, peer *Peer, update endedUpdate, paths []endedPath) ([]slotWithdrawal, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.session != session {
		return nil, errAdjOutSession
	}
	var withdrawals []slotWithdrawal
	asked, elected := false, false // One answer serves the whole UPDATE (adjOutWrite.recoveryOwedFor).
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
		if paths[i].announced {
			if key.addPath {
				continue // No election decides between this path and the retained one.
			}
			if entry.owner.message == update.message {
				continue // The client was sent this version before the session ended.
			}
			if !asked {
				asked, elected = true, session.recoveryOwedFor(update.source)
			}
			if !elected {
				continue
			}
		}
		if record := a.owed[key]; record != nil {
			// The key is owed already. A round that asked the RIB before it applied
			// update MUST NOT settle it with that answer.
			record.epoch++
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

// writeEndedWithdrawals takes from the client the routes that item ended. item is a
// forward that waited in the queue of s until the session of its source ended. Its
// announcements stay refused, because item was built for a session that is over. The
// client loses the routes that item withdraws, those included that export policy
// denied, and the earlier versions of the routes that item announces
// (endedWithdrawals).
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
	paths, err := item.namedPaths(bgpctx.Registry.Get(s.sendCtxID))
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

// namedPaths reads the routes that item withdraws and announces, as its source named
// them. Its bodies carry the framing and the Path Identifiers of the destination,
// which encoding describes, and writePath answers the identity that the source gave.
// A route that the UPDATE withdraws and announces is an announced one: the splitters
// dropped its withdrawal when they built the bodies (prepareFwdProvenance).
// An item that withdrawAfterSourceEnd queued names its routes itself.
func (item *fwdItem) namedPaths(encoding *bgpctx.EncodingContext) ([]endedPath, error) {
	if item.endedPaths != nil {
		return item.endedPaths, nil
	}
	var paths []endedPath
	var scratch [nlrisplit.PrefixKeyScratchSize]byte
	read := func(part *fwdItem) error {
		visit := func(data []byte, fam family.Family, withdraw, multiprotocol bool) error {
			occurrence := 0
			return fwdProvenancePaths(data, fam, encoding, withdraw, func(native []byte, _ uint32, _ bool) error {
				source, err := part.writePath(fam, native, withdraw, multiprotocol, occurrence)
				if err != nil {
					return err
				}
				occurrence++
				path := endedPath{addPath: source.addPath, announced: !withdraw}
				if err := fwdPathKeyFor(&path.path, fam, source.received, native, withdraw, scratch[:]); err != nil {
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
