// Design: docs/research/vpp-deployment-reference.md -- VPP stats segment telemetry
// Overview: vpp.go -- VPP lifecycle manager (starts/stops telemetry poller)
// Related: config.go -- StatsSettings with poll interval and socket path

package vpp

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"go.fd.io/govpp/api"

	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/metrics"
)

const (
	metricLabelInterface = "interface"
	metricLabelNode      = "node"
	metricLabelGroup     = "group"
	metricLabelReason    = "reason"
	metricLabelPool      = "pool"
	metricLabelHeap      = "heap"
	metricLabelWorker    = "worker"

	memoryHeapMain        = "main"
	memoryHeapStatSegment = "stat-segment"

	errCounterPrefix = "/err/"
)

// metricsRegPtr stores the metrics registry, set via setVPPMetricsRegistry.
var metricsRegPtr atomic.Pointer[metrics.Registry]

// setVPPMetricsRegistry sets the package-level metrics registry for VPP telemetry.
// Called via ConfigureMetrics callback before RunEngine.
func setVPPMetricsRegistry(reg metrics.Registry) {
	if reg != nil {
		metricsRegPtr.Store(&reg)
	}
}

func getMetricsRegistry() metrics.Registry {
	p := metricsRegPtr.Load()
	if p == nil {
		return nil
	}
	return *p
}

// statsProvider abstracts VPP stats access for testing.
// In production, *core.StatsConnection satisfies this interface.
type statsProvider interface {
	GetInterfaceStats(*api.InterfaceStats) error
	GetNodeStats(*api.NodeStats) error
	GetSystemStats(*api.SystemStats) error
	GetErrorStats(*api.ErrorStats) error
	GetBufferStats(*api.BufferStats) error
	GetMemoryStats(*api.MemoryStats) error
}

// statsDisconnector is satisfied by *core.StatsConnection for cleanup.
type statsDisconnector interface {
	Disconnect()
}

// systemStatsSubjectReader is optionally implemented by runtimeStats so
// system/workers group reads share one statseg read while tracking independent
// report-bus subjects.
type systemStatsSubjectReader interface {
	getSystemStatsForSubject(subject string, out *api.SystemStats) error
	reportSubjectOutcome(subject string, err error)
	clearSubjectWarning(subject string)
}

// telemetryStatusSnapshot aliases VPPTelemetryStatus so statsPoller snapshots
// feed `show vpp` directly without an intermediate copy type.
type telemetryStatusSnapshot = VPPTelemetryStatus

// vppMetrics holds registered Prometheus metrics for VPP telemetry.
type vppMetrics struct {
	// Interface metrics (per-interface label).
	ifaceRxPackets metrics.CounterVec
	ifaceTxPackets metrics.CounterVec
	ifaceRxBytes   metrics.CounterVec
	ifaceTxBytes   metrics.CounterVec
	ifaceDrops     metrics.CounterVec
	ifaceRxErrors  metrics.CounterVec
	ifaceTxErrors  metrics.CounterVec

	// Node metrics (per-node label).
	nodeClocks  metrics.GaugeVec
	nodeVectors metrics.GaugeVec
	nodeCalls   metrics.GaugeVec

	// System metrics (no labels).
	sysVectorRate metrics.Gauge
	sysInputRate  metrics.Gauge

	// Connection and per-group health state.
	statsUp      metrics.Gauge
	statsGroupUp metrics.GaugeVec

	// Error counter metrics (raw cumulative VPP statseg counters, GaugeVec with _total).
	errorCountTotal metrics.GaugeVec

	// Buffer pool metrics (per-pool label).
	bufferPoolCached    metrics.GaugeVec
	bufferPoolUsed      metrics.GaugeVec
	bufferPoolAvailable metrics.GaugeVec

	// Memory heap metrics (per-heap label: "main", "stat-segment").
	memoryHeapTotal metrics.GaugeVec
	memoryHeapUsed  metrics.GaugeVec
	memoryHeapFree  metrics.GaugeVec

	// Opt-in per-worker vector rate (worker index "0", "1", ...).
	workerVectorRate metrics.GaugeVec
}

