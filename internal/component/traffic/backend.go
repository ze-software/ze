// Design: docs/architecture/core-design.md -- Traffic control backend abstraction
// Related: model.go -- Data model types consumed by Backend

package traffic

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// loggerPtr is the package-level logger, disabled by default.
// Updated by the component's register.go when the plugin starts.
var loggerPtr atomic.Pointer[slog.Logger]

func init() { //nolint:gochecknoinits // logger bootstrap only
	d := slogutil.DiscardLogger()
	loggerPtr.Store(d)
}

// Backend defines the operations that a traffic control backend must
// implement. The traffic component dispatches all kernel-specific work
// through this interface. Implementations are registered via RegisterBackend
// and selected by the "backend" config leaf (default: "kernel").
//
// Apply programs the desired state keyed by interface name. The backends differ
// in what they do with an interface the map does not name:
//   - kernel leaves it as it is. RestoreOriginal releases one interface, and
//     Close releases all of them.
//   - vpp takes the map as the full desired state, and removes the policers and
//     classify tables of every other interface.
//
// So a caller that manages one interface MUST NOT assume that an Apply with that
// interface alone keeps the others. It does on a backend that implements
// OriginalStateRestorer, and on no other.
//
// Caller MUST call CloseBackend when done.
type Backend interface {
	// Apply programs qdiscs/classes/filters for the desired interfaces.
	// The ctx is propagated from the component's plugin lifecycle: backends that
	// can interrupt long-running kernel/IPC calls MUST honor cancellation so a
	// daemon SIGTERM does not block on an unreachable service (e.g. VPP).
	// Backends whose underlying library has no ctx-aware API may ignore it.
	//
	// ctx MUST NOT be nil. Callers pass context.Background() as the floor.
	//
	// An Apply that fails can leave the interfaces before the failure changed on
	// a backend that implements OriginalStateRestorer, and the caller MUST put the
	// earlier config back. Any other backend MUST undo its own failed Apply, or
	// wrap sdk.ErrRunningConfigLost when it cannot confirm that. A dataplane that
	// is not connected yet and received nothing returns ErrBackendNotReady (also
	// marked with DataplaneUnreachable so leaving the backend is never blocked).
	// Any other dataplane that did not answer is marked with DataplaneUnreachable.
	//
	// An interface that does not exist fails the Apply with a
	// MissingInterfaceError. One whose earlier state Ze could not put back, or
	// with a filter of somebody else where Ze puts its own, fails it with a
	// RefusedInterfaceError. So a start, an undo and a reapply can go on without it. No other failure answers either. A backend that finds several
	// joins the errors.
	Apply(ctx context.Context, desired map[string]InterfaceQoS) error

	// ListQdiscs returns current traffic control state for an interface. For CLI show.
	ListQdiscs(ifaceName string) (InterfaceQoS, error)

	// Close releases resources held by the backend.
	Close() error
}

// OriginalStateRestorer is implemented by backends that must preserve and
// restore pre-Ze interface state when traffic-control ownership ends.
// Backends that reconcile their own owned objects during Apply do not need it.
type OriginalStateRestorer interface {
	RestoreOriginal(ctx context.Context, ifaceName string) error
}

// UnitTarget identifies one created kernel PPP unit by its original native
// interface index and the initial name captured at creation. Name is for
// diagnostics only; backends implementing UnitTargetBackend MUST resolve only
// by IfIndex and verify link type is "ppp".
type UnitTarget struct {
	IfIndex uint32
	Name    string
}

// UnitTargetBackend is implemented by traffic backends that bind dynamically
// created PPP subscriber units by immutable original interface index rather than
// by the reusable pppN device name.
type UnitTargetBackend interface {
	ApplyToUnit(ctx context.Context, target UnitTarget, qos InterfaceQoS) error
	RestoreOriginalUnit(ctx context.Context, target UnitTarget) error
}

// LeftoverRestorer is implemented by a backend whose dataplane keeps its state when
// Ze crashes. RestoreLeftovers gives back every interface that no Apply of this
// backend programmed and that an earlier Ze did not release. It MUST be called
// after the first Apply, which takes over the interfaces the config still names.
// It answers one ShapedInterfaceError for each interface it could not give back.
type LeftoverRestorer interface {
	RestoreLeftovers(ctx context.Context) error
}

// QdiscReader provides read-only access to live traffic control state for one
// interface or all interfaces. Implemented by backends that support bulk
// readback and by stateless platform readers registered via RegisterReader.
type QdiscReader interface {
	// ListQdiscs returns current traffic control state for an interface.
	ListQdiscs(ifaceName string) (InterfaceQoS, error)

	// ListAllQdiscs returns current traffic control state for all interfaces.
	ListAllQdiscs() ([]InterfaceQoS, error)
}

// ErrNoBackendAvailable is returned when neither an active traffic backend nor
// a read-only reader for the platform's default backend is registered.
var ErrNoBackendAvailable = errors.New("traffic control not available on this platform")

// ErrBackendNotReady is returned by Backend.Apply when the dataplane backend is
// not connected yet and nothing was sent to the dataplane.
var ErrBackendNotReady = errors.New("traffic backend not ready")

