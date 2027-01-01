// Design: docs/architecture/core-design.md -- FIB kernel plugin
// Detail: backend.go -- OS backend abstraction, showInstalled
// Detail: backend_linux.go -- Linux kernel backend
// Detail: backend_other.go -- noop backend for non-Linux
// Detail: monitor.go -- external route change handling
// Detail: monitor_linux.go -- Linux netlink route monitor
// Detail: monitor_other.go -- noop monitor for non-Linux
// Detail: pending_retry.go -- bounded backoff retry for pending FIB installs
// Detail: route_recovery.go -- link-up and periodic kernel route recovery
// Detail: routekey.go -- the table and prefix that name one owned route
// Related: ../../../component/sysrib/stalesweep/schedule.go -- when the stale routes of each network instance are swept
//
// fib-kernel subscribes to (sysrib, best-change) on the EventBus and
// programs OS routes via netlink (Linux) or route socket (Darwin). Uses a
// producer-specific rtm_protocol ID to identify fib-kernel routes.
// Monitors external route changes, restores deleted Ze routes and reports
// conflicts without overwriting a foreign kernel protocol.
package fibkernel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/core/bgp/routeaction"

	sysctlevents "github.com/ze-software/ze/internal/component/sysctl/events"
	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/component/sysrib/stalesweep"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/diagnostic"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/internal/core/metrics"
	mplsfibevents "github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/replay"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/routewatch"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/ze"
)

// fibMetrics holds Prometheus metrics for the fib-kernel plugin.
type fibMetrics struct {
	routesInstalled     metrics.Gauge      // current installed route count
	routeInstalls       metrics.Counter    // routes successfully added
	routeUpdates        metrics.Counter    // routes successfully replaced
	routeRemovals       metrics.Counter    // routes successfully withdrawn
	errors              metrics.CounterVec // backend operation failures (labels: operation)
	mplsRoutesInstalled metrics.Gauge      // current MPLS labeled route count
	mplsInstalls        metrics.Counter    // MPLS routes successfully programmed
}

// labelOperation is the metric label naming the backend operation that failed,
// and the key* constants are the diagnostic detail keys a report carries. The
// label and keyOperation hold the same text and belong to two surfaces:
// renaming one must not rename the other.
const (
	labelOperation = "operation"
	keyOperation   = "operation"
	keyPrefix      = "prefix"
	keyTableID     = "table-id"
	keyBucket      = "bucket"
	keyFailed      = "failed"
	keyError       = "error"
	keyFirstError  = "first-error"
	keyListError   = "list-error"
	opAdd          = "add"
	opReplace      = "replace"
)

// fibMetricsPtr stores fib-kernel metrics, set by SetMetricsRegistry.
var fibMetricsPtr atomic.Pointer[fibMetrics]

// SetMetricsRegistry creates fib-kernel metrics from the given registry.
// Called via ConfigureMetrics callback before RunEngine.
func SetMetricsRegistry(reg metrics.Registry) {
	m := &fibMetrics{
		routesInstalled:     reg.Gauge("ze_fibkernel_routes_installed", "Current number of ze-installed kernel routes."),
		routeInstalls:       reg.Counter("ze_fibkernel_route_installs_total", "Routes successfully added to kernel."),
		routeUpdates:        reg.Counter("ze_fibkernel_route_updates_total", "Routes successfully replaced in kernel."),
		routeRemovals:       reg.Counter("ze_fibkernel_route_removals_total", "Routes successfully removed from kernel."),
		errors:              reg.CounterVec("ze_fibkernel_errors_total", "Backend operation failures.", []string{labelOperation}),
		mplsRoutesInstalled: reg.Gauge("ze_fibkernel_mpls_routes_installed", "Current number of MPLS labeled routes installed."),
		mplsInstalls:        reg.Counter("ze_fibkernel_mpls_installs_total", "MPLS routes successfully programmed."),
	}
	fibMetricsPtr.Store(m)
}

// loggerPtr is the package-level logger, disabled by default.
var loggerPtr atomic.Pointer[slog.Logger]

func init() {
	d := slogutil.DiscardLogger()
	loggerPtr.Store(d)
}

func logger() *slog.Logger { return loggerPtr.Load() }

func setLogger(l *slog.Logger) {
	if l != nil {
		loggerPtr.Store(l)
	}
}

// eventBusPtr stores the EventBus instance.
var eventBusPtr atomic.Pointer[ze.EventBus]

func setEventBus(eb ze.EventBus) {
	if eb != nil {
		eventBusPtr.Store(&eb)
	}
}

func getEventBus() ze.EventBus {
	p := eventBusPtr.Load()
	if p == nil {
		return nil
	}
	return *p
}

// emitForwardingDefaults publishes forwarding sysctl defaults on the EventBus.
// The sysctl plugin receives these and writes them to the kernel unless
// the user has overridden them via config.
func emitForwardingDefaults() {
	eb := getEventBus()
	if eb == nil {
		logger().Warn("fib-kernel: no event bus, cannot emit forwarding defaults")
		return
	}
	type sysctlDefault struct {
		Key    string `json:"key"`
		Value  string `json:"value"`
		Source string `json:"source"`
	}
	for _, key := range []string{
		"net.ipv4.conf.all.forwarding",
		"net.ipv6.conf.all.forwarding",
	} {
		payload, _ := json.Marshal(sysctlDefault{Key: key, Value: "1", Source: pluginName})
		if _, err := eb.Emit(sysctlevents.Namespace, sysctlevents.EventDefault, string(payload)); err != nil {
			logger().Warn("fib-kernel: emit sysctl default failed", "key", key, "err", err)
		}
	}
	logger().Info("fib-kernel: emitted forwarding defaults via sysctl")
}

// routeBackend abstracts OS-specific route programming.
type routeBackend interface {
	// addRoute installs a route in the OS routing table.
	addRoute(prefix, nextHop string) error
	// delRoute removes a route from the OS routing table and reports whether
	// the OS actually removed a route (false, nil when already absent).
	delRoute(prefix string) (bool, error)
	// replaceRoute atomically replaces a route.
	replaceRoute(prefix, nextHop string) error
	// listZeRoutes returns all routes installed by fib-kernel.
	listZeRoutes() ([]installedRoute, error)
	// close releases backend resources.
	close() error
}

// installedRoute represents a route installed in the OS kernel. table is the
// routing table as the kernel lists it: 254 (mainTableID) for the main table,
// any other ID as itself. nextHops holds the live
// next-hop count of this listed entry (0 defaults to 1 for synthetic mocks),
// and degraded reports whether the kernel marked any next hop RTNH_F_DEAD.
// nextHop is the gateway of a route with one path. paths is where a route with
// labels or with several paths sends its packets (routepaths.go), empty for a
// plain route. It is text because this type is compared and used as a map key.
type installedRoute struct {
	prefix   string
	nextHop  string
	paths    string
	table    uint32
	metric   uint32
	nextHops int
	degraded bool
}

// incomingBatch aliases the (system-rib, best-change) payload type.
// sysrib publishes these; fib-kernel consumes them to program the kernel FIB.
type incomingBatch = sysribevents.BestChangeBatch

// incomingChange aliases a single entry in an incoming batch.
type incomingChange = sysribevents.BestChangeEntry

const reportSourceFIB = "fib"
const reportCodeFIBSyncFailure = "fib-sync-failure"
const reportCodeFIBOrphan = "fib-orphan"
const reportCodeFIBProgrammingLag = "fib-programming-lag"
const exampleShowErrors = "ze show errors"
const exampleShowWarnings = "ze show warnings | limit source fib"

// fibSyncFailureDiagnosticCode describes reportCodeFIBSyncFailure for
// `ze show diagnostic`. The event-code registration in register.go requires it
// to be registered first.
var fibSyncFailureDiagnosticCode = diagnostic.CodeMeta{
	Code:  reportCodeFIBSyncFailure,
	Title: "Kernel FIB failed to program or remove a route",
	Description: "fib-kernel could not install, replace, or remove a route in the Linux kernel routing table, " +
		"or could not delete a superseded Ze route left behind by a metric change. " +
		"It also reports a route change that names no route table, which fib-kernel refuses and never retries: the " +
		"external plugin that publishes the route must send its table-id, and `ze show plugin list` shows the plugins. " +
		"Failed installs and replacements are parked for bounded exponential backoff retry and also retried " +
		"when a later batch makes progress; the active warning clears once the route installs or withdraws " +
		"cleanly. The subject names the route: the prefix alone in the main table, and the prefix with its " +
		"table in any other, `table 0` for a change that named none. Inspect the kernel error with `ze show errors` and `ze show warnings`.",
	Examples: []string{exampleShowErrors, exampleShowWarnings, "ze show diagnostic " + reportCodeFIBSyncFailure},
}

