// Design: docs/architecture/bgp/filter-irr.md -- per-network-instance runtime state and shared coordinators
// Related: state.go -- handleConfigure, followLocked, publishLocked over all instances
// Related: config_tx.go -- per-instance commit windows and section parsing

package filter_irr

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/core/configvalue"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

var (
	errIRRInstanceMissingName = errors.New("filter-irr: network/instance/*/bgp section is missing network-instance name")
	errIRRInstanceDefaultName = errors.New("filter-irr: network/instance/*/bgp section must not use reserved name default")
)

// irrInstanceState holds the runtime IRR filter state scoped to one routing
// instance. The default routing instance is embedded directly on irrPlugin
// under canonical key "" so existing default-instance code and tests access its
// fields without indirection, while named network instances live in
// irrPlugin.instances keyed by their VRF name. All instances share one compiled
// datasets map, one storeReader, and one meta/irr-interest/bgp-filter-irr key.
type irrInstanceState struct {
	name string // canonical "" for default, "<vrf>" for named instances

	// config holds the policies of every session and listen range in this
	// instance, nil before its first configure. Guarded by irrPlugin.mu.
	config *irrConfig
	// window holds every configuration that may still be running in this
	// instance while a commit applies (window.go). Guarded by irrPlugin.mu.
	window commitWindow
	// members holds the listen ranges' members followed in this instance, by
	// session with their address. Guarded by irrPlugin.mu.
	members map[session]netip.Addr
	// snapshot is the judging configurations, the shared lists and this
	// instance's members as the evaluator reads them, republished by every
	// writer of one (publishLocked).
	snapshot atomic.Pointer[irrSnapshot]
	// memberRefused counts the members memberMax refused in this instance since
	// there was last room for one, and is zero while there is room.
	memberRefused atomic.Uint64
	// pendingRemoval is true when an in-flight transaction removed this named
	// instance's BGP section and is awaiting completion or rollback. Guarded by
	// irrPlugin.mu.
	pendingRemoval bool

	// readmit holds the prefixes rejected in this instance because the list did
	// not authorize them yet (readmit.go). Nil in tests that build the plugin
	// as a literal, where nothing is held.
	readmit *readmitter
	// waits holds the peers in this instance told to wait for a list
	// (peer_waits.go). Nil in tests that ask no question.
	waits *peerWaits
}

// normalizeNetworkInstance maps empty and "default" to canonical "".
func normalizeNetworkInstance(instance string) string {
	trimmed := strings.TrimSpace(instance)
	if trimmed == "" {
		return ""
	}
	if trimmed == ni.DefaultName {
		return ""
	}
	return trimmed
}

// parseInstanceBGPSection extracts the BGP configuration subtree for a named
// network instance from a `network/instance/*/bgp` ConfigSection. An empty or
// `{}` payload, or an instance whose `bgp` block is absent, reports present
// false so partial reloads can remove that instance cleanly.
func parseInstanceBGPSection(section sdk.ConfigSection) (map[string]any, bool, error) {
	instName := strings.TrimSpace(section.NetworkInstance)
	if instName == "" {
		return nil, false, errIRRInstanceMissingName
	}
	if instName == ni.DefaultName {
		return nil, false, errIRRInstanceDefaultName
	}
	trimmed := strings.TrimSpace(section.Data)
	if trimmed == "" {
		return nil, false, nil
	}
	if trimmed == "{}" {
		return nil, false, nil
	}
	var root map[string]any
	if err := json.Unmarshal([]byte(trimmed), &root); err != nil {
		return nil, false, fmt.Errorf("%w: %w", errFilterIrrInvalidBgpConfigJson, err)
	}
	if len(root) == 0 {
		return nil, false, nil
	}
	netMap := configvalue.Section(ni.ConfigRoot, root)
	if netMap == nil {
		return nil, false, fmt.Errorf("%w: network/instance/%s/bgp missing %q root", errFilterIrrInvalidBgpConfigJson, instName, ni.ConfigRoot)
	}
	entries := configvalue.ListEntries(netMap[ni.InstanceListKey])
	for _, entry := range entries {
		if entry.Key != instName {
			continue
		}
		bgpMap, ok := entry.Fields[configRootBGP].(map[string]any)
		if !ok {
			return nil, false, nil
		}
		if len(bgpMap) == 0 {
			return nil, false, nil
		}
		return bgpMap, true, nil
	}
	return nil, false, nil
}

