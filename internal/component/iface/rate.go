// Design: docs/features/interfaces.md — Per-interface rate tracking
// Related: counters.go — baseline store for clear counters
// Related: backend.go — Backend.ListInterfaces (raw kernel stats source)
// Related: register.go — ConfigureMetrics callback and lifecycle
// Related: metric_traffic.go — what the metrics show, from the same listing

package iface

import (
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/core/metrics"
)

// metricLabelName is the Prometheus label whose value is the interface name.
// It names the column, not the interface.
const metricLabelName = "name"

type ifaceMetrics struct {
	// ownedDevices counts plugin-owned devices (macvlan) per owner. Updated
	// by the owned-device registry (device_owner.go) on register/unregister
	// and by the reconcile device pass.
	ownedDevices metrics.GaugeVec
	// delegatedPrefixes counts the delegated prefixes a pppoe-client's DHCPv6
	// lease holds, by the client's configured name (delegated_lease.go,
	// delegations.record). 0 says the client holds no delegation, so no LAN
	// unit numbered from it has a /64 (RFC 9915 Section 6.3).
	delegatedPrefixes metrics.GaugeVec
	// backendTimeouts counts the requests that the data plane left unanswered, whoever sent
	// them (BackendTimeouts). publishBackendTimeouts raises it.
	backendTimeouts metrics.Counter
	// timeoutsMu guards timeoutsPublished, how many of them backendTimeouts has.
	timeoutsMu        sync.Mutex
	timeoutsPublished uint64
}

var ifaceMetricsPtr atomic.Pointer[ifaceMetrics]

// publishBackendTimeouts brings the counter to the total of BackendTimeouts. The rate tracker
// calls it each second, so a request that got no answer shows in the counter a moment later.
func publishBackendTimeouts() {
	m := ifaceMetricsPtr.Load()
	if m == nil {
		return
	}
	m.timeoutsMu.Lock()
	defer m.timeoutsMu.Unlock()
	total := BackendTimeouts()
	m.backendTimeouts.Add(float64(total - m.timeoutsPublished))
	m.timeoutsPublished = total
}

func bindMetricsRegistry(reg metrics.Registry) {
	if reg == nil {
		return
	}
	m := &ifaceMetrics{
		ownedDevices: reg.GaugeVec("ze_iface_owned_devices", "Plugin-owned devices (macvlan) per owner", []string{"owner"}),
		delegatedPrefixes: reg.GaugeVec("ze_iface_delegated_prefixes_held",
			"Delegated prefixes the DHCPv6 lease of a pppoe-client holds, by client name", []string{metricLabelName}),
		backendTimeouts: reg.Counter("ze_iface_backend_timeouts_total",
			"Requests of the interface backend that the data plane did not answer in time"),
	}
	ifaceMetricsPtr.Store(m)
	publishBackendTimeouts()
}

var globalTracker atomic.Pointer[rateTracker]

// CollectNotifyFunc is called after each collect() cycle with the raw
// (pre-baseline) interface data from ListInterfaces().
type CollectNotifyFunc func([]InterfaceInfo)

type collectSubscribers struct {
	entries []collectEntry
}

type collectEntry struct {
	id int
	fn CollectNotifyFunc
}

var (
	collectSubsMu  sync.Mutex
	collectSubsPtr = func() *atomic.Pointer[collectSubscribers] {
		var p atomic.Pointer[collectSubscribers]
		p.Store(&collectSubscribers{})
		return &p
	}()
	collectSubsSeq int
	legacySubID    int
)

// SubscribeCollectNotify registers a callback invoked after each collect()
// cycle with raw interface data. Returns an ID used to unsubscribe.
// Multiple subscribers are supported; all are invoked on each tick.
func SubscribeCollectNotify(fn CollectNotifyFunc) int {
	collectSubsMu.Lock()
	defer collectSubsMu.Unlock()

	collectSubsSeq++
	id := collectSubsSeq

	old := collectSubsPtr.Load()
	next := &collectSubscribers{
		entries: make([]collectEntry, len(old.entries)+1),
	}
	copy(next.entries, old.entries)
	next.entries[len(old.entries)] = collectEntry{id: id, fn: fn}
	collectSubsPtr.Store(next)
	return id
}

// UnsubscribeCollectNotify removes the subscriber with the given ID.
func UnsubscribeCollectNotify(id int) {
	collectSubsMu.Lock()
	defer collectSubsMu.Unlock()

	old := collectSubsPtr.Load()
	next := &collectSubscribers{
		entries: make([]collectEntry, 0, len(old.entries)),
	}
	for _, e := range old.entries {
		if e.id != id {
			next.entries = append(next.entries, e)
		}
	}
	collectSubsPtr.Store(next)
}