// statGroupDef describes one registered VPP stats-segment group.
type statGroupDef struct {
	name           string
	defaultEnabled bool
	poll           func(*statsPoller) (string, error)
	clear          func(*statsPoller)
}

// errorLabelKey identifies one (node, reason) series in ze_vpp_error_count_total.
type errorLabelKey struct {
	node   string
	reason string
}

// ifaceSnapshot stores the previous poll's counter values for an interface.
type ifaceSnapshot struct {
	rxPackets uint64
	txPackets uint64
	rxBytes   uint64
	txBytes   uint64
	drops     uint64
	rxErrors  uint64
	txErrors  uint64
}

// statsPoller periodically reads VPP stats and updates Prometheus metrics.
// UpdateSettings and Snapshot are safe for concurrent use while run executes.
type statsPoller struct {
	provider statsProvider
	metrics  *vppMetrics
	clock    clock.Clock

	cfgMu    sync.Mutex
	settings StatsSettings
	interval time.Duration
	reloadCh chan struct{}

	pollMu sync.Mutex

	snapMu   sync.RWMutex
	snapshot telemetryStatusSnapshot

	// Reusable stats structs to avoid allocation per poll.
	ifaceStats  api.InterfaceStats
	nodeStats   api.NodeStats
	sysStats    api.SystemStats
	errorStats  api.ErrorStats
	bufferStats api.BufferStats
	memoryStats api.MemoryStats

	// Per-cycle state shared across groups inside poll (guarded by pollMu).
	pollPerNodeCounters bool
	sysFetched          bool
	sysErr              error

	// Previous counter values and active label sets for delta computation and
	// stale-series eviction (guarded by pollMu).
	prevIface     map[string]ifaceSnapshot
	activeNodes   map[string]struct{}
	activeErrors  map[errorLabelKey]struct{}
	activePools   map[string]struct{}
	activeHeaps   map[string]struct{}
	activeWorkers map[string]struct{}
}

// statGroupRegistry defines every VPP stats-segment group in canonical
// allStatGroups order. Groups are polled independently so one failing group
// never starves the remaining enabled groups.
var statGroupRegistry = []statGroupDef{
	{
		name:           StatGroupInterfaces,
		defaultEnabled: true,
		poll:           (*statsPoller).pollInterfaces,
		clear:          (*statsPoller).clearInterfaceMetrics,
	},
	{
		name:           StatGroupNodes,
		defaultEnabled: true,
		poll:           (*statsPoller).pollNodes,
		clear:          (*statsPoller).clearNodeMetrics,
	},
	{
		name:           StatGroupSystem,
		defaultEnabled: true,
		poll:           (*statsPoller).pollSystem,
		clear:          (*statsPoller).clearSystemMetrics,
	},
	{
		name:           StatGroupErrors,
		defaultEnabled: true,
		poll:           (*statsPoller).pollErrors,
		clear:          (*statsPoller).clearErrorMetrics,
	},
	{
		name:           StatGroupBufferPools,
		defaultEnabled: true,
		poll:           (*statsPoller).pollBufferPools,
		clear:          (*statsPoller).clearBufferPoolMetrics,
	},
	{
		name:           StatGroupMemory,
		defaultEnabled: true,
		poll:           (*statsPoller).pollMemory,
		clear:          (*statsPoller).clearMemoryMetrics,
	},
	{
		name:           StatGroupWorkers,
		defaultEnabled: false,
		poll:           (*statsPoller).pollWorkers,
		clear:          (*statsPoller).clearWorkerMetrics,
	},
}

