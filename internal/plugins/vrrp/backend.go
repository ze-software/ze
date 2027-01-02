// Design: docs/architecture/vrrp/vrrp-first-hop-redundancy.md -- VRRP dataplane backend registration seam
// Related: groupkeeper.go -- decides when applyGroups runs, and keeps its answers
// Related: register.go -- dispatches commands through backendHost
// Related: groups.go -- GroupSpec and shared cross-leaf validation

package vrrp

import (
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"sync"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/plugins/vrrp/fsm"
)

// Backend names matching the `interface backend` YANG selector leaf.
const (
	BackendKernel = "kernel"
	BackendVPP    = "vpp"
)

// VerifierFn validates VRRP groups for a non-kernel data-plane backend.
// Implementations MUST be pure, side-effect free, and safe for concurrent use.
type VerifierFn func(specs []GroupSpec) error

// Driver runs VRRP virtual routers on a registered non-kernel data-plane
// backend. Implementations MUST be safe for concurrent use across Apply, Stop,
// and show/statistics reads.
//
// Apply judges each group alone and leaves a group that runs as specs says untouched. It
// MUST answer an *ApplyError when some groups failed and the others did not. Any other
// error refuses every group of specs.
type Driver interface {
	Apply(specs []GroupSpec) error
	Stop()
	Snapshots() []InstanceView
	Statistics() []StatisticsView
	ClearStatistics() int
}

// GroupFailure is one group and the reason why the dataplane does not have it as wanted.
type GroupFailure struct {
	Spec GroupSpec
	Err  error
}

// ApplyError is the answer of a Driver whose dataplane took some groups and not others.
// A group of the configuration that NotApplied does not name runs as the configuration
// says. The zero value names no failure; a Driver MUST return it through ErrorOrNil.
type ApplyError struct {
	// NotApplied holds groups of the configuration that do not run as it says.
	NotApplied []GroupFailure
	// NotRemoved holds groups that the configuration no longer has and that still run.
	NotRemoved []GroupFailure
	// Stray is the failure to remove a virtual router that no configured group explains.
	Stray error
}

// ErrorOrNil answers e when it holds a failure, and nil when every group is as wanted.
func (e *ApplyError) ErrorOrNil() error {
	if len(e.Unwrap()) == 0 {
		return nil
	}
	return e
}

func (e *ApplyError) Error() string { return errors.Join(e.Unwrap()...).Error() }

// Unwrap answers every failure, each with the name of its group.
func (e *ApplyError) Unwrap() []error {
	errs := make([]error, 0, len(e.NotApplied)+len(e.NotRemoved)+1)
	for i := range e.NotApplied {
		errs = append(errs, e.NotApplied[i].named())
	}
	if err := e.leftBehind(); err != nil {
		errs = append(errs, err)
	}
	return errs
}

// leftBehind answers what still runs without a place in the configuration, or nil.
func (e *ApplyError) leftBehind() error {
	errs := make([]error, 0, len(e.NotRemoved)+1)
	for i := range e.NotRemoved {
		errs = append(errs, e.NotRemoved[i].named())
	}
	return errors.Join(append(errs, e.Stray)...)
}

func (f *GroupFailure) named() error { return fmt.Errorf("%s: %w", f.Spec.Describe(), f.Err) }

// BackendDeps carries the plugin-owned logger, metrics, and event-bus hooks
// that a registered VRRP driver uses to report state transitions identically to
// the kernel engine.
type BackendDeps struct {
	Logger             func() *slog.Logger
	RecordTransition   func(GroupSpec, fsm.State)
	ClearMetrics       func(GroupSpec)
	PublishStateChange func(GroupSpec, fsm.State, fsm.State, string)
	// RetryGroups asks the plugin to apply the accepted groups again. A driver calls it
	// when a group did not come back after a restart of its dataplane, because no commit
	// asks then. It MUST NOT wait for an Apply.
	RetryGroups func()
}

// DriverFactory constructs a new Driver bound to deps.
type DriverFactory func(deps BackendDeps) (Driver, error)

type registeredBackend struct {
	verifier VerifierFn
	factory  DriverFactory
}

var (
	backendsMu         sync.RWMutex
	registeredBackends = make(map[string]registeredBackend)
)

