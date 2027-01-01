// Design: docs/architecture/plugin/rib-storage-design.md -- putting routes into the store for a test, and reading them back
// Related: received_routes.go -- the calls live ingest makes
// Related: compact_store.go -- the store these routes go into

package adj_rib_in

import (
	"encoding/hex"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
)

// installedCount returns how many routes the store of r holds, of every peer. A
// route that waits for validation is not one of them.
func installedCount(r *AdjRIBInManager) int {
	count := 0
	for _, table := range r.store.tables {
		count += table.length()
	}
	return count
}

// hexRoute is one route as a test writes it and reads it back: its three byte
// strings are hex text. The store holds none of this, so a field that comes back
// was put together from what the store kept.
type hexRoute struct {
	Family  family.Family
	AttrHex string // the base attributes
	NHopHex string // the whole next-hop field
	NLRIHex string // the route's own NLRI, without its Path Identifier

	PathID    uint32
	HasPathID bool

	ValidationState uint8
	Retained        bool
	Ineligible      bool
	ImportFiltered  bool
	FilterStep      string

	MsgID             uint64
	SourcePolicyEpoch uint64
	SourceOwner       uint64
	SourceReceipt     uint64
	ConnectionID      uint64
}

// sourceRoutes puts the routes of one peer into the store of a manager and reads
// them back. It takes no lock: a caller that shares the manager holds mu.
type sourceRoutes struct {
	t    testing.TB
	r    *AdjRIBInManager
	peer receivedPeer
}

func routesFrom(t testing.TB, r *AdjRIBInManager, peer receivedPeer) sourceRoutes {
	return sourceRoutes{t: t, r: r, peer: peer}
}

// storedFrom is routesFrom for a test that reads what ingest stored: nil says that
// the store holds no table for the peer, so nothing of it was ever stored.
func storedFrom(t testing.TB, r *AdjRIBInManager, peer receivedPeer) *sourceRoutes {
	if r.store.table(peer) == nil {
		return nil
	}
	return new(routesFrom(t, r, peer))
}

// Put installs route under key and sequence through the call live ingest makes,
// with an UPDATE record of its own. The store is a log in ascending sequence, so a
// route below the highest one is put by writing the peer's routes again in order.
func (s sourceRoutes) Put(key compactRouteKey, sequence uint64, route *hexRoute) {
	s.t.Helper()
	require.NotZero(s.t, sequence, "the store gives its first route sequence 1")
	if sequence > s.lastSequence() {
		s.install(key, sequence, route)
		return
	}
	type placed struct {
		key      compactRouteKey
		sequence uint64
		route    *hexRoute
	}
	var routes []placed
	s.Range(func(key compactRouteKey, sequence uint64, route *hexRoute) bool {
		routes = append(routes, placed{key: key, sequence: sequence, route: route})
		return true
	})
	for i := range routes {
		require.NotEqual(s.t, sequence, routes[i].sequence, "two routes cannot share a sequence")
		require.True(s.t, s.Delete(routes[i].key))
	}
	put := false
	for i := range routes {
		if !put {
			if sequence < routes[i].sequence {
				s.install(key, sequence, route)
				put = true
			}
		}
		if routes[i].key != key {
			s.install(routes[i].key, routes[i].sequence, routes[i].route)
		}
	}
	if !put {
		s.install(key, sequence, route)
	}
}

// install puts a route whose sequence is above every other one of the peer.
func (s sourceRoutes) install(key compactRouteKey, sequence uint64, route *hexRoute) {
	s.t.Helper()
	store := s.r.store
	highest := store.sequence
	store.sequence = sequence - 1
	update := s.receive(key, route)
	require.NoError(s.t, s.r.installLocked(s.peer, key, hexOctets(s.t, route.NLRIHex), update, route.verdict()))
	store.table(s.peer).release(update)
	store.sequence = max(highest, sequence)
}

// receive stores what the UPDATE of route says and returns the reference to it.
func (s sourceRoutes) receive(key compactRouteKey, route *hexRoute) receivedRef {
	s.t.Helper()
	require.Equal(s.t, key.Fam, route.Family, "the family of a route is that of its key")
	if route.PathID != 0 {
		require.Equal(s.t, key.PathID, route.PathID, "the Path Identifier of a route is that of its key")
	}
	update, err := s.r.store.open(s.peer).receive(&receivedUpdate{
		attributes:     hexOctets(s.t, route.AttrHex),
		nextHop:        hexOctets(s.t, route.NHopHex),
		messageID:      route.MsgID,
		policyEpoch:    route.SourcePolicyEpoch,
		owner:          route.SourceOwner,
		receipt:        route.SourceReceipt,
		connectionID:   route.ConnectionID,
		hasPathID:      route.HasPathID,
		importFiltered: route.ImportFiltered,
		filterStep:     route.FilterStep,
	})
	require.NoError(s.t, err)
	return update
}

