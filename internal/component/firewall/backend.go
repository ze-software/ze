// Design: docs/architecture/firewall/README.md -- Firewall backend abstraction
// Related: model.go -- Data model types consumed by Backend

package firewall

import (
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// MaxBackendDeadline is the largest per-operation deadline any backend may use
// to bound one dataplane round-trip.
//
// It lives on the contract because three places must agree and nothing else
// makes them: each backend clamps its own knob to this ceiling
// (ze.firewall.nft.netlink-timeout, ze.firewall.vpp.reply-timeout), and the
// apply-latency histogram's last finite bucket is derived from it. Three
// separate literals would let a backend be raised on its own, after which every
// max-deadline timeout lands in +Inf, indistinguishable from any other overrun
// and unreachable by a quantile, with nothing red to say so.
const MaxBackendDeadline = 60 * time.Second

// ErrKernelTimeout reports that a Backend.Apply bounded a dataplane round-trip
// that never answered. It is part of the Backend contract rather than any one
// backend's package so an owner can react to it without importing a backend.
//
// It means the dataplane ACCEPTED the request and went quiet. A dataplane that
// is absent (no netlink socket permission, VPP not running, a connect wait that ran
// out) MUST NOT be reported with this error: the reconcile failed for a
// different reason, with a different fix, and both consumers of this sentinel
// would draw the wrong conclusion from it.
//
// It exists because the caller's correct response differs from an ordinary
// apply failure: on a timeout the registry's desired state is already correct
// and only the kernel is behind, so re-applying cannot help and merely burns
// another full deadline. An owner that rolls back MUST NOT reconcile again
// after seeing this.
var ErrKernelTimeout = errors.New("firewall: kernel did not answer within the backend deadline")

// loggerPtr is the package-level logger, disabled by default.
// Updated by the component's register.go when the plugin starts.
var loggerPtr atomic.Pointer[slog.Logger]

func init() { //nolint:gochecknoinits // logger bootstrap only
	d := slogutil.DiscardLogger()
	loggerPtr.Store(d)
}

// Logger returns the firewall component's logger, never nil. A backend logs
// through it, so a kernel-side decision the backend takes on its own appears
// under the same `ze.log.firewall` switch as the component's lines.
func Logger() *slog.Logger { return loggerPtr.Load() }

// Backend defines the operations that a firewall management backend must
// implement. The firewall component dispatches all kernel-specific work
// through this interface. Implementations are registered via RegisterBackend
// and selected by the "backend" config leaf (default: "kernel").
//
// Apply receives the full desired state. The backend reconciles against the
// kernel: create new ze_* tables, replace changed ones, delete owned orphans.
// Non-ze_* tables MUST NOT be touched.
//
// Caller MUST call CloseBackend when done.
type Backend interface {
	// Apply receives full desired state and reconciles against kernel.
	// Only ze_* tables are touched. Non-ze_* tables are never modified.
	//
	// Single-writer contract: the registry serializes Apply behind reconcileMu
	// (registry.go, ApplyAll), so an implementation is NEVER called
	// concurrently. It may therefore keep un-synchronized per-backend state
	// (e.g. an applied-tables map) without its own mutex. Do NOT rely on being
	// called from a single goroutine identity -- rely only on the guarantee
	// that no two Apply calls overlap.
	//
	// Apply MUST NOT block indefinitely. Because reconcileMu is the outermost
	// firewall lock and is held for the whole reconcile, a kernel or netlink round-trip
	// that never returns would hold reconcileMu forever and stall
	// every firewall owner -- and any command handler that also needs a lock
	// the calling plugin holds across ApplyAll. Bound every kernel call with a
	// deadline and surface a timeout as an error rather than blocking.
	Apply(desired []Table) error

	// ListTables returns current ze_* tables from the kernel. For CLI show.
	ListTables() ([]Table, error)

	// GetCounters returns per-term packet/byte counter values. For CLI show counters.
	GetCounters(tableName string) ([]ChainCounters, error)

	// Close releases resources held by the backend.
	Close() error
}

// Verifier is a stateless pre-apply check specific to a backend. It runs during
// OnConfigVerify to reject an operator commit before loading the backend, and
// during ApplyAll over the merged tables from every owner before programming.
// Verifiers are optional: without one, the backend's Apply must reject any
// unsupported desired state itself.
//
// This exists alongside the schema-level ze:backend YANG gate because
// the gate annotates LEAVES (a single type), not individual expression
// types. Rejecting "MatchConnMark but accepting MatchSourceAddress"
// under the vpp backend requires per-expression logic, which lives in
// a Verifier.
type Verifier func(desired []Table) error

// backendsMu protects the backends map, activeBackend, and verifiers.
// Lock order: backendsMu sits UNDER reconcileMu (registry.go) -- ApplyAll holds
// reconcileMu across its backendsMu section -- and is never held across a
// backend kernel call (ApplyAll releases it before b.Apply). It nests below no
// other firewall lock.
var backendsMu sync.Mutex

// backends maps backend names to factory functions. Populated by
// RegisterBackend calls in init() from backend packages.
var backends = map[string]func() (Backend, error){}

// verifiers maps backend names to verifier functions. Populated by
// RegisterVerifier calls in init(). Missing names mean "no extra checks".
var verifiers = map[string]Verifier{}

// activeBackend is the currently loaded backend. Set by LoadBackend
// during OnConfigure. Nil until a backend is loaded.
var activeBackend Backend

// RegisterVerifier registers an optional config-time and runtime verifier for a
// backend. Called from init() in backend packages that need to reject unsupported
// expression types before Apply runs. Duplicate registrations are rejected.
func RegisterVerifier(name string, v Verifier) error {
	backendsMu.Lock()
	defer backendsMu.Unlock()

	if _, exists := verifiers[name]; exists {
		return fmt.Errorf("firewall: verifier for backend %q already registered", name)
	}
	verifiers[name] = v
	return nil
}

// RunVerifier invokes the registered verifier for backendName against the
// parsed desired state. Returns nil if no verifier is registered or if it reports
// no issue. ApplyAll also invokes the verifier captured with its active backend,
// so tables registered outside the config lifecycle receive the same checks.
func RunVerifier(backendName string, desired []Table) error {
	backendsMu.Lock()
	v, ok := verifiers[backendName]
	backendsMu.Unlock()
	if !ok {
		return nil
	}
	return v(desired)
}

// RegisterBackend registers a backend factory under the given name.
// Called from init() in backend packages (e.g., firewallnft).
// MUST be called before LoadBackend. Duplicate names are rejected.
func RegisterBackend(name string, factory func() (Backend, error)) error {
	backendsMu.Lock()
	defer backendsMu.Unlock()

	if _, exists := backends[name]; exists {
		return fmt.Errorf("firewall: backend %q already registered", name)
	}
	backends[name] = factory
	return nil
}

// RegisteredBackends returns the sorted names of all currently registered
// firewall backends. Safe for concurrent use.
func RegisteredBackends() []string {
	backendsMu.Lock()
	defer backendsMu.Unlock()
	return slices.Sorted(maps.Keys(backends))
}

// UnregisterBackendForTest removes a factory RegisterBackend added, so a test
// that registers its own backend leaves the process-wide registry as it found
// it and the same test can run again under -count. Production never removes a
// backend: each registers once, from init(). It MUST be called after
// CloseBackend has unloaded the backend: removing the active one is refused,
// as is a name nobody registered.
func UnregisterBackendForTest(name string) error {
	backendsMu.Lock()
	defer backendsMu.Unlock()

	if _, exists := backends[name]; !exists {
		return fmt.Errorf("firewall: backend %q is not registered, so there is nothing to unregister", name)
	}
	if ActiveBackendName() == name {
		return fmt.Errorf("firewall: backend %q is still active: call CloseBackend before unregistering it", name)
	}
	delete(backends, name)
	return nil
}

// LoadBackend creates and activates the named backend. Called by the firewall
// component during OnConfigure. Returns an error if the name is not registered.
// The previous backend is kept alive until the new one is successfully created.
// On failure, the previous backend remains active.
// Caller MUST call CloseBackend when done.
//
// Invariant: after any outcome, `activeBackend != nil` iff
// `ActiveBackendName() != ""`. Every failure path (factory lookup miss,
// factory error) preserves the previous backend and name so CLI handlers
// can trust that GetBackend() and ActiveBackendName() stay consistent.
func LoadBackend(name string) error {
	restoreWriters.Lock()
	defer restoreWriters.Unlock()
	if restoreWriters.restore != nil {
		if name == ActiveBackendName() {
			return nil
		}
		return errTableRestoreOwnsBackend
	}
	backendsMu.Lock()
	defer backendsMu.Unlock()
	return loadBackendLocked(name)
}

// loadBackendLocked creates and activates the named backend. Callers MUST
// hold backendsMu. LoadBackend is the exported, self-locking entry point;
// ApplyAll calls this directly because it already holds backendsMu when it
// loads the OS-default backend on demand for plugin-owned tables.
func loadBackendLocked(name string) error {
	factory, ok := backends[name]
	if !ok {
		// A backend whose provider was compiled out names the build tag and
		// both fixes (registry.CompiledOutValueError), from the same
		// ConfigNeed the config doors refuse it by.
		if compiledOut := registry.CompiledOutValueError("firewall", name); compiledOut != nil {
			return compiledOut
		}
		registered := make([]string, 0, len(backends))
		for k := range backends {
			registered = append(registered, k)
		}
		return fmt.Errorf("firewall: unknown backend %q (registered: %v)", name, registered)
	}

	b, err := factory()
	if err != nil {
		return fmt.Errorf("firewall: backend %q init: %w", name, err)
	}

	prev := activeBackend
	activeBackend = b
	if prev != nil {
		if closeErr := prev.Close(); closeErr != nil {
			loggerPtr.Load().Warn("firewall: close previous backend", "err", closeErr)
		}
	}
	setActiveBackendName(name)
	return nil
}

// GetBackend returns the active backend, or nil if none loaded.
func GetBackend() Backend {
	backendsMu.Lock()
	defer backendsMu.Unlock()
	return activeBackend
}

// CloseBackend shuts down the active backend and clears it.
func CloseBackend() error {
	restoreWriters.Lock()
	defer restoreWriters.Unlock()
	if restoreWriters.restore != nil {
		return errTableRestoreOwnsBackend
	}
	backendsMu.Lock()
	defer backendsMu.Unlock()

	// refuse-by-default: guards runEngine -- an unloaded backend has no resources to close
	if activeBackend == nil {
		return nil
	}
	err := activeBackend.Close()
	activeBackend = nil
	setActiveBackendName("")
	StoreLastApplied(nil)
	return err
}