// RegisterBackend registers a non-kernel VRRP backend under name.
// It rejects empty names, the built-in "kernel" name, nil factories, and
// duplicate registrations. Safe for concurrent use.
func RegisterBackend(name string, verifier VerifierFn, factory DriverFactory) error {
	if name == "" {
		return errors.New("vrrp: backend name is required")
	}
	if name == BackendKernel {
		return errors.New("vrrp: backend \"kernel\" is built in and cannot be replaced")
	}
	if factory == nil {
		return fmt.Errorf("vrrp: backend %q: driver factory is nil", name)
	}
	backendsMu.Lock()
	defer backendsMu.Unlock()
	if _, exists := registeredBackends[name]; exists {
		return fmt.Errorf("vrrp: backend %q is already registered", name)
	}
	registeredBackends[name] = registeredBackend{
		verifier: verifier,
		factory:  factory,
	}
	return nil
}

func lookupBackend(name string) (registeredBackend, bool) {
	backendsMu.RLock()
	defer backendsMu.RUnlock()
	entry, ok := registeredBackends[name]
	return entry, ok
}

// snapshotBackends saves the registered backend table and returns a restore
// function for unit tests that simulate builds without optional backends.
func snapshotBackends() func() {
	backendsMu.Lock()
	saved := make(map[string]registeredBackend, len(registeredBackends))
	maps.Copy(saved, registeredBackends)
	backendsMu.Unlock()
	return func() {
		backendsMu.Lock()
		registeredBackends = saved
		backendsMu.Unlock()
	}
}

// extractBackend reads `interface.backend` from sections, returning
// BackendKernel when the section or leaf is absent or empty.
func extractBackend(sections []configSection) string {
	for _, s := range sections {
		if s.Root != configRoot {
			continue
		}
		tree, err := sectionTree(s)
		if err != nil {
			// extractGroupSpecs runs on the same sections and returns the decode error.
			continue
		}
		raw, ok := tree["backend"]
		if !ok {
			continue
		}
		backend, ok := raw.(string)
		if !ok {
			continue
		}
		if backend != "" {
			return backend
		}
	}
	return BackendKernel
}

// validateForBackend validates specs against the registered verifier for
// backend. It returns nil when no groups are configured or when backend selects
// the built-in kernel engine. Any unregistered non-kernel backend fails closed.
func validateForBackend(backend string, specs []GroupSpec) error {
	// refuse-by-default: guards parseAndVerify -- a config with zero VRRP groups needs no backend driver
	if len(specs) == 0 {
		return nil
	}
	// refuse-by-default: guards parseAndVerify -- empty or kernel backend uses the built-in kernel engine
	if backend == "" {
		return nil
	}
	if backend == BackendKernel {
		return nil
	}
	entry, ok := lookupBackend(backend)
	if !ok {
		return unregisteredBackendError(backend)
	}
	if entry.verifier == nil {
		return nil
	}
	return entry.verifier(specs)
}

func unregisteredBackendError(backend string) error {
	if backend == BackendVPP {
		return opererr.New(
			"VRRP cannot run on interface backend vpp in this build",
			"this Ze binary was built without the ze_vpp build tag, so the VPP VRRP backend is not available",
			"set interface backend kernel",
		)
	}
	return opererr.New(
		"VRRP has no registered backend for interface backend "+backend,
		"VRRP requires a registered dataplane backend matching interface backend",
		"set interface backend kernel",
	)
}

// vrrpReader is the operational read/clear surface shared by the kernel engine
// and backendHost so show/clear handlers dispatch uniformly across backends.
type vrrpReader interface {
	snapshots() []InstanceView
	snapshotsForInterface(name string) []InstanceView
	statistics() []StatisticsView
	clearStatistics() int
}

// backendHost coordinates the built-in kernel engine and any active registered
// non-kernel Driver across config applies, backend switches, show commands, and
// shutdown. Safe for concurrent use.
type backendHost struct {
	// applyMu admits one applyGroups or stop at a time. It is held for as long as a
	// device or VPP takes to answer, so a reader MUST NOT take it.
	applyMu sync.Mutex

	// mu guards the fields below, and no call to a backend is made under it: show
	// commands answer while an apply waits.
	mu            sync.Mutex
	eng           *engine
	activeBackend string
	activeDriver  Driver
	deps          BackendDeps
	publishLive   bool
}