// newVPPMetrics registers all VPP telemetry metrics with the given registry.
func newVPPMetrics(reg metrics.Registry) *vppMetrics {
	return &vppMetrics{
		ifaceRxPackets: reg.CounterVec("ze_vpp_interface_rx_packets", "VPP interface received packets.", []string{metricLabelInterface}),
		ifaceTxPackets: reg.CounterVec("ze_vpp_interface_tx_packets", "VPP interface transmitted packets.", []string{metricLabelInterface}),
		ifaceRxBytes:   reg.CounterVec("ze_vpp_interface_rx_bytes", "VPP interface received bytes.", []string{metricLabelInterface}),
		ifaceTxBytes:   reg.CounterVec("ze_vpp_interface_tx_bytes", "VPP interface transmitted bytes.", []string{metricLabelInterface}),
		ifaceDrops:     reg.CounterVec("ze_vpp_interface_drops", "VPP interface dropped packets.", []string{metricLabelInterface}),
		ifaceRxErrors:  reg.CounterVec("ze_vpp_interface_rx_errors", "VPP interface receive errors.", []string{metricLabelInterface}),
		ifaceTxErrors:  reg.CounterVec("ze_vpp_interface_tx_errors", "VPP interface transmit errors.", []string{metricLabelInterface}),

		nodeClocks:  reg.GaugeVec("ze_vpp_node_clocks", "VPP graph node clock cycles.", []string{metricLabelNode}),
		nodeVectors: reg.GaugeVec("ze_vpp_node_vectors", "VPP graph node vectors processed.", []string{metricLabelNode}),
		nodeCalls:   reg.GaugeVec("ze_vpp_node_calls", "VPP graph node calls.", []string{metricLabelNode}),

		sysVectorRate: reg.Gauge("ze_vpp_system_vector_rate", "VPP system vector rate."),
		sysInputRate:  reg.Gauge("ze_vpp_system_input_rate", "VPP system input rate."),

		statsUp:      reg.Gauge("ze_vpp_stats_up", "VPP stats connection state (1=connected, 0=disconnected)."),
		statsGroupUp: reg.GaugeVec("ze_vpp_stats_group_up", "VPP stats group poll status (1=ok, 0=error).", []string{metricLabelGroup}),

		errorCountTotal: reg.GaugeVec("ze_vpp_error_count_total", "VPP dataplane error counters summed across worker threads.", []string{metricLabelNode, metricLabelReason}),

		bufferPoolCached:    reg.GaugeVec("ze_vpp_buffer_pool_cached", "VPP buffer pool cached buffers.", []string{metricLabelPool}),
		bufferPoolUsed:      reg.GaugeVec("ze_vpp_buffer_pool_used", "VPP buffer pool used buffers.", []string{metricLabelPool}),
		bufferPoolAvailable: reg.GaugeVec("ze_vpp_buffer_pool_available", "VPP buffer pool available buffers.", []string{metricLabelPool}),

		memoryHeapTotal: reg.GaugeVec("ze_vpp_memory_heap_total_bytes", "VPP memory heap total size in bytes.", []string{metricLabelHeap}),
		memoryHeapUsed:  reg.GaugeVec("ze_vpp_memory_heap_used_bytes", "VPP memory heap used size in bytes.", []string{metricLabelHeap}),
		memoryHeapFree:  reg.GaugeVec("ze_vpp_memory_heap_free_bytes", "VPP memory heap free size in bytes.", []string{metricLabelHeap}),

		workerVectorRate: reg.GaugeVec("ze_vpp_worker_vector_rate", "VPP per-worker vector rate.", []string{metricLabelWorker}),
	}
}

func cloneStatsSettings(settings StatsSettings) StatsSettings {
	copied := settings
	copied.Groups = slices.Clone(settings.Groups)
	return copied
}

func statsPollIntervalDuration(settings StatsSettings) time.Duration {
	if settings.PollInterval > 0 {
		return time.Duration(settings.PollInterval) * time.Second
	}
	return time.Duration(defaultVPPStatsPollInterval) * time.Second
}

// newStatsPoller creates a stats poller with the default stat groups and the
// given poll interval.
func newStatsPoller(provider statsProvider, m *vppMetrics, interval time.Duration) *statsPoller {
	return newStatsPollerWithSettings(provider, m, StatsSettings{
		SocketPath:   defaultVPPStatsSocket,
		PollInterval: defaultVPPStatsPollInterval,
	}, interval)
}

