// Design: docs/plugin-development/metrics.md -- role plugin operator signal
// RFC: standards/rfc/short/rfc9234.md
// Overview: role.go -- role plugin entry point
// Related: otc.go -- the ingress reject and egress suppression sites recorded here

package role

import (
	"cmp"
	"maps"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/core/metrics"
)

// Metric names follow docs/plugin-development/metrics.md
// (ze_{scope}_{subject}_{event}_total). The scope is "role", not "bgprole":
// the bgp prefix is redundant, matching the rpki/gr/watchdog precedent in that
// document's scope-to-prefix table.
const (
	metricRouteRejects      = "ze_role_route_rejects_total"
	metricRouteSuppressions = "ze_role_route_suppressions_total"
)

// dropReason identifies why the role plugin refused a route. It is a typed
// numeric enum rather than a string because it indexes the pre-resolved counter
// array on the forward path (ai/rules/go-standards.md); the string form
// exists only at the metric-label and log boundaries.
type dropReason uint8

const (
	// Ingress: the route is made ineligible (RFC 9234 Section 5 receive rules).
	dropLeak         dropReason = iota // OTC from a Customer/RS-Client, or from a Peer with a mismatched ASN
	dropMalformedOTC                   // OTC length != 4: treat-as-withdraw
	// Egress: the route is not advertised to this destination peer.
	dropOTCPresent // route carries OTC and the destination is a Provider/Peer/RS
	dropPrivateOTC // a Private Use OTC would leave a public AS toward another public AS
	dropSourceRole // Gao-Rexford: Provider/Peer/RS-learned route toward a Provider/Peer/RS
	dropExportSet  // operator export policy: destination role not in the export set
	// dropRoleUnrecorded: the export set excluded this destination, and this
	// destination's role was never recorded. Both halves matter. The suppression
	// is a policy decision either way -- Thomas ruled on 2026-08-03 that an
	// unrecorded role is covered by the operator's `unknown` token (otc.go's
	// export-set block) -- so this reason is a DIAGNOSIS, not a separate verdict.
	// It is counted apart from dropExportSet because the two call for opposite
	// operator actions: "your export set excludes this peer" points at the
	// config, "we never learned what this peer is" points at validate-open. They
	// used to share the export-set counter with the role label "unknown".
	dropRoleUnrecorded
	dropReasonCount // sentinel: array length, never a real reason
)

// Label values. Bounded and compile-time constant, so cardinality is flat: seven
// series per metric, never per-peer. Peer identity belongs in the log line, not
// in a label (the as112 metrics note gives the same reasoning for client IPs).
const (
	reasonLabelLeak           = "leak"
	reasonLabelMalformedOTC   = "malformed-otc"
	reasonLabelOTCPresent     = "otc-present"
	reasonLabelPrivateOTC     = "private-otc"
	reasonLabelSourceRole     = "source-role"
	reasonLabelExportSet      = "export-set"
	reasonLabelRoleUnrecorded = "role-unrecorded"
)

var dropReasonLabels = [dropReasonCount]string{
	dropLeak:           reasonLabelLeak,
	dropMalformedOTC:   reasonLabelMalformedOTC,
	dropOTCPresent:     reasonLabelOTCPresent,
	dropPrivateOTC:     reasonLabelPrivateOTC,
	dropSourceRole:     reasonLabelSourceRole,
	dropExportSet:      reasonLabelExportSet,
	dropRoleUnrecorded: reasonLabelRoleUnrecorded,
}

// dropIsIngress selects the owning metric and the logged direction. Ingress
// drops make a received route ineligible; egress drops withhold an
// advertisement.
var dropIsIngress = [dropReasonCount]bool{
	dropLeak:         true,
	dropMalformedOTC: true,
}

