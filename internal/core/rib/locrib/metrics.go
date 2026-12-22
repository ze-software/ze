// Design: docs/architecture/rib/unified-locrib.md -- per-shard Loc-RIB metrics
// Related: manager.go -- counters incremented from RIB.insert / RIB.Remove

package locrib

import (
	"strconv"
	"sync/atomic"

	"github.com/ze-software/ze/internal/core/metrics"
)

// locribMetrics groups the per-shard counters and gauges. One instance per
// process, set via SetMetricsRegistry. Atomic pointer load on the hot path
// so the no-metrics case is one branch.
type locribMetrics struct {
	inserts metrics.CounterVec // labels: table, family, shard
	removes metrics.CounterVec // labels: table, family, shard
	lookups metrics.CounterVec // labels: table, family, shard
	depth   metrics.GaugeVec   // labels: table, family, shard
}

var locribMetricsPtr atomic.Pointer[locribMetrics]

// shardLabels are the three labels every Loc-RIB shard metric carries: the
// number of the route table whose store the shard belongs to, the address
// family the shard holds and the shard's own index. A new slice is returned on
// each call because the registry keeps the slice it is given.
func shardLabels() []string {
	return []string{"table", "family", "shard"}
}

// SetMetricsRegistry wires Prometheus (or any metrics.Registry) into the
// locrib package. Calling with nil unregisters; idempotent. Safe to call
// from any goroutine.
func SetMetricsRegistry(reg metrics.Registry) {
	if reg == nil {
		locribMetricsPtr.Store(nil)
		return
	}
	m := &locribMetrics{
		inserts: reg.CounterVec(
			"ze_locrib_shard_inserts_total",
			"Inserts handled by each Loc-RIB shard, partitioned by route table and family.",
			shardLabels(),
		),
		removes: reg.CounterVec(
			"ze_locrib_shard_removes_total",
			"Removes handled by each Loc-RIB shard, partitioned by route table and family.",
			shardLabels(),
		),
		lookups: reg.CounterVec(
			"ze_locrib_shard_lookups_total",
			"Lookups served by each Loc-RIB shard, partitioned by route table and family.",
			shardLabels(),
		),
		depth: reg.GaugeVec(
			"ze_locrib_shard_depth",
			"Number of prefixes currently held by each Loc-RIB shard.",
			shardLabels(),
		),
	}
	locribMetricsPtr.Store(m)
}

// shardIndexLabels caches decimal string labels for valid shard indices
// [0, maxShards) so metric updates never call strconv.Itoa on the hot path.
var shardIndexLabels = makeShardIndexLabels()

func makeShardIndexLabels() [maxShards]string {
	var labels [maxShards]string
	for i := range labels {
		labels[i] = strconv.Itoa(i)
	}
	return labels
}

// metricsEnabled reports whether a metrics registry is currently wired into
// locrib. Callers use it to skip family-label formatting when metrics are off.
func metricsEnabled() bool {
	return locribMetricsPtr.Load() != nil
}

// shardLabel formats the shard index as a metric label value, reading the
// precomputed table for every in-range shard index.
func shardLabel(idx int) string {
	if idx >= 0 && idx < len(shardIndexLabels) {
		return shardIndexLabels[idx]
	}
	return strconv.Itoa(idx)
}

func (r *RIB) recordInsert(family string, shardIdx int) {
	if m := locribMetricsPtr.Load(); m != nil {
		m.inserts.With(r.tableLabel, family, shardLabel(shardIdx)).Inc()
	}
}

func (r *RIB) recordRemove(family string, shardIdx int) {
	if m := locribMetricsPtr.Load(); m != nil {
		m.removes.With(r.tableLabel, family, shardLabel(shardIdx)).Inc()
	}
}

// recordRemoveBatch records a chunk of removals on one shard with a single
// counter Add and, when at least one prefix became empty, one depth Set.
func (r *RIB) recordRemoveBatch(family string, shardIdx, removed, depth int, depthChanged bool) {
	m := locribMetricsPtr.Load()
	if m == nil {
		return
	}
	shardLbl := shardLabel(shardIdx)
	if removed > 0 {
		m.removes.With(r.tableLabel, family, shardLbl).Add(float64(removed))
	}
	if depthChanged {
		m.depth.With(r.tableLabel, family, shardLbl).Set(float64(depth))
	}
}

func (r *RIB) recordLookup(family string, shardIdx int) {
	if m := locribMetricsPtr.Load(); m != nil {
		m.lookups.With(r.tableLabel, family, shardLabel(shardIdx)).Inc()
	}
}

func (r *RIB) updateDepth(family string, shardIdx, depth int) {
	if m := locribMetricsPtr.Load(); m != nil {
		m.depth.With(r.tableLabel, family, shardLabel(shardIdx)).Set(float64(depth))
	}
}