// newStatsPollerWithSettings creates a stats poller configured from settings.
// When interval > 0, it overrides the ticker duration derived from
// settings.PollInterval (used by unit tests that tick faster than 1s).
func newStatsPollerWithSettings(provider statsProvider, m *vppMetrics, settings StatsSettings, interval time.Duration) *statsPoller {
	copied := cloneStatsSettings(settings)
	if interval <= 0 {
		interval = statsPollIntervalDuration(copied)
	}
	initial := defaultTelemetryStatus(true, &VPPSettings{Enabled: true, Stats: copied}, true)
	return &statsPoller{
		provider:      provider,
		metrics:       m,
		clock:         clock.RealClock{},
		settings:      copied,
		interval:      interval,
		reloadCh:      make(chan struct{}, 1),
		snapshot:      initial,
		prevIface:     make(map[string]ifaceSnapshot),
		activeNodes:   make(map[string]struct{}),
		activeErrors:  make(map[errorLabelKey]struct{}),
		activePools:   make(map[string]struct{}),
		activeHeaps:   make(map[string]struct{}),
		activeWorkers: make(map[string]struct{}),
	}
}

// UpdateSettings hot-reloads the active stat groups, poll interval, and
// per-node-counters flag without closing or restarting the stats lease.
// Safe for concurrent use.
func (p *statsPoller) UpdateSettings(settings StatsSettings) {
	copied := cloneStatsSettings(settings)

	p.cfgMu.Lock()
	p.settings = copied
	if copied.PollInterval > 0 {
		p.interval = time.Duration(copied.PollInterval) * time.Second
	}
	p.cfgMu.Unlock()

	select {
	case p.reloadCh <- struct{}{}:
	default:
	}
}

// Snapshot returns an immutable copy of the poller's latest telemetry status
// for `show vpp`. Safe for concurrent use.
func (p *statsPoller) Snapshot() telemetryStatusSnapshot {
	p.snapMu.RLock()
	snap := p.snapshot
	snap.Groups = slices.Clone(p.snapshot.Groups)
	p.snapMu.RUnlock()
	if snap.Groups == nil {
		snap.Groups = []VPPStatGroupStatus{}
	}
	return snap
}

func (p *statsPoller) currentConfig() (StatsSettings, time.Duration) {
	p.cfgMu.Lock()
	settings := cloneStatsSettings(p.settings)
	interval := p.interval
	p.cfgMu.Unlock()
	return settings, interval
}

func (p *statsPoller) now() time.Time {
	if p.clock != nil {
		return p.clock.Now()
	}
	return time.Now()
}

// run polls VPP stats at the configured interval until ctx is canceled.
// Hot-reload notifications reset the ticker when the interval changes and
// trigger an immediate poll so disabled groups clear without delay.
// Long-lived goroutine, not per-event.
func (p *statsPoller) run(ctx context.Context) {
	_, currentInterval := p.currentConfig()
	ticker := time.NewTicker(currentInterval)
	defer ticker.Stop()

	for {
		if ctx.Err() != nil {
			return
		}
		p.poll()

		select {
		case <-ctx.Done():
			return
		case <-p.reloadCh:
			_, nextInterval := p.currentConfig()
			if nextInterval > 0 {
				if nextInterval != currentInterval {
					ticker.Reset(nextInterval)
					currentInterval = nextInterval
				}
			}
		case <-ticker.C:
		}
	}
}