// roleMetrics holds the plugin's drop counters, pre-resolved per reason.
type roleMetrics struct {
	// drops[r] is the child counter for reason r, resolved once at build time.
	// CounterVec.With allocates a []string for its variadic on every call, so
	// resolving the label here keeps the forward path allocation-free
	// (ai/rules/performance.md). Pre-creating every child also makes
	// each series present at 0 from startup, so an alert on a rate does not
	// depend on the series having appeared.
	drops [dropReasonCount]metrics.Counter
}

var roleMetricsPtr atomic.Pointer[roleMetrics]

// buildMetrics registers the metric set against reg.
func buildMetrics(reg metrics.Registry) *roleMetrics {
	rejects := reg.CounterVec(metricRouteRejects,
		"Routes made ineligible on ingress by RFC 9234 role rules, by reason.",
		[]string{"reason"})
	suppressions := reg.CounterVec(metricRouteSuppressions,
		"Routes withheld from a peer by RFC 9234 role rules or role export policy, by reason.",
		[]string{"reason"})

	m := &roleMetrics{}
	for i := range int(dropReasonCount) {
		r := dropReason(i)
		vec := suppressions
		if dropIsIngress[r] {
			vec = rejects
		}
		m.drops[r] = vec.With(dropReasonLabels[r])
	}
	return m
}

// setMetricsRegistry publishes metrics backed by the host registry. Called via
// the plugin Registration's ConfigureMetrics before RunEngine.
func setMetricsRegistry(reg metrics.Registry) { roleMetricsPtr.Store(buildMetrics(reg)) }

// rmetrics returns the current metric set, lazily defaulting to a no-op
// registry. The filters are registered from init() and the reactor may call
// them whether or not ConfigureMetrics ever ran (telemetry disabled, or the
// plugin loaded without a registry), so recording must never depend on it.
func rmetrics() *roleMetrics {
	if m := roleMetricsPtr.Load(); m != nil {
		return m
	}
	roleMetricsPtr.CompareAndSwap(nil, buildMetrics(metrics.NopRegistry{}))
	return roleMetricsPtr.Load()
}

// dropWarned latches the one-per-reason WARN emitted by recordDrop.
var dropWarned [dropReasonCount]atomic.Bool

const (
	// dropWindow is the rolling window over which bgp-role reports dropped
	// routes in its runtime doctor check (AC-58).
	dropWindow = time.Hour
	// dropBucketCount is one 1-minute bucket for each minute of dropWindow, and
	// one more so that a minute still inside the window is never overwritten by
	// the current one.
	dropBucketCount = 61
	// dropCountBits is the width of the drop count in a bucket word. The rest of
	// the word holds the Unix second of the last drop.
	dropCountBits = 30
	dropCountMax  = 1<<dropCountBits - 1
	// dropBucketSealed marks a bucket of a window that left the table. No drop
	// packs to it: its second is five centuries away.
	dropBucketSealed = ^uint64(0)
	// maxDropTrackerKeys caps the number of distinct (peer, reason) entries
	// retained in the rolling drop tracker.
	maxDropTrackerKeys = 4096
)

// roleNow returns the current time; tests override it to drive the 1-hour
// rolling drop window deterministically.
var roleNow = time.Now

type dropKey struct {
	peer   netip.Addr
	reason dropReason
}

// roleDropWindow counts the drops of one (peer, reason) by minute. Each bucket
// packs the Unix second of its last drop above its count, so one
// compare-and-swap replaces an expired minute and counts the drop: a worker
// never sees the new minute with the old count.
type roleDropWindow struct {
	buckets [dropBucketCount]atomic.Uint64
}

// roleDropSample is one (peer, reason) drop total within the rolling 1-hour
// window, read by runtimeDoctorCheck.
type roleDropSample struct {
	peer   string
	reason string
	count  uint64
}

// dropTable is copy-on-write: a published map never changes. The forward path
// and the doctor check read it without a lock.
type dropTable map[dropKey]*roleDropWindow