var (
	errReaderEmptyName = errors.New("traffic: reader name must not be empty")
	errReaderNil       = errors.New("traffic: reader must not be nil")
	errBulkReadNotImpl = errors.New("traffic: active backend does not support listing all qdiscs")
)

// DefaultBackendName returns the backend name used when the config does not
// specify one. It is the exported view of the package-private
// defaultBackendName constant, selected at build time via
// default_linux.go / default_other.go. `ze config validate` consults this
// so the offline CLI diagnoses the same rejection as the daemon on a
// config that omits the backend leaf.
func DefaultBackendName() string { return defaultBackendName }

// Verifier is a stateless pre-apply check specific to a backend. It is
// called during OnConfigVerify with the parsed desired state; returning
// an error rejects the commit before the backend is loaded. Verifiers are
// optional -- a backend without a verifier accepts any config that passed
// YANG-level validation.
//
// This exists alongside the schema-level `ze:backend` YANG gate because
// the gate annotates LEAVES (a single type), not individual ENUM VALUES.
// Rejecting "qdisc hfsc but accepting qdisc htb" under the vpp backend
// requires per-value logic, which lives in a Verifier.
type Verifier func(desired map[string]InterfaceQoS) error

// backendsMu protects backends, readers, activeBackend, and verifiers.
var backendsMu sync.Mutex

// backends maps backend names to factory functions. Populated by
// RegisterBackend calls in init() from backend packages.
var backends = map[string]func() (Backend, error){}

// readers maps backend names to stateless read-only QdiscReader
// implementations. Populated by RegisterReader calls in init().
var readers = map[string]QdiscReader{}

// verifiers maps backend names to verifier functions. Populated by
// RegisterVerifier calls in init(). Missing names mean "no extra checks".
var verifiers = map[string]Verifier{}

// activeBackend is the currently loaded backend. Set by LoadBackend
// during OnConfigure. Nil until a backend is loaded.
var activeBackend Backend

// RegisterReader registers a stateless read-only QdiscReader under name.
// Called from init() in backend packages (e.g., trafficnetlink) so read-only
// queries work even when traffic control is not configured. Empty names, nil
// readers, and duplicate names are rejected. Safe for concurrent use.
func RegisterReader(name string, r QdiscReader) error {
	if name == "" {
		return errReaderEmptyName
	}
	if r == nil {
		return errReaderNil
	}

	backendsMu.Lock()
	defer backendsMu.Unlock()

	if _, exists := readers[name]; exists {
		return fmt.Errorf("traffic: reader %q already registered", name)
	}
	readers[name] = r
	return nil
}

// ReadQdiscs returns current traffic control state for ifaceName. It uses the
// active backend when one is loaded, otherwise falls back to the registered
// read-only reader for defaultBackendName. Returns ErrNoBackendAvailable when
// neither is present. Safe for concurrent use.
func ReadQdiscs(ifaceName string) (InterfaceQoS, error) {
	backendsMu.Lock()
	active := activeBackend
	reader := readers[defaultBackendName]
	backendsMu.Unlock()

	if active != nil {
		return active.ListQdiscs(ifaceName)
	}
	if reader != nil {
		return reader.ListQdiscs(ifaceName)
	}
	return InterfaceQoS{}, ErrNoBackendAvailable
}

// ReadAllQdiscs returns current traffic control state for all interfaces. It
// uses the active backend when loaded (requiring it to implement QdiscReader),
// otherwise falls back to the registered read-only reader for
// defaultBackendName. Returns ErrNoBackendAvailable when neither is present.
// Safe for concurrent use.
func ReadAllQdiscs() ([]InterfaceQoS, error) {
	backendsMu.Lock()
	active := activeBackend
	reader := readers[defaultBackendName]
	backendsMu.Unlock()

	if active != nil {
		qr, ok := active.(QdiscReader)
		if !ok {
			return nil, errBulkReadNotImpl
		}
		return qr.ListAllQdiscs()
	}
	if reader != nil {
		return reader.ListAllQdiscs()
	}
	return nil, ErrNoBackendAvailable
}

// RegisterBackend registers a backend factory under the given name.
// Called from init() in backend packages (e.g., trafficnetlink).
// MUST be called before LoadBackend. Duplicate names are rejected.
func RegisterBackend(name string, factory func() (Backend, error)) error {
	backendsMu.Lock()
	defer backendsMu.Unlock()

	if _, exists := backends[name]; exists {
		return fmt.Errorf("traffic: backend %q already registered", name)
	}
	backends[name] = factory
	return nil
}

// RegisteredBackends returns the sorted names of all currently registered
// traffic control backends. Safe for concurrent use.
func RegisteredBackends() []string {
	backendsMu.Lock()
	defer backendsMu.Unlock()
	return slices.Sorted(maps.Keys(backends))
}

// RegisterVerifier registers an optional commit-time verifier for a backend.
// Called from init() in backend packages that need to reject configs which
// reference unsupported qdisc or filter types before Apply runs. Duplicate
// registrations are rejected.
func RegisterVerifier(name string, v Verifier) error {
	backendsMu.Lock()
	defer backendsMu.Unlock()

	if _, exists := verifiers[name]; exists {
		return fmt.Errorf("traffic: verifier for backend %q already registered", name)
	}
	verifiers[name] = v
	return nil
}