// lookupInstanceFast returns the runtime state for networkInstance without
// taking irrPlugin.mu, preserving the lock-free filter fast path. Returns nil
// for a named network instance that has not been configured.
func (plug *irrPlugin) lookupInstanceFast(networkInstance string) *irrInstanceState {
	inst := normalizeNetworkInstance(networkInstance)
	if inst == "" {
		return &plug.irrInstanceState
	}
	tbl := plug.instanceTable.Load()
	if tbl == nil {
		return nil
	}
	return (*tbl)[inst]
}

// instanceState returns the runtime state for networkInstance, or nil if that
// named network instance is not currently active. Safe for concurrent use.
func (plug *irrPlugin) instanceState(networkInstance string) *irrInstanceState {
	inst := normalizeNetworkInstance(networkInstance)
	if inst == "" {
		return &plug.irrInstanceState
	}
	plug.mu.RLock()
	defer plug.mu.RUnlock()
	if plug.instances == nil {
		return nil
	}
	return plug.instances[inst]
}

// instanceStateLocked returns the runtime state for networkInstance, or nil if
// that named network instance is not active. The caller MUST hold plug.mu.
func (plug *irrPlugin) instanceStateLocked(networkInstance string) *irrInstanceState {
	inst := normalizeNetworkInstance(networkInstance)
	if inst == "" {
		return &plug.irrInstanceState
	}
	if plug.instances == nil {
		return nil
	}
	return plug.instances[inst]
}

// ensureInstanceStateLocked returns the runtime state for networkInstance,
// creating and wiring it when absent. The caller MUST hold plug.mu for writing.
func (plug *irrPlugin) ensureInstanceStateLocked(networkInstance string) *irrInstanceState {
	inst := normalizeNetworkInstance(networkInstance)
	if inst == "" {
		return &plug.irrInstanceState
	}
	if plug.instances == nil {
		plug.instances = make(map[string]*irrInstanceState)
	}
	if st, ok := plug.instances[inst]; ok {
		return st
	}
	st := &irrInstanceState{name: inst}
	if plug.plugin != nil {
		engine := dispatchEngine{plugin: plug.plugin, networkInstance: inst}
		st.readmit = newReadmitter(engine, instanceReadmitSource{plug: plug, inst: st}, readmitInterval)
		st.readmit.issues = plug.issues
		st.readmit.watch = &memberWatch{plug: plug, inst: st, engine: engine}
		st.readmit.onWake = plug.wakeReadmitCoordinator
		st.readmit.onCompleted = plug.wakeReadmitCompleted
		st.waits = newPeerWaitsForInstance(plug, st, sdkWaitEngine{
			commands:        dispatchEngine{plugin: plug.plugin},
			events:          plug.plugin,
			networkInstance: inst,
		})
		st.waits.onPoke = plug.wakeWaitsCoordinator
	}
	plug.instances[inst] = st
	plug.publishInstanceTableLocked()
	return st
}

// removeInstanceStateLocked tears down a named network instance's runtime state
// without disturbing the shared datasets cache, storeReader, or any other
// network instance. The caller MUST hold plug.mu for writing.
func (plug *irrPlugin) removeInstanceStateLocked(networkInstance string) {
	inst := normalizeNetworkInstance(networkInstance)
	if inst == "" {
		return
	}
	if plug.instances == nil {
		return
	}
	st, ok := plug.instances[inst]
	if !ok {
		return
	}
	delete(plug.instances, inst)
	plug.publishInstanceTableLocked()
	st.snapshot.Store(nil)
	st.members = nil
	st.memberRefused.Store(0)
	if st.readmit != nil {
		st.readmit.retain(heldRetention{})
	}
}