var (
	// dropTrackerMu serializes the replacement of dropTracker, which happens
	// only when a (peer, reason) drops for the first time.
	dropTrackerMu sync.Mutex
	dropTracker   atomic.Pointer[dropTable]
	// dropTableFullMinute is the last minute that found every entry of a full
	// table live. New keys of that minute are refused without taking the lock,
	// so a flood of them cannot make each drop scan the table.
	dropTableFullMinute atomic.Int64
)

// loadDropTable returns the published table, nil before the first drop.
func loadDropTable() dropTable {
	if table := dropTracker.Load(); table != nil {
		return *table
	}
	return nil
}

// recordDropEvent adds one route drop to the 1-hour rolling window for
// (peer, reason). A key already in the table costs one map read and one
// compare-and-swap: no shared lock and no allocation. Safe for concurrent use.
func recordDropEvent(peer netip.Addr, r dropReason, now time.Time) {
	if r >= dropReasonCount {
		return
	}
	key := dropKey{peer: peer, reason: r}
	second := max(now.Unix(), 0)
	win, ok := loadDropTable()[key]
	if ok {
		if win.add(second) {
			return
		}
	} else if dropTableFullMinute.Load() == second/60 {
		return
	}
	insertDropWindow(key, second)
}

// insertDropWindow records the drop of a key the caller did not find, or whose
// window was evicted while the caller held it.
func insertDropWindow(key dropKey, second int64) {
	minute := second / 60
	dropTrackerMu.Lock()
	defer dropTrackerMu.Unlock()
	current := loadDropTable()
	if win, ok := current[key]; ok {
		// Another worker inserted it first. A window in the table is never
		// sealed while this lock is held, so the drop is counted.
		win.add(second)
		return
	}
	if dropTableFullMinute.Load() == minute {
		return
	}
	next := make(dropTable, len(current)+1)
	maps.Copy(next, current)
	if len(next) >= maxDropTrackerKeys {
		cutoff := second - int64(dropWindow/time.Second)
		maps.DeleteFunc(next, func(_ dropKey, win *roleDropWindow) bool { return win.seal(cutoff) })
	}
	if len(next) >= maxDropTrackerKeys {
		dropTableFullMinute.Store(minute)
		return
	}
	win := &roleDropWindow{}
	win.add(second)
	next[key] = win
	dropTracker.Store(&next)
}

// add counts one drop at second. It returns false when the window was evicted
// from the table, and the caller then records the drop in a new window.
func (w *roleDropWindow) add(second int64) bool {
	bucket := &w.buckets[second/60%dropBucketCount]
	for {
		old := bucket.Load()
		if old == dropBucketSealed {
			return false
		}
		last, count := unpackDropBucket(old)
		next := packDropBucket(second, 1)
		if last/60 == second/60 {
			next = packDropBucket(max(last, second), min(count+1, dropCountMax))
		}
		if last/60 > second/60 {
			// A later minute took this bucket, so this drop is over an hour old.
			return true
		}
		if bucket.CompareAndSwap(old, next) {
			return true
		}
	}
}

// countInWindow sums the buckets whose last drop is after cutoff. A bucket is
// counted whole, so the total can include drops up to a minute older.
func (w *roleDropWindow) countInWindow(cutoff int64) uint64 {
	var total uint64
	for i := range w.buckets {
		word := w.buckets[i].Load()
		if word == dropBucketSealed {
			continue
		}
		if last, count := unpackDropBucket(word); last > cutoff {
			total += count
		}
	}
	return total
}

// seal closes a window with no drop after cutoff, so that a worker still
// holding it records its next drop in the table instead. It returns false, and
// leaves the window open, when a drop after cutoff is in it or arrives while it
// is being closed. Caller MUST hold dropTrackerMu.
func (w *roleDropWindow) seal(cutoff int64) bool {
	for i := range w.buckets {
		word := w.buckets[i].Load()
		last, _ := unpackDropBucket(word)
		if last <= cutoff {
			if w.buckets[i].CompareAndSwap(word, dropBucketSealed) {
				continue
			}
		}
		// The buckets sealed so far had expired, so they reopen empty.
		for j := range i {
			w.buckets[j].Store(0)
		}
		return false
	}
	return true
}

