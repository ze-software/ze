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
// (ApplyTables keeps the owner's new tables) and only the kernel is behind, so
// re-applying cannot help and merely burns another full deadline. An owner that
// rolls back MUST NOT reconcile again after seeing this alone. Every owner that
// answers a change as refused (the firewall engine, a contributing plugin, copp,
// firewall-wireguard, firewall-irr) does it once when the kernel can have taken the
// change (ErrApplyUnconfirmed): rules that the operator was told are refused MUST
// NOT stay in force to save a second wait.
//
// It does not say whether the change was sent. ErrApplyUnconfirmed says that.
var ErrKernelTimeout = errors.New("firewall: kernel did not answer within the backend deadline")

// ErrApplyUnconfirmed reports that a Backend.Apply sent its change and lost the
// answer, or could not read it, so the dataplane holds either the tables from
// before or the desired ones. A backend that sent nothing, that got a refusal, or
// that confirmed its own undo MUST NOT report it: an owner that refuses the change
// (ReplaceTables) applies the previous tables again after it, which resets the
// counters of the rules. The new tables of any other owner stay registered after it
// (ApplyTables).
//
// The text does not say what the dataplane can hold, because it stays in the error
// after the previous tables were applied again (CauseOf).
var ErrApplyUnconfirmed = errors.New("firewall: the dataplane did not confirm the change")

// ErrBackendNotReady is returned by Backend.Apply when the dataplane backend is
// not connected yet and nothing was sent to the dataplane.
var ErrBackendNotReady = errors.New("firewall backend not ready")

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
	//
	// The error says what the dataplane holds, and a refused commit relies on it:
	//
	//   - ErrBackendNotReady: the dataplane is not connected yet and nothing was
	//     sent. The registry queues the tables and returns ReconcileQueued.
	//   - An error that wraps none of the sentinels below: the tables from before
	//     the call. An implementation that cannot apply in one step MUST undo its
	//     own partial work before it returns such an error.
	//   - ErrApplyUnconfirmed: the tables from before the call, or the desired ones.
	//   - sdk.ErrRunningConfigLost: neither for certain. The caller MUST apply the
	//     previous tables again.
	Apply(desired []Table) error

	// ListTables returns the ze_* tables the dataplane holds now. An
	// implementation that answers from its own record instead MUST implement
	// RecordOnlyBackend.
	ListTables() ([]Table, error)

	// GetCounters returns per-term packet/byte counter values. For CLI show counters.
	GetCounters(tableName string) ([]ChainCounters, error)

	// Close releases resources held by the backend.
	Close() error
}

// RecordOnlyBackend is an optional interface. A Backend MUST implement it when
// its ListTables answers the tables it applied and does not read the dataplane.
// A comparison of LastApplied with that answer compares Ze's record with itself,
// so it proves nothing about the dataplane.
type RecordOnlyBackend interface {
	// ReadbackUnavailable tells the operator why the dataplane is not read, and
	// how to look at what it holds. It MUST NOT be empty.
	ReadbackUnavailable() string
}

// SettlingBackend is an optional interface. A Backend MUST implement it when its dataplane can
// restart or lose its connection while Ze runs, and its interfaces are then made again.
type SettlingBackend interface {
	// InterfacesSettled reports whether the dataplane is connected and its tables were
	// applied since its interfaces were made for this connection. Until then an interface
	// that cannot be found says nothing. Safe for concurrent use.
	InterfacesSettled() bool
}

// LinkHoldPassOutcome summarizes the final outcome of one non-flush reconcile
// pass for a LinkHoldBackend so it can arm or disarm its retry timer or
// publish terminal refusal for waiting links.
type LinkHoldPassOutcome struct {
	Result                    ReconcileResult
	Err                       error // Apply/verifier error, or fallback refusal when ConfigRefusedWithoutPrior is true.
	RaiseErr                  error // Non-nil when CompleteLinkHoldApply failed to raise one or more links.
	ReachedApply              bool
	IsConfigApply             bool
	HasPriorAcceptedConfig    bool
	FellBack                  bool // True when fallback ran and succeeded.
	ConfigRefusedWithoutPrior bool // True when fallback dropped an unconfirmed config with no earlier accepted config.
}