// fibOrphanDiagnosticCode describes reportCodeFIBOrphan for `ze show diagnostic`.
var fibOrphanDiagnosticCode = diagnostic.CodeMeta{
	Code:  reportCodeFIBOrphan,
	Title: "The startup sweep removed routes no protocol announced again",
	Description: "fib-kernel keeps the routes a previous run of Ze left in the kernel, and removes at startup the ones " +
		"no routing protocol announced again in time. Traffic to those prefixes now follows another route, or none. " +
		"Each network instance has a warning of its own: the subject is `sweep` for the default one, and " +
		"`sweep network-instance <name>` for the others. It is normal after a protocol or a neighbor was taken out of " +
		"the configuration. Otherwise look for a neighbor that did not come back with `ze show bgp peer`, and compare " +
		"`ze show rib` with the routes you expect.",
	Examples: []string{exampleShowWarnings, "ze show diagnostic " + reportCodeFIBOrphan},
}

const fibLagTimeout = 30 * time.Second
const maxPendingEntries = 10000

// fibKernel manages route installation and monitoring.
type fibKernel struct {
	// installed tracks routes currently installed by ze in the kernel. Every
	// map below keyed by routeKey holds one entry for each table a prefix is in.
	installed map[routeKey]string // route -> next-hop
	// forwarding owns the complete last successful FIB description for reassertion.
	forwarding map[routeKey]incomingChange
	// routeEpoch advances on each route or label write and on each monitor
	// reassertion, so recoverMissingRoutes and checkDriftWhile skip entries written
	// after their kernel dump began.
	routeEpoch      uint64
	forwardingEpoch map[routeKey]uint64
	// retained records startup ownership without marking a stale route refreshed.
	// Replay can replace these entries; untouched ones still reach sweepInstance.
	retained map[routeKey]bool
	// staleRoutes counts, for each route, the kernel entries startup listed for
	// it: a crashed replace can leave two at different priorities. sweepInstance
	// deletes them and keeps the count the kernel refused; an install takes the
	// slot and drops the count, and a withdraw drops one for the one entry it
	// deleted; flushRoutes deletes what is left and clears the map.
	staleRoutes map[routeKey]int
	// supersededRoutes counts, for each route, the Ze entries at other
	// priorities that remain after a partial apply (replaceOwnedRoute installed
	// the new entry but could not delete one or more superseded ones).
	// sweepInstance does not touch this map; retry, withdraw, and flushRoutes
	// remove every entry counted here.
	supersededRoutes map[routeKey]int
	// mplsInstalled tracks which installed routes carry MPLS labels (push).
	mplsInstalled map[routeKey]bool
	// mplsSwaps records, for each AF_MPLS incoming label, the source that owns it
	// and what the kernel was last asked to do with it (recordMPLSSwapLocked).
	mplsSwaps map[uint32]mplsSwap
	// staleMPLS records protocol-250 AF_MPLS incoming labels startup listed,
	// with their saved source when the persistent store attributed them.
	staleMPLS map[uint32]staleMPLSLabel
	// mplsReplayOwed records that a live AF_MPLS add was refused over a
	// leftover attributed to another source so waitAndSweepStale emits one
	// post-sweep label replay request outside f.mu.
	mplsReplayOwed bool
	// labelStore persists AF_MPLS in-label -> source ownership buckets across
	// restarts. Attached in OnStarted; nil in unit tests without a store.
	labelStore labelOwnerStateStore
	// labelOwnerDirty holds bucket IDs whose on-disk state lags behind
	// in-memory ownership after a store failure or timeout.
	labelOwnerDirty map[uint32]struct{}
	// labelOwnerUnsaved tracks whether fib-label-owner-unsaved is active.
	labelOwnerUnsaved bool
	// backups holds the installed routes that carry a fast-reroute backup the
	// kernel does not hold (backup_report.go).
	backups map[routeKey]struct{}
	// backupsReported is the count the report bus last heard. Zero is both
	// the initial state and the cleared one: nothing is raised in either.
	backupsReported int
	// srv6Refused holds the SRv6 routes in the table of a network instance that
	// this kernel is not known to forward correctly (srv6_instance.go).
	srv6Refused map[routeKey]struct{}
	// srv6RefusedReported is the count the report bus last heard, as
	// backupsReported is for the backups.
	srv6RefusedReported int
	// pending tracks routes that failed FIB programming with their first
	// failure time. Used for fib-programming-lag detection (AC-14).
	pending map[routeKey]time.Time
	// pendingChanges holds the latest failed install or replace change for each
	// pending route together with its bounded retry schedule (pending_retry.go).
	pendingChanges   map[routeKey]*pendingRetry
	retryBaseDelay   time.Duration
	retryMaxDelay    time.Duration
	retryMaxAttempts int
	retryWake        chan struct{}
	recoveryWake     chan struct{}
	// labelReplayToken is the targeted (mpls-fib, replay-request) token this
	// writer draws on creation; a replay batch carrying another token belongs
	// to another writer. Set in newFIBKernel, then read only.
	labelReplayToken uint64
	// clock times the startup sweep (waitAndSweepStale). Set in newFIBKernel,
	// then read only; a test replaces it before the sweep starts.
	clock   clock.Clock
	backend routeBackend
	stopped atomic.Bool
	mu      sync.RWMutex
	cfgMu   sync.RWMutex
	cfg     fibConfig
	cfgSet  bool
}

func (f *fibKernel) setConfig(cfg fibConfig) {
	f.cfgMu.Lock()
	f.cfg = cfg
	f.cfgSet = true
	f.cfgMu.Unlock()
}

func (f *fibKernel) currentConfig() fibConfig {
	f.cfgMu.RLock()
	defer f.cfgMu.RUnlock()
	return f.cfg
}

// asRichBackend returns the richRouteBackend if the backend supports it.
func (f *fibKernel) asRichBackend() richRouteBackend {
	if rb, ok := f.backend.(richRouteBackend); ok {
		return rb
	}
	return nil
}

func newFIBKernel(backend routeBackend) *fibKernel {
	return &fibKernel{
		installed:        make(map[routeKey]string),
		forwarding:       make(map[routeKey]incomingChange),
		forwardingEpoch:  make(map[routeKey]uint64),
		retained:         make(map[routeKey]bool),
		staleRoutes:      make(map[routeKey]int),
		supersededRoutes: make(map[routeKey]int),
		mplsInstalled:    make(map[routeKey]bool),
		mplsSwaps:        make(map[uint32]mplsSwap),
		staleMPLS:        make(map[uint32]staleMPLSLabel),
		labelOwnerDirty:  make(map[uint32]struct{}),
		backups:          make(map[routeKey]struct{}),
		pending:          make(map[routeKey]time.Time),
		pendingChanges:   make(map[routeKey]*pendingRetry),
		retryBaseDelay:   defaultRetryBaseDelay,
		retryMaxDelay:    defaultRetryMaxDelay,
		retryMaxAttempts: defaultRetryMaxAttempts,
		retryWake:        make(chan struct{}, 1),
		recoveryWake:     make(chan struct{}, 1),
		labelReplayToken: mplsfibevents.NewReplayToken(),
		clock:            clock.RealClock{},
		backend:          backend,
	}
}

// hasRichFields reports whether a change carries attributes beyond prefix+next-hop.
//
// The outgoing device counts: the plain backend takes a next-hop STRING and has
// nowhere to put a device, so a route named by a device alone would reach the
// kernel with neither a gateway nor an interface and be refused.
//
// The main table does not count: the plain backend installs there, so a change
// that names the main table and nothing else stays on the plain path.
func hasRichFields(c *incomingChange) bool {
	return c.RouteType != 0 || c.Distance != 0 || c.Metric != 0 || c.TableID != mainTableID || c.NextHopTableID != 0 ||
		c.Interface != "" || c.OnLink || c.Weight != 0 || len(c.ECMPPaths) > 0 || len(c.Labels) > 0 ||
		c.PathMTU != 0 || c.SRv6SID.IsValid() || len(c.Backup) > 0
}