// poll reads every enabled stat group independently, isolates per-group
// failures, evicts stale or disabled series, and publishes a fresh status
// snapshot.
func (p *statsPoller) poll() {
	p.pollMu.Lock()
	defer p.pollMu.Unlock()

	lg := logger()
	settings, _ := p.currentConfig()
	p.pollPerNodeCounters = settings.PerNodeCounters
	p.sysFetched = false
	p.sysErr = nil

	groupStatuses := make([]VPPStatGroupStatus, 0, len(statGroupRegistry))
	enabledCount := 0
	successCount := 0

	for i := range statGroupRegistry {
		def := &statGroupRegistry[i]
		enabled := settings.HasGroup(def.name)
		if !enabled {
			def.clear(p)
			p.metrics.statsGroupUp.Delete(def.name)
			if sr, ok := p.provider.(systemStatsSubjectReader); ok {
				sr.clearSubjectWarning(def.name)
			}
			groupStatuses = append(groupStatuses, VPPStatGroupStatus{
				Name:    def.name,
				Enabled: enabled,
				State:   statGroupStateDisabled,
			})
			continue
		}

		enabledCount++
		pollTime := p.now().UTC().Format(time.RFC3339)
		state, err := def.poll(p)
		if err != nil {
			p.metrics.statsGroupUp.With(def.name).Set(0)
			def.clear(p)
			lg.Warn("vpp: stats poll group failed",
				"code", codeDoctorVPPStats, "group", def.name, "error", err)
			groupStatuses = append(groupStatuses, VPPStatGroupStatus{
				Name:      def.name,
				Enabled:   enabled,
				State:     statGroupStateError,
				LastPoll:  pollTime,
				LastError: err.Error(),
			})
			continue
		}

		successCount++
		p.metrics.statsGroupUp.With(def.name).Set(1)
		groupStatuses = append(groupStatuses, VPPStatGroupStatus{
			Name:     def.name,
			Enabled:  enabled,
			State:    state,
			LastPoll: pollTime,
		})
	}

	connected := enabledCount == 0 || successCount > 0
	if connected {
		p.metrics.statsUp.Set(1)
	} else {
		p.metrics.statsUp.Set(0)
	}

	socketPath := settings.SocketPath
	if socketPath == "" {
		socketPath = defaultVPPStatsSocket
	}
	pollInterval := settings.PollInterval
	if pollInterval == 0 {
		pollInterval = defaultVPPStatsPollInterval
	}

	p.snapMu.Lock()
	p.snapshot = telemetryStatusSnapshot{
		Connected:       connected,
		SocketPath:      socketPath,
		PollInterval:    pollInterval,
		PerNodeCounters: settings.PerNodeCounters,
		Groups:          groupStatuses,
	}
	p.snapMu.Unlock()
}

// clearAll deletes every labeled metric series owned by this poller and sets
// ze_vpp_stats_up to 0. Called by runtimeStats.Close when retiring the active
// stats lease so a restarted VPP generation with fewer enabled groups never
// inherits orphaned series on the shared metrics.Registry.
func (p *statsPoller) clearAll() {
	p.pollMu.Lock()
	defer p.pollMu.Unlock()

	for i := range statGroupRegistry {
		def := &statGroupRegistry[i]
		def.clear(p)
		p.metrics.statsGroupUp.Delete(def.name)
	}
	p.metrics.statsUp.Set(0)
}

func (p *statsPoller) pollInterfaces() (string, error) {
	if err := p.provider.GetInterfaceStats(&p.ifaceStats); err != nil {
		return "", err
	}
	p.updateInterfaceMetrics()
	return statGroupStateOK, nil
}

func (p *statsPoller) pollNodes() (string, error) {
	if err := p.provider.GetNodeStats(&p.nodeStats); err != nil {
		return "", err
	}
	count := p.updateNodeMetrics()
	if !p.pollPerNodeCounters {
		if count == 0 {
			return statGroupStateEmpty, nil
		}
	}
	return statGroupStateOK, nil
}

func (p *statsPoller) pollSystem() (string, error) {
	if err := p.fetchSystemStats(StatGroupSystem); err != nil {
		return "", err
	}
	p.updateSystemMetrics()
	return statGroupStateOK, nil
}

func (p *statsPoller) pollErrors() (string, error) {
	if err := p.provider.GetErrorStats(&p.errorStats); err != nil {
		return "", err
	}
	p.updateErrorMetrics()
	return statGroupStateOK, nil
}

func (p *statsPoller) pollBufferPools() (string, error) {
	clear(p.bufferStats.Buffer)
	if err := p.provider.GetBufferStats(&p.bufferStats); err != nil {
		return "", err
	}
	p.updateBufferPoolMetrics()
	return statGroupStateOK, nil
}

func (p *statsPoller) pollMemory() (string, error) {
	clear(p.memoryStats.Main)
	clear(p.memoryStats.Stat)
	if err := p.provider.GetMemoryStats(&p.memoryStats); err != nil {
		return "", err
	}
	p.updateMemoryMetrics()
	return statGroupStateOK, nil
}

func (p *statsPoller) pollWorkers() (string, error) {
	if err := p.fetchSystemStats(StatGroupWorkers); err != nil {
		return "", err
	}
	p.updateWorkerMetrics()
	return statGroupStateOK, nil
}