func packDropBucket(second int64, count uint64) uint64 {
	return uint64(second)<<dropCountBits | count
}

func unpackDropBucket(word uint64) (int64, uint64) {
	return int64(word >> dropCountBits), word & dropCountMax
}

// recentDropsSnapshot returns all (peer, reason) pairs with at least one drop
// in the last hour before now, sorted by peer then reason. It takes no lock and
// never delays the forward path. Safe for concurrent use.
func recentDropsSnapshot(now time.Time) []roleDropSample {
	cutoff := now.Add(-dropWindow).Unix()

	var samples []roleDropSample
	for key, win := range loadDropTable() {
		count := win.countInWindow(cutoff)
		if count == 0 {
			continue
		}
		peerStr := roleUnknown
		if key.peer.IsValid() {
			peerStr = key.peer.String()
		}
		samples = append(samples, roleDropSample{
			peer:   peerStr,
			reason: dropReasonLabels[key.reason],
			count:  count,
		})
	}
	slices.SortFunc(samples, func(a, b roleDropSample) int {
		return cmp.Or(cmp.Compare(a.peer, b.peer), cmp.Compare(a.reason, b.reason))
	})
	return samples
}

// resetDropWarnedForTest re-arms the WARN latches and clears the rolling drop
// window so a test starts from a clean state. Test-only, mirroring the
// ResetForTest convention used by internal/core/redistevents and
// internal/component/config/redistribute.
func resetDropWarnedForTest() {
	for i := range dropWarned {
		dropWarned[i].Store(false)
	}
	dropTrackerMu.Lock()
	dropTracker.Store(nil)
	dropTableFullMinute.Store(0)
	dropTrackerMu.Unlock()
}

// recordDrop is the single observability seam for every route the role plugin
// refuses. It counts the drop, records it in the 1-hour rolling window for
// `ze doctor`, and the first time each reason occurs in this process it also
// emits one WARN naming the peer.
//
// Why both, and why the latch (ai/rules/evidence.md "or say
// something"): these paths previously logged at Debug and nothing else, so at
// the default log level a peer's advertisements could be withheld with no
// signal at all -- including because of a role typo that used to be inert. A
// counter answers "how many and why" but only for an operator already scraping
// and alerting; the first-occurrence WARN answers "did this start happening"
// from the log alone, with zero setup. Neither may cost a per-UPDATE log or
// allocation on the forward path (ai/rules/performance.md), so the counter
// is a pre-resolved Inc and the WARN is behind an atomic latch: at most one
// line per reason per process. In the steady state the window costs one map read
// and one compare-and-swap (recordDropEvent) and the latch one atomic load: no
// lock, no closure and no boxed arguments. Per-route detail stays at Debug.
func recordDrop(r dropReason, peer netip.Addr, peerRole string) {
	rmetrics().drops[r].Inc()
	recordDropEvent(peer, r, roleNow())

	// Load first so the steady state is a plain atomic read; CompareAndSwap runs
	// once per reason and settles the race between concurrent forward workers.
	if dropWarned[r].Load() || !dropWarned[r].CompareAndSwap(false, true) {
		return
	}

	direction := "egress"
	metric := metricRouteSuppressions
	if dropIsIngress[r] {
		direction = "ingress"
		metric = metricRouteRejects
	}
	logger().Warn("role dropped a route",
		"code", codeDoctorBGPRoleRoutesDropped,
		"reason", dropReasonLabels[r],
		"direction", direction,
		"peer", peer,
		"peer-role", peerRole,
		"metric", metric,
		"note", "first occurrence for this reason; further drops are counted only, per-route detail is at debug level")
}
