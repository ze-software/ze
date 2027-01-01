// Design: docs/architecture/plugin/rib-storage-design.md -- RPKI gate configuration
package adj_rib_in

import (
	"encoding/hex"
	"encoding/json"
	"time"

	bgp "github.com/ze-software/ze/internal/component/bgp"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// validationPeer is captured once per peer, not once per prefix. A config
// revalidation must use the same peer identity as the retained wire attributes.
// In particular, a dynamic group's name and the iBGP/external distinction are
// not recoverable from a prefix or from a flattened AS_PATH.
type validationPeer struct {
	Name    string
	Group   string
	ASN     rpc.RemoteAS
	LocalAS uint32
}

func (r *AdjRIBInManager) rememberValidationPeer(source receivedPeer, connection uint64, identity validationPeer) {
	for key := range r.validationPeers {
		if key.source != source {
			continue
		}
		if !r.validationPeerPresentLocked(key) {
			delete(r.validationPeers, key)
		}
	}
	key := validationPeerKey{source: source, connection: connection}
	if !r.validationPeerPresentLocked(key) {
		return
	}
	if r.validationPeers == nil {
		r.validationPeers = make(map[validationPeerKey]validationPeer)
	}
	r.validationPeers[key] = identity
}

// validationRouteData is what a validator gets of one pending route. Caller MUST
// hold mu, and gives one attrHex to all the routes of its walk.
func (r *AdjRIBInManager) validationRouteData(pending *pendingRoute, attrHex *attrHexWriter) (map[string]any, error) {
	peer, facts := pending.peerAddr, r.pendingFactsLocked(pending)
	attributes, nextHop, err := r.store.table(peer).updateOctets(pending.update)
	if err != nil {
		return nil, err
	}
	identity := r.validationPeers[validationPeerKey{source: peer, connection: facts.connectionID}]
	data := map[string]any{
		routeKeyPeer: peer.address.String(), routeKeyPeerName: identity.Name, "peer-group": identity.Group,
		"local-as":     identity.LocalAS,
		routeKeyFamily: facts.family.String(), routeKeyPrefix: pending.routeKey.Prefix.String(),
		routeKeyAttrHex: attrHex.text(attributes, nextHop, facts.nextHopLeftOut), routeKeyNHopHex: hex.EncodeToString(nextHop), routeKeyNLRIHex: hex.EncodeToString(pending.nlri),
		routeKeyValidationState: facts.validationState, routeKeyIneligible: facts.ineligible,
		routeKeyPathID: facts.pathID, "msg-id": facts.messageID,
		routeKeyPeerOwner: textbuf.StringUint(facts.owner), routeKeyConnectionID: textbuf.StringUint(facts.connectionID),
		"source-receipt": textbuf.StringUint(facts.receipt),
		"gr-retained":    facts.retained,
	}
	// Absent, never 0, while the peer's AS is not known (rpc.RemoteAS).
	if peerAS, known := identity.ASN.ASN(); known {
		data["peer-as"] = peerAS
	}
	return data, nil
}

// suspendForRevalidation moves only RPKI-owned families to pending and returns
// their authoritative received data in the same locked operation. Import,
// FlowSpec and export eligibility remain owned by their independent producers.
func (r *AdjRIBInManager) suspendForRevalidation() []map[string]any {
	var snapshots []map[string]any
	now := time.Now()
	for peer, table := range r.store.tables {
		var suspended []*pendingRoute
		table.walkAfter(0, func(route storedRoute) bool {
			facts := route.facts()
			if !isSimplePrefixFamily(facts.family) {
				return true
			}
			// RFC 7947 Section 2.1: import-filtered routes remain retained
			// pre-policy and are never suspended into RPKI validation pending.
			if facts.importFiltered {
				return true
			}
			update := route.header().receivedRef()
			table.hold(update) // The pending route keeps what the record is about to give back.
			suspended = append(suspended, &pendingRoute{
				peerAddr: peer, routeKey: route.key(), update: update, nlri: route.appendNLRI(nil),
				verdict: facts.routeVerdict, receivedAt: now,
			})
			return true
		})
		for _, pending := range suspended {
			r.removeInstalled(peer, pending.routeKey)
			key := pendingKey(peer, pending.routeKey)
			r.dropPendingLocked(key)
			r.pending[key] = pending
		}
	}
	var attrHex attrHexWriter
	for _, pending := range r.pending {
		if !isSimplePrefixFamily(pending.routeKey.Fam) {
			continue
		}
		data, err := r.validationRouteData(pending, &attrHex)
		if err != nil {
			facts := r.pendingFactsLocked(pending)
			r.reportUnreadableLocked(pending.peerAddr.address.String(), &facts, "not given to the validator, so it waits for its timeout", err)
			continue
		}
		snapshots = append(snapshots, data)
	}
	return snapshots
}

// disableValidationCommand removes the RPKI contribution, not the independent
// authorization checks enforced by selection and forwarding. A decision for a
// newer UPDATE remains a generation fence until that UPDATE arrives: disabling
// a validator must not resurrect its already superseded predecessor.
func (r *AdjRIBInManager) disableValidationCommand() (status string, data any, err error) {
	if err := r.admitMutation(true); err != nil {
		return statusError, "", err
	}
	defer r.mutationMu.Unlock()
	r.mu.Lock()
	defer r.unlockValidationCommand(&status, &data, &err)
	r.validationEnabled = false
	for key, pending := range r.pending {
		if !isSimplePrefixFamily(key.Route.Fam) {
			continue
		}
		delete(r.pending, key)
		pending.verdict.ineligible = false
		r.promoteToInstalled(pending, ValidationNotValidated)
	}
	for peer, table := range r.store.tables {
		var recovered []compactRouteKey
		table.walkAfter(0, func(route storedRoute) bool {
			facts := route.facts()
			if !isSimplePrefixFamily(facts.family) {
				return true
			}
			if facts.importFiltered {
				return true
			}
			key := route.key()
			newer := r.earlyDecisions[pendingKey(peer, key)]
			blocked := newer != nil && receivedBefore(facts.connectionID, facts.messageID, newer.connectionID, newer.msgID)
			if facts.ineligible && !blocked {
				recovered = append(recovered, key)
			}
			if facts.ineligible != blocked || facts.validationState != ValidationNotValidated {
				verdict := facts.routeVerdict
				verdict.ineligible = blocked
				verdict.validationState = ValidationNotValidated
				r.setVerdictLocked(peer, route, verdict)
				r.noteValidationChange(peer, key)
			}
			return true
		})
		for _, key := range recovered {
			r.resequenceLocked(peer, key)
		}
	}
	for key, decision := range r.earlyDecisions {
		if r.installedBeforeLocked(key, decision) {
			decision.action = earlyAccept
			decision.state = ValidationNotValidated
			continue
		}
		delete(r.earlyDecisions, key)
	}
	return statusDone, map[string]any{"validation-enabled": false}, nil
}

// validationPeerFromEvent reads the identity policy selection matches on. An
// event whose peer object cannot be read is an error, so the caller refuses it
// rather than matching it as a peer with no AS.
func validationPeerFromEvent(event *bgp.Event) (validationPeer, error) {
	peerAS, err := event.GetPeerASN()
	if err != nil {
		return validationPeer{}, err
	}
	peer := validationPeer{Name: event.GetPeerName(), Group: event.GetPeerGroup(), ASN: peerAS}
	// The received JSON representation carries local and remote identity in
	// one object; parsing it here also preserves dynamic-group membership.
	var identity bgp.PeerInfoJSON
	if err := json.Unmarshal(event.Peer, &identity); err == nil && identity.Local != nil {
		peer.LocalAS = identity.Local.AS
	}
	return peer, nil
}

// validationPeerKey holds the received OPEN identity, never a current lookup.
// Zero connection is only observational and authorizes no received source.
type validationPeerKey struct {
	source     receivedPeer
	connection uint64
}

// validationPeerPresentLocked keeps metadata only while original received bytes
// use it, those of an installed or of a pending route. Every received UPDATE asks
// it, so it MUST NOT walk the routes. Caller MUST hold mu.
func (r *AdjRIBInManager) validationPeerPresentLocked(key validationPeerKey) bool {
	return r.store.table(key.source).holdsConnection(key.connection)
}