// LinkHoldBackend is an optional interface a Backend implements when dataplane
// links wait for firewall rules before going admin up (the kernel backend does
// not implement it). Every method runs inside reconcileMu; implementations MUST
// NOT call back into the firewall registry.
type LinkHoldBackend interface {
	// PrepareLinkHoldApply runs just before Backend.Apply so the backend can
	// capture a link-hold ticket before listing dataplane interfaces.
	PrepareLinkHoldApply() any

	// CompleteLinkHoldApply runs after Backend.Apply succeeds. mayMark is true
	// only when the pass may mark interfaces as filtered and release waiting
	// links. isConfigApply is true only for the firewall engine's own startup
	// or commit apply passes. Returning a non-nil error reports a raise failure
	// (such as a dataplane timeout) without failing the applied rules.
	CompleteLinkHoldApply(ticket any, mayMark, isConfigApply bool) error

	// OnLinkHoldFlush runs on FlushAllTables so the backend drops every
	// filtered mark while leaving links that are already up untouched.
	OnLinkHoldFlush()

	// WaitingLinkNames returns the sorted names of links currently waiting in
	// the dataplane hold, excluding links belonging to an open commit.
	WaitingLinkNames() []string

	// IsLinkHoldDisconnected reports whether err indicates that the dataplane
	// is not connected or that its connection broke during the pass, rather
	// than refusing the rules or leaving a request unanswered.
	IsLinkHoldDisconnected(err error) bool

	// OnLinkHoldApplyOutcome reports the final outcome of every non-flush pass
	// (including clean successes so an armed retry stops, failures, fallback
	// outcomes, and raise errors from CompleteLinkHoldApply).
	OnLinkHoldApplyOutcome(outcome LinkHoldPassOutcome)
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
// Lock order: backendsMu sits UNDER reconcileMu (registry.go) and is never held
// across a backend kernel call (applyMerged releases it before b.Apply). Only a
// holder of reconcileMu replaces activeBackend: an apply, LoadBackend, CloseBackend
// and the settlement of a restore.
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
//
// It waits for an apply in progress, so it never closes the backend that another
// owner applies through. A backend factory, a Backend method and a CommitObserver
// MUST NOT call it.
func LoadBackend(name string) error {
	if !lockOrdinaryTableWriter() {
		return loadDuringRestore(name)
	}
	defer unlockTableWriter()
	restoreWriters.Lock()
	defer restoreWriters.Unlock()
	// A restore can have reserved the active backend since the writer was taken.
	if restoreWriters.restore != nil {
		return loadDuringRestore(name)
	}
	backendsMu.Lock()
	defer backendsMu.Unlock()
	return loadBackendLocked(name)
}

// loadDuringRestore is LoadBackend while a filter restore owns the backend, which
// must stay the active one.
func loadDuringRestore(name string) error {
	if name == ActiveBackendName() {
		return nil
	}
	return errTableRestoreOwnsBackend
}

// loadBackendLocked creates and activates the named backend. Callers MUST
// hold reconcileMu and backendsMu. LoadBackend is the exported, self-locking entry
// point; applyMerged calls this directly because it already holds both when it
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

// CloseBackend shuts down the active backend and clears it. It waits for an apply
// in progress, and the callers that LoadBackend excludes MUST NOT call it either.
func CloseBackend() error {
	if !lockOrdinaryTableWriter() {
		return errTableRestoreOwnsBackend
	}
	defer unlockTableWriter()
	return closeBackendWithWriter()
}

// closeBackendWithWriter is CloseBackend for a caller that holds the writer
// (lockOrdinaryTableWriter), which it MUST.
func closeBackendWithWriter() error {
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
	setLastQueuedReason(QueuedNone)
	StoreLastApplied(nil)
	return err
}