// Waiting returns a route that waits for validation since receivedAt, and leaves
// it out of the map of pending routes.
func (s sourceRoutes) Waiting(key compactRouteKey, receivedAt time.Time, route *hexRoute) *pendingRoute {
	s.t.Helper()
	return &pendingRoute{
		peerAddr:   s.peer,
		routeKey:   key,
		update:     s.receive(key, route),
		nlri:       hexOctets(s.t, route.NLRIHex),
		verdict:    route.verdict(),
		receivedAt: receivedAt,
	}
}

// Await makes route wait for validation since receivedAt.
func (s sourceRoutes) Await(key compactRouteKey, receivedAt time.Time, route *hexRoute) {
	s.t.Helper()
	s.r.pending[pendingKey(s.peer, key)] = s.Waiting(key, receivedAt, route)
}

// Len returns how many installed routes the peer has.
func (s sourceRoutes) Len() int { return s.r.store.table(s.peer).length() }

// Delete removes the installed route of key and reports whether there was one.
func (s sourceRoutes) Delete(key compactRouteKey) bool {
	table := s.r.store.table(s.peer)
	if table == nil {
		return false
	}
	return table.remove(key)
}

// Get returns the installed route of key.
func (s sourceRoutes) Get(key compactRouteKey) (*hexRoute, bool) {
	s.t.Helper()
	stored, ok := s.r.store.table(s.peer).lookup(key)
	if !ok {
		return nil, false
	}
	return installedHex(s.t, stored), true
}

// Sequence returns the sequence of the installed route of key. A route that was
// neither stored again nor moved keeps the one it had.
func (s sourceRoutes) Sequence(key compactRouteKey) uint64 {
	s.t.Helper()
	stored, ok := s.r.store.table(s.peer).lookup(key)
	require.True(s.t, ok, "no installed route has this key")
	return stored.facts().sequence
}

// Range calls visit for each installed route in ascending sequence.
func (s sourceRoutes) Range(visit func(key compactRouteKey, sequence uint64, route *hexRoute) bool) {
	s.t.Helper()
	s.r.store.table(s.peer).walkAfter(0, func(stored storedRoute) bool {
		return visit(stored.key(), stored.facts().sequence, installedHex(s.t, stored))
	})
}

// lastSequence returns the highest sequence a record of the peer has, a record of
// a removed route included.
func (s sourceRoutes) lastSequence() uint64 {
	table := s.r.store.table(s.peer)
	if table == nil {
		return 0
	}
	var last uint64
	for class := range table.logs {
		log := &table.logs[class]
		if len(log.order) == 0 {
			continue
		}
		chunk := log.chunks[log.order[len(log.order)-1]]
		last = max(last, chunk.sequence(len(chunk.headers)-1))
	}
	return last
}

func (h *hexRoute) verdict() routeVerdict {
	return routeVerdict{validationState: h.ValidationState, ineligible: h.Ineligible, retained: h.Retained}
}

// installedHex reads an installed route back.
func installedHex(t testing.TB, stored storedRoute) *hexRoute {
	t.Helper()
	return heldHex(t, &heldRoute{routeFacts: stored.facts(), table: stored.table, stored: stored})
}

// pendingHex reads back a route that waits for validation.
func pendingHex(t testing.TB, r *AdjRIBInManager, pending *pendingRoute) *hexRoute {
	t.Helper()
	return heldHex(t, &heldRoute{
		routeFacts: r.pendingFactsLocked(pending), table: r.store.table(pending.peerAddr), pending: pending,
	})
}

func heldHex(t testing.TB, held *heldRoute) *hexRoute {
	t.Helper()
	attributes, nextHop, err := held.octets()
	require.NoError(t, err)
	return &hexRoute{
		Family:            held.family,
		AttrHex:           hex.EncodeToString(attributes),
		NHopHex:           hex.EncodeToString(nextHop),
		NLRIHex:           hex.EncodeToString(held.appendNLRI(nil)),
		PathID:            held.pathID,
		HasPathID:         held.hasPathID,
		ValidationState:   held.validationState,
		Retained:          held.retained,
		Ineligible:        held.ineligible,
		ImportFiltered:    held.importFiltered,
		FilterStep:        held.filterStep,
		MsgID:             held.messageID,
		SourcePolicyEpoch: held.policyEpoch,
		SourceOwner:       held.owner,
		SourceReceipt:     held.receipt,
		ConnectionID:      held.connectionID,
	}
}

func hexOctets(t testing.TB, text string) []byte {
	t.Helper()
	octets, err := hex.DecodeString(text)
	require.NoError(t, err)
	return octets
}