func changeToRichRoute(c *incomingChange) RichRoute {
	return RichRoute{
		Prefix:         c.Prefix,
		NextHop:        c.NextHop,
		Interface:      c.Interface,
		OnLink:         c.OnLink,
		Weight:         c.Weight,
		RouteType:      c.RouteType,
		Distance:       c.Distance,
		Metric:         c.Metric,
		TableID:        c.TableID,
		NextHopTableID: c.NextHopTableID,
		Labels:         c.Labels,
		PathMTU:        c.PathMTU,
		SRv6SID:        c.SRv6SID,
		ECMPPaths:      c.ECMPPaths,
		Backup:         c.Backup,
	}
}

func cloneForwardingChange(c *incomingChange) incomingChange {
	result := *c
	result.Labels = slices.Clone(c.Labels)
	result.ECMPPaths = cloneForwardingPaths(c.ECMPPaths)
	result.Backup = cloneForwardingPaths(c.Backup)
	return result
}

func cloneForwardingPaths(paths []sysribevents.ECMPPath) []sysribevents.ECMPPath {
	result := slices.Clone(paths)
	for i := range result {
		result[i].Labels = slices.Clone(result[i].Labels)
	}
	return result
}

// ownsSlotLocked reports whether the kernel route an install of key would meet
// is Ze's own, so the install may replace it: Ze installed the route this run,
// startup retained it, or a stale or superseded entry of it remains. Anything
// else in the slot is foreign, and the install stays an exclusive add. Caller
// MUST hold f.mu.
func (f *fibKernel) ownsSlotLocked(key routeKey) bool {
	if _, installed := f.installed[key]; installed {
		return true
	}
	if f.retained[key] {
		return true
	}
	if f.staleRoutes[key] > 0 {
		return true
	}
	return f.supersededRoutes[key] > 0
}

// recordSupersededLocked sets how many superseded entries of key remain after
// a partial apply in replaceOwnedRoute. Caller MUST hold f.mu.
func (f *fibKernel) recordSupersededLocked(key routeKey, count int) {
	if count == 0 {
		delete(f.supersededRoutes, key)
		return
	}
	f.supersededRoutes[key] = count
}

// deleteSupersededLocked deletes every superseded entry of key and keeps the
// count the kernel refused. Caller MUST hold f.mu.
func (f *fibKernel) deleteSupersededLocked(key routeKey, rb richRouteBackend) error {
	_, refused, err := f.deleteEntriesLocked(key, f.supersededRoutes[key], rb)
	f.recordSupersededLocked(key, refused)
	return err
}

// forgetOneStaleLocked drops one stale entry of key, after one successful
// delete there. Caller MUST hold f.mu.
func (f *fibKernel) forgetOneStaleLocked(key routeKey) {
	if f.staleRoutes[key] <= 1 {
		delete(f.staleRoutes, key)
		return
	}
	f.staleRoutes[key]--
}

func (f *fibKernel) addChange(c *incomingChange, key routeKey, rb richRouteBackend) error {
	if f.ownsSlotLocked(key) {
		return f.replaceChange(c, key, rb)
	}
	return f.addExclusive(c, key, rb)
}

// addExclusive creates a route without replacing a route already in the slot.
func (f *fibKernel) addExclusive(c *incomingChange, key routeKey, rb richRouteBackend) error {
	if len(c.Labels) > 0 {
		if err := mplsfibevents.ValidateOutLabels(c.Labels); err != nil {
			return err
		}
	}
	if rb != nil && hasRichFields(c) {
		return rb.addRichRoute(changeToRichRoute(c))
	}
	if rb == nil && key.table != mainTableID {
		return fmt.Errorf("route %s in table %d: this backend installs main-table routes only", key.prefix, key.table)
	}
	return f.backend.addRoute(key.prefix, c.NextHop.String())
}

func (f *fibKernel) replaceChange(c *incomingChange, key routeKey, rb richRouteBackend) error {
	// A producer's Update can follow a refused Add. Without our own installed
	// entry it is still an exclusive add, not permission to replace a foreign
	// route that caused the earlier refusal.
	if !f.ownsSlotLocked(key) {
		return f.addChange(c, key, rb)
	}
	if len(c.Labels) > 0 {
		if err := mplsfibevents.ValidateOutLabels(c.Labels); err != nil {
			return err
		}
	}
	if rb != nil && hasRichFields(c) {
		return rb.replaceRichRoute(changeToRichRoute(c))
	}
	if rb == nil && key.table != mainTableID {
		return fmt.Errorf("route %s in table %d: this backend replaces main-table routes only", key.prefix, key.table)
	}
	return f.backend.replaceRoute(key.prefix, c.NextHop.String())
}

func (f *fibKernel) delChange(c *incomingChange, key routeKey, rb richRouteBackend) error {
	if rb != nil {
		_, err := rb.delRichRoute(c.Prefix, key.table)
		if isMissingTableOrDevice(err) {
			return nil
		}
		return err
	}
	if key.table != mainTableID {
		return fmt.Errorf("route %s in table %d: this backend removes main-table routes only", key.prefix, key.table)
	}
	_, err := f.backend.delRoute(key.prefix)
	if isMissingTableOrDevice(err) {
		return nil
	}
	return err
}

// purgeRouteKeyLocked clears all owned, forwarding, pending, and warning state
// for one route key without removing other keys or tables. Caller MUST hold
// f.mu.
func (f *fibKernel) purgeRouteKeyLocked(key routeKey) {
	delete(f.installed, key)
	delete(f.forwarding, key)
	delete(f.forwardingEpoch, key)
	delete(f.retained, key)
	delete(f.staleRoutes, key)
	delete(f.supersededRoutes, key)
	wasMPLS := f.mplsInstalled[key]
	delete(f.mplsInstalled, key)
	delete(f.pending, key)
	delete(f.pendingChanges, key)
	delete(f.backups, key)
	report.ClearWarning(reportSourceFIB, reportCodeFIBSyncFailure, key.String())
	if m := fibMetricsPtr.Load(); m != nil {
		m.routesInstalled.Set(float64(len(f.installed)))
		if wasMPLS {
			m.mplsRoutesInstalled.Set(float64(f.mplsCountLocked()))
		}
	}
}

