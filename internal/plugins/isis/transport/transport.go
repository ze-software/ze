// Design: docs/architecture/isis/isis-3-l2-transport.md -- raw L2 transport orchestrator
// Related: frame.go -- 802.3 + LLC frame build/parse
// Related: multicast.go -- ISO multicast MAC selection by level
//
// The transport is the byte pipe between the raw socket and the IS-IS engine.
// It owns a per-interface circuit registry, opens a circuit on `interface/up`
// and closes it on `interface/down`, sends final engine PDUs to the level
// multicast group (adding ONLY 802.3+LLC framing, never padding), and delivers
// received PDUs to the engine as (ifindex, pdu). The platform raw-socket details
// live behind the Backend interface so a future BSD or VPP backend can drop in;
// v1 ships only the Linux AF_PACKET backend.
//
// Concurrency: a circuit's RX is driven by the backend's per-circuit receive
// channel; the transport runs one goroutine per open circuit to fan those into
// a single delivery channel for the engine's PDU dispatcher (isis-4 server.go).
// The transport holds NO protocol switch -- it never inspects the PDU type.

package transport

import (
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/taskguard"
	"github.com/ze-software/ze/pkg/ze"
)

// rescanInterval is how often the fallback rescan re-attempts opening circuits
// for enabled-but-closed interfaces, so a dropped `interface/up` event recovers
// without operator action. Short enough that recovery is timely, long enough
// that the periodic socket-open attempts are negligible.
const rescanInterval = 30 * time.Second

var loggerPtr atomic.Pointer[slog.Logger]

func init() { loggerPtr.Store(slogutil.DiscardLogger()) }

func logger() *slog.Logger { return loggerPtr.Load() }

// SetLogger configures the transport logger. Called by the IS-IS component
// (isis-4) at startup. Defaults to a discard logger so unit tests are quiet.
func SetLogger(l *slog.Logger) {
	if l != nil {
		loggerPtr.Store(l)
	}
}

// RawFrame is a received frame surfaced by a backend's receive channel. PDU is
// the LLC-stripped IS-IS PDU as a copy owned by the receiver (the backend copies
// out of its shared receive buffer before queueing, so the engine may retain it).
type RawFrame struct {
	IfIndex int
	DstMAC  [MACLen]byte
	SrcMAC  [MACLen]byte
	PDU     []byte
}

// CircuitHandle is one open per-interface raw-socket circuit. Implementations
// are platform-specific (AF_PACKET on Linux); tests substitute a fake.
type CircuitHandle interface {
	// IfIndex is the kernel interface index, used to dispatch received PDUs.
	IfIndex() int
	// HWAddr is the interface MAC, used as the frame source address.
	HWAddr() [MACLen]byte
	// MTU is the interface MTU (ioctl), exposed so the engine can size the
	// Padding TLV. The transport itself never pads.
	MTU() int
	// Send transmits a final, already-padded, already-signed PDU framed with
	// 802.3+LLC to dst. The PDU bytes are sent verbatim.
	Send(dst, src [MACLen]byte, pdu []byte) error
	// Recv returns the channel of received frames; it closes on Close.
	Recv() <-chan RawFrame
	// Close releases the socket and stops the backend receive loop.
	Close() error
}

// Backend opens per-interface circuits. The Linux implementation opens an
// AF_PACKET/SOCK_RAW socket per circuit; the non-Linux stub returns an
// unsupported error.
type Backend interface {
	// OpenCircuit opens a raw L2 circuit on the named interface and starts its
	// receive loop. It resolves ifindex / hwaddr / MTU via ioctl.
	OpenCircuit(name string) (CircuitHandle, error)
}

// ControlIndexResolver is an optional Backend capability that reports the
// current kernel control-plane ifindex for an interface. Backends that
// implement it allow HandleLinkUp and RescanInterfaces to detect when an
// already-open interface moved to a new kernel device (such as a recreated
// VPP LCP TAP) and rebind without firing OnCircuitDown.
type ControlIndexResolver interface {
	ResolveControlIndex(name string) (int, error)
}

// circuit is the transport's per-interface bookkeeping around a CircuitHandle.
type circuit struct {
	name   string
	level  Level
	handle CircuitHandle
	stop   chan struct{}
}