// publishInstanceTableLocked publishes an immutable snapshot of plug.instances
// for lock-free lookups on the filter hot path. The caller MUST hold plug.mu
// for writing.
func (plug *irrPlugin) publishInstanceTableLocked() {
	if len(plug.instances) == 0 {
		plug.instanceTable.Store(nil)
		return
	}
	cloned := maps.Clone(plug.instances)
	plug.instanceTable.Store(&cloned)
}

// allInstancesLocked returns the default instance followed by all active named
// network instances in sorted name order. The caller MUST hold plug.mu.
func (plug *irrPlugin) allInstancesLocked() []*irrInstanceState {
	out := make([]*irrInstanceState, 0, 1+len(plug.instances))
	out = append(out, &plug.irrInstanceState)
	if len(plug.instances) == 0 {
		return out
	}
	names := make([]string, 0, len(plug.instances))
	for name := range plug.instances {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		out = append(out, plug.instances[name])
	}
	return out
}

// allInstancesSnapshot returns a slice of all active instances captured under
// plug.mu for reading.
func (plug *irrPlugin) allInstancesSnapshot() []*irrInstanceState {
	plug.mu.RLock()
	defer plug.mu.RUnlock()
	return plug.allInstancesLocked()
}

// judgingLocked answers the judging configurations for inst, the running one
// first, or none before its first configure. The caller MUST hold plug.mu.
func (st *irrInstanceState) judgingLocked() []*irrConfig {
	if len(st.window.configs) > 0 {
		return st.window.judging()
	}
	if st.config == nil {
		return nil
	}
	return []*irrConfig{st.config}
}

// instanceReadmitSource binds readmitSource to one routing instance.
type instanceReadmitSource struct {
	plug *irrPlugin
	inst *irrInstanceState
}

func (s instanceReadmitSource) heldLists(from session) ([]*irrPrefixList, bool) {
	return s.plug.heldListsInInstance(s.inst, from)
}

func (s instanceReadmitSource) readmissionOf(from session) (readmission, bool) {
	return s.plug.readmissionOfInInstance(s.inst, from)
}

// wakeReadmitCoordinator signals the single readmit coordinator goroutine that
// at least one instance has work to run. Never blocks.
func (plug *irrPlugin) wakeReadmitCoordinator() {
	if plug.readmitWake == nil {
		return
	}
	select {
	case plug.readmitWake <- struct{}{}:
	default:
	}
}

// wakeReadmitCompleted signals the single readmit coordinator goroutine that at
// least one instance completed a config transaction. Never blocks.
func (plug *irrPlugin) wakeReadmitCompleted() {
	if plug.readmitCompleted == nil {
		return
	}
	select {
	case plug.readmitCompleted <- struct{}{}:
	default:
	}
}

// wakeWaitsCoordinator signals the single peer-waits coordinator goroutine that
// at least one instance has updated state. Never blocks.
func (plug *irrPlugin) wakeWaitsCoordinator() {
	if plug.waitsWake == nil {
		return
	}
	select {
	case plug.waitsWake <- struct{}{}:
	default:
	}
}

// instanceRetry tracks readmit retry backoff for one instance inside the shared
// readmit coordinator loop without allocating per-instance timers.
type instanceRetry struct {
	waiting bool
	due     time.Time
	wait    time.Duration
	left    int
}

func newInstanceRetry() *instanceRetry {
	r := &instanceRetry{}
	r.end()
	return r
}

func (t *instanceRetry) end() {
	t.waiting = false
	t.due = time.Time{}
	t.wait = readmitRetryMin
	t.left = readmitRetries
}

func (t *instanceRetry) again(now time.Time) bool {
	if t.left == 0 {
		t.end()
		return false
	}
	t.left--
	t.waiting = true
	t.due = now.Add(t.wait)
	t.wait = min(2*t.wait, readmitRetryMax)
	return true
}