func newBackendHost(eng *engine, deps BackendDeps, publishLive bool) *backendHost {
	return &backendHost{
		eng:           eng,
		activeBackend: BackendKernel,
		deps:          deps,
		publishLive:   publishLive,
	}
}

// groupOutcome says what one pass did with one group.
type groupOutcome uint8

const (
	groupOutcomeUnspecified groupOutcome = iota
	groupRuns                            // The group runs as the configuration says.
	groupHasNoCard                       // Ze could not read the device of its interface.
	groupNotCreated                      // The group does not run.
	groupNotRebuilt                      // The card was replaced, and the group does not run.
	groupNotMoved                        // The group runs on the device it had before.
	groupRefused                         // The backend did not take the group.
	groupNotRemoved                      // The configuration no longer has the group, and it still runs.
)

// message is the log line for a group with this outcome.
func (o groupOutcome) message() string {
	switch o {
	case groupHasNoCard:
		return "vrrp: the device of this interface cannot be read, so the group does not start or stays where it runs; Ze tries again by itself"
	case groupNotCreated:
		return "vrrp: instance create failed; the group does not run, and Ze tries again by itself"
	case groupNotRebuilt:
		return "vrrp: the network card was replaced and the group could not start on the new one; Ze tries again by itself"
	case groupNotMoved:
		return "vrrp: the group could not move to the new device of its interface, and it stays where it runs; Ze tries again by itself"
	case groupRefused:
		return "vrrp: the dataplane did not take this group as the configuration says; Ze tries again by itself"
	case groupNotRemoved:
		return "vrrp: the dataplane did not remove this group, and it can still serve its address; Ze tries again by itself"
	case groupRuns:
		return "vrrp: the group runs"
	case groupOutcomeUnspecified:
		return "vrrp: the group has no answer yet"
	default:
		panic("BUG: vrrp: unknown group outcome")
	}
}

// groupResult answers for one group of the configuration. err is nil for groupRuns
// alone.
type groupResult struct {
	spec    GroupSpec
	outcome groupOutcome
	err     error
	// served is set when the group ran in this pass or in one before it, so the dataplane
	// can still have it. groupKeeper keeps it.
	served bool
}

// groupReport is the answer of one pass over the groups.
type groupReport struct {
	// groups holds a result for each group that the pass reached, and for each group
	// that the configuration removed and the backend still has.
	groups []groupResult
	// err is a failure of the whole pass: it ended early, the backend did not answer,
	// or a group that the configuration removed is still there.
	err error
	// stray is the part of err that belongs to no group: the backend could not remove a
	// virtual router that no configuration of this process explains.
	stray error
	// unjudged is set when the backend answered err for the set, so nobody knows whether a
	// group that the configuration removed still runs.
	unjudged bool
}

// refuseGroups is the report of a backend that took none of specs.
func refuseGroups(specs []GroupSpec, err error) groupReport {
	report := groupReport{groups: make([]groupResult, len(specs)), err: err}
	for i := range specs {
		report.groups[i] = groupResult{spec: specs[i], outcome: groupRefused, err: err}
	}
	return report
}

// driverReport turns the answer of a Driver to specs into a result for each group.
func driverReport(specs []GroupSpec, err error) groupReport {
	partial, judged := errors.AsType[*ApplyError](err)
	if err != nil {
		if !judged {
			report := refuseGroups(specs, err)
			report.unjudged = true
			return report
		}
	}
	report := groupReport{groups: make([]groupResult, len(specs))}
	for i := range specs {
		report.groups[i] = groupResult{spec: specs[i], outcome: groupRuns}
	}
	if !judged {
		return report
	}
	failures := make(map[string]error, len(partial.NotApplied))
	for i := range partial.NotApplied {
		failures[partial.NotApplied[i].Spec.Key()] = partial.NotApplied[i].Err
	}
	for i := range report.groups {
		if failure, failed := failures[report.groups[i].spec.Key()]; failed {
			report.groups[i].outcome, report.groups[i].err = groupRefused, failure
		}
	}
	for i := range partial.NotRemoved {
		left := &partial.NotRemoved[i]
		report.groups = append(report.groups, groupResult{spec: left.Spec, outcome: groupNotRemoved, err: left.Err})
	}
	report.err, report.stray = partial.leftBehind(), partial.Stray
	return report
}