// CircuitID is the immutable, comparable identity of one raw circuit, even
// when a replacement reuses its name and ifindex. Its zero value is unbound.
type CircuitID struct {
	raw *circuit
}

// IsOpen reports whether this raw circuit has not been retired. The engine
// MUST check it under its publication mutex; a down callback MUST take that
// same mutex before retiring the binding. The zero identity is never open.
func (id CircuitID) IsOpen() bool {
	if id.raw == nil {
		return false
	}
	select {
	case <-id.raw.stop:
		return false
	default:
		return true
	}
}

// enabledInterface is one immutable enablement owner. A new enablement gets a
// different pointer even at the same level, so an older open cannot adopt it.
type enabledInterface struct {
	level Level
}

// ifaceMonitor owns one resolver-monitoring lifetime. Its cleanup stops only
// that lifetime, even after another monitor has replaced it.
type ifaceMonitor struct {
	stop    chan struct{}
	cleanup func()
}

// Transport is the IS-IS raw L2 transport orchestrator. Safe for concurrent use.
// Its owner MUST call Close to revoke admission and join its workers and I/O.
type Transport struct {
	backend Backend

	mu sync.Mutex
	// enabled is nil after Close. Every worker and I/O admission MUST hold mu
	// while checking its owner and adding to wg, before Close can start waiting.
	enabled  map[string]*enabledInterface
	circuits map[string]*circuit // open circuits keyed by interface name

	// rebindMu serializes rebindOpenInterface so consecutive rebinds on the
	// same transport deliver OnCircuitMoved in order without overlapping. Never
	// acquired while holding mu, and never held by OnCircuitDown or openNewInterface.
	rebindMu sync.Mutex

	deliver chan RawFrame

	onUp       func(name string, id CircuitID)
	onDown     func(ifindex int, name string, id CircuitID)
	onMoved    func(oldIfIndex, newIfIndex int, name string, oldID, newID CircuitID)
	onMismatch func(name string, localMTU, neighborMTU int)

	// subscribe returns a per-interface link-event channel from the iface
	// resolver. It defaults to iface.Subscribe and is overridable in tests so
	// the event path can be driven without a live resolver.
	subscribe func(name string) (<-chan iface.LinkEvent, func())
	// ifaceSubs holds the resolver-subscription cancel funcs keyed by interface
	// name so DisableInterface and Close release them (no goroutine leak).
	ifaceSubs map[string]func()
	monitor   *ifaceMonitor

	metrics  *transportMetrics
	instance string // network_instance metric label ("default" or VRF name); guarded by mu
	wg       sync.WaitGroup
}

// New constructs a Transport over the given backend. The backend is the only
// platform-specific dependency; pass NewBackend() in production or a fake in
// tests.
func New(backend Backend) *Transport {
	return &Transport{
		backend:   backend,
		enabled:   make(map[string]*enabledInterface),
		circuits:  make(map[string]*circuit),
		ifaceSubs: make(map[string]func()),
		subscribe: iface.Subscribe,
		deliver:   make(chan RawFrame, 256),
		metrics:   nopTransportMetrics(),
		instance:  normalizeInstance(""),
	}
}

// SetNetworkInstance records the network_instance label value stamped on every
// transport metric sample ("default" when empty). Call before SetMetrics and
// before opening circuits.
func (t *Transport) SetNetworkInstance(name string) {
	t.mu.Lock()
	t.instance = normalizeInstance(name)
	t.mu.Unlock()
}

// metricState returns the current transportMetrics handle and normalized
// network_instance label under mu.
func (t *Transport) metricState() (*transportMetrics, string) {
	t.mu.Lock()
	m := t.metrics
	inst := t.instance
	t.mu.Unlock()
	return m, inst
}

// SetMetrics wires the Prometheus registry. Called by the IS-IS component
// (isis-4) via Registration.ConfigureMetrics. This spec OWNS and registers the
// transport series from the umbrella Metrics table.
func (t *Transport) SetMetrics(reg metrics.Registry) {
	if reg == nil {
		return
	}
	receivePanics().guard.SetMetricsRegistry(reg)
	t.mu.Lock()
	defer t.mu.Unlock()
	t.metrics = newTransportMetrics(reg)
	t.metrics.socketsOpen.With(t.instance).Set(float64(len(t.circuits)))
}

