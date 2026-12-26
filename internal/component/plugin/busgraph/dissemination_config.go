// Design: docs/architecture/api/process-protocol.md -- candidate Stage 1 grants.
// Related: dissemination.go -- peer dissemination ownership resolution.
package busgraph

import (
	"fmt"
	"maps"
	"slices"
	"sync"

	plugin "github.com/ze-software/ze/internal/component/plugin"
)

// DisseminationConfigResolver projects one namespace's resolved participants
// from a whole candidate tree. It MUST apply nothing or retain the tree. The
// returned values are borrowed only until the caller builds its owned graph.
type DisseminationConfigResolver func(map[string]any) ([]DeliveryPeer, error)

var disseminationConfigResolvers struct {
	sync.RWMutex
	byNamespace map[string]DisseminationConfigResolver
}

// RegisterDisseminationConfigResolver installs the namespace owner's pure
// config projection. Call from init, before startup; safe for concurrent reads.
// Infrastructure never parses a protocol's config or imports its component.
func RegisterDisseminationConfigResolver(namespace string, resolve DisseminationConfigResolver) error {
	if namespace == "" {
		return fmt.Errorf("dissemination config resolver has no namespace")
	}
	if resolve == nil {
		return fmt.Errorf("dissemination config resolver %q is nil", namespace)
	}
	disseminationConfigResolvers.Lock()
	defer disseminationConfigResolvers.Unlock()
	if disseminationConfigResolvers.byNamespace[namespace] != nil {
		return fmt.Errorf("dissemination config resolver %q is already registered", namespace)
	}
	if disseminationConfigResolvers.byNamespace == nil {
		disseminationConfigResolvers.byNamespace = make(map[string]DisseminationConfigResolver)
	}
	disseminationConfigResolvers.byNamespace[namespace] = resolve
	return nil
}

// SnapshotDisseminationConfigResolvers saves and clears the registered
// dissemination config resolvers, returning a restore function. Intended for
// tests isolating resolver registrations.
func SnapshotDisseminationConfigResolvers() func() {
	disseminationConfigResolvers.Lock()
	before := maps.Clone(disseminationConfigResolvers.byNamespace)
	disseminationConfigResolvers.byNamespace = make(map[string]DisseminationConfigResolver)
	disseminationConfigResolvers.Unlock()
	return func() {
		disseminationConfigResolvers.Lock()
		disseminationConfigResolvers.byNamespace = before
		disseminationConfigResolvers.Unlock()
	}
}

// CandidateDisseminationScope holds cloned candidate DeliveryPeers per
// namespace and the candidate central BusConfig for one Configure attempt.
type CandidateDisseminationScope struct {
	PeersByNS map[string][]DeliveryPeer
	BusCfg    plugin.BusConfig
}

// CaptureCandidateDissemination captures candidate DeliveryPeers and BusConfig
// from tree for one Configure attempt, compiled on demand once Stage 1 runtime
// declarations arrive.
func CaptureCandidateDissemination(tree map[string]any) (*CandidateDisseminationScope, error) {
	disseminationConfigResolvers.RLock()
	resolvers := make(map[string]DisseminationConfigResolver, len(disseminationConfigResolvers.byNamespace))
	namespaces := make([]string, 0, len(disseminationConfigResolvers.byNamespace))
	for namespace, resolve := range disseminationConfigResolvers.byNamespace {
		resolvers[namespace] = resolve
		namespaces = append(namespaces, namespace)
	}
	disseminationConfigResolvers.RUnlock()
	slices.Sort(namespaces)

	busCfg, err := plugin.ExtractBusConfigFromMap(tree)
	if err != nil {
		return nil, err
	}
	peersByNS := make(map[string][]DeliveryPeer, len(namespaces))
	for _, namespace := range namespaces {
		peers, err := resolvers[namespace](tree)
		if err != nil {
			return nil, err
		}
		peersByNS[namespace] = CloneDeliveryPeers(peers)
	}
	return &CandidateDisseminationScope{
		PeersByNS: peersByNS,
		BusCfg:    busCfg,
	}, nil
}