// retireTables flushes owned kernel routes and drops all pending retries and
// tracking state for each retired non-main table ahead of Zone 2 teardown.
func (f *fibKernel) retireTables(tables []uint32) {
	if f == nil {
		return
	}
	if len(tables) == 0 {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.stopped.Load() {
		return
	}
	rb := f.asRichBackend()
	for _, table := range tables {
		if table == 0 {
			continue
		}
		if table == mainTableID {
			continue
		}
		owned := make(map[routeKey]struct{})
		for key := range f.installed {
			if key.table == table {
				owned[key] = struct{}{}
			}
		}
		for key := range f.forwarding {
			if key.table == table {
				owned[key] = struct{}{}
			}
		}
		for key := range f.retained {
			if key.table == table {
				owned[key] = struct{}{}
			}
		}
		for key := range f.staleRoutes {
			if key.table == table {
				owned[key] = struct{}{}
			}
		}
		for key := range f.supersededRoutes {
			if key.table == table {
				owned[key] = struct{}{}
			}
		}
		for _, key := range sortedRouteKeys(owned) {
			if err := f.flushOneLocked(key, rb); err != nil {
				logger().Warn("fib-kernel: retire route failed",
					"code", reportCodeFIBFlushIncomplete, "prefix", key.prefix, "table", key.table, "error", err)
			}
		}
		for key := range owned {
			f.purgeRouteKeyLocked(key)
		}
		for key := range f.pending {
			if key.table == table {
				f.purgeRouteKeyLocked(key)
			}
		}
		for key := range f.pendingChanges {
			if key.table == table {
				f.purgeRouteKeyLocked(key)
			}
		}
		for key := range f.mplsInstalled {
			if key.table == table {
				f.purgeRouteKeyLocked(key)
			}
		}
		for key := range f.backups {
			if key.table == table {
				f.purgeRouteKeyLocked(key)
			}
		}
	}
	f.checkPendingLagLocked(time.Now())
	f.reportBackupsLocked()
	f.reportSRv6InstanceLocked()
}

// raiseSyncFailure raises fib-sync-failure in both the error ring (for
// operator history) and the active warning set (for health probe degradation
// that clears once the route installs or withdraws cleanly). The subject names
// the route with its table, so a success in one table never clears the warning
// of a failure in another.
func (f *fibKernel) raiseSyncFailure(op string, key routeKey, msg string) {
	report.RaiseError(reportSourceFIB, reportCodeFIBSyncFailure, key.String(), msg, syncFailureDetail(op, key))
	report.RaiseWarning(reportSourceFIB, reportCodeFIBSyncFailure, key.String(), msg, syncFailureDetail(op, key))
}

// syncFailureDetail is the detail of a fib-sync-failure for key.
func syncFailureDetail(op string, key routeKey) map[string]any {
	return map[string]any{keyOperation: op, keyPrefix: key.prefix, keyTableID: key.table}
}

// markForwardingMutatedLocked advances the forwarding epoch for key so an
// in-flight kernel dump skips entries modified after the dump started. Caller
// MUST hold f.mu.
func (f *fibKernel) markForwardingMutatedLocked(key routeKey) {
	f.routeEpoch++
	f.forwardingEpoch[key] = f.routeEpoch
}

// recordInstalledLocked updates fibKernel's ownership state and gauges after a
// route has been installed in the kernel. countOperation is true only when the
// install or replace completed without a partial-apply error. Caller MUST hold
// f.mu.
func (f *fibKernel) recordInstalledLocked(key routeKey, c *incomingChange, isReplace, countOperation bool) {
	var installedNH string
	if c.NextHop.IsValid() {
		installedNH = c.NextHop.String()
	}
	f.installed[key] = installedNH
	f.forwarding[key] = cloneForwardingChange(c)
	f.markForwardingMutatedLocked(key)
	delete(f.staleRoutes, key)
	delete(f.retained, key)
	f.trackBackupLocked(key, c)
	wasMPLS := f.mplsInstalled[key]
	if len(c.Labels) > 0 {
		f.mplsInstalled[key] = true
	} else if isReplace {
		delete(f.mplsInstalled, key)
	}
	m := fibMetricsPtr.Load()
	if m == nil {
		return
	}
	if countOperation {
		if isReplace {
			m.routeUpdates.Inc()
		} else {
			m.routeInstalls.Inc()
		}
		if len(c.Labels) > 0 && (!isReplace || !wasMPLS) {
			m.mplsInstalls.Inc()
		}
	}
	m.routesInstalled.Set(float64(len(f.installed)))
	if len(c.Labels) > 0 || isReplace {
		m.mplsRoutesInstalled.Set(float64(f.mplsCountLocked()))
	}
}

// programRouteLocked executes an install or replace change and preserves
// ownership on partial apply (*supersededDeleteError). Caller MUST hold f.mu.
func (f *fibKernel) programRouteLocked(c *incomingChange, key routeKey, replayID uint64, isReplace bool, rb richRouteBackend) (string, error) {
	op := opAdd
	if isReplace {
		op = opReplace
	}

	var err error
	if isReplace {
		err = f.replaceChange(c, key, rb)
	} else {
		handled := false
		if replayID > 0 {
			handled, err = f.tryReplay(c, key)
		}
		if !handled {
			err = f.addChange(c, key, rb)
		}
	}

	f.trackSRv6InstanceLocked(key, err)
	if err != nil {
		partial, isPartial := errors.AsType[*supersededDeleteError](err)
		if !isPartial {
			return op, err
		}
		f.recordInstalledLocked(key, c, isReplace, false)
		f.recordSupersededLocked(key, partial.count)
		return op, err
	}

	f.recordInstalledLocked(key, c, isReplace, true)
	delete(f.supersededRoutes, key)
	return op, nil
}

// refuseTablelessLocked reports a change that names no route table, which
// reaches the kernel in no table. Nothing is parked for a retry, because the
// same change is refused again. The warning of a refused install clears when the
// same prefix is withdrawn without a table. Caller MUST hold f.mu.
func (f *fibKernel) refuseTablelessLocked(c *incomingChange) {
	key := changeKey(c)
	op := opAdd
	switch c.Action.Verb() {
	case routeaction.VerbInstall:
	case routeaction.VerbReplace:
		op = opReplace
	case routeaction.VerbRemove:
		op = "delete"
	case routeaction.VerbSkip:
		// Nothing was asked for, so nothing is refused.
		return
	default:
		panic("BUG: invalid normalized route verb")
	}
	logger().Error("fib-kernel: "+op+" route refused", "prefix", c.Prefix, "error", sysribevents.ErrNoTable, "code", reportCodeFIBSyncFailure)
	if m := fibMetricsPtr.Load(); m != nil {
		m.errors.With(op).Inc()
	}
	msg := "FIB " + op + " refused: " + sysribevents.ErrNoTable.Error()
	if c.Action.Verb() != routeaction.VerbRemove {
		f.raiseSyncFailure(op, key, msg)
		return
	}
	report.RaiseError(reportSourceFIB, reportCodeFIBSyncFailure, key.String(), msg, syncFailureDetail(op, key))
	report.ClearWarning(reportSourceFIB, reportCodeFIBSyncFailure, key.String())
}

// processEvent handles a single (system-rib, best-change) payload. The
// sysrib publisher emits one event per family with the typed
// *BestChangeBatch payload.
func (f *fibKernel) processEvent(batch *incomingBatch) {
	if batch == nil {
		return
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	if f.stopped.Load() {
		return
	}

	now := time.Now()
	rb := f.asRichBackend()
	batchProgress := false
	var failedInBatch map[routeKey]bool

	for i := range batch.Changes {
		if f.stopped.Load() {
			return
		}
		// The batch is the event's payload and other subscribers read it, so
		// nothing here edits c.
		c := &batch.Changes[i]
		if !c.Prefix.IsValid() {
			logger().Warn("fib-kernel: skipping change with empty prefix")
			continue
		}
		// A change with no action is logged by its own case below.
		if c.TableID == 0 && c.Action.Verb() != routeaction.VerbSkip {
			f.refuseTablelessLocked(c)
			continue
		}
		key := changeKey(c)
		switch c.Action.Verb() {
		case routeaction.VerbInstall, routeaction.VerbReplace:
			isReplace := c.Action.Verb() == routeaction.VerbReplace
			op, err := f.programRouteLocked(c, key, batch.ReplayID, isReplace, rb)
			if err != nil {
				logger().Error("fib-kernel: "+op+" route failed", "prefix", c.Prefix, "table", key.table, "error", err, "code", reportCodeFIBSyncFailure)
				if m := fibMetricsPtr.Load(); m != nil {
					m.errors.With(op).Inc()
				}
				f.raiseSyncFailure(op, key, "FIB "+op+" failed: "+err.Error())
				f.trackPendingChangeLocked(key, c, now)
				if failedInBatch == nil {
					failedInBatch = make(map[routeKey]bool)
				}
				failedInBatch[key] = true
				continue
			}
			delete(f.pending, key)
			delete(f.pendingChanges, key)
			report.ClearWarning(reportSourceFIB, reportCodeFIBSyncFailure, key.String())
			batchProgress = true
		case routeaction.VerbRemove:
			// Withdraw cancels any parked install/replace retry immediately so
			// a withdrawn route is never resurrected by retry.
			delete(f.pendingChanges, key)
			if err := f.delChange(c, key, rb); err != nil {
				// Keep ownership for cleanup, but do not reinstall a withdrawn route.
				if previous, known := f.forwarding[key]; known {
					previous.Action = c.Action
					f.forwarding[key] = previous
					f.markForwardingMutatedLocked(key)
				}
				logger().Error("fib-kernel: del route failed", "prefix", c.Prefix, "table", key.table, "error", err, "code", reportCodeFIBSyncFailure)
				if m := fibMetricsPtr.Load(); m != nil {
					m.errors.With("delete").Inc()
				}
				f.raiseSyncFailure("delete", key, "FIB delete failed: "+err.Error())
				continue
			}
			delete(f.installed, key)
			delete(f.forwarding, key)
			delete(f.forwardingEpoch, key)
			delete(f.retained, key)
			delete(f.pending, key)
			delete(f.backups, key)
			// One delete removes one kernel entry, so it accounts for one
			// stale one: a crashed replace can have left two, and the second
			// is still the sweep's to remove.
			f.forgetOneStaleLocked(key)
			wasMPLS := f.mplsInstalled[key]
			delete(f.mplsInstalled, key)
			if m := fibMetricsPtr.Load(); m != nil {
				m.routeRemovals.Inc()
				m.routesInstalled.Set(float64(len(f.installed)))
				if wasMPLS {
					m.mplsRoutesInstalled.Set(float64(f.mplsCountLocked()))
				}
			}
			if supErr := f.deleteSupersededLocked(key, rb); supErr != nil {
				logger().Error("fib-kernel: del superseded route failed", "prefix", c.Prefix, "table", key.table, "error", supErr, "code", reportCodeFIBSyncFailure)
				if m := fibMetricsPtr.Load(); m != nil {
					m.errors.With("delete").Inc()
				}
				f.raiseSyncFailure("delete", key, "FIB delete failed: "+supErr.Error())
				continue
			}
			report.ClearWarning(reportSourceFIB, reportCodeFIBSyncFailure, key.String())
		case routeaction.VerbSkip:
			logger().Warn("fib-kernel: skipping change with unspecified action", "prefix", c.Prefix)
		default:
			panic("BUG: invalid normalized route verb")
		}
	}

	if batchProgress && len(f.pendingChanges) > 0 {
		f.retryPendingAfterProgressLocked(now, rb, failedInBatch)
	}
	f.checkPendingLagLocked(now)
	f.reportBackupsLocked()
	f.reportSRv6InstanceLocked()
}

// trackPendingLocked records a failed route's first-failure time.
// Only sets the timestamp on the first failure; subsequent failures
// for the same route preserve the original time.
func (f *fibKernel) trackPendingLocked(key routeKey, now time.Time) {
	if _, exists := f.pending[key]; !exists {
		if len(f.pending) >= maxPendingEntries {
			return
		}
		f.pending[key] = now
	}
}

// checkPendingLagLocked raises or clears the fib-programming-lag warning
// based on whether any pending routes have been failing for >30 seconds.
func (f *fibKernel) checkPendingLagLocked(now time.Time) {
	lagging := 0
	for _, firstFail := range f.pending {
		if now.Sub(firstFail) > fibLagTimeout {
			lagging++
		}
	}
	if lagging > 0 {
		report.RaiseWarning(reportSourceFIB, reportCodeFIBProgrammingLag, "pending",
			strconv.Itoa(lagging)+" routes pending FIB install for >30s",
			map[string]any{"lagging": lagging, "total_pending": len(f.pending)})
	} else {
		report.ClearWarning(reportSourceFIB, reportCodeFIBProgrammingLag, "pending")
	}
}

// flushRoutes removes every route Ze owns from the kernel: the ones it
// installed, and the ones a previous run left that startup retained and no
// sweep has removed yet. Each installed route is removed through the same
// backend path a withdraw takes, with the table it was installed in.
//
// A route that could not be removed, or that the kernel still lists afterwards,
// is reported once for the whole flush (doctor-fib-flush-incomplete, subject flush) with
// the count and the first route, never one line per route.
func (f *fibKernel) flushRoutes() {
	f.mu.Lock()
	defer f.mu.Unlock()

	rb := f.asRichBackend()
	owned := make(map[routeKey]struct{}, len(f.installed)+len(f.retained)+len(f.staleRoutes)+len(f.supersededRoutes))
	failed := 0
	var firstFailure string
	var firstErr error
	for key := range f.installed {
		owned[key] = struct{}{}
	}
	for key := range f.retained {
		owned[key] = struct{}{}
	}
	// A route the sweep was refused stays counted as stale while it is in
	// neither map above, and it is still in the kernel.
	for key := range f.staleRoutes {
		owned[key] = struct{}{}
	}
	for key := range f.supersededRoutes {
		owned[key] = struct{}{}
	}
	for _, key := range sortedRouteKeys(owned) {
		if err := f.flushOneLocked(key, rb); err != nil {
			failed++
			if firstErr == nil {
				firstFailure, firstErr = key.String(), err
			}
		}
	}
	if nhb, ok := f.backend.(nexthopSweepBackend); ok {
		if nhErr := nhb.flushNexthops(); nhErr != nil {
			failed++
			if firstErr == nil {
				firstFailure, firstErr = "nexthops", nhErr
			}
		}
	}
	residue, residueFirst, listErr := f.flushResidueLocked(owned)
	mplsOut := f.flushMPLSLocked()
	f.reportFlushLocked(len(owned), failed, firstFailure, firstErr, residue, residueFirst, listErr, mplsOut)

	for key := range f.pending {
		report.ClearWarning(reportSourceFIB, reportCodeFIBSyncFailure, key.String())
	}
	for key := range f.pendingChanges {
		report.ClearWarning(reportSourceFIB, reportCodeFIBSyncFailure, key.String())
	}
	report.ClearWarning(reportSourceFIB, reportCodeFIBProgrammingLag, "pending")

	clear(f.installed)
	clear(f.forwarding)
	clear(f.forwardingEpoch)
	clear(f.retained)
	clear(f.staleRoutes)
	clear(f.supersededRoutes)
	clear(f.mplsInstalled)
	clear(f.pending)
	clear(f.pendingChanges)
	clear(f.backups)
	f.reportBackupsLocked()
	f.reportSRv6InstanceLocked()

	if m := fibMetricsPtr.Load(); m != nil {
		m.routesInstalled.Set(0)
		m.mplsRoutesInstalled.Set(float64(f.mplsCountLocked()))
	}
}

// flushOneLocked removes one owned route from its own table. An installed
// route is deleted once through the description it was programmed from, and
// each superseded entry beside it once more. A route a previous run left is
// deleted once for each stale entry still counted for it: all the listed ones
// before the sweep, the refused ones after. Caller MUST hold f.mu.
func (f *fibKernel) flushOneLocked(key routeKey, rb richRouteBackend) error {
	entries := f.supersededRoutes[key]
	change, described := f.forwarding[key]
	var errs error
	if described {
		errs = f.delChange(&change, key, rb)
	} else {
		entries += f.staleRoutes[key]
		// A route Ze owns with no entry counted for it is still one route.
		entries = max(entries, 1)
	}
	_, _, err := f.deleteEntriesLocked(key, entries, rb)
	return errors.Join(errs, err)
}

// deleteEntriesLocked makes count deletes of key, one for each kernel entry Ze
// holds for it. It answers how many entries the kernel removed and how many it
// refused, with every refusal joined. Caller MUST hold f.mu.
func (f *fibKernel) deleteEntriesLocked(key routeKey, count int, rb richRouteBackend) (int, int, error) {
	removed := 0
	refused := 0
	var errs error
	for range count {
		gone, err := f.delListedLocked(key, rb)
		if isMissingTableOrDevice(err) {
			continue
		}
		if err != nil {
			refused++
			errs = errors.Join(errs, err)
			continue
		}
		if gone {
			removed++
		}
	}
	return removed, refused, errs
}

// delListedLocked removes one of Ze's kernel entries for key and reports
// whether the backend actually removed one. A backend without the rich
// interface can name no table, so it removes main-table routes only and
// refuses the rest rather than reporting a delete it did not make. Caller MUST
// hold f.mu.
func (f *fibKernel) delListedLocked(key routeKey, rb richRouteBackend) (bool, error) {
	if rb != nil {
		parsed, err := netip.ParsePrefix(key.prefix)
		if err != nil {
			return false, fmt.Errorf("listed route %q: %w", key.prefix, err)
		}
		return rb.delRichRoute(parsed, key.table)
	}
	if key.table != mainTableID {
		return false, fmt.Errorf("route %s in table %d: this backend removes main-table routes only", key.prefix, key.table)
	}
	return f.backend.delRoute(key.prefix)
}

// flushResidueLocked lists the Ze routes the kernel still holds after a flush
// and counts those among the routes the flush removed. A delete the kernel
// acknowledged, or answered ESRCH, proves nothing by itself: a key that misses
// the installed route reads the same as a route that is gone. The listing is
// the kernel's own answer. Caller MUST hold f.mu.
//
// The listing covers every table (listZeRoutes), so a route left in a named
// table counts, and the first residue carries the table it was listed in. The
// same prefix in a table the flush removed nothing from does not count.
func (f *fibKernel) flushResidueLocked(owned map[routeKey]struct{}) (int, installedRoute, error) {
	if len(owned) == 0 {
		return 0, installedRoute{}, nil
	}
	routes, err := f.backend.listZeRoutes()
	if err != nil {
		return 0, installedRoute{}, err
	}
	residue := 0
	var first installedRoute
	for _, r := range routes {
		if _, flushed := owned[routeKey{prefix: r.prefix, table: r.table}]; !flushed {
			continue
		}
		residue++
		if first.prefix == "" {
			first = r
		}
	}
	return residue, first, nil
}

// reportFlushLocked raises one doctor-fib-flush-incomplete error for a flush
// that left Ze's routes behind, and logs it at WARN under the same code,
// because the daemon is stopping and the log is the record an operator reads
// afterwards. Caller MUST hold f.mu.
//
// One flush raises one error. When the listing failed, the residue was never
// counted, so neither the message nor the detail carries a residue figure: the
// message says the kernel could not be read and carries the listing's error.
func (f *fibKernel) reportFlushLocked(owned, failed int, firstFailure string, firstErr error,
	residue int, residueFirst installedRoute, listErr error, mplsOut mplsFlushOutcome,
) {
	detail := map[string]any{keyOperation: "flush", "owned": owned}
	if firstErr != nil {
		detail[keyFailed] = failed
		detail["first-failure"] = firstFailure
		detail[keyFirstError] = firstErr.Error()
	}
	fix := flushFix
	if mplsOut.hasIssues() {
		detail[keyMPLSOwned] = mplsOut.owned
		detail[keyMPLSFailed] = mplsOut.failed
		detail[keyMPLSUnattributed] = len(mplsOut.unattributed)
		detail[keyMPLSFirstLabel] = mplsOut.firstLeftoverLabel()
		if mplsOut.firstErr != nil && firstErr == nil {
			detail[keyFirstError] = mplsOut.firstErr.Error()
		}
	}
	if listErr != nil {
		detail[keyListError] = listErr.Error()
		message := "FIB flush could not verify the kernel: " + listErr.Error()
		if failed > 0 {
			message = "FIB flush left Ze routes in the kernel, which keeps forwarding after Ze stopped: " +
				strconv.Itoa(failed) + " of " + strconv.Itoa(owned) +
				" deletes failed, and the kernel could not be read to count what is left: " + listErr.Error()
		}
		if mplsOut.hasIssues() {
			fix = flushFix + "; " + mplsRouteDelFix(mplsOut.firstLeftoverLabel())
			message += "; AF_MPLS: " + strconv.Itoa(mplsOut.failed) + " deletes failed, " +
				strconv.Itoa(len(mplsOut.unattributed)) + " unattributed in-labels left"
		}
		logger().Warn("fib-kernel: flush could not list the routes left in the kernel",
			"owned", owned, "failed", failed, "first-failure", firstFailure, keyFirstError, firstErr,
			keyMPLSFailed, mplsOut.failed, keyMPLSUnattributed, len(mplsOut.unattributed),
			"error", listErr, "fix", fix, "code", reportCodeFIBFlushIncomplete)
		report.RaiseErrorFix(reportSourceFIB, reportCodeFIBFlushIncomplete, "flush",
			report.FitMessage(message), fix, detail)
		return
	}
	if failed == 0 && residue == 0 {
		if !mplsOut.hasIssues() {
			return
		}
		mplsFix := mplsRouteDelFix(mplsOut.firstLeftoverLabel())
		message := "FIB flush left Ze AF_MPLS label entries in the kernel, which keep forwarding after Ze stopped: " +
			strconv.Itoa(mplsOut.failed) + " of " + strconv.Itoa(mplsOut.owned) + " deletes failed, " +
			strconv.Itoa(len(mplsOut.unattributed)) + " unattributed in-labels left"
		logger().Warn("fib-kernel: flush left AF_MPLS labels in the kernel",
			keyMPLSOwned, mplsOut.owned, keyMPLSFailed, mplsOut.failed,
			keyMPLSUnattributed, len(mplsOut.unattributed), keyMPLSFirstLabel, mplsOut.firstLeftoverLabel(),
			keyFirstError, mplsOut.firstErr, "fix", mplsFix, "code", reportCodeFIBFlushIncomplete)
		report.RaiseErrorFix(reportSourceFIB, reportCodeFIBFlushIncomplete, "flush",
			report.FitMessage(message), mplsFix, detail)
		return
	}
	message := "FIB flush left Ze routes in the kernel, which keeps forwarding after Ze stopped: " +
		strconv.Itoa(failed) + " of " + strconv.Itoa(owned) + " deletes failed, " +
		strconv.Itoa(residue) + " routes still listed"
	if mplsOut.hasIssues() {
		fix = flushFix + "; " + mplsRouteDelFix(mplsOut.firstLeftoverLabel())
		message += "; AF_MPLS: " + strconv.Itoa(mplsOut.failed) + " deletes failed, " +
			strconv.Itoa(len(mplsOut.unattributed)) + " unattributed in-labels left"
	}
	detail[keyFailed] = failed
	detail["residue"] = residue
	if residueFirst.prefix != "" {
		detail["first-residue"] = residueFirst.prefix
		detail["first-residue-table"] = residueFirst.table
	}
	logger().Warn("fib-kernel: flush left routes in the kernel", "owned", owned, "failed", failed,
		"residue", residue, "first-failure", firstFailure, keyFirstError, firstErr,
		"first-residue", residueFirst.prefix, "first-residue-table", residueFirst.table,
		keyMPLSFailed, mplsOut.failed, keyMPLSUnattributed, len(mplsOut.unattributed),
		"fix", fix, "code", reportCodeFIBFlushIncomplete)
	report.RaiseErrorFix(reportSourceFIB, reportCodeFIBFlushIncomplete, "flush", report.FitMessage(message), fix, detail)
}

// flushFix removes every route Ze's protocol owns, in every table and both
// families, which is what the flush was asked to do. 250 is rtproto.FIBKernel.
const flushFix = "ip route flush proto 250 table all; ip -6 route flush proto 250 table all"

// reportCodeFIBFlushIncomplete is the code of the flush-on-stop failure, on
// the report bus and on its WARN log line.
const reportCodeFIBFlushIncomplete = "doctor-fib-flush-incomplete"

// fibFlushDiagnosticCode describes the code for `ze show diagnostic`. The
// event-code registration in register.go requires it to be registered first.
var fibFlushDiagnosticCode = diagnostic.CodeMeta{
	Code:  reportCodeFIBFlushIncomplete,
	Title: "The stop flush left Ze's routes in the kernel",
	Description: "fib-kernel runs with flush-on-stop true, and when it stopped the kernel refused to delete " +
		"one or more of Ze's IP routes or AF_MPLS in-label entries (protocol 250), or still listed them after " +
		"the delete, or could not be listed to check, or unattributed AF_MPLS in-labels remained. Those routes " +
		"keep forwarding traffic after Ze stopped, towards next hops nothing maintains any more. The detail " +
		"counts the failed deletes and the routes or labels left, and names the first. " +
		"Remedy: " + flushFix + "; ip -f mpls route del <label>.",
	Examples: []string{exampleShowErrors, "ze show diagnostic " + reportCodeFIBFlushIncomplete},
}

// startupSweep implements stale-mark-then-sweep for crash recovery.
// Marks existing ze routes and AF_MPLS in-labels as stale, then removes any
// not refreshed or reclaimed within the sweep window.
func (f *fibKernel) startupSweep() map[routeKey]string {
	routes, err := f.backend.listZeRoutes()
	// refuse-by-default: guards runFIBKernelPlugin -- listing failure is raised on the report bus; nil stale map skips IP sweep
	if err != nil {
		// Nothing is marked stale, so the IP sweep removes nothing: every route
		// a crashed run left stays in the kernel. The operator learns it here.
		logger().Warn("fib-kernel: list ze routes failed", "error", err,
			"fix", sweepFix, "code", reportCodeFIBSweepIncomplete)
		report.RaiseErrorFix(reportSourceFIB, reportCodeFIBSweepIncomplete, "sweep",
			report.FitMessage("FIB startup sweep could not list the kernel's Ze routes, so no stale route a previous "+
				"run left is removed and each keeps forwarding with no route behind it: "+err.Error()),
			sweepFix, map[string]any{keyOperation: "list", keyListError: err.Error()})
		f.startupMPLSSweep()
		return nil
	}

	stale := make(map[routeKey]string, len(routes))
	f.mu.Lock()
	for _, r := range routes {
		// The listing covers every table, and one prefix can hold a Ze route
		// in several; the sweep and the flush remove each from its own table.
		key := routeKey{prefix: r.prefix, table: r.table}
		stale[key] = r.nextHop
		f.retained[key] = true
		f.staleRoutes[key]++
	}
	f.mu.Unlock()

	if nhb, ok := f.backend.(nexthopSweepBackend); ok {
		if nhErr := nhb.startupNexthopSweep(); nhErr != nil {
			logger().Warn("fib-kernel: list ze nexthops failed", "error", nhErr,
				"fix", sweepFix, "code", reportCodeFIBSweepIncomplete)
			report.RaiseErrorFix(reportSourceFIB, reportCodeFIBSweepIncomplete, "sweep",
				report.FitMessage("FIB startup sweep could not list the kernel's Ze nexthop objects, so no stale nexthop a previous "+
					"run left is removed: "+nhErr.Error()),
				sweepFix, map[string]any{keyOperation: "list-nexthops", keyListError: nhErr.Error()})
		}
	}

	f.startupMPLSSweep()

	logger().Info("fib-kernel: startup sweep", "stale-routes", len(stale))
	return stale
}

// sweepRouteLocked removes the stale entries startup listed for key and answers
// how many the kernel removed. A route Ze installed this run took over the
// entry startup listed, so nothing of it is stale; the same prefix in another
// table is another route and is swept on its own. An entry whose delete the
// kernel refused stays counted: it is still Ze's to remove, and flushRoutes
// tries it again at stop. Caller MUST hold f.mu.
func (f *fibKernel) sweepRouteLocked(key routeKey, rb richRouteBackend) (int, error) {
	count := f.staleRoutes[key]
	delete(f.staleRoutes, key)
	if _, installed := f.installed[key]; installed {
		return 0, nil
	}
	removed, refused, err := f.deleteEntriesLocked(key, count, rb)
	if refused > 0 {
		f.staleRoutes[key] = refused
	}
	return removed, err
}

// sweepFix lists what Ze's protocol still holds in every table, so the
// operator can delete the stale route the sweep could not. A flush of the
// whole protocol is not offered: Ze is running, and it would remove the
// routes that forward. 250 is rtproto.FIBKernel.
const sweepFix = "ip route show proto 250 table all; ip -6 route show proto 250 table all; " +
	"ip route del <prefix> proto 250 table <table>"

// reportCodeFIBSweepIncomplete is the code of a startup sweep that could not
// delete a stale route, or could not list the kernel to find any, on the
// report bus and on its WARN log lines.
const reportCodeFIBSweepIncomplete = "doctor-fib-sweep-incomplete"

// fibSweepDiagnosticCode describes the code for `ze show diagnostic`. The
// event-code registration in register.go requires it to be registered first.
var fibSweepDiagnosticCode = diagnostic.CodeMeta{
	Code:  reportCodeFIBSweepIncomplete,
	Title: "The startup sweep left a stale Ze route in the kernel",
	Description: "fib-kernel looks at startup for IP routes and AF_MPLS in-label entries a previous run of Ze " +
		"left in the kernel (protocol 250) and removes those no routing protocol announces or reclaims again. " +
		"Either the kernel refused to delete one or more of them, or the kernel's routes or labels could not " +
		"be listed at all, or a protocol-250 AF_MPLS in-label had no saved owner in the state store (or its " +
		"bucket could not be read). Each route or label left keeps forwarding traffic towards a next hop " +
		"nothing maintains. Remedy: " + sweepFix + "; " + mplsSweepFix + ".",
	Examples: []string{exampleShowErrors, "ze show diagnostic " + reportCodeFIBSweepIncomplete},
}

// keyNetworkInstance is the detail key that names the instance a sweep report
// is about.
const keyNetworkInstance = "network-instance"

// orphanSubject names the sweep of one instance on the report bus. Each
// instance is swept at its own time, so its warning has a subject of its own:
// under a shared one, a clean sweep would clear what the earlier sweep of
// another instance reported.
func orphanSubject(instance string) string {
	if instance == networkinstance.DefaultName {
		return "sweep"
	}
	return "sweep network-instance " + instance
}

// sweepInstance removes the routes of one network instance that are still stale
// (not refreshed by sysrib). stale holds the routes of that instance alone.
// Uses write lock to keep f.installed consistent with kernel state.
// Raises a fib-orphan warning if any orphan routes are swept (AC-13), and one
// doctor-fib-sweep-incomplete error when a delete failed: that route is still
// in the kernel, forwarding with no RIB entry behind it.
func (f *fibKernel) sweepInstance(instance string, stale map[routeKey]string) {
	f.mu.Lock()
	defer f.mu.Unlock()

	rb := f.asRichBackend()
	orphanCount := 0
	failed := 0
	var firstKey routeKey
	var firstErr error
	for key := range stale {
		swept, err := f.sweepRouteLocked(key, rb)
		orphanCount += swept
		if err != nil {
			failed++
			if firstErr == nil || compareRouteKeys(key, firstKey) < 0 {
				firstKey, firstErr = key, err
			}
			logger().Warn("fib-kernel: sweep del failed", "prefix", key.prefix, "table", key.table, "error", err,
				"fix", sweepFix, "code", reportCodeFIBSweepIncomplete)
		}
		if _, refreshed := f.installed[key]; refreshed {
			continue // Route was refreshed by sysrib.
		}
		// No protocol refreshed the route, so Ze holds no forwarding state
		// for it. A route the kernel refused to delete is still there: it
		// stays retained, so the stop flush owns it and tries again.
		delete(f.forwarding, key)
		delete(f.forwardingEpoch, key)
		delete(f.backups, key)
		if err != nil {
			f.retained[key] = true
			continue
		}
		delete(f.retained, key)
	}
	f.reportBackupsLocked()

	if failed > 0 {
		report.RaiseErrorFix(reportSourceFIB, reportCodeFIBSweepIncomplete, "sweep",
			report.FitMessage("FIB startup sweep left stale Ze routes in the kernel, which keep forwarding with no route behind them: "+
				strconv.Itoa(failed)+" of "+strconv.Itoa(len(stale))+" stale routes could not be deleted, first "+
				firstKey.String()+": "+firstErr.Error()),
			sweepFix, map[string]any{keyOperation: "sweep", keyNetworkInstance: instance, "stale": len(stale), keyFailed: failed,
				"first-failure": firstKey.String(), keyFirstError: firstErr.Error()})
	}

	if orphanCount > 0 {
		report.RaiseWarning(reportSourceFIB, reportCodeFIBOrphan, orphanSubject(instance),
			strconv.Itoa(orphanCount)+" orphan routes removed from FIB (no RIB entry)",
			map[string]any{"orphan_count": orphanCount, keyNetworkInstance: instance})
	} else {
		report.ClearWarning(reportSourceFIB, reportCodeFIBOrphan, orphanSubject(instance))
	}

	if m := fibMetricsPtr.Load(); m != nil {
		m.routesInstalled.Set(float64(len(f.installed)))
	}
}

// sweepShared removes what startup found that belongs to no single instance:
// the nexthop objects and the AF_MPLS in-labels. It MUST run once, after the
// last instance was swept.
//
// A leftover in-label can carry traffic into an instance BGP has not finished
// with, and its kernel entry names no instance, so a sweep with the first
// instance could cut the forwarding of the one still waiting. The wait harms no
// owner: the source that saved the label takes it back at any time, and a
// source refused over another's leftover gets its replay after this sweep, as
// it does with one instance. Routes of several tables share a nexthop object,
// and the kernel removes every route of an object it deletes.
func (f *fibKernel) sweepShared() {
	f.mu.Lock()
	defer f.mu.Unlock()

	if nhb, ok := f.backend.(nexthopSweepBackend); ok {
		if nhErr := nhb.sweepStaleNexthops(); nhErr != nil {
			logger().Warn("fib-kernel: sweep stale nexthops failed", "error", nhErr,
				"fix", sweepFix, "code", reportCodeFIBSweepIncomplete)
			report.RaiseErrorFix(reportSourceFIB, reportCodeFIBSweepIncomplete, "sweep",
				report.FitMessage("FIB startup sweep left stale Ze nexthop objects in the kernel: "+nhErr.Error()),
				sweepFix, map[string]any{keyOperation: "sweep-nexthops", keyFirstError: nhErr.Error()})
		}
	}

	f.sweepStaleMPLSLocked()
}

// emitLabelReplayRequest asks every label source to re-apply the entries it
// wants installed, tagged with this writer's replay token. Caller MUST NOT hold
// f.mu because sources answer synchronously via ApplyReplay on the same
// goroutine.
func (f *fibKernel) emitLabelReplayRequest(eb ze.EventBus) {
	if f.labelReplayToken == 0 {
		return
	}
	if _, err := mplsfibevents.ReplayRequest.Emit(eb, &replay.Request{ReplayID: f.labelReplayToken}); err != nil {
		logger().Warn("fib-kernel: mpls-fib replay-request emit failed", "error", err,
			"code", mplsfibevents.CodeDoctorNoWriter)
	}
}

// run subscribes to the forwarding events and reports subscription readiness
// before replay. The caller MUST receive ready before starting producers and
// MUST cancel ctx and join run before closing the backend.
func (f *fibKernel) run(ctx context.Context, flushOnStop bool, ready chan<- error) {
	f.cfgMu.Lock()
	if !f.cfgSet {
		f.cfg.FlushOnStop = flushOnStop
		f.cfgSet = true
	}
	f.cfgMu.Unlock()

	eb := getEventBus()
	if eb == nil {
		ready <- errors.New("fib-kernel: no event bus configured")
		return
	}

	unsub := sysribevents.BestChange.Subscribe(eb, f.processEvent)
	defer unsub()

	// MPLS label-switching entries from label-distribution sources (RSVP-TE,
	// LDP). fib-kernel is the single kernel-FIB owner, so it programs these too.
	unsubMPLS := mplsfibevents.EntryChange.Subscribe(eb, f.handleMPLSEntry)
	defer unsubMPLS()

	// Re-request label entries once a reload finishes stopping a displaced
	// ProgramsFIB writer (such as fib-dummy) so live adds that saw its joined
	// refusal during the reload window clear and settle. Must run without
	// holding f.mu because sources answer synchronously via ApplyReplay.
	unsubWriterStopped := mplsfibevents.WriterStopped.Subscribe(eb, func() {
		if f.stopped.Load() {
			return
		}
		f.emitLabelReplayRequest(eb)
	})
	defer unsubWriterStopped()

	// Link-up events wake route recovery promptly instead of waiting for the
	// periodic fallback pass when an interface returns after a flap.
	unsubIfaceUp := eb.Subscribe(ifaceevents.Namespace, ifaceevents.EventUp, func(_ any) {
		f.wakeRecovery()
	})
	defer unsubIfaceUp()
	ready <- nil

	// Request full-table replay from sysrib so we populate even if sysrib
	// started before us. Broadcast hop: the token addresses every consumer.
	if _, err := sysribevents.ReplayRequest.Emit(eb, &replay.Request{ReplayID: replay.Broadcast}); err != nil {
		logger().Warn("fib-kernel: replay-request emit failed", "error", err)
	}

	// Request a targeted label replay so a fib-kernel started after the label
	// sources (for example by a reload) receives every entry each source wants
	// installed.
	f.emitLabelReplayRequest(eb)

	// Start kernel route monitor for external change detection.
	var monitorDone sync.WaitGroup
	monitorReady := make(chan struct{})
	monitorDone.Go(func() {
		f.runMonitor(ctx, routewatch.Global(), monitorReady)
	})
	<-monitorReady

	logger().Info("fib-kernel: running")
	f.runRetryLoop(ctx)
	f.beginStop()

	// Wait for monitor to exit before closing backend.
	monitorDone.Wait()
	// Join the backend operation admitted before beginStop, including when
	// flush-on-stop retains forwarding state instead of taking this lock again.
	// The critical section is empty on purpose: the lock is a barrier that
	// waits for a processEvent batch holding f.mu to finish, and beginStop has
	// already closed admission, so a batch that takes the lock after it sees
	// f.stopped and returns before any backend write.
	f.mu.Lock()
	f.mu.Unlock() //nolint:gocritic,staticcheck // badLock, SA2001: the empty critical section is a barrier that joins the batch admitted before beginStop

	if f.currentConfig().FlushOnStop {
		f.flushRoutes()
	} else {
		f.flushDirtyLabelOwnerBuckets()
	}
	logger().Info("fib-kernel: stopped")
}

// requestSweepReplay asks the system RIB to pass every selected route on, and then
// to answer token. The schedule sends a request that failed again.
func requestSweepReplay(eb ze.EventBus, token uint64) {
	if _, err := sysribevents.ReplayRequest.Emit(eb, &replay.Request{ReplayID: token}); err != nil {
		logger().Warn("fib-kernel: the system RIB was not asked for its routes, so the stale routes stay until the next try",
			"next-try", stalesweep.ReplayRetry, "error", err, "fix", "ze doctor", "code", reportCodeFIBSyncFailure)
	}
}

// waitAndSweepStale coordinates post-restart stale-route removal with BGP
// deferred route selection (RFC 4724 Section 4.1), separately for each network
// instance.
//
// RFC 4724 Section 4.1: "After the BGP speaker performs route selection, the
// forwarding state of the speaker MUST be updated and any previously marked
// stale information MUST be removed."
//
// Each instance has one deadline (stalesweep.Schedule). It is fallbackDelay
// (cfg.SweepDelay) after the start, later by the wait BGP noted for the
// instance before this plugin listened. When BGP noted none, the sweep also waits
// for the answer to a first replay request, stalesweep.ReplayWait at most: this
// plugin can restart after BGP selected its routes, and only the answer says that
// all of them were passed on. A SelectionDeferred of the instance
// moves it past the bound the event carries, so preserved forwarding entries
// are not deleted before BGP completes route selection. After SelectionComplete
// the sweep waits, for stalesweep.ReplayWait at most, until the system RIB passed
// the selected routes on, which it says by answering a replay request. When the
// last instance is swept, the labels and nexthop objects follow (sweepShared), and
// the label sources refused meanwhile are asked again.
//
// It returns when nothing is left to sweep or ctx ends. ready, when not nil, is
// closed once every later event is heard.
func (f *fibKernel) waitAndSweepStale(ctx context.Context, stale map[routeKey]string, fallbackDelay time.Duration, ready chan<- struct{}) {
	eb := getEventBus()
	shares := make(map[string]map[routeKey]string)
	schedule := stalesweep.New(&stalesweep.Config{
		Clock:      f.clock,
		Bus:        eb,
		Instances:  networkinstance.GetRegistry(),
		SweepDelay: fallbackDelay,
		Opening:    stalesweep.Opening{Token: sysribevents.NewReplayToken()},
		Ask:        func(token uint64) { requestSweepReplay(eb, token) },
		Sweep: func(due stalesweep.Due) {
			if due.Unanswered {
				logger().Warn("fib-kernel: the system RIB did not answer a replay request, so the stale routes are removed without its answer",
					keyNetworkInstance, due.Instance, "waited", stalesweep.ReplayWait,
					"why", "a route that BGP selected again and the system RIB did not pass on yet stops forwarding until it is installed",
					"fix", "ze doctor", "code", reportCodeFIBSyncFailure)
			}
			f.sweepInstance(due.Instance, shares[due.Instance])
		},
		SweepShared: func() {
			f.sweepShared()
			f.emitPostSweepLabelReplay(eb)
		},
	})
	defer schedule.Close()
	for key, nextHop := range stale {
		instance := schedule.InstanceOf(key.table)
		if shares[instance] == nil {
			shares[instance] = make(map[routeKey]string)
		}
		shares[instance][key] = nextHop
	}
	if ready != nil {
		close(ready)
	}

	for ctx.Err() == nil {
		if !schedule.Step() {
			return
		}
		select {
		case <-ctx.Done():
		case <-schedule.Wake():
		}
	}
}