// DeleteInstanceGauges removes this transport's network_instance label cell
// from ze_isis_sockets_open after a named network instance is removed (R-5).
func (t *Transport) DeleteInstanceGauges() {
	m, inst := t.metricState()
	m.socketsOpen.Delete(inst)
}

// EnableInterface marks an interface as IS-IS-enabled at the given level(s). A
// circuit is only opened on `interface/up` for an enabled interface. Pass
// Level1 / Level2 for a single level; the engine selects per-level sends, and
// SendPDUBothLevels covers an L1L2 circuit. The owner MUST call DisableInterface
// when it removes the configuration. A closed transport cannot be re-enabled.
func (t *Transport) EnableInterface(name string, level Level) {
	t.mu.Lock()
	if t.enabled == nil {
		t.mu.Unlock()
		return
	}
	t.enabled[name] = &enabledInterface{level: level}
	cancel := t.ifaceSubs[name]
	delete(t.ifaceSubs, name)
	wired := t.monitor != nil
	t.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	// If the event path is already wired, subscribe this interface now so a
	// later link event reaches it. If not, SubscribeIfaceEvents will subscribe
	// every enabled interface when it runs.
	if wired {
		t.subscribeIface(name)
	}
}

// DisableInterface removes an interface from the enabled set, cancels its
// resolver subscription, and closes its old circuit. It MUST accompany removal
// of the configuration admitted by EnableInterface. An in-flight open retains
// the retired owner and therefore cannot publish after disable.
func (t *Transport) DisableInterface(name string) {
	t.mu.Lock()
	delete(t.enabled, name)
	cancel := t.ifaceSubs[name]
	delete(t.ifaceSubs, name)
	old := t.circuits[name]
	t.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if old != nil {
		if err := t.linkDown(name, old); err != nil {
			logger().Warn("isis/transport: close on disable", "interface", name, "err", err)
		}
	}
}

// OnCircuitUp registers the callback invoked after a raw circuit is published
// (link up, link appeared, or rescan). The callback receives the interface name
// and the published raw CircuitID, runs outside t.mu, and is never invoked for
// retired, duplicate, or unpublished handles.
func (t *Transport) OnCircuitUp(fn func(name string, id CircuitID)) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.onUp = fn
}

// OnCircuitDown registers the callback invoked when a circuit closes (link down
// or disable). The callback MUST retire only the binding with this CircuitID,
// under the same mutex its publisher uses when checking CircuitID.IsOpen.
func (t *Transport) OnCircuitDown(fn func(ifindex int, name string, id CircuitID)) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.onDown = fn
}

// OnCircuitMoved registers the callback invoked after an already-open circuit
// rebinds to a new control device ifindex without firing OnCircuitDown. The
// callback runs outside t.mu before the new circuit's receive loop starts
// delivering frames.
func (t *Transport) OnCircuitMoved(fn func(oldIfIndex, newIfIndex int, name string, oldID, newID CircuitID)) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.onMoved = fn
}

// onMTUMismatch registers the callback invoked when an observed neighbor frame
// size implies an MTU different from the local interface MTU (ISO/IEC 10589 sec
// 8.2.3). The transport does not act on the mismatch; the engine does.
func (t *Transport) onMTUMismatch(fn func(name string, localMTU, neighborMTU int)) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.onMismatch = fn
}

// Receive returns the channel of PDUs delivered to the engine. Each item is a
// (ifindex, pdu) pair after 802.3+LLC stripping. The transport never switches on
// PDU type; the dispatcher (isis-4 server.go) does.
func (t *Transport) Receive() <-chan RawFrame { return t.deliver }