// applyGroups transitions to backend (tearing down the previous backend on a switch)
// and applies specs to the active backend. The report answers for each group alone.
func (h *backendHost) applyGroups(backend string, specs []GroupSpec) groupReport {
	if backend == "" {
		backend = BackendKernel
	}

	h.applyMu.Lock()
	defer h.applyMu.Unlock()

	if backend == BackendKernel {
		h.replaceDriver(nil, BackendKernel)
		if h.publishLive {
			liveEngine.Store(h.eng)
		}
		return h.eng.apply(specs)
	}

	driver, active := h.active()
	if active == BackendKernel {
		h.eng.stopAll()
		if h.publishLive {
			liveEngine.CompareAndSwap(h.eng, nil)
		}
	}
	if active != backend {
		driver = nil
		h.replaceDriver(nil, backend)
	}

	if driver == nil {
		// Keep the plugin inert on non-kernel backends when no VRRP groups are
		// configured and no driver is running (avoids loading or connecting to a
		// VPP plugin that the configuration does not request).
		if len(specs) == 0 {
			return groupReport{}
		}
		entry, ok := lookupBackend(backend)
		if !ok {
			return refuseGroups(specs, unregisteredBackendError(backend))
		}
		created, err := entry.factory(h.deps)
		if err != nil {
			return refuseGroups(specs, err)
		}
		driver = created
		h.replaceDriver(driver, backend)
	}

	return driverReport(specs, driver.Apply(specs))
}

// cardsMoved reports whether a group of specs belongs on another device than at the last
// applyGroups. A Driver finds its interfaces in each Apply, so the answer is false for it.
func (h *backendHost) cardsMoved(backend string, specs []GroupSpec) bool {
	return !usesDriver(backend) && h.eng.cardsMoved(specs)
}

// usesDriver reports whether a registered Driver runs the groups of backend.
func usesDriver(backend string) bool {
	return backend != "" && backend != BackendKernel
}

// active answers the driver and the backend in use. The driver is nil on the kernel.
func (h *backendHost) active() (Driver, string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.activeDriver, h.activeBackend
}

// replaceDriver makes next the active driver and stops the one before it. Callers MUST
// hold applyMu.
func (h *backendHost) replaceDriver(next Driver, backend string) {
	h.mu.Lock()
	last := h.activeDriver
	h.activeDriver = next
	h.activeBackend = backend
	h.mu.Unlock()
	if last != nil {
		last.Stop()
	}
}

// reassertRecipe writes the sysctl recipe of the running groups again. It never waits
// for applyGroups. A Driver has no such recipe, and the engine has no group then.
func (h *backendHost) reassertRecipe() { h.eng.reassertRecipe() }

// stop tears down whichever backend is active.
func (h *backendHost) stop() {
	h.applyMu.Lock()
	defer h.applyMu.Unlock()

	_, active := h.active()
	h.replaceDriver(nil, active)
	if h.publishLive {
		liveEngine.CompareAndSwap(h.eng, nil)
	}
	h.eng.stopAll()
}

func (h *backendHost) snapshots() []InstanceView {
	h.mu.Lock()
	drv := h.activeDriver
	h.mu.Unlock()
	if drv != nil {
		views := drv.Snapshots()
		sortViews(views)
		return views
	}
	return h.eng.snapshots()
}

func (h *backendHost) snapshotsForInterface(name string) []InstanceView {
	all := h.snapshots()
	out := make([]InstanceView, 0, len(all))
	for i := range all {
		if all[i].Interface == name {
			out = append(out, all[i])
		}
	}
	return out
}

func (h *backendHost) statistics() []StatisticsView {
	h.mu.Lock()
	drv := h.activeDriver
	h.mu.Unlock()
	if drv != nil {
		stats := drv.Statistics()
		sortStats(stats)
		return stats
	}
	return h.eng.statistics()
}

func (h *backendHost) clearStatistics() int {
	h.mu.Lock()
	drv := h.activeDriver
	h.mu.Unlock()
	if drv != nil {
		return drv.ClearStatistics()
	}
	return h.eng.clearStatistics()
}