// runReadmitCoordinator drives every active instance's readmitter on one shared
// goroutine so goroutine count stays constant regardless of VRF count. Returns
// when stop closes.
func (plug *irrPlugin) runReadmitCoordinator(stop <-chan struct{}) {
	ticker := time.NewTicker(readmitInterval)
	defer ticker.Stop()
	retryTimer := time.NewTimer(time.Hour)
	retryTimer.Stop()
	defer retryTimer.Stop()

	retries := make(map[string]*instanceRetry)
	retryOf := func(name string) *instanceRetry {
		r, ok := retries[name]
		if !ok {
			r = newInstanceRetry()
			retries[name] = r
		}
		return r
	}
	armTimer := func() {
		var earliest time.Time
		for _, r := range retries {
			if !r.waiting {
				continue
			}
			if earliest.IsZero() || r.due.Before(earliest) {
				earliest = r.due
			}
		}
		if earliest.IsZero() {
			retryTimer.Stop()
			return
		}
		delay := max(time.Until(earliest), time.Millisecond)
		retryTimer.Reset(delay)
	}
	runPass := func(st *irrInstanceState) {
		r := st.readmit
		if r == nil {
			return
		}
		rt := retryOf(st.name)
		refused := r.pass(stop)
		if refused == nil {
			rt.end()
			return
		}
		if !rt.again(time.Now()) {
			r.warnUnreadSession(refused.pf, refused.err)
		}
	}

	for {
		select {
		case <-stop:
			return
		case <-plug.readmitWake:
			for _, st := range plug.allInstancesSnapshot() {
				if st.readmit == nil {
					continue
				}
				if !st.readmit.drainWake() {
					continue
				}
				st.readmit.promoteMembers()
				if retryOf(st.name).waiting {
					continue
				}
				runPass(st)
			}
			armTimer()
		case <-plug.readmitCompleted:
			now := time.Now()
			for _, st := range plug.allInstancesSnapshot() {
				if st.readmit == nil {
					continue
				}
				if !st.readmit.drainCompleted() {
					continue
				}
				rt := retryOf(st.name)
				rt.end()
				rt.again(now)
			}
			armTimer()
		case <-retryTimer.C:
			now := time.Now()
			for _, st := range plug.allInstancesSnapshot() {
				rt, ok := retries[st.name]
				if !ok {
					continue
				}
				if !rt.waiting {
					continue
				}
				if rt.due.After(now) {
					continue
				}
				rt.waiting = false
				runPass(st)
			}
			armTimer()
		case <-ticker.C:
			active := plug.allInstancesSnapshot()
			live := make(map[string]struct{}, len(active))
			for _, st := range active {
				live[st.name] = struct{}{}
				if st.readmit == nil {
					continue
				}
				st.readmit.tick(stop)
				runPass(st)
			}
			for name := range retries {
				if _, ok := live[name]; !ok {
					delete(retries, name)
				}
			}
			armTimer()
		}
	}
}

// runWaitsCoordinator drives every active instance's peerWaits on one shared
// goroutine so goroutine count stays constant regardless of VRF count. Returns
// when ctx is canceled.
func (plug *irrPlugin) runWaitsCoordinator(ctx context.Context) {
	again := time.NewTimer(fetchReportInterval)
	again.Stop()
	defer again.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-plug.waitsWake:
		case <-again.C:
		}
		anyWaiting := false
		for _, st := range plug.allInstancesSnapshot() {
			if st.waits == nil {
				continue
			}
			st.waits.drainWake()
			if st.waits.pass(ctx) {
				anyWaiting = true
			}
		}
		if anyWaiting {
			again.Reset(fetchReportInterval)
		}
	}
}

// formatInstanceLabel formats a non-empty network instance name for diagnostic
// messages, returning "" for the default routing instance.
func formatInstanceLabel(networkInstance string) string {
	if networkInstance == "" {
		return ""
	}
	return " in network instance " + networkInstance
}