// subscribeIface starts a resolver subscription for one interface and runs a
// goroutine that opens or closes its circuit on appeared/up/down. The resolver
// delivers events under the LOGICAL interface name even when an os-name selector
// maps it to a different kernel device, so HandleLinkUp/Down receive the name
// t.enabled is keyed by. The reader goroutine -- not an EventBus handler -- does
// the socket I/O, which it may legitimately block on (the resolver fan-out is
// non-blocking and drops on a full channel; the rescan backstop recovers a
// dropped up). Idempotent: a duplicate subscription is canceled immediately.
func (t *Transport) subscribeIface(name string) {
	t.mu.Lock()
	owner := t.enabled[name]
	monitor := t.monitor
	if owner == nil {
		t.mu.Unlock()
		return
	}
	if monitor == nil {
		t.mu.Unlock()
		return
	}
	if _, dup := t.ifaceSubs[name]; dup {
		t.mu.Unlock()
		return
	}
	t.wg.Add(1)
	t.mu.Unlock()
	defer t.wg.Done()

	ch, cancel := t.subscribe(name)
	t.mu.Lock()
	if t.enabled[name] != owner {
		t.mu.Unlock()
		cancel()
		return
	}
	if t.monitor != monitor {
		t.mu.Unlock()
		cancel()
		return
	}
	if _, dup := t.ifaceSubs[name]; dup {
		t.mu.Unlock()
		cancel()
		return
	}
	t.ifaceSubs[name] = cancel

	// Close cannot pass its admission lock before this worker joins wg.
	t.wg.Go(func() {
		for ev := range ch {
			var err error
			if ev.Kind == iface.LinkDown {
				t.mu.Lock()
				var old *circuit
				if t.monitor == monitor {
					if t.enabled[ev.Name] == owner {
						old = t.circuits[ev.Name]
					}
				}
				t.mu.Unlock()
				if old != nil {
					err = t.linkDown(ev.Name, old)
				}
			} else {
				err = t.openEnabledInterface(ev.Name, owner, monitor)
			}
			if err != nil {
				logger().Warn("isis/transport: iface event handling",
					"interface", ev.Name, "kind", string(ev.Kind), "err", err)
			}
		}
	})
	t.mu.Unlock()
}

// SubscribeIfaceEvents wires the iface resolver so an interface appearing or
// going up opens its circuit and a down event closes it, for each IS-IS-enabled
// interface. A periodic rescan (rescanInterval) is the backstop: if a burst of
// flaps overflows a resolver subscription's bounded channel and an up event is
// dropped, the rescan re-opens the stranded circuit without operator action.
// Returns an unsubscribe function. Called by the IS-IS component (isis-4) at
// startup. eb is the availability gate: a nil bus means no monitor is running,
// so there are no link events to wire (the resolver's own event source is the
// iface component, wired separately). The owner MUST call its returned cleanup
// or Close. A replacement retires its predecessor, so old cleanup cannot stop
// a new monitor or retain an unbounded history of cleanup functions.
func (t *Transport) SubscribeIfaceEvents(eb ze.EventBus) func() {
	return t.subscribeIfaceEventsWithRescan(eb, rescanInterval)
}

// subscribeIfaceEventsWithRescan is SubscribeIfaceEvents with an explicit rescan
// interval so tests can drive the fallback quickly. A non-positive interval
// disables the periodic rescan (the event path alone drives circuits); the
// production caller passes rescanInterval.
func (t *Transport) subscribeIfaceEventsWithRescan(eb ze.EventBus, interval time.Duration) func() {
	if eb == nil {
		return func() {}
	}
	monitor := &ifaceMonitor{stop: make(chan struct{})}
	var once sync.Once
	monitor.cleanup = func() {
		once.Do(func() {
			t.mu.Lock()
			var cancels []func()
			if t.monitor == monitor {
				t.monitor = nil
				cancels = t.detachIfaceSubscriptions()
			}
			t.mu.Unlock()
			// Cancel each subscription: closing its channel ends the reader
			// goroutine so wg.Wait does not deadlock.
			for _, c := range cancels {
				c()
			}
			close(monitor.stop)
		})
	}
	t.mu.Lock()
	if t.enabled == nil {
		t.mu.Unlock()
		return func() {}
	}
	previous := t.monitor
	cancels := t.detachIfaceSubscriptions()
	t.monitor = monitor
	names := make([]string, 0, len(t.enabled))
	for name := range t.enabled {
		names = append(names, name)
	}
	// Register this setup and publish its cleanup before starting any worker.
	// Close MUST revoke admission under mu before waiting for this work.
	t.wg.Add(1)
	if interval > 0 {
		t.wg.Go(func() {
			ticker := time.NewTicker(interval)
			defer ticker.Stop()
			for {
				select {
				case <-monitor.stop:
					return
				case <-ticker.C:
					t.RescanInterfaces()
				}
			}
		})
	}
	t.mu.Unlock()
	defer t.wg.Done()
	for _, cancel := range cancels {
		cancel()
	}
	if previous != nil {
		previous.cleanup()
	}
	for _, name := range names {
		t.subscribeIface(name)
	}
	return monitor.cleanup
}