// fetchSystemStats shares one GetSystemStats call per poll cycle between the
// system and workers groups while keeping each group's report-bus subject
// independent.
func (p *statsPoller) fetchSystemStats(subject string) error {
	if p.sysFetched {
		if sr, ok := p.provider.(systemStatsSubjectReader); ok {
			sr.reportSubjectOutcome(subject, p.sysErr)
		}
		return p.sysErr
	}
	p.sysStats = api.SystemStats{}
	if subject == StatGroupWorkers {
		if sr, ok := p.provider.(systemStatsSubjectReader); ok {
			p.sysErr = sr.getSystemStatsForSubject(StatGroupWorkers, &p.sysStats)
			p.sysFetched = true
			return p.sysErr
		}
	}
	p.sysErr = p.provider.GetSystemStats(&p.sysStats)
	p.sysFetched = true
	return p.sysErr
}

// updateInterfaceMetrics converts VPP interface counters to Prometheus counter deltas.
func (p *statsPoller) updateInterfaceMetrics() {
	seen := make(map[string]struct{}, len(p.ifaceStats.Interfaces))

	for i := range p.ifaceStats.Interfaces {
		iface := &p.ifaceStats.Interfaces[i]
		name := iface.InterfaceName
		if name == "" {
			continue
		}
		seen[name] = struct{}{}

		prev := p.prevIface[name]

		// Add delta to counters. On first poll or counter reset, add current value.
		p.addCounterDelta(p.metrics.ifaceRxPackets, name, prev.rxPackets, iface.Rx.Packets)
		p.addCounterDelta(p.metrics.ifaceTxPackets, name, prev.txPackets, iface.Tx.Packets)
		p.addCounterDelta(p.metrics.ifaceRxBytes, name, prev.rxBytes, iface.Rx.Bytes)
		p.addCounterDelta(p.metrics.ifaceTxBytes, name, prev.txBytes, iface.Tx.Bytes)
		p.addCounterDelta(p.metrics.ifaceDrops, name, prev.drops, iface.Drops)
		p.addCounterDelta(p.metrics.ifaceRxErrors, name, prev.rxErrors, iface.RxErrors)
		p.addCounterDelta(p.metrics.ifaceTxErrors, name, prev.txErrors, iface.TxErrors)

		p.prevIface[name] = ifaceSnapshot{
			rxPackets: iface.Rx.Packets,
			txPackets: iface.Tx.Packets,
			rxBytes:   iface.Rx.Bytes,
			txBytes:   iface.Tx.Bytes,
			drops:     iface.Drops,
			rxErrors:  iface.RxErrors,
			txErrors:  iface.TxErrors,
		}
	}

	// Remove stale entries and metric series for interfaces that no longer exist.
	for name := range p.prevIface {
		if _, ok := seen[name]; !ok {
			p.deleteInterfaceSeries(name)
			delete(p.prevIface, name)
		}
	}
}

func (p *statsPoller) deleteInterfaceSeries(name string) {
	p.metrics.ifaceRxPackets.Delete(name)
	p.metrics.ifaceTxPackets.Delete(name)
	p.metrics.ifaceRxBytes.Delete(name)
	p.metrics.ifaceTxBytes.Delete(name)
	p.metrics.ifaceDrops.Delete(name)
	p.metrics.ifaceRxErrors.Delete(name)
	p.metrics.ifaceTxErrors.Delete(name)
}

func (p *statsPoller) clearInterfaceMetrics() {
	for name := range p.prevIface {
		p.deleteInterfaceSeries(name)
	}
	clear(p.prevIface)
	p.ifaceStats.Interfaces = p.ifaceStats.Interfaces[:0]
}

// addCounterDelta adds the positive delta between prev and curr to the counter.
// If curr < prev (VPP restart / counter reset), adds curr as the full value.
func (p *statsPoller) addCounterDelta(cv metrics.CounterVec, label string, prev, curr uint64) {
	var delta uint64
	if curr >= prev {
		delta = curr - prev
	} else {
		// Counter reset (VPP restart). Add the current value.
		delta = curr
	}
	if delta > 0 {
		cv.With(label).Add(float64(delta))
	}
}

