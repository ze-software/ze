// Design: docs/architecture/plugin/rib-storage-design.md -- Option B2 single-process per-instance RPKI validation state
// Overview: rpki.go -- rPKIPlugin sharing one ROACache, aSPACache, and RTR session group across VRFs
// Related: rpki_config_verify.go -- per-instance ConfigSection parsing
// Related: rpki_reload.go -- per-instance config transition and teardown
package rpki

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/bgp/configjson"
	"github.com/ze-software/ze/internal/component/bgp/retention"
	"github.com/ze-software/ze/internal/core/configvalue"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// rpkiInstanceState holds per-network-instance runtime validation state.
// The shared ROACache, aSPACache, and RTR session group live on rPKIPlugin so
// VRPs and ASPA records are never duplicated per VRF.
type rpkiInstanceState struct {
	retentionVerdicts retention.Ledger
	aspaTracker       *aSPATracker
	// originTracker records active routes for RFC 6811 Section 4 re-validation when the ROA
	// cache (VRP set) changes. Populated whenever origin validation runs (independent of ASPA).
	originTracker *originTracker
	// perPeerActions holds per-peer resolved action overrides keyed by configjson.KeyFor
	// (a remote IP, or a dynamic group's name for the template its members inherit),
	// swapped atomically on each config reload. nil (or a miss) means the route uses the
	// global actions.
	// Read lock-free from the validation worker; published during config apply.
	perPeerActions atomic.Pointer[map[configjson.PeerConfigKey]peerActionSet]
	// delivered is the newest UPDATE each live source handed this plugin, counted
	// whether or not validation was active to judge it: awaitDeliveredStored
	// compares it with what Adj-RIB-In holds. deliveredMu guards it and nests
	// inside validationMu. The live sources bound it: DOWN removes its own.
	deliveredMu sync.Mutex
	delivered   map[rpkiSource]deliveredUpdate
	// asTransWarned records, by peer address, the AS_TRANS peers whose routes
	// the ASPA neighbor-AS step has already reported Invalid, so the warning is
	// logged once per peer and not once per route. Its size is bounded by the
	// configured peers. Safe for concurrent use.
	asTransWarned sync.Map
}

type namedRPKIInstance struct {
	name  string
	state *rpkiInstanceState
}

// normalizeNetworkInstance maps "" and "default" to canonical "" so default-instance
// state, keys, and wire payloads stay uniform.
func normalizeNetworkInstance(instance string) string {
	if instance == ni.DefaultName {
		return ""
	}
	return instance
}

// metricInstanceLabel returns the Prometheus network_instance label value:
// "default" for the default instance and the VRF name for named instances.
func metricInstanceLabel(instance string) string {
	inst := normalizeNetworkInstance(instance)
	if inst == "" {
		return ni.DefaultName
	}
	return inst
}

// instanceState returns the runtime state for networkInstance, or nil if a named
// instance is not currently active. For the default instance ("") it always returns
// the embedded default state.
func (rp *rPKIPlugin) instanceState(networkInstance string) *rpkiInstanceState {
	inst := normalizeNetworkInstance(networkInstance)
	if inst == "" {
		return &rp.rpkiInstanceState
	}
	rp.instancesMu.RLock()
	st := rp.instances[inst]
	rp.instancesMu.RUnlock()
	return st
}