// detachIfaceSubscriptions transfers the current subscriptions to their cleanup
// owner. Its caller MUST hold mu and MUST invoke each returned cancellation.
func (t *Transport) detachIfaceSubscriptions() []func() {
	cancels := make([]func(), 0, len(t.ifaceSubs))
	for name, cancel := range t.ifaceSubs {
		cancels = append(cancels, cancel)
		delete(t.ifaceSubs, name)
	}
	return cancels
}

// RescanInterfaces re-attempts opening a circuit for every IS-IS-enabled
// interface that has no open circuit, and rebinds any already-open interface
// whose kernel control device moved to a new ifindex. It is the fallback for a
// dropped `interface/up` event (the bounded event queue overflowed):
// HandleLinkUp is idempotent and a no-op for an interface that is not enabled
// or whose control ifindex is unchanged. Safe to call repeatedly and
// concurrently with the event worker.
func (t *Transport) RescanInterfaces() {
	t.mu.Lock()
	pending := make([]string, 0, len(t.enabled))
	for name := range t.enabled {
		pending = append(pending, name)
	}
	t.mu.Unlock()

	for _, name := range pending {
		if err := t.HandleLinkUp(name); err != nil {
			logger().Warn("isis/transport: rescan open circuit", "interface", name, "err", err)
		}
	}
}

// HandleLinkUp opens a circuit on an enabled interface, or rebinds an
// already-open circuit when its control device moved to a new kernel ifindex.
// It is a no-op for an interface that is not IS-IS-enabled or whose control
// ifindex is unchanged. Driven by the iface EventBus `interface/up` event.
func (t *Transport) HandleLinkUp(name string) error {
	t.mu.Lock()
	owner := t.enabled[name]
	t.mu.Unlock()
	return t.openEnabledInterface(name, owner, nil)
}

// openEnabledInterface admits a raw open (or rebind for an already-open
// circuit) only for its current enablement and, for a resolver event, current
// monitor. Direct opens do not require a monitor. Close MUST revoke owners
// under mu before waiting on the admitted operation.
func (t *Transport) openEnabledInterface(name string, owner *enabledInterface, monitor *ifaceMonitor) error {
	if owner == nil {
		return nil
	}
	t.mu.Lock()
	if t.enabled[name] != owner {
		t.mu.Unlock()
		return nil
	}
	if monitor != nil {
		if t.monitor != monitor {
			t.mu.Unlock()
			return nil
		}
	}
	old, open := t.circuits[name]
	t.wg.Add(1)
	t.mu.Unlock()
	defer t.wg.Done()

	if open {
		return t.rebindOpenInterface(name, owner, monitor, old)
	}
	return t.openNewInterface(name, owner, monitor)
}

func (t *Transport) openNewInterface(name string, owner *enabledInterface, monitor *ifaceMonitor) error {
	handle, err := t.backend.OpenCircuit(name)
	if err != nil {
		return err
	}

	c := &circuit{name: name, level: owner.level, handle: handle, stop: make(chan struct{})}
	t.mu.Lock()
	if t.enabled[name] != owner {
		t.mu.Unlock()
		return handle.Close()
	}
	if monitor != nil {
		if t.monitor != monitor {
			t.mu.Unlock()
			return handle.Close()
		}
	}
	// Another open of this same owner may have won while the backend ran.
	if _, dup := t.circuits[name]; dup {
		t.mu.Unlock()
		if cerr := handle.Close(); cerr != nil {
			logger().Warn("isis/transport: close duplicate circuit", "interface", name, "err", cerr)
		}
		return nil
	}
	t.circuits[name] = c
	t.metrics.socketsOpen.With(t.instance).Set(float64(len(t.circuits)))

	t.wg.Go(func() { t.rxLoop(c) })
	onUp := t.onUp
	t.mu.Unlock()
	if onUp != nil {
		onUp(name, CircuitID{raw: c})
	}
	return nil
}

