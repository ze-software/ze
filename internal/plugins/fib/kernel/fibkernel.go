// Design: docs/architecture/core-design.md -- FIB kernel plugin
// Detail: backend.go -- OS backend abstraction, showInstalled
// Detail: backend_linux.go -- Linux kernel backend
// Detail: backend_other.go -- noop backend for non-Linux
// Detail: monitor.go -- external route change handling
// Detail: monitor_linux.go -- Linux netlink route monitor
// Detail: monitor_other.go -- noop monitor for non-Linux
// Detail: pending_retry.go -- bounded backoff retry for pending FIB installs
// Detail: route_recovery.go -- link-up and periodic kernel route recovery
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

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"

	sysctlevents "github.com/ze-software/ze/internal/component/sysctl/events"
	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/diagnostic"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/internal/core/metrics"
	mplsfibevents "github.com/ze-software/ze/internal/core/mplsfib"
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
	keyBucket      = "bucket"
	keyFailed      = "failed"
	keyError       = "error"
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
// routing table in the form a change's TableID carries it: 0 for the main
// table (forwardingTable), any other ID as itself. nextHops holds the live
// next-hop count of this listed entry (0 defaults to 1 for synthetic mocks),
// and degraded reports whether the kernel marked any next hop RTNH_F_DEAD.
type installedRoute struct {
	prefix   string
	nextHop  string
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
		"or could not delete a superseded Ze route left behind by a metric change or table move. " +
		"Failed installs and replacements are parked for bounded exponential backoff retry and also retried " +
		"when a later batch makes progress; the active warning clears once the prefix installs or withdraws " +
		"cleanly. Inspect the failing prefix and kernel error with `ze show errors` and `ze show warnings`.",
	Examples: []string{exampleShowErrors, exampleShowWarnings, "ze show diagnostic " + reportCodeFIBSyncFailure},
}

const fibLagTimeout = 30 * time.Second
const maxPendingEntries = 10000

// fibKernel manages route installation and monitoring.
type fibKernel struct {
	// installed tracks routes currently installed by ze in the kernel.
	installed map[string]string // prefix -> next-hop
	// forwarding owns the complete last successful FIB description for reassertion.
	forwarding map[string]incomingChange
	// routeEpoch advances on each forwarding mutation or monitor reassertion so
	// recoverMissingRoutes skips entries written after its kernel dump began.
	routeEpoch      uint64
	forwardingEpoch map[string]uint64
	// retained records startup ownership without marking a stale route refreshed.
	// Replay can replace these entries; untouched ones still reach sweepStale.
	retained map[string]bool
	// staleTables records, for each prefix startup listed, every table the
	// listing found a Ze route for it in (0 for main). sweepStale deletes each
	// from its own table and keeps only the tables the kernel refused; an
	// install into a listed table takes the slot and drops that table, and a
	// withdraw drops one listing for the one route it deleted; flushRoutes
	// deletes what is left and clears the map.
	staleTables map[string][]uint32
	// supersededTables records tables where a Ze route for prefix remains after
	// a partial apply (replaceOwnedRoute installed the new route but could not
	// delete one or more superseded priorities) or a table move whose old-table
	// delete failed. sweepStale does not touch this map; retry, withdraw, and
	// flushRoutes remove every entry recorded here.
	supersededTables map[string][]uint32
	// mplsInstalled tracks which installed prefixes carry MPLS labels (push).
	mplsInstalled map[string]bool
	// mplsSwaps records the source that owns each AF_MPLS incoming label.
	mplsSwaps map[uint32]uint16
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
	// backups holds the installed prefixes whose route carries a fast-reroute
	// backup the kernel does not hold (backup_report.go).
	backups map[string]struct{}
	// backupsReported is the count the report bus last heard. Zero is both
	// the initial state and the cleared one: nothing is raised in either.
	backupsReported int
	// pending tracks routes that failed FIB programming with their first
	// failure time. Used for fib-programming-lag detection (AC-14).
	pending map[string]time.Time
	// pendingChanges holds the latest failed install or replace change for each
	// pending prefix together with its bounded retry schedule (pending_retry.go).
	pendingChanges   map[string]*pendingRetry
	retryBaseDelay   time.Duration
	retryMaxDelay    time.Duration
	retryMaxAttempts int
	retryWake        chan struct{}
	recoveryWake     chan struct{}
	// labelReplayToken is the targeted (mpls-fib, replay-request) token this
	// writer draws on creation; a replay batch carrying another token belongs
	// to another writer. Set in newFIBKernel, then read only.
	labelReplayToken uint64
	backend          routeBackend
	stopped          atomic.Bool
	mu               sync.RWMutex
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
		installed:        make(map[string]string),
		forwarding:       make(map[string]incomingChange),
		forwardingEpoch:  make(map[string]uint64),
		retained:         make(map[string]bool),
		staleTables:      make(map[string][]uint32),
		supersededTables: make(map[string][]uint32),
		mplsInstalled:    make(map[string]bool),
		mplsSwaps:        make(map[uint32]uint16),
		staleMPLS:        make(map[uint32]staleMPLSLabel),
		labelOwnerDirty:  make(map[uint32]struct{}),
		backups:          make(map[string]struct{}),
		pending:          make(map[string]time.Time),
		pendingChanges:   make(map[string]*pendingRetry),
		retryBaseDelay:   defaultRetryBaseDelay,
		retryMaxDelay:    defaultRetryMaxDelay,
		retryMaxAttempts: defaultRetryMaxAttempts,
		retryWake:        make(chan struct{}, 1),
		recoveryWake:     make(chan struct{}, 1),
		labelReplayToken: mplsfibevents.NewReplayToken(),
		backend:          backend,
	}
}