// updateNodeMetrics sets per-node gauge values from VPP node stats and evicts
// vanished nodes. Returns the number of named nodes reported in this poll.
func (p *statsPoller) updateNodeMetrics() int {
	seen := make(map[string]struct{}, len(p.nodeStats.Nodes))

	for i := range p.nodeStats.Nodes {
		node := &p.nodeStats.Nodes[i]
		name := node.NodeName
		if name == "" {
			continue
		}
		seen[name] = struct{}{}
		p.metrics.nodeClocks.With(name).Set(float64(node.Clocks))
		p.metrics.nodeVectors.With(name).Set(float64(node.Vectors))
		p.metrics.nodeCalls.With(name).Set(float64(node.Calls))
	}

	for name := range p.activeNodes {
		if _, ok := seen[name]; !ok {
			p.deleteNodeSeries(name)
			delete(p.activeNodes, name)
		}
	}
	for name := range seen {
		p.activeNodes[name] = struct{}{}
	}
	return len(seen)
}

func (p *statsPoller) deleteNodeSeries(name string) {
	p.metrics.nodeClocks.Delete(name)
	p.metrics.nodeVectors.Delete(name)
	p.metrics.nodeCalls.Delete(name)
}

func (p *statsPoller) clearNodeMetrics() {
	for name := range p.activeNodes {
		p.deleteNodeSeries(name)
	}
	clear(p.activeNodes)
	p.nodeStats.Nodes = p.nodeStats.Nodes[:0]
}

// updateSystemMetrics sets system-wide gauge values from VPP system stats.
func (p *statsPoller) updateSystemMetrics() {
	p.metrics.sysVectorRate.Set(float64(p.sysStats.VectorRate))
	p.metrics.sysInputRate.Set(float64(p.sysStats.InputRate))
}

// clearSystemMetrics is a no-op because scalar Gauge metrics registered on the
// shared Prometheus registry cannot be unregistered individually; they simply
// stop updating while ze_vpp_stats_group_up{group="system"} is cleared or 0.
func (*statsPoller) clearSystemMetrics() {}

// parseVPPErrorCounterName parses a VPP statseg error counter name of the form
// "/err/<node>/<reason>" into non-empty node and reason labels.
func parseVPPErrorCounterName(counterName string) (node, reason string, ok bool) {
	rest, hadPrefix := strings.CutPrefix(counterName, errCounterPrefix)
	if !hadPrefix {
		return "", "", false
	}
	node, reason, found := strings.Cut(rest, "/")
	if !found {
		return "", "", false
	}
	if node == "" {
		return "", "", false
	}
	if reason == "" {
		return "", "", false
	}
	return node, reason, true
}

// updateErrorMetrics sums VPP error counters across worker threads into
// ze_vpp_error_count_total{node,reason} using GaugeVec.Set so resets never
// panic and exported values always equal the statseg value.
func (p *statsPoller) updateErrorMetrics() {
	totals := make(map[errorLabelKey]uint64, len(p.errorStats.Errors))

	for i := range p.errorStats.Errors {
		entry := &p.errorStats.Errors[i]
		node, reason, ok := parseVPPErrorCounterName(entry.CounterName)
		if !ok {
			continue
		}
		var sum uint64
		for _, v := range entry.Values {
			sum += v
		}
		key := errorLabelKey{node: node, reason: reason}
		totals[key] += sum
	}

	for key, total := range totals {
		p.metrics.errorCountTotal.With(key.node, key.reason).Set(float64(total))
	}

	for key := range p.activeErrors {
		if _, ok := totals[key]; !ok {
			p.metrics.errorCountTotal.Delete(key.node, key.reason)
			delete(p.activeErrors, key)
		}
	}
	for key := range totals {
		p.activeErrors[key] = struct{}{}
	}
}

func (p *statsPoller) clearErrorMetrics() {
	for key := range p.activeErrors {
		p.metrics.errorCountTotal.Delete(key.node, key.reason)
	}
	clear(p.activeErrors)
	p.errorStats.Errors = p.errorStats.Errors[:0]
}