// rebindOpenInterface checks whether an already-open circuit's control device
// moved to a different kernel ifindex. If unchanged, or if the backend provides
// no ControlIndexResolver, it returns nil. If resolve or open fails, the old
// handle stays open with no OnCircuitDown callback so future link-up events or
// rescans can retry. When the ifindex changed, it registers the new circuit
// state and closes the old stop channel under t.mu BEFORE closing the old
// socket, then invokes OnCircuitMoved and starts the new receive loop.
func (t *Transport) rebindOpenInterface(name string, owner *enabledInterface, monitor *ifaceMonitor, expectedOld *circuit) error {
	resolver, ok := t.backend.(ControlIndexResolver)
	if !ok {
		return nil
	}

	t.rebindMu.Lock()
	defer t.rebindMu.Unlock()

	t.mu.Lock()
	if t.enabled[name] != owner {
		t.mu.Unlock()
		return nil
	}
	if monitor != nil {
		if t.monitor != monitor {
			t.mu.Unlock()
			return nil
		}
	}
	old, open := t.circuits[name]
	if !open {
		t.mu.Unlock()
		return nil
	}
	if old != expectedOld {
		t.mu.Unlock()
		return nil
	}
	oldIfIndex := old.handle.IfIndex()
	t.mu.Unlock()

	resolvedIfIndex, err := resolver.ResolveControlIndex(name)
	if err != nil {
		return err
	}
	if resolvedIfIndex <= 0 {
		return fmt.Errorf("isis/transport: invalid control ifindex %d for %s", resolvedIfIndex, name)
	}
	if resolvedIfIndex == oldIfIndex {
		return nil
	}

	newHandle, err := t.backend.OpenCircuit(name)
	if err != nil {
		return err
	}
	if newHandle.IfIndex() == oldIfIndex {
		if cerr := newHandle.Close(); cerr != nil {
			logger().Warn("isis/transport: close redundant rebind circuit", "code", codeDoctorISISRawSocket, "interface", name, "err", cerr)
		}
		return nil
	}

	newCircuit := &circuit{name: name, level: owner.level, handle: newHandle, stop: make(chan struct{})}
	t.mu.Lock()
	if t.enabled[name] != owner {
		t.mu.Unlock()
		return newHandle.Close()
	}
	if monitor != nil {
		if t.monitor != monitor {
			t.mu.Unlock()
			return newHandle.Close()
		}
	}
	if t.circuits[name] != old {
		t.mu.Unlock()
		if cerr := newHandle.Close(); cerr != nil {
			logger().Warn("isis/transport: close stale rebind circuit", "code", codeDoctorISISRawSocket, "interface", name, "err", cerr)
		}
		return nil
	}
	// Retire old under t.mu BEFORE releasing t.mu and BEFORE closing the old
	// socket: receiveEnded and linkDown will see either !old.stop or
	// t.circuits[name] != old and will never fire OnCircuitDown for old.
	t.circuits[name] = newCircuit
	close(old.stop)
	t.metrics.socketsOpen.With(t.instance).Set(float64(len(t.circuits)))
	onMoved := t.onMoved
	t.mu.Unlock()

	if cerr := old.handle.Close(); cerr != nil {
		logger().Warn("isis/transport: close old circuit on rebind", "code", codeDoctorISISRawSocket, "interface", name, "old-ifindex", oldIfIndex, "err", cerr)
	}
	newIfIndex := newHandle.IfIndex()
	if onMoved != nil {
		onMoved(oldIfIndex, newIfIndex, name, CircuitID{raw: old}, CircuitID{raw: newCircuit})
	}
	t.wg.Go(func() { t.rxLoop(newCircuit) })
	return nil
}

// HandleLinkDown closes the circuit on the named interface, stops its RX loop,
// and signals teardown. Driven by the iface EventBus `interface/down` event.
func (t *Transport) HandleLinkDown(name string) error {
	return t.linkDown(name, nil)
}

// linkDown closes the open circuit name. With only non-nil it closes the
// circuit only while only is still its open state, so receiveEnded never
// closes a circuit a link-down and link-up already replaced.
func (t *Transport) linkDown(name string, only *circuit) error {
	t.mu.Lock()
	c, open := t.circuits[name]
	// refuse-by-default: guards HandleLinkDown -- an already-closed or absent circuit has nothing left to tear down
	if !open {
		t.mu.Unlock()
		return nil
	}
	if only != nil && c != only {
		t.mu.Unlock()
		return nil
	}
	select {
	case <-c.stop:
		t.mu.Unlock()
		return nil
	default:
	}
	delete(t.circuits, name)
	// Retire the metadata identity before another raw circuit can publish and
	// before the backend Close can delay the engine's down callback.
	close(c.stop)
	t.metrics.socketsOpen.With(t.instance).Set(float64(len(t.circuits)))
	onDown := t.onDown
	t.mu.Unlock()

	ifindex := c.handle.IfIndex()
	err := c.handle.Close()
	if onDown != nil {
		onDown(ifindex, name, CircuitID{raw: c})
	}
	return err
}

