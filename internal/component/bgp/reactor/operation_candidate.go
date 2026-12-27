// Design: docs/architecture/config/apply-ordering.md -- BGP peer operation handlers
// Related: operation.go -- the verify and apply handlers that read the candidate

package reactor

import (
	"fmt"
	"sync"
)

// operationCandidate is the candidate config one reload transaction resolved
// through the reload function: every configured peer, with its filter chains,
// routes and bindings. A transaction's add-peer and modify-peer operations, in
// verify and again in apply, each need their peer from it, and resolving it is
// a full read and parse of the config, so it is resolved once per transaction
// and shared (operationCandidateSlot). Immutable once stored.
type operationCandidate struct {
	txID   string
	path   string
	loaded loadedConfig
}

// operationCandidateSlot holds the candidate of at most one transaction. Its
// lifetime is the transaction's: the BGP plugin's config-complete receipt
// (CompleteSourcePolicyTx, sent accepted or rejected, after any rollback)
// drops it, and a resolution for any other transaction replaces it, so a
// transaction that never reaches its receipt holds nothing past the next one.
// Safe for concurrent use: mu also serializes resolution, so concurrent
// operations of one transaction resolve once.
type operationCandidateSlot struct {
	// ownership holds the fileless binding stable from a named callback's
	// admission through its last side effect. mu separately serializes loads.
	ownership       sync.RWMutex
	mu              sync.Mutex
	current         *operationCandidate
	instanceCurrent map[string]*operationCandidate
	treeTxID        string
	treeLoad        ReloadFunc
	treeMap         map[string]any
}

// BindConfigTransaction lends a fileless reactor the coordinator's complete
// candidate for section verify and named operations. The ordinary operation
// callback carries only the peer's own leaves. A scoped source lets the tree
// pipeline resolve all inherited settings and other roots once for this
// transaction. The caller releases it even when verify aborts.
func (a *reactorAPIAdapter) BindConfigTransaction(txID string, tree map[string]any) func() {
	r := a.r
	r.mu.RLock()
	treeLoad := r.treeReloadFunc
	fileBacked := r.reloadFunc != nil && r.config.ConfigPath != ""
	r.mu.RUnlock()
	if fileBacked {
		return nil
	}
	// refuse-by-default: guards loadPeersFromFileOrBlock -- a standalone reactor without a tree loader uses the supplied BGP block and has no binding to release.
	if treeLoad == nil {
		return nil
	}
	s := &r.operationCandidate
	s.ownership.Lock()
	defer s.ownership.Unlock()
	s.mu.Lock()
	s.treeTxID = txID
	s.treeMap = tree
	s.treeLoad = func(string) ([]*PeerSettings, Globals, []*DynamicGroupConfig, error) {
		return treeLoad(tree)
	}
	s.mu.Unlock()
	return func() { s.drop(txID) }
}

// enterOperation admits named callbacks of a fileless coordinator only for
// the currently bound transaction. Holding the read lock also prevents a new
// binding (or its release) from overtaking an admitted apply. Direct calls
// have no transaction ID. File-backed and never-bound reactors keep their own
// candidate loading behavior.
func (s *operationCandidateSlot) enterOperation(txID string) (func(), error) {
	if txID == "" {
		return nil, nil //nolint:nilnil // A direct call owns no transaction lock to release.
	}
	s.ownership.RLock()
	if s.treeTxID == "" {
		s.ownership.RUnlock()
		return nil, nil //nolint:nilnil // This reactor has never bound a fileless candidate. The operation uses its ordinary loader.
	}
	if s.treeTxID == txID && s.treeLoad != nil {
		return s.ownership.RUnlock, nil
	}
	s.ownership.RUnlock()
	return nil, fmt.Errorf("bgp operation: transaction %s has no active fileless candidate", txID)
}

// fromTree reads the candidate of a fileless transaction. Section callbacks
// carry no transaction ID and use the source held for their execution by the
// coordinator. Named callbacks must match the transaction they name.
func (s *operationCandidateSlot) fromTree(txID string) (loadedConfig, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if txID != "" && s.treeTxID != "" && (txID != s.treeTxID || s.treeLoad == nil) {
		return loadedConfig{}, true, fmt.Errorf("bgp operation: transaction %s has no active fileless candidate", txID)
	}
	if s.treeLoad == nil {
		return loadedConfig{}, false, nil
	}
	loaded, err := s.loadLocked(s.treeTxID, "", s.treeLoad)
	return loaded, true, err
}