// ensureInstanceState returns the runtime state for networkInstance, creating and
// registering it if absent. Safe for concurrent use.
func (rp *rPKIPlugin) ensureInstanceState(networkInstance string) *rpkiInstanceState {
	inst := normalizeNetworkInstance(networkInstance)
	if inst == "" {
		rp.instancesMu.Lock()
		if rp.rpkiInstanceState.originTracker == nil {
			rp.rpkiInstanceState.originTracker = newOriginTracker()
		}
		if rp.rpkiInstanceState.aspaTracker == nil {
			rp.rpkiInstanceState.aspaTracker = newASPATracker()
		}
		if rp.instances == nil {
			rp.instances = make(map[string]*rpkiInstanceState)
		}
		rp.instances[""] = &rp.rpkiInstanceState
		rp.instancesMu.Unlock()
		return &rp.rpkiInstanceState
	}

	rp.instancesMu.RLock()
	if st := rp.instances[inst]; st != nil {
		rp.instancesMu.RUnlock()
		return st
	}
	rp.instancesMu.RUnlock()

	rp.instancesMu.Lock()
	defer rp.instancesMu.Unlock()
	if rp.instances == nil {
		rp.instances = make(map[string]*rpkiInstanceState)
	}
	if st := rp.instances[inst]; st != nil {
		return st
	}
	st := &rpkiInstanceState{
		originTracker: newOriginTracker(),
		aspaTracker:   newASPATracker(),
	}
	rp.instances[inst] = st
	return st
}

// removeInstanceState tears down only the named network instance's trackers,
// per-peer actions, delivered-update watermarks, and retention verdicts. It
// leaves the shared ROACache, aSPACache, RTR sessions, and every other VRF
// untouched. Calling it for "" clears default-instance state in place.
func (rp *rPKIPlugin) removeInstanceState(networkInstance string) {
	inst := normalizeNetworkInstance(networkInstance)
	var st *rpkiInstanceState
	rp.instancesMu.Lock()
	if inst == "" {
		st = &rp.rpkiInstanceState
	} else if rp.instances != nil {
		st = rp.instances[inst]
		delete(rp.instances, inst)
	}
	rp.instancesMu.Unlock()

	if st == nil {
		return
	}
	if st.originTracker != nil {
		st.originTracker.clear()
	}
	if st.aspaTracker != nil {
		st.aspaTracker.clear()
	}
	st.perPeerActions.Store(nil)
	st.deliveredMu.Lock()
	clear(st.delivered)
	st.deliveredMu.Unlock()
	st.retentionVerdicts = retention.Ledger{}
	st.asTransWarned.Clear()
}

// allInstances returns a deterministic snapshot of every active instance state,
// with default ("") first followed by named VRFs in sorted order.
func (rp *rPKIPlugin) allInstances() []namedRPKIInstance {
	rp.instancesMu.RLock()
	result := make([]namedRPKIInstance, 0, len(rp.instances)+1)
	hasDefault := false
	for name, st := range rp.instances {
		if st == nil {
			continue
		}
		if name == "" {
			hasDefault = true
		}
		result = append(result, namedRPKIInstance{name: name, state: st})
	}
	if !hasDefault && (rp.rpkiInstanceState.originTracker != nil || rp.rpkiInstanceState.aspaTracker != nil) {
		result = append(result, namedRPKIInstance{name: "", state: &rp.rpkiInstanceState})
	}
	rp.instancesMu.RUnlock()

	slices.SortFunc(result, func(a, b namedRPKIInstance) int {
		return strings.Compare(a.name, b.name)
	})
	return result
}

// peerActionsForInstance returns the per-peer action override map for networkInstance,
// or nil when no peer/group overrides exist in that instance.
func (rp *rPKIPlugin) peerActionsForInstance(networkInstance string) map[configjson.PeerConfigKey]peerActionSet {
	st := rp.instanceState(networkInstance)
	if st == nil {
		return nil
	}
	p := st.perPeerActions.Load()
	if p == nil {
		return nil
	}
	return *p
}