// rxLoop fans a circuit's received frames into the shared delivery channel,
// keyed by source ifindex, until the circuit is stopped. It also feeds the
// neighbor-MTU observer so a padded-Hello frame size surfaces a mismatch. A
// panic here, or a reader that ended on its own, takes the circuit down through
// receiveEnded.
func (t *Transport) rxLoop(c *circuit) {
	defer receivePanics().fanIn.Contain(c.describe, func(*taskguard.Panic) { t.receiveEnded(c) })

	recv := c.handle.Recv()
	for {
		select {
		case <-c.stop:
			return
		default:
		}
		select {
		case <-c.stop:
			return
		case rf, ok := <-recv:
			if !ok {
				t.receiveEnded(c)
				return
			}
			m, inst := t.metricState()
			m.framesReceived.With(c.name, inst).Inc()
			// Surface an inferred neighbor MTU for comparison (sec 8.2.3).
			t.observeNeighborFrame(c.name, FrameHeaderLen+len(rf.PDU))
			select {
			case t.deliver <- rf:
			case <-c.stop:
				return
			}
		}
	}
}

// Send/PDU errors.
var (
	// ErrCircuitNotOpen is returned when sending on or querying an interface
	// that has no open circuit.
	ErrCircuitNotOpen = errors.New("isis/transport: circuit not open")
	// ErrNoMulticastForLevel is returned when SendPDU is given a level with no
	// multicast group (LevelNone or an invalid level).
	ErrNoMulticastForLevel = errors.New("isis/transport: no multicast group for level")
	// ErrPDUExceedsMTU is returned when the final PDU is larger than the circuit
	// MTU; the engine must size padding to the MTU, so an oversize PDU is a bug.
	ErrPDUExceedsMTU = errors.New("isis/transport: PDU exceeds interface MTU")
)

// SendPDU frames a final engine PDU with 802.3+LLC and sends it to the level
// multicast group on the named circuit. The PDU is already padded and signed by
// the engine; the transport adds ONLY framing and MUST NOT alter the bytes. A
// PDU larger than the interface MTU is rejected (R-5).
func (t *Transport) SendPDU(name string, level Level, pdu []byte) error {
	dst, ok := MulticastMACForLevel(level)
	if !ok {
		return ErrNoMulticastForLevel
	}

	return t.sendTo(name, dst, pdu)
}

// SendISH sends an ISO 9542 ISH using the AllESs group and the same OSI framing
// as IS-IS. RFC 1195 Section 4.4: "All IS-IS routers are therefore required to
// transmit and receive ISO 9542 ISH packets on point-to-point links." This is
// the transmit half.
func (t *Transport) SendISH(name string, pdu []byte) error {
	return t.sendTo(name, AllESs, pdu)
}

// sendTo is the common final-PDU send path for IS-IS and ES-IS.
func (t *Transport) sendTo(name string, dst [MACLen]byte, pdu []byte) error {
	t.mu.Lock()
	c, open := t.circuits[name]
	t.mu.Unlock()
	if !open {
		return ErrCircuitNotOpen
	}

	if len(pdu)+LLCHeaderLen > c.handle.MTU() {
		return ErrPDUExceedsMTU
	}

	m, inst := t.metricState()
	if err := c.handle.Send(dst, c.handle.HWAddr(), pdu); err != nil {
		m.framesDropped.With(name, "send-error", inst).Inc()
		return err
	}
	m.framesSent.With(name, inst).Inc()
	return nil
}

// SendPDUBothLevels sends the PDU to BOTH AllL1ISs and AllL2ISs on the circuit,
// for an L1L2 circuit that must reach receivers in either group.
func (t *Transport) SendPDUBothLevels(name string, pdu []byte) error {
	if err := t.SendPDU(name, Level1, pdu); err != nil {
		return err
	}
	return t.SendPDU(name, Level2, pdu)
}

// CircuitOpen reports whether a circuit is open on the named interface.
func (t *Transport) CircuitOpen(name string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	_, ok := t.circuits[name]
	return ok
}