// load answers the whole pure candidate population, including dynamic groups.
// Parsing is shared within a transaction; runtime ownership is resolved later
// on a copied graph, so verify cannot cache authority for the apply phase.
func (s *operationCandidateSlot) load(txID, path string, load ReloadFunc) (loadedConfig, error) {
	if txID == "" {
		peers, globals, groups, err := load(path)
		return loadedConfig{peers: peers, globals: globals, groups: dynamicGroupsReadAs(groups)}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadLocked(txID, path, load)
}

func (s *operationCandidateSlot) loadLocked(txID, path string, load ReloadFunc) (loadedConfig, error) {
	if held := s.current; held != nil && held.txID == txID && held.path == path {
		return held.loaded, nil
	}
	peers, globals, groups, err := load(path)
	if err != nil {
		return loadedConfig{}, err
	}
	loaded := loadedConfig{peers: peers, globals: globals, groups: dynamicGroupsReadAs(groups)}
	s.current = &operationCandidate{txID: txID, path: path, loaded: loaded}
	return loaded, nil
}

// drop forgets txID's candidate, and no other transaction's.
func (s *operationCandidateSlot) drop(txID string) {
	s.ownership.Lock()
	defer s.ownership.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.treeTxID == txID {
		// Keep the identity after releasing the tree: a late named callback
		// still belongs to a coordinator and cannot fall back to bare leaves.
		s.treeLoad = nil
		s.treeMap = nil
	}
	if s.current != nil && s.current.txID == txID {
		s.current = nil
	}
	for inst, held := range s.instanceCurrent {
		if held != nil && held.txID == txID {
			delete(s.instanceCurrent, inst)
		}
	}
}

func (s *operationCandidateSlot) fromTreeInstance(txID, inst string, load InstanceTreeReloadFunc) (loadedConfig, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if txID != "" && s.treeTxID != "" && (txID != s.treeTxID || s.treeLoad == nil) {
		return loadedConfig{}, true, fmt.Errorf("bgp operation: transaction %s has no active fileless candidate", txID)
	}
	if s.treeLoad == nil {
		return loadedConfig{}, false, nil
	}
	if load == nil {
		return loadedConfig{}, false, nil
	}
	if held := s.instanceCurrent[inst]; held != nil && held.txID == s.treeTxID && held.path == "" {
		return held.loaded, true, nil
	}
	instBGPMaps := extractRunningInstanceBGPMaps(s.treeMap)
	bgpTree := instBGPMaps[inst]
	if len(bgpTree) == 0 {
		return loadedConfig{}, true, nil
	}
	peers, globals, _, groups, err := load(inst, bgpTree, s.treeMap)
	if err != nil {
		return loadedConfig{}, true, err
	}
	stampInstanceSettings(inst, peers, groups)
	loaded := loadedConfig{peers: peers, globals: globals, groups: dynamicGroupsReadAs(groups)}
	if s.instanceCurrent == nil {
		s.instanceCurrent = make(map[string]*operationCandidate)
	}
	s.instanceCurrent[inst] = &operationCandidate{txID: s.treeTxID, path: "", loaded: loaded}
	return loaded, true, nil
}

func (s *operationCandidateSlot) loadInstance(txID, path, inst string, load InstanceFileReloadFunc) (loadedConfig, error) {
	if txID == "" {
		peers, globals, _, groups, err := load(inst, path)
		if err != nil {
			return loadedConfig{}, err
		}
		stampInstanceSettings(inst, peers, groups)
		return loadedConfig{peers: peers, globals: globals, groups: dynamicGroupsReadAs(groups)}, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if held := s.instanceCurrent[inst]; held != nil && held.txID == txID && held.path == path {
		return held.loaded, nil
	}
	peers, globals, _, groups, err := load(inst, path)
	if err != nil {
		return loadedConfig{}, err
	}
	stampInstanceSettings(inst, peers, groups)
	loaded := loadedConfig{peers: peers, globals: globals, groups: dynamicGroupsReadAs(groups)}
	if s.instanceCurrent == nil {
		s.instanceCurrent = make(map[string]*operationCandidate)
	}
	s.instanceCurrent[inst] = &operationCandidate{txID: txID, path: path, loaded: loaded}
	return loaded, nil
}

// copyOperationCandidate isolates the structs ownership resolution writes.
// Slices, maps and compiled policies remain immutable borrowed values, as in
// settingsSnapshot. Dynamic group runtime atomics are not copied.
func copyOperationCandidate(loaded loadedConfig) loadedConfig {
	copySettings := func(settings *PeerSettings) *PeerSettings {
		if settings == nil {
			return nil
		}
		copy := *settings
		return &copy
	}
	copy := loaded
	copy.peers = make([]*PeerSettings, len(loaded.peers))
	for i, peer := range loaded.peers {
		copy.peers[i] = copySettings(peer)
	}
	copy.groups.groups = make([]*DynamicGroupConfig, len(loaded.groups.groups))
	for i, group := range loaded.groups.groups {
		copy.groups.groups[i] = &DynamicGroupConfig{GroupName: group.GroupName,
			Ranges: group.Ranges, MaxPeers: group.MaxPeers, Template: group.Template,
			Settings: copySettings(group.Settings)}
	}
	return copy
}

// operationCandidatePeer answers one peer from an already isolated population.
func operationCandidatePeer(peers []*PeerSettings, name string) (*PeerSettings, error) {
	for _, peer := range peers {
		if peer != nil && peer.Name == name {
			return peer, nil
		}
	}
	return nil, fmt.Errorf("%w: %s", errPeerNotInReloadConfig, name)
}
