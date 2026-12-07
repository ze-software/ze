// Design: docs/architecture/plugin/rib-storage-design.md -- RPKI gate configuration
package adj_rib_in

import (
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

func (r *AdjRIBInManager) validationRouteData(peer receivedPeer, key compactRouteKey, route *RawRoute) map[string]any {
	identity := r.validationPeers[validationPeerKey{source: peer, connection: route.ConnectionID}]
	data := map[string]any{
		routeKeyPeer: peer.address.String(), routeKeyPeerName: identity.Name, "peer-group": identity.Group,
		"local-as":     identity.LocalAS,
		routeKeyFamily: route.Family.String(), routeKeyPrefix: key.Prefix.String(),
		routeKeyAttrHex: route.AttrHex, routeKeyNHopHex: route.NHopHex, routeKeyNLRIHex: route.NLRIHex,
		routeKeyValidationState: route.ValidationState, routeKeyIneligible: route.Ineligible,
		routeKeyPathID: route.PathID, "msg-id": route.MsgID,
		routeKeyPeerOwner: textbuf.StringUint(route.SourceOwner), routeKeyConnectionID: textbuf.StringUint(route.ConnectionID),
		"source-receipt": textbuf.StringUint(route.SourceReceipt),
		"gr-retained":    route.retainedForValidation,
	}
	// Absent, never 0, while the peer's AS is not known (rpc.RemoteAS).
	if peerAS, known := identity.ASN.ASN(); known {
		data["peer-as"] = peerAS
	}
	return data
}

// suspendForRevalidation moves only RPKI-owned families to pending and returns
// their authoritative received data in the same locked operation. Import,
// FlowSpec and export eligibility remain owned by their independent producers.
func (r *AdjRIBInManager) suspendForRevalidation() []map[string]any {
	var snapshots []map[string]any
	now := time.Now()
	for peer, routes := range r.ribIn {
		var pending []*pendingRoute
		routes.Range(func(key compactRouteKey, _ uint64, route *RawRoute) bool {
			if !isSimplePrefixFamily(route.Family) {
				return true
			}
			// RFC 7947 Section 2.1: import-filtered routes remain retained
			// pre-policy and are never suspended into RPKI validation pending.
			if route.ImportFiltered {
				return true
			}
			pending = append(pending, &pendingRoute{
				peerAddr: peer, family: route.Family, prefix: key.Prefix.String(), routeKey: key,
				route: route, receivedAt: now, state: ValidationPending,
			})
			return true
		})
		for _, route := range pending {
			r.removeInstalled(peer, route.routeKey)
			r.pending[pendingKey(peer, route.routeKey)] = route
		}
	}
	for _, route := range r.pending {
		if isSimplePrefixFamily(route.family) {
			snapshots = append(snapshots, r.validationRouteData(route.peerAddr, route.routeKey, route.route))
		}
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
		if !isSimplePrefixFamily(pending.family) {
			continue
		}
		pending.route.Ineligible = false
		r.promoteToInstalled(pending, ValidationNotValidated)
		delete(r.pending, key)
	}
	for peer, routes := range r.ribIn {
		var recovered []compactRouteKey
		routes.Range(func(key compactRouteKey, _ uint64, route *RawRoute) bool {
			if !isSimplePrefixFamily(route.Family) {
				return true
			}
			if route.ImportFiltered {
				return true
			}
			newer := r.earlyDecisions[pendingKey(peer, key)]
			blocked := newer != nil && receivedBefore(route.ConnectionID, route.MsgID, newer.connectionID, newer.msgID)
			if route.Ineligible && !blocked {
				recovered = append(recovered, key)
			}
			if route.Ineligible != blocked || route.ValidationState != ValidationNotValidated {
				route.Ineligible = blocked
				route.ValidationState = ValidationNotValidated
				r.noteValidationChange(peer, key)
			}
			return true
		})
		for _, key := range recovered {
			route, _ := routes.Get(key)
			r.seqCounter++
			routes.Put(key, r.seqCounter, route)
		}
	}
	for key, decision := range r.earlyDecisions {
		if routes := r.ribIn[key.Peer]; routes != nil {
			if route, ok := routes.Get(key.Route); ok && receivedBefore(route.ConnectionID, route.MsgID, decision.connectionID, decision.msgID) {
				decision.action = earlyAccept
				decision.state = ValidationNotValidated
				continue
			}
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
// use it. Caller MUST hold mu; current stored/pending paths bound both loops.
func (r *AdjRIBInManager) validationPeerPresentLocked(key validationPeerKey) bool {
	present := false
	if routes := r.ribIn[key.source]; routes != nil {
		routes.Range(func(_ compactRouteKey, _ uint64, route *RawRoute) bool {
			if route.ConnectionID == key.connection {
				present = true
				return false
			}
			return true
		})
	}
	if present {
		return true
	}
	for candidate, pending := range r.pending {
		if candidate.Peer != key.source {
			continue
		}
		if pending.route.ConnectionID == key.connection {
			return true
		}
	}
	return false
}