// OpenCircuitCount returns the number of open circuits (drives the
// ze_isis_sockets_open gauge).
func (t *Transport) OpenCircuitCount() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.circuits)
}

// InterfaceMTU returns the ioctl MTU of an open circuit so the engine can size
// the Padding TLV. The transport never pads. The boolean is false when no
// circuit is open on the interface.
func (t *Transport) InterfaceMTU(name string) (int, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	c, ok := t.circuits[name]
	if !ok {
		return 0, false
	}
	return c.handle.MTU(), true
}

// CircuitInfo returns one raw circuit's hardware metadata and identity. The
// engine MUST check CircuitID.IsOpen under its publication mutex before binding
// the snapshot. The boolean is false when no circuit is open on the interface.
// The MAC is the frame source address and the LAN three-way echo target.
func (t *Transport) CircuitInfo(name string) (ifindex int, hwaddr [MACLen]byte, mtu int, id CircuitID, ok bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	c, open := t.circuits[name]
	if !open {
		return 0, [MACLen]byte{}, 0, CircuitID{}, false
	}
	return c.handle.IfIndex(), c.handle.HWAddr(), c.handle.MTU(), CircuitID{raw: c}, true
}

// observeNeighborFrame records the size of a received (padded-Hello) frame and,
// if the inferred neighbor MTU differs from the local interface MTU, invokes the
// MTU-mismatch callback. ISO/IEC 10589 sec 8.2.3: a router that receives a
// padded Hello can infer the sender's MTU from the frame size and detect a
// mismatch. The transport only surfaces the mismatch; the engine acts on it.
func (t *Transport) observeNeighborFrame(name string, frameSize int) {
	neighborMTU := inferNeighborMTU(frameSize)
	if neighborMTU <= 0 {
		return
	}
	t.mu.Lock()
	c, ok := t.circuits[name]
	onMismatch := t.onMismatch
	t.mu.Unlock()
	if !ok || onMismatch == nil {
		return
	}
	localMTU := c.handle.MTU()
	if neighborMTU != localMTU {
		onMismatch(name, localMTU, neighborMTU)
	}
}

// inferNeighborMTU maps a received frame size to the neighbor's inferred MTU.
// The 802.3 frame is FrameHeaderLen (dst+src+length+LLC) plus the PDU; the
// neighbor MTU is the LLC+PDU payload it padded to fill the link, i.e. the frame
// size minus the Ethernet addressing/length overhead (dst+src+length). Returns a
// non-positive value for a frame shorter than the header (caller: treat as
// unknown). ISO/IEC 10589 sec 8.2.3.
func inferNeighborMTU(frameSize int) int {
	// A valid frame carries at least the full header (dst+src+length+LLC); a
	// shorter capture cannot imply a meaningful MTU.
	if frameSize < FrameHeaderLen {
		return 0
	}
	// MTU is the L2 payload: LLC + PDU = frameSize - (dst+src+length field).
	overhead := 2*MACLen + LengthFieldLen
	return frameSize - overhead
}

// Close revokes every enablement, stops the current monitor and circuits, and
// waits for admitted I/O, RX and worker goroutines. It MUST follow transport use
// and its admission revocation MUST hold mu before wg.Wait: no positive Add can
// then race a zero-count Wait. A closed transport cannot be enabled again.
func (t *Transport) Close() {
	t.mu.Lock()
	t.enabled = nil
	monitor := t.monitor
	names := make([]string, 0, len(t.circuits))
	for name := range t.circuits {
		names = append(names, name)
	}
	t.mu.Unlock()

	if monitor != nil {
		monitor.cleanup()
	}
	for _, name := range names {
		if err := t.HandleLinkDown(name); err != nil {
			logger().Warn("isis/transport: close circuit", "interface", name, "err", err)
		}
	}
	t.wg.Wait()
	m, inst := t.metricState()
	m.socketsOpen.With(inst).Set(0)
}

// CountDrop records a received frame the engine discarded after the transport
// delivered it, in ze_isis_frames_dropped_total{interface,reason,network_instance}.
// reason is a stable token from a closed set the caller owns (an adjacency
// RejectReason). Safe for concurrent use once SetMetrics has run.
func (t *Transport) CountDrop(name, reason string) {
	m, inst := t.metricState()
	m.framesDropped.With(name, reason, inst).Inc()
}