// hasRichFields reports whether a change carries attributes beyond prefix+next-hop.
//
// The outgoing device counts: the plain backend takes a next-hop STRING and has
// nowhere to put a device, so a route named by a device alone would reach the
// kernel with neither a gateway nor an interface and be refused.
func hasRichFields(c *incomingChange) bool {
	return c.RouteType != 0 || c.Distance != 0 || c.Metric != 0 || c.TableID != 0 || c.Interface != "" ||
		c.OnLink || c.Weight != 0 || len(c.ECMPPaths) > 0 || len(c.Labels) > 0 ||
		c.PathMTU != 0 || c.SRv6SID.IsValid() || len(c.Backup) > 0
}

func changeToRichRoute(c *incomingChange) RichRoute {
	return RichRoute{
		Prefix:    c.Prefix,
		NextHop:   c.NextHop,
		Interface: c.Interface,
		OnLink:    c.OnLink,
		Weight:    c.Weight,
		RouteType: c.RouteType,
		Distance:  c.Distance,
		Metric:    c.Metric,
		TableID:   c.TableID,
		Labels:    c.Labels,
		PathMTU:   c.PathMTU,
		SRv6SID:   c.SRv6SID,
		ECMPPaths: c.ECMPPaths,
		Backup:    c.Backup,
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

// ownsSlotLocked reports whether the kernel route an install of pfx into table
// would meet is Ze's own, so the install may replace it: Ze installed the
// prefix into that table this run (or holds an installed entry without a
// forwarding record), a stale route of a previous run is listed in that table,
// a superseded route remains in that table, or startup retained it with no
// table list. Anything else in the slot is foreign, and the install stays an
// exclusive add. Caller MUST hold f.mu.
func (f *fibKernel) ownsSlotLocked(pfx string, table uint32) bool {
	if _, installed := f.installed[pfx]; installed {
		prev, hasFwd := f.forwarding[pfx]
		// refuse-by-default: guards addChange -- an installed prefix with no forwarding record still belongs to Ze
		if !hasFwd {
			return true
		}
		if prev.TableID == table {
			return true
		}
	}
	if slices.Contains(f.staleTables[pfx], table) {
		return true
	}
	if slices.Contains(f.supersededTables[pfx], table) {
		return true
	}
	if f.retained[pfx] && len(f.staleTables[pfx]) == 0 {
		return true
	}
	return false
}

// recordSupersededTableLocked replaces prior entries for table in
// f.supersededTables[pfx] with count copies of table after a partial apply in
// replaceOwnedRoute. Caller MUST hold f.mu.
func (f *fibKernel) recordSupersededTableLocked(pfx string, table uint32, count int) {
	tables := slices.DeleteFunc(slices.Clone(f.supersededTables[pfx]), func(t uint32) bool { return t == table })
	for range count {
		tables = append(tables, table)
	}
	if len(tables) == 0 {
		delete(f.supersededTables, pfx)
		return
	}
	f.supersededTables[pfx] = tables
}

// appendSupersededTableLocked records a previous table whose delete failed
// after a table move installed the route in its new table. Caller MUST hold
// f.mu.
func (f *fibKernel) appendSupersededTableLocked(pfx string, table uint32) {
	f.supersededTables[pfx] = append(f.supersededTables[pfx], table)
}

// forgetSupersededTableLocked drops every superseded listing for pfx in table
// after a clean replace in that table removed all superseded Ze routes there.
// Caller MUST hold f.mu.
func (f *fibKernel) forgetSupersededTableLocked(pfx string, table uint32) {
	tables, listed := f.supersededTables[pfx]
	if !listed {
		return
	}
	tables = slices.DeleteFunc(slices.Clone(tables), func(t uint32) bool { return t == table })
	if len(tables) == 0 {
		delete(f.supersededTables, pfx)
		return
	}
	f.supersededTables[pfx] = tables
}

// cleanupOtherSupersededTablesLocked deletes every entry in
// f.supersededTables[pfx] outside currentTable, retaining only failed deletes
// and any entries in currentTable. Caller MUST hold f.mu.
func (f *fibKernel) cleanupOtherSupersededTablesLocked(pfx string, currentTable uint32, rb richRouteBackend) error {
	tables := f.supersededTables[pfx]
	if len(tables) == 0 {
		return nil
	}
	var errs error
	var remaining []uint32
	for _, table := range tables {
		if table == currentTable {
			remaining = append(remaining, table)
			continue
		}
		if _, err := f.delListedLocked(pfx, table, rb); err != nil {
			errs = errors.Join(errs, err)
			remaining = append(remaining, table)
		}
	}
	if len(remaining) == 0 {
		delete(f.supersededTables, pfx)
	} else {
		f.supersededTables[pfx] = remaining
	}
	return errs
}

// cleanupAllSupersededTablesLocked deletes every entry in
// f.supersededTables[pfx], retaining only failed deletes. Caller MUST hold
// f.mu.
func (f *fibKernel) cleanupAllSupersededTablesLocked(pfx string, rb richRouteBackend) error {
	tables := f.supersededTables[pfx]
	if len(tables) == 0 {
		return nil
	}
	var errs error
	var remaining []uint32
	for _, table := range tables {
		if _, err := f.delListedLocked(pfx, table, rb); err != nil {
			errs = errors.Join(errs, err)
			remaining = append(remaining, table)
		}
	}
	if len(remaining) == 0 {
		delete(f.supersededTables, pfx)
	} else {
		f.supersededTables[pfx] = remaining
	}
	return errs
}

// forgetStaleTableLocked drops every listing of table from the stale tables
// recorded for pfx once an install took the slot: the replace removes each
// route Ze held there, and the installed route tracks the slot from now on.
// Caller MUST hold f.mu.
func (f *fibKernel) forgetStaleTableLocked(pfx string, table uint32) {
	tables, listed := f.staleTables[pfx]
	if !listed {
		return
	}
	tables = slices.DeleteFunc(slices.Clone(tables), func(t uint32) bool { return t == table })
	if len(tables) == 0 {
		delete(f.staleTables, pfx)
		return
	}
	f.staleTables[pfx] = tables
}

// forgetOneStaleRouteLocked drops one listing of table from the stale tables
// recorded for pfx, after one successful delete there. Caller MUST hold f.mu.
func (f *fibKernel) forgetOneStaleRouteLocked(pfx string, table uint32) {
	tables := f.staleTables[pfx]
	at := slices.Index(tables, table)
	if at < 0 {
		return
	}
	tables = slices.Delete(slices.Clone(tables), at, at+1)
	if len(tables) == 0 {
		delete(f.staleTables, pfx)
		return
	}
	f.staleTables[pfx] = tables
}

func (f *fibKernel) addChange(c *incomingChange, pfx string, rb richRouteBackend) error {
	if f.ownsSlotLocked(pfx, c.TableID) {
		return f.replaceChange(c, pfx, rb)
	}
	return f.addExclusive(c, pfx, rb)
}

// addExclusive creates a route without replacing a route already in the slot.
func (f *fibKernel) addExclusive(c *incomingChange, pfx string, rb richRouteBackend) error {
	if len(c.Labels) > 0 {
		if err := mplsfibevents.ValidateOutLabels(c.Labels); err != nil {
			return err
		}
	}
	if rb != nil && hasRichFields(c) {
		return rb.addRichRoute(changeToRichRoute(c))
	}
	if rb == nil && c.TableID != 0 {
		return fmt.Errorf("route %s in table %d: this backend installs main-table routes only", pfx, c.TableID)
	}
	return f.backend.addRoute(pfx, c.NextHop.String())
}

func (f *fibKernel) replaceChange(c *incomingChange, pfx string, rb richRouteBackend) error {
	// A producer's Update can follow a refused Add. Without our own installed
	// entry it is still an exclusive add, not permission to replace a foreign
	// route that caused the earlier refusal.
	if !f.ownsSlotLocked(pfx, c.TableID) {
		return f.addChange(c, pfx, rb)
	}
	if len(c.Labels) > 0 {
		if err := mplsfibevents.ValidateOutLabels(c.Labels); err != nil {
			return err
		}
	}
	if rb != nil && hasRichFields(c) {
		return rb.replaceRichRoute(changeToRichRoute(c))
	}
	if rb == nil && c.TableID != 0 {
		return fmt.Errorf("route %s in table %d: this backend replaces main-table routes only", pfx, c.TableID)
	}
	return f.backend.replaceRoute(pfx, c.NextHop.String())
}

func (f *fibKernel) delChange(c *incomingChange, pfx string, rb richRouteBackend) error {
	if rb != nil {
		_, err := rb.delRichRoute(c.Prefix, c.TableID)
		return err
	}
	if c.TableID != 0 {
		return fmt.Errorf("route %s in table %d: this backend removes main-table routes only", pfx, c.TableID)
	}
	_, err := f.backend.delRoute(pfx)
	return err
}

// raiseSyncFailure raises fib-sync-failure in both the error ring (for
// operator history) and the active warning set (for health probe degradation
// that clears once the prefix installs or withdraws cleanly).
func (f *fibKernel) raiseSyncFailure(op, pfx, msg string) {
	report.RaiseError(reportSourceFIB, reportCodeFIBSyncFailure, pfx, msg,
		map[string]any{keyOperation: op, keyPrefix: pfx})
	report.RaiseWarning(reportSourceFIB, reportCodeFIBSyncFailure, pfx, msg,
		map[string]any{keyOperation: op, keyPrefix: pfx})
}

// markForwardingMutatedLocked advances the forwarding epoch for pfx so an
// in-flight kernel dump skips entries modified after the dump started. Caller
// MUST hold f.mu.
func (f *fibKernel) markForwardingMutatedLocked(pfx string) {
	f.routeEpoch++
	f.forwardingEpoch[pfx] = f.routeEpoch
}

// recordInstalledLocked updates fibKernel's ownership state and gauges after a
// route has been installed in the kernel. countOperation is true only when the
// install or replace completed without a partial-apply error. Caller MUST hold
// f.mu.
func (f *fibKernel) recordInstalledLocked(pfx string, c *incomingChange, isReplace, countOperation bool) {
	f.installed[pfx] = c.NextHop.String()
	f.forwarding[pfx] = cloneForwardingChange(c)
	f.markForwardingMutatedLocked(pfx)
	f.forgetStaleTableLocked(pfx, c.TableID)
	delete(f.retained, pfx)
	f.trackBackupLocked(pfx, c)
	wasMPLS := f.mplsInstalled[pfx]
	if len(c.Labels) > 0 {
		f.mplsInstalled[pfx] = true
	} else if isReplace {
		delete(f.mplsInstalled, pfx)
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

// cleanupAfterInstallLocked removes superseded routes in tables other than
// currentTable and, when the prefix moved tables, deletes the previous table's
// route (retaining it in supersededTables if the delete fails). Caller MUST
// hold f.mu.
func (f *fibKernel) cleanupAfterInstallLocked(pfx string, currentTable uint32, movedTable bool, prevTable uint32, rb richRouteBackend) error {
	errs := f.cleanupOtherSupersededTablesLocked(pfx, currentTable, rb)
	if movedTable {
		if _, err := f.delListedLocked(pfx, prevTable, rb); err != nil {
			f.appendSupersededTableLocked(pfx, prevTable)
			errs = errors.Join(errs, fmt.Errorf("remove route %s from previous table %d: %w", pfx, prevTable, err))
		}
	}
	return errs
}

// programRouteLocked executes an install or replace change using make-before-break
// ordering across table moves and preserves ownership on partial apply
// (*supersededDeleteError). Caller MUST hold f.mu.
func (f *fibKernel) programRouteLocked(c *incomingChange, pfx string, replayID uint64, isReplace bool, rb richRouteBackend) (string, error) {
	op := opAdd
	if isReplace {
		op = opReplace
	}
	prevFwd, hadPrevFwd := f.forwarding[pfx]
	_, wasInstalled := f.installed[pfx]
	movedTable := wasInstalled && hadPrevFwd && prevFwd.TableID != c.TableID

	var err error
	if isReplace {
		err = f.replaceChange(c, pfx, rb)
	} else {
		handled := false
		if replayID > 0 {
			handled, err = f.tryReplay(c, pfx)
		}
		if !handled {
			err = f.addChange(c, pfx, rb)
		}
	}

	if err != nil {
		partial, isPartial := errors.AsType[*supersededDeleteError](err)
		if !isPartial {
			return op, err
		}
		f.recordInstalledLocked(pfx, c, isReplace, false)
		f.recordSupersededTableLocked(pfx, partial.table, partial.count)
		if cleanupErr := f.cleanupAfterInstallLocked(pfx, c.TableID, movedTable, prevFwd.TableID, rb); cleanupErr != nil {
			err = errors.Join(err, cleanupErr)
		}
		return op, err
	}

	f.recordInstalledLocked(pfx, c, isReplace, true)
	f.forgetSupersededTableLocked(pfx, c.TableID)
	if cleanupErr := f.cleanupAfterInstallLocked(pfx, c.TableID, movedTable, prevFwd.TableID, rb); cleanupErr != nil {
		return "delete", cleanupErr
	}
	return op, nil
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
	var failedInBatch map[string]bool

	for i := range batch.Changes {
		if f.stopped.Load() {
			return
		}
		// A copy, because the batch is the event's payload: other subscribers
		// read it too. Its table takes the form every comparison below uses.
		// sysrib publishes the main table as 0 or 254, and startupSweep lists
		// it as 0, so a change naming 254 would not own its own retained route
		// (ownsSlotLocked) and its exclusive add would meet EEXIST.
		change := batch.Changes[i]
		change.TableID = forwardingTable(change.TableID)
		c := &change
		if !c.Prefix.IsValid() {
			logger().Warn("fib-kernel: skipping change with empty prefix")
			continue
		}
		pfx := c.Prefix.String()
		switch c.Action.Verb() {
		case routeaction.VerbInstall, routeaction.VerbReplace:
			isReplace := c.Action.Verb() == routeaction.VerbReplace
			op, err := f.programRouteLocked(c, pfx, batch.ReplayID, isReplace, rb)
			if err != nil {
				logger().Error("fib-kernel: "+op+" route failed", "prefix", c.Prefix, "error", err, "code", reportCodeFIBSyncFailure)
				if m := fibMetricsPtr.Load(); m != nil {
					m.errors.With(op).Inc()
				}
				f.raiseSyncFailure(op, pfx, "FIB "+op+" failed: "+err.Error())
				f.trackPendingChangeLocked(pfx, c, now)
				if failedInBatch == nil {
					failedInBatch = make(map[string]bool)
				}
				failedInBatch[pfx] = true
				continue
			}
			delete(f.pending, pfx)
			delete(f.pendingChanges, pfx)
			report.ClearWarning(reportSourceFIB, reportCodeFIBSyncFailure, pfx)
			batchProgress = true
		case routeaction.VerbRemove:
			// Withdraw cancels any parked install/replace retry immediately so
			// a withdrawn prefix is never resurrected by retry.
			delete(f.pendingChanges, pfx)
			if err := f.delChange(c, pfx, rb); err != nil {
				// Keep ownership for cleanup, but do not reinstall a withdrawn route.
				if previous, known := f.forwarding[pfx]; known {
					previous.Action = c.Action
					f.forwarding[pfx] = previous
					f.markForwardingMutatedLocked(pfx)
				}
				logger().Error("fib-kernel: del route failed", "prefix", c.Prefix, "error", err, "code", reportCodeFIBSyncFailure)
				if m := fibMetricsPtr.Load(); m != nil {
					m.errors.With("delete").Inc()
				}
				f.raiseSyncFailure("delete", pfx, "FIB delete failed: "+err.Error())
				continue
			}
			delete(f.installed, pfx)
			delete(f.forwarding, pfx)
			delete(f.forwardingEpoch, pfx)
			delete(f.retained, pfx)
			delete(f.pending, pfx)
			delete(f.backups, pfx)
			// One delete removes one route, so it accounts for one stale
			// listing in that table: a crashed replace can have left two
			// there, and the second is still the sweep's to remove.
			f.forgetOneStaleRouteLocked(pfx, c.TableID)
			wasMPLS := f.mplsInstalled[pfx]
			delete(f.mplsInstalled, pfx)
			if m := fibMetricsPtr.Load(); m != nil {
				m.routeRemovals.Inc()
				m.routesInstalled.Set(float64(len(f.installed)))
				if wasMPLS {
					m.mplsRoutesInstalled.Set(float64(f.mplsCountLocked()))
				}
			}
			if supErr := f.cleanupAllSupersededTablesLocked(pfx, rb); supErr != nil {
				logger().Error("fib-kernel: del superseded route failed", "prefix", c.Prefix, "error", supErr, "code", reportCodeFIBSyncFailure)
				if m := fibMetricsPtr.Load(); m != nil {
					m.errors.With("delete").Inc()
				}
				f.raiseSyncFailure("delete", pfx, "FIB delete failed: "+supErr.Error())
				continue
			}
			report.ClearWarning(reportSourceFIB, reportCodeFIBSyncFailure, pfx)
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
}

// trackPendingLocked records a failed route's first-failure time.
// Only sets the timestamp on the first failure; subsequent failures
// for the same prefix preserve the original time.
func (f *fibKernel) trackPendingLocked(pfx string, now time.Time) {
	if _, exists := f.pending[pfx]; !exists {
		if len(f.pending) >= maxPendingEntries {
			return
		}
		f.pending[pfx] = now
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
// the count and the first prefix, never one line per route.
func (f *fibKernel) flushRoutes() {
	f.mu.Lock()
	defer f.mu.Unlock()

	rb := f.asRichBackend()
	owned := make(map[string]struct{}, len(f.installed)+len(f.retained)+len(f.staleTables)+len(f.supersededTables))
	failed := 0
	var firstFailure string
	var firstErr error
	for prefix := range f.installed {
		owned[prefix] = struct{}{}
	}
	for prefix := range f.retained {
		owned[prefix] = struct{}{}
	}
	// A table the sweep was refused in stays listed for its prefix whatever
	// happened to the prefix since: a protocol may have installed it in
	// another table and withdrawn it again, which leaves it in neither map
	// above while the refused route is still in the kernel.
	for prefix := range f.staleTables {
		owned[prefix] = struct{}{}
	}
	for prefix := range f.supersededTables {
		owned[prefix] = struct{}{}
	}
	for prefix := range owned {
		if err := f.flushOneLocked(prefix, rb); err != nil {
			failed++
			if firstErr == nil {
				firstFailure, firstErr = prefix, err
			}
		}
	}
	residue, residueFirst, listErr := f.flushResidueLocked(owned)
	mplsOut := f.flushMPLSLocked()
	f.reportFlushLocked(len(owned), failed, firstFailure, firstErr, residue, residueFirst, listErr, mplsOut)

	for prefix := range f.pending {
		report.ClearWarning(reportSourceFIB, reportCodeFIBSyncFailure, prefix)
	}
	for prefix := range f.pendingChanges {
		report.ClearWarning(reportSourceFIB, reportCodeFIBSyncFailure, prefix)
	}
	report.ClearWarning(reportSourceFIB, reportCodeFIBProgrammingLag, "pending")

	f.installed = make(map[string]string)
	clear(f.forwarding)
	clear(f.forwardingEpoch)
	clear(f.retained)
	clear(f.staleTables)
	clear(f.supersededTables)
	clear(f.mplsInstalled)
	clear(f.pending)
	clear(f.pendingChanges)
	clear(f.backups)
	f.reportBackupsLocked()

	if m := fibMetricsPtr.Load(); m != nil {
		m.routesInstalled.Set(0)
		m.mplsRoutesInstalled.Set(float64(f.mplsCountLocked()))
	}
}

// flushOneLocked removes one owned prefix. An installed route carries the
// description it was programmed from, so the delete names its table. A route
// a previous run left is removed from every table still recorded for it (all
// the listed ones before the sweep, the refused ones after), apart from the
// one the installed route now holds. Superseded routes are removed from every
// recorded table without skipping change.TableID because they are additional
// Ze routes at other priorities or previous tables. Caller MUST hold f.mu.
func (f *fibKernel) flushOneLocked(prefix string, rb richRouteBackend) error {
	change, described := f.forwarding[prefix]
	var errs error
	if described {
		errs = f.delChange(&change, prefix, rb)
	}
	tables, listed := f.staleTables[prefix]
	superseded, hasSuperseded := f.supersededTables[prefix]
	if !described && !listed && !hasSuperseded {
		_, err := f.backend.delRoute(prefix)
		return err
	}
	for _, table := range tables {
		if described && table == change.TableID {
			continue
		}
		_, err := f.delListedLocked(prefix, table, rb)
		errs = errors.Join(errs, err)
	}
	for _, table := range superseded {
		_, err := f.delListedLocked(prefix, table, rb)
		errs = errors.Join(errs, err)
	}
	return errs
}

// delListedLocked removes Ze's route for prefix from the table a kernel
// listing found it in (0 for main) and reports whether the backend actually
// removed a route. A backend without the rich interface can name no table, so
// it removes main-table routes only and refuses the rest rather than reporting
// a delete it did not make. Caller MUST hold f.mu.
func (f *fibKernel) delListedLocked(prefix string, table uint32, rb richRouteBackend) (bool, error) {
	if rb != nil {
		parsed, err := netip.ParsePrefix(prefix)
		if err != nil {
			return false, fmt.Errorf("listed route %q: %w", prefix, err)
		}
		return rb.delRichRoute(parsed, table)
	}
	if table != 0 {
		return false, fmt.Errorf("route %s in table %d: this backend removes main-table routes only", prefix, table)
	}
	return f.backend.delRoute(prefix)
}

// flushResidueLocked lists the Ze routes the kernel still holds after a flush
// and counts those among the prefixes the flush removed. A delete the kernel
// acknowledged, or answered ESRCH, proves nothing by itself: a key that misses
// the installed route reads the same as a route that is gone. The listing is
// the kernel's own answer. Caller MUST hold f.mu.
//
// The listing covers every table (listZeRoutes), so a route left in a named
// table counts, and the first residue carries the table it was listed in.
func (f *fibKernel) flushResidueLocked(owned map[string]struct{}) (int, installedRoute, error) {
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
		if _, flushed := owned[r.prefix]; !flushed {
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
		detail["first-error"] = firstErr.Error()
	}
	fix := flushFix
	if mplsOut.hasIssues() {
		detail[keyMPLSOwned] = mplsOut.owned
		detail[keyMPLSFailed] = mplsOut.failed
		detail[keyMPLSUnattributed] = len(mplsOut.unattributed)
		detail[keyMPLSFirstLabel] = mplsOut.firstLeftoverLabel()
		if mplsOut.firstErr != nil && firstErr == nil {
			detail["first-error"] = mplsOut.firstErr.Error()
		}
	}
	if listErr != nil {
		detail["list-error"] = listErr.Error()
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
			"owned", owned, "failed", failed, "first-failure", firstFailure, "first-error", firstErr,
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
			"first-error", mplsOut.firstErr, "fix", mplsFix, "code", reportCodeFIBFlushIncomplete)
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
		"residue", residue, "first-failure", firstFailure, "first-error", firstErr,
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
func (f *fibKernel) startupSweep() map[string]string {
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
			sweepFix, map[string]any{keyOperation: "list", "list-error": err.Error()})
		f.startupMPLSSweep()
		return nil
	}

	stale := make(map[string]string, len(routes))
	f.mu.Lock()
	for _, r := range routes {
		stale[r.prefix] = r.nextHop
		f.retained[r.prefix] = true
		// The listing covers every table, and one prefix can hold a Ze route
		// in several; the sweep and the flush remove each from its own table.
		f.staleTables[r.prefix] = append(f.staleTables[r.prefix], r.table)
	}
	f.mu.Unlock()

	f.startupMPLSSweep()

	logger().Info("fib-kernel: startup sweep", "stale-routes", len(stale))
	return stale
}

// sweepPrefixLocked removes the stale routes startup listed for prefix, each
// from the table it was listed in, and answers how many it removed.
// sysrib refreshed a route only in the table its current change names, so a
// route Ze installed this run keeps that table and a previous run's route in
// any other table is still stale. startupSweep records a table for every
// route it lists, and only an install that takes the table or a withdraw that
// deletes a route there drops one, so a prefix with no table recorded has
// nothing stale left and the sweep deletes nothing for it. A table whose delete the kernel
// refused stays recorded for the prefix: the route is still Ze's to remove,
// and flushRoutes tries it again at stop. Caller MUST hold f.mu.
func (f *fibKernel) sweepPrefixLocked(prefix string, rb richRouteBackend) (int, error) {
	tables := f.staleTables[prefix]
	delete(f.staleTables, prefix)
	if len(tables) == 0 {
		return 0, nil
	}
	_, installed := f.installed[prefix]
	current := f.forwarding[prefix]
	swept := 0
	var errs error
	var refused []uint32
	for _, table := range tables {
		if installed && table == current.TableID {
			continue
		}
		removed, err := f.delListedLocked(prefix, table, rb)
		if err != nil {
			errs = errors.Join(errs, err)
			refused = append(refused, table)
			continue
		}
		if removed {
			swept++
		}
	}
	if len(refused) > 0 {
		f.staleTables[prefix] = refused
	}
	return swept, errs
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

// sweepStale removes routes that are still stale (not refreshed by sysrib).
// Uses write lock to keep f.installed consistent with kernel state.
// Raises a fib-orphan warning if any orphan routes are swept (AC-13), and one
// doctor-fib-sweep-incomplete error when a delete failed: that route is still
// in the kernel, forwarding with no RIB entry behind it.
func (f *fibKernel) sweepStale(stale map[string]string) {
	f.mu.Lock()
	defer f.mu.Unlock()

	rb := f.asRichBackend()
	orphanCount := 0
	failed := 0
	firstFailure := ""
	var firstErr error
	for prefix := range stale {
		swept, err := f.sweepPrefixLocked(prefix, rb)
		orphanCount += swept
		if err != nil {
			failed++
			if firstErr == nil || prefix < firstFailure {
				firstFailure, firstErr = prefix, err
			}
			logger().Warn("fib-kernel: sweep del failed", "prefix", prefix, "error", err,
				"fix", sweepFix, "code", reportCodeFIBSweepIncomplete)
		}
		if _, refreshed := f.installed[prefix]; refreshed {
			continue // Route was refreshed by sysrib.
		}
		// No protocol refreshed the prefix, so Ze holds no forwarding state
		// for it. A route the kernel refused to delete is still there: it
		// stays retained, so the stop flush owns it and tries again.
		delete(f.installed, prefix)
		delete(f.forwarding, prefix)
		delete(f.forwardingEpoch, prefix)
		delete(f.backups, prefix)
		if err != nil {
			f.retained[prefix] = true
			continue
		}
		delete(f.retained, prefix)
	}
	f.reportBackupsLocked()

	if failed > 0 {
		report.RaiseErrorFix(reportSourceFIB, reportCodeFIBSweepIncomplete, "sweep",
			report.FitMessage("FIB startup sweep left stale Ze routes in the kernel, which keep forwarding with no route behind them: "+
				strconv.Itoa(failed)+" of "+strconv.Itoa(len(stale))+" stale prefixes could not be deleted, first "+
				firstFailure+": "+firstErr.Error()),
			sweepFix, map[string]any{keyOperation: "sweep", "stale": len(stale), keyFailed: failed,
				"first-failure": firstFailure, "first-error": firstErr.Error()})
	}

	if orphanCount > 0 {
		report.RaiseWarning(reportSourceFIB, reportCodeFIBOrphan, "sweep",
			strconv.Itoa(orphanCount)+" orphan routes removed from FIB (no RIB entry)",
			map[string]any{"orphan_count": orphanCount})
	} else {
		report.ClearWarning(reportSourceFIB, reportCodeFIBOrphan, "sweep")
	}

	if m := fibMetricsPtr.Load(); m != nil {
		m.routesInstalled.Set(float64(len(f.installed)))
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

	if flushOnStop {
		f.flushRoutes()
	} else {
		f.flushDirtyLabelOwnerBuckets()
	}
	logger().Info("fib-kernel: stopped")
}

// waitAndSweepStale coordinates post-restart stale-route removal with BGP
// deferred route selection (RFC 4724 Section 4.1).
//
// RFC 4724 Section 4.1: "After the BGP speaker performs route selection, the
// forwarding state of the speaker MUST be updated and any previously marked
// stale information MUST be removed."
//
// If BGP signals SelectionDeferred with a MaxDelay longer than fallbackDelay,
// the fallback safety-net timer is extended past MaxDelay so preserved
// forwarding entries are not deleted before BGP completes route selection. As
// soon as BGP emits SelectionComplete, sweepStale runs immediately. When no
// BGP deferral is active, fallbackDelay (cfg.SweepDelay) triggers the sweep.
func (f *fibKernel) waitAndSweepStale(ctx context.Context, stale map[string]string, fallbackDelay time.Duration, ready chan<- struct{}) {
	eb := getEventBus()
	deferredCh := make(chan time.Duration, 1)
	completeCh := make(chan struct{}, 1)

	if eb != nil {
		unsubDef := ribevents.SelectionDeferred.Subscribe(eb, func(ev *ribevents.SelectionDeferredEvent) {
			if ev == nil {
				return
			}
			select {
			case deferredCh <- ev.MaxDelay:
			default:
			}
		})
		defer unsubDef()

		unsubDone := ribevents.SelectionComplete.Subscribe(eb, func(_ *ribevents.SelectionCompleteEvent) {
			select {
			case completeCh <- struct{}{}:
			default:
			}
		})
		defer unsubDone()
	}

	// Check whether bgp-rib already armed RFC 4724 Section 4.1 selection deferral
	// during Stage 2 (OnConfigure) before fib-kernel subscribed at Stage 5
	// (OnStarted). Reading after Subscribe guarantees we either observe the
	// active deferral here or receive SelectionComplete on completeCh.
	initialDelay := fallbackDelay
	if active := ribevents.ActiveSelectionDeferral(); active > 0 {
		if extended := active + fallbackDelay; extended > initialDelay {
			initialDelay = extended
		}
	}

	if ready != nil {
		close(ready)
	}

	timer := time.NewTimer(initialDelay)
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case maxDelay := <-deferredCh:
			extended := maxDelay + fallbackDelay
			if extended > fallbackDelay {
				if !timer.Stop() {
					select {
					case <-timer.C:
					default:
					}
				}
				timer.Reset(extended)
			}
		case <-completeCh:
			f.sweepStale(stale)
			f.emitPostSweepLabelReplay(eb)
			return
		case <-timer.C:
			f.sweepStale(stale)
			f.emitPostSweepLabelReplay(eb)
			return
		}
	}
}