// RegisterCollectNotify sets a callback invoked after each collect().
//
// Deprecated: use SubscribeCollectNotify/UnsubscribeCollectNotify for
// multi-subscriber support.
func RegisterCollectNotify(fn CollectNotifyFunc) {
	collectSubsMu.Lock()
	prev := legacySubID
	legacySubID = 0
	collectSubsMu.Unlock()

	if prev != 0 {
		UnsubscribeCollectNotify(prev)
	}
	if fn != nil {
		id := SubscribeCollectNotify(fn)
		collectSubsMu.Lock()
		legacySubID = id
		collectSubsMu.Unlock()
	}
}

// rateTracker computes per-interface rates from kernel counter deltas.
//
// Goroutine confinement: prev and prevAt are accessed only by the ticker
// goroutine (via collect). The mutex protects rates for concurrent reads from
// snapshot/get.
type rateTracker struct {
	mu    sync.RWMutex
	rates map[string]InterfaceRate // guarded by mu

	prev   map[string]InterfaceStats // ticker goroutine only
	prevAt time.Time                 // ticker goroutine only
	stopCh chan struct{}
}

func newRateTracker() *rateTracker {
	return &rateTracker{
		prev:  make(map[string]InterfaceStats),
		rates: make(map[string]InterfaceRate),
	}
}

func (t *rateTracker) Start() {
	t.stopCh = make(chan struct{})
	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				t.collect()
			case <-t.stopCh:
				return
			}
		}
	}()
}

func (t *rateTracker) Stop() {
	if t.stopCh != nil {
		close(t.stopCh)
	}
}

func (t *rateTracker) collect() {
	// Before the listing, which fails when VPP does not answer it, and after.
	publishBackendTimeouts()
	defer publishBackendTimeouts()
	b := GetBackend()
	if b == nil {
		markListingUnreadable()
		return
	}

	// Before the listing, which can otherwise have the device of an older
	// configuration for a name.
	listings := startListings()
	ifs, err := b.ListInterfaces()
	if err != nil {
		markListingUnreadable()
		return
	}
	listedInterfaces.readInstanceTables(b)
	listedInterfaces.publish(listings, ifs)

	now := time.Now()
	elapsed := now.Sub(t.prevAt).Seconds()
	hasPrev := !t.prevAt.IsZero() && elapsed > 0

	current := make(map[string]InterfaceStats, len(ifs))
	newRates := make(map[string]InterfaceRate, len(ifs))

	for i := range ifs {
		info := &ifs[i]
		if info.Stats == nil {
			continue
		}
		stats := *info.Stats
		current[info.Name] = stats

		rate := InterfaceRate{
			Name:  info.Name,
			Stats: &stats,
		}

		if hasPrev {
			if prev, ok := t.prev[info.Name]; ok {
				rate.RxBps = rateDelta(info.Stats.RxBytes, prev.RxBytes, elapsed)
				rate.TxBps = rateDelta(info.Stats.TxBytes, prev.TxBytes, elapsed)
				rate.RxPps = rateDelta(info.Stats.RxPackets, prev.RxPackets, elapsed)
				rate.TxPps = rateDelta(info.Stats.TxPackets, prev.TxPackets, elapsed)
			}
		}

		newRates[info.Name] = rate
	}

	t.mu.Lock()
	t.prev = current
	t.prevAt = now
	t.rates = newRates
	t.mu.Unlock()

	if subs := collectSubsPtr.Load(); len(subs.entries) > 0 {
		for i := range subs.entries {
			subs.entries[i].fn(ifs)
		}
	}
}

func rateDelta(cur, prev uint64, elapsed float64) float64 {
	if cur < prev {
		return 0
	}
	return float64(cur-prev) / elapsed
}

func (t *rateTracker) snapshot() map[string]InterfaceRate {
	t.mu.RLock()
	defer t.mu.RUnlock()
	out := make(map[string]InterfaceRate, len(t.rates))
	for k, v := range t.rates {
		if v.Stats != nil {
			s := *v.Stats
			v.Stats = &s
		}
		out[k] = v
	}
	return out
}

func (t *rateTracker) get(name string) (InterfaceRate, bool) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	r, ok := t.rates[name]
	if ok && r.Stats != nil {
		s := *r.Stats
		r.Stats = &s
	}
	return r, ok
}
