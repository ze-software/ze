// Design: docs/architecture/buffer-architecture.md -- message source registry

package source

import (
	"net/netip"
	"sync"

	"github.com/ze-software/ze/internal/core/networkinstance"
)

// peerSourceKey scopes a peer IP reverse lookup to its normalized network
// instance ("" for default).
type peerSourceKey struct {
	instance string
	ip       netip.Addr
}

func normalizeInstance(instance string) string {
	if instance == "" {
		return ""
	}
	if instance == networkinstance.DefaultName {
		return ""
	}
	return instance
}

// Registry manages source registration and lookup.
// Thread-safe for concurrent access.
// ID ranges: 0=config, 1-99999=peers, 100000=reserved, 100001+=apis.
type Registry struct {
	mu sync.RWMutex

	// Sources indexed by ID. Sparse map since IDs have gaps between ranges.
	sources map[SourceID]*Source

	// Next ID counters
	nextPeerID SourceID
	nextAPIID  SourceID

	// Reverse indexes for O(1) lookup
	peerIdx map[peerSourceKey]SourceID
	apiIdx  map[string]SourceID
}

// NewRegistry creates an empty Registry with config source pre-registered.
func NewRegistry() *Registry {
	r := &Registry{
		sources:    make(map[SourceID]*Source),
		nextPeerID: SourceIDPeerMin,
		nextAPIID:  SourceIDAPIMin,
		peerIdx:    make(map[peerSourceKey]SourceID),
		apiIdx:     make(map[string]SourceID),
	}
	// Pre-register singleton config source
	r.sources[SourceIDConfig] = &Source{
		ID:     SourceIDConfig,
		Active: true,
	}
	return r
}

// RegisterPeer registers a BGP peer in the default network instance and
// returns its SourceID. If the peer IP is already registered, reactivates and
// updates AS. Returns InvalidSourceID if peer ID space exhausted.
func (r *Registry) RegisterPeer(ip netip.Addr, as uint32) SourceID {
	return r.RegisterPeerInInstance("", ip, as)
}

// RegisterPeerInInstance registers a BGP peer in instance ("" or "default"
// normalizes to the default network instance) and returns its SourceID. If
// (instance, ip) is already registered, reactivates it and updates AS.
// Returns InvalidSourceID if peer ID space is exhausted.
func (r *Registry) RegisterPeerInInstance(instance string, ip netip.Addr, as uint32) SourceID {
	norm := normalizeInstance(instance)
	key := peerSourceKey{instance: norm, ip: ip}

	r.mu.Lock()
	defer r.mu.Unlock()

	// Check if already registered
	if id, ok := r.peerIdx[key]; ok {
		src := r.sources[id]
		src.Active = true
		src.PeerAS = as
		return id
	}

	// Check ID space
	if r.nextPeerID > SourceIDPeerMax {
		return InvalidSourceID
	}

	// Assign new ID
	id := r.nextPeerID
	r.nextPeerID++

	r.sources[id] = &Source{
		ID:              id,
		Active:          true,
		NetworkInstance: norm,
		PeerIP:          ip,
		PeerAS:          as,
	}
	r.peerIdx[key] = id
	return id
}

// registerAPI registers an API process and returns its SourceID.
// If the API name is already registered, reactivates it.
// Returns InvalidSourceID if name is empty or ID space exhausted.
func (r *Registry) registerAPI(name string) SourceID {
	if name == "" {
		return InvalidSourceID
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	// Check if already registered
	if id, ok := r.apiIdx[name]; ok {
		r.sources[id].Active = true
		return id
	}

	// Check ID space (must not reach InvalidSourceID)
	if r.nextAPIID >= InvalidSourceID {
		return InvalidSourceID
	}

	// Assign new ID
	id := r.nextAPIID
	r.nextAPIID++

	r.sources[id] = &Source{
		ID:     id,
		Active: true,
		Name:   name,
	}
	r.apiIdx[name] = id
	return id
}

// configID returns the singleton config source ID.
func (r *Registry) configID() SourceID {
	return SourceIDConfig
}

// Get retrieves the source by ID.
// Returns copy to prevent mutation without lock.
// Returns (Source{}, false) if the ID is invalid or not registered.
func (r *Registry) Get(id SourceID) (Source, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	if id == InvalidSourceID {
		return Source{}, false
	}
	src, ok := r.sources[id]
	if !ok {
		return Source{}, false
	}
	return *src, true
}

// LookupPeer looks up a peer in the default network instance by IP address.
// Returns (InvalidSourceID, false) if not found.
func (r *Registry) LookupPeer(ip netip.Addr) (SourceID, bool) {
	return r.LookupPeerInInstance("", ip)
}

// LookupPeerInInstance looks up a peer in instance ("" or "default" normalizes
// to default) by IP address. Returns (InvalidSourceID, false) if not found.
func (r *Registry) LookupPeerInInstance(instance string, ip netip.Addr) (SourceID, bool) {
	key := peerSourceKey{instance: normalizeInstance(instance), ip: ip}

	r.mu.RLock()
	defer r.mu.RUnlock()

	id, ok := r.peerIdx[key]
	if !ok {
		return InvalidSourceID, false
	}
	return id, true
}

// getByPeerIP looks up a peer by IP address in the default network instance.
// Returns (InvalidSourceID, false) if not found.
func (r *Registry) getByPeerIP(ip netip.Addr) (SourceID, bool) {
	return r.LookupPeerInInstance("", ip)
}

// getByAPIName looks up an API by name.
// Returns (InvalidSourceID, false) if not found.
func (r *Registry) getByAPIName(name string) (SourceID, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	id, ok := r.apiIdx[name]
	return id, ok
}

// Deactivate marks a source as inactive.
// The source remains in the registry for historical lookup.
func (r *Registry) Deactivate(id SourceID) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if src, ok := r.sources[id]; ok {
		src.Active = false
	}
}

// IsActive returns whether the source is currently active.
func (r *Registry) IsActive(id SourceID) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()

	if src, ok := r.sources[id]; ok {
		return src.Active
	}
	return false
}

// String returns the formatted string for a source ID.
func (r *Registry) String(id SourceID) string {
	src, ok := r.Get(id)
	if !ok {
		return unknown
	}
	return src.String()
}

// Count returns the number of registered sources.
func (r *Registry) Count() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.sources)
}

// DefaultRegistry is the global registry instance.
var DefaultRegistry = NewRegistry()