// RunVerifier invokes the registered verifier for backendName against the
// parsed desired state. Returns nil if no verifier is registered (i.e. the
// backend accepts anything the YANG schema already allowed) or if the
// verifier reports no issue.
func RunVerifier(backendName string, desired map[string]InterfaceQoS) error {
	backendsMu.Lock()
	v, ok := verifiers[backendName]
	backendsMu.Unlock()
	if !ok {
		return nil
	}
	return v(desired)
}

// LoadBackend creates and activates the named backend. Called by the traffic
// component during OnConfigure. Returns an error if the name is not registered.
// The previous backend is kept alive until the new one is successfully created.
// On failure, the previous backend remains active.
// Caller MUST call CloseBackend when done.
func LoadBackend(name string) error {
	closeErr, err := replaceBackend(name)
	if err != nil {
		return err
	}
	if closeErr != nil {
		loggerPtr.Load().Warn("traffic: close previous backend", "err", closeErr)
	}
	return nil
}

// replaceBackend is LoadBackend for a caller that reports what the previous
// backend left behind. closeErr is the error of its Close, and the new backend is
// active whatever that says. err means that the previous backend remains active.
func replaceBackend(name string) (closeErr, err error) {
	backendsMu.Lock()
	defer backendsMu.Unlock()

	factory, ok := backends[name]
	if !ok {
		// A backend whose provider was compiled out names the build tag and
		// both fixes (registry.CompiledOutValueError), from the same
		// ConfigNeed the config doors refuse it by.
		if compiledOut := registry.CompiledOutValueError("traffic", name); compiledOut != nil {
			return nil, compiledOut
		}
		registered := make([]string, 0, len(backends))
		for k := range backends {
			registered = append(registered, k)
		}
		return nil, fmt.Errorf("traffic: unknown backend %q (registered: %v)", name, registered)
	}

	b, err := factory()
	if err != nil {
		return nil, fmt.Errorf("traffic: backend %q init: %w", name, err)
	}

	prev := activeBackend
	activeBackend = b
	if prev != nil {
		closeErr = prev.Close()
	}
	return closeErr, nil
}

// backendObservers holds the callbacks of RegisterBackendObserver. backendsMu
// protects it.
var backendObservers []func()

// RegisterBackendObserver adds observe to the callbacks of the traffic engine. The
// engine runs them, in registration order:
//   - once for each backend it loads, after that backend took a config. The new
//     backend holds nothing that another component applied through the one before,
//     whose Close can have removed it from the dataplane;
//   - after it stopped, or failed to start, and closed its backend, so that an
//     observer finds out that what it applied is gone. GetBackend then answers nil.
//     A stop of the daemon runs none.
//
// They run on the goroutine of a start, a commit, a rollback or a stop, which waits
// for them, and outside every lock of this package. So observe can call GetBackend and
// Apply. Call this from the init() of the package that owns observe, which MUST NOT
// be nil. Safe for concurrent use.
func RegisterBackendObserver(observe func()) {
	if observe == nil {
		panic("BUG: traffic: RegisterBackendObserver called with a nil observer")
	}
	backendsMu.Lock()
	defer backendsMu.Unlock()
	backendObservers = append(backendObservers, observe)
}

// notifyBackendObservers runs the callbacks of RegisterBackendObserver. The caller
// MUST NOT hold backendsMu or the lock of the engine.
func notifyBackendObservers() {
	backendsMu.Lock()
	observers := slices.Clone(backendObservers)
	backendsMu.Unlock()
	for _, observe := range observers {
		observe()
	}
}

// GetBackend returns the active backend, or nil if none loaded.
func GetBackend() Backend {
	backendsMu.Lock()
	defer backendsMu.Unlock()
	return activeBackend
}

// CloseBackend shuts down the active backend and clears it.
func CloseBackend() error {
	backendsMu.Lock()
	defer backendsMu.Unlock()

	// refuse-by-default: guards runEngine -- CloseBackend is a deferred teardown that runs even when no traffic config loaded a backend
	if activeBackend == nil {
		return nil
	}
	err := activeBackend.Close()
	activeBackend = nil
	return err
}

// ResetBackendsForTest snapshots and clears the package-level traffic backend,
// reader, verifier, and active-backend registries, returning a restore closure
// for use with t.Cleanup. Safe for concurrent use.
func ResetBackendsForTest() func() {
	backendsMu.Lock()
	savedBackends := maps.Clone(backends)
	savedReaders := maps.Clone(readers)
	savedVerifiers := maps.Clone(verifiers)
	savedActive := activeBackend
	backends = map[string]func() (Backend, error){}
	readers = map[string]QdiscReader{}
	verifiers = map[string]Verifier{}
	activeBackend = nil
	backendsMu.Unlock()

	return func() {
		backendsMu.Lock()
		backends = savedBackends
		readers = savedReaders
		verifiers = savedVerifiers
		activeBackend = savedActive
		backendsMu.Unlock()
	}
}