// applyInstancePeerActions installs per-peer action maps for default and every
// configured named instance, tearing down named instances that are no longer
// configured.
func (rp *rPKIPlugin) applyInstancePeerActions(cfg *rpkiConfig) {
	if cfg == nil {
		rp.rpkiInstanceState.perPeerActions.Store(nil)
		return
	}
	defaultActions := cfg.PeerActions
	rp.ensureInstanceState("").perPeerActions.Store(&defaultActions)

	for inst := range cfg.ConfiguredInstances {
		actions := cfg.InstancePeerActions[inst]
		rp.ensureInstanceState(inst).perPeerActions.Store(&actions)
	}

	// Remove any previously active named instances absent from the new config.
	var stale []string
	rp.instancesMu.RLock()
	for inst := range rp.instances {
		if inst == "" {
			continue
		}
		if _, ok := cfg.ConfiguredInstances[inst]; !ok {
			stale = append(stale, inst)
		}
	}
	rp.instancesMu.RUnlock()
	for _, inst := range stale {
		rp.removeInstanceState(inst)
	}
}

// parseInstanceBGPSection extracts the BGP subtree from a network/instance/*/bgp
// ConfigSection. An empty object ("{}") or empty instance list indicates that the
// instance's BGP block was removed (present == false).
func parseInstanceBGPSection(s sdk.ConfigSection) (map[string]any, bool, error) {
	if s.NetworkInstance == "" {
		return nil, false, errors.New("rpki: network instance bgp section: missing network-instance name")
	}
	if s.NetworkInstance == ni.DefaultName {
		return nil, false, fmt.Errorf("rpki: network instance %s bgp section: default instance belongs at top-level bgp", s.NetworkInstance)
	}
	if strings.TrimSpace(s.Data) == "" {
		return nil, false, nil
	}
	var section map[string]any
	if err := json.Unmarshal([]byte(s.Data), &section); err != nil {
		return nil, false, fmt.Errorf("rpki: network instance %s bgp section: unmarshal: %w", s.NetworkInstance, err)
	}
	if section == nil {
		return nil, false, fmt.Errorf("rpki: network instance %s bgp section: null is not an object", s.NetworkInstance)
	}
	if len(section) == 0 {
		return nil, false, nil
	}
	networkMap := configvalue.Section(ni.ConfigRoot, section)
	if networkMap == nil {
		return nil, false, fmt.Errorf("rpki: network instance %s bgp section: missing %s container", s.NetworkInstance, ni.ConfigRoot)
	}
	entries := configvalue.ListEntries(networkMap[ni.InstanceListKey])
	if len(entries) == 0 {
		return nil, false, nil
	}
	if len(entries) > 1 {
		return nil, false, fmt.Errorf("rpki: network instance %s bgp section: holds %d instances, want 1", s.NetworkInstance, len(entries))
	}
	entry := entries[0]
	if entry.Key != s.NetworkInstance {
		return nil, false, fmt.Errorf("rpki: network instance %s bgp section: holds instance %q", s.NetworkInstance, entry.Key)
	}
	rawBGP, present := entry.Fields[configRootBGP]
	if !present {
		return nil, false, nil
	}
	bgpTree, ok := rawBGP.(map[string]any)
	if !ok {
		return nil, false, fmt.Errorf("rpki: network instance %s bgp section: bgp value holds %T, not an object", s.NetworkInstance, rawBGP)
	}
	return bgpTree, true, nil
}

// extractJSONEventNetworkInstance extracts and normalizes the network-instance
// field from a JSON BGP event string (enveloped or bare).
func extractJSONEventNetworkInstance(jsonStr string) string {
	data := []byte(jsonStr)
	if env, err := rpc.ParseEventEnvelope(jsonStr); err == nil && len(env.Payload) > 0 {
		data = env.Payload
	}
	var doc struct {
		NetworkInstance string `json:"network-instance"`
		BGP             struct {
			NetworkInstance string `json:"network-instance"`
		} `json:"bgp"`
	}
	// refuse-by-default: guards runRPKIPlugin -- unparseable JSON is rejected by bgp.ParseEvent next; absent network-instance is the default instance
	if err := json.Unmarshal(data, &doc); err != nil {
		return ""
	}
	if doc.BGP.NetworkInstance != "" {
		return normalizeNetworkInstance(doc.BGP.NetworkInstance)
	}
	return normalizeNetworkInstance(doc.NetworkInstance)
}
