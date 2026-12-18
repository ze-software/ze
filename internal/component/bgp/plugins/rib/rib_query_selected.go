// Design: docs/architecture/plugin/rib-storage-design.md -- request bgp rib query-selected batch handler
// Related: rib_pipeline_bestfact.go -- selectionFactOf and flowSpecSelectionFact
// Related: rib.go -- commandDecls declaring ribinspect.CommandQuerySelected
package rib

import (
	"encoding/hex"
	"errors"
	"fmt"
	"net/netip"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/component/bgp/ribinspect"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
)

// querySelectedCommand serves ribinspect.CommandQuerySelected
// (`request bgp rib query-selected`): decodes one JSON batch of path
// identities and answers one boolean per query in query order, true when BGP's
// recorded selection holds that path (winner or multipath sibling), false
// otherwise.
func (r *RIBManager) querySelectedCommand(_ string, args []string) (string, any, error) {
	if len(args) != 1 {
		return statusError, nil, errors.New(ribinspect.CommandQuerySelected + " requires one argument: the JSON selection request")
	}
	answer, err := ribinspect.AnswerSelection(args[0], r.queryPathSelected)
	if err != nil {
		return statusError, nil, fmt.Errorf("%s: %w", ribinspect.CommandQuerySelected, err)
	}
	return statusDone, answer, nil
}

// queryPathSelected reports whether the received path named by q is currently
// in BGP's recorded selection (winner or multipath sibling). Returns false if
// the route is not found, unkeyable, or its election is unrecorded.
//
// Caller MUST hold no lock: selectionFactOf takes a bestPrev shard read lock
// directly, and FlowSpec reads the lock-free flowSpecState snapshot.
func (r *RIBManager) queryPathSelected(q ribinspect.SelectionQuery) bool {
	if !q.Peer.IsValid() {
		return false
	}
	if ribevents.IsFlowSpec(q.Family) {
		return r.queryFlowSpecSelected(q)
	}
	if storage.IsCIDRFamily(q.Family) {
		pfx, ok := selectionQueryCIDRPrefix(q)
		if !ok {
			return false
		}
		_, sel, _ := r.selectionFactOf(
			q.Family, true, pfx, "", q.Peer.String(), q.PeerOwner, q.PathID, q.AddPath,
		)
		return sel == selectionSelected
	}
	wireNLRI, ok := decodeSelectionNLRI(q.NLRIHex)
	if !ok {
		return false
	}
	var scratch [nlrisplit.PrefixKeyScratchSize]byte
	key, valid := routeIdentity(q.Family, wireNLRI, false, false, scratch[:])
	if !valid {
		return false
	}
	_, sel, _ := r.selectionFactOf(
		q.Family, false, netip.Prefix{}, string(key), q.Peer.String(), q.PeerOwner, q.PathID, q.AddPath,
	)
	return sel == selectionSelected
}

// decodeSelectionNLRI decodes a hex-encoded bare wire NLRI from a validated
// SelectionQuery. Returns (nil, false) when empty or not valid hex.
func decodeSelectionNLRI(nlriHex string) ([]byte, bool) {
	if nlriHex == "" {
		return nil, false
	}
	wireNLRI, err := hex.DecodeString(nlriHex)
	if err != nil {
		return nil, false
	}
	if len(wireNLRI) == 0 {
		return nil, false
	}
	return wireNLRI, true
}

// selectionQueryCIDRPrefix resolves the masked CIDR prefix of q from q.Prefix,
// or from q.NLRIHex when a labeled-unicast caller passed bare wire NLRI bytes.
func selectionQueryCIDRPrefix(q ribinspect.SelectionQuery) (netip.Prefix, bool) {
	if q.Prefix.IsValid() {
		return q.Prefix.Masked(), true
	}
	wireNLRI, ok := decodeSelectionNLRI(q.NLRIHex)
	if !ok {
		return netip.Prefix{}, false
	}
	if nlrisplit.KeysByCIDR(q.Family) {
		var scratch [nlrisplit.PrefixKeyScratchSize]byte
		cidrWire, err := nlrisplit.RouteCIDR(q.Family, wireNLRI, scratch[:], false)
		if err != nil {
			return netip.Prefix{}, false
		}
		wireNLRI = cidrWire
	}
	_, pfx, ok := parsePrevKey(q.Family, wireNLRI, false)
	if !ok {
		return netip.Prefix{}, false
	}
	return pfx.Masked(), true
}

// queryFlowSpecSelected checks whether q matches the recorded winner in the
// immutable flowSpecState.best snapshot without taking any lock.
func (r *RIBManager) queryFlowSpecSelected(q ribinspect.SelectionQuery) bool {
	state := r.flowSpec.Load()
	if state == nil {
		return false
	}
	wireNLRI, ok := decodeSelectionNLRI(q.NLRIHex)
	if !ok {
		return false
	}
	ruleKey := ribevents.FlowSpecKey(wireNLRI)
	if ruleKey == "" {
		return false
	}
	winner := state.best[flowSpecRule{family: q.Family, nlri: ruleKey}]
	if winner == nil {
		return false
	}
	if winner.key.Peer != q.Peer {
		return false
	}
	if q.PeerOwner != 0 {
		if winner.key.PeerOwner != q.PeerOwner && winner.storeOwner != q.PeerOwner {
			return false
		}
	}
	if q.ConnectionID != 0 {
		if winner.key.ConnectionID != q.ConnectionID {
			return false
		}
	}
	if winner.addPath != q.AddPath {
		return false
	}
	if q.AddPath {
		return winner.key.PathID == q.PathID
	}
	return true
}