// updateBufferPoolMetrics sets per-pool cached, used, and available buffer
// gauges and evicts pools that vanished since the previous poll.
func (p *statsPoller) updateBufferPoolMetrics() {
	seen := make(map[string]struct{}, len(p.bufferStats.Buffer))

	for mapKey, pool := range p.bufferStats.Buffer {
		name := pool.PoolName
		if name == "" {
			name = mapKey
		}
		if name == "" {
			continue
		}
		seen[name] = struct{}{}
		p.metrics.bufferPoolCached.With(name).Set(pool.Cached)
		p.metrics.bufferPoolUsed.With(name).Set(pool.Used)
		p.metrics.bufferPoolAvailable.With(name).Set(pool.Available)
	}

	for name := range p.activePools {
		if _, ok := seen[name]; !ok {
			p.deleteBufferPoolSeries(name)
			delete(p.activePools, name)
		}
	}
	for name := range seen {
		p.activePools[name] = struct{}{}
	}
}

func (p *statsPoller) deleteBufferPoolSeries(name string) {
	p.metrics.bufferPoolCached.Delete(name)
	p.metrics.bufferPoolUsed.Delete(name)
	p.metrics.bufferPoolAvailable.Delete(name)
}

func (p *statsPoller) clearBufferPoolMetrics() {
	for name := range p.activePools {
		p.deleteBufferPoolSeries(name)
	}
	clear(p.activePools)
	clear(p.bufferStats.Buffer)
}

// updateMemoryMetrics aggregates VPP main and stat-segment heap totals into
// ze_vpp_memory_heap_{total,used,free}_bytes{heap}.
func (p *statsPoller) updateMemoryMetrics() {
	seen := make(map[string]struct{}, 2)

	if len(p.memoryStats.Main) > 0 {
		var total, used, free uint64
		for _, heap := range p.memoryStats.Main {
			total += heap.Total
			used += heap.Used
			free += heap.Free
		}
		p.setMemoryHeap(memoryHeapMain, float64(total), float64(used), float64(free))
		seen[memoryHeapMain] = struct{}{}
	}

	if len(p.memoryStats.Stat) > 0 {
		var total, used, free uint64
		for _, heap := range p.memoryStats.Stat {
			total += heap.Total
			used += heap.Used
			free += heap.Free
		}
		p.setMemoryHeap(memoryHeapStatSegment, float64(total), float64(used), float64(free))
		seen[memoryHeapStatSegment] = struct{}{}
	}

	for heap := range p.activeHeaps {
		if _, ok := seen[heap]; !ok {
			p.deleteMemoryHeap(heap)
			delete(p.activeHeaps, heap)
		}
	}
	for heap := range seen {
		p.activeHeaps[heap] = struct{}{}
	}
}

func (p *statsPoller) setMemoryHeap(heap string, total, used, free float64) {
	p.metrics.memoryHeapTotal.With(heap).Set(total)
	p.metrics.memoryHeapUsed.With(heap).Set(used)
	p.metrics.memoryHeapFree.With(heap).Set(free)
}

func (p *statsPoller) deleteMemoryHeap(heap string) {
	p.metrics.memoryHeapTotal.Delete(heap)
	p.metrics.memoryHeapUsed.Delete(heap)
	p.metrics.memoryHeapFree.Delete(heap)
}

func (p *statsPoller) clearMemoryMetrics() {
	for heap := range p.activeHeaps {
		p.deleteMemoryHeap(heap)
	}
	clear(p.activeHeaps)
	clear(p.memoryStats.Main)
	clear(p.memoryStats.Stat)
}

// updateWorkerMetrics exports opt-in per-worker vector rates labeled by worker
// thread index ("0" for main thread, "1".. for workers).
func (p *statsPoller) updateWorkerMetrics() {
	seen := make(map[string]struct{}, len(p.sysStats.VectorRatePerWorker))

	for i, rate := range p.sysStats.VectorRatePerWorker {
		label := strconv.Itoa(i)
		seen[label] = struct{}{}
		p.metrics.workerVectorRate.With(label).Set(float64(rate))
	}

	for label := range p.activeWorkers {
		if _, ok := seen[label]; !ok {
			p.metrics.workerVectorRate.Delete(label)
			delete(p.activeWorkers, label)
		}
	}
	for label := range seen {
		p.activeWorkers[label] = struct{}{}
	}
}

func (p *statsPoller) clearWorkerMetrics() {
	for label := range p.activeWorkers {
		p.metrics.workerVectorRate.Delete(label)
	}
	clear(p.activeWorkers)
}
