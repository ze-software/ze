// Design: docs/architecture/vrrp/vrrp-first-hop-redundancy.md -- VRRP dataplane backend registration seam
// Related: register.go -- dispatches verify, configure, apply, and commands through backendHost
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
type Driver interface {
	Apply(specs []GroupSpec) error
	Stop()
	Snapshots() []InstanceView
	Statistics() []StatisticsView
	ClearStatistics() int
}

// BackendDeps carries the plugin-owned logger, metrics, and event-bus hooks
// that a registered VRRP driver uses to report state transitions identically to
// the kernel engine.
type BackendDeps struct {
	Logger             func() *slog.Logger
	RecordTransition   func(GroupSpec, fsm.State)
	ClearMetrics       func(GroupSpec)
	PublishStateChange func(GroupSpec, fsm.State, fsm.State, string)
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

// apply transitions to backend (tearing down the previous backend on a switch)
// and applies specs to the active backend.
func (h *backendHost) apply(backend string, specs []GroupSpec) error {
	if backend == "" {
		backend = BackendKernel
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	if backend == BackendKernel {
		if h.activeDriver != nil {
			h.activeDriver.Stop()
			h.activeDriver = nil
		}
		h.activeBackend = BackendKernel
		if h.publishLive {
			liveEngine.Store(h.eng)
		}
		h.eng.apply(specs)
		return nil
	}

	if h.activeBackend == BackendKernel {
		h.eng.stopAll()
		if h.publishLive {
			liveEngine.CompareAndSwap(h.eng, nil)
		}
	}

	if h.activeDriver != nil {
		if h.activeBackend != backend {
			h.activeDriver.Stop()
			h.activeDriver = nil
		}
	}

	// Keep the plugin inert on non-kernel backends when no VRRP groups are
	// configured and no driver is running (avoids loading or connecting to a
	// VPP plugin that the configuration does not request).
	if len(specs) == 0 {
		h.activeBackend = backend
		if h.activeDriver != nil {
			return h.activeDriver.Apply(specs)
		}
		return nil
	}

	if h.activeDriver == nil {
		entry, ok := lookupBackend(backend)
		if !ok {
			return unregisteredBackendError(backend)
		}
		drv, err := entry.factory(h.deps)
		if err != nil {
			return err
		}
		h.activeDriver = drv
	}
	h.activeBackend = backend
	return h.activeDriver.Apply(specs)
}

// stop tears down whichever backend is active.
func (h *backendHost) stop() {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.activeDriver != nil {
		h.activeDriver.Stop()
		h.activeDriver = nil
	}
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
